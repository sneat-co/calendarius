package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
)

const (
	financialAgreementConfirmCommandVersion = 1
	financialAgreementRevokeCommandVersion  = 1
)

var ErrFinancialAgreementPartyConflict = errors.New("financial agreement party conflict")

// FinancialAgreementContactUserResolver resolves the userID linked (via the
// standard Contactus/Invitus userID link) to a Contact party's contact
// record, so a Contact-kind party can be confirmed by the person it names
// rather than by a hand-typed Space ID. A nil resolver means Contact parties
// can never confirm -- callers get a clear error instead of an authorization
// bypass.
type FinancialAgreementContactUserResolver interface {
	ResolveContactUserID(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (userID string, err error)
}

var defaultFinancialAgreementContactUserResolver FinancialAgreementContactUserResolver

// ConfigureFinancialAgreementContactUserResolver is composition-only startup
// wiring, mirroring ConfigureFinancialAgreementReferenceValidators. Contactus
// retains ownership of the userID link.
func ConfigureFinancialAgreementContactUserResolver(resolver FinancialAgreementContactUserResolver) {
	defaultFinancialAgreementContactUserResolver = resolver
}

var errFinancialAgreementContactResolverUnavailable = errors.New("financial agreement contact-party confirmation resolver is unavailable")

type FinancialAgreementConfirmationResponse struct {
	AgreementID string `json:"agreementID"`
	Revision    int64  `json:"revision"`
	State       string `json:"state"`
	UpdatedAt   string `json:"updatedAt"`
}

type FinancialAgreementOfferReadRequest struct {
	OwnerSpaceID string `json:"ownerSpaceID"`
	AgreementID  string `json:"agreementID"`
	PartySpaceID string `json:"partySpaceID"`
}

func (r FinancialAgreementOfferReadRequest) Validate() error {
	if err := coretypes.ValidateSpaceID(coretypes.SpaceID(r.OwnerSpaceID)); err != nil {
		return err
	}
	if err := coretypes.ValidateSpaceID(coretypes.SpaceID(r.PartySpaceID)); err != nil {
		return err
	}
	if err := (entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(r.OwnerSpaceID), IDs: []string{r.AgreementID}}).Validate(); err != nil {
		return err
	}
	return nil
}

// FinancialAgreementOfferView is the deliberately narrow cross-Space offer
// view. It contains selected terms and party shares, never owner enrollment,
// contacts, assets, or arbitrary happening data.
type FinancialAgreementOfferView struct {
	OwnerSpaceID     string                                  `json:"ownerSpaceID"`
	ReportingSpaceID string                                  `json:"reportingSpaceID"`
	AgreementID      string                                  `json:"agreementID"`
	HappeningID      string                                  `json:"happeningID"`
	HappeningTitle   string                                  `json:"happeningTitle"`
	Revision         int64                                   `json:"revision"`
	TermsRevision    int64                                   `json:"termsRevision"`
	State            string                                  `json:"state"`
	Payers           []calendariusmodels.FinancialPartyShare `json:"payers"`
	Receivers        []calendariusmodels.FinancialPartyShare `json:"receivers"`
	AcceptedPrice    calendariusmodels.AcceptedPriceTerms    `json:"acceptedPrice"`
	EffectiveFromISO string                                  `json:"effectiveFromISO"`
	EffectiveToISO   string                                  `json:"effectiveToISO,omitempty"`
	// YourParty is the exact party ref the caller is authorized to confirm or
	// revoke -- either the Space party matching PartySpaceID, or the Contact
	// party the caller is the linked user of. The page uses this instead of
	// guessing which party it is.
	YourParty calendariusmodels.FinancialPartyRef `json:"yourParty"`
}

func (s *FinancialAgreementService) ReadOffer(ctx context.Context, userID string, request FinancialAgreementOfferReadRequest) (result FinancialAgreementOfferView, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(userCtx, coretypes.SpaceID(request.PartySpaceID), const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		// The runner checks membership only before the transaction: check it again here.
		if err := params.GetRecords(txCtx, tx); err != nil {
			return err
		}
		agreement := new(dbo4calendarius.FinancialAgreementDbo)
		happening := new(dbo4calendarius.HappeningDbo)
		agreementRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID), agreement)
		// The happening ID is loaded from the agreement, so load the agreement
		// first and then the exact happening in the same transaction.
		if err := tx.Get(txCtx, agreementRecord); err != nil {
			return err
		}
		// offered and confirmed are both exposed here: the counterpart UI reads a
		// confirmed agreement to offer a Revoke action, not only to accept an
		// offer. Every other state (ended, cancelled) stays not-found.
		if !agreementRecord.Exists() || agreement.OwnerSpaceID != request.OwnerSpaceID ||
			(agreement.State != calendariusmodels.FinancialAgreementStateOffered && agreement.State != calendariusmodels.FinancialAgreementStateConfirmed) {
			return ErrFinancialAgreementNotFound
		}
		yourParty, authorized, err := s.resolveFinancialAgreementCaller(txCtx, tx, userID, *agreement, request.PartySpaceID)
		if err != nil {
			return err
		}
		if !authorized {
			return facade.ErrUnauthorized
		}
		happeningRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(coretypes.SpaceID(request.OwnerSpaceID), agreement.HappeningID), happening)
		if err := tx.Get(txCtx, happeningRecord); err != nil {
			return err
		}
		if !happeningRecord.Exists() {
			return ErrFinancialAgreementNotFound
		}
		fact := financialAgreementFact(request.AgreementID, *agreement)
		if err := fact.Validate(); err != nil {
			return fmt.Errorf("invalid persisted financial agreement: %w", err)
		}
		result = FinancialAgreementOfferView{OwnerSpaceID: fact.OwnerSpaceID, ReportingSpaceID: fact.ReportingSpaceID, AgreementID: fact.AgreementID, HappeningID: fact.HappeningID, HappeningTitle: happening.Title, Revision: fact.Revision, TermsRevision: fact.TermsRevision, State: fact.State, Payers: fact.Payers, Receivers: fact.Receivers, AcceptedPrice: fact.AcceptedPrice, EffectiveFromISO: fact.EffectiveFromISO, EffectiveToISO: fact.EffectiveToISO, YourParty: yourParty}
		return nil
	})
	return result, err
}

func (s *FinancialAgreementService) Confirm(ctx context.Context, userID string, request calendariusmodels.ConfirmFinancialAgreementRequest) (result FinancialAgreementConfirmationResponse, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	return s.mutateConfirmation(ctx, userID, request, false)
}

func (s *FinancialAgreementService) Revoke(ctx context.Context, userID string, request calendariusmodels.RevokeFinancialAgreementGrantRequest) (result FinancialAgreementConfirmationResponse, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	return s.mutateConfirmation(ctx, userID, calendariusmodels.ConfirmFinancialAgreementRequest{ReportingSpaceID: request.ReportingSpaceID, OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, ExpectedRevision: request.ExpectedRevision, TermsRevision: request.TermsRevision, OperationID: request.OperationID, Party: request.Party}, true)
}

// callerHoldsParty reports whether userID holds request.Party on agreement by
// the same rules the confirmation applies below. "Not held" (including a
// resolved but different linked user) is false with no error, and the caller
// then gets the ordinary answer from the checks below, never a gate answer. A
// Contact resolver ERROR is returned and aborts the operation: it is never
// treated as "not held". resolveContact is the attempt's single memoized
// resolution, shared with the later linked-user verification.
func (s *FinancialAgreementService) callerHoldsParty(userID string, request calendariusmodels.ConfirmFinancialAgreementRequest, agreement *dbo4calendarius.FinancialAgreementDbo, resolveContact func() (string, error)) (bool, error) {
	if request.Party.SpaceID == "" || !financialAgreementHasExactParty(*agreement, request.Party) {
		return false, nil
	}
	switch request.Party.Kind {
	case calendariusmodels.FinancialPartyKindSpace:
		return request.Party.SpaceID == request.ReportingSpaceID &&
			(request.OwnerSpaceID == request.ReportingSpaceID || agreement.ReportingSpaceID == request.ReportingSpaceID), nil
	case calendariusmodels.FinancialPartyKindContact:
		if s.ContactUserResolver == nil {
			return false, nil
		}
		linkedUserID, err := resolveContact()
		if err != nil {
			return false, err
		}
		return linkedUserID != "" && linkedUserID == userID, nil
	}
	return false, nil
}

func (s *FinancialAgreementService) mutateConfirmation(ctx context.Context, userID string, request calendariusmodels.ConfirmFinancialAgreementRequest, revoke bool) (result FinancialAgreementConfirmationResponse, err error) {
	// The confirming Space is always ReportingSpaceID -- for a Space-kind
	// party that equals Party.SpaceID by construction (checked below); for a
	// Contact-kind party, Party.SpaceID is only the CONTACT's owning Space
	// (storage addressing), so membership must be checked against the
	// confirming user's own Space, chosen at confirm time.
	partySpace := coretypes.SpaceID(request.ReportingSpaceID)
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(userCtx, partySpace, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		// The runner checks membership only before the transaction: check it again here.
		if err := params.GetRecords(txCtx, tx); err != nil {
			return err
		}
		if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
			return err
		}
		agreement := new(dbo4calendarius.FinancialAgreementDbo)
		agreementRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID), agreement)
		operation := new(dbo4calendarius.FinancialAgreementOperationDbo)
		operationRecord := dbo4calendarius.NewFinancialAgreementOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, request.OperationID, operation)
		if err := tx.GetMulti(txCtx, []dalrecord.Record{agreementRecord, operationRecord}); err != nil {
			return err
		}
		// One Contact resolution per attempt, result and error kept: the holder
		// check and the later linked-user verification must see the same answer.
		var contactResolved bool
		var contactUserID string
		var contactErr error
		resolveContact := func() (string, error) {
			if !contactResolved {
				contactResolved = true
				contactUserID, contactErr = s.ContactUserResolver.ResolveContactUserID(txCtx, tx, coretypes.SpaceID(request.Party.SpaceID), request.Party.ContactID)
			}
			return contactUserID, contactErr
		}
		// The owner Space's gate is revealed only to a caller who actually holds
		// a named party of an existing agreement (the reporting-Space match for
		// a Space party, the linked-user check for a Contact party); anyone
		// else gets the ordinary not-found / party-conflict answers whatever
		// the owner Space is. The gate still precedes replay and every effect.
		if agreementRecord.Exists() && agreement.OwnerSpaceID == request.OwnerSpaceID {
			holds, holdErr := s.callerHoldsParty(userID, request, agreement, resolveContact)
			if holdErr != nil {
				return holdErr
			}
			if holds {
				if err := dal4calendarius.AuthorizeOrdinaryCalendarWrite(txCtx, tx, coretypes.SpaceID(request.OwnerSpaceID)); err != nil {
					return err
				}
			}
		}
		fingerprint := confirmationFingerprint(request, revoke)
		if operationRecord.Exists() {
			if operation.CommandVersion != confirmationCommandVersion(revoke) || operation.Fingerprint != fingerprint {
				return ErrFinancialAgreementConflict
			}
			result = FinancialAgreementConfirmationResponse{AgreementID: operation.AgreementID, Revision: operation.Revision, State: agreement.State, UpdatedAt: operation.UpdatedAt.UTC().Format(time.RFC3339)}
			return nil
		}
		if !agreementRecord.Exists() || agreement.OwnerSpaceID != request.OwnerSpaceID {
			return ErrFinancialAgreementNotFound
		}
		if agreement.Revision != request.ExpectedRevision || agreement.TermsRevision != request.TermsRevision {
			return ErrFinancialAgreementConflict
		}
		if request.Party.SpaceID == "" || !financialAgreementHasExactParty(*agreement, request.Party) {
			return ErrFinancialAgreementPartyConflict
		}
		switch request.Party.Kind {
		case calendariusmodels.FinancialPartyKindSpace:
			// A Space party's reporting Space IS its party Space -- never let
			// ReportingSpaceID name a different Space than the one authorized
			// above by RunModuleSpaceWorkerWithUserCtx(partySpace).
			if request.Party.SpaceID != request.ReportingSpaceID {
				return ErrFinancialAgreementPartyConflict
			}
			if request.OwnerSpaceID != request.ReportingSpaceID && agreement.ReportingSpaceID != request.ReportingSpaceID {
				return ErrFinancialAgreementPartyConflict
			}
		case calendariusmodels.FinancialPartyKindContact:
			// The Contact party's reporting Space is chosen at confirm time by
			// the linked user, not fixed on the agreement -- so the strict
			// ReportingSpaceID-must-equal-the-agreement's rule does not apply
			// here. Authorization instead comes from the standard
			// Contactus/Invitus userID link: the confirming user must be the
			// person that contact record resolves to.
			if s.ContactUserResolver == nil {
				return errFinancialAgreementContactResolverUnavailable
			}
			// The same single resolution as the holder check above, whose error
			// already aborted the operation; failing closed here is defensive.
			linkedUserID, resolveErr := resolveContact()
			if resolveErr != nil || linkedUserID == "" || linkedUserID != userID {
				return ErrFinancialAgreementPartyConflict
			}
		default:
			return ErrFinancialAgreementPartyConflict
		}
		if !revoke && agreement.State != calendariusmodels.FinancialAgreementStateOffered {
			return ErrFinancialAgreementConflict
		}
		if revoke && agreement.State != calendariusmodels.FinancialAgreementStateConfirmed && agreement.State != calendariusmodels.FinancialAgreementStateOffered {
			return ErrFinancialAgreementConflict
		}
		now := time.Now().UTC()
		before := snapshotPtr(true, agreement.FinancialAgreementSnapshotDbo)
		next := agreement.FinancialAgreementSnapshotDbo
		next.Confirmations = append([]dbo4calendarius.FinancialConfirmationDbo(nil), agreement.Confirmations...)
		confirmationIndex := -1
		for i := range next.Confirmations {
			if financialPartyKey(next.Confirmations[i].Party) == financialPartyKey(financialPartyRefDbo(request.Party)) {
				confirmationIndex = i
				break
			}
		}
		if revoke {
			if confirmationIndex < 0 || next.Confirmations[confirmationIndex].RevokedAt != nil {
				return ErrFinancialAgreementPartyConflict
			}
			next.Confirmations[confirmationIndex].RevokedAt = &now
			next.State = calendariusmodels.FinancialAgreementStateOffered
		} else {
			if confirmationIndex >= 0 && next.Confirmations[confirmationIndex].RevokedAt == nil {
				return ErrFinancialAgreementPartyConflict
			}
			entry := dbo4calendarius.FinancialConfirmationDbo{Party: financialPartyRefDbo(request.Party), ReportingSpaceID: request.ReportingSpaceID, TermsRevision: request.TermsRevision, ActorUserID: userID, ConfirmedAt: now}
			if confirmationIndex >= 0 {
				next.Confirmations[confirmationIndex] = entry
			} else {
				next.Confirmations = append(next.Confirmations, entry)
			}
			if financialAgreementAllPartiesConfirmed(next) {
				next.State = calendariusmodels.FinancialAgreementStateConfirmed
			} else {
				next.State = calendariusmodels.FinancialAgreementStateOffered
			}
		}
		nextRevision := agreement.Revision + 1
		nextFact := financialAgreementFact(request.AgreementID, dbo4calendarius.FinancialAgreementDbo{FinancialAgreementSnapshotDbo: next, Revision: nextRevision})
		nextFact.Revision = nextRevision
		if err := nextFact.Validate(); err != nil {
			return fmt.Errorf("resolved confirmation is invalid: %w", err)
		}
		// Firestore transactions require every read to precede every write. The
		// grant records this confirmation/revoke may touch must therefore be
		// loaded here -- before the agreement/history/operation writes below --
		// not lazily inside writeFinancialAgreementGrants/revokeFinancialAgreementGrants,
		// which used to Get each grant record AFTER those writes had already
		// happened and failed with "read after write in transaction" the moment
		// a cross-Space confirmation actually reached the confirmed state.
		var grants financialAgreementGrantRecords
		var loadErr error
		if next.State == calendariusmodels.FinancialAgreementStateConfirmed || (revoke && next.State != calendariusmodels.FinancialAgreementStateConfirmed) {
			grants, loadErr = loadFinancialAgreementGrantRecords(txCtx, tx, request.OwnerSpaceID, request.AgreementID, next)
			if loadErr != nil {
				return loadErr
			}
		}
		nextDbo := *agreement
		nextDbo.FinancialAgreementSnapshotDbo = next
		nextDbo.Revision = nextRevision
		nextDbo.UpdatedAt, nextDbo.UpdatedBy = now, userID
		if err := tx.Set(txCtx, dalrecord.NewRecordWithData(agreementRecord.Key(), &nextDbo)); err != nil {
			return err
		}
		history := &dbo4calendarius.FinancialAgreementRevisionDbo{Revision: nextRevision, Before: before, After: snapshotPtr(true, next), ActorUserID: userID, At: now, OperationID: request.OperationID}
		if err := tx.Insert(txCtx, dbo4calendarius.NewFinancialAgreementRevisionRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, nextRevision, history)); err != nil {
			return err
		}
		if err := tx.Insert(txCtx, dbo4calendarius.NewFinancialAgreementOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, request.OperationID, &dbo4calendarius.FinancialAgreementOperationDbo{CommandVersion: confirmationCommandVersion(revoke), Fingerprint: fingerprint, AgreementID: request.AgreementID, Revision: nextRevision, UpdatedAt: now})); err != nil {
			return err
		}
		if next.State == calendariusmodels.FinancialAgreementStateConfirmed {
			if err := writeFinancialAgreementGrants(txCtx, tx, grants, next, userID, now); err != nil {
				return err
			}
		} else if revoke {
			if err := revokeFinancialAgreementGrants(txCtx, tx, grants, now); err != nil {
				return err
			}
		}
		result = FinancialAgreementConfirmationResponse{AgreementID: request.AgreementID, Revision: nextRevision, State: next.State, UpdatedAt: now.Format(time.RFC3339)}
		return nil
	})
	return result, err
}

func confirmationCommandVersion(revoke bool) int {
	if revoke {
		return financialAgreementRevokeCommandVersion
	}
	return financialAgreementConfirmCommandVersion
}

func confirmationFingerprint(request calendariusmodels.ConfirmFinancialAgreementRequest, revoke bool) string {
	b, _ := json.Marshal(struct {
		Revoke  bool
		Request calendariusmodels.ConfirmFinancialAgreementRequest
	}{revoke, request})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func financialPartyRefDbo(value calendariusmodels.FinancialPartyRef) dbo4calendarius.FinancialPartyRefDbo {
	return dbo4calendarius.FinancialPartyRefDbo{Kind: value.Kind, SpaceID: value.SpaceID, ContactID: value.ContactID}
}

func financialPartyKey(value dbo4calendarius.FinancialPartyRefDbo) string {
	return value.Kind + "\x00" + value.SpaceID + "\x00" + value.ContactID
}

func financialAgreementHasExactParty(value dbo4calendarius.FinancialAgreementDbo, party calendariusmodels.FinancialPartyRef) bool {
	key := financialPartyKey(financialPartyRefDbo(party))
	for _, side := range [][]dbo4calendarius.FinancialPartyShareDbo{value.Payers, value.Receivers} {
		for _, share := range side {
			if financialPartyKey(share.Party) == key {
				return true
			}
		}
	}
	return false
}

func financialAgreementHasSpaceParty(value dbo4calendarius.FinancialAgreementDbo, spaceID string) bool {
	return financialAgreementHasExactParty(value, calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: spaceID})
}

// resolveFinancialAgreementCaller authorizes a ReadOffer caller: either a
// member of a Space party's Space (partySpaceID, already proven by the
// enclosing RunModuleSpaceWorkerWithUserCtx), or the linked user (standard
// Contactus/Invitus userID link) of a Contact party -- checked here since
// ReadOffer accepts any of the agreement's Contact parties, not just one
// pre-selected by the caller. It returns the exact party the caller may act
// on, so the page never has to guess it.
func (s *FinancialAgreementService) resolveFinancialAgreementCaller(ctx context.Context, reader dal.ReadSession, userID string, agreement dbo4calendarius.FinancialAgreementDbo, partySpaceID string) (calendariusmodels.FinancialPartyRef, bool, error) {
	if financialAgreementHasSpaceParty(agreement, partySpaceID) {
		return calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: partySpaceID}, true, nil
	}
	if s.ContactUserResolver == nil {
		return calendariusmodels.FinancialPartyRef{}, false, nil
	}
	for _, side := range [][]dbo4calendarius.FinancialPartyShareDbo{agreement.Payers, agreement.Receivers} {
		for _, share := range side {
			if share.Party.Kind != calendariusmodels.FinancialPartyKindContact {
				continue
			}
			linkedUserID, err := s.ContactUserResolver.ResolveContactUserID(ctx, reader, coretypes.SpaceID(share.Party.SpaceID), share.Party.ContactID)
			if err != nil {
				return calendariusmodels.FinancialPartyRef{}, false, err
			}
			if linkedUserID != "" && linkedUserID == userID {
				return calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: share.Party.SpaceID, ContactID: share.Party.ContactID}, true, nil
			}
		}
	}
	return calendariusmodels.FinancialPartyRef{}, false, nil
}

func financialAgreementAllPartiesConfirmed(value dbo4calendarius.FinancialAgreementSnapshotDbo) bool {
	confirmed := map[string]bool{}
	for _, item := range value.Confirmations {
		if item.RevokedAt == nil {
			confirmed[financialPartyKey(item.Party)] = true
		}
	}
	for _, side := range [][]dbo4calendarius.FinancialPartyShareDbo{value.Payers, value.Receivers} {
		for _, share := range side {
			if !confirmed[financialPartyKey(share.Party)] {
				return false
			}
		}
	}
	return true
}

// financialAgreementGrantTarget is one reporting Space and the exact party
// ref (Space or Contact) it holds its grant for.
type financialAgreementGrantTarget struct {
	spaceID string
	party   dbo4calendarius.FinancialPartyRefDbo
}

// financialAgreementGrantRecords is every party's grant record for one
// agreement, pre-loaded (Get) before any write happens in the enclosing
// transaction -- Firestore transactions require all reads to precede all
// writes, so this cannot be interleaved with the agreement/history/operation
// writes that surround it in mutateConfirmation.
type financialAgreementGrantRecords struct {
	ownerSpaceID string
	agreementID  string
	targets      []financialAgreementGrantTarget
	records      map[string]dalrecord.Record
}

// financialAgreementConfirmedReportingSpace returns the reporting Space a
// party's confirmation (active or just-revoked) recorded, or "" if that
// party never confirmed. RevokedAt is deliberately NOT checked here: a grant
// target list must still resolve the just-revoked party so its own grant
// record gets revoked too (writeFinancialAgreementGrants is only ever called
// while every party is actively confirmed, so this never over-grants).
func financialAgreementConfirmedReportingSpace(confirmations []dbo4calendarius.FinancialConfirmationDbo, party dbo4calendarius.FinancialPartyRefDbo) string {
	key := financialPartyKey(party)
	for _, confirmation := range confirmations {
		if financialPartyKey(confirmation.Party) == key {
			return confirmation.ReportingSpaceID
		}
	}
	return ""
}

// financialAgreementGrantTargets derives every reporting Space that should
// hold a grant once the agreement is confirmed: every Space party (by its own
// SpaceID) and every Contact party that has an unrevoked confirmation naming
// the reporting Space it confirmed from.
func financialAgreementGrantTargets(value dbo4calendarius.FinancialAgreementSnapshotDbo) []financialAgreementGrantTarget {
	seen := map[string]struct{}{}
	targets := make([]financialAgreementGrantTarget, 0, 2)
	for _, side := range [][]dbo4calendarius.FinancialPartyShareDbo{value.Payers, value.Receivers} {
		for _, share := range side {
			switch share.Party.Kind {
			case calendariusmodels.FinancialPartyKindSpace:
				if _, exists := seen[share.Party.SpaceID]; !exists {
					seen[share.Party.SpaceID] = struct{}{}
					targets = append(targets, financialAgreementGrantTarget{spaceID: share.Party.SpaceID, party: share.Party})
				}
			case calendariusmodels.FinancialPartyKindContact:
				reportingSpaceID := financialAgreementConfirmedReportingSpace(value.Confirmations, share.Party)
				if reportingSpaceID == "" {
					continue
				}
				if _, exists := seen[reportingSpaceID]; !exists {
					seen[reportingSpaceID] = struct{}{}
					targets = append(targets, financialAgreementGrantTarget{spaceID: reportingSpaceID, party: share.Party})
				}
			}
		}
	}
	return targets
}

func loadFinancialAgreementGrantRecords(ctx context.Context, tx dal.ReadwriteTransaction, ownerSpaceID, agreementID string, value dbo4calendarius.FinancialAgreementSnapshotDbo) (financialAgreementGrantRecords, error) {
	targets := financialAgreementGrantTargets(value)
	if len(targets) == 0 {
		return financialAgreementGrantRecords{ownerSpaceID: ownerSpaceID, agreementID: agreementID, records: map[string]dalrecord.Record{}}, nil
	}
	// Load every target's owning policy before any grant or agreement write.
	// This also covers ordinary cross-space confirmation/revocation projections.
	if err := dal4calendarius.AuthorizeOrdinaryCalendarWrite(ctx, tx, coretypes.SpaceID(ownerSpaceID)); err != nil {
		return financialAgreementGrantRecords{}, err
	}
	for _, target := range targets {
		if err := dal4calendarius.AuthorizeOrdinaryCalendarWrite(ctx, tx, coretypes.SpaceID(target.spaceID)); err != nil {
			return financialAgreementGrantRecords{}, err
		}
	}
	result := financialAgreementGrantRecords{ownerSpaceID: ownerSpaceID, agreementID: agreementID, targets: targets, records: make(map[string]dalrecord.Record, len(targets))}
	multiGet := make([]dalrecord.Record, len(targets))
	for i, target := range targets {
		grant := new(dbo4calendarius.FinancialAgreementGrantDbo)
		record := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementGrantKey(coretypes.SpaceID(target.spaceID), ownerSpaceID, agreementID), grant)
		multiGet[i] = record
		result.records[target.spaceID] = record
	}
	if err := tx.GetMulti(ctx, multiGet); err != nil && !dalrecord.IsNotFound(err) {
		return result, err
	}
	return result, nil
}

func writeFinancialAgreementGrants(ctx context.Context, tx dal.ReadwriteTransaction, grants financialAgreementGrantRecords, value dbo4calendarius.FinancialAgreementSnapshotDbo, actor string, now time.Time) error {
	for _, target := range grants.targets {
		record := grants.records[target.spaceID]
		grant := &dbo4calendarius.FinancialAgreementGrantDbo{OwnerSpaceID: grants.ownerSpaceID, AgreementID: grants.agreementID, ReportingSpaceID: target.spaceID, TermsRevision: value.TermsRevision, Party: target.party, GrantedAt: now, GrantedBy: actor}
		next := dalrecord.NewRecordWithData(record.Key(), grant)
		if record.Exists() {
			if err := tx.Set(ctx, next); err != nil {
				return err
			}
		} else if err := tx.Insert(ctx, next); err != nil {
			return err
		}
	}
	return nil
}

func revokeFinancialAgreementGrants(ctx context.Context, tx dal.ReadwriteTransaction, grants financialAgreementGrantRecords, now time.Time) error {
	for _, target := range grants.targets {
		record := grants.records[target.spaceID]
		if !record.Exists() {
			continue
		}
		grant := record.Data().(*dbo4calendarius.FinancialAgreementGrantDbo)
		grant.RevokedAt = &now
		if err := tx.Set(ctx, record); err != nil {
			return err
		}
	}
	return nil
}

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
}

func (s *FinancialAgreementService) ReadOffer(ctx context.Context, userID string, request FinancialAgreementOfferReadRequest) (result FinancialAgreementOfferView, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(userCtx, coretypes.SpaceID(request.PartySpaceID), const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, _ *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		agreement := new(dbo4calendarius.FinancialAgreementDbo)
		happening := new(dbo4calendarius.HappeningDbo)
		agreementRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID), agreement)
		happeningRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(coretypes.SpaceID(request.OwnerSpaceID), ""), happening)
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
		if !financialAgreementHasSpaceParty(*agreement, request.PartySpaceID) {
			return facade.ErrUnauthorized
		}
		happeningRecord = dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(coretypes.SpaceID(request.OwnerSpaceID), agreement.HappeningID), happening)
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
		result = FinancialAgreementOfferView{OwnerSpaceID: fact.OwnerSpaceID, ReportingSpaceID: fact.ReportingSpaceID, AgreementID: fact.AgreementID, HappeningID: fact.HappeningID, HappeningTitle: happening.Title, Revision: fact.Revision, TermsRevision: fact.TermsRevision, State: fact.State, Payers: fact.Payers, Receivers: fact.Receivers, AcceptedPrice: fact.AcceptedPrice, EffectiveFromISO: fact.EffectiveFromISO, EffectiveToISO: fact.EffectiveToISO}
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

func (s *FinancialAgreementService) mutateConfirmation(ctx context.Context, userID string, request calendariusmodels.ConfirmFinancialAgreementRequest, revoke bool) (result FinancialAgreementConfirmationResponse, err error) {
	partySpace := coretypes.SpaceID(request.Party.SpaceID)
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(userCtx, partySpace, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, _ *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		agreement := new(dbo4calendarius.FinancialAgreementDbo)
		agreementRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID), agreement)
		operation := new(dbo4calendarius.FinancialAgreementOperationDbo)
		operationRecord := dbo4calendarius.NewFinancialAgreementOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, request.OperationID, operation)
		if err := tx.GetMulti(txCtx, []dalrecord.Record{agreementRecord, operationRecord}); err != nil {
			return err
		}
		fingerprint, err := confirmationFingerprint(request, revoke)
		if err != nil {
			return err
		}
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
		if request.Party.Kind != calendariusmodels.FinancialPartyKindSpace || request.Party.SpaceID == "" || !financialAgreementHasExactParty(*agreement, request.Party) {
			return ErrFinancialAgreementPartyConflict
		}
		if request.OwnerSpaceID != request.ReportingSpaceID && agreement.ReportingSpaceID != request.ReportingSpaceID {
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
			entry := dbo4calendarius.FinancialConfirmationDbo{Party: financialPartyRefDbo(request.Party), TermsRevision: request.TermsRevision, ActorUserID: userID, ConfirmedAt: now}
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

func confirmationFingerprint(request calendariusmodels.ConfirmFinancialAgreementRequest, revoke bool) (string, error) {
	b, err := json.Marshal(struct {
		Revoke  bool
		Request calendariusmodels.ConfirmFinancialAgreementRequest
	}{revoke, request})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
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

// financialAgreementGrantRecords is every Space party's grant record for one
// agreement, pre-loaded (Get) before any write happens in the enclosing
// transaction -- Firestore transactions require all reads to precede all
// writes, so this cannot be interleaved with the agreement/history/operation
// writes that surround it in mutateConfirmation.
type financialAgreementGrantRecords struct {
	ownerSpaceID string
	agreementID  string
	spaceIDs     []string
	records      map[string]dalrecord.Record
}

func financialAgreementGrantSpaces(value dbo4calendarius.FinancialAgreementSnapshotDbo) []string {
	seen := map[string]struct{}{}
	spaceIDs := make([]string, 0, 2)
	for _, side := range [][]dbo4calendarius.FinancialPartyShareDbo{value.Payers, value.Receivers} {
		for _, share := range side {
			if share.Party.Kind == calendariusmodels.FinancialPartyKindSpace {
				if _, exists := seen[share.Party.SpaceID]; !exists {
					seen[share.Party.SpaceID] = struct{}{}
					spaceIDs = append(spaceIDs, share.Party.SpaceID)
				}
			}
		}
	}
	return spaceIDs
}

func loadFinancialAgreementGrantRecords(ctx context.Context, tx dal.ReadwriteTransaction, ownerSpaceID, agreementID string, value dbo4calendarius.FinancialAgreementSnapshotDbo) (financialAgreementGrantRecords, error) {
	spaceIDs := financialAgreementGrantSpaces(value)
	result := financialAgreementGrantRecords{ownerSpaceID: ownerSpaceID, agreementID: agreementID, spaceIDs: spaceIDs, records: make(map[string]dalrecord.Record, len(spaceIDs))}
	multiGet := make([]dalrecord.Record, len(spaceIDs))
	for i, spaceID := range spaceIDs {
		grant := new(dbo4calendarius.FinancialAgreementGrantDbo)
		record := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementGrantKey(coretypes.SpaceID(spaceID), ownerSpaceID, agreementID), grant)
		multiGet[i] = record
		result.records[spaceID] = record
	}
	if len(multiGet) == 0 {
		return result, nil
	}
	if err := tx.GetMulti(ctx, multiGet); err != nil && !dalrecord.IsNotFound(err) {
		return result, err
	}
	return result, nil
}

func writeFinancialAgreementGrants(ctx context.Context, tx dal.ReadwriteTransaction, grants financialAgreementGrantRecords, value dbo4calendarius.FinancialAgreementSnapshotDbo, actor string, now time.Time) error {
	for _, spaceID := range grants.spaceIDs {
		record := grants.records[spaceID]
		grant := &dbo4calendarius.FinancialAgreementGrantDbo{OwnerSpaceID: grants.ownerSpaceID, AgreementID: grants.agreementID, ReportingSpaceID: spaceID, TermsRevision: value.TermsRevision, GrantedAt: now, GrantedBy: actor}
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
	for _, spaceID := range grants.spaceIDs {
		record := grants.records[spaceID]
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

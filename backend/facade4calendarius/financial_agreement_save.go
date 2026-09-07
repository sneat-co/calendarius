package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
)

const financialAgreementSaveCommandVersion = 1

var (
	ErrFinancialAgreementConflict       = errors.New("financial agreement conflict")
	ErrFinancialAgreementNotFound       = errors.New("financial agreement not found")
	ErrFinancialAgreementInvalidRequest = errors.New("invalid financial agreement request")
)

type FinancialAgreementService struct {
	db                  dal.DB
	ContactReferences   entityreferences.Validator
	AssetReferences     entityreferences.Validator
	ContactUserResolver FinancialAgreementContactUserResolver
}

var defaultFinancialAgreementContactReferences, defaultFinancialAgreementAssetReferences entityreferences.Validator

// ConfigureFinancialAgreementReferenceValidators is composition-only startup
// wiring. Contactus and Assetus retain ownership of their existence checks.
func ConfigureFinancialAgreementReferenceValidators(contacts, assets entityreferences.Validator) {
	defaultFinancialAgreementContactReferences, defaultFinancialAgreementAssetReferences = contacts, assets
}

func NewFinancialAgreementService(db dal.DB) *FinancialAgreementService {
	if db == nil {
		panic("FinancialAgreementService requires a DAL database")
	}
	return &FinancialAgreementService{db: db, ContactReferences: defaultFinancialAgreementContactReferences, AssetReferences: defaultFinancialAgreementAssetReferences, ContactUserResolver: defaultFinancialAgreementContactUserResolver}
}

func (s *FinancialAgreementService) Save(ctx context.Context, userID string, request calendariusmodels.SaveFinancialAgreementRequest) (result calendariusmodels.SaveFinancialAgreementResponse, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, fmt.Errorf("%w: %v", ErrFinancialAgreementInvalidRequest, err)
	}
	// Recorded external agreements are deliberately restricted to one Space.
	// Cross-Space offers are allowed only as the unconfirmed source-owned terms;
	// confirmation is a separate party-authorized command.
	if request.State == calendariusmodels.FinancialAgreementStateRecordedExternal && request.OwnerSpaceID != request.ReportingSpaceID {
		return result, fmt.Errorf("%w: cross-Space recorded agreement requires confirmation grant", ErrFinancialAgreementInvalidRequest)
	}
	if request.State == calendariusmodels.FinancialAgreementStateOffered && request.OwnerSpaceID != request.ReportingSpaceID {
		for _, side := range [][]calendariusmodels.FinancialPartyWeight{request.Payers, request.Receivers} {
			for _, party := range side {
				if party.Party.Kind != calendariusmodels.FinancialPartyKindSpace {
					return result, fmt.Errorf("%w: cross-Space offers support Space parties only", ErrFinancialAgreementInvalidRequest)
				}
			}
		}
	}
	fingerprint, err := financialAgreementFingerprint(request)
	if err != nil {
		return result, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	happeningRequest := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID)}, HappeningID: request.HappeningID}
	err = dal4calendarius.RunHappeningSpaceWorker(userCtx, happeningRequest, func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		current := &dbo4calendarius.FinancialAgreementDbo{}
		currentRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID), current)
		receipt := &dbo4calendarius.FinancialAgreementOperationDbo{}
		receiptRecord := dbo4calendarius.NewFinancialAgreementOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, request.OperationID, receipt)
		enrollment := &dbo4calendarius.FinancialAgreementEnrollmentDbo{}
		enrollmentRecord := dbo4calendarius.NewFinancialAgreementEnrollmentRecord(coretypes.SpaceID(request.OwnerSpaceID), request.EnrollmentID, enrollment)
		if getErr := params.GetRecords(txCtx, tx, currentRecord, receiptRecord, enrollmentRecord); getErr != nil {
			return getErr
		}
		if receiptRecord.Exists() {
			if receipt.CommandVersion != financialAgreementSaveCommandVersion || receipt.Fingerprint != fingerprint {
				return ErrFinancialAgreementConflict
			}
			result = calendariusmodels.SaveFinancialAgreementResponse{AgreementID: receipt.AgreementID, Revision: receipt.Revision, UpdatedAt: receipt.UpdatedAt.UTC().Format(time.RFC3339)}
			return nil
		}
		if !params.Happening.Record.Exists() {
			return ErrFinancialAgreementNotFound
		}
		if currentRecord.Exists() && current.Revision != request.ExpectedRevision || !currentRecord.Exists() && request.ExpectedRevision != 0 {
			return ErrFinancialAgreementConflict
		}
		if currentRecord.Exists() && (current.State == calendariusmodels.FinancialAgreementStateConfirmed || current.State == calendariusmodels.FinancialAgreementStateEnded || current.State == calendariusmodels.FinancialAgreementStateCancelled) {
			return ErrFinancialAgreementConflict
		}
		if currentRecord.Exists() && (current.EnrollmentID != request.EnrollmentID || current.HappeningID != request.HappeningID || current.OwnerSpaceID != request.OwnerSpaceID) {
			return ErrFinancialAgreementConflict
		}
		if !enrollmentRecord.Exists() || enrollment.IdentityStatus != financialEnrollmentIdentityVerified || enrollment.HappeningID != request.HappeningID {
			return fmt.Errorf("%w: agreement requires a verified enrollment", ErrFinancialAgreementInvalidRequest)
		}
		if err = s.validateAgreementReferences(txCtx, tx, request); err != nil {
			return err
		}
		if err = reserveAgreementInterval(enrollment, request); err != nil {
			return err
		}
		price := params.Happening.Data.GetPriceByID(request.PriceID)
		if price == nil || params.Happening.Data.PriceRevision != request.ExpectedPriceRevision {
			return ErrFinancialAgreementConflict
		}
		total := int64(price.Amount.Value)
		if total <= 0 || request.Quantity > calendariusmodels.MaxJavaScriptSafeInteger/total {
			return fmt.Errorf("%w: no-charge or unsafe agreement price is unsupported", ErrFinancialAgreementInvalidRequest)
		}
		total *= request.Quantity
		payers, err := allocateFinancialPartyWeights(total, request.Payers)
		if err != nil {
			return err
		}
		receivers, err := allocateFinancialPartyWeights(total, request.Receivers)
		if err != nil {
			return err
		}
		contacts, err := allocateFinancialAttributionWeights(reportingShare(request.ReportingSpaceID, request.ReportingSpaceSide, payers, receivers), request.ContactAttributions)
		if err != nil {
			return err
		}
		assets, err := allocateFinancialAttributionWeights(reportingShare(request.ReportingSpaceID, request.ReportingSpaceSide, payers, receivers), request.AssetAttributions)
		if err != nil {
			return err
		}
		now, revision := params.Started.UTC(), request.ExpectedRevision+1
		before := snapshotPtr(currentRecord.Exists(), current.FinancialAgreementSnapshotDbo)
		snapshot := agreementSnapshot(request, params.Happening.Data.PriceRevision, price, payers, receivers, contacts, assets)
		next := &dbo4calendarius.FinancialAgreementDbo{FinancialAgreementSnapshotDbo: snapshot, Revision: revision, CreatedAt: now, CreatedBy: userID, UpdatedAt: now, UpdatedBy: userID}
		if currentRecord.Exists() {
			next.CreatedAt, next.CreatedBy = current.CreatedAt, current.CreatedBy
		}
		if err = financialAgreementFact(request.AgreementID, *next).Validate(); err != nil {
			return fmt.Errorf("resolved agreement is invalid: %w", err)
		}
		history := &dbo4calendarius.FinancialAgreementRevisionDbo{Revision: revision, Before: before, After: snapshotPtr(true, snapshot), ActorUserID: userID, At: now, Reason: request.Reason, OperationID: request.OperationID}
		operation := &dbo4calendarius.FinancialAgreementOperationDbo{CommandVersion: financialAgreementSaveCommandVersion, Fingerprint: fingerprint, AgreementID: request.AgreementID, Revision: revision, UpdatedAt: now}
		if currentRecord.Exists() {
			err = tx.Set(txCtx, dalrecord.NewRecordWithData(currentRecord.Key(), next))
		} else {
			err = tx.Insert(txCtx, dalrecord.NewRecordWithData(currentRecord.Key(), next))
		}
		if err != nil {
			return err
		}
		if err = tx.Insert(txCtx, dbo4calendarius.NewFinancialAgreementRevisionRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, revision, history)); err != nil {
			return err
		}
		if err = tx.Insert(txCtx, dbo4calendarius.NewFinancialAgreementOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID, request.OperationID, operation)); err != nil {
			return err
		}
		if enrollmentRecord.Exists() {
			err = tx.Set(txCtx, dbo4calendarius.NewFinancialAgreementEnrollmentRecord(coretypes.SpaceID(request.OwnerSpaceID), request.EnrollmentID, enrollment))
		} else {
			err = tx.Insert(txCtx, dbo4calendarius.NewFinancialAgreementEnrollmentRecord(coretypes.SpaceID(request.OwnerSpaceID), request.EnrollmentID, enrollment))
		}
		if err != nil {
			return err
		}
		result = calendariusmodels.SaveFinancialAgreementResponse{AgreementID: request.AgreementID, Revision: revision, UpdatedAt: now.Format(time.RFC3339)}
		return nil
	})
	return result, err
}

func reserveAgreementInterval(index *dbo4calendarius.FinancialAgreementEnrollmentDbo, request calendariusmodels.SaveFinancialAgreementRequest) error {
	if index.HappeningID != "" && index.HappeningID != request.HappeningID {
		return ErrFinancialAgreementConflict
	}
	index.HappeningID = request.HappeningID
	next := make([]dbo4calendarius.FinancialAgreementEnrollmentSelectionDbo, 0, len(index.Selections)+1)
	for _, existing := range index.Selections {
		if existing.AgreementID == request.AgreementID {
			continue
		}
		if intervalsOverlap(existing.EffectiveFromISO, existing.EffectiveToISO, request.EffectiveFromISO, request.EffectiveToISO) {
			return ErrFinancialAgreementConflict
		}
		next = append(next, existing)
	}
	if len(next) >= 64 {
		return fmt.Errorf("enrollment agreement selection limit reached")
	}
	index.Selections = append(next, dbo4calendarius.FinancialAgreementEnrollmentSelectionDbo{AgreementID: request.AgreementID, EffectiveFromISO: request.EffectiveFromISO, EffectiveToISO: request.EffectiveToISO})
	return nil
}

func (s *FinancialAgreementService) validateAgreementReferences(ctx context.Context, reader dal.ReadSession, request calendariusmodels.SaveFinancialAgreementRequest) error {
	contacts := map[string]struct{}{}
	for _, side := range [][]calendariusmodels.FinancialPartyWeight{request.Payers, request.Receivers} {
		for _, value := range side {
			if value.Party.Kind == calendariusmodels.FinancialPartyKindContact {
				if value.Party.SpaceID != request.OwnerSpaceID {
					return fmt.Errorf("financial party contact is outside owner Space")
				}
				contacts[value.Party.ContactID] = struct{}{}
			}
		}
	}
	for _, value := range request.ContactAttributions {
		contacts[value.ID] = struct{}{}
	}
	contactIDs := sortedReferenceIDs(contacts)
	assetSet := map[string]struct{}{}
	for _, value := range request.AssetAttributions {
		assetSet[value.ID] = struct{}{}
	}
	assetIDs := sortedReferenceIDs(assetSet)
	if len(contactIDs) > 0 {
		if s.ContactReferences == nil {
			return fmt.Errorf("contactus reference validator is unavailable")
		}
		if err := s.ContactReferences.ValidateExisting(ctx, reader, entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID), IDs: contactIDs}); err != nil {
			return err
		}
	}
	if len(assetIDs) > 0 {
		if s.AssetReferences == nil {
			return fmt.Errorf("assetus reference validator is unavailable")
		}
		if err := s.AssetReferences.ValidateExisting(ctx, reader, entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID), IDs: assetIDs}); err != nil {
			return err
		}
	}
	return nil
}

func sortedReferenceIDs(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for id := range values {
		result = append(result, id)
	}
	sort.Strings(result)
	return result
}

func intervalsOverlap(aStart, aEnd, bStart, bEnd string) bool {
	return (aEnd == "" || bStart <= aEnd) && (bEnd == "" || aStart <= bEnd)
}

func financialAgreementFingerprint(request calendariusmodels.SaveFinancialAgreementRequest) (string, error) {
	payload := struct {
		Version int                                             `json:"version"`
		Request calendariusmodels.SaveFinancialAgreementRequest `json:"request"`
	}{financialAgreementSaveCommandVersion, request}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func snapshotPtr(ok bool, value dbo4calendarius.FinancialAgreementSnapshotDbo) *dbo4calendarius.FinancialAgreementSnapshotDbo {
	if !ok {
		return nil
	}
	copy := value
	return &copy
}

func reportingShare(spaceID, side string, payers, receivers []calendariusmodels.FinancialPartyShare) int64 {
	rows := payers
	if side == calendariusmodels.FinancialAgreementSideReceiver {
		rows = receivers
	}
	for _, row := range rows {
		if row.Party.Kind == calendariusmodels.FinancialPartyKindSpace && row.Party.SpaceID == spaceID {
			return row.AmountMinor
		}
	}
	return 0
}

func agreementSnapshot(request calendariusmodels.SaveFinancialAgreementRequest, priceRevision int64, price *dbo4calendarius.HappeningPrice, payers, receivers []calendariusmodels.FinancialPartyShare, contacts, assets []calendariusmodels.FinancialAttribution) dbo4calendarius.FinancialAgreementSnapshotDbo {
	toParties := func(values []calendariusmodels.FinancialPartyShare) []dbo4calendarius.FinancialPartyShareDbo {
		result := make([]dbo4calendarius.FinancialPartyShareDbo, len(values))
		for i, value := range values {
			result[i] = dbo4calendarius.FinancialPartyShareDbo{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: value.Party.Kind, SpaceID: value.Party.SpaceID, ContactID: value.Party.ContactID}, AmountMinor: value.AmountMinor}
		}
		return result
	}
	toAttributions := func(values []calendariusmodels.FinancialAttribution) []dbo4calendarius.FinancialAttributionDbo {
		result := make([]dbo4calendarius.FinancialAttributionDbo, len(values))
		for i, value := range values {
			result[i] = dbo4calendarius.FinancialAttributionDbo{ID: value.ID, AmountMinor: value.AmountMinor}
		}
		return result
	}
	reporting := reportingShare(request.ReportingSpaceID, request.ReportingSpaceSide, payers, receivers)
	return dbo4calendarius.FinancialAgreementSnapshotDbo{OwnerSpaceID: request.OwnerSpaceID, ReportingSpaceID: request.ReportingSpaceID, EnrollmentID: request.EnrollmentID, HappeningID: request.HappeningID, TermsRevision: request.ExpectedRevision + 1, State: request.State, ReportingSpaceSide: request.ReportingSpaceSide, ReportingAmountMinor: reporting, Payers: toParties(payers), Receivers: toParties(receivers), ContactAttributions: toAttributions(contacts), AssetAttributions: toAttributions(assets), AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{PriceID: request.PriceID, PriceRevision: priceRevision, AmountMinor: int64(price.Amount.Value), Currency: string(price.Amount.Currency), Quantity: request.Quantity, TermUnit: string(price.Term.Unit), TermLength: int64(price.Term.Length)}, EffectiveFromISO: request.EffectiveFromISO, EffectiveToISO: request.EffectiveToISO, ExternallyRecorded: request.State == calendariusmodels.FinancialAgreementStateRecordedExternal, Confirmations: []dbo4calendarius.FinancialConfirmationDbo{}}
}

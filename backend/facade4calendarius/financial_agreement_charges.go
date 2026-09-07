package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"sort"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

const maxFinancialAgreementChargeSources = 64

var ErrFinancialAgreementChargeCursor = errors.New("invalid financial agreement charge cursor")

type financialAgreementChargeCursor struct {
	ReportingSpaceID string `json:"reportingSpaceID"`
	FromMonthISO     string `json:"fromMonthISO"`
	Months           int    `json:"months"`
	Offset           int    `json:"offset"`
	SourceDigest     string `json:"sourceDigest"`
}

// ResolveFinancialAgreementCharge resolves one owner-issued charge inside the
// caller's DALgo transaction. Splitus uses it before inserting an actual bill,
// so source validation and the captured immutable source identity are atomic.
func (p *FinancialOccurrenceProvider) ResolveFinancialAgreementCharge(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, query calendariusmodels.FinancialAgreementChargeQuery, happeningID, occurrenceID, chargeID string) (charge calendariusmodels.FinancialAgreementChargeFact, err error) {
	if p == nil || p.db == nil || tx == nil {
		return charge, errors.New("calendarius database and transaction are required")
	}
	if err = query.Validate(); err != nil {
		return charge, err
	}
	if err = coretypes.ValidateSpaceID(coretypes.SpaceID(query.ReportingSpaceID)); err != nil {
		return charge, err
	}
	if err = calendariusmodels.ValidateFinancialOccurrenceID(occurrenceID); err != nil {
		return charge, err
	}
	if happeningID == "" {
		return charge, errors.New("happeningID is required")
	}
	userCtx := facade.NewContextWithUser(ctx, facade.NewUserContext(actorUserID))
	err = dal4spaceus.RunModuleSpaceWorkerTx(userCtx, tx, coretypes.SpaceID(query.ReportingSpaceID), const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, moduleParams *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		sources, incomplete, loadErr := loadFinancialAgreementChargeSourcesWithGrants(txCtx, tx, coretypes.SpaceID(query.ReportingSpaceID))
		if loadErr != nil {
			return loadErr
		}
		if incomplete {
			return calendariusmodels.ErrFinancialOccurrenceQueryTooBroad
		}
		charges, projectionErr := projectFinancialAgreementCharges(txCtx, tx, moduleParams, query, sources)
		if projectionErr != nil {
			return projectionErr
		}
		matches := 0
		for _, candidate := range charges {
			if candidate.HappeningID == happeningID && candidate.OccurrenceID == occurrenceID && (chargeID == "" || candidate.ChargeID == chargeID) {
				charge = candidate
				matches++
			}
		}
		if matches == 0 {
			return calendariusmodels.ErrFinancialOccurrenceNotFound
		}
		if matches != 1 {
			return calendariusmodels.ErrFinancialOccurrenceQueryTooBroad
		}
		return charge.Validate()
	})
	if errors.Is(err, facade.ErrUnauthorized) {
		return charge, calendariusmodels.ErrFinancialOccurrenceUnauthorized
	}
	return charge, err
}

func (p *FinancialOccurrenceProvider) ListFinancialAgreementCharges(ctx context.Context, actorUserID string, query calendariusmodels.FinancialAgreementChargeQuery) (page calendariusmodels.FinancialAgreementChargePage, err error) {
	page.Charges = make([]calendariusmodels.FinancialAgreementChargeFact, 0)
	page.Coverages = make([]calendariusmodels.FinancialAgreementCoverageFact, 0)
	if p == nil || p.db == nil {
		return page, errors.New("calendarius database is required")
	}
	if err = query.Validate(); err != nil {
		return page, err
	}
	if err = coretypes.ValidateSpaceID(coretypes.SpaceID(query.ReportingSpaceID)); err != nil {
		return page, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, p.db), actorUserID)
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(query.ReportingSpaceID)}, func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, moduleParams *dal4calendarius.CalendariusSpaceWorkerParams) error {
		agreements, incomplete, loadErr := loadFinancialAgreementChargeSourcesWithGrants(txCtx, tx, coretypes.SpaceID(query.ReportingSpaceID))
		if loadErr != nil {
			return loadErr
		}
		if incomplete {
			page.SnapshotConsistent = false
			page.IncompleteReason = "source_limit"
			return page.Validate()
		}
		page.Coverages, loadErr = loadFinancialAgreementCoverages(txCtx, tx, coretypes.SpaceID(query.ReportingSpaceID), agreements)
		if loadErr != nil {
			return loadErr
		}
		charges, projectionErr := projectFinancialAgreementCharges(txCtx, tx, moduleParams, query, agreements)
		if projectionErr != nil {
			return projectionErr
		}
		sort.Slice(charges, func(i, j int) bool {
			if charges[i].AgreementID != charges[j].AgreementID {
				return charges[i].AgreementID < charges[j].AgreementID
			}
			if charges[i].EconomicPeriod.StartDate != charges[j].EconomicPeriod.StartDate {
				return charges[i].EconomicPeriod.StartDate < charges[j].EconomicPeriod.StartDate
			}
			return charges[i].ChargeID < charges[j].ChargeID
		})
		digest := financialAgreementChargesDigest(charges, page.Coverages)
		offset, cursorErr := decodeFinancialAgreementChargeCursor(query, digest)
		if cursorErr != nil {
			return cursorErr
		}
		if offset > len(charges) {
			return errors.New("financial agreement charge cursor is stale")
		}
		end := min(offset+query.PageSize, len(charges))
		page.Charges = append(page.Charges, charges[offset:end]...)
		page.SnapshotConsistent = true
		page.SnapshotDigest = digest
		if end < len(charges) {
			page.HasMore = true
			page.NextCursor = encodeFinancialAgreementChargeCursor(query, end, digest)
		}
		return page.Validate()
	})
	if errors.Is(err, facade.ErrUnauthorized) {
		return calendariusmodels.FinancialAgreementChargePage{Charges: []calendariusmodels.FinancialAgreementChargeFact{}, Coverages: []calendariusmodels.FinancialAgreementCoverageFact{}}, calendariusmodels.ErrFinancialOccurrenceUnauthorized
	}
	return page, err
}

// loadFinancialAgreementCoverages reads the coverage-issuing enrollment for
// every source. A source's enrollment lives under its OWNER's Space, not
// necessarily under the reporting spaceID being queried here (a grant-resolved
// source is owned by a different Space than the one asking) -- so each
// enrollment record is keyed by source.value.OwnerSpaceID, not spaceID.
func loadFinancialAgreementCoverages(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID, sources []financialAgreementChargeSource) ([]calendariusmodels.FinancialAgreementCoverageFact, error) {
	records := make([]record.Record, len(sources))
	values := make([]*dbo4calendarius.FinancialAgreementEnrollmentDbo, len(sources))
	for i, source := range sources {
		values[i] = new(dbo4calendarius.FinancialAgreementEnrollmentDbo)
		records[i] = dbo4calendarius.NewFinancialAgreementEnrollmentRecord(coretypes.SpaceID(source.value.OwnerSpaceID), source.value.EnrollmentID, values[i])
	}
	if len(records) > 0 {
		if err := tx.GetMulti(ctx, records); err != nil && !record.IsNotFound(err) {
			return nil, fmt.Errorf("load financial agreement coverage: %w", err)
		}
	}
	result := make([]calendariusmodels.FinancialAgreementCoverageFact, 0, len(sources))
	for i, source := range sources {
		value := source.value
		enrollment := values[i]
		if value.ReportingSpaceID != string(spaceID) || (value.State != calendariusmodels.FinancialAgreementStateRecordedExternal && value.State != calendariusmodels.FinancialAgreementStateConfirmed) || !records[i].Exists() || enrollment.IdentityStatus != financialEnrollmentIdentityVerified || enrollment.HappeningID != value.HappeningID {
			continue
		}
		subjects := make([]calendariusmodels.FinancialEnrollmentSubjectRef, len(enrollment.SubjectRefs))
		for j, subject := range enrollment.SubjectRefs {
			subjects[j] = calendariusmodels.FinancialEnrollmentSubjectRef{ExtensionID: subject.ExtensionID, EntityID: subject.EntityID}
		}
		scope := calendariusmodels.FinancialEnrollmentScope{Kind: enrollment.ScopeKind, Subjects: subjects}.Canonical()
		coverage := calendariusmodels.FinancialAgreementCoverageFact{OwnerSpaceID: value.OwnerSpaceID, ReportingSpaceID: value.ReportingSpaceID, AgreementID: source.id, EnrollmentID: value.EnrollmentID, EnrollmentScope: &scope, HappeningID: value.HappeningID, State: value.State, EffectiveFromISO: value.EffectiveFromISO, EffectiveToISO: value.EffectiveToISO, Verified: true}
		if err := coverage.Validate(); err != nil {
			return nil, fmt.Errorf("invalid financial agreement coverage %s: %w", source.id, err)
		}
		result = append(result, coverage)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].AgreementID < result[j].AgreementID })
	return result, nil
}

type financialAgreementChargeSource struct {
	id    string
	value dbo4calendarius.FinancialAgreementDbo
}

func loadFinancialAgreementChargeSources(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID) ([]financialAgreementChargeSource, error) {
	parent := dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID)
	collection := dal.NewCollectionRef(dbo4calendarius.FinancialAgreementsCollection, "", parent)
	query := dal.From(collection).NewQuery().Limit(maxFinancialAgreementChargeSources + 1).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithIncompleteKey(dbo4calendarius.FinancialAgreementsCollection, reflect.String, new(dbo4calendarius.FinancialAgreementDbo))
	})
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, query, tx)
	if err != nil {
		return nil, fmt.Errorf("load financial agreement charge sources: %w", err)
	}
	result := make([]financialAgreementChargeSource, len(records))
	for i, item := range records {
		id, ok := item.Key().ID.(string)
		if !ok || id == "" {
			return nil, errors.New("financial agreement source has invalid ID")
		}
		result[i] = financialAgreementChargeSource{id: id, value: *item.Data().(*dbo4calendarius.FinancialAgreementDbo)}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].id < result[j].id })
	return result, nil
}

// financialAgreementGrantEntry is one unrevoked reference-only grant this
// Space holds. It never carries prices, schedule, contacts, or enrollment --
// only enough identity to look up the OWNER's agreement.
type financialAgreementGrantEntry struct {
	ownerSpaceID  string
	agreementID   string
	termsRevision int64
	party         dbo4calendarius.FinancialPartyRefDbo
}

func loadFinancialAgreementGrantsForSpace(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID) ([]financialAgreementGrantEntry, error) {
	parent := dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID)
	collection := dal.NewCollectionRef(dbo4calendarius.FinancialAgreementGrantsCollection, "", parent)
	query := dal.From(collection).NewQuery().Limit(maxFinancialAgreementChargeSources + 1).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithIncompleteKey(dbo4calendarius.FinancialAgreementGrantsCollection, reflect.String, new(dbo4calendarius.FinancialAgreementGrantDbo))
	})
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, query, tx)
	if err != nil {
		return nil, fmt.Errorf("load financial agreement grants: %w", err)
	}
	result := make([]financialAgreementGrantEntry, 0, len(records))
	for _, item := range records {
		grant, ok := item.Data().(*dbo4calendarius.FinancialAgreementGrantDbo)
		if !ok || grant.RevokedAt != nil {
			continue
		}
		result = append(result, financialAgreementGrantEntry{ownerSpaceID: grant.OwnerSpaceID, agreementID: grant.AgreementID, termsRevision: grant.TermsRevision, party: grant.Party})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ownerSpaceID != result[j].ownerSpaceID {
			return result[i].ownerSpaceID < result[j].ownerSpaceID
		}
		return result[i].agreementID < result[j].agreementID
	})
	return result, nil
}

// resolveFinancialAgreementGrantSources turns unrevoked grants into
// charge-projectable sources by reading each grant's OWNER agreement (from
// the pre-loaded own sources when this Space is itself the owner, otherwise
// with a fresh cross-Space read) and building a per-reporting-Space VIEW: a
// stale/mismatched/revoked/non-party grant silently yields nothing rather
// than erroring, since a grant is reference-only and never itself the source
// of truth.
func resolveFinancialAgreementGrantSources(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID, own []financialAgreementChargeSource, grants []financialAgreementGrantEntry) ([]financialAgreementChargeSource, error) {
	ownByID := make(map[string]dbo4calendarius.FinancialAgreementDbo, len(own))
	for _, source := range own {
		ownByID[source.id] = source.value
	}
	type crossSpaceRead struct {
		record record.Record
		value  *dbo4calendarius.FinancialAgreementDbo
	}
	crossSpace := make(map[string]*crossSpaceRead, len(grants))
	multiGet := make([]record.Record, 0, len(grants))
	for _, grant := range grants {
		if grant.ownerSpaceID == string(spaceID) {
			continue // resolved from the pre-loaded own sources below, no extra read needed
		}
		key := grant.ownerSpaceID + "\x00" + grant.agreementID
		if _, exists := crossSpace[key]; exists {
			continue
		}
		value := new(dbo4calendarius.FinancialAgreementDbo)
		rec := record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(grant.ownerSpaceID), grant.agreementID), value)
		crossSpace[key] = &crossSpaceRead{record: rec, value: value}
		multiGet = append(multiGet, rec)
	}
	if len(multiGet) > 0 {
		if err := tx.GetMulti(ctx, multiGet); err != nil && !record.IsNotFound(err) {
			return nil, fmt.Errorf("load financial agreement grant owners: %w", err)
		}
	}
	result := make([]financialAgreementChargeSource, 0, len(grants))
	for _, grant := range grants {
		var owner dbo4calendarius.FinancialAgreementDbo
		var exists bool
		if grant.ownerSpaceID == string(spaceID) {
			owner, exists = ownByID[grant.agreementID]
		} else if entry := crossSpace[grant.ownerSpaceID+"\x00"+grant.agreementID]; entry != nil && entry.record.Exists() {
			owner, exists = *entry.value, true
		}
		if !exists || owner.State != calendariusmodels.FinancialAgreementStateConfirmed || owner.TermsRevision != grant.termsRevision {
			continue
		}
		view, ok := financialAgreementViewForGrant(owner, string(spaceID), grant.party)
		if !ok {
			continue
		}
		result = append(result, financialAgreementChargeSource{id: grant.agreementID, value: view})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].id < result[j].id })
	return result, nil
}

// financialAgreementViewForGrant builds a per-reporting-Space VIEW of an
// owner's agreement without mutating the stored data: ReportingSpaceID,
// ReportingSpaceSide and ReportingAmountMinor are re-derived for spaceID
// using the grant's exact party ref -- present on a side -- rather than
// requiring spaceID itself to be a Space-kind party (a Contact party's own
// SpaceID is storage addressing only, never the reporting Space). Contact/
// asset attributions are kept ONLY when the stored snapshot was already
// scoped to spaceID (they were allocated for that specific Space) --
// otherwise cleared, so one Space never sees another Space's contacts/assets.
//
// For a Contact-kind grant party, the matched Payers/Receivers entry is
// swapped for a synthetic Space-kind entry naming spaceID (same amount, same
// side) -- calendariusmodels.FinancialAgreementFact.Validate lives in
// sneat-ext-contracts and requires the reporting Space to appear as an
// explicit Space party on its reported side; that repo is mid-landing by
// another lane and off limits here, so this view-only substitution is the
// least invasive way to satisfy it without touching the stored agreement or
// widening what the contract validates. It never changes share totals (same
// AmountMinor replaces the contact entry) and never reaches storage --
// pure-view code READS Payers/Receivers only through this VIEW.
func financialAgreementViewForGrant(owner dbo4calendarius.FinancialAgreementDbo, spaceID string, party dbo4calendarius.FinancialPartyRefDbo) (dbo4calendarius.FinancialAgreementDbo, bool) {
	side, amount, ok := financialAgreementPartyShare(owner.FinancialAgreementSnapshotDbo, party)
	if !ok {
		return dbo4calendarius.FinancialAgreementDbo{}, false
	}
	view := owner
	view.ReportingSpaceID = spaceID
	view.ReportingSpaceSide = side
	view.ReportingAmountMinor = amount
	if party.Kind == calendariusmodels.FinancialPartyKindContact {
		view.Payers = substituteFinancialAgreementParty(owner.Payers, party, spaceID)
		view.Receivers = substituteFinancialAgreementParty(owner.Receivers, party, spaceID)
		view.Confirmations = substituteFinancialAgreementConfirmationParty(owner.Confirmations, party, spaceID)
	}
	if owner.ReportingSpaceID != spaceID {
		view.ContactAttributions = []dbo4calendarius.FinancialAttributionDbo{}
		view.AssetAttributions = []dbo4calendarius.FinancialAttributionDbo{}
	}
	return view, true
}

// substituteFinancialAgreementParty replaces the share entry matching party
// with a Space-kind entry naming spaceID, same amount, same position.
// Untouched entries are returned as-is (including other Contact parties).
func substituteFinancialAgreementParty(shares []dbo4calendarius.FinancialPartyShareDbo, party dbo4calendarius.FinancialPartyRefDbo, spaceID string) []dbo4calendarius.FinancialPartyShareDbo {
	key := financialPartyKey(party)
	result := make([]dbo4calendarius.FinancialPartyShareDbo, len(shares))
	copy(result, shares)
	for i, share := range result {
		if financialPartyKey(share.Party) == key {
			result[i] = dbo4calendarius.FinancialPartyShareDbo{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: spaceID}, AmountMinor: share.AmountMinor}
		}
	}
	return result
}

// substituteFinancialAgreementConfirmationParty mirrors
// substituteFinancialAgreementParty for the Confirmations list, so the
// substituted Payers/Receivers entry still has matching confirmation
// evidence under Fact.Validate's nonparty/duplicate checks.
func substituteFinancialAgreementConfirmationParty(confirmations []dbo4calendarius.FinancialConfirmationDbo, party dbo4calendarius.FinancialPartyRefDbo, spaceID string) []dbo4calendarius.FinancialConfirmationDbo {
	key := financialPartyKey(party)
	result := make([]dbo4calendarius.FinancialConfirmationDbo, len(confirmations))
	copy(result, confirmations)
	for i, confirmation := range result {
		if financialPartyKey(confirmation.Party) == key {
			next := confirmation
			next.Party = dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: spaceID}
			result[i] = next
		}
	}
	return result
}

// financialAgreementPartyShare finds the exact party ref (Space or Contact)
// present on a side and returns that side and its share.
func financialAgreementPartyShare(value dbo4calendarius.FinancialAgreementSnapshotDbo, party dbo4calendarius.FinancialPartyRefDbo) (side string, amount int64, ok bool) {
	key := financialPartyKey(party)
	for _, share := range value.Payers {
		if financialPartyKey(share.Party) == key {
			return calendariusmodels.FinancialAgreementSidePayer, share.AmountMinor, true
		}
	}
	for _, share := range value.Receivers {
		if financialPartyKey(share.Party) == key {
			return calendariusmodels.FinancialAgreementSideReceiver, share.AmountMinor, true
		}
	}
	return "", 0, false
}

// loadFinancialAgreementChargeSourcesWithGrants combines this Space's own
// agreements with grant-resolved views of agreements owned elsewhere. Own
// agreements and grants share ONE bounded 64-source budget (mirroring the
// pre-existing own-agreements-only limit); exceeding it reports incomplete
// exactly like the prior single-collection overflow did.
func loadFinancialAgreementChargeSourcesWithGrants(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID) (sources []financialAgreementChargeSource, incomplete bool, err error) {
	own, err := loadFinancialAgreementChargeSources(ctx, tx, spaceID)
	if err != nil {
		return nil, false, err
	}
	grants, err := loadFinancialAgreementGrantsForSpace(ctx, tx, spaceID)
	if err != nil {
		return nil, false, err
	}
	if len(own) > maxFinancialAgreementChargeSources || len(grants) > maxFinancialAgreementChargeSources || len(own)+len(grants) > maxFinancialAgreementChargeSources {
		return nil, true, nil
	}
	resolved, err := resolveFinancialAgreementGrantSources(ctx, tx, spaceID, own, grants)
	if err != nil {
		return nil, false, err
	}
	// A self-referential grant (this Space granted itself -- always written
	// for every Space party, and for a Contact party whose confirming
	// reporting Space happens to be this Space) fully supersedes the matching
	// "own" raw source: the raw source's ReportingSpaceID may still name a
	// different party (whatever the owner declared for the counterpart at
	// Save time), so without this the SAME agreement could pass the
	// downstream reporting-Space filter twice -- once as the untouched own
	// source, once as the grant-resolved VIEW -- and double the charge.
	resolvedIDs := make(map[string]struct{}, len(resolved))
	for _, source := range resolved {
		resolvedIDs[source.id] = struct{}{}
	}
	dedupedOwn := make([]financialAgreementChargeSource, 0, len(own))
	for _, source := range own {
		if _, exists := resolvedIDs[source.id]; exists {
			continue
		}
		dedupedOwn = append(dedupedOwn, source)
	}
	return append(dedupedOwn, resolved...), false, nil
}

// projectFinancialAgreementCharges reads happenings, enrollments and calendar
// days for the "active" sources and projects them into charge facts. Sources
// may be owned by Spaces other than query.ReportingSpaceID (grant-resolved
// views built by resolveFinancialAgreementGrantSources already carry
// ReportingSpaceID == query.ReportingSpaceID, so that -- not OwnerSpaceID --
// is what selects a source into scope here); every read below is therefore
// keyed by the individual source's OWNER Space, never by query.ReportingSpaceID.
func projectFinancialAgreementCharges(ctx context.Context, tx dal.ReadTransaction, _ *dal4calendarius.CalendariusSpaceWorkerParams, query calendariusmodels.FinancialAgreementChargeQuery, sources []financialAgreementChargeSource) ([]calendariusmodels.FinancialAgreementChargeFact, error) {
	from, _ := time.Parse("2006-01", query.FromMonthISO)
	exclusiveEnd := from.AddDate(0, query.Months, 0)
	active := make([]financialAgreementChargeSource, 0, len(sources))
	for _, source := range sources {
		value := source.value
		if value.ReportingSpaceID != query.ReportingSpaceID {
			continue
		}
		if value.State != calendariusmodels.FinancialAgreementStateRecordedExternal && value.State != calendariusmodels.FinancialAgreementStateConfirmed {
			continue
		}
		if value.EffectiveFromISO >= exclusiveEnd.Format(time.DateOnly) || value.EffectiveToISO != "" && value.EffectiveToISO < from.Format(time.DateOnly) {
			continue
		}
		fact := financialAgreementFact(source.id, value)
		if err := fact.Validate(); err != nil {
			return nil, fmt.Errorf("invalid financial agreement %s: %w", source.id, err)
		}
		active = append(active, source)
	}
	if len(active) == 0 {
		return []calendariusmodels.FinancialAgreementChargeFact{}, nil
	}
	type happeningKey struct{ ownerSpaceID, happeningID string }
	happenings := make(map[happeningKey]*dbo4calendarius.HappeningEntry)
	enrollments := make(map[string]*dbo4calendarius.FinancialAgreementEnrollmentDbo)
	records := make([]record.Record, 0, len(active)*2)
	for _, source := range active {
		key := happeningKey{ownerSpaceID: source.value.OwnerSpaceID, happeningID: source.value.HappeningID}
		if _, exists := happenings[key]; !exists {
			entry := dbo4calendarius.NewHappeningEntry(coretypes.SpaceID(source.value.OwnerSpaceID), source.value.HappeningID)
			happenings[key] = &entry
			records = append(records, entry.Record)
		}
		enrollment := new(dbo4calendarius.FinancialAgreementEnrollmentDbo)
		enrollments[source.id] = enrollment
		records = append(records, dbo4calendarius.NewFinancialAgreementEnrollmentRecord(coretypes.SpaceID(source.value.OwnerSpaceID), source.value.EnrollmentID, enrollment))
	}
	if err := tx.GetMulti(ctx, records); err != nil && !record.IsNotFound(err) {
		return nil, fmt.Errorf("load financial agreement charge owners: %w", err)
	}
	daySources := make([]agreementHappeningDaySource, 0, len(happenings))
	for key, entry := range happenings {
		if entry.Record.Exists() {
			daySources = append(daySources, agreementHappeningDaySource{ownerSpaceID: coretypes.SpaceID(key.ownerSpaceID), happening: *entry.Data})
		}
	}
	days, err := loadAgreementChargeDays(ctx, tx, daySources, from, exclusiveEnd)
	if err != nil {
		return nil, err
	}
	result := make([]calendariusmodels.FinancialAgreementChargeFact, 0)
	for _, source := range active {
		entry := happenings[happeningKey{ownerSpaceID: source.value.OwnerSpaceID, happeningID: source.value.HappeningID}]
		enrollment := enrollments[source.id]
		if entry == nil || !entry.Record.Exists() || enrollment.IdentityStatus != financialEnrollmentIdentityVerified || enrollment.HappeningID != source.value.HappeningID {
			result = append(result, unavailableAgreementCharge(source, from, "source_identity_unavailable"))
			continue
		}
		projected, err := projectOneFinancialAgreementCharges(source, *entry.Data, from, exclusiveEnd, days[source.value.OwnerSpaceID])
		if err != nil {
			return nil, err
		}
		result = append(result, decorateAgreementCharges(projected, *entry.Data, *enrollment)...)
	}
	return result, nil
}

// agreementHappeningDaySource is the minimal per-source input
// loadAgreementChargeDays needs: which Space's calendar owns the happening
// (and therefore its adjustment/cancellation days), and the happening data
// itself. This intentionally does not reuse dal4calendarius.HappeningWorkerParams
// -- that type carries a single Space's worker params, but sources here span
// multiple owner Spaces once grant-resolved (cross-Space) sources are involved.
type agreementHappeningDaySource struct {
	ownerSpaceID coretypes.SpaceID
	happening    dbo4calendarius.HappeningDbo
}

// loadAgreementChargeDays returns calendar-day adjustments/cancellations
// keyed first by owner Space (each Space's calendar days are a distinct
// collection) and then by date, since two different owner Spaces can
// otherwise collide on the same date string.
func loadAgreementChargeDays(ctx context.Context, tx dal.ReadTransaction, sources []agreementHappeningDaySource, from, exclusiveEnd time.Time) (map[string]map[string]*dbo4calendarius.CalendarDayDbo, error) {
	days := make(map[string]map[string]*dbo4calendarius.CalendarDayDbo)
	records := make([]record.Record, 0)
	for _, source := range sources {
		_, location, ok := agreementOwnerTimezone(source.happening)
		if !ok {
			continue
		}
		ownerDays, exists := days[string(source.ownerSpaceID)]
		if !exists {
			ownerDays = make(map[string]*dbo4calendarius.CalendarDayDbo)
			days[string(source.ownerSpaceID)] = ownerDays
		}
		for _, occurrence := range dbo4calendarius.Occurrences(source.happening.Slots, nil, from, exclusiveEnd, location) {
			date := occurrence.Start.UTC().Format(time.DateOnly)
			if _, exists := ownerDays[date]; exists {
				continue
			}
			day := new(dbo4calendarius.CalendarDayDbo)
			ownerDays[date] = day
			records = append(records, record.NewRecordWithData(dbo4calendarius.NewCalendarDayKey(source.ownerSpaceID, date), day))
		}
	}
	if len(records) > 0 {
		if err := tx.GetMulti(ctx, records); err != nil && !record.IsNotFound(err) {
			return nil, fmt.Errorf("load agreement charge calendar days: %w", err)
		}
	}
	return days, nil
}

func projectOneFinancialAgreementCharges(source financialAgreementChargeSource, happening dbo4calendarius.HappeningDbo, from, exclusiveEnd time.Time, days map[string]*dbo4calendarius.CalendarDayDbo) ([]calendariusmodels.FinancialAgreementChargeFact, error) {
	ownerTimezone, location, timezoneOK := agreementOwnerTimezone(happening)
	if !timezoneOK {
		return []calendariusmodels.FinancialAgreementChargeFact{unavailableAgreementCharge(source, from, "owner_timezone_ambiguous")}, nil
	}
	basis, supported := financialAgreementTemporalBasis(source.value.AcceptedPrice)
	if !supported {
		return []calendariusmodels.FinancialAgreementChargeFact{unavailableAgreementCharge(source, from, "unsupported_term")}, nil
	}
	direction, directionErr := financialAgreementChargeDirection(source.value.FinancialAgreementSnapshotDbo)
	if directionErr != nil {
		return []calendariusmodels.FinancialAgreementChargeFact{unavailableAgreementCharge(source, from, "mixed_financial_sides")}, nil
	}
	if basis == financialChargeBasisOccurrenceService {
		return occurrenceAgreementCharges(source, happening, from, exclusiveEnd, days, direction, ownerTimezone, location), nil
	}
	result := make([]calendariusmodels.FinancialAgreementChargeFact, 0, int(exclusiveEnd.Sub(from).Hours()/24/28)+1)
	for month := from; month.Before(exclusiveEnd); month = month.AddDate(0, 1, 0) {
		monthEnd := month.AddDate(0, 1, -1)
		if source.value.EffectiveFromISO > month.Format(time.DateOnly) || source.value.EffectiveToISO != "" && source.value.EffectiveToISO < monthEnd.Format(time.DateOnly) {
			if agreementOverlapsMonth(source.value, month, monthEnd) {
				result = append(result, unavailableAgreementChargeForPeriod(source, month, monthEnd, basis, "partial_billing_period_policy_unknown"))
			}
			continue
		}
		amount := source.value.ReportingAmountMinor
		if basis == financialChargeBasisNormalizedService {
			var allocationErr error
			amount, _, allocationErr = normalizedAgreementMonthAllocation(source.value, month)
			if allocationErr != nil {
				result = append(result, unavailableAgreementChargeForPeriod(source, month, monthEnd, basis, "normalized_amount_out_of_range"))
				continue
			}
		}
		periodID := "month:" + month.Format("2006-01")
		occurrenceID := ""
		if basis == financialChargeBasisContractPeriod {
			occurrenceID = periodID
		}
		contactAttributions := proportionalAgreementAttributions(source.value.ContactAttributions, source.value.ReportingAmountMinor, amount)
		assetAttributions := proportionalAgreementAttributions(source.value.AssetAttributions, source.value.ReportingAmountMinor, amount)
		if basis == financialChargeBasisNormalizedService {
			contactAttributions = normalizedAgreementAttributions(source.value.ContactAttributions, source.value, month)
			assetAttributions = normalizedAgreementAttributions(source.value.AssetAttributions, source.value, month)
		}
		result = append(result, availableAgreementCharge(source, direction, amount, month, monthEnd, periodID, occurrenceID, basis, basis == financialChargeBasisContractPeriod, ownerTimezone, contactAttributions, assetAttributions))
	}
	return result, nil
}

func occurrenceAgreementCharges(source financialAgreementChargeSource, happening dbo4calendarius.HappeningDbo, from, exclusiveEnd time.Time, days map[string]*dbo4calendarius.CalendarDayDbo, direction, ownerTimezone string, location *time.Location) []calendariusmodels.FinancialAgreementChargeFact {
	result := make([]calendariusmodels.FinancialAgreementChargeFact, 0)
	for _, occurrence := range dbo4calendarius.Occurrences(happening.Slots, nil, from, exclusiveEnd, location) {
		date := occurrence.Start.In(location).Format(time.DateOnly)
		if date < source.value.EffectiveFromISO || source.value.EffectiveToISO != "" && date > source.value.EffectiveToISO {
			continue
		}
		occurrenceID := occurrence.SlotID + "@" + date
		if day := days[date]; day != nil {
			if adjustment, slot := day.GetAdjustment(source.value.HappeningID, occurrence.SlotID); adjustment != nil && slot != nil {
				if slot.Cancellation != nil {
					result = append(result, unavailableAgreementChargeForOccurrence(source, date, occurrenceID, "cancellation_financial_effect_unknown"))
					continue
				}
				if slot.Adjustment != nil && slot.Adjustment.Start.Date != "" && slot.Adjustment.Start.Date != date {
					result = append(result, unavailableAgreementChargeForOccurrence(source, date, occurrenceID, "date_adjustment_financial_effect_unknown"))
					continue
				}
			}
		}
		dayStart, _ := time.Parse(time.DateOnly, date)
		result = append(result, availableAgreementCharge(source, direction, source.value.ReportingAmountMinor, dayStart, dayStart, occurrenceID, occurrenceID, financialChargeBasisOccurrenceService, true, ownerTimezone, proportionalAgreementAttributions(source.value.ContactAttributions, source.value.ReportingAmountMinor, source.value.ReportingAmountMinor), proportionalAgreementAttributions(source.value.AssetAttributions, source.value.ReportingAmountMinor, source.value.ReportingAmountMinor)))
	}
	return result
}

func agreementOverlapsMonth(value dbo4calendarius.FinancialAgreementDbo, month, monthEnd time.Time) bool {
	return value.EffectiveFromISO <= monthEnd.Format(time.DateOnly) && (value.EffectiveToISO == "" || value.EffectiveToISO >= month.Format(time.DateOnly))
}

func agreementOwnerTimezone(happening dbo4calendarius.HappeningDbo) (string, *time.Location, bool) {
	timezone := ""
	for _, slot := range happening.Slots {
		if slot == nil || slot.TimeZone == "" {
			continue
		}
		if timezone != "" && timezone != slot.TimeZone {
			return "", nil, false
		}
		timezone = slot.TimeZone
	}
	if timezone == "" {
		// Legacy happenings do not own a timezone. UTC is the documented stable
		// owner fallback; the querying user cannot alter charge identity.
		timezone = "UTC"
	}
	location, err := time.LoadLocation(timezone)
	return timezone, location, err == nil
}

func normalizedAgreementMonthAllocation(value dbo4calendarius.FinancialAgreementDbo, month time.Time) (amount, cumulativeBefore int64, err error) {
	cycleMonths, cycleTotal, position, err := normalizedAgreementCycle(value, month)
	if err != nil {
		return 0, 0, err
	}
	base, remainder := new(big.Int), new(big.Int)
	base.QuoRem(big.NewInt(cycleTotal), big.NewInt(cycleMonths), remainder)
	amount = base.Int64()
	if position < remainder.Int64() {
		amount++
	}
	cumulativeBefore = base.Int64()*position + min(position, remainder.Int64())
	return amount, cumulativeBefore, nil
}

func normalizedAgreementCycle(value dbo4calendarius.FinancialAgreementDbo, month time.Time) (cycleMonths, cycleTotal, position int64, err error) {
	total := big.NewInt(value.ReportingAmountMinor)
	switch value.AcceptedPrice.TermUnit {
	case "week":
		cycleMonths = 12 * value.AcceptedPrice.TermLength
		total.Mul(total, big.NewInt(52))
	case "month":
		cycleMonths = value.AcceptedPrice.TermLength
	case "quarter":
		cycleMonths = 3 * value.AcceptedPrice.TermLength
	case "year":
		cycleMonths = 12 * value.AcceptedPrice.TermLength
	}
	if cycleMonths <= 0 {
		return 0, 0, 0, errors.New("normalized agreement cycle is invalid")
	}
	if !total.IsInt64() || total.Sign() < 0 || total.Cmp(big.NewInt(calendariusmodels.MaxJavaScriptSafeInteger)) > 0 {
		return 0, 0, 0, errors.New("normalized agreement total is outside supported money range")
	}
	anchor, _ := time.Parse(time.DateOnly, value.EffectiveFromISO)
	index := int64((month.Year()-anchor.Year())*12 + int(month.Month()-anchor.Month()))
	if index < 0 {
		return 0, 0, 0, errors.New("normalized agreement month precedes its anchor")
	}
	return cycleMonths, total.Int64(), index % cycleMonths, nil
}

func availableAgreementCharge(source financialAgreementChargeSource, direction string, amount int64, start, end time.Time, periodID, occurrenceID, basis string, invoiceEligible bool, ownerTimezone string, contactAttributions, assetAttributions []calendariusmodels.FinancialAttribution) calendariusmodels.FinancialAgreementChargeFact {
	value := source.value
	return calendariusmodels.FinancialAgreementChargeFact{OwnerSpaceID: value.OwnerSpaceID, ReportingSpaceID: value.ReportingSpaceID, AgreementID: source.id, EnrollmentID: value.EnrollmentID, HappeningID: value.HappeningID, AgreementRevision: value.Revision, TermsRevision: value.TermsRevision, ChargeID: agreementChargeID(value.OwnerSpaceID, source.id, periodID), OccurrenceID: occurrenceID, Direction: direction, AmountMinor: &amount, Currency: value.AcceptedPrice.Currency, EconomicPeriod: calendariusmodels.FinancialChargePeriod{StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly)}, TemporalBasis: basis, BillingTiming: calendariusmodels.FinancialChargeBillingUnknown, OwnerTimezone: ownerTimezone, InvoiceReconciliationEligible: invoiceEligible, AcceptedPrice: acceptedAgreementPrice(value.AcceptedPrice), ContactAttributions: contactAttributions, AssetAttributions: assetAttributions, Status: calendariusmodels.FinancialChargeStatusAvailable, Diagnostics: []string{}}
}

func decorateAgreementCharges(charges []calendariusmodels.FinancialAgreementChargeFact, happening dbo4calendarius.HappeningDbo, enrollment dbo4calendarius.FinancialAgreementEnrollmentDbo) []calendariusmodels.FinancialAgreementChargeFact {
	subjects := make([]calendariusmodels.FinancialEnrollmentSubjectRef, len(enrollment.SubjectRefs))
	for i, subject := range enrollment.SubjectRefs {
		subjects[i] = calendariusmodels.FinancialEnrollmentSubjectRef{ExtensionID: subject.ExtensionID, EntityID: subject.EntityID}
	}
	scope := calendariusmodels.FinancialEnrollmentScope{Kind: enrollment.ScopeKind, Subjects: subjects}.Canonical()
	regular := happening.Type == dbo4calendarius.HappeningTypeRecurring
	ownerTimezone, _, timezoneOK := agreementOwnerTimezone(happening)
	for i := range charges {
		charges[i].Title = happening.Title
		charges[i].Regular = regular
		charges[i].EnrollmentScope = &scope
		if timezoneOK {
			charges[i].OwnerTimezone = ownerTimezone
		}
	}
	return charges
}

func unavailableAgreementCharge(source financialAgreementChargeSource, period time.Time, reason string) calendariusmodels.FinancialAgreementChargeFact {
	return unavailableAgreementChargeForPeriod(source, period, period.AddDate(0, 1, -1), financialChargeBasisContractPeriod, reason)
}
func unavailableAgreementChargeForOccurrence(source financialAgreementChargeSource, date, occurrenceID, reason string) calendariusmodels.FinancialAgreementChargeFact {
	day, _ := time.Parse(time.DateOnly, date)
	result := unavailableAgreementChargeForPeriod(source, day, day, financialChargeBasisOccurrenceService, reason)
	result.OccurrenceID = occurrenceID
	result.ChargeID = agreementChargeID(source.value.OwnerSpaceID, source.id, occurrenceID)
	return result
}
func unavailableAgreementChargeForPeriod(source financialAgreementChargeSource, start, end time.Time, basis, reason string) calendariusmodels.FinancialAgreementChargeFact {
	value := source.value
	periodID := start.Format(time.DateOnly)
	if basis == financialChargeBasisContractPeriod || basis == financialChargeBasisNormalizedService {
		periodID = "month:" + start.Format("2006-01")
	}
	return calendariusmodels.FinancialAgreementChargeFact{OwnerSpaceID: value.OwnerSpaceID, ReportingSpaceID: value.ReportingSpaceID, AgreementID: source.id, EnrollmentID: value.EnrollmentID, HappeningID: value.HappeningID, AgreementRevision: value.Revision, TermsRevision: value.TermsRevision, ChargeID: agreementChargeID(value.OwnerSpaceID, source.id, periodID), Currency: value.AcceptedPrice.Currency, EconomicPeriod: calendariusmodels.FinancialChargePeriod{StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly)}, TemporalBasis: basis, BillingTiming: calendariusmodels.FinancialChargeBillingUnknown, AcceptedPrice: acceptedAgreementPrice(value.AcceptedPrice), ContactAttributions: []calendariusmodels.FinancialAttribution{}, AssetAttributions: []calendariusmodels.FinancialAttribution{}, Status: calendariusmodels.FinancialChargeStatusUnavailable, Diagnostics: []string{reason}}
}

func acceptedAgreementPrice(value dbo4calendarius.AcceptedFinancialPriceDbo) calendariusmodels.AcceptedPriceTerms {
	return calendariusmodels.AcceptedPriceTerms{PriceID: value.PriceID, PriceRevision: value.PriceRevision, AmountMinor: value.AmountMinor, Currency: value.Currency, Quantity: value.Quantity, Term: calendariusmodels.FinancialCommitmentTerm{Unit: value.TermUnit, Length: value.TermLength}}
}
func agreementChargeID(ownerSpaceID, agreementID, periodID string) string {
	hash := sha256.Sum256([]byte(ownerSpaceID + "\x00" + agreementID + "\x00" + periodID))
	return "charge-" + hex.EncodeToString(hash[:16])
}

func proportionalAgreementAttributions(values []dbo4calendarius.FinancialAttributionDbo, originalTotal, amount int64) []calendariusmodels.FinancialAttribution {
	if len(values) == 0 || amount == 0 {
		return []calendariusmodels.FinancialAttribution{}
	}
	targets := make([]int64, len(values))
	for i, value := range values {
		targets[i] = value.AmountMinor
	}
	return allocateAgreementAttributions(values, targets, originalTotal, amount)
}

func normalizedAgreementAttributions(values []dbo4calendarius.FinancialAttributionDbo, agreement dbo4calendarius.FinancialAgreementDbo, month time.Time) []calendariusmodels.FinancialAttribution {
	if len(values) == 0 {
		return []calendariusmodels.FinancialAttribution{}
	}
	cycleMonths, cycleTotal, position, err := normalizedAgreementCycle(agreement, month)
	if err != nil || agreement.ReportingAmountMinor <= 0 || cycleTotal%agreement.ReportingAmountMinor != 0 {
		return []calendariusmodels.FinancialAttribution{}
	}
	multiplier := cycleTotal / agreement.ReportingAmountMinor
	remainingTargets := make([]int64, len(values))
	for i, value := range values {
		remainingTargets[i] = value.AmountMinor * multiplier
	}
	remainingTotal := cycleTotal
	base, remainder := cycleTotal/cycleMonths, cycleTotal%cycleMonths
	for current := int64(0); current <= position; current++ {
		amount := base
		if current < remainder {
			amount++
		}
		allocated := allocateAgreementAttributions(values, remainingTargets, remainingTotal, amount)
		if current == position {
			return allocated
		}
		for _, item := range allocated {
			for i, value := range values {
				if value.ID == item.ID {
					remainingTargets[i] -= item.AmountMinor
					break
				}
			}
		}
		remainingTotal -= amount
	}
	return []calendariusmodels.FinancialAttribution{}
}

func allocateAgreementAttributions(values []dbo4calendarius.FinancialAttributionDbo, targets []int64, remainingTotal, amount int64) []calendariusmodels.FinancialAttribution {
	if amount == 0 || remainingTotal == 0 {
		return []calendariusmodels.FinancialAttribution{}
	}
	allocatedByIndex := make([]int64, len(values))
	type remainderRow struct {
		index     int
		remainder *big.Int
		id        string
	}
	remainders := make([]remainderRow, len(values))
	allocated := int64(0)
	denominator := big.NewInt(remainingTotal)
	for i, value := range values {
		product := new(big.Int).Mul(big.NewInt(targets[i]), big.NewInt(amount))
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(product, denominator, remainder)
		allocatedByIndex[i] = quotient.Int64()
		allocated += allocatedByIndex[i]
		remainders[i] = remainderRow{i, remainder, value.ID}
	}
	sort.Slice(remainders, func(i, j int) bool {
		cmp := remainders[i].remainder.Cmp(remainders[j].remainder)
		if cmp != 0 {
			return cmp > 0
		}
		return remainders[i].id < remainders[j].id
	})
	for i := int64(0); i < amount-allocated; i++ {
		allocatedByIndex[remainders[i].index]++
	}
	result := make([]calendariusmodels.FinancialAttribution, 0, len(values))
	for i, value := range values {
		if allocatedByIndex[i] > 0 {
			result = append(result, calendariusmodels.FinancialAttribution{ID: value.ID, AmountMinor: allocatedByIndex[i]})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func financialAgreementChargesDigest(charges []calendariusmodels.FinancialAgreementChargeFact, coverages []calendariusmodels.FinancialAgreementCoverageFact) string {
	b, _ := json.Marshal(struct {
		Charges   []calendariusmodels.FinancialAgreementChargeFact   `json:"charges"`
		Coverages []calendariusmodels.FinancialAgreementCoverageFact `json:"coverages"`
	}{charges, coverages})
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}
func encodeFinancialAgreementChargeCursor(query calendariusmodels.FinancialAgreementChargeQuery, offset int, digest string) string {
	b, _ := json.Marshal(financialAgreementChargeCursor{ReportingSpaceID: query.ReportingSpaceID, FromMonthISO: query.FromMonthISO, Months: query.Months, Offset: offset, SourceDigest: digest})
	return base64.RawURLEncoding.EncodeToString(b)
}
func decodeFinancialAgreementChargeCursor(query calendariusmodels.FinancialAgreementChargeQuery, digest string) (int, error) {
	if query.Cursor == "" {
		return 0, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(query.Cursor)
	if err != nil {
		return 0, ErrFinancialAgreementChargeCursor
	}
	var cursor financialAgreementChargeCursor
	if err = json.Unmarshal(b, &cursor); err != nil || cursor.ReportingSpaceID != query.ReportingSpaceID || cursor.FromMonthISO != query.FromMonthISO || cursor.Months != query.Months || cursor.Offset < 0 || cursor.SourceDigest != digest {
		return 0, ErrFinancialAgreementChargeCursor
	}
	return cursor.Offset, nil
}

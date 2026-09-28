package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type chargeEdgeMockTx struct {
	dal.ReadwriteTransaction
	failGetMulti     func(records []dalrecord.Record) error
	failExecuteQuery func(query dal.Query) error
}

func (tx chargeEdgeMockTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if tx.failGetMulti != nil {
		if err := tx.failGetMulti(records); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

func (tx chargeEdgeMockTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	if tx.failExecuteQuery != nil {
		if err := tx.failExecuteQuery(query); err != nil {
			return nil, err
		}
	}
	return tx.ReadwriteTransaction.ExecuteQueryToRecordsReader(ctx, query)
}

type chargeEdgeMockDB struct {
	dal.DB
	getTx func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
}

func (d chargeEdgeMockDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return d.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if d.getTx != nil {
			tx = d.getTx(tx)
		}
		return f(ctx, tx)
	}, options...)
}

func seedCustomSpace(t *testing.T, ctx context.Context, db dal.DB, spaceID coretypes.SpaceID) {
	t.Helper()
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = pricesTestUserID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{pricesTestUserID}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed space: %v", err)
	}
}

func TestFinancialAgreementCharges_ProviderGuards(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	p := NewFinancialOccurrenceProvider(db)

	validQuery := calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(pricesTestSpaceID),
		FromMonthISO:     "2026-09",
		Months:           1,
		PageSize:         10,
	}

	var dummyTx dal.ReadwriteTransaction
	_ = db.RunReadwriteTransaction(ctx, func(_ context.Context, tx dal.ReadwriteTransaction) error {
		dummyTx = tx
		return nil
	})

	// 1. Resolve: nil provider
	var nilP *FinancialOccurrenceProvider
	_, err := nilP.ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, validQuery, "h1", "occ1", "c1")
	assert.Error(t, err)

	// 2. Resolve: nil db
	_, err = (&FinancialOccurrenceProvider{}).ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, validQuery, "h1", "occ1", "c1")
	assert.Error(t, err)

	// 3. Resolve: nil tx
	_, err = p.ResolveFinancialAgreementCharge(ctx, nil, pricesTestUserID, validQuery, "h1", "occ1", "c1")
	assert.Error(t, err)

	// 4. Resolve: invalid query
	_, err = p.ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{}, "h1", "occ1", "c1")
	assert.Error(t, err)

	// 5. Resolve: invalid spaceID
	badSpaceQuery := validQuery
	badSpaceQuery.ReportingSpaceID = "invalid space id with spaces!"
	_, err = p.ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, badSpaceQuery, "h1", "occ1", "c1")
	assert.Error(t, err)

	// 6. Resolve: invalid occurrenceID
	_, err = p.ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, validQuery, "h1", "../invalid", "c1")
	assert.Error(t, err)

	// 7. Resolve: empty happeningID
	_, err = p.ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, validQuery, "", "occ1", "c1")
	assert.Error(t, err)

	// 8. List: nil provider
	_, err = nilP.ListFinancialAgreementCharges(ctx, pricesTestUserID, validQuery)
	assert.Error(t, err)

	// 9. List: nil db
	_, err = (&FinancialOccurrenceProvider{}).ListFinancialAgreementCharges(ctx, pricesTestUserID, validQuery)
	assert.Error(t, err)

	// 10. List: invalid query
	_, err = p.ListFinancialAgreementCharges(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{})
	assert.Error(t, err)

	// 11. List: invalid spaceID
	_, err = p.ListFinancialAgreementCharges(ctx, pricesTestUserID, badSpaceQuery)
	assert.Error(t, err)
}

func TestFinancialAgreementCharges_Cursor(t *testing.T) {
	query := calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(pricesTestSpaceID),
		FromMonthISO:     "2026-09",
		Months:           2,
		PageSize:         10,
	}
	digest := "testdigest123"

	// Valid encode/decode roundtrip
	encoded := encodeFinancialAgreementChargeCursor(query, 5, digest)
	offset, err := decodeFinancialAgreementChargeCursor(query, digest)
	require.NoError(t, err)
	assert.Equal(t, 0, offset)

	queryWithCursor := query
	queryWithCursor.Cursor = encoded
	offset, err = decodeFinancialAgreementChargeCursor(queryWithCursor, digest)
	require.NoError(t, err)
	assert.Equal(t, 5, offset)

	// Invalid base64
	badB64Query := query
	badB64Query.Cursor = "!!!not-base64!!!"
	_, err = decodeFinancialAgreementChargeCursor(badB64Query, digest)
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)

	// Invalid JSON payload
	badJSONQuery := query
	badJSONQuery.Cursor = "aW52YWxpZA" // "invalid" in base64
	_, err = decodeFinancialAgreementChargeCursor(badJSONQuery, digest)
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)

	// Mismatched ReportingSpaceID
	mismatchQuery := query
	mismatchQuery.ReportingSpaceID = "other-space"
	mismatchQuery.Cursor = encoded
	_, err = decodeFinancialAgreementChargeCursor(mismatchQuery, digest)
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)

	// Mismatched FromMonthISO
	mismatchMonthQuery := query
	mismatchMonthQuery.FromMonthISO = "2026-10"
	mismatchMonthQuery.Cursor = encoded
	_, err = decodeFinancialAgreementChargeCursor(mismatchMonthQuery, digest)
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)

	// Mismatched Months
	mismatchMonthsQuery := query
	mismatchMonthsQuery.Months = 3
	mismatchMonthsQuery.Cursor = encoded
	_, err = decodeFinancialAgreementChargeCursor(mismatchMonthsQuery, digest)
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)

	// Mismatched digest
	_, err = decodeFinancialAgreementChargeCursor(queryWithCursor, "different-digest")
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)

	// Negative offset
	negCursor := encodeFinancialAgreementChargeCursor(query, -1, digest)
	negQuery := query
	negQuery.Cursor = negCursor
	_, err = decodeFinancialAgreementChargeCursor(negQuery, digest)
	assert.ErrorIs(t, err, ErrFinancialAgreementChargeCursor)
}

func TestFinancialAgreementCharges_NormalizedAgreementCycleAndAllocations(t *testing.T) {
	baseAgreement := dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			ReportingAmountMinor: 12000,
			EffectiveFromISO:     "2026-01-01",
			AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
				TermUnit:   "month",
				TermLength: 1,
			},
		},
	}

	monthSept := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

	// 1. Month term unit
	cycleMonths, cycleTotal, pos, err := normalizedAgreementCycle(baseAgreement, monthSept)
	require.NoError(t, err)
	assert.Equal(t, int64(1), cycleMonths)
	assert.Equal(t, int64(12000), cycleTotal)
	assert.Equal(t, int64(0), pos)

	// 2. Quarter term unit
	qAgreement := baseAgreement
	qAgreement.AcceptedPrice.TermUnit = "quarter"
	qAgreement.AcceptedPrice.TermLength = 1
	cycleMonths, cycleTotal, pos, err = normalizedAgreementCycle(qAgreement, monthSept)
	require.NoError(t, err)
	assert.Equal(t, int64(3), cycleMonths)
	assert.Equal(t, int64(12000), cycleTotal)
	assert.Equal(t, int64(2), pos) // Sept is 8 months after Jan, 8 % 3 = 2

	// 3. Year term unit
	yAgreement := baseAgreement
	yAgreement.AcceptedPrice.TermUnit = "year"
	yAgreement.AcceptedPrice.TermLength = 1
	cycleMonths, cycleTotal, pos, err = normalizedAgreementCycle(yAgreement, monthSept)
	require.NoError(t, err)
	assert.Equal(t, int64(12), cycleMonths)
	assert.Equal(t, int64(12000), cycleTotal)
	assert.Equal(t, int64(8), pos)

	// 4. Week term unit
	wAgreement := baseAgreement
	wAgreement.AcceptedPrice.TermUnit = "week"
	wAgreement.AcceptedPrice.TermLength = 1
	cycleMonths, cycleTotal, pos, err = normalizedAgreementCycle(wAgreement, monthSept)
	require.NoError(t, err)
	assert.Equal(t, int64(12), cycleMonths)
	assert.Equal(t, int64(12000*52), cycleTotal)
	assert.Equal(t, int64(8), pos)

	// 5. Invalid cycleMonths (<= 0)
	zeroLenAgreement := baseAgreement
	zeroLenAgreement.AcceptedPrice.TermLength = 0
	_, _, _, err = normalizedAgreementCycle(zeroLenAgreement, monthSept)
	assert.ErrorContains(t, err, "normalized agreement cycle is invalid")

	// 6. Preceding month (index < 0)
	pastMonth := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	_, _, _, err = normalizedAgreementCycle(baseAgreement, pastMonth)
	assert.ErrorContains(t, err, "normalized agreement month precedes its anchor")

	// 7. Money range out of bounds (negative)
	negAgreement := baseAgreement
	negAgreement.ReportingAmountMinor = -100
	_, _, _, err = normalizedAgreementCycle(negAgreement, monthSept)
	assert.ErrorContains(t, err, "normalized agreement total is outside supported money range")

	// 8. normalizedAgreementMonthAllocation
	amount, cumBefore, err := normalizedAgreementMonthAllocation(baseAgreement, monthSept)
	require.NoError(t, err)
	assert.Equal(t, int64(12000), amount)
	assert.Equal(t, int64(0), cumBefore)

	// Error in normalizedAgreementMonthAllocation
	_, _, err = normalizedAgreementMonthAllocation(zeroLenAgreement, monthSept)
	assert.Error(t, err)

	// 9. normalizedAgreementAttributions
	// Empty values
	assert.Empty(t, normalizedAgreementAttributions(nil, baseAgreement, monthSept))

	// Cycle error
	assert.Empty(t, normalizedAgreementAttributions([]dbo4calendarius.FinancialAttributionDbo{{ID: "a1", AmountMinor: 100}}, zeroLenAgreement, monthSept))

	// ReportingAmountMinor <= 0
	zeroAmountAgreement := baseAgreement
	zeroAmountAgreement.ReportingAmountMinor = 0
	assert.Empty(t, normalizedAgreementAttributions([]dbo4calendarius.FinancialAttributionDbo{{ID: "a1", AmountMinor: 100}}, zeroAmountAgreement, monthSept))

	// Valid normalizedAgreementAttributions
	attrValues := []dbo4calendarius.FinancialAttributionDbo{
		{ID: "c1", AmountMinor: 6000},
		{ID: "c2", AmountMinor: 6000},
	}
	normAttrs := normalizedAgreementAttributions(attrValues, baseAgreement, monthSept)
	require.Len(t, normAttrs, 2)
	assert.Equal(t, int64(6000), normAttrs[0].AmountMinor)
	assert.Equal(t, int64(6000), normAttrs[1].AmountMinor)

	// 10. proportionalAgreementAttributions
	assert.Empty(t, proportionalAgreementAttributions(nil, 12000, 12000))
	assert.Empty(t, proportionalAgreementAttributions(attrValues, 12000, 0))

	propAttrs := proportionalAgreementAttributions(attrValues, 12000, 6000)
	require.Len(t, propAttrs, 2)
	assert.Equal(t, int64(3000), propAttrs[0].AmountMinor)
	assert.Equal(t, int64(3000), propAttrs[1].AmountMinor)

	// 11. allocateAgreementAttributions with zero amount or remainingTotal
	assert.Empty(t, allocateAgreementAttributions(attrValues, []int64{6000, 6000}, 0, 100))
	assert.Empty(t, allocateAgreementAttributions(attrValues, []int64{6000, 6000}, 12000, 0))

	// Remainder allocation sorting tie-breaker (same remainder, different IDs)
	unevenAttrs := []dbo4calendarius.FinancialAttributionDbo{
		{ID: "z-attr", AmountMinor: 3333},
		{ID: "a-attr", AmountMinor: 3333},
		{ID: "m-attr", AmountMinor: 3334},
	}
	unevenAlloc := allocateAgreementAttributions(unevenAttrs, []int64{3333, 3333, 3334}, 10000, 10)
	require.Len(t, unevenAlloc, 3)
}

func TestFinancialAgreementCharges_AgreementOwnerTimezone(t *testing.T) {
	// 1. Single slot with TimeZone
	hapWithTz := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{TimeZone: "Europe/Dublin"},
					},
				},
			},
		},
	}
	tz, loc, ok := agreementOwnerTimezone(hapWithTz)
	assert.True(t, ok)
	assert.Equal(t, "Europe/Dublin", tz)
	assert.NotNil(t, loc)

	// 2. Multiple slots with differing TimeZones
	hapDifferingTz := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{TimeZone: "Europe/Dublin"},
					},
				},
				"s2": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{TimeZone: "America/New_York"},
					},
				},
			},
		},
	}
	_, _, ok = agreementOwnerTimezone(hapDifferingTz)
	assert.False(t, ok)

	// 3. No timezone -> UTC fallback
	hapNoTz := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{},
				},
			},
		},
	}
	tz, loc, ok = agreementOwnerTimezone(hapNoTz)
	assert.True(t, ok)
	assert.Equal(t, "UTC", tz)
	assert.Equal(t, time.UTC, loc)

	// 4. Invalid timezone -> ok == false
	hapBadTz := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{TimeZone: "Invalid/Not_A_Timezone"},
					},
				},
			},
		},
	}
	_, _, ok = agreementOwnerTimezone(hapBadTz)
	assert.False(t, ok)
}

func TestFinancialAgreementCharges_UnavailableChargeHelpers(t *testing.T) {
	source := financialAgreementChargeSource{
		id: "agr-1",
		value: dbo4calendarius.FinancialAgreementDbo{
			Revision: 1,
			FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
				OwnerSpaceID:     string(pricesTestSpaceID),
				ReportingSpaceID: string(pricesTestSpaceID),
				EnrollmentID:     "enr-1",
				HappeningID:      pricesTestHappeningID,
				TermsRevision:    1,
				AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
					Currency: "EUR",
				},
			},
		},
	}
	period := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

	// 1. unavailableAgreementCharge
	c1 := unavailableAgreementCharge(source, period, "test_reason")
	assert.Equal(t, calendariusmodels.FinancialChargeStatusUnavailable, c1.Status)
	assert.Equal(t, []string{"test_reason"}, c1.Diagnostics)

	// 2. unavailableAgreementChargeForOccurrence
	c2 := unavailableAgreementChargeForOccurrence(source, "2026-09-07", "slot1@2026-09-07", "occ_reason")
	assert.Equal(t, calendariusmodels.FinancialChargeStatusUnavailable, c2.Status)
	assert.Equal(t, "slot1@2026-09-07", c2.OccurrenceID)
	assert.Equal(t, []string{"occ_reason"}, c2.Diagnostics)

	// 3. unavailableAgreementChargeForPeriod
	c3 := unavailableAgreementChargeForPeriod(source, period, period.AddDate(0, 0, 7), "custom_basis", "custom_reason")
	assert.Equal(t, calendariusmodels.FinancialChargeStatusUnavailable, c3.Status)
	assert.Equal(t, "custom_basis", c3.TemporalBasis)
	assert.Equal(t, []string{"custom_reason"}, c3.Diagnostics)
}

func TestFinancialAgreementCharges_PartyAndGrantViews(t *testing.T) {
	spaceParty := dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-payer"}
	contactParty := dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "sp-contact", ContactID: "c-1"}
	receiverParty := dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-receiver"}

	snapshot := dbo4calendarius.FinancialAgreementSnapshotDbo{
		Payers: []dbo4calendarius.FinancialPartyShareDbo{
			{Party: spaceParty, AmountMinor: 1000},
			{Party: contactParty, AmountMinor: 2000},
		},
		Receivers: []dbo4calendarius.FinancialPartyShareDbo{
			{Party: receiverParty, AmountMinor: 3000},
		},
		Confirmations: []dbo4calendarius.FinancialConfirmationDbo{
			{Party: contactParty, ConfirmedAt: time.Now().UTC()},
		},
	}

	// 1. financialAgreementPartyShare
	side, amount, ok := financialAgreementPartyShare(snapshot, spaceParty)
	assert.True(t, ok)
	assert.Equal(t, calendariusmodels.FinancialAgreementSidePayer, side)
	assert.Equal(t, int64(1000), amount)

	side, amount, ok = financialAgreementPartyShare(snapshot, receiverParty)
	assert.True(t, ok)
	assert.Equal(t, calendariusmodels.FinancialAgreementSideReceiver, side)
	assert.Equal(t, int64(3000), amount)

	// Party not in snapshot
	_, _, ok = financialAgreementPartyShare(snapshot, dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "nonexistent"})
	assert.False(t, ok)

	// 2. substituteFinancialAgreementParty
	substituted := substituteFinancialAgreementParty(snapshot.Payers, contactParty, "sp-substitute")
	require.Len(t, substituted, 2)
	assert.Equal(t, calendariusmodels.FinancialPartyKindSpace, substituted[1].Party.Kind)
	assert.Equal(t, "sp-substitute", substituted[1].Party.SpaceID)
	assert.Equal(t, int64(2000), substituted[1].AmountMinor)

	// 3. substituteFinancialAgreementConfirmationParty
	subConfirmations := substituteFinancialAgreementConfirmationParty(snapshot.Confirmations, contactParty, "sp-substitute")
	require.Len(t, subConfirmations, 1)
	assert.Equal(t, "sp-substitute", subConfirmations[0].Party.SpaceID)

	// 4. financialAgreementViewForGrant
	ownerDbo := dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: snapshot,
	}
	ownerDbo.ReportingSpaceID = "different-reporting-space"
	ownerDbo.ContactAttributions = []dbo4calendarius.FinancialAttributionDbo{{ID: "attr1", AmountMinor: 100}}
	ownerDbo.AssetAttributions = []dbo4calendarius.FinancialAttributionDbo{{ID: "asset1", AmountMinor: 100}}

	view, ok := financialAgreementViewForGrant(ownerDbo, "sp-grantee", contactParty)
	assert.True(t, ok)
	assert.Equal(t, "sp-grantee", view.ReportingSpaceID)
	assert.Equal(t, int64(2000), view.ReportingAmountMinor)
	assert.Empty(t, view.ContactAttributions)
	assert.Empty(t, view.AssetAttributions)

	// Party not on side
	_, ok = financialAgreementViewForGrant(ownerDbo, "sp-grantee", dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "unknown"})
	assert.False(t, ok)
}

func TestFinancialAgreementCharges_CoveragesLoadingAndValidation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)

	// 1. tx.GetMulti error in loadFinancialAgreementCoverages
	mockTx := chargeEdgeMockTx{
		ReadwriteTransaction: nil,
		failGetMulti: func(_ []dalrecord.Record) error {
			return errors.New("simulated coverage get multi error")
		},
	}
	sources := []financialAgreementChargeSource{
		{
			id: "s1",
			value: dbo4calendarius.FinancialAgreementDbo{
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					OwnerSpaceID: string(pricesTestSpaceID),
					EnrollmentID: "enr-1",
				},
			},
		},
	}
	_, err := loadFinancialAgreementCoverages(ctx, mockTx, pricesTestSpaceID, sources)
	assert.EqualError(t, err, "load financial agreement coverage: simulated coverage get multi error")

	// 2. Coverage validation error (e.g. invalid SubjectRef)
	badEnrollment := &dbo4calendarius.FinancialAgreementEnrollmentDbo{
		IdentityStatus: financialEnrollmentIdentityVerified,
		HappeningID:    pricesTestHappeningID,
		ScopeKind:      calendariusmodels.FinancialEnrollmentScopeSubjects,
		SubjectRefs: []dbo4calendarius.FinancialEnrollmentSubjectRefDbo{
			{ExtensionID: "invalid ext id with spaces!", EntityID: "e1"},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dbo4calendarius.NewFinancialAgreementEnrollmentRecord(pricesTestSpaceID, "enr-bad", badEnrollment))
	}))

	validConfirmedSource := financialAgreementChargeSource{
		id: "s-bad-cov",
		value: dbo4calendarius.FinancialAgreementDbo{
			FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
				OwnerSpaceID:     string(pricesTestSpaceID),
				ReportingSpaceID: string(pricesTestSpaceID),
				EnrollmentID:     "enr-bad",
				HappeningID:      pricesTestHappeningID,
				State:            calendariusmodels.FinancialAgreementStateConfirmed,
				EffectiveFromISO: "2026-01-01",
			},
		},
	}

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := loadFinancialAgreementCoverages(ctx, tx, pricesTestSpaceID, []financialAgreementChargeSource{validConfirmedSource})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid financial agreement coverage")
		return nil
	})
}

func TestFinancialAgreementCharges_GrantsLoadingAndResolving(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)

	// Pre-populate many grants to exceed budget (> maxFinancialAgreementChargeSources)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for i := 0; i <= maxFinancialAgreementChargeSources; i++ {
			grantID := "grant-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
			grantRec := dalrecord.NewRecordWithData(
				dbo4calendarius.NewFinancialAgreementGrantKey(pricesTestSpaceID, string(pricesTestSpaceID), grantID),
				&dbo4calendarius.FinancialAgreementGrantDbo{
					OwnerSpaceID:  string(pricesTestSpaceID),
					AgreementID:   "agr-" + grantID,
					TermsRevision: 1,
					Party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)},
				},
			)
			if err := tx.Set(ctx, grantRec); err != nil {
				return err
			}
		}
		return nil
	}))

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, incomplete, err := loadFinancialAgreementChargeSourcesWithGrants(ctx, tx, pricesTestSpaceID)
		require.NoError(t, err)
		assert.True(t, incomplete)
		return nil
	})

	// 2. resolveFinancialAgreementGrantSources with GetMulti error
	failingTx := chargeEdgeMockTx{
		failGetMulti: func(_ []dalrecord.Record) error {
			return errors.New("simulated grant owner get error")
		},
	}
	grants := []financialAgreementGrantEntry{
		{
			ownerSpaceID:  "otherspace",
			agreementID:   "agr-other",
			termsRevision: 1,
			party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)},
		},
		// Duplicate crossSpace read to test exists branch (line 285)
		{
			ownerSpaceID:  "otherspace",
			agreementID:   "agr-other",
			termsRevision: 1,
			party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)},
		},
	}
	_, err := resolveFinancialAgreementGrantSources(ctx, failingTx, pricesTestSpaceID, nil, grants)
	assert.EqualError(t, err, "load financial agreement grant owners: simulated grant owner get error")
}

func TestFinancialAgreementCharges_ProjectChargesEdgeCases(t *testing.T) {
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	exclusiveEnd := from.AddDate(0, 1, 0)

	// 1. Ambiguous timezone
	hapAmbiguousTz := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "Europe/London"}}},
				"s2": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "America/Chicago"}}},
			},
		},
	}
	source := financialAgreementChargeSource{
		id: "agr-tz",
		value: dbo4calendarius.FinancialAgreementDbo{
			FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
				OwnerSpaceID:         string(pricesTestSpaceID),
				ReportingSpaceID:     string(pricesTestSpaceID),
				ReportingAmountMinor: 1000,
				EffectiveFromISO:     "2026-01-01",
				AcceptedPrice:        dbo4calendarius.AcceptedFinancialPriceDbo{TermUnit: "month", TermLength: 1, Currency: "EUR"},
				Payers:               []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, AmountMinor: 1000}},
				Receivers:            []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-rec"}, AmountMinor: 1000}},
			},
		},
	}
	charges := projectOneFinancialAgreementCharges(source, hapAmbiguousTz, from, exclusiveEnd, nil)
	require.Len(t, charges, 1)
	assert.Contains(t, charges[0].Diagnostics, "owner_timezone_ambiguous")

	// 2. Unsupported term basis
	hapValid := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "Europe/Dublin"}}},
			},
		},
	}
	sourceBadTerm := source
	sourceBadTerm.value.AcceptedPrice.TermUnit = "century"
	charges = projectOneFinancialAgreementCharges(sourceBadTerm, hapValid, from, exclusiveEnd, nil)
	require.Len(t, charges, 1)
	assert.Contains(t, charges[0].Diagnostics, "unsupported_term")

	// 3. Mixed financial sides
	sourceMixedSides := source
	sourceMixedSides.value.Receivers = append(sourceMixedSides.value.Receivers, dbo4calendarius.FinancialPartyShareDbo{
		Party:       dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)},
		AmountMinor: 500,
	})
	charges = projectOneFinancialAgreementCharges(sourceMixedSides, hapValid, from, exclusiveEnd, nil)
	require.Len(t, charges, 1)
	assert.Contains(t, charges[0].Diagnostics, "mixed_financial_sides")

	// 4. Occurrence service with cancellation and date adjustment
	sourceOccurrence := source
	sourceOccurrence.value.HappeningID = "hap-occ"
	sourceOccurrence.value.AcceptedPrice.TermUnit = "single"
	sourceOccurrence.value.AcceptedPrice.TermLength = 1

	hapOcc := dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"occ-slot": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing:   dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "10:00"}, End: dbo4calendarius.DateTime{Time: "11:00"}, TimeZone: "UTC"},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
					},
				},
			},
		},
	}

	// Create days with cancellation and date adjustment
	days := map[string]*dbo4calendarius.CalendarDayDbo{
		"2026-09-07": {
			HappeningIDs: []string{sourceOccurrence.value.HappeningID},
			HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{
				sourceOccurrence.value.HappeningID: {
					Slots: map[string]*dbo4calendarius.SlotAdjustment{
						"occ-slot": {
							Cancellation: &dbo4calendarius.Cancellation{},
						},
					},
				},
			},
		},
		"2026-09-14": {
			HappeningIDs: []string{sourceOccurrence.value.HappeningID},
			HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{
				sourceOccurrence.value.HappeningID: {
					Slots: map[string]*dbo4calendarius.SlotAdjustment{
						"occ-slot": {
							Adjustment: &dbo4calendarius.HappeningSlot{
								HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
									Timing: dbo4calendarius.Timing{
										Start: dbo4calendarius.DateTime{Date: "2026-09-15"},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	charges = projectOneFinancialAgreementCharges(sourceOccurrence, hapOcc, from, exclusiveEnd, days)
	assert.NotEmpty(t, charges)
	var foundCancellation, foundDateAdj bool
	for _, c := range charges {
		for _, d := range c.Diagnostics {
			if d == "cancellation_financial_effect_unknown" {
				foundCancellation = true
			}
			if d == "date_adjustment_financial_effect_unknown" {
				foundDateAdj = true
			}
		}
	}
	assert.True(t, foundCancellation)
	assert.True(t, foundDateAdj)

	// 5. Occurrence out of date bounds (date < EffectiveFromISO or date > EffectiveToISO)
	sourceBounded := sourceOccurrence
	sourceBounded.value.EffectiveFromISO = "2026-09-10"
	sourceBounded.value.EffectiveToISO = "2026-09-20"
	loc, _ := time.LoadLocation("UTC")
	occCharges := occurrenceAgreementCharges(sourceBounded, hapOcc, from, exclusiveEnd, nil, calendariusmodels.FinancialChargeDirectionIncome, "UTC", loc)
	for _, c := range occCharges {
		assert.GreaterOrEqual(t, c.EconomicPeriod.StartDate, "2026-09-10")
		assert.LessOrEqual(t, c.EconomicPeriod.StartDate, "2026-09-20")
	}

	// 6. Partial month overlap ("partial_billing_period_policy_unknown")
	sourcePartial := source
	sourcePartial.value.EffectiveFromISO = "2026-09-15" // Starts in middle of month
	charges = projectOneFinancialAgreementCharges(sourcePartial, hapValid, from, exclusiveEnd, nil)
	require.Len(t, charges, 1)
	assert.Contains(t, charges[0].Diagnostics, "partial_billing_period_policy_unknown")

	// 7. Normalized service with attributions
	sourceNorm := source
	sourceNorm.value.AcceptedPrice.TermUnit = "year"
	sourceNorm.value.AcceptedPrice.TermLength = 1
	sourceNorm.value.ContactAttributions = []dbo4calendarius.FinancialAttributionDbo{{ID: "c1", AmountMinor: 500}, {ID: "c2", AmountMinor: 500}}
	sourceNorm.value.AssetAttributions = []dbo4calendarius.FinancialAttributionDbo{{ID: "a1", AmountMinor: 1000}}
	charges = projectOneFinancialAgreementCharges(sourceNorm, hapValid, from, exclusiveEnd, nil)
	require.Len(t, charges, 1)
	assert.Len(t, charges[0].ContactAttributions, 2)
	assert.Len(t, charges[0].AssetAttributions, 1)

	// 8. Normalized amount allocation error
	sourceNormBad := sourceNorm
	sourceNormBad.value.AcceptedPrice.TermUnit = "week"
	sourceNormBad.value.AcceptedPrice.TermLength = 1
	sourceNormBad.value.ReportingAmountMinor = calendariusmodels.MaxJavaScriptSafeInteger
	charges = projectOneFinancialAgreementCharges(sourceNormBad, hapValid, from, exclusiveEnd, nil)
	require.Len(t, charges, 1)
	assert.Contains(t, charges[0].Diagnostics, "normalized_amount_out_of_range")
}

func TestFinancialAgreementCharges_FullProjectAndResolveEdges(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)

	// Create test provider
	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(pricesTestSpaceID),
		FromMonthISO:     "2026-09",
		Months:           1,
		PageSize:         10,
	}

	// 1. tx.GetMulti error in projectFinancialAgreementCharges
	mockTx := chargeEdgeMockTx{
		ReadwriteTransaction: nil,
		failGetMulti: func(_ []dalrecord.Record) error {
			return errors.New("simulated project get multi error")
		},
	}
	sources := []financialAgreementChargeSource{
		{
			id: "s1",
			value: dbo4calendarius.FinancialAgreementDbo{
				Revision: 1,
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					OwnerSpaceID:         string(pricesTestSpaceID),
					ReportingSpaceID:     string(pricesTestSpaceID),
					EnrollmentID:         "enr-1",
					HappeningID:          pricesTestHappeningID,
					TermsRevision:        1,
					State:                calendariusmodels.FinancialAgreementStateRecordedExternal,
					ExternallyRecorded:   true,
					ReportingSpaceSide:   calendariusmodels.FinancialAgreementSidePayer,
					EffectiveFromISO:     "2026-01-01",
					ReportingAmountMinor: 1000,
					Confirmations:        []dbo4calendarius.FinancialConfirmationDbo{},
					AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
						PriceID:       "p1",
						PriceRevision: 1,
						AmountMinor:   1000,
						Currency:      "EUR",
						Quantity:      1,
						TermUnit:      "month",
						TermLength:    1,
					},
					Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, AmountMinor: 1000}},
					Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-rec"}, AmountMinor: 1000}},
				},
			},
		},
	}
	_, err := projectFinancialAgreementCharges(ctx, mockTx, nil, query, sources)
	assert.EqualError(t, err, "load financial agreement charge owners: simulated project get multi error")

	// 2. Fact validation error (e.g. invalid ReportingSpaceID on fact)
	invalidFactSource := sources[0]
	invalidFactSource.value.ReportingSpaceID = "invalid space id with spaces!"
	badQuery := query
	badQuery.ReportingSpaceID = "invalid space id with spaces!"
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := projectFinancialAgreementCharges(ctx, tx, nil, badQuery, []financialAgreementChargeSource{invalidFactSource})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid financial agreement")
		return nil
	})

	// 3. ResolveFinancialAgreementCharge with unauthorized error
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.ResolveFinancialAgreementCharge(ctx, tx, "non-member-user", query, pricesTestHappeningID, "month:2026-09", "")
		assert.ErrorIs(t, err, calendariusmodels.ErrFinancialOccurrenceUnauthorized)
		return nil
	})
}

func TestFinancialAgreementCharges_ResolveAndListErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)

	// Seed valid agreement for pricesTestSpaceID
	validAgr := &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:         string(pricesTestSpaceID),
			ReportingSpaceID:     string(pricesTestSpaceID),
			EnrollmentID:         "enr-1",
			HappeningID:          pricesTestHappeningID,
			TermsRevision:        1,
			State:                calendariusmodels.FinancialAgreementStateRecordedExternal,
			ExternallyRecorded:   true,
			ReportingSpaceSide:   calendariusmodels.FinancialAgreementSidePayer,
			EffectiveFromISO:     "2026-09-01",
			ReportingAmountMinor: 1000,
			Confirmations:        []dbo4calendarius.FinancialConfirmationDbo{},
			AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
				PriceID:       "p1",
				PriceRevision: 1,
				AmountMinor:   1000,
				Currency:      "EUR",
				Quantity:      1,
				TermUnit:      "month",
				TermLength:    1,
			},
			Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, AmountMinor: 1000}},
			Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-rec"}, AmountMinor: 1000}},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, "agr-test"), validAgr))
	}))

	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(pricesTestSpaceID),
		FromMonthISO:     "2026-09",
		Months:           1,
		PageSize:         10,
	}

	var dummyTx dal.ReadwriteTransaction
	_ = db.RunReadwriteTransaction(ctx, func(_ context.Context, tx dal.ReadwriteTransaction) error {
		dummyTx = tx
		return nil
	})

	// 1. Resolve: invalid occurrenceID
	_, err := provider.ResolveFinancialAgreementCharge(ctx, dummyTx, pricesTestUserID, query, pricesTestHappeningID, "../bad", "")
	assert.Error(t, err)

	// 2. Resolve: load error inside worker
	mockTxLoadErr := chargeEdgeMockTx{
		ReadwriteTransaction: dummyTx,
		failExecuteQuery: func(_ dal.Query) error {
			return errors.New("simulated load error in resolve")
		},
	}
	_, err = provider.ResolveFinancialAgreementCharge(ctx, mockTxLoadErr, pricesTestUserID, query, pricesTestHappeningID, "month:2026-09", "")
	assert.Error(t, err)

	// 3. Resolve: incomplete (budget exceeded)
	spaceBudgetID := coretypes.SpaceID("spacebudget")
	seedCustomSpace(t, ctx, db, spaceBudgetID)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		moduleRec := dalrecord.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(spaceBudgetID, const4calendarius.ExtensionID), &dbo4calendarius.CalendariusSpaceDbo{})
		_ = tx.Set(ctx, moduleRec)
		for i := 0; i <= maxFinancialAgreementChargeSources; i++ {
			grantID := "grant-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
			grantRec := dalrecord.NewRecordWithData(
				dbo4calendarius.NewFinancialAgreementGrantKey(spaceBudgetID, string(spaceBudgetID), grantID),
				&dbo4calendarius.FinancialAgreementGrantDbo{
					OwnerSpaceID:  string(spaceBudgetID),
					AgreementID:   "agr-" + grantID,
					TermsRevision: 1,
					Party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(spaceBudgetID)},
				},
			)
			_ = tx.Set(ctx, grantRec)
		}
		return nil
	})

	budgetQuery := query
	budgetQuery.ReportingSpaceID = string(spaceBudgetID)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err = provider.ResolveFinancialAgreementCharge(ctx, tx, pricesTestUserID, budgetQuery, pricesTestHappeningID, "month:2026-09", "")
		assert.ErrorIs(t, err, calendariusmodels.ErrFinancialOccurrenceQueryTooBroad)
		return nil
	})

	// 4. List: incomplete (source limit)
	page, err := provider.ListFinancialAgreementCharges(ctx, pricesTestUserID, budgetQuery)
	require.NoError(t, err)
	assert.False(t, page.SnapshotConsistent)
	assert.Equal(t, "source_limit", page.IncompleteReason)

	// 5. List: loadErr != nil
	mockDBQueryErr := chargeEdgeMockDB{
		DB: db,
		getTx: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return chargeEdgeMockTx{
				ReadwriteTransaction: tx,
				failExecuteQuery: func(_ dal.Query) error {
					return errors.New("simulated query failure")
				},
			}
		},
	}
	_, err = NewFinancialOccurrenceProvider(mockDBQueryErr).ListFinancialAgreementCharges(ctx, pricesTestUserID, query)
	assert.Error(t, err)

	// 6. List: coverage loadErr != nil
	mockDBCovErr := chargeEdgeMockDB{
		DB: db,
		getTx: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return chargeEdgeMockTx{
				ReadwriteTransaction: tx,
				failGetMulti: func(records []dalrecord.Record) error {
					if len(records) > 0 && records[0].Key().Collection() == dbo4calendarius.FinancialAgreementEnrollmentsCollection {
						return errors.New("simulated coverage get multi failure")
					}
					return nil
				},
			}
		},
	}
	_, err = NewFinancialOccurrenceProvider(mockDBCovErr).ListFinancialAgreementCharges(ctx, pricesTestUserID, query)
	assert.Error(t, err)

	// 7. List: cursorErr != nil
	badCursorQuery := query
	badCursorQuery.Cursor = "invalid-cursor-value"
	_, err = provider.ListFinancialAgreementCharges(ctx, pricesTestUserID, badCursorQuery)
	assert.Error(t, err)

	// 8. List: stale cursor (offset > len(charges))
	validPage, err := provider.ListFinancialAgreementCharges(ctx, pricesTestUserID, query)
	require.NoError(t, err)
	staleQuery := query
	staleQuery.Cursor = encodeFinancialAgreementChargeCursor(query, len(validPage.Charges)+10, validPage.SnapshotDigest)
	_, err = provider.ListFinancialAgreementCharges(ctx, pricesTestUserID, staleQuery)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cursor is stale")

	// 9. List & Resolve: projectionErr != nil
	corruptSpaceID := coretypes.SpaceID("spacecorrupt")
	seedCustomSpace(t, ctx, db, corruptSpaceID)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		moduleRec := dalrecord.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(corruptSpaceID, const4calendarius.ExtensionID), &dbo4calendarius.CalendariusSpaceDbo{})
		_ = tx.Set(ctx, moduleRec)
		agrRec := dalrecord.NewRecordWithData(
			dbo4calendarius.NewFinancialAgreementKey(corruptSpaceID, "agr-corrupt"),
			&dbo4calendarius.FinancialAgreementDbo{
				Revision: 0,
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					OwnerSpaceID:     string(corruptSpaceID),
					ReportingSpaceID: string(corruptSpaceID),
					State:            calendariusmodels.FinancialAgreementStateRecordedExternal,
				},
			},
		)
		return tx.Set(ctx, agrRec)
	})
	corruptQuery := query
	corruptQuery.ReportingSpaceID = string(corruptSpaceID)
	_, err = provider.ListFinancialAgreementCharges(ctx, pricesTestUserID, corruptQuery)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid financial agreement")

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err = provider.ResolveFinancialAgreementCharge(ctx, tx, pricesTestUserID, corruptQuery, pricesTestHappeningID, "month:2026-09", "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid financial agreement")
		return nil
	})

	// 10. List: tie breaker sorting by ChargeID (line 132)
	multiSlotSpaceID := coretypes.SpaceID("spacemultislot")
	seedCustomSpace(t, ctx, db, multiSlotSpaceID)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		moduleRec := dalrecord.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(multiSlotSpaceID, const4calendarius.ExtensionID), &dbo4calendarius.CalendariusSpaceDbo{})
		if err := tx.Set(ctx, moduleRec); err != nil {
			return err
		}
		hapDbo := &dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Kind:   dbo4calendarius.HappeningKindActivity,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Multi Slot Class",
				Slots: map[string]*dbo4calendarius.HappeningSlot{
					"s-morning": {
						HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Timing:   dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "10:00"}, End: dbo4calendarius.DateTime{Time: "11:00"}, TimeZone: "UTC"},
							Repeats:  dbo4calendarius.RepeatPeriodWeekly,
							Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
						},
					},
					"s-afternoon": {
						HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Timing:   dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "14:00"}, End: dbo4calendarius.DateTime{Time: "15:00"}, TimeZone: "UTC"},
							Repeats:  dbo4calendarius.RepeatPeriodWeekly,
							Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
						},
					},
				},
			},
		}
		hapDbo.UserIDs = []string{pricesTestUserID}
		hapDbo.RelatedIDs = []string{"-"}
		hapRec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(multiSlotSpaceID, "hap-multi"), hapDbo)
		if err := tx.Set(ctx, hapRec); err != nil {
			return err
		}
		enrRec := dbo4calendarius.NewFinancialAgreementEnrollmentRecord(multiSlotSpaceID, "enr-multi", &dbo4calendarius.FinancialAgreementEnrollmentDbo{
			IdentityStatus: financialEnrollmentIdentityVerified,
			HappeningID:    "hap-multi",
			ScopeKind:      calendariusmodels.FinancialEnrollmentScopeWholeHappening,
		})
		if err := tx.Set(ctx, enrRec); err != nil {
			return err
		}
		agrRec := dalrecord.NewRecordWithData(
			dbo4calendarius.NewFinancialAgreementKey(multiSlotSpaceID, "agr-multi"),
			&dbo4calendarius.FinancialAgreementDbo{
				Revision: 1,
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					OwnerSpaceID:         string(multiSlotSpaceID),
					ReportingSpaceID:     string(multiSlotSpaceID),
					EnrollmentID:         "enr-multi",
					HappeningID:          "hap-multi",
					TermsRevision:        1,
					State:                calendariusmodels.FinancialAgreementStateRecordedExternal,
					ExternallyRecorded:   true,
					ReportingSpaceSide:   calendariusmodels.FinancialAgreementSidePayer,
					EffectiveFromISO:     "2026-09-01",
					ReportingAmountMinor: 1000,
					Confirmations:        []dbo4calendarius.FinancialConfirmationDbo{},
					AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
						PriceID:       "p1",
						PriceRevision: 1,
						AmountMinor:   1000,
						Currency:      "EUR",
						Quantity:      1,
						TermUnit:      "single",
						TermLength:    1,
					},
					Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(multiSlotSpaceID)}, AmountMinor: 1000}},
					Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-rec"}, AmountMinor: 1000}},
				},
			},
		)
		return tx.Set(ctx, agrRec)
	}))
	multiQuery := query
	multiQuery.ReportingSpaceID = string(multiSlotSpaceID)
	multiPage, err := provider.ListFinancialAgreementCharges(ctx, pricesTestUserID, multiQuery)
	require.NoError(t, err)
	assert.NotEmpty(t, multiPage.Charges)
}

func TestFinancialAgreementCharges_SourcesGrantsAndDaysEdges(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)

	var dummyTx dal.ReadwriteTransaction
	_ = db.RunReadwriteTransaction(ctx, func(_ context.Context, tx dal.ReadwriteTransaction) error {
		dummyTx = tx
		return nil
	})

	// 1. loadFinancialAgreementCoverages: source does not match (line 180 continue)
	unmatchedSource := financialAgreementChargeSource{
		id: "s-unmatched",
		value: dbo4calendarius.FinancialAgreementDbo{
			FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
				OwnerSpaceID:     string(pricesTestSpaceID),
				ReportingSpaceID: "other-space",
				EnrollmentID:     "enr-1",
				HappeningID:      pricesTestHappeningID,
			},
		},
	}
	covs, err := loadFinancialAgreementCoverages(ctx, dummyTx, pricesTestSpaceID, []financialAgreementChargeSource{unmatchedSource})
	require.NoError(t, err)
	assert.Empty(t, covs)

	// 2. Query errors in loadFinancialAgreementChargeSources & loadFinancialAgreementGrantsForSpace
	failingTx := chargeEdgeMockTx{
		ReadwriteTransaction: dummyTx,
		failExecuteQuery: func(_ dal.Query) error {
			return errors.New("simulated query error")
		},
	}
	_, err = loadFinancialAgreementChargeSources(ctx, failingTx, pricesTestSpaceID)
	assert.EqualError(t, err, "load financial agreement charge sources: simulated query error")

	_, err = loadFinancialAgreementGrantsForSpace(ctx, failingTx, pricesTestSpaceID)
	assert.EqualError(t, err, "load financial agreement grants: simulated query error")

	// 3. Error propagation in loadFinancialAgreementChargeSourcesWithGrants (lines 414, 418, 425)
	_, _, err = loadFinancialAgreementChargeSourcesWithGrants(ctx, failingTx, pricesTestSpaceID)
	assert.EqualError(t, err, "load financial agreement charge sources: simulated query error")

	queryCount := 0
	failingGrantsTx := chargeEdgeMockTx{
		ReadwriteTransaction: dummyTx,
		failExecuteQuery: func(_ dal.Query) error {
			queryCount++
			if queryCount == 2 {
				return errors.New("simulated grants query error")
			}
			return nil
		},
	}
	_, _, err = loadFinancialAgreementChargeSourcesWithGrants(ctx, failingGrantsTx, pricesTestSpaceID)
	assert.EqualError(t, err, "load financial agreement grants: simulated grants query error")

	// 4. Sort grants by ownerSpaceID (line 250)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		g1 := dalrecord.NewRecordWithData(
			dbo4calendarius.NewFinancialAgreementGrantKey(pricesTestSpaceID, "spaceb", "agr1"),
			&dbo4calendarius.FinancialAgreementGrantDbo{OwnerSpaceID: "spaceb", AgreementID: "agr1", TermsRevision: 1},
		)
		g2 := dalrecord.NewRecordWithData(
			dbo4calendarius.NewFinancialAgreementGrantKey(pricesTestSpaceID, "spacea", "agr2"),
			&dbo4calendarius.FinancialAgreementGrantDbo{OwnerSpaceID: "spacea", AgreementID: "agr2", TermsRevision: 1},
		)
		_ = tx.Set(ctx, g1)
		_ = tx.Set(ctx, g2)
		return nil
	}))
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		grants, err := loadFinancialAgreementGrantsForSpace(ctx, tx, pricesTestSpaceID)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(grants), 2)
		return nil
	})

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		failingGrantGetMultiTx := chargeEdgeMockTx{
			ReadwriteTransaction: tx,
			failGetMulti: func(records []dalrecord.Record) error {
				if len(records) > 0 && records[0].Key().Collection() == dbo4calendarius.FinancialAgreementsCollection {
					return errors.New("simulated grant owner get error")
				}
				return nil
			},
		}
		_, _, err = loadFinancialAgreementChargeSourcesWithGrants(ctx, failingGrantGetMultiTx, pricesTestSpaceID)
		assert.EqualError(t, err, "load financial agreement grant owners: simulated grant owner get error")
		return nil
	})

	// 5. resolveFinancialAgreementGrantSources: financialAgreementViewForGrant returns false (line 307 continue)
	// And sort resolved grant sources by id (line 311)
	ownerWithAgreements := &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:         "spaceowner",
			ReportingSpaceID:     "spaceowner",
			TermsRevision:        1,
			State:                calendariusmodels.FinancialAgreementStateConfirmed,
			ReportingSpaceSide:   calendariusmodels.FinancialAgreementSidePayer,
			ReportingAmountMinor: 1000,
			Payers:               []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "spaceowner"}, AmountMinor: 1000}},
			Receivers:            []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "spacerec"}, AmountMinor: 1000}},
		},
	}
	grantParties := []financialAgreementGrantEntry{
		{
			ownerSpaceID:  "spaceowner",
			agreementID:   "agr-z",
			termsRevision: 1,
			party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-stranger"},
		},
		{
			ownerSpaceID:  "spaceowner",
			agreementID:   "agr-z",
			termsRevision: 1,
			party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "spaceowner"},
		},
		{
			ownerSpaceID:  "spaceowner",
			agreementID:   "agr-a",
			termsRevision: 1,
			party:         dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "spaceowner"},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_ = tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey("spaceowner", "agr-z"), ownerWithAgreements))
		_ = tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey("spaceowner", "agr-a"), ownerWithAgreements))
		return nil
	}))
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		resSources, err := resolveFinancialAgreementGrantSources(ctx, tx, pricesTestSpaceID, nil, grantParties)
		require.NoError(t, err)
		assert.Len(t, resSources, 2)
		assert.Equal(t, "agr-a", resSources[0].id)
		assert.Equal(t, "agr-z", resSources[1].id)
		return nil
	})

	// 6. projectFinancialAgreementCharges: lines 463, 466, 506, 513-514, 543, 562
	sourcesToProject := []financialAgreementChargeSource{
		{
			id: "s-mismatch",
			value: dbo4calendarius.FinancialAgreementDbo{
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					ReportingSpaceID: "other-space",
				},
			},
		},
		{
			id: "s-draft",
			value: dbo4calendarius.FinancialAgreementDbo{
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					ReportingSpaceID: string(pricesTestSpaceID),
					State:            calendariusmodels.FinancialAgreementStateOffered,
				},
			},
		},
		{
			id: "s-nohap",
			value: dbo4calendarius.FinancialAgreementDbo{
				Revision: 1,
				FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
					OwnerSpaceID:         string(pricesTestSpaceID),
					ReportingSpaceID:     string(pricesTestSpaceID),
					EnrollmentID:         "enr-nohap",
					HappeningID:          "hap-nonexistent",
					TermsRevision:        1,
					State:                calendariusmodels.FinancialAgreementStateRecordedExternal,
					ExternallyRecorded:   true,
					ReportingSpaceSide:   calendariusmodels.FinancialAgreementSidePayer,
					EffectiveFromISO:     "2026-09-01",
					ReportingAmountMinor: 1000,
					Confirmations:        []dbo4calendarius.FinancialConfirmationDbo{},
					AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
						PriceID:       "p1",
						PriceRevision: 1,
						AmountMinor:   1000,
						Currency:      "EUR",
						Quantity:      1,
						TermUnit:      "month",
						TermLength:    1,
					},
					Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, AmountMinor: 1000}},
					Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-rec"}, AmountMinor: 1000}},
				},
			},
		},
	}
	fromQ := calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(pricesTestSpaceID),
		FromMonthISO:     "2026-09",
		Months:           1,
		PageSize:         10,
	}
	charges, err := projectFinancialAgreementCharges(ctx, dummyTx, nil, fromQ, sourcesToProject)
	require.NoError(t, err)
	assert.Len(t, charges, 1)
	assert.Contains(t, charges[0].Diagnostics, "source_identity_unavailable")

	// loadAgreementChargeDays: ambiguous timezone (line 543)
	ambiguousHapSource := []agreementHappeningDaySource{
		{
			ownerSpaceID: pricesTestSpaceID,
			happening: dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Slots: map[string]*dbo4calendarius.HappeningSlot{
						"s1": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "Europe/London"}}},
						"s2": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "America/Chicago"}}},
					},
				},
			},
		},
	}
	fromT := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	toT := fromT.AddDate(0, 1, 0)
	daysMap, err := loadAgreementChargeDays(ctx, dummyTx, ambiguousHapSource, fromT, toT)
	require.NoError(t, err)
	assert.Empty(t, daysMap)

	// loadAgreementChargeDays: tx.GetMulti error (line 562)
	validHapSource := []agreementHappeningDaySource{
		{
			ownerSpaceID: pricesTestSpaceID,
			happening: dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Slots: map[string]*dbo4calendarius.HappeningSlot{
						"s1": {
							HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
								Timing:   dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "10:00"}, End: dbo4calendarius.DateTime{Time: "11:00"}, TimeZone: "UTC"},
								Repeats:  dbo4calendarius.RepeatPeriodWeekly,
								Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
							},
						},
					},
				},
			},
		},
	}
	failingDaysTx := chargeEdgeMockTx{
		ReadwriteTransaction: dummyTx,
		failGetMulti: func(_ []dalrecord.Record) error {
			return errors.New("simulated calendar day get error")
		},
	}
	_, err = loadAgreementChargeDays(ctx, failingDaysTx, validHapSource, fromT, toT)
	assert.EqualError(t, err, "load agreement charge calendar days: simulated calendar day get error")

	// projectFinancialAgreementCharges: error from loadAgreementChargeDays (line 506)
	validSourceWithHappening := financialAgreementChargeSource{
		id: "s-valid-hap",
		value: dbo4calendarius.FinancialAgreementDbo{
			Revision: 1,
			FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
				OwnerSpaceID:         string(pricesTestSpaceID),
				ReportingSpaceID:     string(pricesTestSpaceID),
				EnrollmentID:         "enr-1",
				HappeningID:          pricesTestHappeningID,
				TermsRevision:        1,
				State:                calendariusmodels.FinancialAgreementStateRecordedExternal,
				ExternallyRecorded:   true,
				ReportingSpaceSide:   calendariusmodels.FinancialAgreementSidePayer,
				EffectiveFromISO:     "2026-09-01",
				ReportingAmountMinor: 1000,
				Confirmations:        []dbo4calendarius.FinancialConfirmationDbo{},
				AcceptedPrice: dbo4calendarius.AcceptedFinancialPriceDbo{
					PriceID:       "p1",
					PriceRevision: 1,
					AmountMinor:   1000,
					Currency:      "EUR",
					Quantity:      1,
					TermUnit:      "month",
					TermLength:    1,
				},
				Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, AmountMinor: 1000}},
				Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "sp-rec"}, AmountMinor: 1000}},
			},
		},
	}
	seedRecurringHappeningWithParticipant(t, ctx, db)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		failingDaysInProjectTx := chargeEdgeMockTx{
			ReadwriteTransaction: tx,
			failGetMulti: func(records []dalrecord.Record) error {
				if len(records) > 0 && records[0].Key().Collection() == dbo4calendarius.DaysCollection {
					return errors.New("simulated days get multi failure in project")
				}
				return nil
			},
		}
		_, err = projectFinancialAgreementCharges(ctx, failingDaysInProjectTx, nil, fromQ, []financialAgreementChargeSource{validSourceWithHappening})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "simulated days get multi failure in project")
		return nil
	}))

	// 7. decorateAgreementCharges with SubjectRefs (line 718)
	enrWithSubjects := dbo4calendarius.FinancialAgreementEnrollmentDbo{
		ScopeKind: calendariusmodels.FinancialEnrollmentScopeSubjects,
		SubjectRefs: []dbo4calendarius.FinancialEnrollmentSubjectRefDbo{
			{ExtensionID: "contactus", EntityID: "c1"},
		},
	}
	decorated := decorateAgreementCharges([]calendariusmodels.FinancialAgreementChargeFact{{}}, dbo4calendarius.HappeningDbo{HappeningBase: dbo4calendarius.HappeningBase{Title: "T"}}, enrWithSubjects)
	require.Len(t, decorated, 1)
	require.NotNil(t, decorated[0].EnrollmentScope)
	assert.Len(t, decorated[0].EnrollmentScope.Subjects, 1)
}

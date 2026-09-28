package facade4calendarius

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/decimal"
	"github.com/strongo/strongoapp/with"
)

type commitmentCustomGetMultiDB struct {
	dal.DB
	failOnCall int
	err        error
}

func (f *commitmentCustomGetMultiDB) RunReadwriteTransaction(ctx context.Context, fTx dal.RWTxWorker, options ...dal.TransactionOption) error {
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrappedTx := &commitmentCustomGetMultiTx{
			ReadwriteTransaction: tx,
			failOnCall:           f.failOnCall,
			err:                  f.err,
		}
		return fTx(ctx, wrappedTx)
	}, options...)
}

type commitmentCustomGetMultiTx struct {
	dal.ReadwriteTransaction
	failOnCall int
	err        error
	callCount  int
}

func (f *commitmentCustomGetMultiTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	f.callCount++
	if f.callCount == f.failOnCall {
		return f.err
	}
	return f.ReadwriteTransaction.GetMulti(ctx, records)
}

func TestFinancialCommitmentProviderReturnsOwnerFacts(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	request := priceRequest(1200)
	request.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), request); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 2, PageSize: 1}
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialCommitments(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	if page.HasMore || page.NextCursor != "" || page.Facts == nil || len(page.Facts) != 1 {
		t.Fatalf("page = %+v", page)
	}
	fact := page.Facts[0]
	if fact.SpaceID != string(pricesTestSpaceID) || fact.HappeningID != pricesTestHappeningID || fact.PriceRevision != 1 || len(fact.Prices) != 1 || fact.Prices[0].AmountMinor != 1200 || fact.Prices[0].ExpenseQuantity != 2 || fact.Prices[0].Term.Unit != "single" || fact.Prices[0].Periods == nil {
		t.Fatalf("fact = %+v", fact)
	}
	if len(fact.Occurrences) != 9 || fact.Occurrences[0].ContactLinks[0].ContactID != pricesTestContactID || fact.Occurrences[0].OccurrenceID == "" {
		t.Fatalf("occurrences = %+v", fact.Occurrences)
	}
}

func TestFinancialCommitmentProviderPreservesAdditivePricesAndMonthlyIdentity(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	request := priceRequest(1200)
	request.Prices = append(request.Prices, &dbo4calendarius.HappeningPrice{
		Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(5000)), ExpenseQuantity: 1,
	})
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), request); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 2, PageSize: 1}
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialCommitments(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	prices := page.Facts[0].Prices
	if len(prices) != 2 || prices[0].PriceID != "month1" || len(prices[0].Periods) != 2 || prices[0].Periods[0].OccurrenceID != "month:2026-09" || prices[1].PriceID != "single1" || len(prices[1].Periods) != 0 {
		t.Fatalf("prices = %+v", prices)
	}
}

func TestFinancialCommitmentProviderChecksAuthorizationAndCursorScope(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 1}
	if _, err := provider.ListFinancialCommitments(ctx, "nonmember", query); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized) {
		t.Fatalf("nonmember error = %v", err)
	}
	query.Cursor = encodeFinancialCommitmentCursor(query, 0, "wrong-source")
	if _, err := provider.ListFinancialCommitments(ctx, pricesTestUserID, query); err == nil {
		t.Fatal("stale cursor accepted")
	}
}

func TestFinancialCommitmentCursorRoundTrip(t *testing.T) {
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: "space1", FromMonthISO: "2026-09", Months: 2, PageSize: 1}
	query.Cursor = encodeFinancialCommitmentCursor(query, 3, "digest")
	if offset, err := decodeFinancialCommitmentCursor(query, "digest"); err != nil || offset != 3 {
		t.Fatalf("offset=%d err=%v", offset, err)
	}
	query.Cursor = "not-base64"
	if _, err := decodeFinancialCommitmentCursor(query, "digest"); err == nil {
		t.Fatal("malformed cursor accepted")
	}
}

func TestFinancialCommitmentProvider_NilOrEmptyDB(t *testing.T) {
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 1}
	_, err := (*FinancialOccurrenceProvider)(nil).ListFinancialCommitments(context.Background(), pricesTestUserID, query)
	assert.Error(t, err)
	_, err = (&FinancialOccurrenceProvider{}).ListFinancialCommitments(context.Background(), pricesTestUserID, query)
	assert.Error(t, err)
}

func TestFinancialCommitmentProvider_InvalidQuery(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	provider := NewFinancialOccurrenceProvider(db)
	_, err := provider.ListFinancialCommitments(ctx, pricesTestUserID, calendariusmodels.FinancialCommitmentQuery{})
	assert.Error(t, err)
}

func TestFinancialCommitmentProvider_StaleOffsetCursor(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 1}

	var spaceModule dal4calendarius.CalendariusSpaceEntry
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceModule = dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		return tx.Get(ctx, spaceModule.Record)
	}))
	happeningIDs := []string{pricesTestHappeningID}
	digest := financialCommitmentSourceDigest(happeningIDs, spaceModule.Data.RecurringHappenings)
	query.Cursor = encodeFinancialCommitmentCursor(query, 10, digest)
	_, err := provider.ListFinancialCommitments(ctx, pricesTestUserID, query)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "financial commitment cursor is stale")
}

func TestFinancialCommitmentProvider_GetMultiErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	// Call 2 fails: loading happening sources (call 1 was space & module records)
	customDB1 := &commitmentCustomGetMultiDB{DB: db, failOnCall: 2, err: errors.New("fail on sources")}
	provider1 := NewFinancialOccurrenceProvider(customDB1)
	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 1}
	_, err := provider1.ListFinancialCommitments(ctx, pricesTestUserID, query)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "load financial commitment sources")

	// Call 3 fails: loading calendar days in loadFinancialOccurrenceDays
	customDB2 := &commitmentCustomGetMultiDB{DB: db, failOnCall: 3, err: errors.New("fail on days")}
	provider2 := NewFinancialOccurrenceProvider(customDB2)
	_, err = provider2.ListFinancialCommitments(ctx, pricesTestUserID, query)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "load calendar-day financial effects")
}

func newValidBrief(title string) *dbo4calendarius.CalendarHappeningBrief {
	return dbo4calendarius.NewCalendarHappeningBriefFromDbo(&dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindActivity,
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  title,
			Slots: map[string]*dbo4calendarius.HappeningSlot{"s1": {
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
						End:   dbo4calendarius.DateTime{Date: "2026-09-15"},
					},
					Repeats:  dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []string{"mo"},
				},
			}},
		},
	})
}

func TestFinancialCommitmentProvider_SkipNonActiveOrNonRecurring(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)

	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		spaceEntry.Data.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
			"h-missing":  newValidBrief("Missing"),
			"h-single":   newValidBrief("Single"),
			"h-archived": newValidBrief("Archived"),
		}
		if err := tx.Set(ctx, spaceEntry.Record); err != nil {
			return err
		}
		slotWeekly := &dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Time: "18:00"},
					End:   dbo4calendarius.DateTime{Time: "19:00"},
				},
				Repeats:  dbo4calendarius.RepeatPeriodWeekly,
				Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
			},
		}
		singleDbo := dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-single"),
			&dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Kind:   dbo4calendarius.HappeningKindActivity,
					Type:   dbo4calendarius.HappeningTypeSingle,
					Status: dbo4calendarius.HappeningStatusActive,
					Title:  "Single",
					Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": slotWeekly},
				},
				DatesFields: with.DatesFields{Dates: []string{"2026-09-01"}},
				WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
				WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
					WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
				},
			},
		)
		archivedDbo := dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-archived"),
			&dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Kind:   dbo4calendarius.HappeningKindActivity,
					Type:   dbo4calendarius.HappeningTypeRecurring,
					Status: dbo4calendarius.HappeningStatusArchived,
					Title:  "Archived",
					Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": slotWeekly},
				},
				WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
				WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
					WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
				},
			},
		)
		return tx.SetMulti(ctx, []dalrecord.Record{singleDbo, archivedDbo})
	}))

	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10}
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialCommitments(ctx, pricesTestUserID, query)
	require.NoError(t, err)
	assert.Empty(t, page.Facts)
}

func TestFinancialCommitmentProvider_FactValidationFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)

	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		spaceEntry.Data.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
			"h-empty-title": newValidBrief("Brief Title"),
		}
		if err := tx.Set(ctx, spaceEntry.Record); err != nil {
			return err
		}
		hDbo := dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-empty-title"),
			map[string]any{
				"kind":   dbo4calendarius.HappeningKindEvent,
				"type":   dbo4calendarius.HappeningTypeRecurring,
				"status": dbo4calendarius.HappeningStatusActive,
				"title":  "",
			},
		)
		return dal.WithoutValidation(tx).Set(ctx, hDbo)
	}))

	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10}
	_, err := NewFinancialOccurrenceProvider(db).ListFinancialCommitments(ctx, pricesTestUserID, query)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid financial commitment source h-empty-title")
}

func TestFinancialCommitmentProvider_PaginationHasMore(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		spaceEntry.Data.RecurringHappenings["h-second"] = newValidBrief("Second Happening")
		if err := tx.Set(ctx, spaceEntry.Record); err != nil {
			return err
		}
		slotWeekly := &dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Time: "18:00"},
					End:   dbo4calendarius.DateTime{Time: "19:00"},
				},
				Repeats:  dbo4calendarius.RepeatPeriodWeekly,
				Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
			},
		}
		secondDbo := dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-second"),
			&dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Kind:   dbo4calendarius.HappeningKindActivity,
					Type:   dbo4calendarius.HappeningTypeRecurring,
					Status: dbo4calendarius.HappeningStatusActive,
					Title:  "Second Happening",
					Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": slotWeekly},
				},
				WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
				WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
					WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
				},
			},
		)
		return tx.Set(ctx, secondDbo)
	}))

	query := calendariusmodels.FinancialCommitmentQuery{SpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 1}
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialCommitments(ctx, pricesTestUserID, query)
	require.NoError(t, err)
	assert.True(t, page.HasMore)
	assert.NotEmpty(t, page.NextCursor)
}

func TestFinancialCommitmentFact_PricingAndAdjustmentsAndLimit(t *testing.T) {
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	exclusiveEnd := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	slotWeekly := &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
				End:   dbo4calendarius.DateTime{Date: "2026-09-15"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []string{"mo", "tu", "we", "th", "fr", "sa", "su"},
		},
	}

	spaceEntry := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4calendarius.CalendariusSpaceWorkerParams{
			SpaceWorkerParams: &dal4spaceus.SpaceWorkerParams{
				Space: spaceEntry,
			},
		},
		Happening: dbo4calendarius.NewHappeningEntryWithDbo(
			pricesTestSpaceID,
			"hap1",
			&dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Title: "Happening 1",
					Slots: map[string]*dbo4calendarius.HappeningSlot{"s1": slotWeekly},
					WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
						Prices: []*dbo4calendarius.HappeningPrice{
							nil,
							{ID: "p-zero-qty", ExpenseQuantity: 0},
							{ID: "", ExpenseQuantity: 1, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(100))},
							{ID: "p-neg", ExpenseQuantity: 1, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(-50))},
							{ID: "p-overflow", ExpenseQuantity: 1, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(calendariusmodels.MaxJavaScriptSafeInteger + 1))},
							{
								ID:              "p-month",
								ExpenseQuantity: 1,
								Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1},
								Amount:          money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(5000)),
							},
						},
					},
				},
				PriceRevision: 1,
			},
		),
	}

	days := map[string]*dbo4calendarius.CalendarDayDbo{
		"2026-09-01": {
			HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{
				"hap1": {
					Slots: map[string]*dbo4calendarius.SlotAdjustment{
						"s1": {
							Cancellation: &dbo4calendarius.Cancellation{Reason: "storm"},
							Adjustment: &dbo4calendarius.HappeningSlot{
								HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
									Timing: dbo4calendarius.Timing{
										Start: dbo4calendarius.DateTime{Date: "2026-09-02"},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	fact := financialCommitmentFact(params, from, exclusiveEnd, days)
	assert.Contains(t, fact.Diagnostics, "invalid_expense_price")
	assert.NotEmpty(t, fact.Occurrences)
	assert.Equal(t, "unknown", fact.Occurrences[0].CancellationFinancialEffect)
	assert.Equal(t, "unknown", fact.Occurrences[0].DateAdjustmentFinancialEffect)
	assert.Equal(t, "2026-09-02", fact.Occurrences[0].EffectiveDate)

	// Test MaxFinancialCommitmentOccurrencesPerFact (4096 limit)
	longSlot := &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Date: "2020-01-01", Time: "10:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []string{"mo", "tu", "we", "th", "fr", "sa", "su"},
		},
	}
	paramsLimit := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: params.CalendariusSpaceWorkerParams,
		Happening: dbo4calendarius.NewHappeningEntryWithDbo(
			pricesTestSpaceID,
			"hap-limit",
			&dbo4calendarius.HappeningDbo{
				HappeningBase: dbo4calendarius.HappeningBase{
					Title: "Happening Limit",
					Slots: map[string]*dbo4calendarius.HappeningSlot{"s-long": longSlot},
				},
			},
		),
	}
	from12 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	to12 := time.Date(2032, 1, 1, 0, 0, 0, 0, time.UTC)
	factLimit := financialCommitmentFact(paramsLimit, from12, to12, nil)
	assert.Equal(t, calendariusmodels.MaxFinancialCommitmentOccurrencesPerFact, len(factLimit.Occurrences))
	assert.Equal(t, "occurrence_limit", factLimit.OccurrencesIncompleteReason)
}

func TestDecodeFinancialCommitmentCursor_AllErrors(t *testing.T) {
	query := calendariusmodels.FinancialCommitmentQuery{
		SpaceID:      "space1",
		FromMonthISO: "2026-09",
		Months:       2,
	}
	digest := "digest1"

	// 1. Invalid base64
	query.Cursor = "###not-base64###"
	_, err := decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid financial commitment cursor")

	// 2. Base64 is valid, but unmarshal fails
	query.Cursor = base64.RawURLEncoding.EncodeToString([]byte("invalid json"))
	_, err = decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "stale or belongs to another query")

	// 3. SpaceID mismatch
	c := financialCommitmentCursor{SpaceID: "other-space", FromMonthISO: "2026-09", Months: 2, Offset: 0, SourceDigest: digest}
	b, _ := json.Marshal(c)
	query.Cursor = base64.RawURLEncoding.EncodeToString(b)
	_, err = decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)

	// 4. FromMonthISO mismatch
	c.SpaceID = "space1"
	c.FromMonthISO = "2026-10"
	b, _ = json.Marshal(c)
	query.Cursor = base64.RawURLEncoding.EncodeToString(b)
	_, err = decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)

	// 5. Months mismatch
	c.FromMonthISO = "2026-09"
	c.Months = 3
	b, _ = json.Marshal(c)
	query.Cursor = base64.RawURLEncoding.EncodeToString(b)
	_, err = decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)

	// 6. Negative offset
	c.Months = 2
	c.Offset = -1
	b, _ = json.Marshal(c)
	query.Cursor = base64.RawURLEncoding.EncodeToString(b)
	_, err = decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)

	// 7. SourceDigest mismatch
	c.Offset = 0
	c.SourceDigest = "other-digest"
	b, _ = json.Marshal(c)
	query.Cursor = base64.RawURLEncoding.EncodeToString(b)
	_, err = decodeFinancialCommitmentCursor(query, digest)
	assert.Error(t, err)
}

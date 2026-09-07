package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/decimal"
)

func TestListFinancialAgreementChargesUsesSelectedMonthlyAgreement(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	request := priceRequest(132000)
	request.Prices[0].ID = "annual"
	request.Prices[0].Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitYear, Length: 1}
	request.Prices[0].ExpenseQuantity = 1
	request.Prices = append(request.Prices, &dbo4calendarius.HappeningPrice{
		ID:              "monthly",
		Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1},
		Amount:          money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(12000)),
		ExpenseQuantity: 1,
	})
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), request); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	if price := happening.Data.GetPriceByID("month1"); price == nil {
		t.Fatalf("monthly price not persisted: revision=%d price0=%+v price1=%+v", happening.Data.PriceRevision, *happening.Data.Prices[0], *happening.Data.Prices[1])
	}
	save := validAgreementSaveRequest("month1", happening.Data.PriceRevision)
	if _, err := newTestFinancialAgreementService(db).Save(ctx, pricesTestUserID, save); err != nil {
		t.Fatal(err)
	}

	page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 2, PageSize: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Charges) != 2 || len(page.Coverages) != 1 || !page.SnapshotConsistent || page.HasMore {
		t.Fatalf("page=%+v", page)
	}
	coverage := page.Coverages[0]
	if coverage.AgreementID != save.AgreementID || coverage.HappeningID != pricesTestHappeningID || coverage.EnrollmentScope == nil || coverage.EnrollmentScope.Kind != calendariusmodels.FinancialEnrollmentScopeWholeHappening || !coverage.Verified {
		t.Fatalf("coverage=%+v", coverage)
	}
	for i, charge := range page.Charges {
		if charge.AgreementID != save.AgreementID || charge.AcceptedPrice.PriceID != "month1" || charge.AmountMinor == nil || *charge.AmountMinor != 12000 || charge.TemporalBasis != calendariusmodels.FinancialChargeBasisContractPeriod || !charge.InvoiceReconciliationEligible || charge.Direction != calendariusmodels.FinancialChargeDirectionExpense || charge.Title != "Tuesday chess club" || !charge.Regular || charge.EnrollmentScope == nil || charge.EnrollmentScope.Kind != calendariusmodels.FinancialEnrollmentScopeWholeHappening {
			t.Fatalf("charge[%d]=%+v", i, charge)
		}
	}
	if page.Charges[0].OccurrenceID != "month:2026-09" || page.Charges[1].OccurrenceID != "month:2026-10" || page.Charges[0].ChargeID == page.Charges[1].ChargeID {
		t.Fatalf("charge identities=%+v", page.Charges)
	}
	var resolved calendariusmodels.FinancialAgreementChargeFact
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		resolved, err = NewFinancialOccurrenceProvider(db).ResolveFinancialAgreementCharge(ctx, tx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10}, pricesTestHappeningID, "month:2026-09", page.Charges[0].ChargeID)
		return err
	}); err != nil || resolved.ChargeID != page.Charges[0].ChargeID || resolved.AcceptedPrice.PriceID != "month1" {
		t.Fatalf("resolved=%+v err=%v", resolved, err)
	}
	firstPage, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 2, PageSize: 1})
	if err != nil || len(firstPage.Charges) != 1 || !firstPage.HasMore || !firstPage.SnapshotConsistent || firstPage.SnapshotDigest == "" || firstPage.NextCursor == "" {
		t.Fatalf("firstPage=%+v err=%v", firstPage, err)
	}
	secondPage, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 2, PageSize: 1, Cursor: firstPage.NextCursor})
	if err != nil || len(secondPage.Charges) != 1 || secondPage.HasMore || secondPage.SnapshotDigest != firstPage.SnapshotDigest || secondPage.Charges[0].ChargeID == firstPage.Charges[0].ChargeID {
		t.Fatalf("secondPage=%+v err=%v", secondPage, err)
	}

	if _, err = NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, "removed-user", calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10}); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized) {
		t.Fatalf("nonmember err=%v", err)
	}
}

func TestListFinancialAgreementChargesEmptySpaceIsComplete(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10})
	if err != nil || page.Charges == nil || page.Coverages == nil || len(page.Charges) != 0 || len(page.Coverages) != 0 || !page.SnapshotConsistent || page.SnapshotDigest == "" || page.IncompleteReason != "" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
}

func TestResolveFinancialAgreementChargeSelectsExactSameMonthAgreement(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest(12000)); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	first := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	service := newTestFinancialAgreementService(db)
	if _, err := service.Save(ctx, pricesTestUserID, first); err != nil {
		t.Fatal(err)
	}
	var second dbo4calendarius.FinancialAgreementDbo
	if err := db.Get(ctx, record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, first.AgreementID), &second)); err != nil {
		t.Fatal(err)
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, "agreement-2"), &second))
	}); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10}
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	occurrenceID := page.Charges[0].OccurrenceID
	candidates := make([]calendariusmodels.FinancialAgreementChargeFact, 0, 2)
	for _, charge := range page.Charges {
		if charge.OccurrenceID == occurrenceID {
			candidates = append(candidates, charge)
		}
	}
	if len(candidates) != 2 || candidates[0].ChargeID == candidates[1].ChargeID {
		t.Fatalf("same-month charges = %+v, err=%v", page.Charges, err)
	}
	provider := NewFinancialOccurrenceProvider(db)
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, resolveErr := provider.ResolveFinancialAgreementCharge(ctx, tx, pricesTestUserID, query, pricesTestHappeningID, occurrenceID, "")
		return resolveErr
	})
	if !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceQueryTooBroad) {
		t.Fatalf("legacy ambiguous resolution err=%v", err)
	}
	for _, selected := range candidates {
		var resolved calendariusmodels.FinancialAgreementChargeFact
		err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			resolved, err = provider.ResolveFinancialAgreementCharge(ctx, tx, pricesTestUserID, query, pricesTestHappeningID, selected.OccurrenceID, selected.ChargeID)
			return err
		})
		if err != nil || resolved.ChargeID != selected.ChargeID || resolved.AgreementID != selected.AgreementID {
			t.Fatalf("selected=%+v resolved=%+v err=%v", selected, resolved, err)
		}
	}
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, resolveErr := provider.ResolveFinancialAgreementCharge(ctx, tx, pricesTestUserID, query, pricesTestHappeningID, occurrenceID, "charge-stale")
		return resolveErr
	})
	if !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceNotFound) {
		t.Fatalf("stale chargeID err=%v", err)
	}
}

func TestAgreementCoverageRemainsVisibleOutsideEffectiveWindow(t *testing.T) {
	for _, tc := range []struct {
		name, from, effectiveFrom, effectiveTo string
	}{
		{name: "before future agreement", from: "2026-08", effectiveFrom: "2026-09-01"},
		{name: "after ended agreement", from: "2026-10", effectiveFrom: "2026-09-01", effectiveTo: "2026-09-30"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			seedRecurringHappeningWithParticipant(t, ctx, db)
			resolveTestFinancialEnrollment(t, ctx, db)
			if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest(12000)); err != nil {
				t.Fatal(err)
			}
			happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
			if err := db.Get(ctx, happening.Record); err != nil {
				t.Fatal(err)
			}
			save := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
			save.EffectiveFromISO, save.EffectiveToISO = tc.effectiveFrom, tc.effectiveTo
			if _, err := newTestFinancialAgreementService(db).Save(ctx, pricesTestUserID, save); err != nil {
				t.Fatal(err)
			}
			page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(pricesTestSpaceID), FromMonthISO: tc.from, Months: 1, PageSize: 10})
			if err != nil || len(page.Charges) != 0 || len(page.Coverages) != 1 || page.Coverages[0].AgreementID != save.AgreementID {
				t.Fatalf("page=%+v err=%v", page, err)
			}
		})
	}
}

func TestAgreementChargePartialMonthKeepsStableIdentity(t *testing.T) {
	source := testAgreementChargeSource()
	happening := dbo4calendarius.HappeningDbo{}
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Title = "Utilities"
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	source.value.EffectiveFromISO = "2026-09-15"
	partial, err := projectOneFinancialAgreementCharges(source, happening, from, from.AddDate(0, 1, 0), map[string]*dbo4calendarius.CalendarDayDbo{})
	if err != nil || len(partial) != 1 || partial[0].Status != calendariusmodels.FinancialChargeStatusUnavailable || partial[0].Diagnostics[0] != "partial_billing_period_policy_unknown" {
		t.Fatalf("partial=%+v err=%v", partial, err)
	}
	source.value.EffectiveFromISO = "2026-09-01"
	full, err := projectOneFinancialAgreementCharges(source, happening, from, from.AddDate(0, 1, 0), map[string]*dbo4calendarius.CalendarDayDbo{})
	if err != nil || len(full) != 1 || full[0].Status != calendariusmodels.FinancialChargeStatusAvailable || full[0].ChargeID != partial[0].ChargeID {
		t.Fatalf("full=%+v partial=%+v err=%v", full, partial, err)
	}
}

func testAgreementChargeSource() financialAgreementChargeSource {
	return financialAgreementChargeSource{id: "agreement-1", value: dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: "space1", ReportingSpaceID: "space1", EnrollmentID: "enrollment-1", HappeningID: "happening-1", TermsRevision: 1,
			State: calendariusmodels.FinancialAgreementStateRecordedExternal, ReportingSpaceSide: calendariusmodels.FinancialAgreementSidePayer, ReportingAmountMinor: 12000,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"}, AmountMinor: 12000}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "space1", ContactID: "vendor"}, AmountMinor: 12000}},
			AcceptedPrice:    dbo4calendarius.AcceptedFinancialPriceDbo{PriceID: "month1", PriceRevision: 1, AmountMinor: 12000, Currency: "EUR", Quantity: 1, TermUnit: "month", TermLength: 1},
			EffectiveFromISO: "2026-09-01", Confirmations: []dbo4calendarius.FinancialConfirmationDbo{}, ContactAttributions: []dbo4calendarius.FinancialAttributionDbo{}, AssetAttributions: []dbo4calendarius.FinancialAttributionDbo{},
		},
		Revision: 1,
	}}
}

func TestNormalizedAgreementAllocationConservesMoneyAndAttributions(t *testing.T) {
	value := dbo4calendarius.FinancialAgreementDbo{FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
		ReportingAmountMinor: 12,
		EffectiveFromISO:     "2026-01-01",
		AcceptedPrice:        dbo4calendarius.AcceptedFinancialPriceDbo{TermUnit: string(dbo4calendarius.TermUnitYear), TermLength: 1},
		ContactAttributions:  []dbo4calendarius.FinancialAttributionDbo{{ID: "child-a", AmountMinor: 6}, {ID: "child-b", AmountMinor: 6}},
	}}
	totals := map[string]int64{}
	var total int64
	for month := 1; month <= 12; month++ {
		at := time.Date(2026, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		amount, _, err := normalizedAgreementMonthAllocation(value, at)
		if err != nil {
			t.Fatal(err)
		}
		total += amount
		for _, allocation := range normalizedAgreementAttributions(value.ContactAttributions, value, at) {
			totals[allocation.ID] += allocation.AmountMinor
		}
	}
	if total != 12 || totals["child-a"] != 6 || totals["child-b"] != 6 {
		t.Fatalf("total=%d allocations=%v", total, totals)
	}
	value.ReportingAmountMinor = 9
	value.ContactAttributions = []dbo4calendarius.FinancialAttributionDbo{{ID: "a", AmountMinor: 5}, {ID: "b", AmountMinor: 3}, {ID: "c", AmountMinor: 1}}
	totals = map[string]int64{}
	for month := 1; month <= 12; month++ {
		at := time.Date(2026, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		amount, _, err := normalizedAgreementMonthAllocation(value, at)
		if err != nil {
			t.Fatal(err)
		}
		var monthTotal int64
		for _, allocation := range normalizedAgreementAttributions(value.ContactAttributions, value, at) {
			monthTotal += allocation.AmountMinor
			totals[allocation.ID] += allocation.AmountMinor
		}
		if monthTotal != amount {
			t.Fatalf("month=%d amount=%d allocated=%d", month, amount, monthTotal)
		}
	}
	if totals["a"] != 5 || totals["b"] != 3 || totals["c"] != 1 {
		t.Fatalf("Alabama regression allocations=%v", totals)
	}

	value.ReportingAmountMinor = calendariusmodels.MaxJavaScriptSafeInteger
	value.AcceptedPrice.TermUnit = string(dbo4calendarius.TermUnitWeek)
	if _, _, err := normalizedAgreementMonthAllocation(value, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("unsafe normalized total accepted")
	}
}

func TestAgreementOwnerTimezoneUsesSourceSlotsAndRejectsConflicts(t *testing.T) {
	happening := dbo4calendarius.HappeningDbo{}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"a": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "Europe/Dublin"}}},
	}
	name, location, ok := agreementOwnerTimezone(happening)
	if !ok || name != "Europe/Dublin" || location.String() != "Europe/Dublin" {
		t.Fatalf("name=%q location=%v ok=%v", name, location, ok)
	}
	happening.Slots["b"] = &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{TimeZone: "America/New_York"}}}
	if _, _, ok = agreementOwnerTimezone(happening); ok {
		t.Fatal("conflicting owner timezones accepted")
	}
}

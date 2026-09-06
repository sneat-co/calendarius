package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

type financialOccurrenceFailGetMultiTx struct {
	dal.ReadwriteTransaction
	err error
}

type financialOccurrenceCountingTx struct {
	dal.ReadTransaction
	getMultiCalls int
}

func (tx *financialOccurrenceCountingTx) GetMulti(ctx context.Context, records []record.Record) error {
	tx.getMultiCalls++
	return tx.ReadTransaction.GetMulti(ctx, records)
}

func (tx financialOccurrenceFailGetMultiTx) GetMulti(context.Context, []record.Record) error {
	return tx.err
}

func TestFinancialOccurrenceProviderUsesExactQuantityAndKeepsCanceledChargeUnknown(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatal(err)
	}
	entry.Data.Related = map[string]map[string]map[string]*dbo4linkage.RelatedItem{
		"assetus": {"assets": {"home-1@" + string(pricesTestSpaceID): {}}},
		"contactus": {"contacts": {
			"child-1":                                {},
			"child-1@" + string(pricesTestSpaceID):   {RolesOfItem: dbo4linkage.RelationshipRoles{"teacher": {}}},
			"teacher-1@" + string(pricesTestSpaceID): {RolesOfItem: dbo4linkage.RelationshipRoles{"teacher": {}}},
			"outside@other-space":                    {RolesOfItem: dbo4linkage.RelationshipRoles{"participant": {}}},
		}},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, entry.Record) }); err != nil {
		t.Fatal(err)
	}
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	price := priceRequest(1000)
	price.Prices[0].ID = ""
	if err := SetHappeningPrices(userCtx, price); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, FromDate: "2026-09-01", ToDate: "2026-09-30", Timezone: "Europe/Dublin"}
	provider := NewFinancialOccurrenceProvider(db)
	candidates, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 5 || candidates[0].ExpectedMinor == nil || *candidates[0].ExpectedMinor != 2000 || candidates[0].Currency != "EUR" || len(candidates[0].AssetIDs) != 1 || candidates[0].AssetIDs[0] != "home-1" || len(candidates[0].ContactLinks) != 2 || candidates[0].ContactLinks[0].ContactID != "child-1" || len(candidates[0].ContactLinks[0].Roles) != 2 || candidates[0].ContactLinks[0].Roles[0] != "participant" || candidates[0].ContactLinks[0].Roles[1] != "teacher" || candidates[0].ContactLinks[1].Roles[0] != "teacher" {
		t.Fatalf("candidates = %+v", candidates)
	}
	query.HappeningID = ""
	spaceCandidates, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	if err != nil || len(spaceCandidates) != len(candidates) || spaceCandidates[0].OccurrenceID != candidates[0].OccurrenceID {
		t.Fatalf("space candidates = %+v, %v", spaceCandidates, err)
	}
	query.HappeningID = pricesTestHappeningID
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		resolved, resolveErr := provider.ResolveFinancialOccurrence(ctx, tx, pricesTestUserID, query, candidates[0].OccurrenceID)
		if resolveErr == nil && (resolved.ExpectedMinor == nil || *resolved.ExpectedMinor != 2000) {
			t.Fatalf("resolved = %+v", resolved)
		}
		return resolveErr
	}); err != nil {
		t.Fatal(err)
	}

	day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, candidates[0].ScheduledDate)
	day.Data.HappeningIDs = []string{pricesTestHappeningID}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		pricesTestHappeningID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{candidates[0].SlotID: {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}}}},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, day.Record) }); err != nil {
		t.Fatal(err)
	}
	candidates, err = provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	if candidates[0].CancellationFinancialEffect != "unknown" || candidates[0].ExpectedMinor == nil {
		t.Fatalf("canceled candidate = %+v", candidates[0])
	}
}

func TestFinancialOccurrenceDaysAreLoadedOnceAcrossSources(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	request := priceRequest(1000)
	request.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), request); err != nil {
		t.Fatal(err)
	}
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), FromDate: "2026-09-01", ToDate: "2026-09-30"}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		counting := &financialOccurrenceCountingTx{ReadTransaction: tx}
		params := &dal4calendarius.HappeningWorkerParams{Happening: entry}
		days, loadErr := loadFinancialOccurrenceDays(ctx, counting, []*dal4calendarius.HappeningWorkerParams{params, params}, query)
		if loadErr != nil {
			return loadErr
		}
		if counting.getMultiCalls != 1 || len(days) != 5 {
			t.Fatalf("GetMulti calls=%d days=%d", counting.getMultiCalls, len(days))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFinancialOccurrenceProviderAuthorizesResolveInsideCallerTransaction(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, FromDate: "2026-09-01", ToDate: "2026-09-30"}
	provider := NewFinancialOccurrenceProvider(db)
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, resolveErr := provider.ResolveFinancialOccurrence(ctx, tx, "nonmember", query, "weekly@2026-09-01")
		return resolveErr
	})
	if !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized) {
		t.Fatalf("nonmember error = %v", err)
	}
}

func TestResolveFinancialOccurrenceDistinguishesMissingSourceFromStorageFailure(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: "missing-happening", FromDate: "2026-09-01", ToDate: "2026-09-30"}
	provider := NewFinancialOccurrenceProvider(db)
	if _, listErr := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query); !errors.Is(listErr, calendariusmodels.ErrFinancialOccurrenceNotFound) {
		t.Fatalf("list missing source error = %v", listErr)
	}
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, resolveErr := provider.ResolveFinancialOccurrence(ctx, tx, pricesTestUserID, query, "weekly@2026-09-01")
		return resolveErr
	})
	if !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceNotFound) {
		t.Fatalf("missing source error = %v", err)
	}

	outage := errors.New("financial occurrence storage unavailable")
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, resolveErr := provider.ResolveFinancialOccurrence(ctx, financialOccurrenceFailGetMultiTx{ReadwriteTransaction: tx, err: outage}, pricesTestUserID, query, "weekly@2026-09-01")
		return resolveErr
	})
	if !errors.Is(err, outage) || errors.Is(err, calendariusmodels.ErrFinancialOccurrenceNotFound) {
		t.Fatalf("storage failure classification = %v", err)
	}
}

func TestMonthlyFinancialOccurrenceHasNoGuessedCashDate(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	request := priceRequest(1200)
	request.Prices[0].ID = ""
	request.Prices[0].Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), request); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, FromDate: "2026-09-01", ToDate: "2026-10-31"}
	got, err := NewFinancialOccurrenceProvider(db).ListFinancialOccurrences(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].OccurrenceID != "month:2026-09" || got[0].ScheduledDate != "" || got[1].OccurrenceID != "month:2026-10" {
		t.Fatalf("monthly candidates = %+v", got)
	}
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatal(err)
	}
	entry.Data.Slots["weekly"].Start.Date = "2026-11-01"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, entry.Record) }); err != nil {
		t.Fatal(err)
	}
	if got, err = NewFinancialOccurrenceProvider(db).ListFinancialOccurrences(ctx, pricesTestUserID, query); err != nil || len(got) != 0 {
		t.Fatalf("future monthly source = %+v, %v", got, err)
	}
	entry.Data.Slots["weekly"].Start.Date = "2026-01-01"
	entry.Data.Slots["weekly"].End.Date = "2026-08-31"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, entry.Record) }); err != nil {
		t.Fatal(err)
	}
	if got, err = NewFinancialOccurrenceProvider(db).ListFinancialOccurrences(ctx, pricesTestUserID, query); err != nil || len(got) != 0 {
		t.Fatalf("ended monthly source = %+v, %v", got, err)
	}
}

func TestFinancialOccurrencePriceRequiresSafePositiveExpenseQuantity(t *testing.T) {
	base := priceRequest(1000).Prices[0]
	tests := []struct {
		name   string
		prices []*dbo4calendarius.HappeningPrice
		want   string
	}{
		{name: "not expense", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: base.Amount}}, want: "not_expense"},
		{name: "negative quantity", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: base.Amount, ExpenseQuantity: -1}}, want: "invalid_quantity"},
		{name: "multiple expense prices", prices: []*dbo4calendarius.HappeningPrice{base, base}, want: "multiple_expense_prices"},
		{name: "unsafe total", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: base.Amount, ExpenseQuantity: int(maxFinancialMinor)}}, want: "unsafe_quantity"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			price, availability, reason := financialOccurrencePrice(tt.prices)
			if price != nil || availability == calendariusmodels.FinancialPricingAvailable || reason != tt.want {
				t.Fatalf("price=%+v availability=%q reason=%q", price, availability, reason)
			}
		})
	}
}

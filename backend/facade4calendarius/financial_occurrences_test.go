package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/decimal"
)

type financialOccurrenceMockTxDB struct {
	dal.DB
	txWrapper func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
}

func (m financialOccurrenceMockTxDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrapped := tx
		if m.txWrapper != nil {
			wrapped = m.txWrapper(tx)
		}
		return f(ctx, wrapped)
	}, options...)
}

type financialOccurrenceCallFailTx struct {
	dal.ReadwriteTransaction
	calls   int
	failAt  int
	failErr error
}

func (tx *financialOccurrenceCallFailTx) GetMulti(ctx context.Context, records []record.Record) error {
	tx.calls++
	if tx.calls == tx.failAt {
		if record.IsNotFound(tx.failErr) {
			for _, r := range records {
				r.SetError(tx.failErr)
			}
		}
		return tx.failErr
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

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
		{name: "nil price", prices: []*dbo4calendarius.HappeningPrice{nil}, want: "invalid_price"},
		{name: "unsupported term length", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 2}, Amount: base.Amount, ExpenseQuantity: 1}}, want: "unsupported_term"},
		{name: "unsupported term unit", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: dbo4calendarius.Term{Unit: "year", Length: 1}, Amount: base.Amount, ExpenseQuantity: 1}}, want: "unsupported_term"},
		{name: "unsupported currency", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: money.NewAmount("JPY", 100), ExpenseQuantity: 1}}, want: "unsupported_currency"},
		{name: "invalid amount zero", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: money.NewAmount(money.CurrencyEUR, 0), ExpenseQuantity: 1}}, want: "invalid_amount"},
		{name: "invalid amount negative", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: money.NewAmount(money.CurrencyEUR, -100), ExpenseQuantity: 1}}, want: "invalid_amount"},
		{name: "invalid amount overflow", prices: []*dbo4calendarius.HappeningPrice{{ID: base.ID, Term: base.Term, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(maxFinancialMinor+1)), ExpenseQuantity: 1}}, want: "invalid_amount"},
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

func TestFinancialCandidateBase_EdgeCases(t *testing.T) {
	params := &dal4calendarius.HappeningWorkerParams{
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	cand := financialCandidateBase(params, nil, calendariusmodels.FinancialPricingUnsupported, "missing_price")
	if cand.PriceID != "" || cand.PricingUnavailableReason != "missing_price" {
		t.Fatalf("unexpected cand: %+v", cand)
	}

	unsafePrice := &dbo4calendarius.HappeningPrice{
		ID:              "p1",
		ExpenseQuantity: 0,
		Amount:          money.NewAmount(money.CurrencyEUR, 100),
	}
	cand2 := financialCandidateBase(params, unsafePrice, calendariusmodels.FinancialPricingAvailable, "")
	if cand2.PricingAvailability != calendariusmodels.FinancialPricingUnsupported || cand2.PricingUnavailableReason != "unsafe_total" {
		t.Fatalf("unexpected cand2: %+v", cand2)
	}
}

func TestFinancialContactLinksAndAssets_EdgeCases(t *testing.T) {
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4calendarius.CalendariusSpaceWorkerParams{
			SpaceWorkerParams: swp,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	params.Happening.Data.Related = map[string]map[string]map[string]*dbo4linkage.RelatedItem{
		"assetus": {
			"assets": {
				"no-at-separator":                           {},
				"valid-asset@" + string(pricesTestSpaceID): {},
			},
		},
		"contactus": {
			"contacts": {
				"@" + string(pricesTestSpaceID): {},
				"":                              {},
			},
		},
	}
	assets := sameSpaceAssetIDs(params)
	if len(assets) != 1 || assets[0] != "valid-asset" {
		t.Fatalf("unexpected assets: %+v", assets)
	}
	links := financialContactLinks(params, "")
	if len(links) != 0 {
		t.Fatalf("unexpected links: %+v", links)
	}

	active := happeningActiveDuring(map[string]*dbo4calendarius.HappeningSlot{"nil": nil}, time.Now(), time.Now())
	if active {
		t.Fatal("expected inactive for nil slots")
	}
}

func TestFinancialOccurrenceProvider_ValidationAndGuards(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	provider := NewFinancialOccurrenceProvider(db)
	validQuery := calendariusmodels.FinancialOccurrenceQuery{
		SpaceID:     string(pricesTestSpaceID),
		HappeningID: pricesTestHappeningID,
		FromDate:    "2026-09-01",
		ToDate:      "2026-09-30",
	}

	if _, err := (*FinancialOccurrenceProvider)(nil).ResolveFinancialOccurrence(ctx, nil, pricesTestUserID, validQuery, "slot@2026-09-01"); err == nil {
		t.Fatal("expected error for nil provider")
	}
	if _, err := (&FinancialOccurrenceProvider{}).ResolveFinancialOccurrence(ctx, nil, pricesTestUserID, validQuery, "slot@2026-09-01"); err == nil {
		t.Fatal("expected error for nil db")
	}
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if _, err := provider.ResolveFinancialOccurrence(ctx, nil, pricesTestUserID, validQuery, "slot@2026-09-01"); err == nil {
			t.Fatal("expected error for nil tx")
		}
		if _, err := provider.ResolveFinancialOccurrence(ctx, tx, pricesTestUserID, calendariusmodels.FinancialOccurrenceQuery{}, "slot@2026-09-01"); err == nil {
			t.Fatal("expected error for invalid query")
		}
		if _, err := provider.ResolveFinancialOccurrence(ctx, tx, pricesTestUserID, validQuery, ""); err == nil {
			t.Fatal("expected error for invalid occurrence ID")
		}
		if _, err := provider.ResolveFinancialOccurrence(ctx, tx, pricesTestUserID, validQuery, "unknown-slot@2026-09-01"); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceNotFound) {
			t.Fatalf("expected ErrFinancialOccurrenceNotFound, got: %v", err)
		}
		return nil
	})

	if _, err := (*FinancialOccurrenceProvider)(nil).ListFinancialOccurrences(ctx, pricesTestUserID, validQuery); err == nil {
		t.Fatal("expected error for nil provider")
	}
	if _, err := (&FinancialOccurrenceProvider{}).ListFinancialOccurrences(ctx, pricesTestUserID, validQuery); err == nil {
		t.Fatal("expected error for nil db")
	}
	if _, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, calendariusmodels.FinancialOccurrenceQuery{}); err == nil {
		t.Fatal("expected error for invalid query")
	}

	if _, err := provider.ListFinancialOccurrences(ctx, "nonmember", validQuery); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized) {
		t.Fatalf("expected ErrFinancialOccurrenceUnauthorized, got: %v", err)
	}
	spaceQuery := validQuery
	spaceQuery.HappeningID = ""
	if _, err := provider.ListFinancialOccurrences(ctx, "nonmember", spaceQuery); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized) {
		t.Fatalf("expected ErrFinancialOccurrenceUnauthorized for space, got: %v", err)
	}
}

func TestFinancialOccurrence_SlotAdjustmentCancellation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatal(err)
	}
	entry.Data.Adjustments.Slots = map[string]*dbo4calendarius.SlotAdjustment{
		"weekly": {
			Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}},
			Adjustment: &dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-01"},
					},
				},
			},
		},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, entry.Record)
	}); err != nil {
		t.Fatal(err)
	}
	query := calendariusmodels.FinancialOccurrenceQuery{
		SpaceID:     string(pricesTestSpaceID),
		HappeningID: pricesTestHappeningID,
		FromDate:    "2026-09-01",
		ToDate:      "2026-09-07",
	}
	provider := NewFinancialOccurrenceProvider(db)
	candidates, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) == 0 || candidates[0].CancellationFinancialEffect != calendariusmodels.CancellationFinancialEffectUnknown {
		t.Fatalf("expected unknown cancellation effect, got %+v", candidates)
	}
}

func TestFinancialOccurrence_StorageErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	outage := errors.New("storage outage")
	query := calendariusmodels.FinancialOccurrenceQuery{
		SpaceID:     string(pricesTestSpaceID),
		HappeningID: pricesTestHappeningID,
		FromDate:    "2026-09-01",
		ToDate:      "2026-09-30",
	}
	provider := NewFinancialOccurrenceProvider(db)

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		failTx := &financialOccurrenceCallFailTx{ReadwriteTransaction: tx, failAt: 2, failErr: record.ErrRecordNotFound}
		_, err := provider.ResolveFinancialOccurrence(ctx, failTx, pricesTestUserID, query, "weekly@2026-09-01")
		if !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceNotFound) {
			t.Fatalf("expected ErrFinancialOccurrenceNotFound, got: %v", err)
		}
		return nil
	})
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		failTx := &financialOccurrenceCallFailTx{ReadwriteTransaction: tx, failAt: 2, failErr: outage}
		_, err := provider.ResolveFinancialOccurrence(ctx, failTx, pricesTestUserID, query, "weekly@2026-09-01")
		if !errors.Is(err, outage) {
			t.Fatalf("expected outage, got: %v", err)
		}
		return nil
	})
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		failTx := &financialOccurrenceCallFailTx{ReadwriteTransaction: tx, failAt: 3, failErr: outage}
		_, err := provider.ResolveFinancialOccurrence(ctx, failTx, pricesTestUserID, query, "weekly@2026-09-01")
		if err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from loadFinancialOccurrenceDays, got: %v", err)
		}
		return nil
	})

	mockDBOutage2 := financialOccurrenceMockTxDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return &financialOccurrenceCallFailTx{ReadwriteTransaction: tx, failAt: 2, failErr: outage}
		},
	}
	if _, err := NewFinancialOccurrenceProvider(mockDBOutage2).ListFinancialOccurrences(ctx, pricesTestUserID, query); err == nil || !errors.Is(err, outage) {
		t.Fatalf("expected outage, got: %v", err)
	}
	mockDBOutage3 := financialOccurrenceMockTxDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return &financialOccurrenceCallFailTx{ReadwriteTransaction: tx, failAt: 3, failErr: outage}
		},
	}

	spaceQuery := query
	spaceQuery.HappeningID = ""
	if _, err := NewFinancialOccurrenceProvider(mockDBOutage2).ListFinancialOccurrences(ctx, pricesTestUserID, spaceQuery); err == nil || !errors.Is(err, outage) {
		t.Fatalf("expected outage from loading sources, got: %v", err)
	}
	if _, err := NewFinancialOccurrenceProvider(mockDBOutage3).ListFinancialOccurrences(ctx, pricesTestUserID, spaceQuery); err == nil || !errors.Is(err, outage) {
		t.Fatalf("expected outage from loadFinancialOccurrenceDays in space, got: %v", err)
	}
}

func TestFinancialOccurrencesForSpace_BroadQueriesAndSkippedEntries(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	moduleRec := record.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)
	if err := db.Get(ctx, moduleRec); err != nil {
		t.Fatal(err)
	}
	inactive := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, "inactive-happening")
	inactive.Data.Type = dbo4calendarius.HappeningTypeRecurring
	inactive.Data.Status = dbo4calendarius.HappeningStatusArchived
	inactive.Data.Title = "Inactive"
	inactive.Data.UserIDs = []string{pricesTestUserID}
	inactive.Data.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	inactive.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"s1": {
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Time: "10:00"},
					End:   dbo4calendarius.DateTime{Time: "11:00"},
				},
				Repeats: dbo4calendarius.RepeatPeriodDaily,
			},
		},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, inactive.Record)
	}); err != nil {
		t.Fatal(err)
	}
	moduleDbo.RecurringHappenings["inactive-happening"] = &dbo4calendarius.CalendarHappeningBrief{HappeningBase: inactive.Data.HappeningBase}
	moduleDbo.RecurringHappenings["missing-happening"] = &dbo4calendarius.CalendarHappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Title:  "Missing",
			Status: dbo4calendarius.HappeningStatusActive,
			Slots:  inactive.Data.Slots,
		},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatal(err)
	}

	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialOccurrenceQuery{
		SpaceID:  string(pricesTestSpaceID),
		FromDate: "2026-09-01",
		ToDate:   "2026-09-30",
	}
	res, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 {
		t.Fatal("expected active happening results")
	}

	for i := 0; i < 70; i++ {
		moduleDbo.RecurringHappenings[fmt.Sprintf("extra-%02d", i)] = &dbo4calendarius.CalendarHappeningBrief{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Title:  "Extra",
				Status: dbo4calendarius.HappeningStatusActive,
				Slots:  inactive.Data.Slots,
			},
		}
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceQueryTooBroad) {
		t.Fatalf("expected ErrFinancialOccurrenceQueryTooBroad for > 64 sources, got: %v", err)
	}

	moduleDbo.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
	for i := 1; i <= 4; i++ {
		hid := fmt.Sprintf("daily-%d", i)
		h := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, hid)
		h.Data.Type = dbo4calendarius.HappeningTypeRecurring
		h.Data.Status = dbo4calendarius.HappeningStatusActive
		h.Data.Title = "Daily " + hid
		h.Data.UserIDs = []string{pricesTestUserID}
		h.Data.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
		h.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
			"slot": {
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Time: "10:00"},
						End:   dbo4calendarius.DateTime{Time: "11:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []dbo4calendarius.WeekdayCode{
						dbo4calendarius.Monday2, dbo4calendarius.Tuesday2, dbo4calendarius.Wednesday2,
						dbo4calendarius.Thursday2, dbo4calendarius.Friday2, dbo4calendarius.Saturday2, dbo4calendarius.Sunday2,
					},
				},
			},
		}
		if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Set(ctx, h.Record)
		}); err != nil {
			t.Fatal(err)
		}
		moduleDbo.RecurringHappenings[hid] = &dbo4calendarius.CalendarHappeningBrief{HappeningBase: h.Data.HappeningBase}
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatal(err)
	}
	broadQuery := calendariusmodels.FinancialOccurrenceQuery{
		SpaceID:  string(pricesTestSpaceID),
		FromDate: "2026-01-01",
		ToDate:   "2026-03-31",
	}
	broadRes, broadErr := provider.ListFinancialOccurrences(ctx, pricesTestUserID, broadQuery)
	if !errors.Is(broadErr, calendariusmodels.ErrFinancialOccurrenceQueryTooBroad) {
		t.Fatalf("expected ErrFinancialOccurrenceQueryTooBroad for > 256 candidates, got: %v", broadErr)
	}
	if len(broadRes) != calendariusmodels.MaxFinancialOccurrenceResults {
		t.Fatalf("expected %d results, got %d", calendariusmodels.MaxFinancialOccurrenceResults, len(broadRes))
	}
}

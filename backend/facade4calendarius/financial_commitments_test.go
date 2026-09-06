package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/crediterra/money"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/decimal"
)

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
	if len(prices) != 2 || prices[0].PriceID != "month1" || len(prices[0].Periods) != 2 || prices[0].Periods[0].OccurrenceID != "month1@month:2026-09" || prices[1].PriceID != "single1" || len(prices[1].Periods) != 0 {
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

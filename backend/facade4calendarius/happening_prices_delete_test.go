package facade4calendarius

import (
	"context"
	"testing"

	"github.com/crediterra/money"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/decimal"
)

func TestDeleteHappeningPrices_InvalidRequest(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	err := DeleteHappeningPrices(ctx, dto4calendarius.DeleteHappeningPricesRequest{})
	assert.Error(t, err)
}

func TestDeleteHappeningPrices_RetainOtherPrices(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Set 2 prices
	setReq := dto4calendarius.HappeningPricesRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{ID: "p1", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(1000))},
				{ID: "p2", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(2000))},
			},
		},
	}
	if err := SetHappeningPrices(userCtx, setReq); err != nil {
		t.Fatalf("SetHappeningPrices failed: %v", err)
	}

	hBefore := readPriceHappening(t, ctx, db)
	if len(hBefore.Prices) != 2 {
		t.Fatalf("expected 2 prices, got %d", len(hBefore.Prices))
	}
	delID := hBefore.Prices[0].ID
	keepID := hBefore.Prices[1].ID

	// First test no-op delete (non-existent price ID)
	noopReq := dto4calendarius.DeleteHappeningPricesRequest{
		HappeningRequest: setReq.HappeningRequest,
		PriceIDs:         []string{"non-existent-id"},
		Reason:           "no change",
	}
	if err := DeleteHappeningPrices(userCtx, noopReq); err != nil {
		t.Fatalf("DeleteHappeningPrices noop failed: %v", err)
	}

	// Delete only the first price
	delReq := dto4calendarius.DeleteHappeningPricesRequest{
		HappeningRequest: setReq.HappeningRequest,
		PriceIDs:         []string{delID},
		Reason:           "first price removed",
	}
	if err := DeleteHappeningPrices(userCtx, delReq); err != nil {
		t.Fatalf("DeleteHappeningPrices failed: %v", err)
	}

	h := readPriceHappening(t, ctx, db)
	if len(h.Prices) != 1 || h.Prices[0].ID != keepID {
		t.Fatalf("expected only %s to remain, got: %+v", keepID, h.Prices)
	}
}

func TestDeleteHappeningPricesTx_AppendRevisionFails(t *testing.T) {
	ctx := context.Background()
	uCtx := facade.NewUserContext(pricesTestUserID)
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(uCtx, pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	params.Happening.Data.Prices = []*dbo4calendarius.HappeningPrice{
		{ID: "p1", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(1000))},
	}
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	req := dto4calendarius.DeleteHappeningPricesRequest{
		PriceIDs: []string{"p1"},
		Reason:   string(make([]byte, 501)), // reason > 500 characters
	}
	err := deleteHappeningPricesTx(userCtx, nil, params, req)
	assert.Error(t, err)
}

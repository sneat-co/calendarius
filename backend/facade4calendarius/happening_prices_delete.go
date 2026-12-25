package facade4calendarius

import (
	"slices"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
)

func DeleteHappeningPrices(ctx facade.ContextWithUser, request dto4calendarius.DeleteHappeningPricesRequest) (err error) {
	if err = request.Validate(); err != nil {
		return err
	}
	var deleteHappeningPricesWorker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		return deleteHappeningPricesTx(ctx, tx, params, request)
	}
	return dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest, deleteHappeningPricesWorker)
}

func deleteHappeningPricesTx(
	ctx facade.ContextWithUser,
	tx dal.ReadwriteTransaction,
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.DeleteHappeningPricesRequest,
) (err error) {
	// The runner checks membership only before the transaction: check it again here.
	if err = params.GetRecords(ctx, tx); err != nil {
		return err
	}
	happeningDbo := params.Happening.Data
	before := dbo4calendarius.CloneHappeningPrices(happeningDbo.Prices)

	prices := make([]*dbo4calendarius.HappeningPrice, 0, len(happeningDbo.Prices))

	for _, price := range happeningDbo.Prices {
		if slices.Contains(request.PriceIDs, price.ID) {
			continue
		}
		prices = append(prices, price)
	}
	if len(prices) < len(happeningDbo.Prices) {
		happeningDbo.Prices = prices
		if err = appendHappeningPriceRevision(ctx, tx, params, before, dbo4calendarius.CloneHappeningPrices(prices), request.Reason); err != nil {
			return err
		}
		params.HappeningUpdates = append(params.HappeningUpdates,
			update.ByFieldName("prices", happeningDbo.Prices))
		params.Happening.Record.MarkAsChanged()
	}
	return nil
}

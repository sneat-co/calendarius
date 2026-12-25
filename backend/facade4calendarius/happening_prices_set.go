package facade4calendarius

import (
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/random"
)

var randomID = random.ID

func SetHappeningPrices(ctx facade.ContextWithUser, request dto4calendarius.HappeningPricesRequest) (err error) {
	if err = request.Validate(); err != nil {
		return err
	}
	var setHappeningPricesWorker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		return setHappeningPricesTx(ctx, tx, params, request)
	}
	return dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest, setHappeningPricesWorker)
}

func setHappeningPricesTx(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.HappeningPricesRequest) (err error) {
	// The runner checks membership only before the transaction: check it again here.
	if err = params.GetRecords(ctx, tx); err != nil {
		return err
	}
	if !params.Happening.Record.Exists() {
		return fmt.Errorf("happening not found by key=%s: %v", params.Happening.Key.String(), params.Happening.Record.Error())
	}
	happeningDbo := params.Happening.Data
	before := dbo4calendarius.CloneHappeningPrices(happeningDbo.Prices)
	pricesChanged := false

requestPrices:
	for _, requestPrice := range request.Prices {

		// Check if we are updating existing price
		for _, dbPrice := range happeningDbo.Prices {
			if requestPrice.ID != "" && requestPrice.ID == dbPrice.ID {
				if dbPrice.Term != requestPrice.Term {
					dbPrice.Term = requestPrice.Term
					params.Happening.Record.MarkAsChanged()
					pricesChanged = true
				}
				if dbPrice.Amount != requestPrice.Amount {
					dbPrice.Amount = requestPrice.Amount
					params.Happening.Record.MarkAsChanged()
					pricesChanged = true
				}
				if dbPrice.ExpenseQuantity != requestPrice.ExpenseQuantity {
					dbPrice.ExpenseQuantity = requestPrice.ExpenseQuantity
					params.Happening.Record.MarkAsChanged()
					pricesChanged = true
				}
				continue requestPrices
			}
		}

		termID := requestPrice.Term.ID()
		requestPrice.ID = termID // Ignore ContactID passed in request from client
		const maxAttempts = 10
		for k := 0; k < maxAttempts+1; k++ {
			if k == maxAttempts {
				return fmt.Errorf("too many attempts to generate unique requestPrice ContactID for term %v", termID)
			}
			if requestPrice.ID != "" && happeningDbo.GetPriceByID(requestPrice.ID) == nil {
				happeningDbo.Prices = append(happeningDbo.Prices, requestPrice)
				break
			}
			requestPrice.ID = termID + randomID(k+1)
		}
		params.Happening.Record.MarkAsChanged()
		pricesChanged = true
	}

	if pricesChanged {
		if err = appendHappeningPriceRevision(ctx, tx, params, before, dbo4calendarius.CloneHappeningPrices(happeningDbo.Prices), request.Reason); err != nil {
			return err
		}
		params.HappeningUpdates = append(params.HappeningUpdates,
			update.ByFieldName("prices", happeningDbo.Prices))
	}

	return nil
}

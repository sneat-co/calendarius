package facade4calendarius

import (
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
)

// GetSavedEventCommitment reads a previously saved estimate for the host's
// event-specific Budgetus projection. Pass the original reviewed save request
// and its confirmation verifier. The operation reads the applied receipt and
// current event in one snapshot, performs no writes, and returns no people or
// assets.
func GetSavedEventCommitment(ctx facade.ContextWithUser, request dto4calendarius.SaveSavedEventSetupRequest, access SavedEventAccess) (result calendariusmodels.FinancialCommitmentFact, err error) {
	if request.ExpectedCost == nil {
		return result, ErrSavedEventUnavailable
	}
	err = withSavedEventSetupReceipt(ctx, &request, access, false, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, _ *receipts4spaceus.Pending, applied *receipts4spaceus.Applied) error {
		if applied == nil {
			return ErrSavedEventNotApplied
		}
		entry := dbo4calendarius.NewHappeningEntry(request.SpaceID, request.EventID)
		schedule, err := loadSavedEvent(ctx, tx, request.SavedEventKey, entry, ctx.User().GetUserID())
		if err != nil {
			return err
		}
		if err = verifySavedEventCreate(ctx, access, request.SavedEventKey, request.CreateToken, entry.Data, schedule); err != nil {
			return err
		}
		event := entry.Data
		if request.Review.PriceRevision != 0 || event.PriceRevision != 1 || len(event.Prices) != 1 || event.Slots[schedule.SlotID].Pricing != nil {
			return ErrSavedEventUnavailable
		}
		price := event.Prices[0]
		if price == nil || price.ID != "single1" || price.Term != (dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1}) ||
			price.ExpenseQuantity != 1 || int64(price.Amount.Value) != request.ExpectedCost.AmountMinor || string(price.Amount.Currency) != request.ExpectedCost.Currency {
			return ErrSavedEventUnavailable
		}
		date := schedule.Timing.Start.Date
		result = calendariusmodels.FinancialCommitmentFact{
			SpaceID: string(request.SpaceID), HappeningID: request.EventID, Title: event.Title, PriceRevision: int(event.PriceRevision),
			Prices: []calendariusmodels.FinancialCommitmentPriceFact{{
				PriceID: price.ID, AmountMinor: int64(price.Amount.Value), Currency: string(price.Amount.Currency), ExpenseQuantity: 1,
				Term: calendariusmodels.FinancialCommitmentTerm{Unit: string(price.Term.Unit), Length: 1}, Periods: []calendariusmodels.FinancialCommitmentPeriodFact{},
			}},
			Occurrences: []calendariusmodels.FinancialCommitmentOccurrenceFact{{
				OccurrenceID: schedule.SlotID + "@" + date, SlotID: schedule.SlotID, ScheduledDate: date, EffectiveDate: date,
			}},
		}
		return result.Validate()
	})
	if err != nil {
		return calendariusmodels.FinancialCommitmentFact{}, err
	}
	return result, nil
}

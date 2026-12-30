package facade4calendarius

import (
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
)

// GetSavedEventCommitment reads a single authorized estimate for the host's
// event-specific Budgetus projection. The fact contains no people or assets.
func GetSavedEventCommitment(ctx facade.ContextWithUser, key dto4calendarius.SavedEventKey, access SavedEventAccess) (result calendariusmodels.FinancialCommitmentFact, err error) {
	err = readSavedEvent(ctx, key, SavedEventAuthority{}, access, func(_ facade.ContextWithUser, _ dal.ReadTransaction, _ *dal4spaceus.SpaceWorkerParams, event *dbo4calendarius.HappeningDbo, schedule savedEventSchedule) error {
		if event.PriceRevision != 1 || len(event.Prices) != 1 || event.Slots[schedule.SlotID].Pricing != nil {
			return ErrSavedEventUnavailable
		}
		price := event.Prices[0]
		if price == nil || price.ID != "single1" || price.Term != (dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1}) ||
			price.ExpenseQuantity != 1 || !validSavedEventAmount(int64(price.Amount.Value), string(price.Amount.Currency)) {
			return ErrSavedEventUnavailable
		}
		date := schedule.Timing.Start.Date
		result = calendariusmodels.FinancialCommitmentFact{
			SpaceID: string(key.SpaceID), HappeningID: key.EventID, Title: event.Title, PriceRevision: int(event.PriceRevision),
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

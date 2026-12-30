package facade4calendarius

import (
	"context"
	"fmt"
	"slices"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/logus"
)

// RevokeHappeningCancellation marks happening as canceled
func RevokeHappeningCancellation(ctx facade.ContextWithUser, request dto4calendarius.CancelHappeningRequest) (err error) {
	logus.Debugf(ctx, "RevokeHappeningCancellation() %+v", request)
	if err = request.Validate(); err != nil {
		return err
	}

	err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
			if request.Date != "" && params.Happening.Data.Type == dbo4calendarius.HappeningTypeSingle {
				return fmt.Errorf("%w: only recurring happenings support revoking a single occurrence's cancellation by date; a single happening should be revoked without a date", facade.ErrBadRequest)
			}

			var calendarDay dbo4calendarius.CalendarDayEntry
			{ // Load records that might need to be updated
				var recordsToGet []record.Record

				if request.Date != "" {
					calendarDay = dbo4calendarius.NewCalendarDayEntry(request.SpaceID, request.Date)
					recordsToGet = append(recordsToGet, calendarDay.Record)
				}
				if request.Date == "" && params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
					recordsToGet = append(recordsToGet, params.SpaceModuleEntry.Record)
				}
				if err = tx.GetMulti(ctx, recordsToGet); err != nil {
					return
				}
			}

			// A dated revoke reinstates that one occurrence only: the whole
			// series' cancellation (status and brief) is revoked only by an
			// undated revoke, so a late dated revoke never reopens a series
			// cancelled since.
			if request.Date == "" {
				params.HappeningUpdates = params.Happening.Data.RemoveCancellation()
				if len(params.HappeningUpdates) > 0 {
					params.Happening.Record.MarkAsChanged()
				}
				if params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
					removeCancellationFromHappeningBriefInSpaceModuleEntry(params)
				}
			}
			if request.Date != "" {
				_, adjusted := calendarDay.Data.GetAdjustment(params.Happening.ID, request.SlotID)
				var before *moveDaySize
				if destination := moveDestination(adjusted, request.Date); destination != "" && adjusted.Cancellation != nil {
					size := measureMoveDay(calendarDay.Data)
					before = &size
					restored := *adjusted
					restored.Cancellation = nil
					if err = syncMovedOccurrence(ctx, tx, request.SpaceID, params.Happening.ID, request.SlotID,
						request.Date, destination, params.Happening.Data.GetSlot(request.SlotID), &restored,
						moveFallback(agendaSpaceZone(params.Space.Data))); err != nil {
						return err
					}
				}
				if err = removeCancellationFromCalendarDay(ctx, tx, params.Happening.ID, request.SlotID, calendarDay, before); err != nil {
					return fmt.Errorf("failed to remove cancellation from calendar day record: %w", err)
				}
			}
			return
		})
	if err != nil {
		return fmt.Errorf("failed to revoke happening cancellation: %w", err)
	}
	return
}

func removeCancellationFromHappeningBriefInSpaceModuleEntry(params *dal4calendarius.HappeningWorkerParams) {
	happeningBrief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(params.Happening.ID)
	if happeningBrief == nil {
		return
	}

	if updates := happeningBrief.RemoveCancellation(); len(updates) > 0 {
		for _, u := range updates {
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates,
				update.ByFieldPath(
					[]string{dbo4calendarius.RecurringHappeningsField, params.Happening.ID, u.FieldName()},
					u.Value()),
			)
		}
		params.SpaceModuleEntry.Record.MarkAsChanged()
	}
}

// removeCancellationFromCalendarDay revokes the cancellation of the
// occurrence (slotID, date) of happeningID on calendarDay. Only the
// cancellation goes: a time change, reservations and applied request IDs
// stay, and the entry is pruned when nothing else remains. A stored time
// change is never inferred to be cancellation bookkeeping: cancels store
// none, and a copy stored by an earlier release is kept like any time change
// (production held no Calendarius day records on 2026-12-15, so none needs
// cleanup).
func removeCancellationFromCalendarDay(ctx context.Context, tx dal.ReadwriteTransaction, happeningID, slotID string, calendarDay dbo4calendarius.CalendarDayEntry, before *moveDaySize) error {
	// Prune the day's expired leases first (pruning can drop adjustments).
	changed := calendarDay.Data.PruneExpiredReservations(ordinaryWriteClock())
	if happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(happeningID, slotID); slotAdjustment != nil && slotAdjustment.Cancellation != nil {
		changed = true
		slotAdjustment.Cancellation = nil
		if slotAdjustment.IsEmpty() {
			delete(happeningAdjustment.Slots, slotID)
		}
		if happeningAdjustment.IsEmpty() {
			delete(calendarDay.Data.HappeningAdjustments, happeningID)
			calendarDay.Data.HappeningIDs = slices.DeleteFunc(calendarDay.Data.HappeningIDs, func(id string) bool { return id == happeningID })
		}
	}
	if !changed {
		return nil
	}
	if len(calendarDay.Data.HappeningAdjustments) == 0 && len(calendarDay.Data.HappeningIDs) == 0 && len(calendarDay.Data.MovedHere) == 0 {
		if err := tx.Delete(ctx, calendarDay.Key); err != nil {
			return fmt.Errorf("failed to delete calendar day record: %w", err)
		}
		return nil
	}
	if before != nil {
		if err := checkGrowingMoveDay(*before, calendarDay.Data); err != nil {
			return err
		}
	}
	// Something else stays on the day (the slot change, reservations or
	// another happening's adjustment): save it without the cancellation.
	if err := tx.Set(ctx, calendarDay.Record); err != nil {
		return fmt.Errorf("failed to save calendar day record: %w", err)
	}
	return nil
}

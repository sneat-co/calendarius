package facade4calendarius

import (
	"bytes"
	"context"
	"encoding/json"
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
				if params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
					recordsToGet = append(recordsToGet, params.SpaceModuleEntry.Record)
				}
				if err = tx.GetMulti(ctx, recordsToGet); err != nil {
					return
				}
			}

			params.HappeningUpdates = params.Happening.Data.RemoveCancellation()
			if len(params.HappeningUpdates) > 0 {
				params.Happening.Record.MarkAsChanged()
			}

			if params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
				removeCancellationFromHappeningBriefInSpaceModuleEntry(params)
			}
			if request.Date != "" {
				slot := params.Happening.Data.GetSlot(request.SlotID)
				if err = removeCancellationFromCalendarDay(ctx, tx, params.Happening.ID, request.SlotID, slot, request.Date, calendarDay); err != nil {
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

// isCancellationCopy reports whether adjustment is provably the same-slot
// copy that a single-date cancel of earlier releases stored for slot on date:
// cancellation bookkeeping, not a real time change. Cancels no longer store
// one. A stored copy is provable only while it still equals the current
// weekly slot (date swapped in); after the series changes it cannot be told
// from a real change made by AdjustSlot (sneat-cli sends a full weekly copy
// with a new time), so it is kept.
func isCancellationCopy(adjustment, slot *dbo4calendarius.HappeningSlot, date string) bool {
	if adjustment == nil || slot == nil {
		return false
	}
	expected := *slot
	expected.Start.Date = date
	got, gotErr := json.Marshal(adjustment)
	want, wantErr := json.Marshal(&expected)
	return gotErr == nil && wantErr == nil && bytes.Equal(got, want)
}

// removeCancellationFromCalendarDay revokes the cancellation of the
// occurrence (slotID, date) of happeningID on calendarDay. A provable
// same-slot copy an earlier cancel stored goes too (isCancellationCopy), so
// the occurrence follows the weekly slot again; a real time change,
// reservations and applied request IDs stay. slot is the happening's current
// slot (nil if it is gone).
func removeCancellationFromCalendarDay(ctx context.Context, tx dal.ReadwriteTransaction, happeningID, slotID string, slot *dbo4calendarius.HappeningSlot, date string, calendarDay dbo4calendarius.CalendarDayEntry) error {
	if happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(happeningID, slotID); slotAdjustment != nil && slotAdjustment.Cancellation != nil {
		slotAdjustment.Cancellation = nil
		if isCancellationCopy(slotAdjustment.Adjustment, slot, date) {
			slotAdjustment.Adjustment = nil
		}
		if slotAdjustment.IsEmpty() {
			delete(happeningAdjustment.Slots, slotID)
		}
		if happeningAdjustment.IsEmpty() {
			delete(calendarDay.Data.HappeningAdjustments, happeningID)
			calendarDay.Data.HappeningIDs = slices.DeleteFunc(calendarDay.Data.HappeningIDs, func(id string) bool { return id == happeningID })
		}
		if len(calendarDay.Data.HappeningAdjustments) == 0 {
			if err := tx.Delete(ctx, calendarDay.Key); err != nil {
				return fmt.Errorf("failed to delete calendar day record: %w", err)
			}
			return nil
		}
		// Something else stays on the day (the slot change, reservations or
		// another happening's adjustment): save it without the cancellation.
		if err := tx.Set(ctx, calendarDay.Record); err != nil {
			return fmt.Errorf("failed to save calendar day record: %w", err)
		}
	}
	return nil
}

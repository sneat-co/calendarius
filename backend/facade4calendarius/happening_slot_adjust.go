package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/slice"
	"github.com/strongo/validation"
)

func CancelSlotAdjustment(ctx facade.ContextWithUser, request dto4calendarius.HappeningDateSlotIDRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}

	var worker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
		switch params.Happening.Data.Type {
		case dbo4calendarius.HappeningTypeSingle:
			return errors.New("only recurring happenings can be adjusted, single happenings should be updated")
		default:
			if err = cancelAdjustment(ctx, tx, params, request); err != nil {
				return fmt.Errorf("failed to cancel adjustment of a recurring happening: %w", err)
			}
			return err
		}
	}

	if err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest, worker); err != nil {
		return err
	}
	return nil
}

func cancelAdjustment(
	ctx context.Context, tx dal.ReadwriteTransaction,
	_ *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.HappeningDateSlotIDRequest,
) (err error) {
	calendarDay := dbo4calendarius.NewCalendarDayEntry(request.SpaceID, request.Date)
	if err = tx.Get(ctx, calendarDay.Record); err != nil {
		if record.IsNotFound(err) {
			return nil // nothing to cancel
		}
		return fmt.Errorf("failed to get calendar day record: %w", err)
	}
	// Prune the day's expired leases first (pruning can drop adjustments); a
	// record they changed is then stored whole (storeCalendarDay).
	pruned := calendarDay.Data.PruneExpiredReservations(ordinaryWriteClock())
	happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(request.HappeningID, request.SlotID)
	if slotAdjustment == nil {
		if pruned {
			return storeCalendarDay(ctx, tx, calendarDay)
		}
		return nil // nothing to cancel
	}
	if destination := moveDestination(slotAdjustment, request.Date); destination != "" {
		if err = syncMovedOccurrence(ctx, tx, request.SpaceID, request.HappeningID, request.SlotID,
			request.Date, destination, nil, nil, nil, false); err != nil {
			return err
		}
	}
	if len(slotAdjustment.Reservations) > 0 || len(slotAdjustment.RequestIDs) > 0 {
		// Reservations are consumers' holds and the applied request IDs keep
		// retries idempotent; neither is part of the change: keep them and
		// drop the change itself.
		slotAdjustment.Adjustment, slotAdjustment.Cancellation = nil, nil
		if err = tx.Set(ctx, calendarDay.Record); err != nil {
			return fmt.Errorf("failed to save calendar day record without the adjustment: %w", err)
		}
		return nil
	}
	delete(happeningAdjustment.Slots, request.SlotID)
	if len(happeningAdjustment.Slots) == 0 {
		delete(calendarDay.Data.HappeningAdjustments, request.HappeningID)
		calendarDay.Data.HappeningIDs = slice.RemoveInPlaceByValue(calendarDay.Data.HappeningIDs, request.HappeningID)
	}
	if pruned {
		return storeCalendarDay(ctx, tx, calendarDay)
	}
	if happeningAdjustment.IsEmpty() {
		if len(calendarDay.Data.HappeningAdjustments) == 0 && len(calendarDay.Data.HappeningIDs) == 0 && len(calendarDay.Data.MovedHere) == 0 {
			if err = tx.Delete(ctx, calendarDay.Key); err != nil {
				return fmt.Errorf("failed to delete calendar day record: %w", err)
			}
			return nil
		} else if err = tx.Update(ctx, calendarDay.Key, []update.Update{
			update.ByFieldPath([]string{"happeningAdjustments", request.HappeningID}, update.DeleteField),
			update.ByFieldName("happeningIDs", calendarDay.Data.HappeningIDs),
		}); err != nil {
			return fmt.Errorf("failed to update calendar day record with adjustment cancellation: %w", err)
		}
	} else {
		if err = tx.Update(ctx, calendarDay.Key, []update.Update{
			update.ByFieldPath([]string{"happeningAdjustments", request.HappeningID, "slots", request.SlotID}, update.DeleteField),
		}); err != nil {
			return fmt.Errorf("failed to update calendar day record with adjustment cancellation: %w", err)
		}
	}
	return nil
}

// AdjustSlot temporary changes slot (for example, time changed for a specific date, or first class has been canceled)
func AdjustSlot(ctx facade.ContextWithUser, request dto4calendarius.HappeningSlotDateRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}

	var worker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
		switch params.Happening.Data.Type {
		case dbo4calendarius.HappeningTypeSingle:
			return errors.New("only recurring happenings can be adjusted, single happenings should be updated")
		default:
			// Show roles go on the whole entry only (show_role_grants.go).
			if err = refuseSlotShowRoles("slot "+request.Slot.ID+" on "+request.Date, request.Slot.Related); err != nil {
				return err
			}
			if err = adjustSlotInCalendarDay(ctx, tx, params, request); err != nil {
				return fmt.Errorf("failed to adjust recurring happening: %w", err)
			}
			return err
		}
	}

	if err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest, worker); err != nil {
		return err
	}
	return nil
}

func adjustSlotInCalendarDay(
	ctx context.Context, tx dal.ReadwriteTransaction,
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.HappeningSlotDateRequest,
) error {
	calendarDay := dbo4calendarius.NewCalendarDayEntry(request.SpaceID, request.Date)
	if err := tx.Get(ctx, calendarDay.Record); err != nil {
		if !record.IsNotFound(err) {
			return fmt.Errorf("failed to get calendar day record: %w", err)
		}
	}

	var base *dbo4calendarius.HappeningSlot
	var zone *time.Location
	if params != nil {
		base = params.Happening.Data.GetSlot(request.Slot.ID)
		// Older weekly forms sent the series start date with every edit.
		// A copied date does not move the selected occurrence.
		if base != nil && request.Slot.Repeats == dbo4calendarius.RepeatPeriodWeekly &&
			request.Slot.Start.Date == base.Start.Date {
			request.Slot.Start.Date = ""
		}
		zone = moveFallback(agendaSpaceZone(params.Space.Data))
		change := &request.Slot.HappeningSlot
		clockForm := change.Repeats == dbo4calendarius.RepeatPeriodOnce || change.Repeats == dbo4calendarius.RepeatPeriodWeekly
		if base != nil && clockForm && (change.Start.Date == request.Date || change.Start.Date == "") &&
			change.End.Date == base.End.Date && (change.End.Date != request.Date ||
			change.End.Time < change.Start.Time && change.DurationInMinutes == 0) {
			change.End.Date = ""
		}
		// The form posts an identity date and two clocks. Older clients
		// copied the series dates. Neither form requests a move home.
		_, prior := calendarDay.Data.GetAdjustment(request.HappeningID, request.Slot.ID)
		if base != nil && clockForm && prior != nil && prior.Adjustment != nil &&
			(change.Start.Date == request.Date || change.Start.Date == "") &&
			(change.End.Date == "" || change.End.Date == base.End.Date) &&
			change.Start.Time != "" && change.End.Time != "" &&
			change.UTCOffset == "" && change.EndUTCOffset == "" &&
			(change.TimeZone == "" || change.TimeZone == base.TimeZone || change.TimeZone == prior.Adjustment.TimeZone) {
			if prior.Adjustment.UTCOffset != "" || prior.Adjustment.EndUTCOffset != "" {
				return validation.NewErrBadRequestFieldValue("schedule", zonedTimingReason)
			}
			if before, ok := storedOccurrenceRange(base, request.Date, prior); ok {
				change.Start.Date, change.End.Date = before.StartDate, ""
				change.TimeZone = prior.Adjustment.TimeZone
				// An explicit elapsed duration can select the other end in a
				// fold, even if both clocks are identical. A clock-only retry
				// inherits the previously validated endpoint.
				same := change.Start.Time == before.StartTime && change.End.Time == before.EndTime
				storedMinutes := prior.Adjustment.DurationInMinutes
				if same && (change.DurationInMinutes == 0 || change.DurationInMinutes == storedMinutes) {
					change.End.Date, change.DurationInMinutes = before.EndDate, storedMinutes
				} else if storedMinutes >= 24*60 || before.EndDate > addDays(before.StartDate, 1) {
					return validation.NewErrBadRequestFieldValue("schedule", "a multi-day occurrence needs an explicit date range")
				} else if change.Start.Time == change.End.Time && change.DurationInMinutes == 0 {
					return validation.NewErrBadRequestFieldValue("schedule", "choose distinct times or provide an elapsed duration")
				}
			}
		}
		if base != nil && clockForm &&
			(change.Start.Date == request.Date || change.Start.Date == "") &&
			change.Start.Time != "" && change.End.Time != "" && (change.Start.Time != change.End.Time || change.DurationInMinutes > 0) &&
			(zone != nil || base.TimeZone != "" || change.TimeZone != "") {
			change.Start.Date = request.Date
			if err := normalizeOccurrenceTiming(base, change, zone, true); err != nil {
				return err
			}
		}
	}
	return saveSlotAdjustment(ctx, tx, request, calendarDay, base, zone)
}

func saveSlotAdjustment(ctx context.Context, tx dal.ReadwriteTransaction, request dto4calendarius.HappeningSlotDateRequest, calendarDay dbo4calendarius.CalendarDayEntry, base *dbo4calendarius.HappeningSlot, zone *time.Location) error {
	// TODO: We should cancel/delete adjustment if it matches original timing

	// Prune the day's expired leases first (pruning can drop adjustments).
	pruned := calendarDay.Data.PruneExpiredReservations(ordinaryWriteClock())
	happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(request.HappeningID, request.Slot.ID)
	before := measureMoveDay(calendarDay.Data)
	oldDestination := moveDestination(slotAdjustment, request.Date)
	newDestination := requestedMoveDestination(&dbo4calendarius.SlotAdjustment{Adjustment: &request.Slot.HappeningSlot}, request.Date)
	// Never freeze a floating wall time in an inferred UTC zone.
	floatingEnd := request.Slot.End.Time != "" && request.Slot.EndUTCOffset == ""
	if newDestination != "" && zone == nil && (base == nil || base.TimeZone == "") &&
		request.Slot.TimeZone == "" && (request.Slot.UTCOffset == "" || floatingEnd) {
		return ErrSlotMoveTimeZoneRequired
	}
	// First moves and returns to the ordinary schedule both need a real
	// original occurrence. Re-moving an existing one keeps its identity.
	if base != nil && ((oldDestination == "" && newDestination != "") ||
		(oldDestination != "" && newDestination == "")) {
		location, err := dbo4calendarius.SlotLocation(base, zone)
		if err != nil {
			return err
		}
		if _, scheduled := dbo4calendarius.WeeklyOccurrenceStart(base, request.Date, location); !scheduled {
			return validation.NewErrBadRequestFieldValue("date", "choose an original date of this recurring slot")
		}
	}
	if slotAdjustment == nil {
		if happeningAdjustment == nil {
			happeningAdjustment = &dbo4calendarius.HappeningAdjustment{}
			if calendarDay.Data.HappeningAdjustments == nil {
				calendarDay.Data.HappeningAdjustments = make(map[string]*dbo4calendarius.HappeningAdjustment, 1)
			}
			calendarDay.Data.HappeningAdjustments[request.HappeningID] = happeningAdjustment
		}
		slotAdjustment = new(dbo4calendarius.SlotAdjustment)
		if happeningAdjustment.Slots == nil {
			happeningAdjustment.Slots = make(map[string]*dbo4calendarius.SlotAdjustment, 1)
		}
		happeningAdjustment.Slots[request.Slot.ID] = slotAdjustment
	}
	slotAdjustment.Adjustment = &request.Slot.HappeningSlot
	var happeningIDsChanged bool
	if happeningIDsChanged = slice.Index(calendarDay.Data.HappeningIDs, request.HappeningID) < 0; happeningIDsChanged {
		calendarDay.Data.HappeningIDs = append(calendarDay.Data.HappeningIDs, request.HappeningID)
	}

	if err := calendarDay.Data.Validate(); err != nil {
		return fmt.Errorf("calednar day record is not valid: %w", err)
	}

	if oldDestination != "" || newDestination != "" {
		if err := syncMovedOccurrence(ctx, tx, request.SpaceID, request.HappeningID, request.Slot.ID,
			request.Date, oldDestination, base, slotAdjustment, zone, true); err != nil {
			return err
		}
		if err := checkGrowingMoveDay(before, calendarDay.Data); err != nil {
			return err
		}
	}

	if calendarDay.Record.Exists() {
		updates := []update.Update{
			update.ByFieldName("happeningAdjustments", calendarDay.Data.HappeningAdjustments),
		}
		if happeningIDsChanged || pruned { // pruning may have dropped other happenings' IDs
			updates = append(updates,
				update.ByFieldName("happeningIDs", calendarDay.Data.HappeningIDs))
		}
		if err := tx.Update(ctx, calendarDay.Key, updates); err != nil {
			return fmt.Errorf("failed to update calendar day record with happening slotAdjustment: %w", err)
		}
	} else {
		if err := tx.Insert(ctx, calendarDay.Record); err != nil {
			return fmt.Errorf("failed to insert calendar day record with happening slotAdjustment: %w", err)
		}
	}
	return nil
}

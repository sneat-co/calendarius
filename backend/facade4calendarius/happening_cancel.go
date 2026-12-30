package facade4calendarius

import (
	"context"
	"errors"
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
	"github.com/strongo/validation"
)

// CancelHappening cancel a happening or it's slot or a single occurrence at specific date
func CancelHappening(ctx facade.ContextWithUser, request dto4calendarius.CancelHappeningRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}

	err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
			switch params.Happening.Data.Type {
			case "":
				return fmt.Errorf("happening record has no type: %w", validation.NewErrRecordIsMissingRequiredField("type"))
			case dbo4calendarius.HappeningTypeSingle:
				if request.Date != "" {
					return fmt.Errorf("%w: only recurring happenings support canceling a single occurrence by date; a single happening should be canceled without a date", facade.ErrBadRequest)
				}
				return cancelSingleHappening(ctx, params, request)
			case dbo4calendarius.HappeningTypeRecurring:
				return cancelRecurringHappeningInstance(ctx, tx, params, request)
			default:
				return validation.NewErrBadRecordFieldValue("type", "happening has unknown type: "+params.Happening.Data.Type)
			}
		})
	if err != nil {
		return fmt.Errorf("failed to cancel happening: %w", err)
	}
	return
}

func cancelSingleHappening(ctx context.Context, params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.CancelHappeningRequest) error {
	return cancelSingleHappeningWith(ctx, params, func() dbo4calendarius.Cancellation {
		return CreateCancellation(params.UserID(), request.Reason)
	})
}

// cancelSingleHappeningWith is the single-happening cancel for a person and
// for the system alike; only who the cancellation names differs.
func cancelSingleHappeningWith(ctx context.Context, params *dal4calendarius.HappeningWorkerParams, newCancellation func() dbo4calendarius.Cancellation) error {
	switch params.Happening.Data.Status {
	case "":
		return validation.NewErrRecordIsMissingRequiredField("status")
	case dbo4calendarius.HappeningStatusActive:
		cancellation := newCancellation()
		happeningUpdates := params.Happening.Data.MarkAsCanceled(cancellation)
		if err := params.Happening.Data.Validate(); err != nil {
			return fmt.Errorf("happening record is not valid: %w", err)
		}
		params.HappeningUpdates = append(params.HappeningUpdates, happeningUpdates...)
		params.Happening.Record.MarkAsChanged()
	case // Nothing to do
		dbo4calendarius.HappeningStatusCanceled,
		dbo4calendarius.HappeningStatusDeleted:
		logus.Infof(ctx, "An attempt to cancel happening that is already canceled or deleted: happeningID=%s, status=%s",
			params.Happening.ID, params.Happening.Data.Status)
	default:
		return fmt.Errorf("only active happening can be canceled but happening is in status=[%s]", params.Happening.Data.Status)
	}
	return nil
}

func cancelRecurringHappeningInstance(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.CancelHappeningRequest,
) (err error) {

	var calendarDay dbo4calendarius.CalendarDayEntry
	{ // Load records that might need to be updated
		var recordsToGet []record.Record

		if request.Date != "" {
			calendarDay = dbo4calendarius.NewCalendarDayEntry(request.SpaceID, request.Date)
			recordsToGet = append(recordsToGet, calendarDay.Record)
		} else if params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
			// We do not update space module entry if it's a single happening or if a specific date is provided
			recordsToGet = append(recordsToGet, params.SpaceModuleEntry.Record)
		}
		if len(recordsToGet) > 0 {
			if err = tx.GetMulti(ctx, recordsToGet); err != nil {
				return
			}
		}
	}

	uid := params.UserID()
	cancellation := CreateCancellation(uid, request.Reason)

	if request.Date == "" {
		happeningBrief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(params.Happening.ID)
		if happeningBrief == nil {
			return errors.New("happening brief is not found in space record")
		}

		if params.HappeningUpdates = params.Happening.Data.MarkAsCanceled(cancellation); len(params.HappeningUpdates) > 0 {
			params.Happening.Record.MarkAsChanged()
		}
		updates := happeningBrief.MarkAsCanceled(cancellation)
		if err = happeningBrief.Validate(); err != nil {
			return fmt.Errorf("happening brief in team record is not valid: %w", err)
		}
		for _, u := range updates {
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates,
				update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, params.Happening.ID, u.FieldName()}, u.Value()),
			)
		}
		params.SpaceModuleEntry.Record.MarkAsChanged()
	} else if err = addCancellationToCalendarDayAdjustments(ctx, tx, request, params, cancellation, calendarDay); err != nil {
		return fmt.Errorf("failed to add cancellation to calendar day adjustments: %w", err)
	}

	return nil
}

func addCancellationToCalendarDayAdjustments(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	request dto4calendarius.CancelHappeningRequest,
	params *dal4calendarius.HappeningWorkerParams,
	cancellation dbo4calendarius.Cancellation,
	calendarDay dbo4calendarius.CalendarDayEntry,
) (err error) {
	var dayUpdates []update.Update
	_, original := calendarDay.Data.GetAdjustment(params.Happening.ID, request.SlotID)
	destination := moveDestination(original, request.Date)
	var before moveDaySize
	if destination != "" {
		before = measureMoveDay(calendarDay.Data)
	}
	// Prune the day's expired leases first (pruning can drop adjustments).
	pruned := calendarDay.Data.PruneExpiredReservations(ordinaryWriteClock())
	happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(params.Happening.ID, request.SlotID)
	modified := slotAdjustment == nil || pruned
	if slotAdjustment == nil {
		if params.Happening.Data.GetSlot(request.SlotID) == nil {
			return fmt.Errorf("%w: slot not found by SlotID=%v", facade.ErrBadRequest, request.SlotID)
		}
		// Only the cancellation is stored: the day record's date and the
		// slot ID identify the occurrence, and the expander
		// (dbo4calendarius.ExpandRecurring) reads the cancellation directly.
		// Earlier releases also stored a copy of the weekly slot; once the
		// series changes, such a copy cannot be told from a real time change
		// (see removeCancellationFromCalendarDay).
		slotAdjustment = &dbo4calendarius.SlotAdjustment{Cancellation: &cancellation}
		if happeningAdjustment == nil {
			happeningAdjustment = new(dbo4calendarius.HappeningAdjustment)
			if calendarDay.Data.HappeningAdjustments == nil {
				calendarDay.Data.HappeningAdjustments = make(map[string]*dbo4calendarius.HappeningAdjustment, 1)
			}
			calendarDay.Data.HappeningAdjustments[params.Happening.ID] = happeningAdjustment
		}

		if happeningAdjustment.Slots == nil {
			happeningAdjustment.Slots = make(map[string]*dbo4calendarius.SlotAdjustment, 1)
		}
		happeningAdjustment.Slots[request.SlotID] = slotAdjustment
	}
	if !slices.Contains(calendarDay.Data.HappeningIDs, params.Happening.ID) {
		calendarDay.Data.HappeningIDs = append(calendarDay.Data.HappeningIDs, params.Happening.ID)
		dayUpdates = append(dayUpdates, update.ByFieldName("happeningIDs", calendarDay.Data.HappeningIDs))
	} else if pruned { // pruning may have dropped other happenings' IDs
		dayUpdates = append(dayUpdates, update.ByFieldName("happeningIDs", calendarDay.Data.HappeningIDs))
	}
	if slotAdjustment.Cancellation == nil || *slotAdjustment.Cancellation != cancellation {
		modified = true
		slotAdjustment.Cancellation = &cancellation
	}

	if err = calendarDay.Data.Validate(); err != nil {
		return fmt.Errorf("calendar day record is not valid: %w", err)
	}

	if destination != "" {
		if err = syncMovedOccurrence(ctx, tx, request.SpaceID, params.Happening.ID, request.SlotID,
			request.Date, destination, params.Happening.Data.GetSlot(request.SlotID), slotAdjustment,
			moveFallback(agendaSpaceZone(params.Space.Data)), false); err != nil {
			return err
		}
		if err = checkGrowingMoveDay(before, calendarDay.Data); err != nil {
			return err
		}
		modified = true // a legacy adjustment may have been normalized
	}
	if !calendarDay.Record.Exists() {
		if err = tx.Insert(ctx, calendarDay.Record); err != nil {
			return fmt.Errorf("failed to create calendar day record: %w", err)
		}
	} else if modified {
		dayUpdates = append(dayUpdates, update.ByFieldName("happeningAdjustments", calendarDay.Data.HappeningAdjustments))
		if err = tx.Update(ctx, calendarDay.Key, dayUpdates); err != nil {
			return fmt.Errorf("failed to update calendar day record: %w", err)
		}
	}
	return err
}

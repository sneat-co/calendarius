package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/slice"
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
			// Cancelling the adjustment returns the occurrence to the slot it
			// repeats: the show roles the adjustment had and the slot has not
			// are removed, those the slot has and it had not come back, and
			// every other show-role key stored on the adjustment is deleted
			// with it (unless it is an exact copy of the slot's).
			authorizeShowRoles := func(previous *dbo4calendarius.SlotAdjustment) error {
				slot := params.Happening.Data.GetSlot(request.SlotID)
				place := adjustmentPlace(request.SlotID, request.Date)
				changes := showRoleChangesBetween(place, occurrenceRelated(slot, previous), slotRelated(slot))
				if previous.Adjustment != nil {
					changes = append(changes, droppedAdjustmentKeys(place, previous.Adjustment.Related, slotRelated(slot))...)
				}
				if previous.Cancellation != nil {
					changes = append(changes, showEndingChanges(params.Happening.Data, request.SlotID, request.Date, previous)...)
				}
				if err := authorizeShowRoleChanges(ctx, tx, params.Space, params.UserID(), params.Happening.Data, changes); err != nil {
					return fmt.Errorf("%w; cancel_adjustment deletes the day's adjustment, its show roles and any cancellation on it", err)
				}
				return nil
			}
			if err = cancelAdjustment(ctx, tx, params, request, authorizeShowRoles); err != nil {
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
	authorizeShowRoles func(previous *dbo4calendarius.SlotAdjustment) error,
) (err error) {
	calendarDay := dbo4calendarius.NewCalendarDayEntry(request.SpaceID, request.Date)
	if err = tx.Get(ctx, calendarDay.Record); err != nil {
		if record.IsNotFound(err) {
			return nil // nothing to cancel
		}
		return fmt.Errorf("failed to get calendar day record: %w", err)
	}
	happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(request.HappeningID, request.SlotID)
	if slotAdjustment == nil {
		return nil // nothing to cancel
	}
	if err = authorizeShowRoles(slotAdjustment); err != nil {
		return err
	}
	delete(happeningAdjustment.Slots, request.SlotID)
	if len(happeningAdjustment.Slots) == 0 {
		delete(calendarDay.Data.HappeningAdjustments, request.HappeningID)
		calendarDay.Data.HappeningIDs = slice.RemoveInPlaceByValue(calendarDay.Data.HappeningIDs, request.HappeningID)
		if len(calendarDay.Data.HappeningAdjustments) == 0 {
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
			// The occurrence's roles go from the day's adjustment (or, without
			// one, the slot it repeats) to the adjustment written now. Without
			// related (a time edit) the adjustment keeps those show roles.
			authorizeShowRoles := func(previous *dbo4calendarius.SlotAdjustment, next *dbo4calendarius.HappeningSlot) error {
				before := occurrenceRelated(params.Happening.Data.GetSlot(request.Slot.ID), previous)
				if next.Related == nil {
					next.Related = keepShowRoles(before)
				}
				if err := authorizeShowRoleGrants(ctx, tx, params.Space, params.UserID(), params.Happening.Data,
					showRoleChangesBetween(adjustmentPlace(request.Slot.ID, request.Date), before, next.Related)); err != nil {
					return err
				}
				// A key the occurrence already had keeps its created, so a
				// replaced adjustment drops no grant (show_role_grants.go).
				settleShowRoles(before, next.Related, params.UserID(), params.Started)
				return nil
			}
			if err = adjustSlotInCalendarDay(ctx, tx, params, request, authorizeShowRoles); err != nil {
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
	_ *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.HappeningSlotDateRequest,
	authorizeShowRoles func(previous *dbo4calendarius.SlotAdjustment, next *dbo4calendarius.HappeningSlot) error,
) error {
	calendarDay := dbo4calendarius.NewCalendarDayEntry(request.SpaceID, request.Date)
	if err := tx.Get(ctx, calendarDay.Record); err != nil {
		if !record.IsNotFound(err) {
			return fmt.Errorf("failed to get calendar day record: %w", err)
		}
	}

	// TODO: We should cancel/delete adjustment if it matches original timing

	happeningAdjustment, slotAdjustment := calendarDay.Data.GetAdjustment(request.HappeningID, request.Slot.ID)
	// The adjustment is written whole, so show roles it gains or loses are
	// changes to those roles (show_role_grants.go).
	if err := authorizeShowRoles(slotAdjustment, &request.Slot.HappeningSlot); err != nil {
		return err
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

	if calendarDay.Record.Exists() {
		updates := []update.Update{
			update.ByFieldName("happeningAdjustments", calendarDay.Data.HappeningAdjustments),
		}
		if happeningIDsChanged {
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

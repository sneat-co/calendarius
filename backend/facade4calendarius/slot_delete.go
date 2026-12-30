package facade4calendarius

import (
	"context"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/logus"
	"github.com/strongo/validation"
)

// DeleteSlot deletes happening
func DeleteSlot(ctx facade.ContextWithUser, request dto4calendarius.DeleteHappeningSlotRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}
	err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
			return deleteSlotTxWorker(ctx, tx, params, request)
		})
	if err != nil {
		return fmt.Errorf("failed to delete happening: %w", err)
	}
	return
}

func deleteSlotTxWorker(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.DeleteHappeningSlotRequest) (err error) {
	switch params.Happening.Data.Type {
	case "":
		return fmt.Errorf("unknown happening type: %w", validation.NewErrRecordIsMissingRequiredField("type"))
	case dbo4calendarius.HappeningTypeSingle:
		if err = authorizeLastSlotDeletion(ctx, tx, params, request); err != nil {
			return err
		}
		removeSlotFromHappeningDbo(ctx, params, request)
	case dbo4calendarius.HappeningTypeRecurring:
		if err = tx.Get(ctx, params.SpaceModuleEntry.Record); err != nil {
			return
		}
		if err = authorizeLastSlotDeletion(ctx, tx, params, request); err != nil {
			return err
		}
		removeSlotFromRecurringHappening(ctx, params, request)
	default:
		return validation.NewErrBadRecordFieldValue("type", "happening has unknown type: "+params.Happening.Data.Type)
	}
	return nil
}

func removeSlotFromRecurringHappening(
	ctx context.Context,
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.DeleteHappeningSlotRequest,
) {
	removeSlotFromHappeningDbo(ctx, params, request)
	if params.SpaceModuleEntry.Record.Exists() {
		removeSlotFromHappeningBriefInSpaceRecord(params, request)
	}
}

func removeSlotFromHappeningDbo(
	ctx context.Context,
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.DeleteHappeningSlotRequest,
) {
	logus.Debugf(ctx, "removeSlotFromHappeningDbo() %+v", request)
	if len(params.Happening.Data.Slots) == 0 {
		return
	}
	if request.Weekday == "" {
		if params.Happening.Data.Slots[request.SlotID] != nil {
			if len(params.Happening.Data.Slots) == 1 {
				params.Happening.Data.Status = dbo4calendarius.HappeningStatusDeleted

				params.HappeningUpdates = append(params.HappeningUpdates,
					update.ByFieldName("status", params.Happening.Data.Status))
			} else {
				delete(params.Happening.Data.Slots, request.SlotID)
				params.HappeningUpdates = append(params.HappeningUpdates,
					update.ByFieldPath([]string{dbo4calendarius.SlotsField, request.SlotID}, update.DeleteField))
				if params.Happening.Data.Type == dbo4calendarius.HappeningTypeSingle {
					applySingleHappeningDateUpdates(params)
				}
			}
			params.Happening.Record.MarkAsChanged()
		}
	} else {
		slot := params.Happening.Data.GetSlot(request.SlotID)
		if changed := removeWeekday(slot, request.Weekday); changed {
			params.HappeningUpdates = append(params.HappeningUpdates,
				update.ByFieldName(dbo4calendarius.SlotsField, params.Happening.Data.Slots))
			params.Happening.Record.MarkAsChanged()
		}
	}
}

func removeSlotFromHappeningBriefInSpaceRecord(
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.DeleteHappeningSlotRequest,
) {
	brief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(params.Happening.ID)
	if brief == nil {
		return
	}
	if request.Weekday == "" {
		if brief.Slots[request.SlotID] != nil {
			if len(brief.Slots) == 1 {
				if brief.Status != dbo4calendarius.HappeningStatusDeleted {
					brief.Status = dbo4calendarius.HappeningStatusDeleted

					params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath(
						[]string{dbo4calendarius.RecurringHappeningsField, params.Happening.ID, "status"},
						params.Happening.Data.Status,
					))
					params.SpaceModuleEntry.Record.MarkAsChanged()
				}
			} else {
				delete(brief.Slots, request.SlotID)

				params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath(
					[]string{dbo4calendarius.RecurringHappeningsField, params.Happening.ID, dbo4calendarius.SlotsField, request.SlotID},
					update.DeleteField,
				))
				params.SpaceModuleEntry.Record.MarkAsChanged()
			}
		}
	} else {
		slot := brief.GetSlot(request.SlotID)
		if slot == nil {
			return
		}
		if changed := removeWeekday(slot, request.Weekday); changed {
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath(
				[]string{dbo4calendarius.RecurringHappeningsField, params.Happening.ID, dbo4calendarius.SlotsField, request.SlotID, "weekdays"},
				slot.Weekdays,
			))
			params.SpaceModuleEntry.Record.MarkAsChanged()
		}
	}
}

func removeWeekday(slot *dbo4calendarius.HappeningSlot, weekday dbo4calendarius.WeekdayCode) (changed bool) {
	if slot == nil {
		return false
	}
	weekdays := make([]dbo4calendarius.WeekdayCode, 0, len(slot.Weekdays))
	for _, wd := range slot.Weekdays {
		if wd != weekday {
			weekdays = append(weekdays, wd)
		}
	}
	if changed = len(weekdays) != len(slot.Weekdays); changed {
		slot.Weekdays = weekdays
	}
	return
}

// authorizeLastSlotDeletion: deleting the LAST slot deletes the entry (status
// "deleted"), so it needs the right to remove every show role on the entry,
// like delete_happening. Other slots carry no show roles.
func authorizeLastSlotDeletion(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.DeleteHappeningSlotRequest) error {
	entry := happeningOrBrief(params)
	if request.Weekday != "" || entry.Slots[request.SlotID] == nil || len(entry.Slots) != 1 {
		return nil
	}
	if err := authorizeShowRoleChanges(ctx, tx, params.Space, params.UserID(), entry, showRoleChangesBetween(entry.Related, nil)); err != nil {
		return fmt.Errorf("%w; deleting the last slot deletes the entry with every role on it", err)
	}
	return nil
}

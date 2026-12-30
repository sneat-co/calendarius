package facade4calendarius

import (
	"context"
	"fmt"
	"sort"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

type PutMode string

const (
	AddSlot    PutMode = "AddSlot"
	UpdateSlot PutMode = "UpdateSlot"
)

func UpdateHappeningSlot(ctx facade.ContextWithUser, putMode PutMode, request dto4calendarius.HappeningSlotRequest) (err error) {
	if err = request.Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}

	worker := func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
		return updateHappeningSlotTxWorker(ctx, tx, params, putMode, request)
	}

	return dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest, worker)
}

func updateHappeningSlotTxWorker(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, putMode PutMode, request dto4calendarius.HappeningSlotRequest) (err error) {
	if err = params.GetRecords(ctx, tx); err != nil {
		return err
	}

	slot := &request.Slot.HappeningSlot

	if err = refuseSlotShowRoles("slot "+request.Slot.ID, slot.Related); err != nil {
		return err
	}
	if existingSlot := params.Happening.Data.GetSlot(request.Slot.ID); existingSlot == nil && putMode == UpdateSlot {
		return validation.NewErrBadRequestFieldValue("slot.id", "slot not found by SlotID="+request.Slot.ID)
	}

	applyHappeningSlotUpdate(params, request.Slot.ID, slot)
	if params.Happening.Data.Type == dbo4calendarius.HappeningTypeSingle {
		applySingleHappeningDateUpdates(params)
		return nil
	}

	if params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
		if happeningBrief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(params.Happening.ID); happeningBrief != nil {
			if err = happeningBrief.Validate(); err != nil {
				return fmt.Errorf("happening brief is not valid before update: %w", err)
			}
			switch putMode {
			case AddSlot:
				if happeningBrief.HasSlot(request.Slot.ID) {
					return validation.NewErrBadRequestFieldValue("slotID",
						"happening already have slot with ContactID="+request.Slot.ID)
				}
			case UpdateSlot:
				if !happeningBrief.HasSlot(request.Slot.ID) {
					return validation.NewErrBadRequestFieldValue("slotID", "slot not found by SlotID="+request.Slot.ID)
				}
			default:
				return fmt.Errorf("unsupported put mode: %v", putMode)
			}
			happeningBrief.Slots[request.Slot.ID] = slot
			if err = happeningBrief.Validate(); err != nil {
				return fmt.Errorf("happening brief is not valid after update: %w", err)
			}
			params.SpaceModuleEntry.Record.MarkAsChanged()
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath(
				[]string{dbo4calendarius.RecurringHappeningsField, params.Happening.ID, dbo4calendarius.SlotsField, request.Slot.ID},
				slot,
			))
		}
	}
	return
}

func applyHappeningSlotUpdate(params *dal4calendarius.HappeningWorkerParams, slotID string, slot *dbo4calendarius.HappeningSlot) {
	if params.Happening.Data.Slots == nil {
		params.Happening.Data.Slots = make(map[string]*dbo4calendarius.HappeningSlot, 1)
	}
	params.Happening.Data.Slots[slotID] = slot
	params.Happening.Record.MarkAsChanged()
	params.HappeningUpdates = []update.Update{
		update.ByFieldPath([]string{dbo4calendarius.SlotsField, slotID}, slot),
	}
}

func applySingleHappeningDateUpdates(params *dal4calendarius.HappeningWorkerParams) {
	dateSet := make(map[string]struct{}, len(params.Happening.Data.Slots)*2)
	for _, happeningSlot := range params.Happening.Data.Slots {
		if happeningSlot == nil {
			continue
		}
		if happeningSlot.Start.Date != "" {
			dateSet[happeningSlot.Start.Date] = struct{}{}
		}
		endDate := happeningSlot.End.Date
		if endDate == "" && happeningSlot.Repeats == dbo4calendarius.RepeatPeriodOnce &&
			happeningSlot.EndUTCOffset == "" && isAgendaDate(happeningSlot.Start.Date) {
			start, startOK := dbo4calendarius.ClockMinutes(happeningSlot.Start.Time)
			end, endOK := dbo4calendarius.ClockMinutes(happeningSlot.End.Time)
			if startOK && endOK && end < start {
				endDate = addDays(happeningSlot.Start.Date, 1)
			}
		}
		if endDate != "" {
			dateSet[endDate] = struct{}{}
		}
	}
	params.Happening.Data.Dates = params.Happening.Data.Dates[:0]
	for date := range dateSet {
		params.Happening.Data.Dates = append(params.Happening.Data.Dates, date)
	}
	sort.Strings(params.Happening.Data.Dates)
	params.Happening.Data.DateMin = ""
	params.Happening.Data.DateMax = ""
	for _, date := range params.Happening.Data.Dates {
		if params.Happening.Data.DateMin == "" || date < params.Happening.Data.DateMin {
			params.Happening.Data.DateMin = date
		}
		if date > params.Happening.Data.DateMax {
			params.Happening.Data.DateMax = date
		}
	}
	params.HappeningUpdates = append(params.HappeningUpdates,
		params.Happening.Data.UpdatesWhenDatesChanged()...)
}

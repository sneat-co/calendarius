package facade4calendarius

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

// SlotTimingTarget identifies a slot or the original calendar date of one weekly occurrence.
type SlotTimingTarget struct {
	SpaceID     string `json:"spaceID"`
	HappeningID string `json:"happeningID"`
	SlotID      string `json:"slotID"`
	Date        string `json:"date,omitempty"`
}

type SlotTimingView struct {
	SlotTimingTarget
	Revision   string                        `json:"revision"`
	Schedule   HappeningEditSchedule         `json:"schedule"`
	Weekdays   []dbo4calendarius.WeekdayCode `json:"weekdays,omitempty"`
	Adjustment *SlotTimingAdjustment         `json:"adjustment,omitempty"`
	CanRestore bool                          `json:"canRestore"`
	Reason     string                        `json:"reason,omitempty"`
}

type SlotTimingAdjustment struct {
	HappeningEditSchedule
	DurationInMinutes int `json:"durationInMinutes"`
}

type SlotTimingChange struct {
	SlotTimingTarget
	Revision string                        `json:"revision"`
	Schedule *HappeningEditSchedule        `json:"schedule,omitempty"`
	Weekdays []dbo4calendarius.WeekdayCode `json:"weekdays,omitempty"`
	Restore  bool                          `json:"restore,omitempty"`
}

func (r SlotTimingTarget) Validate() error {
	if err := (entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(r.SpaceID), IDs: []string{r.HappeningID, r.SlotID}}).Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}
	if r.Date != "" && !isAgendaDate(r.Date) {
		return validation.NewErrBadRequestFieldValue("date", "choose a valid occurrence date")
	}
	return nil
}

func (r SlotTimingChange) Validate() error {
	if err := r.SlotTimingTarget.Validate(); err != nil {
		return err
	}
	if r.Restore == (r.Schedule != nil) || r.Restore && r.Date == "" || r.Date != "" && r.Weekdays != nil {
		return validation.NewBadRequestError(fmt.Errorf("specify one timing change or restore the original time of an occurrence"))
	}
	return nil
}

func GetSlotTiming(ctx context.Context, userID string, target SlotTimingTarget) (result SlotTimingView, err error) {
	if err = target.Validate(); err != nil {
		return
	}
	err = readHappeningForEdit(ctx, userID, target.SpaceID, target.HappeningID,
		func(ctx context.Context, tx dal.ReadTransaction, h *dbo4calendarius.HappeningDbo, gated bool) error {
			view, _, err := readSlotTiming(ctx, tx, target, h, gated)
			result = view
			return err
		})
	return
}

func SaveSlotTiming(ctx context.Context, userID string, change SlotTimingChange) error {
	if err := change.Validate(); err != nil {
		return err
	}
	target := change.SlotTimingTarget
	return saveHappeningEditTx(ctx, userID,
		HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: target.HappeningID}.target(),
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			before, day, err := readSlotTiming(ctx, tx, target, params.Happening.Data, params.Space.Data.InviteGate != "")

			if err != nil {
				return err
			}
			if change.Revision != before.Revision {
				return ErrHappeningEditStale
			}
			if before.Reason != "" || change.Restore && !before.CanRestore {
				return ErrHappeningEditUnavailable
			}
			base := params.Happening.Data.Slots[target.SlotID]
			if target.Date != "" {
				return saveOccurrenceTiming(ctx, tx, day, before, change, base)
			}
			slot, err := patchBaseSlotTiming(*base, change)
			if err != nil {
				return err
			}
			applyHappeningSlotUpdate(params, target.SlotID, &slot)
			if slot.Repeats == dbo4calendarius.RepeatPeriodOnce {
				applySingleHappeningDateUpdates(params)
			}
			return nil
		})
}

func readSlotTiming(ctx context.Context, tx dal.ReadTransaction, target SlotTimingTarget, h *dbo4calendarius.HappeningDbo, gated bool) (view SlotTimingView, day dbo4calendarius.CalendarDayEntry, err error) {
	if target.Date != "" {
		day = dbo4calendarius.NewCalendarDayEntry(coretypes.SpaceID(target.SpaceID), target.Date)
		if err = tx.Get(ctx, day.Record); err != nil && !record.IsNotFound(err) {
			return
		}
	}
	view, err = slotTimingView(target, h, day.Data, gated)
	return
}

func slotTimingView(target SlotTimingTarget, h *dbo4calendarius.HappeningDbo, day *dbo4calendarius.CalendarDayDbo, gated bool) (view SlotTimingView, err error) {
	view.SlotTimingTarget = target
	slot := h.Slots[target.SlotID]
	if slot == nil {
		return view, record.ErrRecordNotFound
	}
	entry, err := happeningEditView(target.SpaceID, target.HappeningID, h, gated)
	if err != nil {
		return view, err
	}
	var adjustment *dbo4calendarius.SlotAdjustment
	if day != nil {
		_, adjustment = day.GetAdjustment(target.HappeningID, target.SlotID)
	}
	// Include the target and day revision. A stale patch for another slot,
	// an intervening cancellation, or a concurrent metadata change fails closed.
	view = slotTimingSchedule(view, h, slot, day, adjustment, entry.Reason)
	view.Revision, err = happeningEditRevision([]any{target, entry.Revision, adjustment})
	return view, err
}

func slotTimingSchedule(view SlotTimingView, h *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot,
	day *dbo4calendarius.CalendarDayDbo, adjustment *dbo4calendarius.SlotAdjustment, reason string,
) SlotTimingView {
	target := view.SlotTimingTarget
	view.Schedule = HappeningEditSchedule{
		StartDate: slot.Start.Date, StartTime: slot.Start.Time, EndDate: slot.End.Date, EndTime: slot.End.Time,
	}
	view.Reason = reason
	if view.Reason != "" {
		return view
	}
	if h.Type == dbo4calendarius.HappeningTypeSingle && slot.Repeats == dbo4calendarius.RepeatPeriodOnce && target.Date == "" {
		schedule, reason := oneOffEditSchedule(h, slot, true)
		view.Schedule, view.Reason = *schedule, reason
		return view
	}
	if h.Type != dbo4calendarius.HappeningTypeRecurring || slot.Repeats != dbo4calendarius.RepeatPeriodWeekly {
		view.Reason = "Editing this repeat pattern is unavailable here."
		return view
	}
	effective := slot
	if target.Date != "" {
		if _, ok := dbo4calendarius.WeeklyOccurrenceStart(slot, target.Date, time.UTC); !ok ||
			(slot.End.Date != "" && slot.End.Date < target.Date) {
			view.Reason = "The selected date is outside this weekly schedule."
			return view
		}
		if dbo4calendarius.OccurrenceCancelled(target.HappeningID, target.SlotID, target.Date, &h.Adjustments, day) {
			view.Reason = "Restore this occurrence before changing its time."
			return view
		}
		if adjustment != nil && adjustment.Adjustment != nil {
			effective = adjustment.Adjustment
			view.CanRestore = effective.Timing != (dbo4calendarius.Timing{})
		}
	} else {
		view.Weekdays = slot.Weekdays
	}
	switch {
	case len(h.Prices) != 0 || slot.Pricing != nil || effective.Pricing != nil:
		view.Reason = pricedTimingReason
	case hasSlotTimeZone(slot) || hasSlotTimeZone(effective):
		view.Reason = zonedTimingReason
	case slot.DurationInMinutes >= 24*60 || effective.DurationInMinutes >= 24*60:
		view.Reason = "This editor supports recurring slots shorter than 24 hours."
	case adjustment != nil && slices.ContainsFunc(adjustment.Reservations, func(reservation dbo4calendarius.SlotReservation) bool {
		return reservation.ExpiresAt == nil || reservation.ExpiresAt.After(ordinaryWriteClock())
	}):
		view.Reason = "This occurrence has reservations."
	case target.Date != "":
		view.Schedule = occurrenceSchedule(slot, target.Date, adjustment)
		if view.CanRestore {
			view.Adjustment = &SlotTimingAdjustment{
				HappeningEditSchedule: HappeningEditSchedule{
					StartDate: effective.Start.Date, StartTime: effective.Start.Time,
					EndDate: effective.End.Date, EndTime: effective.End.Time,
				},
				DurationInMinutes: effective.DurationInMinutes,
			}
		}
	default:
		if slot.DurationInMinutes > 0 {
			view.Schedule.EndTime = addClockMinutes(slot.Start.Time, slot.DurationInMinutes)
		}
	}
	return view
}

func hasSlotTimeZone(slot *dbo4calendarius.HappeningSlot) bool {
	return slot.TimeZone != "" || slot.UTCOffset != "" || slot.EndUTCOffset != ""
}

func occurrenceSchedule(slot *dbo4calendarius.HappeningSlot, date string, adjustment *dbo4calendarius.SlotAdjustment) HappeningEditSchedule {
	timing := slot.Timing
	timing.Start.Date, timing.End.Date = date, ""
	if adjustment != nil && adjustment.Adjustment != nil {
		change := adjustment.Adjustment.Timing
		timing = changedTiming(timing, change)
		if change.Start.Date != "" && occurrenceStartWithinLimit(date, slot.Start.Time, change.Start.Date, timing.Start.Time) {
			timing.Start.Date = change.Start.Date
		}
	}
	if timing.DurationInMinutes > 0 {
		timing.End.Time = addClockMinutes(timing.Start.Time, timing.DurationInMinutes)
	}
	endDate := timing.Start.Date
	if timing.End.Time < timing.Start.Time {
		endDate = addDays(endDate, 1)
	}
	return HappeningEditSchedule{StartDate: timing.Start.Date, StartTime: timing.Start.Time, EndDate: endDate, EndTime: timing.End.Time}
}

// Compare civil starts for the unzoned schedule supported by this editor.
func occurrenceStartWithinLimit(originalDate, originalTime, proposedDate, proposedTime string) bool {
	proposed, proposalErr := time.Parse(editScheduleDateTime, proposedDate+"T"+proposedTime)
	original, originalErr := time.Parse(editScheduleDateTime, originalDate+"T"+originalTime)
	return proposalErr == nil && originalErr == nil && proposed.Sub(original).Abs() <= calendariusmodels.OccurrenceRescheduleMaxShift
}

func patchBaseSlotTiming(slot dbo4calendarius.HappeningSlot, change SlotTimingChange) (dbo4calendarius.HappeningSlot, error) {
	schedule := *change.Schedule
	if slot.Repeats == dbo4calendarius.RepeatPeriodOnce {
		if change.Weekdays != nil {
			return slot, validation.NewErrBadRequestFieldValue("weekdays", "weekly schedules only")
		}
		return schedule.apply(slot)
	}
	minutes, err := slotClockDuration(schedule)
	if err != nil {
		return slot, err
	}
	if (schedule.StartDate != "" && !isAgendaDate(schedule.StartDate)) ||
		(schedule.EndDate != "" && !isAgendaDate(schedule.EndDate)) ||
		(schedule.EndDate != "" && schedule.EndDate < schedule.StartDate) {
		return slot, validation.NewErrBadRequestFieldValue("schedule", "enter valid first and last dates")
	}
	if change.Weekdays != nil {
		slot.Weekdays = change.Weekdays
	}
	if err = validateSlotWeekdays(slot.Weekdays); err != nil {
		return slot, err
	}
	slot.Start = dbo4calendarius.DateTime{Date: schedule.StartDate, Time: schedule.StartTime}
	slot.End = dbo4calendarius.DateTime{Date: schedule.EndDate, Time: schedule.EndTime}
	if slot.DurationInMinutes != 0 {
		slot.DurationInMinutes = minutes
	}
	return slot, nil
}

func validateSlotWeekdays(days []dbo4calendarius.WeekdayCode) error {
	found := make(map[dbo4calendarius.WeekdayCode]bool, len(days))
	if len(days) == 0 {
		return validation.NewErrBadRequestFieldValue("weekdays", "choose at least one weekday")
	}
	for _, day := range days {
		if !slices.Contains([]dbo4calendarius.WeekdayCode{"mo", "tu", "we", "th", "fr", "sa", "su"}, day) || found[day] {
			return validation.NewErrBadRequestFieldValue("weekdays", "choose distinct weekdays")
		}
		found[day] = true
	}
	return nil
}

func slotClockDuration(schedule HappeningEditSchedule) (int, error) {
	start, startOK := dbo4calendarius.ClockMinutes(schedule.StartTime)
	end, endOK := dbo4calendarius.ClockMinutes(schedule.EndTime)
	if !startOK || !endOK || end == start {
		return 0, validation.NewErrBadRequestFieldValue("schedule", "enter two distinct times")
	}
	return (end - start + 24*60) % (24 * 60), nil
}

func saveOccurrenceTiming(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry, before SlotTimingView, change SlotTimingChange, base *dbo4calendarius.HappeningSlot) error {
	happening, adjustment := day.Data.GetAdjustment(change.HappeningID, change.SlotID)
	if change.Restore {
		adjustment.Adjustment.Timing = dbo4calendarius.Timing{}
		slot := adjustment.Adjustment
		if slot.Pricing == nil && len(slot.Locations) == 0 && len(slot.Related) == 0 &&
			len(slot.Weekdays) == 0 && len(slot.Weeks) == 0 &&
			(slot.Repeats == "" || slot.Repeats == dbo4calendarius.RepeatPeriodOnce) {
			adjustment.Adjustment = nil
		}
		if adjustment.IsEmpty() {
			delete(happening.Slots, change.SlotID)
			if happening.IsEmpty() {
				delete(day.Data.HappeningAdjustments, change.HappeningID)
				day.Data.HappeningIDs = slices.DeleteFunc(day.Data.HappeningIDs, func(id string) bool { return id == change.HappeningID })
			}
		}
		return storeCalendarDay(ctx, tx, day)
	}
	schedule := *change.Schedule
	minutes, err := slotClockDuration(schedule)
	if err != nil {
		return err
	}
	endDate := schedule.StartDate
	if schedule.EndTime < schedule.StartTime {
		endDate = addDays(endDate, 1)
	}
	if schedule.StartDate != before.Schedule.StartDate || schedule.EndDate != endDate {
		return validation.NewErrBadRequestFieldValue("schedule", "edit the times of the selected occurrence")
	}
	if !occurrenceStartWithinLimit(change.Date, base.Start.Time, schedule.StartDate, schedule.StartTime) {
		return validation.NewErrBadRequestFieldValue("schedule", "the new start time exceeds the reschedule limit for this occurrence")
	}
	slot := dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Repeats: dbo4calendarius.RepeatPeriodOnce}}
	if adjustment != nil && adjustment.Adjustment != nil {
		slot = *adjustment.Adjustment
	}
	slot.Timing = dbo4calendarius.Timing{
		Start:             dbo4calendarius.DateTime{Date: schedule.StartDate, Time: schedule.StartTime},
		End:               dbo4calendarius.DateTime{Time: schedule.EndTime},
		DurationInMinutes: minutes,
	}
	request := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: change.SpaceID, HappeningID: change.HappeningID}.target(),
		Date:             change.Date,
		Slot:             dto4calendarius.HappeningSlotWithID{ID: change.SlotID, HappeningSlot: slot},
	}
	return saveSlotAdjustment(ctx, tx, request, day)
}

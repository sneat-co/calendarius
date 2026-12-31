package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

// SlotTimingTarget identifies a slot or the original calendar date of one weekly occurrence.
var ErrSlotMoveTimeZoneRequired = errors.New("set the Space time zone before moving an occurrence to a different date")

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
	// TimeZone is the caller's IANA zone. It is used only to move an
	// occurrence to another date in a Space without its own time zone.
	TimeZone string `json:"timeZone,omitempty"`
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
		func(ctx context.Context, tx dal.ReadTransaction, h *dbo4calendarius.HappeningDbo, space *dbo4spaceus.SpaceDbo) error {
			view, _, err := readSlotTiming(ctx, tx, target, h, space.InviteGate != "", agendaSpaceZone(space))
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
			spaceZone := agendaSpaceZone(params.Space.Data)
			before, day, err := readSlotTiming(ctx, tx, target, params.Happening.Data, params.Space.Data.InviteGate != "", spaceZone)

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
				zone := moveFallback(spaceZone)
				if zone == nil && change.Schedule != nil && change.Schedule.StartDate != target.Date {
					zone = moveFallback(change.TimeZone)
				}
				return saveOccurrenceTiming(ctx, tx, day, change, base, zone)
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

func readSlotTiming(ctx context.Context, tx dal.ReadTransaction, target SlotTimingTarget, h *dbo4calendarius.HappeningDbo, gated bool, spaceZone string) (view SlotTimingView, day dbo4calendarius.CalendarDayEntry, err error) {
	if target.Date != "" {
		day = dbo4calendarius.NewCalendarDayEntry(coretypes.SpaceID(target.SpaceID), target.Date)
		if err = tx.Get(ctx, day.Record); err != nil && !record.IsNotFound(err) {
			return
		}
	}
	view, err = slotTimingView(target, h, day.Data, gated, spaceZone)
	return
}

func slotTimingView(target SlotTimingTarget, h *dbo4calendarius.HappeningDbo, day *dbo4calendarius.CalendarDayDbo, gated bool, spaceZone string) (view SlotTimingView, err error) {
	view.SlotTimingTarget = target
	slot := h.Slots[target.SlotID]
	if slot == nil {
		return view, record.ErrRecordNotFound
	}
	zone, _ := calendariusmodels.LoadRecurringTimeZone(spaceZone)
	entry, err := happeningEditView(target.SpaceID, target.HappeningID, h, gated, zone)
	if err != nil {
		return view, err
	}
	var adjustment *dbo4calendarius.SlotAdjustment
	if day != nil {
		_, adjustment = day.GetAdjustment(target.HappeningID, target.SlotID)
	}
	// Include the target and day revision. A stale patch for another slot,
	// an intervening cancellation, or a concurrent metadata change fails closed.
	view = slotTimingSchedule(view, h, slot, day, adjustment, entry.Reason, zone)
	view.Revision, err = happeningEditRevision([]any{target, entry.Revision, adjustment, spaceZone})
	return view, err
}

func slotTimingSchedule(view SlotTimingView, h *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot,
	day *dbo4calendarius.CalendarDayDbo, adjustment *dbo4calendarius.SlotAdjustment, reason string, zone *time.Location,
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
		schedule, reason := oneOffEditSchedule(h, slot, true, zone)
		view.Schedule, view.Reason = *schedule, reason
		return view
	}
	if h.Type != dbo4calendarius.HappeningTypeRecurring || slot.Repeats != dbo4calendarius.RepeatPeriodWeekly {
		view.Reason = "Editing this repeat pattern is unavailable here."
		return view
	}
	effective := slot
	if target.Date != "" {
		_, scheduled := dbo4calendarius.WeeklyOccurrenceStart(slot, target.Date, slotTimingZone(zone))
		if !dbo4calendarius.HasMovedDestination(adjustment, target.Date) && !scheduled {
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
	_, snapshot := storedOccurrenceRange(slot, target.Date, adjustment)
	switch {
	case len(h.Prices) != 0 || slot.Pricing != nil || effective.Pricing != nil:
		view.Reason = pricedTimingReason
	case unsupportedEditorZone(slot, zone) || (unsupportedEditorZone(effective, zone) && !snapshot):
		view.Reason = zonedTimingReason
	case slot.DurationInMinutes >= 24*60 || effective.DurationInMinutes >= 24*60:
		view.Reason = "This editor supports recurring slots shorter than 24 hours."
	case adjustment != nil && slices.ContainsFunc(adjustment.Reservations, func(reservation dbo4calendarius.SlotReservation) bool {
		return reservation.ExpiresAt == nil || reservation.ExpiresAt.After(ordinaryWriteClock())
	}):
		view.Reason = "This occurrence has reservations."
	case target.Date != "":
		if snapshot {
			if _, err := calendariusmodels.LoadRecurringTimeZone(effective.TimeZone); err != nil {
				view.Reason = zonedTimingReason
				return view
			}
		}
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

// Imports store the verified Space zone. Keep it when editing local
// clocks. A different zone or an explicit offset needs its own editor.
func unsupportedEditorZone(slot *dbo4calendarius.HappeningSlot, zone *time.Location) bool {
	return slot.UTCOffset != "" || slot.EndUTCOffset != "" ||
		(slot.TimeZone != "" && (zone == nil || slot.TimeZone != zone.String() || slot.DurationInMinutes != 0))
}

func hasOccurrenceTimingSnapshot(slot *dbo4calendarius.HappeningSlot, date string) bool {
	// On the first occurrence of an older weekly series the copied
	// start date also equals date. Its "last on" is not an endpoint.
	return date != "" && slot.Start.Date != "" && slot.End.Date != "" &&
		slot.End.Date == verifiedOccurrenceEnd(slot)
}

// A legacy typed move stored a verified start date, both clocks and an
// elapsed duration, but no end date. Preserve the actual end clock across
// a transition. Do not infer the destination from a copied series date.
func storedOccurrenceRange(base *dbo4calendarius.HappeningSlot, date string, prior *dbo4calendarius.SlotAdjustment) (HappeningEditSchedule, bool) {
	if date == "" || prior == nil || prior.Adjustment == nil {
		return HappeningEditSchedule{}, false
	}
	stored := prior.Adjustment
	if stored.UTCOffset != "" || stored.EndUTCOffset != "" {
		return HappeningEditSchedule{}, false
	}
	end := stored.End.Date
	if !dbo4calendarius.HasMovedDestination(prior, date) && !hasOccurrenceTimingSnapshot(stored, date) {
		legacyMove := dbo4calendarius.EffectiveOverrideDate(base, date, prior) != date
		// An old copy on the first class can contain the final date of
		// the series. Only the verified elapsed time can recover its end.
		sameDay := stored.Start.Date == date && (end == "" || end == base.End.Date)
		if !legacyMove && !sameDay {
			return HappeningEditSchedule{}, false
		}
		// In the repeated hour an earlier (or identical) end clock can
		// still be later on the same day. Verify the elapsed duration in
		// the source zone before considering a civil overnight range.
		end = verifiedOccurrenceEnd(stored)
		if end == "" {
			if !legacyMove {
				return HappeningEditSchedule{}, false
			}
			end = stored.Start.Date
			if stored.End.Time < stored.Start.Time {
				end = addDays(end, 1)
			}
		}
	}
	return HappeningEditSchedule{StartDate: stored.Start.Date, StartTime: stored.Start.Time, EndDate: end, EndTime: stored.End.Time}, true
}

func verifiedOccurrenceEnd(slot *dbo4calendarius.HappeningSlot) string {
	zone := moveFallback(slot.TimeZone)
	if zone == nil || slot.DurationInMinutes <= 0 || slot.DurationInMinutes > 7*24*60 {
		return ""
	}
	start, _ := agendaInstant(slot.Start.Date, slot.Start.Time, "", zone)
	timing := slot.Timing
	timing.End.Date = start.Add(time.Duration(slot.DurationInMinutes) * time.Minute).In(zone).Format(time.DateOnly)
	if _, ok := timing.SnapshotEnd(start); !ok {
		return ""
	}
	return timing.End.Date
}

func occurrenceSchedule(slot *dbo4calendarius.HappeningSlot, date string, adjustment *dbo4calendarius.SlotAdjustment) HappeningEditSchedule {
	if adjustment != nil && adjustment.Adjustment != nil {
		if before, ok := storedOccurrenceRange(slot, date, adjustment); ok {
			return before
		}
	}
	timing := slot.Timing
	timing.Start.Date, timing.End.Date = dbo4calendarius.EffectiveOverrideDate(slot, date, adjustment), ""
	if adjustment != nil && adjustment.Adjustment != nil {
		change := adjustment.Adjustment.Timing
		timing = changedTiming(timing, change)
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

// A same-date edit is safely within the horizon even when an older Space has no zone.
func slotTimingZone(zone *time.Location) *time.Location {
	if zone == nil {
		return time.UTC
	}
	return zone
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
	if slot.TimeZone != "" {
		// The import supports at most 100 weekly occurrences. Bound the
		// check in memory and reject edits which would silently skip one.
		start, _ := time.Parse(time.DateOnly, slot.Start.Date)
		end, _ := time.Parse(time.DateOnly, slot.End.Date)
		zone := moveFallback(slot.TimeZone)
		if zone == nil || start.IsZero() || end.IsZero() || !end.Before(start.AddDate(0, 0, 700)) {
			return slot, validation.NewErrBadRequestFieldValue("schedule", "choose a date range of up to 100 weeks")
		}
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			date := d.Format(time.DateOnly)
			if _, scheduled := dbo4calendarius.WeeklyOccurrenceStart(&slot, date, zone); !scheduled {
				continue
			}
			one := schedule
			one.StartDate, one.EndDate = date, date
			if one.EndTime < one.StartTime {
				one.EndDate = addDays(date, 1)
			}
			if _, err := one.apply(slot); err != nil {
				return slot, err
			}
		}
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

func saveOccurrenceTiming(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry, change SlotTimingChange, base *dbo4calendarius.HappeningSlot, zone *time.Location) error {
	happening, adjustment := day.Data.GetAdjustment(change.HappeningID, change.SlotID)
	if change.Restore {
		if destination := moveDestination(adjustment, change.Date); destination != "" {
			if err := syncMovedOccurrence(ctx, tx, coretypes.SpaceID(change.SpaceID), change.HappeningID,
				change.SlotID, change.Date, destination, nil, nil, nil, false); err != nil {
				return err
			}
		}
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
	slot := dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Repeats: dbo4calendarius.RepeatPeriodOnce}}
	if adjustment != nil && adjustment.Adjustment != nil {
		slot = *adjustment.Adjustment
	}
	before, snapshot := storedOccurrenceRange(base, change.Date, adjustment)
	unchanged := snapshot && before == schedule && slot.DurationInMinutes > 0
	minutes := slot.DurationInMinutes
	if !unchanged {
		var err error
		minutes, err = slotClockDuration(schedule)
		if err != nil {
			return err
		}
		endDate := schedule.StartDate
		if schedule.EndTime < schedule.StartTime {
			endDate = addDays(endDate, 1)
		}
		if !isAgendaDate(schedule.StartDate) || schedule.EndDate != endDate {
			return validation.NewErrBadRequestFieldValue("schedule", "choose a valid date and end time for the selected occurrence")
		}
	}
	var movedEndDate, movedZone string
	if zone != nil || schedule.StartDate != change.Date || snapshot {
		if zone == nil && slot.TimeZone == "" {
			return ErrSlotMoveTimeZoneRequired
		}
		movedEndDate, movedZone = schedule.EndDate, slot.TimeZone
		// An edit chooses the first civil end. A replay retains elapsed time.
		if !unchanged {
			minutes = 0
		}
	}
	slot.Timing = dbo4calendarius.Timing{
		Start:             dbo4calendarius.DateTime{Date: schedule.StartDate, Time: schedule.StartTime},
		End:               dbo4calendarius.DateTime{Date: movedEndDate, Time: schedule.EndTime},
		TimeZone:          movedZone,
		DurationInMinutes: minutes,
	}
	if movedEndDate != "" && schedule.StartDate == change.Date {
		if err := normalizeOccurrenceTiming(base, &slot, zone, false); err != nil {
			return err
		}
	}
	request := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: change.SpaceID, HappeningID: change.HappeningID}.target(),
		Date:             change.Date,
		Slot:             dto4calendarius.HappeningSlotWithID{ID: change.SlotID, HappeningSlot: slot},
	}
	return saveSlotAdjustment(ctx, tx, request, day, base, zone)
}

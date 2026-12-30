package facade4calendarius

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

const (
	// agendaTimeLayout is RFC 3339 with +00:00 instead of Z.
	agendaTimeLayout = "2006-01-02T15:04:05-07:00"

	// An occurrence of a weekly series that lasts longer than a week would
	// overlap the next one.
	agendaMaxOccurrence = 7 * 24 * time.Hour
	// agendaMaxMinutes (about a century) keeps time.Duration from overflowing.
	agendaMaxMinutes = 100 * 366 * 24 * 60
)

// agendaReason says in the answer why an event cannot be placed.
type agendaReason string

const (
	agendaPlaced      agendaReason = ""
	agendaEmpty       agendaReason = "a part of it is empty"
	agendaNoDate      agendaReason = "it has no date"
	agendaBadStart    agendaReason = "its start is not a valid date and time"
	agendaBadEnd      agendaReason = "its end is not a valid date and time"
	agendaEndsEarly   agendaReason = "it ends before it starts"
	agendaBadLength   agendaReason = "its duration is not valid"
	agendaBadZone     agendaReason = "its time zone is not known"
	agendaBadWeekdays agendaReason = "its days of the week are not valid"
	agendaBadChange   agendaReason = "a change of one of its dates is not valid"
	agendaBadRepeats  agendaReason = "it repeats in a way that the agenda cannot show yet"
)

var agendaWeekdays = []dbo4calendarius.WeekdayCode{
	dbo4calendarius.Monday2, dbo4calendarius.Tuesday2, dbo4calendarius.Wednesday2, dbo4calendarius.Thursday2,
	dbo4calendarius.Friday2, dbo4calendarius.Saturday2, dbo4calendarius.Sunday2,
}

// agenda collects what is on from the start of the date from to the end of the
// date to in zone.
type agenda struct {
	from, to   string
	zone       *time.Location
	start, end time.Time // [start, end)
	// firstDate and lastDate are from and to with agendaMarginDays.
	firstDate, lastDate string
	// fallback is the zone of events that have none.
	fallback *time.Location

	ambiguous  map[string]string
	limited    bool
	publishing bool
	items      []agendaItem
	unreadable []dto4calendarius.AgendaUnreadable
}

type agendaItem struct {
	dto4calendarius.AgendaEvent
	at time.Time // where it stands in the order
	// localDate is the original date of an occurrence of a series.
	localDate string
}

// agendaSlot is one slot of a happening.
type agendaSlot struct {
	eventID, slotID, title string
	cancelled              bool
	zone                   *time.Location
	*dbo4calendarius.HappeningSlot
	// dates are the original dates of a weekly slot that may be on the agenda,
	// at their own time or after a move.
	dates []string
}

// addHappening places the one-off slots of a happening and returns the weekly
// ones, which need the calendar days.
func (a *agenda) addHappening(eventID string, happening *dbo4calendarius.HappeningBase) (weekly []agendaSlot) {
	if happening.Status == dbo4calendarius.HappeningStatusDeleted || happening.Status == dbo4calendarius.HappeningStatusArchived {
		return nil
	}
	if len(happening.Slots) == 0 {
		a.addUnreadable(eventID, happening.Title, "", agendaNoDate)
	}
	for slotID, slot := range happening.Slots {
		if slot == nil {
			a.addUnreadable(eventID, happening.Title, "", agendaEmpty)
			continue
		}
		if a.publishing && (slot.Start.Time == "" && (slot.End.Time != "" || slot.DurationInMinutes != 0) ||
			slot.Start.Time != "" && slot.End.Time == "" && slot.DurationInMinutes <= 0) {
			a.addUnreadable(eventID, happening.Title, "", agendaBadLength)
			continue
		}
		s := agendaSlot{
			eventID: eventID, slotID: slotID, title: happening.Title, HappeningSlot: slot,
			cancelled: happening.Status == dbo4calendarius.HappeningStatusCanceled,
		}
		reason := agendaBadRepeats
		if zone, err := dbo4calendarius.SlotLocation(slot, a.fallback); err != nil {
			reason = agendaBadZone
		} else if s.zone = zone; happening.Type == dbo4calendarius.HappeningTypeSingle && slot.Repeats == "" ||
			slot.Repeats == dbo4calendarius.RepeatPeriodOnce {
			reason = a.addOnce(s)
		} else if happening.Type == dbo4calendarius.HappeningTypeRecurring && slot.Repeats == dbo4calendarius.RepeatPeriodWeekly {
			if reason = weeklySlotProblem(slot); reason == agendaPlaced {
				s.dates = a.weeklyDates(s)
				weekly = append(weekly, s)
			}
		}
		if reason != agendaPlaced {
			a.addUnreadable(eventID, happening.Title, storedWhen(slot.Timing, slot.Weekdays), reason)
		}
	}
	return weekly
}

// addOnce places a slot that has a date of its own.
func (a *agenda) addOnce(s agendaSlot) agendaReason {
	first := s.Start.Date
	if first == "" {
		return agendaNoDate
	}
	if s.Start.Time == "" {
		last := cmp.Or(s.End.Date, first)
		switch {
		case !isAgendaDate(first):
			return agendaBadStart
		case !isAgendaDate(last):
			return agendaBadEnd
		case last < first:
			return agendaEndsEarly
		}
		a.addAllDay(s, first, last)
		return agendaPlaced
	}
	start, ok := agendaInstant(first, s.Start.Time, s.UTCOffset, s.zone)
	if !ok {
		return agendaBadStart
	}
	end, reason := agendaEnd(start, s.Timing, s.zone)
	if reason == agendaPlaced {
		a.addTimed(s, "", start, end)
	}
	return reason
}

// weeklySlotProblem finds what dbo4calendarius.RecurringCandidateDates passes
// over without an error.
func weeklySlotProblem(slot *dbo4calendarius.HappeningSlot) agendaReason {
	if _, ok := dbo4calendarius.ClockMinutes(slot.Start.Time); !ok || (slot.Start.Date != "" && !isAgendaDate(slot.Start.Date)) {
		return agendaBadStart
	}
	if slot.End.Date != "" && !isAgendaDate(slot.End.Date) {
		return agendaBadEnd
	}
	if len(slot.Weekdays) == 0 || slices.ContainsFunc(slot.Weekdays, func(code dbo4calendarius.WeekdayCode) bool {
		return !slices.Contains(agendaWeekdays, code)
	}) {
		return agendaBadWeekdays
	}
	return agendaPlaced
}

// weeklyDates returns the original dates on which a weekly slot is due, from
// the earliest that may still be on when the agenda starts, with those that
// may have been moved into it.
//
// The end date of a weekly slot is the day the app calls "Last on".
func (a *agenda) weeklyDates(s agendaSlot) []string {
	first := previousLocalDay(a.start, s.zone)
	duration := agendaMaxOccurrence
	if s.DurationInMinutes <= int(agendaMaxOccurrence/time.Minute) {
		duration = dbo4calendarius.SlotDuration(s.HappeningSlot)
	}
	if earlier := a.start.Add(-duration); earlier.Before(first) {
		first = earlier
	}
	// The only error is a bad time zone, which addHappening has refused.
	dates, _ := dbo4calendarius.RecurringCandidateDates(
		map[string]*dbo4calendarius.HappeningSlot{s.slotID: s.HappeningSlot}, first, a.end, a.fallback)
	return dates
}

// previousLocalDay includes ordinary starts that continue past midnight.
func previousLocalDay(start time.Time, zone *time.Location) time.Time {
	date := start.In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
	at, _ := agendaInstant(date, "00:00", "", zone)
	return at
}

// includeWeeklyOverrides uses already-read days to find ordinary adjustments
// with an effective time outside the base slot's civil-date window.
func (a *agenda) includeWeeklyOverrides(s *agendaSlot, days map[string]*dbo4calendarius.CalendarDayDbo) {
	for date, day := range days {
		_, adjustment := day.GetAdjustment(s.eventID, s.slotID)
		if adjustment == nil || adjustment.Adjustment == nil || dbo4calendarius.HasMovedDestination(adjustment, date) ||
			slices.Contains(s.dates, date) {
			continue
		}
		effective := dbo4calendarius.EffectiveOverrideDate(s.HappeningSlot, date, adjustment)
		if _, scheduled := dbo4calendarius.WeeklyOccurrenceStart(s.HappeningSlot, date, s.zone); !scheduled && effective == date {
			continue
		}
		start, end, reason := s.occurrence(effective, adjustment.Adjustment)
		if reason == agendaPlaced && a.timedTouches(start, end) {
			s.dates = append(s.dates, date)
		}
	}
}

// addWeekly places the occurrences of a weekly slot. An occurrence that is
// cancelled, alone or with its series, stays on the agenda as cancelled, as in
// the apps.
func (a *agenda) addWeekly(s agendaSlot, legacy *dbo4calendarius.HappeningAdjustment, days map[string]*dbo4calendarius.CalendarDayDbo) {
	legacyCancelled := dbo4calendarius.LegacyCancelledDate(legacy, s.slotID)
	for _, date := range s.dates {
		shown := s
		when := storedWhen(s.Timing, s.Weekdays)
		effective := date
		var change *dbo4calendarius.HappeningSlot
		if _, adjustment := days[date].GetAdjustment(s.eventID, s.slotID); adjustment != nil {
			if dbo4calendarius.HasMovedDestination(adjustment, date) {
				continue
			}
			effective = dbo4calendarius.EffectiveOverrideDate(s.HappeningSlot, date, adjustment)
			shown.cancelled = s.cancelled || adjustment.Cancellation != nil
			if change = adjustment.Adjustment; change != nil {
				when = date + ": " + storedWhen(change.Timing, nil)
			}
		}
		shown.cancelled = shown.cancelled || date == legacyCancelled
		start, end, reason := s.occurrence(effective, change)
		if reason != agendaBadChange && (!start.Before(a.end) || start.Before(a.start.Add(-agendaMaxOccurrence))) {
			continue // too far away, whatever its end is
		}
		if reason != agendaPlaced {
			a.addUnreadable(s.eventID, s.title, when, reason)
			continue
		}
		a.addTimed(shown, date, start, end)
	}
}

// occurrence projects the weekly slot and its same-date adjustment onto the
// effective civil date.
func (s agendaSlot) occurrence(date string, change *dbo4calendarius.HappeningSlot) (start, end time.Time, reason agendaReason) {
	timing, zone := s.Timing, s.zone
	// The stored dates are those of the series, not of this occurrence.
	timing.Start.Date, timing.End.Date, timing.EndUTCOffset = date, "", ""
	start, _ = agendaInstant(date, timing.Start.Time, "", zone)
	var recordedEnd bool
	if change != nil {
		timing = changedTiming(timing, change.Timing)
		if change.Start != (dbo4calendarius.DateTime{}) {
			var err error
			if zone, err = dbo4calendarius.SlotLocation(change, zone); err != nil {
				return start, end, agendaBadChange
			}
			if change.Start.Date != "" && !isAgendaDate(change.Start.Date) {
				return start, end, agendaBadChange
			}
			// Incoming moves are already handled by their keyed destination
			// day. A legacy source-only adjustment keeps its original date.
			var ok bool
			if start, ok = agendaInstant(date, timing.Start.Time, "", zone); !ok {
				return start, end, agendaBadChange
			}
		}
		end, recordedEnd = change.SnapshotEnd(start)
		// Older typed moves saved the duration and end clock without
		// an end date. Resolve a repeated end clock by elapsed time.
		if !recordedEnd && change.End.Date == "" && change.EndUTCOffset == "" &&
			change.Start.Date == date && change.DurationInMinutes > 0 && change.DurationInMinutes <= agendaMaxMinutes {
			candidate := start.Add(time.Duration(change.DurationInMinutes) * time.Minute)
			if candidate.In(zone).Format("15:04") == change.End.Time {
				end, recordedEnd = candidate, true
			}
		}
	}
	if !recordedEnd {
		end, reason = agendaEnd(start, timing, zone)
	}
	if reason == agendaPlaced && end.Sub(start) > agendaMaxOccurrence {
		reason = agendaBadLength
	}
	return start, end, reason
}

// changedTiming applies the change of one date to the times of a series. A
// change that moves the start and has no end keeps the length.
func changedTiming(timing, change dbo4calendarius.Timing) dbo4calendarius.Timing {
	if change.End.Time != "" || change.DurationInMinutes != 0 {
		timing.End.Time, timing.DurationInMinutes = change.End.Time, change.DurationInMinutes
	} else if change.Start.Time != "" {
		length := dbo4calendarius.SlotDuration(&dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: timing}})
		timing.End.Time, timing.DurationInMinutes = "", int(length/time.Minute)
	}
	timing.Start.Time = cmp.Or(change.Start.Time, timing.Start.Time)
	return timing
}

// agendaEnd returns the end of an event that starts at start. An end is a time
// on the clock, so a night shift from 23:00 to 07:00 ends at 07:00 also when
// the clocks change.
func agendaEnd(start time.Time, timing dbo4calendarius.Timing, zone *time.Location) (end time.Time, reason agendaReason) {
	if timing.DurationInMinutes < 0 || timing.DurationInMinutes > agendaMaxMinutes {
		return end, agendaBadLength
	}
	endDate := cmp.Or(timing.End.Date, timing.Start.Date)
	if timing.End.Time == "" {
		if timing.DurationInMinutes == 0 && endDate != timing.Start.Date {
			return end, agendaBadEnd
		}
		return start.Add(time.Duration(cmp.Or(timing.DurationInMinutes, defaultSlotDurationMinutes)) * time.Minute), agendaPlaced
	}
	endMinutes, ok := dbo4calendarius.ClockMinutes(timing.End.Time)
	if !ok {
		return end, agendaBadEnd
	}
	if startMinutes, _ := dbo4calendarius.ClockMinutes(timing.Start.Time); timing.End.Date == "" && timing.EndUTCOffset == "" && endMinutes < startMinutes {
		endDate = addDays(endDate, 1)
	}
	end, ok = agendaInstant(endDate, timing.End.Time, timing.EndUTCOffset, zone)
	if !ok {
		return end, agendaBadEnd
	}
	if end.Before(start) {
		// On the clock it may still end later: an event from 01:45 to 02:00 in
		// an hour that a clock change skips starts at 02:45.
		wallStart, _ := agendaInstant(timing.Start.Date, timing.Start.Time, "", time.UTC)
		wallEnd, _ := agendaInstant(endDate, timing.End.Time, "", time.UTC)
		if wallEnd.Before(wallStart) {
			return end, agendaEndsEarly
		}
		end = start.Add(wallEnd.Sub(wallStart))
	}
	return end, agendaPlaced
}

// agendaInstant is a local time in zone, or at utcOffset if there is one.
func agendaInstant(date, clock, utcOffset string, zone *time.Location) (time.Time, bool) {
	minutes, ok := dbo4calendarius.ClockMinutes(clock)
	if !ok || !isAgendaDate(date) {
		return time.Time{}, false
	}
	const day = 24 * 60
	date, minutes = addDays(date, minutes/day), minutes%day
	if utcOffset != "" {
		at, err := eventStartInstant(calendariusmodels.EventHappeningSpec{
			Date: date, Time: fmt.Sprintf("%02d:%02d", minutes/60, minutes%60), UTCOffset: utcOffset,
		})
		return at, err == nil
	}
	at, _ := time.Parse(time.DateOnly, date)
	return calendariusmodels.ResolveLocalTime(at.Year(), at.Month(), at.Day(), minutes/60, minutes%60, zone), true
}

// storedWhen shows the stored days, dates and times of a slot, so that a person
// can find an event that has no place on the agenda.
func storedWhen(timing dbo4calendarius.Timing, weekdays []dbo4calendarius.WeekdayCode) string {
	fields := []string{strings.Join(weekdays, ","), timing.Start.Date, timing.Start.Time}
	if timing.End != (dbo4calendarius.DateTime{}) {
		fields = append(fields, "-", timing.End.Date, timing.End.Time)
	}
	return strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " ")
}

func isAgendaDate(date string) bool {
	parsed, err := time.Parse(time.DateOnly, date)
	return err == nil && parsed.Year() >= 1
}

// mayTouch reports whether a one-off happening can be on the agenda, by its
// dates alone. It keeps old happenings that cannot be placed out of every
// agenda of the next year.
func (a *agenda) mayTouch(happening *dbo4calendarius.HappeningDbo) bool {
	dates := slices.Clone(happening.Dates)
	for _, slot := range happening.Slots {
		if slot != nil {
			dates = append(dates, slot.Start.Date, slot.End.Date)
			if slot.DurationInMinutes > 24*60 {
				return true
			}
		}
	}
	dates = slices.DeleteFunc(dates, func(date string) bool { return date == "" })
	return len(dates) == 0 || slices.Min(dates) <= a.lastDate && slices.Max(dates) >= a.firstDate
}

func (a *agenda) timedTouches(start, end time.Time) bool {
	// An event without a length is on at its start.
	return start.Before(a.end) && (!start.Before(a.start) || end.After(a.start))
}

func (a *agenda) addTimed(s agendaSlot, localDate string, start, end time.Time) {
	if !a.timedTouches(start, end) {
		return
	}
	if a.publishing && !end.After(start) {
		a.addUnreadable(s.eventID, s.title, localDate, agendaBadLength)
		return
	}
	a.add(s, localDate, start, dto4calendarius.AgendaEvent{
		Start: start.In(a.zone).Format(agendaTimeLayout),
		End:   end.In(a.zone).Format(agendaTimeLayout),
	})
}

// addAllDay places an event on its dates, which are the same in every zone.
func (a *agenda) addAllDay(s agendaSlot, first, last string) {
	if first > a.to || last < a.from {
		return
	}
	at, _ := agendaInstant(first, "00:00", "", a.zone)
	a.add(s, "", at, dto4calendarius.AgendaEvent{Start: first, End: last, AllDay: true})
}

func (a *agenda) add(s agendaSlot, localDate string, at time.Time, event dto4calendarius.AgendaEvent) {
	event.EventID, event.SlotID, event.Title = s.eventID, s.slotID, s.title
	event.Repeats = localDate != ""
	event.LocalDate = localDate
	event.Status = dto4calendarius.AgendaStatusActive
	if s.cancelled {
		event.Status = dto4calendarius.AgendaStatusCancelled
	}
	a.items = append(a.items, agendaItem{AgendaEvent: event, at: at, localDate: localDate})
}

func (a *agenda) addUnreadable(eventID, title, when string, reason agendaReason) {
	u := dto4calendarius.AgendaUnreadable{EventID: eventID, Title: title, When: when, Reason: string(reason)}
	if !slices.Contains(a.unreadable, u) {
		a.unreadable = append(a.unreadable, u)
	}
}

// sort gives every item a fixed place, whatever the order of the reads.
func (a *agenda) sort() {
	slices.SortFunc(a.items, func(x, y agendaItem) int {
		return cmp.Or(x.at.Compare(y.at), strings.Compare(x.EventID, y.EventID),
			strings.Compare(x.SlotID, y.SlotID), strings.Compare(x.localDate, y.localDate))
	})
	slices.SortFunc(a.unreadable, func(x, y dto4calendarius.AgendaUnreadable) int {
		return cmp.Or(strings.Compare(x.EventID, y.EventID), strings.Compare(x.Reason, y.Reason), strings.Compare(x.When, y.When))
	})
}

package facade4calendarius

import (
	"cmp"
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
}

func (s agendaSlot) slots() map[string]*dbo4calendarius.HappeningSlot {
	return map[string]*dbo4calendarius.HappeningSlot{s.slotID: s.HappeningSlot}
}

// expandFrom is the earliest start of an occurrence that may still be on when
// the agenda starts.
func (a *agenda) expandFrom() time.Time { return a.start.Add(-agendaMaxOccurrence) }

// addHappening places the one-off slots of a happening and returns the weekly
// ones, which need the calendar days.
func (a *agenda) addHappening(eventID string, happening *dbo4calendarius.HappeningBase) (weekly []agendaSlot) {
	if happening.Status == dbo4calendarius.HappeningStatusDeleted || happening.Status == dbo4calendarius.HappeningStatusArchived {
		return nil
	}
	if len(happening.Slots) == 0 {
		a.addUnreadable(eventID, happening.Title, agendaNoDate)
	}
	for slotID, slot := range happening.Slots {
		s := agendaSlot{
			eventID: eventID, slotID: slotID, title: happening.Title, HappeningSlot: slot,
			cancelled: happening.Status == dbo4calendarius.HappeningStatusCanceled,
		}
		reason := agendaBadRepeats
		if slot == nil {
			reason = agendaEmpty
		} else if zone, err := dbo4calendarius.SlotLocation(slot, a.fallback); err != nil {
			reason = agendaBadZone
		} else if s.zone = zone; happening.Type == dbo4calendarius.HappeningTypeSingle && slot.Repeats == "" ||
			slot.Repeats == dbo4calendarius.RepeatPeriodOnce {
			reason = a.addOnce(s)
		} else if happening.Type == dbo4calendarius.HappeningTypeRecurring && slot.Repeats == dbo4calendarius.RepeatPeriodWeekly {
			if reason = weeklySlotProblem(slot); reason == agendaPlaced {
				weekly = append(weekly, s)
			}
		}
		if reason != agendaPlaced {
			a.addUnreadable(eventID, happening.Title, reason)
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

// weeklySlotProblem finds what dbo4calendarius.ExpandRecurring passes over
// without an error.
func weeklySlotProblem(slot *dbo4calendarius.HappeningSlot) agendaReason {
	if !isAgendaClock(slot.Start.Time) || (slot.Start.Date != "" && !isAgendaDate(slot.Start.Date)) {
		return agendaBadStart
	}
	if len(slot.Weekdays) == 0 || slices.ContainsFunc(slot.Weekdays, func(code dbo4calendarius.WeekdayCode) bool {
		return !slices.Contains(agendaWeekdays, code)
	}) {
		return agendaBadWeekdays
	}
	return agendaPlaced
}

// addWeekly places the occurrences of a weekly slot. An occurrence that is
// cancelled, alone or with its series, stays on the agenda as cancelled, as in
// the apps.
func (a *agenda) addWeekly(s agendaSlot, legacy *dbo4calendarius.HappeningAdjustment, days map[string]*dbo4calendarius.CalendarDayDbo) {
	occurrences, err := dbo4calendarius.ExpandRecurring(s.eventID, s.slots(), nil, days, a.expandFrom(), a.end, a.fallback)
	if err != nil {
		a.addUnreadable(s.eventID, s.title, agendaBadChange)
		return
	}
	legacyCancelled := dbo4calendarius.LegacyCancelledDate(legacy, s.slotID)
	for _, occurrence := range occurrences {
		timing, zone := s.Timing, s.zone
		if _, change := days[occurrence.LocalDate].GetAdjustment(s.eventID, s.slotID); change != nil && change.Adjustment != nil {
			timing = changedTiming(timing, change.Adjustment.Timing)
			// ExpandRecurring has checked the zone, unless the change moves nothing.
			if changedZone, err := dbo4calendarius.SlotLocation(change.Adjustment, zone); err == nil {
				zone = changedZone
			}
		}
		// The stored dates are those of the series, not of this occurrence.
		timing.Start.Date, timing.End.Date, timing.EndUTCOffset = occurrence.Start.In(zone).Format(time.DateOnly), "", ""
		end, reason := agendaEnd(occurrence.Start, timing, zone)
		if reason == agendaPlaced && end.Sub(occurrence.Start) > agendaMaxOccurrence {
			reason = agendaBadLength
		}
		if reason != agendaPlaced {
			a.addUnreadable(s.eventID, s.title, reason)
			continue
		}
		shown := s
		shown.cancelled = s.cancelled || occurrence.Cancelled || occurrence.LocalDate == legacyCancelled
		a.addTimed(shown, occurrence.LocalDate, occurrence.Start, end)
	}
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
	if timing.End.Date == "" && timing.EndUTCOffset == "" && timing.End.Time < timing.Start.Time {
		endDate = addDays(endDate, 1)
	}
	end, ok := agendaInstant(endDate, timing.End.Time, timing.EndUTCOffset, zone)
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
	if !isAgendaDate(date) || !isAgendaClock(clock) {
		return time.Time{}, false
	}
	if utcOffset != "" {
		at, err := eventStartInstant(calendariusmodels.EventHappeningSpec{Date: date, Time: clock, UTCOffset: utcOffset})
		return at, err == nil
	}
	at, _ := time.Parse(time.DateOnly+" 15:04", date+" "+clock)
	return calendariusmodels.ResolveLocalTime(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), zone), true
}

func isAgendaDate(date string) bool {
	_, err := time.Parse(time.DateOnly, date)
	return err == nil
}

func isAgendaClock(clock string) bool {
	_, err := time.Parse("15:04", clock)
	return err == nil && len(clock) == 5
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

func (a *agenda) addTimed(s agendaSlot, localDate string, start, end time.Time) {
	// An event without a length is on at its start.
	if !start.Before(a.end) || (start.Before(a.start) && !end.After(a.start)) {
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
	event.Status = dto4calendarius.AgendaStatusActive
	if s.cancelled {
		event.Status = dto4calendarius.AgendaStatusCancelled
	}
	a.items = append(a.items, agendaItem{AgendaEvent: event, at: at, localDate: localDate})
}

func (a *agenda) addUnreadable(eventID, title string, reason agendaReason) {
	u := dto4calendarius.AgendaUnreadable{EventID: eventID, Title: title, Reason: string(reason)}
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
		return cmp.Or(strings.Compare(x.EventID, y.EventID), strings.Compare(x.Reason, y.Reason))
	})
}

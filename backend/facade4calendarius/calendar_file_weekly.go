package facade4calendarius

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
)

func (s agendaSlot) scheduled(date string) (time.Time, bool) {
	t, ok := dbo4calendarius.WeeklyOccurrenceStart(s.HappeningSlot, date, s.zone)
	return t, ok && (s.End.Date == "" || date <= s.End.Date)
}

func (s agendaSlot) exportWeekly(e icalendar.Event, date string, legacy *dbo4calendarius.HappeningAdjustment, days exportDays, now time.Time) ([]icalendar.Event, string) {
	if date != "" {
		if _, ok := s.scheduled(date); (!ok && !s.hasMove(date, days[date])) || dbo4calendarius.OccurrenceCancelled(s.eventID, s.slotID, date, legacy, days[date]) {
			return nil, invalidSelection
		}
		if !s.applyOccurrence(&e, date, days[date]) {
			return nil, invalidTiming
		}
		return []icalendar.Event{e}, ""
	}
	// A week-of-month filter has different semantics from a weekly RRULE.
	if len(s.Weeks) > 0 {
		return nil, unsupportedSeries
	}
	startDate := cmp.Or(s.Start.Date, now.In(s.zone).Format(time.DateOnly))
	for offset := 0; offset < 7; offset++ {
		d := addDays(startDate, offset)
		if _, ok := s.scheduled(d); ok {
			if !s.applyOccurrence(&e, d, nil) {
				return nil, invalidTiming
			}
			if e.Start.Format(time.DateOnly) != d || e.Start.Format("15:04") != s.Start.Time {
				return nil, unsupportedSeries
			}
			break
		}
	}
	if e.Start.IsZero() || !s.recurrenceRepresentable(e) {
		return nil, unsupportedSeries
	}
	e.Weekdays = slices.Clone(s.Weekdays)
	if s.End.Date != "" {
		last, _ := time.Parse(time.DateOnly, s.End.Date)
		e.Until = time.Date(last.Year(), last.Month(), last.Day(), 23, 59, 59, 0, s.zone)
	}
	dates := slices.Collect(maps.Keys(days))
	if d := dbo4calendarius.LegacyCancelledDate(legacy, s.slotID); d != "" {
		dates = append(dates, d)
	}
	slices.Sort(dates)
	var changes []icalendar.Event
	for _, d := range slices.Compact(dates) {
		original, ok := s.scheduled(d)
		if !ok {
			// A later edit to the series can remove the original weekday.
			// Do not silently drop a surviving moved occurrence.
			if s.hasMove(d, days[d]) && !dbo4calendarius.OccurrenceCancelled(s.eventID, s.slotID, d, legacy, days[d]) {
				return nil, unsupportedSeries
			}
			continue
		}
		if original.Before(e.Start) {
			// A series without a start date begins today. Its first effective
			// occurrence can nevertheless be a move from a previous week.
			if !dbo4calendarius.OccurrenceCancelled(s.eventID, s.slotID, d, legacy, days[d]) {
				var earlier icalendar.Event
				if !s.applyOccurrence(&earlier, d, days[d]) || earlier.Start.In(s.zone).Format(time.DateOnly) >= startDate {
					return nil, "An earlier occurrence may have moved into this schedule. Download it separately using its original date, or set a start date for the series."
				}
			}
			continue
		}
		if dbo4calendarius.OccurrenceCancelled(s.eventID, s.slotID, d, legacy, days[d]) {
			e.Excluded = append(e.Excluded, original)
			continue
		}
		_, adjust := days[d].GetAdjustment(s.eventID, s.slotID)
		if adjust == nil || adjust.Adjustment == nil {
			continue
		}
		event := icalendar.Event{UID: e.UID, Title: e.Title, RecurrenceID: original}
		if !s.applyOccurrence(&event, d, days[d]) {
			return nil, invalidTiming
		}
		changes = append(changes, event)
	}
	return append([]icalendar.Event{e}, changes...), ""
}

func (s agendaSlot) hasMove(date string, day *dbo4calendarius.CalendarDayDbo) bool {
	if day == nil {
		return false
	}
	_, adjusted := day.GetAdjustment(s.eventID, s.slotID)
	return dbo4calendarius.HasMovedDestination(adjusted, date) || dbo4calendarius.EffectiveOverrideDate(s.HappeningSlot, date, adjusted) != date
}

func (s agendaSlot) applyOccurrence(e *icalendar.Event, date string, day *dbo4calendarius.CalendarDayDbo) bool {
	var change *dbo4calendarius.HappeningSlot
	if day != nil {
		if _, adjust := day.GetAdjustment(s.eventID, s.slotID); adjust != nil {
			change = adjust.Adjustment
			date = dbo4calendarius.EffectiveOverrideDate(s.HappeningSlot, date, adjust)
			if dbo4calendarius.HasMovedDestination(adjust, date) {
				// Files use the definitive source, even outside the rolling
				// publication window. Keep the original recurrence ID.
				moved := dbo4calendarius.MovedOccurrence{
					HappeningID: s.eventID, SlotID: s.slotID, OriginalDate: date,
					Start: change.Start, End: change.End, TimeZone: change.TimeZone,
				}
				var ok bool
				e.Start, e.End, ok = moved.ResolvedTimes(day)
				return ok && e.End.After(e.Start)
			}
		}
	}
	var reason agendaReason
	e.Start, e.End, reason = s.occurrence(date, change)
	return reason == agendaPlaced && e.End.After(e.Start)
}

// RFC 5545 readers can skip nonexistent recurring wall times and use one
// duration throughout. Check the original schedule around every clock change
// against the same occurrence calculation used by the Space agenda.
func (s agendaSlot) recurrenceRepresentable(e icalendar.Event) bool {
	last := e.Start.Year() + 27
	if s.End.Date != "" {
		end, _ := time.Parse(time.DateOnly, s.End.Date)
		last = end.Year()
	}
	if last-e.Start.Year() > 100 {
		return false
	}
	for year := e.Start.Year(); year <= last; year++ {
		at := time.Date(year, 1, 1, 0, 0, 0, 0, s.zone)
		for {
			_, next := at.ZoneBounds()
			if !next.After(at) || next.Year() != year {
				break
			}
			at = next
			for offset := -1; offset <= 1; offset++ {
				d := addDays(at.Format(time.DateOnly), offset)
				original, ok := s.scheduled(d)
				if !ok || original.Before(e.Start) {
					continue
				}
				t, end, _ := s.occurrence(d, nil)
				if t.Format("15:04") != s.Start.Time || end.Sub(t) != e.End.Sub(e.Start) {
					return false
				}
			}
		}
	}
	return true
}

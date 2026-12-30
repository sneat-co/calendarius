package dbo4calendarius

import (
	"cmp"
	"fmt"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

// DefaultSlotDurationMinutes is used for a timed slot without a clock end or duration.
const DefaultSlotDurationMinutes = 60

// maxSlotMinutes (about a century) limits elapsed-duration calculations.
const maxSlotMinutes = 100 * 366 * 24 * 60

// TimedSlotEnd returns the end of an event that starts at start. An end is a time
// on the clock, so a night shift from 23:00 to 07:00 ends at 07:00 also when
// the clocks change.
func TimedSlotEnd(start time.Time, timing Timing, zone *time.Location) (end time.Time, reason string) {
	if timing.DurationInMinutes < 0 || timing.DurationInMinutes > maxSlotMinutes {
		return end, "its duration is not valid"
	}
	endDate := cmp.Or(timing.End.Date, timing.Start.Date)
	if timing.End.Time == "" {
		if timing.DurationInMinutes == 0 && endDate != timing.Start.Date {
			return end, "its end is not a valid date and time"
		}
		return start.Add(time.Duration(cmp.Or(timing.DurationInMinutes, DefaultSlotDurationMinutes)) * time.Minute), ""
	}
	endMinutes, ok := ClockMinutes(timing.End.Time)
	if !ok {
		return end, "its end is not a valid date and time"
	}
	if startMinutes, _ := ClockMinutes(timing.Start.Time); timing.End.Date == "" && timing.EndUTCOffset == "" && endMinutes < startMinutes {
		endDate = addCalendarDays(endDate, 1)
	}
	end, ok = SlotInstant(endDate, timing.End.Time, timing.EndUTCOffset, zone)
	if !ok {
		return end, "its end is not a valid date and time"
	}
	if end.Before(start) {
		// On the clock it may still end later: an event from 01:45 to 02:00 in
		// an hour that a clock change skips starts at 02:45.
		wallStart, _ := SlotInstant(timing.Start.Date, timing.Start.Time, "", time.UTC)
		wallEnd, _ := SlotInstant(endDate, timing.End.Time, "", time.UTC)
		if wallEnd.Before(wallStart) {
			return end, "it ends before it starts"
		}
		end = start.Add(wallEnd.Sub(wallStart))
	}
	return end, ""
}

// SlotInstant is a local time in zone, or at utcOffset if there is one.
func SlotInstant(date, clock, utcOffset string, zone *time.Location) (time.Time, bool) {
	minutes, ok := ClockMinutes(clock)
	at, err := time.Parse(time.DateOnly, date)
	if !ok || err != nil || at.Year() < 1 {
		return time.Time{}, false
	}
	const day = 24 * 60
	at, minutes = at.AddDate(0, 0, minutes/day), minutes%day
	if at.Year() > 9999 {
		return time.Time{}, false
	}
	if utcOffset != "" {
		local, err := time.Parse("2006-01-02T15:04Z07:00", fmt.Sprintf("%sT%02d:%02d%s", at.Format(time.DateOnly), minutes/60, minutes%60, utcOffset))
		return local, err == nil
	}
	return calendariusmodels.ResolveLocalTime(at.Year(), at.Month(), at.Day(), minutes/60, minutes%60, zone), true
}

func isCalendarDate(date string) bool {
	parsed, err := time.Parse(time.DateOnly, date)
	return err == nil && parsed.Year() >= 1
}

func addCalendarDays(date string, days int) string {
	day, _ := time.Parse(time.DateOnly, date)
	return day.AddDate(0, 0, days).Format(time.DateOnly)
}

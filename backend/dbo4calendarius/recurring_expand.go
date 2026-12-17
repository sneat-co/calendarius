package dbo4calendarius

import (
	"fmt"
	"sort"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

// ExpandedOccurrence is one weekly-slot occurrence after per-date adjustments.
// (SlotID, LocalDate) is its identity within a Happening; LocalDate is the
// ORIGINAL local date in the slot's time zone.
type ExpandedOccurrence struct {
	SlotID        string
	LocalDate     string
	OriginalStart time.Time
	Start         time.Time
	End           time.Time
	Cancelled     bool
	Rescheduled   bool
}

// SlotLocation returns the slot's own IANA zone, or fallback when the slot has
// none (legacy slots). An invalid stored zone is an error, never UTC.
func SlotLocation(slot *HappeningSlot, fallback *time.Location) (*time.Location, error) {
	if slot.TimeZone == "" {
		if fallback == nil {
			return time.UTC, nil
		}
		return fallback, nil
	}
	loc, err := calendariusmodels.LoadRecurringTimeZone(slot.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("slot time zone: %w", err)
	}
	return loc, nil
}

// SlotDuration is the slot's length: explicit duration, else End-Start (same
// day, wrapping past midnight), else zero.
func SlotDuration(slot *HappeningSlot) time.Duration {
	if slot.DurationInMinutes > 0 {
		return time.Duration(slot.DurationInMinutes) * time.Minute
	}
	sh, sm, err1 := parseHHMM(slot.Start.Time)
	eh, em, err2 := parseHHMM(slot.End.Time)
	if err1 != nil || err2 != nil {
		return 0
	}
	minutes := (eh*60 + em) - (sh*60 + sm)
	if minutes < 0 {
		minutes += 24 * 60
	}
	return time.Duration(minutes) * time.Minute
}

// WeeklyOccurrenceStart reports whether date (YYYY-MM-DD, local in loc) is an
// original occurrence of the weekly slot and returns its start instant.
func WeeklyOccurrenceStart(slot *HappeningSlot, date string, loc *time.Location) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil || slot.Repeats != RepeatPeriodWeekly || (slot.Start.Date != "" && date < slot.Start.Date) {
		return time.Time{}, false
	}
	hour, minute, err := parseHHMM(slot.Start.Time)
	if err != nil {
		return time.Time{}, false
	}
	matched := false
	for _, code := range slot.Weekdays {
		if wd, ok := weekdayCodeToGo[code]; ok && wd == day.Weekday() {
			matched = true
		}
	}
	if !matched {
		return time.Time{}, false
	}
	if len(slot.Weeks) > 0 {
		found := false
		for _, w := range slot.Weeks {
			found = found || w == weekOfMonth(day)
		}
		if !found {
			return time.Time{}, false
		}
	}
	return calendariusmodels.ResolveLocalTime(day.Year(), day.Month(), day.Day(), hour, minute, loc), true
}

// originalOccurrences walks local dates covering [from, to) in loc and
// returns (date, start) for every original occurrence starting in the range.
func originalOccurrences(slot *HappeningSlot, from, to time.Time, loc *time.Location) (dates []string, starts []time.Time) {
	y, m, d := from.In(loc).Date()
	for day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC); ; day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		if dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc); !dayStart.Before(to) {
			return
		}
		if start, ok := WeeklyOccurrenceStart(slot, date, loc); ok && !start.Before(from) && start.Before(to) {
			dates = append(dates, date)
			starts = append(starts, start)
		}
	}
}

// RecurringCandidateDates returns the sorted unique local dates whose day
// records may affect an expansion of [from, to): original occurrences up to
// OccurrenceRescheduleMaxShift outside the window (they may be moved in).
func RecurringCandidateDates(slots map[string]*HappeningSlot, from, to time.Time, fallback *time.Location) ([]string, error) {
	shift := calendariusmodels.OccurrenceRescheduleMaxShift
	set := make(map[string]bool)
	for _, slot := range slots {
		if slot == nil || slot.Repeats != RepeatPeriodWeekly {
			continue
		}
		loc, err := SlotLocation(slot, fallback)
		if err != nil {
			return nil, err
		}
		dates, _ := originalOccurrences(slot, from.Add(-shift), to.Add(shift), loc)
		for _, date := range dates {
			set[date] = true
		}
	}
	result := make([]string, 0, len(set))
	for date := range set {
		result = append(result, date)
	}
	sort.Strings(result)
	return result, nil
}

// adjustedStart returns the effective start of an occurrence given its day
// adjustment (nil = unchanged).
func adjustedStart(slot *HappeningSlot, date string, original time.Time, loc *time.Location, adjustment *HappeningSlot) (time.Time, error) {
	if adjustment == nil || (adjustment.Start.Date == "" && adjustment.Start.Time == "") {
		return original, nil
	}
	if adjustment.TimeZone != "" {
		var err error
		if loc, err = calendariusmodels.LoadRecurringTimeZone(adjustment.TimeZone); err != nil {
			return time.Time{}, fmt.Errorf("adjustment time zone: %w", err)
		}
	}
	newDate, newTime := adjustment.Start.Date, adjustment.Start.Time
	if newDate == "" {
		newDate = date
	}
	if newTime == "" {
		newTime = slot.Start.Time
	}
	day, err := time.Parse(time.DateOnly, newDate)
	if err != nil {
		return time.Time{}, fmt.Errorf("adjustment date: %w", err)
	}
	hour, minute, err := parseHHMM(newTime)
	if err != nil {
		return time.Time{}, fmt.Errorf("adjustment time: %w", err)
	}
	start := calendariusmodels.ResolveLocalTime(day.Year(), day.Month(), day.Day(), hour, minute, loc)
	if start.Sub(original).Abs() > calendariusmodels.OccurrenceRescheduleMaxShift {
		// A stored move beyond the expansion horizon (e.g. a legacy AdjustSlot
		// carrying the series start date) keeps the original date with the
		// adjusted time instead of making the occurrence vanish.
		originalDay, _ := time.Parse(time.DateOnly, date)
		start = calendariusmodels.ResolveLocalTime(originalDay.Year(), originalDay.Month(), originalDay.Day(), hour, minute, loc)
	}
	return start, nil
}

// LegacyCancelledDate is the date of slotID that the legacy happening-level
// adjustments (HappeningDbo.Adjustments) cancel, or "" when none: such an
// occurrence is left out of the expansion altogether.
func LegacyCancelledDate(legacy *HappeningAdjustment, slotID string) string {
	if legacy != nil {
		if sa := legacy.Slots[slotID]; sa != nil && sa.Cancellation != nil && sa.Adjustment != nil {
			return sa.Adjustment.Start.Date
		}
	}
	return ""
}

// OccurrenceCancelled reports whether the occurrence (slotID, date) of
// happeningID is cancelled: on its own day record (day may be nil) or,
// suppressing it, by the legacy happening-level adjustments. ExpandRecurring
// flags the first and leaves out the second.
func OccurrenceCancelled(happeningID, slotID, date string, legacy *HappeningAdjustment, day *CalendarDayDbo) bool {
	if date == LegacyCancelledDate(legacy, slotID) {
		return true
	}
	if day == nil {
		return false
	}
	_, adjustment := day.GetAdjustment(happeningID, slotID)
	return adjustment != nil && adjustment.Cancellation != nil
}

// ExpandRecurring expands the weekly slots of happeningID to the occurrences
// whose EFFECTIVE start is in [from, to), applying per-date day records
// (keyed by original local date; see RecurringCandidateDates for which dates
// to load) and the legacy happening-level adjustments (which suppress).
// Every slot uses its own IANA zone (fallback only for legacy slots).
// Results are ordered by effective start, then slot ID.
func ExpandRecurring(
	happeningID string,
	slots map[string]*HappeningSlot,
	legacy *HappeningAdjustment,
	days map[string]*CalendarDayDbo,
	from, to time.Time,
	fallback *time.Location,
) ([]ExpandedOccurrence, error) {
	if !from.Before(to) {
		return nil, nil
	}
	shift := calendariusmodels.OccurrenceRescheduleMaxShift
	var result []ExpandedOccurrence
	for slotID, slot := range slots {
		if slot == nil || slot.Repeats != RepeatPeriodWeekly {
			continue
		}
		loc, err := SlotLocation(slot, fallback)
		if err != nil {
			return nil, fmt.Errorf("slot %s: %w", slotID, err)
		}
		legacyCancelled := LegacyCancelledDate(legacy, slotID)
		dates, starts := originalOccurrences(slot, from.Add(-shift), to.Add(shift), loc)
		for i, date := range dates {
			if date == legacyCancelled {
				continue
			}
			occurrence := ExpandedOccurrence{SlotID: slotID, LocalDate: date, OriginalStart: starts[i], Start: starts[i]}
			if day := days[date]; day != nil {
				if _, adjustment := day.GetAdjustment(happeningID, slotID); adjustment != nil {
					if occurrence.Start, err = adjustedStart(slot, date, starts[i], loc, adjustment.Adjustment); err != nil {
						return nil, fmt.Errorf("slot %s on %s: %w", slotID, date, err)
					}
					occurrence.Rescheduled = !occurrence.Start.Equal(occurrence.OriginalStart)
					occurrence.Cancelled = adjustment.Cancellation != nil
				}
			}
			if occurrence.Start.Before(from) || !occurrence.Start.Before(to) {
				continue
			}
			occurrence.End = occurrence.Start.Add(SlotDuration(slot))
			result = append(result, occurrence)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Start.Equal(result[j].Start) {
			return result[i].SlotID < result[j].SlotID
		}
		return result[i].Start.Before(result[j].Start)
	})
	return result, nil
}

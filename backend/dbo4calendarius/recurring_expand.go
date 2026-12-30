package dbo4calendarius

import (
	"fmt"
	"slices"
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
	if err != nil || day.Year() < 1 || slot.Repeats != RepeatPeriodWeekly || (slot.Start.Date != "" && date < slot.Start.Date) ||
		(slot.End.Date != "" && date > slot.End.Date) {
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
	const dayMinutes = 24 * 60
	minutes := hour*60 + minute
	day = day.AddDate(0, 0, minutes/dayMinutes)
	minutes %= dayMinutes
	return calendariusmodels.ResolveLocalTime(day.Year(), day.Month(), day.Day(), minutes/60, minutes%60, loc), true
}

// ordinaryViewDates includes scheduled source dates whose expected civil
// date falls in the window, including clocks carried through a zone gap.
func ordinaryViewDates(slot *HappeningSlot, from, to time.Time, loc *time.Location) []string {
	minutes, _ := ClockMinutes(slot.Start.Time)
	carry := minutes / (24 * 60)
	var dates []string
	for _, date := range MovedViewDates(from, to, loc) {
		day, _ := time.Parse(time.DateOnly, date)
		original := day.AddDate(0, 0, -carry)
		candidate := original.Format(time.DateOnly)
		if _, scheduled := WeeklyOccurrenceStart(slot, candidate, loc); scheduled {
			dates = append(dates, candidate)
		}
		// A forward transition can carry a clock into the next date, even
		// skipping its entire nominal day, as in Apia on 2011-12-30.
		previous := original.AddDate(0, 0, -1)
		candidate = previous.Format(time.DateOnly)
		if start, scheduled := WeeklyOccurrenceStart(slot, candidate, loc); scheduled && start.In(loc).Format(time.DateOnly) == date {
			dates = append(dates, candidate)
		}
	}
	sort.Strings(dates)
	return slices.Compact(dates)
}

// AddAdjustedOccurrenceDates includes scheduled source adjustments already
// loaded by key. Their clocks can occupy a different zone or span multiple days.
func AddAdjustedOccurrenceDates(dates []string, days map[string]*CalendarDayDbo, happeningID, slotID string, slot *HappeningSlot, loc *time.Location) []string {
	for date, day := range days {
		if day == nil || slices.Contains(dates, date) {
			continue
		}
		_, adjustment := day.GetAdjustment(happeningID, slotID)
		if adjustment == nil || adjustment.Adjustment == nil || HasMovedDestination(days, adjustment, happeningID, slotID, date) {
			continue
		}
		if _, scheduled := WeeklyOccurrenceStart(slot, date, loc); scheduled {
			dates = append(dates, date)
		}
	}
	return dates
}

// RecurringCandidateDates returns the sorted unique local dates whose day
// records are needed for ordinary occurrences starting in [from, to).
func RecurringCandidateDates(slots map[string]*HappeningSlot, from, to time.Time, fallback *time.Location) ([]string, error) {
	return recurringDateKeys(slots, from, to, fallback, false)
}

// RecurringDisplayDates includes the destination dates as well as ordinary
// occurrence keys. Days are deduplicated across slots and zones.
func RecurringDisplayDates(slots map[string]*HappeningSlot, from, to time.Time, fallback *time.Location) ([]string, error) {
	return recurringDateKeys(slots, from, to, fallback, true)
}

func recurringDateKeys(slots map[string]*HappeningSlot, from, to time.Time, fallback *time.Location, includeDestination bool) ([]string, error) {
	set := make(map[string]bool)
	haveWeekly := false
	for _, slot := range slots {
		if slot == nil || slot.Repeats != RepeatPeriodWeekly {
			continue
		}
		loc, err := SlotLocation(slot, fallback)
		if err != nil {
			return nil, err
		}
		haveWeekly = true
		for _, date := range ordinaryViewDates(slot, from, to, loc) {
			set[date] = true
		}
	}
	if includeDestination && haveWeekly {
		for _, date := range PossibleMovedDates(from, to) {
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

// LegacyAdjustmentKeepsSourceDate applies the historical display fallback only
// to incomplete timing. Every projection writer freezes the zone and end date
// on the source. Complete timing alone never proves that a projection exists.
func LegacyAdjustmentKeepsSourceDate(adjustment *HappeningSlot, date string, original, effective time.Time) bool {
	return adjustment.Start.Date != "" && adjustment.Start.Date != date &&
		(adjustment.TimeZone == "" || adjustment.End.Date == "") && effective.Sub(original).Abs() > 31*24*time.Hour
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
	start, ok := occurrenceLocalTime(DateTime{Date: newDate, Time: newTime}, loc)
	if !ok {
		return time.Time{}, fmt.Errorf("invalid adjustment time %q on %s", newTime, newDate)
	}
	if LegacyAdjustmentKeepsSourceDate(adjustment, date, original, start) {
		start, _ = occurrenceLocalTime(DateTime{Date: date, Time: newTime}, loc)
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
	var result []ExpandedOccurrence
	zones := make(map[string]*time.Location, len(slots))
	for slotID, slot := range slots {
		if slot == nil || slot.Repeats != RepeatPeriodWeekly {
			continue
		}
		loc, err := SlotLocation(slot, fallback)
		if err != nil {
			return nil, fmt.Errorf("slot %s: %w", slotID, err)
		}
		zones[slotID] = loc
		legacyCancelled := LegacyCancelledDate(legacy, slotID)
		// A same-day adjustment can move an original clock into a partial
		// day window. Filter the effective time only after reading that day.
		dates := AddAdjustedOccurrenceDates(ordinaryViewDates(slot, from, to, loc), days, happeningID, slotID, slot, loc)
		for _, date := range dates {
			original, scheduled := WeeklyOccurrenceStart(slot, date, loc)
			if !scheduled || date == legacyCancelled {
				continue
			}
			occurrence := ExpandedOccurrence{SlotID: slotID, LocalDate: date, OriginalStart: original, Start: original}
			if day := days[date]; day != nil {
				if _, adjustment := day.GetAdjustment(happeningID, slotID); adjustment != nil {
					if HasMovedDestination(days, adjustment, happeningID, slotID, date) {
						continue
					}
					if occurrence.Start, err = adjustedStart(slot, date, original, loc, adjustment.Adjustment); err != nil {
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
	for date, day := range days {
		if day == nil {
			continue
		}
		for _, moved := range day.MovedHere {
			loc := zones[moved.SlotID]
			if moved.HappeningID != happeningID || moved.Start.Date != date || loc == nil {
				continue
			}
			start, end, ok := moved.ResolvedTimes(days[moved.OriginalDate])
			if !ok || start.Before(from) || !start.Before(to) {
				continue
			}
			original, _ := occurrenceLocalTime(DateTime{Date: moved.OriginalDate, Time: slots[moved.SlotID].Start.Time}, loc)
			result = append(result, ExpandedOccurrence{
				SlotID: moved.SlotID, LocalDate: moved.OriginalDate, OriginalStart: original,
				Start: start, End: end, Rescheduled: true, Cancelled: moved.Canceled,
			})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Start.Equal(result[j].Start) {
			if result[i].SlotID == result[j].SlotID {
				return result[i].LocalDate < result[j].LocalDate
			}
			return result[i].SlotID < result[j].SlotID
		}
		return result[i].Start.Before(result[j].Start)
	})
	return result, nil
}

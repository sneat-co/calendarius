package dbo4calendarius

import (
	"fmt"
	"sort"
	"time"

	"github.com/sneat-co/sneat-go-core/validate"
)

// OccurrenceInfo describes a single materialised occurrence of a recurring slot.
type OccurrenceInfo struct {
	// SlotID is the key that identifies the slot in HappeningBase.Slots.
	SlotID string
	// Start is the wall-clock start instant in the supplied location.
	// For DST gap instants (e.g. a slot at 01:30 on a spring-forward night),
	// Go's time.Date normalises the instant to the next valid clock reading —
	// the returned Start reflects that resolved instant.
	Start time.Time
	// End is the wall-clock end instant (may be zero if no end time is stored).
	End time.Time
}

// weekdayCodeToGo maps the 2-char WeekdayCode values used in HappeningSlotTiming
// to the stdlib time.Weekday constants.
var weekdayCodeToGo = map[WeekdayCode]time.Weekday{
	Monday2:    time.Monday,
	Tuesday2:   time.Tuesday,
	Wednesday2: time.Wednesday,
	Thursday2:  time.Thursday,
	Friday2:    time.Friday,
	Saturday2:  time.Saturday,
	Sunday2:    time.Sunday,
}

// parseHHMM parses a "HH:MM" time string into (hour, minute).
// Returns an error if the format is wrong.
func parseHHMM(s string) (hour, minute int, err error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, fmt.Errorf("invalid time %q: expected HH:MM", s)
	}
	_, err = fmt.Sscanf(s, "%02d:%02d", &hour, &minute)
	return
}

// weekOfMonth returns which occurrence of the given weekday falls within its
// month for the supplied date, counting from 1.  For example, the first
// Monday of the month is week 1; the second is week 2, etc.
func weekOfMonth(t time.Time) int {
	// day-of-month (1-based); first 7 days → week 1, next 7 → week 2, etc.
	return (t.Day()-1)/7 + 1
}

// slotStart returns the wall-clock start instant for a slot on the given
// calendar day (year/month/day) in the specified location.  It returns a zero
// Time if the slot has no start time.
func slotStart(slot *HappeningSlot, y int, m time.Month, d int, loc *time.Location) time.Time {
	if slot.Start.Time == "" {
		return time.Time{}
	}
	h, min, err := parseHHMM(slot.Start.Time)
	if err != nil {
		return time.Time{}
	}
	// time.Date normalises DST gap instants automatically (Go zone lookup
	// behaviour): a 01:30 slot on a spring-forward night yields the next valid
	// clock reading, which is what the spec requires.
	return time.Date(y, m, d, h, min, 0, 0, loc)
}

// ClockMinutes reads a stored time in minutes after midnight. It takes what
// create_happening takes: the app used to add a duration to a start without a
// carry, so 18:60 is stored for 19:00, and 24:00 or 25:30 for a time on the
// next day.
func ClockMinutes(clock string) (minutes int, ok bool) {
	if validate.IsValidateTime(clock) != nil {
		return 0, false
	}
	digit := func(i int) int { return int(clock[i] - '0') }
	return (digit(0)*10+digit(1))*60 + digit(3)*10 + digit(4), true
}

// slotEnd returns the wall-clock end instant for a slot that starts on the
// given day. An end at or before the start is on the next day: a weekly slot
// stores only times, so 23:00 for an hour ends at 00:00.
// Returns a zero Time if the slot has no end time.
func slotEnd(slot *HappeningSlot, y int, m time.Month, d int, loc *time.Location) time.Time {
	endMinutes, ok := ClockMinutes(slot.End.Time)
	if !ok {
		return time.Time{}
	}
	startMinutes, hasStart := ClockMinutes(slot.Start.Time)
	if hasStart && endMinutes <= startMinutes {
		endMinutes += 24 * 60
	}
	end := time.Date(y, m, d, endMinutes/60, endMinutes%60, 0, 0, loc)
	if start := slotStart(slot, y, m, d, loc); hasStart && !end.After(start) {
		// Both are in or beside the hour that a clock change skips.
		return start.Add(time.Duration(endMinutes-startMinutes) * time.Minute)
	}
	return end
}

// Occurrences computes the occurrence dates of all recurring slots within the
// half-open window [from, to) using wall-clock times in the given IANA
// location.
//
// Only RepeatPeriodWeekly slots are currently expanded; other repeat periods
// produce no occurrences (they require additional date context not available
// in the slot alone — deferred to a future release).
//
// Wall-clock semantics: a Thursday 18:00 slot fires at 18:00 local time every
// week, both before and after a DST change.  Go's time.Date normalises instants
// that fall in a DST gap (e.g. 01:30 on a spring-forward night) to the next
// valid clock reading.
//
// Per-slot cancellations recorded in adj.Slots[slotID].Cancellation suppress
// occurrences whose Start falls on the cancelled date.  adj may be nil (no
// adjustments).
//
// Compatibility boundary: adj must be the happening-level (legacy)
// adjustments, HappeningDbo.Adjustments, whose cancelled slot adjustment
// carries its date in Adjustment.Start.Date. Day-level adjustments (a
// calendar day record's HappeningAdjustments) are NOT supported here and can
// produce wrong suppression: a single-date cancel stores no date, so it
// suppresses nothing, while a cancelled date that also carries a moved slot
// suppresses the moved-to date (Adjustment.Start.Date) instead of the
// cancelled one. For day-level cancellations and time changes use
// ExpandRecurring, which reads the day records by date.
//
// loc must not be nil; pass time.UTC when no timezone is known.
func Occurrences(
	slots map[string]*HappeningSlot,
	adj *HappeningAdjustment,
	from, to time.Time,
	loc *time.Location,
) []OccurrenceInfo {
	if len(slots) == 0 || !from.Before(to) {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}

	var results []OccurrenceInfo

	for slotID, slot := range slots {
		if slot == nil {
			continue
		}
		if slot.Repeats != RepeatPeriodWeekly {
			// Monthly, yearly, once, daily – deferred; see function doc.
			continue
		}
		if len(slot.Weekdays) == 0 {
			continue
		}

		// Build a set of Go weekdays for fast lookup.
		wdSet := make(map[time.Weekday]bool, len(slot.Weekdays))
		for _, code := range slot.Weekdays {
			if wd, ok := weekdayCodeToGo[code]; ok {
				wdSet[wd] = true
			}
		}

		// Build a set of cancelled dates (date string "YYYY-MM-DD") for this slot.
		cancelledDates := make(map[string]bool)
		if adj != nil {
			if sa, ok := adj.Slots[slotID]; ok && sa.Cancellation != nil {
				// SlotAdjustment carries the occurrence date in the adjustment's
				// HappeningSlot.Start.Date field when it represents a single-date
				// cancellation.  The HappeningAdjustment.Slots map key is the
				// slot ID, not the date — for date-keyed cancellations the
				// canonical approach would be a sub-map; at the current DBO
				// shape there is at most one cancellation per slot ID in the
				// Slots map.  We mark the date if present.
				if sa.Adjustment != nil && sa.Adjustment.Start.Date != "" {
					cancelledDates[sa.Adjustment.Start.Date] = true
				}
			}
		}

		// Walk every day in [from, to) in the target location. A recurring
		// slot's optional start date is its lower bound; this is required for
		// stable scheduled-order assignment anchored to a first occurrence.
		// We step by wall-clock days to honour DST (a wall-clock day in a
		// DST-shifting zone is 23h or 25h long).
		fromLocal := from.In(loc)
		toLocal := to.In(loc)

		// Start at midnight of the from-day.
		y, m, d := fromLocal.Date()
		cursor := time.Date(y, m, d, 0, 0, 0, 0, loc)
		if slot.Start.Date != "" {
			if anchor, err := time.ParseInLocation(time.DateOnly, slot.Start.Date, loc); err == nil && cursor.Before(anchor) {
				cursor = anchor
			}
		}

		for cursor.Before(toLocal) {
			cw := cursor.Weekday()
			if wdSet[cw] {
				// Check Weeks-of-month filter (empty = all weeks).
				include := true
				if len(slot.Weeks) > 0 {
					wom := weekOfMonth(cursor)
					found := false
					for _, w := range slot.Weeks {
						if w == wom {
							found = true
							break
						}
					}
					include = found
				}

				if include {
					cy, cm, cd := cursor.Date()
					start := slotStart(slot, cy, cm, cd, loc)

					// Only emit occurrences whose start falls within [from, to).
					if !start.IsZero() && !start.Before(from) && start.Before(to) {
						dateStr := cursor.Format("2006-01-02")
						if !cancelledDates[dateStr] {
							end := slotEnd(slot, cy, cm, cd, loc)
							results = append(results, OccurrenceInfo{
								SlotID: slotID,
								Start:  start,
								End:    end,
							})
						}
					}
				}
			}
			// Advance by one wall-clock day.
			cursor = cursor.AddDate(0, 0, 1)
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Start.Equal(results[j].Start) {
			return results[i].SlotID < results[j].SlotID
		}
		return results[i].Start.Before(results[j].Start)
	})
	return results
}

package dbo4calendarius

import (
	"slices"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

// MovedOccurrence is the display copy on the destination day. The adjustment
// and its reservations still belong to (HappeningID, SlotID, OriginalDate).
type MovedOccurrence struct {
	HappeningID  string   `json:"happeningID" firestore:"happeningID"`
	SlotID       string   `json:"slotID" firestore:"slotID"`
	OriginalDate string   `json:"originalDate" firestore:"originalDate"`
	Start        DateTime `json:"start" firestore:"start"`
	End          DateTime `json:"end" firestore:"end"`
	TimeZone     string   `json:"timeZone" firestore:"timeZone"`
	Canceled     bool     `json:"canceled,omitempty" firestore:"canceled,omitempty"`
}

func (m MovedOccurrence) Matches(happeningID, slotID, originalDate string) bool {
	return m.HappeningID == happeningID && m.SlotID == slotID && m.OriginalDate == originalDate
}

// Times reports the start, earliest viable end, and another viable end when
// the stored clock occurs twice. An ambiguous end requires source duration.
func (m MovedOccurrence) Times() (start, end, alternate time.Time, ok bool) {
	zone, err := calendariusmodels.LoadRecurringTimeZone(m.TimeZone)
	if err != nil {
		return start, end, alternate, false
	}
	start, ok = occurrenceLocalTime(m.Start, zone)
	if !ok {
		return start, end, alternate, false
	}
	end, ok = occurrenceLocalTime(m.End, zone)
	if !ok {
		return start, end, alternate, false
	}
	_, earlyOffset := end.Add(-36 * time.Hour).Zone()
	_, lateOffset := end.Add(36 * time.Hour).Zone()
	if earlyOffset > lateOffset {
		later := end.Add(time.Duration(earlyOffset-lateOffset) * time.Second)
		if later.Format(editLocalClock) == m.End.Date+"T"+m.End.Time && !later.Before(start) {
			if end.Before(start) {
				end = later
			} else {
				alternate = later
			}
		}
	}
	return start, end, alternate, !end.Before(start)
}

const editLocalClock = "2006-01-02T15:04"

// ResolvedTimes uses the original adjustment only to disambiguate a fold. A
// missing or stale source cannot silently shorten the moved occurrence.
func (m MovedOccurrence) ResolvedTimes(source *CalendarDayDbo) (start, end time.Time, ok bool) {
	start, end, alternate, ok := m.Times()
	if !ok || alternate.IsZero() {
		return start, end, ok
	}
	if source == nil {
		return start, end, false
	}
	_, adjustment := source.GetAdjustment(m.HappeningID, m.SlotID)
	if adjustment == nil || adjustment.Adjustment == nil {
		return start, end, false
	}
	slot := adjustment.Adjustment
	if slot.Start != m.Start || slot.End != m.End || slot.TimeZone != m.TimeZone {
		return start, end, false
	}
	recorded := start.Add(time.Duration(slot.DurationInMinutes) * time.Minute)
	return start, recorded, recorded.Equal(end) || recorded.Equal(alternate)
}

func occurrenceLocalTime(value DateTime, zone *time.Location) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, value.Date)
	hour, minute, clockErr := parseHHMM(value.Time)
	if err != nil || day.Year() < 1 || clockErr != nil {
		return time.Time{}, false
	}
	return calendariusmodels.ResolveLocalTime(day.Year(), day.Month(), day.Day(), hour, minute, zone), true
}

// MovedFrom reports an adjustment whose stored start is on a different day.
func MovedFrom(adjustment *SlotAdjustment, date string) bool {
	return adjustment != nil && adjustment.Adjustment != nil &&
		adjustment.Adjustment.Start.Date != "" && adjustment.Adjustment.Start.Date != date
}

// HasMovedDestination distinguishes a normalized move from an older source-only
// adjustment, which may contain a copied series date. It keeps older
// incomplete timing visible on the original day.
func HasMovedDestination(adjustment *SlotAdjustment, date string) bool {
	if !MovedFrom(adjustment, date) {
		return false
	}
	s := adjustment.Adjustment
	// A copied weekly slot can have both a start date and a Last on
	// date. Only a normalized endpoint agrees with elapsed duration.
	zone, err := calendariusmodels.LoadRecurringTimeZone(s.TimeZone)
	if err != nil || s.End.Date == "" {
		return false
	}
	start, ok := occurrenceLocalTime(s.Start, zone)
	_, exact := s.SnapshotEnd(start)
	return ok && exact
}

// EffectiveOverrideDate preserves a move saved by the old typed writer.
// It copied a weekly slot, stored the zone and actual end clock without a
// series end date, and recorded a mutation request on the original day.
// A legacy form that merely copied the weekly dates lacks that evidence.
func EffectiveOverrideDate(base *HappeningSlot, date string, a *SlotAdjustment) string {
	if MovedFrom(a, date) && len(a.RequestIDs) > 0 {
		s := a.Adjustment
		if s.Start.Date != base.Start.Date && s.Repeats == RepeatPeriodWeekly && s.TimeZone != "" && s.Start.Time != "" && s.End.Date == "" && s.End.Time != "" {
			return s.Start.Date
		}
	}
	return date
}

// MovedViewDates lists the destination dates whose local day overlaps the
// requested instant interval. It does not depend on recurrence weekdays.
func MovedViewDates(from, to time.Time, loc *time.Location) []string {
	seen := make(map[string]struct{})
	// Local civil dates are monotone between zone transitions, but can roll
	// backward across midnight at a transition. Visit each constant-offset
	// segment so a short range spanning such a fold does not miss a date.
	for start := from.In(loc); start.Before(to); {
		last := to
		_, transition := start.ZoneBounds()
		if transition.After(start) && transition.Before(to) {
			last = transition
		}
		y, m, d := start.Date()
		firstDay := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		y, m, d = last.Add(-time.Nanosecond).In(loc).Date()
		lastDay := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		for day := firstDay; !day.After(lastDay) && day.Year() <= 9999; day = day.AddDate(0, 0, 1) {
			if day.Year() >= 1 {
				seen[day.Format(time.DateOnly)] = struct{}{}
			}
		}
		start = last.In(loc)
	}
	dates := make([]string, 0, len(seen))
	for date := range seen {
		dates = append(dates, date)
	}
	slices.Sort(dates)
	return dates
}

// PossibleMovedDates is the civil-date envelope for an interval whose rows
// can have a previously frozen IANA zone. Current slot zones cannot narrow
// it: a legacy override or a later series edit can change the zone.
func PossibleMovedDates(from, to time.Time) []string {
	if !from.Before(to) {
		return nil
	}
	// The modern range includes UTC-12 through UTC+14. Older local-mean
	// time offsets can lie outside that range; use a one-day envelope there.
	west, east := 12*time.Hour, 14*time.Hour
	if from.UTC().Year() < 1970 {
		west, east = 24*time.Hour, 24*time.Hour
	}
	return MovedViewDates(from.Add(-west), to.Add(east), time.UTC)
}

func validMovedOriginal(original, destination string) bool {
	date, err := time.Parse(time.DateOnly, original)
	return err == nil && date.Year() >= 1 && original != destination
}

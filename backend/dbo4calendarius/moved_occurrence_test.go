package dbo4calendarius

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func validMovedFixture() MovedOccurrence {
	return MovedOccurrence{
		HappeningID: "h", SlotID: "s", OriginalDate: "2027-01-03",
		Start: DateTime{Date: "2027-02-03", Time: "23:00"},
		End:   DateTime{Date: "2027-02-04", Time: "01:00"}, TimeZone: "Europe/Dublin",
	}
}

func TestMovedOnlyDayValidatesDistinctOriginalsAndExactWireFields(t *testing.T) {
	m := validMovedFixture()
	require.True(t, m.Matches("h", "s", "2027-01-03"))
	require.False(t, m.Matches("h", "s", "2027-01-10"))
	day := CalendarDayDbo{MovedHere: []MovedOccurrence{m}}
	require.NoError(t, day.Validate())
	payload, err := json.Marshal(day)
	require.NoError(t, err)
	require.JSONEq(t, `{"movedHere":[{"happeningID":"h","slotID":"s","originalDate":"2027-01-03","start":{"date":"2027-02-03","time":"23:00"},"end":{"date":"2027-02-04","time":"01:00"},"timeZone":"Europe/Dublin"}]}`, string(payload))

	day.MovedHere = append(day.MovedHere, m)
	require.ErrorContains(t, day.Validate(), "duplicate original occurrence")
	day.MovedHere[1].OriginalDate = "2027-01-10"
	day.MovedHere[1].Canceled = true
	require.NoError(t, day.Validate())
	payload, err = json.Marshal(day.MovedHere[1])
	require.NoError(t, err)
	require.Contains(t, string(payload), `"canceled":true`)
	day.MovedHere[1].OriginalDate = "not-a-date"
	require.ErrorContains(t, day.Validate(), "invalid moved occurrence")
}

func TestMovedOccurrenceTimeValidation(t *testing.T) {
	for name, modify := range map[string]func(*MovedOccurrence){
		"time zone":   func(m *MovedOccurrence) { m.TimeZone = "Mars/Olympus" },
		"start clock": func(m *MovedOccurrence) { m.Start.Time = "bad" },
		"end date":    func(m *MovedOccurrence) { m.End.Date = "bad" },
		"end earlier": func(m *MovedOccurrence) { m.End.Date = "2027-01-02" },
	} {
		t.Run(name, func(t *testing.T) {
			m := validMovedFixture()
			modify(&m)
			_, _, _, ok := m.Times()
			require.False(t, ok)
		})
	}
}

func TestMovedViewDatesUseRequestedCivilDays(t *testing.T) {
	from := time.Date(2027, 7, 4, 23, 45, 0, 0, time.UTC)
	to := from.Add(30 * time.Minute)
	require.Equal(t, []string{"2027-07-04", "2027-07-05"}, MovedViewDates(from, to, time.UTC))
	require.Equal(t, []string{"2027-07-05"}, MovedViewDates(from, to, mustLoadLoc(t, "Europe/Dublin")))
	require.Empty(t, MovedViewDates(from, from, time.UTC))
	begin := time.Date(0, 12, 31, 23, 59, 0, 0, time.UTC)
	require.Equal(t, []string{"0001-01-01"}, MovedViewDates(begin, begin.Add(2*time.Minute), time.UTC))
}

func TestExpandRecurringUsesIncomingIdentityEvenWhenOriginalWeekdayRemoved(t *testing.T) {
	m := validMovedFixture()
	m.Canceled = true
	slots := map[string]*HappeningSlot{
		"s": weeklySlot("23:00", "01:00", Wednesday2),
	}
	at, _, _, _ := m.Times()
	other := m
	other.OriginalDate = "2027-01-10"
	inactive := m
	inactive.SlotID = "deleted"
	badZone := m
	badZone.TimeZone = "Mars/Olympus"
	outside := m
	outside.Start.Time = "18:00"
	days := map[string]*CalendarDayDbo{
		"2027-02-03": {MovedHere: []MovedOccurrence{m, other, inactive, badZone, outside}},
		"2027-02-04": {MovedHere: []MovedOccurrence{m}}, // wrong day
	}
	items, err := ExpandRecurring("h", slots, nil, days, at, at.Add(time.Minute), time.UTC)
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Equal(t, m.OriginalDate, items[0].LocalDate)
	require.Equal(t, other.OriginalDate, items[1].LocalDate)
	require.Equal(t, m.Start.Date, items[2].LocalDate)
	require.True(t, items[0].Cancelled)
	require.False(t, items[2].Rescheduled)

	// A full source record suppresses just the moved original.
	days = map[string]*CalendarDayDbo{
		"2027-02-03": {
			HappeningAdjustments: map[string]*HappeningAdjustment{"h": {Slots: map[string]*SlotAdjustment{"s": {
				Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{
					Timing: Timing{Start: m.End, End: m.End, TimeZone: m.TimeZone},
				}},
			}}}},
		},
	}
	items, err = ExpandRecurring("h", slots, nil, days, at, at.Add(time.Minute), time.UTC)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestMovedOccurrenceResolvesFoldOnlyWithMatchingSource(t *testing.T) {
	m := MovedOccurrence{
		HappeningID: "h", SlotID: "s", OriginalDate: "2026-10-18", TimeZone: "Europe/Dublin",
		Start: DateTime{Date: "2026-10-25", Time: "01:30"},
		End:   DateTime{Date: "2026-10-25", Time: "01:30"},
	}
	_, _, ok := m.ResolvedTimes(nil)
	require.False(t, ok)
	source := &CalendarDayDbo{}
	_, _, ok = m.ResolvedTimes(source)
	require.False(t, ok)
	slot := &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{
		Timing: Timing{Start: m.Start, End: m.End, TimeZone: "UTC", DurationInMinutes: 60},
	}}
	source.HappeningAdjustments = map[string]*HappeningAdjustment{"h": {Slots: map[string]*SlotAdjustment{"s": {
		Adjustment: slot,
	}}}}
	_, _, ok = m.ResolvedTimes(source)
	require.False(t, ok)
	slot.TimeZone = m.TimeZone
	start, end, ok := m.ResolvedTimes(source)
	require.True(t, ok)
	require.Equal(t, time.Hour, end.Sub(start))

	// Only the second possible end follows this start.
	m.Start.Time, m.End.Time = "01:45", "01:15"
	start, end, ok = m.ResolvedTimes(nil)
	require.True(t, ok)
	require.Equal(t, 30*time.Minute, end.Sub(start))
}

func TestRecurringDisplayDatesIncludeOffWeekdayAndRejectInvalidSlotZone(t *testing.T) {
	from := time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC) // Wednesday
	slot := weeklySlot("12:00", "13:00", Sunday2)
	slots := map[string]*HappeningSlot{"s": slot}
	dates, err := RecurringDisplayDates(slots, from, from.AddDate(0, 0, 1), time.UTC)
	require.NoError(t, err)
	require.Equal(t, []string{"2027-02-02", "2027-02-03", "2027-02-04"}, dates)
	slot.TimeZone = "Mars/Olympus"
	_, err = RecurringDisplayDates(slots, from, from.AddDate(0, 0, 1), time.UTC)
	require.Error(t, err)
}

func TestLegacySourceOnlyDateChangeKeepsBaseClock(t *testing.T) {
	from := time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	slot := weeklySlot("12:00", "13:00", Wednesday2)
	days := map[string]*CalendarDayDbo{"2027-02-03": {
		HappeningAdjustments: map[string]*HappeningAdjustment{"h": {Slots: map[string]*SlotAdjustment{"s": {
			Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{
				Timing: Timing{Start: DateTime{Date: "2027-03-10"}},
			}},
		}}}},
	}}
	items, err := ExpandRecurring("h", map[string]*HappeningSlot{"s": slot}, nil, days, from, from.AddDate(0, 0, 1), time.UTC)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "2027-02-03T12:00:00Z", items[0].Start.Format(time.RFC3339))
	items, err = ExpandRecurring("h", map[string]*HappeningSlot{"s": slot}, nil, days, from, from.Add(time.Hour), time.UTC)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestMovedDateBoundsCoverCivilMidnightRollback(t *testing.T) {
	from := time.Date(2009, 11, 1, 2, 29, 0, 0, time.UTC)
	to := from.Add(3 * time.Minute)
	zone := mustLoadLoc(t, "America/St_Johns")
	require.Equal(t, "2009-10-31", from.In(zone).Format(time.DateOnly))
	require.Equal(t, "2009-10-31", to.In(zone).Format(time.DateOnly))
	want := []string{"2009-10-31", "2009-11-01"}
	require.Equal(t, want, MovedViewDates(from, to, zone))
	require.Equal(t, want, PossibleMovedDates(from, to))
	require.Empty(t, PossibleMovedDates(to, from))

	historical := time.Date(1900, 7, 1, 0, 0, 0, 0, time.UTC)
	require.Equal(t, []string{"1900-06-30", "1900-07-01", "1900-07-02"}, PossibleMovedDates(historical, historical.Add(time.Minute)))
}

func TestOrdinaryAdjustmentUsesItsEndAndFallsBackToBaseStart(t *testing.T) {
	from := time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	slot := weeklySlot("12:00", "13:30", Wednesday2)
	days := map[string]*CalendarDayDbo{"2027-02-03": {
		HappeningAdjustments: map[string]*HappeningAdjustment{"h": {Slots: map[string]*SlotAdjustment{"s": {
			Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{
				Timing: Timing{End: DateTime{Time: "13:00"}},
			}},
		}}}},
	}}
	items, err := ExpandRecurring("h", map[string]*HappeningSlot{"s": slot}, nil, days, from, from.AddDate(0, 0, 1), time.UTC)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "2027-02-03T13:00:00Z", items[0].End.Format(time.RFC3339))
}

func TestTimingSnapshotEndUsesExactElapsedFoldAndRejectsLegacyMismatches(t *testing.T) {
	zone := mustLoadLoc(t, "Europe/Dublin")
	start := time.Date(2026, time.October, 25, 0, 30, 0, 0, time.UTC).In(zone)
	snapshot := Timing{
		Start:             DateTime{Date: "2026-10-25", Time: "01:30"},
		End:               DateTime{Date: "2026-10-25", Time: "01:30"},
		DurationInMinutes: 60, TimeZone: zone.String(),
	}
	end, ok := snapshot.SnapshotEnd(start)
	require.True(t, ok)
	require.Equal(t, time.Hour, end.Sub(start))
	slot := weeklySlot("12:00", "13:30", Sunday2)
	const date = "2026-10-25"
	days := map[string]*CalendarDayDbo{date: {
		HappeningAdjustments: map[string]*HappeningAdjustment{"h": {Slots: map[string]*SlotAdjustment{"s": {
			Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: snapshot}},
		}}}},
	}}
	items, err := ExpandRecurring("h", map[string]*HappeningSlot{"s": slot}, nil, days, start, start.Add(time.Minute), time.UTC)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, end.UTC(), items[0].End.UTC())

	for label, edit := range map[string]func(*Timing){
		"different end clock": func(s *Timing) { s.End.Time = "02:30" },
		"missing end date":    func(s *Timing) { s.End.Date = "" },
		"offset-bearing":      func(s *Timing) { s.EndUTCOffset = "+00:00" },
		"legacy zone":         func(s *Timing) { s.TimeZone = "" },
	} {
		t.Run(label, func(t *testing.T) {
			changed := snapshot
			edit(&changed)
			_, ok := changed.SnapshotEnd(start)
			require.False(t, ok)
		})
	}
}

func TestMoveDistinguishesOlderTypedAdjustmentAndCopiedSeriesDates(t *testing.T) {
	const origin = "2026-10-26"
	base := zonedWeeklySlot("America/New_York", "09:00", 120, Monday2)
	base.Start.Date, base.End.Date, base.End.Time = "2026-10-12", "2026-11-23", "11:00"
	override := *base
	a := &SlotAdjustment{Adjustment: &override}
	require.False(t, HasMovedDestination(a, origin))
	require.Equal(t, origin, EffectiveOverrideDate(base, origin, a))
	a.RequestIDs = []string{"previous-write"}
	require.Equal(t, origin, EffectiveOverrideDate(base, origin, a))
	days := map[string]*CalendarDayDbo{origin: {HappeningAdjustments: map[string]*HappeningAdjustment{"h1": {Slots: map[string]*SlotAdjustment{"s": a}}}}}
	slots := map[string]*HappeningSlot{"s": base}
	start := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	items := expandOrFail(t, slots, nil, days, start, start.Add(24*time.Hour), nil)
	require.Len(t, items, 1)
	require.Equal(t, origin, items[0].Start.Format(time.DateOnly))

	override.End.Date = ""
	require.Equal(t, origin, EffectiveOverrideDate(base, origin, a)) // cancel then restore a copied open series
	override.Start = DateTime{Date: "2026-11-01", Time: "00:30"}
	override.End = DateTime{Time: "01:30"}
	require.False(t, HasMovedDestination(a, origin))
	require.Equal(t, override.Start.Date, EffectiveOverrideDate(base, origin, a))
	start = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	items = expandOrFail(t, slots, nil, days, start, start.Add(24*time.Hour), nil)
	require.Len(t, items, 1)
	require.Equal(t, origin, items[0].LocalDate)
	base.Weekdays = []WeekdayCode{Tuesday2}
	again := expandOrFail(t, slots, nil, days, start, start.Add(24*time.Hour), nil)
	require.Equal(t, items, again)
	require.Equal(t, "06:30", items[0].End.UTC().Format("15:04"))
}

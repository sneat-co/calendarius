package dbo4calendarius

import (
	"testing"
	"time"

	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/assert"
)

func byUser(uid string) dbmodels.ByUser { return dbmodels.ByUser{UID: uid} }

func zonedWeeklySlot(zone, start string, minutes int, weekdays ...WeekdayCode) *HappeningSlot {
	slot := weeklySlot(start, "", weekdays...)
	slot.TimeZone = zone
	slot.DurationInMinutes = minutes
	return slot
}

func expandOrFail(t *testing.T, slots map[string]*HappeningSlot, legacy *HappeningAdjustment, days map[string]*CalendarDayDbo, from, to time.Time, fallback *time.Location) []ExpandedOccurrence {
	t.Helper()
	got, err := ExpandRecurring("h1", slots, legacy, days, from, to, fallback)
	if err != nil {
		t.Fatalf("ExpandRecurring() error = %v", err)
	}
	return got
}

// Both America/New_York transitions: 2026-03-08 (spring forward) and
// 2026-11-01 (fall back). A Sunday 09:00 slot keeps 09:00 local; a 02:30 slot
// in the spring gap moves forward to 03:30; a 01:30 slot in the fall fold takes
// the earlier (EDT) instant.
func TestExpandRecurring_NewYorkBothTransitions(t *testing.T) {
	ny := mustLoadLoc(t, "America/New_York")
	slots := map[string]*HappeningSlot{
		"morning": zonedWeeklySlot("America/New_York", "09:00", 20, Sunday2),
		"gap":     zonedWeeklySlot("America/New_York", "02:30", 20, Sunday2),
		"fold":    zonedWeeklySlot("America/New_York", "01:30", 20, Sunday2),
	}
	check := func(from time.Time, want map[string][2]string) {
		t.Helper()
		got := expandOrFail(t, slots, nil, nil, from, from.AddDate(0, 0, 1), time.UTC)
		if len(got) != len(want) {
			t.Fatalf("got %d occurrences, want %d: %+v", len(got), len(want), got)
		}
		for _, o := range got {
			w := want[o.SlotID]
			if o.Start.UTC().Format("15:04") != w[0] || o.Start.In(ny).Format("15:04") != w[1] {
				t.Errorf("%s: start %v (UTC %s), want UTC %s local %s", o.SlotID, o.Start, o.Start.UTC().Format("15:04"), w[0], w[1])
			}
			if o.End.Sub(o.Start) != 20*time.Minute || o.LocalDate != from.Format(time.DateOnly) {
				t.Errorf("%s: end/date = %v %s", o.SlotID, o.End, o.LocalDate)
			}
		}
	}
	check(time.Date(2026, time.March, 8, 5, 0, 0, 0, time.UTC), map[string][2]string{
		"morning": {"13:00", "09:00"}, "gap": {"07:30", "03:30"}, "fold": {"06:30", "01:30"},
	})
	check(time.Date(2026, time.March, 1, 5, 0, 0, 0, time.UTC), map[string][2]string{
		"morning": {"14:00", "09:00"}, "gap": {"07:30", "02:30"}, "fold": {"06:30", "01:30"},
	})
	check(time.Date(2026, time.November, 1, 4, 0, 0, 0, time.UTC), map[string][2]string{
		"morning": {"14:00", "09:00"}, "gap": {"07:30", "02:30"}, "fold": {"05:30", "01:30"},
	})
}

// Europe/Dublin transitions 2026-03-29 and 2026-10-25: an 18:00 Sunday slot
// stays 18:00 local while its UTC instant moves by an hour.
func TestExpandRecurring_DublinBothTransitions(t *testing.T) {
	dublin := mustLoadLoc(t, "Europe/Dublin")
	slots := map[string]*HappeningSlot{"s": zonedWeeklySlot("Europe/Dublin", "18:00", 60, Sunday2)}
	from := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)
	got := expandOrFail(t, slots, nil, nil, from, from.AddDate(0, 0, 14), nil)
	if len(got) != 2 || got[0].Start.UTC().Hour() != 18 || got[1].Start.UTC().Hour() != 17 {
		t.Fatalf("spring = %+v", got)
	}
	from = time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	got = expandOrFail(t, slots, nil, nil, from, from.AddDate(0, 0, 7), nil)
	if len(got) != 1 || got[0].Start.UTC().Hour() != 18 || got[0].Start.In(dublin).Hour() != 18 || got[0].LocalDate != "2026-10-25" {
		t.Fatalf("autumn = %+v", got)
	}
}

func TestExpandRecurring_DayAdjustments(t *testing.T) {
	slots := map[string]*HappeningSlot{"s": zonedWeeklySlot("Europe/Dublin", "18:00", 60, Thursday2)}
	slots["s"].Start.Date = "2026-10-01"
	dublin := mustLoadLoc(t, "Europe/Dublin")
	cancelled := &Cancellation{At: time.Now(), By: byUser("u")}
	moveTo := func(date, clock string) *HappeningSlot {
		moved := *slots["s"]
		moved.Start = DateTime{Date: date, Time: clock}
		return &moved
	}
	dayWith := func(sa *SlotAdjustment) *CalendarDayDbo {
		return &CalendarDayDbo{HappeningIDs: []string{"h1"}, HappeningAdjustments: map[string]*HappeningAdjustment{"h1": {Slots: map[string]*SlotAdjustment{"s": sa}}}}
	}
	days := map[string]*CalendarDayDbo{
		"2026-10-30": nil,
		"2026-10-01": dayWith(&SlotAdjustment{Cancellation: cancelled, Adjustment: moveTo("2026-10-01", "18:00")}), // legacy cancel copy
		"2026-10-08": dayWith(&SlotAdjustment{Adjustment: moveTo("2026-10-09", "07:15")}),                          // moved
		"2026-10-15": dayWith(&SlotAdjustment{Adjustment: moveTo("", "")}),                                         // empty = unchanged
		"2026-10-22": dayWith(&SlotAdjustment{Adjustment: moveTo("2026-11-20", "18:00")}),                          // moved out
		"2026-09-24": dayWith(&SlotAdjustment{Adjustment: moveTo("2026-10-02", "10:00")}),                          // before start date: ignored
		"2026-10-29": {HappeningIDs: []string{"other"}},                                                            // other happening
	}
	from := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	got := expandOrFail(t, slots, nil, days, from, from.AddDate(0, 0, 31), nil)
	want := []struct {
		date        string
		start       time.Time
		cancelled   bool
		rescheduled bool
	}{
		{"2026-10-01", time.Date(2026, time.October, 1, 18, 0, 0, 0, dublin), true, false},
		{"2026-10-08", time.Date(2026, time.October, 9, 7, 15, 0, 0, dublin), false, true},
		{"2026-10-15", time.Date(2026, time.October, 15, 18, 0, 0, 0, dublin), false, false},
		{"2026-10-29", time.Date(2026, time.October, 29, 18, 0, 0, 0, dublin), false, false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if o := got[i]; o.LocalDate != w.date || !o.Start.Equal(w.start) || o.Cancelled != w.cancelled || o.Rescheduled != w.rescheduled || o.End.Sub(o.Start) != time.Hour {
			t.Errorf("[%d] = %+v, want %+v", i, o, w)
		}
	}

	// An occurrence from before the window can be moved into it.
	days = map[string]*CalendarDayDbo{"2026-10-08": dayWith(&SlotAdjustment{Adjustment: moveTo("2026-10-31", "12:00")})}
	from = time.Date(2026, time.October, 30, 0, 0, 0, 0, time.UTC)
	got = expandOrFail(t, slots, nil, days, from, from.AddDate(0, 0, 2), nil)
	if len(got) != 1 || got[0].LocalDate != "2026-10-08" || !got[0].Rescheduled {
		t.Fatalf("moved in = %+v", got)
	}
}

func TestExpandRecurring_AdjustmentZoneAndErrors(t *testing.T) {
	slots := map[string]*HappeningSlot{"s": zonedWeeklySlot("Europe/Dublin", "18:00", 60, Thursday2)}
	from := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)
	adjusted := func(slot HappeningSlot) map[string]*CalendarDayDbo {
		return map[string]*CalendarDayDbo{"2026-10-22": {HappeningIDs: []string{"h1"}, HappeningAdjustments: map[string]*HappeningAdjustment{"h1": {Slots: map[string]*SlotAdjustment{"s": {Adjustment: &slot}}}}}}
	}
	// Adjustment in its own zone (time-only, date defaults to the original).
	ny := *slots["s"]
	ny.TimeZone, ny.Start = "America/New_York", DateTime{Time: "08:00"}
	got := expandOrFail(t, slots, nil, adjusted(ny), from, to, nil)
	if len(got) != 1 || got[0].Start.In(mustLoadLoc(t, "America/New_York")).Hour() != 8 {
		t.Fatalf("zoned adjustment = %+v", got)
	}
	for name, bad := range map[string]HappeningSlot{
		"zone": {HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{TimeZone: "Mars/Olympus", Start: DateTime{Time: "08:00"}}}},
		"date": {HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{Start: DateTime{Date: "2026-13-40"}}}},
		"time": {HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{Start: DateTime{Time: "8"}}}},
	} {
		if _, err := ExpandRecurring("h1", slots, nil, adjusted(bad), from, to, nil); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	bad := map[string]*HappeningSlot{"s": zonedWeeklySlot("Mars/Olympus", "18:00", 60, Thursday2)}
	if _, err := ExpandRecurring("h1", bad, nil, nil, from, to, nil); err == nil {
		t.Error("invalid slot zone must error")
	}
	if _, err := RecurringCandidateDates(bad, from, to, nil); err == nil {
		t.Error("invalid slot zone must error in RecurringCandidateDates")
	}
	if got, err := ExpandRecurring("h1", slots, nil, nil, to, from, nil); err != nil || got != nil {
		t.Errorf("empty window = %v, %v", got, err)
	}
}

func TestExpandRecurring_LegacySlotsAndFilters(t *testing.T) {
	berlin := mustLoadLoc(t, "Europe/Berlin")
	slots := map[string]*HappeningSlot{
		"legacy":  weeklySlot("22:00", "01:00", Monday2), // no zone, end wraps past midnight
		"nil":     nil,
		"monthly": {HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodMonthly, Timing: Timing{Start: DateTime{Time: "10:00"}}}},
		"weeks":   weeklySlot("10:00", "11:00", Monday2),
		"badtime": weeklySlot("1000", "11:00", Monday2),
		"noend":   weeklySlot("12:00", "", Tuesday2),
	}
	slots["weeks"].Weeks = []int{1}
	legacyAdj := &HappeningAdjustment{Slots: map[string]*SlotAdjustment{
		"legacy": {Cancellation: &Cancellation{At: time.Now(), By: byUser("u")}, Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{Start: DateTime{Date: "2026-07-13"}}}}},
	}}
	from := time.Date(2026, time.July, 6, 0, 0, 0, 0, berlin)
	got := expandOrFail(t, slots, legacyAdj, nil, from, from.AddDate(0, 0, 14), berlin)
	var summary []string
	for _, o := range got {
		summary = append(summary, o.SlotID+"@"+o.LocalDate+"/"+o.End.Sub(o.Start).String())
	}
	want := []string{"weeks@2026-07-06/1h0m0s", "legacy@2026-07-06/3h0m0s", "noend@2026-07-07/0s", "noend@2026-07-14/0s"}
	if len(summary) != len(want) {
		t.Fatalf("got %v, want %v", summary, want)
	}
	for i := range want {
		if summary[i] != want[i] {
			t.Fatalf("got %v, want %v", summary, want)
		}
	}
	if got[1].Start.In(berlin).Hour() != 22 {
		t.Fatalf("fallback zone not used: %v", got[2].Start)
	}
	// Without a fallback, legacy slots are UTC.
	if loc, err := SlotLocation(weeklySlot("10:00", "11:00", Monday2), nil); err != nil || loc != time.UTC {
		t.Fatalf("SlotLocation = %v, %v", loc, err)
	}
	dates, err := RecurringCandidateDates(slots, from, from.AddDate(0, 0, 1), berlin)
	if err != nil || len(dates) != 1 || dates[0] != "2026-07-06" {
		t.Fatalf("candidate dates = %v, %v", dates, err)
	}
	if _, ok := WeeklyOccurrenceStart(slots["legacy"], "bad", berlin); ok {
		t.Fatal("bad date must not be an occurrence")
	}
}

func TestExpandRecurring_TieOrderedBySlotID(t *testing.T) {
	slots := map[string]*HappeningSlot{
		"b": zonedWeeklySlot("UTC", "10:00", 30, Monday2),
		"a": zonedWeeklySlot("UTC", "10:00", 30, Monday2),
	}
	from := time.Date(2026, time.July, 20, 0, 0, 0, 0, time.UTC)
	got := expandOrFail(t, slots, nil, nil, from, from.AddDate(0, 0, 1), nil)
	if len(got) != 2 || got[0].SlotID != "a" || got[1].SlotID != "b" {
		t.Fatalf("got %+v", got)
	}
}

// A legacy AdjustSlot adjustment carrying a far date (e.g. the series start
// date) keeps the original date with the adjusted time instead of vanishing.
func TestExpandRecurring_FarAdjustmentKeepsOriginalDate(t *testing.T) {
	slots := map[string]*HappeningSlot{"s": zonedWeeklySlot("Europe/Dublin", "18:00", 60, Thursday2)}
	far := *slots["s"]
	far.Start = DateTime{Date: "2025-01-02", Time: "09:00"}
	days := map[string]*CalendarDayDbo{"2026-10-22": {HappeningIDs: []string{"h1"}, HappeningAdjustments: map[string]*HappeningAdjustment{"h1": {Slots: map[string]*SlotAdjustment{"s": {Adjustment: &far}}}}}}
	from := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	got := expandOrFail(t, slots, nil, days, from, from.AddDate(0, 0, 7), nil)
	want := time.Date(2026, time.October, 22, 9, 0, 0, 0, mustLoadLoc(t, "Europe/Dublin"))
	if len(got) != 1 || !got[0].Start.Equal(want) || !got[0].Rescheduled {
		t.Fatalf("got %+v, want start %v", got, want)
	}
}

func TestOccurrenceCancelled(t *testing.T) {
	cancellation := &Cancellation{}
	legacy := &HappeningAdjustment{Slots: map[string]*SlotAdjustment{"0": {
		Cancellation: cancellation, Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{Start: DateTime{Date: "2026-10-15"}}}},
	}}}
	day := &CalendarDayDbo{HappeningAdjustments: map[string]*HappeningAdjustment{"h": {Slots: map[string]*SlotAdjustment{
		"0": {Cancellation: cancellation}, "1": {RequestIDs: []string{"r"}},
	}}}}
	for name, c := range map[string]struct {
		slotID, date string
		legacy       *HappeningAdjustment
		day          *CalendarDayDbo
		want         bool
	}{
		"legacy happening-level":   {"0", "2026-10-15", legacy, nil, true},
		"legacy, another date":     {"0", "2026-10-22", legacy, nil, false},
		"day-level":                {"0", "2026-10-22", nil, day, true},
		"day-level, not cancelled": {"1", "2026-10-22", legacy, day, false},
		"no day record":            {"1", "2026-10-22", nil, nil, false},
		"no adjustment":            {"2", "2026-10-22", nil, day, false},
	} {
		assert.Equal(t, c.want, OccurrenceCancelled("h", c.slotID, c.date, c.legacy, c.day), name)
	}
	assert.Equal(t, "", LegacyCancelledDate(nil, "0"))
}

func TestExpandRecurringCarriesSourceThroughSkippedCivilDay(t *testing.T) {
	zone := mustLoadLoc(t, "Pacific/Apia")
	const friday = "2011-12-30"
	slots := map[string]*HappeningSlot{"s": zonedWeeklySlot(zone.String(), "12:00", 60, Friday2)}
	from := time.Date(2011, 12, 31, 0, 0, 0, 0, zone)
	to := from.AddDate(0, 0, 1)
	dates, err := RecurringCandidateDates(slots, from, to, nil)
	if err != nil || len(dates) != 1 || dates[0] != friday {
		t.Fatalf("got source dates %v, %v, want %s", dates, err, friday)
	}
	got := expandOrFail(t, slots, nil, nil, from, to, nil)
	if len(got) != 1 || got[0].LocalDate != friday || got[0].Start.In(zone).Format(time.DateOnly) != "2011-12-31" {
		t.Fatalf("unexpected occurrence %+v", got)
	}
}

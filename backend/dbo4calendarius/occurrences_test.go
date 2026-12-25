package dbo4calendarius

import (
	"testing"
	"time"
)

// mustLoadLoc loads an IANA timezone or fails the test.
func mustLoadLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("time.LoadLocation(%q): %v", name, err)
	}
	return loc
}

// weeklySlot is a helper that builds a recurring weekly HappeningSlot with the
// given start/end wall-clock times and weekday codes.
func weeklySlot(startTime, endTime string, weekdays ...WeekdayCode) *HappeningSlot {
	return &HappeningSlot{
		HappeningSlotTiming: HappeningSlotTiming{
			Timing: Timing{
				Start: DateTime{Time: startTime},
				End:   DateTime{Time: endTime},
			},
			Repeats:  RepeatPeriodWeekly,
			Weekdays: weekdays,
		},
	}
}

// ---- basic weekly expansion ---------------------------------------------------

func TestOccurrences_Weekly_Basic(t *testing.T) {
	loc := time.UTC
	// Monday 2026-07-20 18:00 UTC
	from := time.Date(2026, 7, 20, 0, 0, 0, 0, loc)
	to := time.Date(2026, 7, 21, 0, 0, 0, 0, loc) // 1 day → exactly 1 Monday

	slots := map[string]*HappeningSlot{
		"mo": weeklySlot("18:00", "19:00", Monday2),
	}
	got := Occurrences(slots, nil, from, to, loc)
	if len(got) != 1 {
		t.Fatalf("expected 1 occurrence, got %d", len(got))
	}
	wantStart := time.Date(2026, 7, 20, 18, 0, 0, 0, loc)
	if !got[0].Start.Equal(wantStart) {
		t.Errorf("Start = %v, want %v", got[0].Start, wantStart)
	}
	if got[0].SlotID != "mo" {
		t.Errorf("SlotID = %q, want %q", got[0].SlotID, "mo")
	}
}

// Multi-weekday slot: two days per week, two weeks.
func TestOccurrences_Weekly_MultiDay(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 7, 13, 0, 0, 0, 0, loc) // Mon 2026-07-13
	to := time.Date(2026, 7, 27, 0, 0, 0, 0, loc)   // 14 days → 4 occurrences (Mo+Th × 2 weeks)

	slots := map[string]*HappeningSlot{
		"mth": weeklySlot("08:00", "09:00", Monday2, Thursday2),
	}
	got := Occurrences(slots, nil, from, to, loc)
	if len(got) != 4 {
		t.Fatalf("expected 4 occurrences, got %d: %+v", len(got), got)
	}
}

// Empty slots → nil.
func TestOccurrences_Empty(t *testing.T) {
	got := Occurrences(nil, nil, time.Now(), time.Now().Add(24*time.Hour), time.UTC)
	if got != nil {
		t.Errorf("expected nil for empty slots, got %v", got)
	}
}

// from >= to → nil.
func TestOccurrences_InvalidWindow(t *testing.T) {
	loc := time.UTC
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	got := Occurrences(map[string]*HappeningSlot{"s": weeklySlot("10:00", "11:00", Monday2)}, nil, t1, t1, loc)
	if got != nil {
		t.Errorf("expected nil for zero-width window, got %v", got)
	}
}

// Non-weekly repeat period → no occurrences.
func TestOccurrences_NonWeekly(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, loc)
	to := time.Date(2026, 8, 1, 0, 0, 0, 0, loc)
	slots := map[string]*HappeningSlot{
		"d": {
			HappeningSlotTiming: HappeningSlotTiming{
				Timing:  Timing{Start: DateTime{Time: "10:00"}, End: DateTime{Time: "11:00"}},
				Repeats: RepeatPeriodDaily,
			},
		},
	}
	got := Occurrences(slots, nil, from, to, loc)
	if len(got) != 0 {
		t.Errorf("expected 0 occurrences for daily repeat, got %d", len(got))
	}
}

// ---- Weeks-of-month filter ---------------------------------------------------

// Slot fires only on the 1st and 3rd Thursday of the month.
func TestOccurrences_WeeksOfMonth(t *testing.T) {
	loc := time.UTC
	// July 2026: Thursdays on 2, 9, 16, 23, 30
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, loc)
	to := time.Date(2026, 8, 1, 0, 0, 0, 0, loc)

	slot := &HappeningSlot{
		HappeningSlotTiming: HappeningSlotTiming{
			Timing:   Timing{Start: DateTime{Time: "18:00"}, End: DateTime{Time: "19:00"}},
			Repeats:  RepeatPeriodWeekly,
			Weekdays: []WeekdayCode{Thursday2},
			Weeks:    []int{1, 3}, // 1st and 3rd Thursday
		},
	}
	slots := map[string]*HappeningSlot{"th": slot}
	got := Occurrences(slots, nil, from, to, loc)

	// 1st Thursday = July 2; 3rd Thursday = July 16
	if len(got) != 2 {
		t.Fatalf("expected 2 occurrences (1st & 3rd Thu), got %d: %+v", len(got), got)
	}
	wantDates := []string{"2026-07-02", "2026-07-16"}
	for i, occ := range got {
		gotDate := occ.Start.Format("2006-01-02")
		if gotDate != wantDates[i] {
			t.Errorf("occurrence[%d] date = %q, want %q", i, gotDate, wantDates[i])
		}
	}
}

// ---- Cancellation suppression -----------------------------------------------

// TestOccurrences_CancellationSuppressed verifies that a per-slot cancellation
// stored in HappeningAdjustment.Slots[slotID] suppresses the occurrence whose
// date matches the adjustment's Adjustment.Start.Date field.
//
// Current DBO shape: HappeningAdjustment.Slots is keyed by slotID and carries
// at most one cancellation per slot.  When the SlotAdjustment has both an
// Adjustment (carrying a date) and a Cancellation, Occurrences() skips that date.
func TestOccurrences_CancellationSuppressed(t *testing.T) {
	loc := time.UTC
	// One Monday in window: 2026-07-20
	from := time.Date(2026, 7, 20, 0, 0, 0, 0, loc)
	to := time.Date(2026, 7, 22, 0, 0, 0, 0, loc)

	slots := map[string]*HappeningSlot{
		"mo": weeklySlot("18:00", "19:00", Monday2),
	}

	// Without adjustments: the Monday occurrence appears.
	got := Occurrences(slots, nil, from, to, loc)
	if len(got) != 1 {
		t.Fatalf("expected 1 occurrence without adjustments, got %d", len(got))
	}

	// With a cancellation adjustment for that date: the occurrence is suppressed.
	// SlotAdjustment.Adjustment carries the cancelled occurrence's date in
	// Start.Date; SlotAdjustment.Cancellation (non-nil) signals a cancellation.
	// We build the minimal valid Cancellation — Occurrences() only checks
	// whether Cancellation is non-nil and Adjustment.Start.Date matches.
	adjSlot := &SlotAdjustment{
		Adjustment: &HappeningSlot{
			HappeningSlotTiming: HappeningSlotTiming{
				Timing: Timing{Start: DateTime{Date: "2026-07-20"}},
			},
		},
		// A non-nil Cancellation without a fully-populated By/At still signals
		// a cancellation to Occurrences(); validation (Cancellation.Validate)
		// is not called by Occurrences.
		Cancellation: new(Cancellation),
	}
	adj := &HappeningAdjustment{
		Slots: map[string]*SlotAdjustment{"mo": adjSlot},
	}
	got = Occurrences(slots, adj, from, to, loc)
	if len(got) != 0 {
		t.Fatalf("expected 0 occurrences after cancellation, got %d", len(got))
	}
}

// ---- DST: Europe/Dublin October change (fall-back) --------------------------
//
// The October DST change in Europe/Dublin (IST → GMT) happens on the last
// Sunday of October.  In 2026 this is 2026-10-25.
//
// An 18:00 Thursday slot must fire at 18:00 IST the week before (2026-10-22)
// AND at 18:00 GMT the week after (2026-10-29).  Both are wall-clock 18:00 in
// their respective local readings — the human rule for pickup sports.

func TestOccurrences_DST_Dublin_FallBack(t *testing.T) {
	loc := mustLoadLoc(t, "Europe/Dublin")

	// Window covers the two Thursdays straddling the October 2026 DST change.
	// 2026-10-22 Thu 18:00 IST (UTC+1) → UTC 17:00
	// 2026-10-29 Thu 18:00 GMT (UTC+0) → UTC 18:00
	from := time.Date(2026, 10, 22, 0, 0, 0, 0, loc)
	to := time.Date(2026, 10, 30, 0, 0, 0, 0, loc)

	slots := map[string]*HappeningSlot{
		"th": weeklySlot("18:00", "19:00", Thursday2),
	}
	got := Occurrences(slots, nil, from, to, loc)
	if len(got) != 2 {
		t.Fatalf("expected 2 Thursday occurrences across DST change, got %d", len(got))
	}

	// Both occurrences must read 18:00 in local time.
	for i, occ := range got {
		local := occ.Start.In(loc)
		h, min, _ := local.Clock()
		if h != 18 || min != 0 {
			t.Errorf("occurrence[%d] local time = %02d:%02d, want 18:00 (wall-clock)", i, h, min)
		}
	}

	// Pre-change: 2026-10-22 18:00 IST = 17:00 UTC
	pre := got[0].Start.UTC()
	if pre.Hour() != 17 {
		t.Errorf("pre-DST occurrence UTC hour = %d, want 17 (IST=UTC+1)", pre.Hour())
	}

	// Post-change: 2026-10-29 18:00 GMT = 18:00 UTC
	post := got[1].Start.UTC()
	if post.Hour() != 18 {
		t.Errorf("post-DST occurrence UTC hour = %d, want 18 (GMT=UTC+0)", post.Hour())
	}
}

// ---- DST: spring-forward gap (01:30 slot) -----------------------------------
//
// In Europe/Dublin in 2026, DST springs forward at 01:00 GMT on 2026-03-29
// (clocks jump from 01:00 to 02:00, so 01:00–02:00 is a DST gap).
//
// A slot at 01:30 on that night has no valid instant.  Go's time.Date
// normalises it to the next valid instant (02:00 IST = 01:00 UTC).
// The spec requires this behaviour.

func TestOccurrences_DST_Dublin_SpringForward_Gap(t *testing.T) {
	loc := mustLoadLoc(t, "Europe/Dublin")

	// 2026-03-29 is a Sunday — the DST spring-forward night.
	// We use a Sunday slot at 01:30 to hit the gap.
	from := time.Date(2026, 3, 29, 0, 0, 0, 0, loc)
	to := time.Date(2026, 3, 30, 0, 0, 0, 0, loc)

	slots := map[string]*HappeningSlot{
		"su": weeklySlot("01:30", "02:30", Sunday2),
	}
	got := Occurrences(slots, nil, from, to, loc)
	// There should be exactly one occurrence (the gap slot is normalised by
	// time.Date, not dropped).
	if len(got) != 1 {
		t.Fatalf("expected 1 occurrence for spring-forward gap slot, got %d", len(got))
	}

	occ := got[0]
	// The normalised start must be at or after the requested 01:30, and must
	// not be in the non-existent gap hour.  In Europe/Dublin spring-forward
	// 2026, Go normalises 01:30 IST to 02:00 IST (01:00 UTC).
	if occ.Start.IsZero() {
		t.Fatal("occurrence Start is zero")
	}
	localStart := occ.Start.In(loc)
	h, min, _ := localStart.Clock()
	// The normalised time must be ≥ 01:30 (the gap is entered at 01:00 and
	// the clock jumps to 02:00, so the resolved time is 02:00).
	if h < 1 || (h == 1 && min < 30) {
		t.Errorf("spring-forward normalised local time = %02d:%02d, expected ≥ 01:30", h, min)
	}
	t.Logf("spring-forward slot 01:30 resolved to local %02d:%02d (UTC %v)", h, min, occ.Start.UTC())
}

func TestOccurrences_UncoveredBranches(t *testing.T) {
	// 1. parseHHMM error
	_, _, err := parseHHMM("invalid")
	if err == nil {
		t.Fatal("expected parseHHMM error")
	}

	// 2. slotStart with empty Start.Time and invalid Start.Time
	emptyStartSlot := &HappeningSlot{}
	if s := slotStart(emptyStartSlot, 2026, 1, 1, time.UTC); !s.IsZero() {
		t.Fatalf("expected zero time for empty start time, got %v", s)
	}
	badStartSlot := &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{Start: DateTime{Time: "bad"}}}}
	if s := slotStart(badStartSlot, 2026, 1, 1, time.UTC); !s.IsZero() {
		t.Fatalf("expected zero time for bad start time, got %v", s)
	}

	// 3. slotEnd with empty End.Time and invalid End.Time
	emptyEndSlot := &HappeningSlot{}
	if s := slotEnd(emptyEndSlot, 2026, 1, 1, time.UTC); !s.IsZero() {
		t.Fatalf("expected zero time for empty end time, got %v", s)
	}
	badEndSlot := &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: Timing{End: DateTime{Time: "bad"}}}}
	if s := slotEnd(badEndSlot, 2026, 1, 1, time.UTC); !s.IsZero() {
		t.Fatalf("expected zero time for bad end time, got %v", s)
	}

	// 4. loc == nil (defaults to UTC)
	from := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC)
	slots := map[string]*HappeningSlot{
		"mo":          weeklySlot("18:00", "19:00", Monday2),
		"nil":         nil,
		"no-weekdays": {HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodWeekly}},
	}
	got := Occurrences(slots, nil, from, to, nil)
	if len(got) != 1 || got[0].SlotID != "mo" {
		t.Fatalf("expected 1 occurrence with loc == nil, got %v", got)
	}

	// 5. slot.Start.Date anchor: cursor.Before(anchor)
	anchorSlot := weeklySlot("18:00", "19:00", Monday2)
	anchorSlot.Start.Date = "2026-07-27" // a week later than from
	from2 := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
	to2 := time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC)
	got2 := Occurrences(map[string]*HappeningSlot{"anchored": anchorSlot}, nil, from2, to2, time.UTC)
	if len(got2) != 1 || got2[0].Start.Day() != 27 {
		t.Fatalf("expected 1 occurrence anchored at 2026-07-27, got %v", got2)
	}

	// 6. Sorting with identical start times: orders by SlotID
	s1 := weeklySlot("18:00", "19:00", Monday2)
	s2 := weeklySlot("18:00", "19:00", Monday2)
	got3 := Occurrences(map[string]*HappeningSlot{"b": s2, "a": s1}, nil, from, to, time.UTC)
	if len(got3) != 2 || got3[0].SlotID != "a" || got3[1].SlotID != "b" {
		t.Fatalf("expected slot order [a, b], got %v", got3)
	}
}

func TestOccurrenceEndsAfterItStarts(t *testing.T) {
	dublin, err := time.LoadLocation("Europe/Dublin")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ date, start, end, want string }{
		{"2027-01-09", "18:00", "19:00", "2027-01-09T19:00:00Z"},
		{"2027-01-09", "23:00", "00:00", "2027-01-10T00:00:00Z"},
		{"2027-01-09", "23:00", "01:30", "2027-01-10T01:30:00Z"},
		{"2027-01-09", "18:00", "18:00", "2027-01-10T18:00:00Z"},
		{"2027-01-09", "18:30", "18:60", "2027-01-09T19:00:00Z"},
		{"2027-01-09", "23:00", "24:00", "2027-01-10T00:00:00Z"},
		{"2027-01-09", "23:30", "25:15", "2027-01-10T01:15:00Z"},
		// Summer time starts on 2027-03-28 at 01:00 and ends on 2027-10-31 at 02:00.
		{"2027-03-27", "23:00", "07:00", "2027-03-28T07:00:00+01:00"},
		{"2027-10-30", "23:00", "07:00", "2027-10-31T07:00:00Z"},
		{"2027-03-28", "01:45", "02:00", "2027-03-28T03:00:00+01:00"},
	} {
		t.Run(tt.date+" "+tt.start+"-"+tt.end, func(t *testing.T) {
			slot := &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{
				Timing:   Timing{Start: DateTime{Time: tt.start}, End: DateTime{Time: tt.end}},
				Repeats:  RepeatPeriodWeekly,
				Weekdays: []WeekdayCode{Saturday2, Sunday2},
			}}
			day, _ := time.ParseInLocation(time.DateOnly, tt.date, dublin)
			occurrences := Occurrences(map[string]*HappeningSlot{"s1": slot}, nil, day, day.AddDate(0, 0, 1), dublin)
			if len(occurrences) != 1 {
				t.Fatalf("got %d occurrences", len(occurrences))
			}
			if got := occurrences[0].End.Format(time.RFC3339); got != tt.want {
				t.Errorf("end = %s, want %s", got, tt.want)
			}
		})
	}
}

package dbo4calendarius

import "testing"

// recurringEventHappeningBase builds a minimal recurring Event Happening base
// with a single canonical slot at EventHappeningYearlySlotID (the fixed
// storage key for the sole recurring slot, independent of its repeats value)
// carrying the given repeats cadence. A recurring Event Happening must not
// carry a concrete schedule (see validateEventHappeningBase), so Timing is
// left empty on purpose.
func recurringEventHappeningBase(repeats RepeatPeriod) *HappeningBase {
	return &HappeningBase{
		Type:  HappeningTypeRecurring,
		Kind:  HappeningKindEvent,
		Title: "Annual cup",
		Slots: map[string]*HappeningSlot{
			EventHappeningYearlySlotID: {
				HappeningSlotTiming: HappeningSlotTiming{
					Repeats: repeats,
				},
			},
		},
	}
}

// TestEventHappeningSpecAndRecurrenceAcceptsGeneralRepeatsVocabulary mirrors
// the TS RepeatPeriod contract (@sneat/extension-calendarius-contract@0.27.1)
// assertTypeAndRecurrence semantics: a recurring Event Happening slot accepts
// every TS-declared recurring cadence (weekly, fortnightly, monthly, yearly)
// and rejects "once", "UNKNOWN", Go's own "daily" (not in the active TS
// union), and any other garbage value.
func TestEventHappeningSpecAndRecurrenceAcceptsGeneralRepeatsVocabulary(t *testing.T) {
	for _, tt := range []struct {
		repeats RepeatPeriod
		valid   bool
	}{
		{repeats: RepeatPeriodWeekly, valid: true},
		{repeats: "fortnightly", valid: true},
		{repeats: RepeatPeriodMonthly, valid: true},
		{repeats: RepeatPeriodYearly, valid: true},
		{repeats: RepeatPeriodOnce, valid: false},
		{repeats: "UNKNOWN", valid: false},
		{repeats: "", valid: false},
		{repeats: RepeatPeriodDaily, valid: false}, // Go-only cadence, not in the active TS union
		{repeats: "garbage", valid: false},
		{repeats: "Yearly", valid: false}, // case-sensitive, must not fuzzy-match
	} {
		base := recurringEventHappeningBase(tt.repeats)
		_, recurrence, err := eventHappeningSpecAndRecurrence(base, "")
		if tt.valid {
			if err != nil {
				t.Errorf("repeats=%q: expected valid, got error: %v", tt.repeats, err)
				continue
			}
			if recurrence == nil || recurrence.Repeats != tt.repeats {
				t.Errorf("repeats=%q: expected projected recurrence to carry the value, got %+v", tt.repeats, recurrence)
			}
		} else if err == nil {
			t.Errorf("repeats=%q: expected error, got none", tt.repeats)
		}
	}
}

// TestValidateEventHappeningBaseAcceptsGeneralRepeatsVocabulary exercises the
// same vocabulary through the full validateEventHappeningBase path (spec
// projection + calendariusmodels recurrence validation), not just the
// projection helper.
func TestValidateEventHappeningBaseAcceptsGeneralRepeatsVocabulary(t *testing.T) {
	for _, repeats := range []RepeatPeriod{RepeatPeriodWeekly, "fortnightly", RepeatPeriodMonthly, RepeatPeriodYearly} {
		base := recurringEventHappeningBase(repeats)
		if err := base.validateEventHappeningBase(); err != nil {
			t.Errorf("repeats=%q: expected valid recurring Event Happening, got error: %v", repeats, err)
		}
	}
	for _, repeats := range []RepeatPeriod{RepeatPeriodOnce, "UNKNOWN", RepeatPeriodDaily, "garbage"} {
		base := recurringEventHappeningBase(repeats)
		if err := base.validateEventHappeningBase(); err == nil {
			t.Errorf("repeats=%q: expected recurring Event Happening to be rejected", repeats)
		}
	}
}

// TestEventHappeningSpecAndRecurrenceRejectsWrongSlotID keeps the storage-key
// convention intact: the sole recurring slot must still live at
// EventHappeningYearlySlotID regardless of its repeats cadence.
func TestEventHappeningSpecAndRecurrenceRejectsWrongSlotID(t *testing.T) {
	base := &HappeningBase{
		Type:  HappeningTypeRecurring,
		Kind:  HappeningKindEvent,
		Title: "Weekly clinic",
		Slots: map[string]*HappeningSlot{
			"weekly": {
				HappeningSlotTiming: HappeningSlotTiming{
					Timing:  Timing{Start: DateTime{Date: "2026-01-01"}},
					Repeats: RepeatPeriodWeekly,
				},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for recurring slot keyed by its repeats value instead of EventHappeningYearlySlotID")
	}
}

package dbo4calendarius

import (
	"testing"

	"github.com/crediterra/money"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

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

func TestEventHappeningDbo_SpecAndRecurrence(t *testing.T) {
	dbo := &HappeningDbo{
		HappeningBase: HappeningBase{
			Type:  HappeningTypeSingle,
			Kind:  HappeningKindEvent,
			Title: "Single Event",
			Slots: map[string]*HappeningSlot{
				EventHappeningSingleSlotID: {
					HappeningSlotTiming: HappeningSlotTiming{
						Timing:  Timing{Start: DateTime{Date: "2026-05-01"}},
						Repeats: RepeatPeriodOnce,
					},
				},
			},
		},
		Description: "desc",
	}
	spec, rec, err := dbo.EventHappeningSpecAndRecurrence()
	if err != nil || rec != nil || spec.Title != "Single Event" || spec.Description != "desc" || spec.Date != "2026-05-01" {
		t.Fatalf("spec=%+v rec=%+v err=%v", spec, rec, err)
	}
}

func TestEventHappeningSpecAndRecurrence_EdgeCases(t *testing.T) {
	// 1. len(v.Slots) == 0: recurring -> error
	base := &HappeningBase{Type: HappeningTypeRecurring, Kind: HappeningKindEvent, Title: "Recurring without slots"}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for recurring event with no slots")
	}

	// 2. len(v.Slots) == 0: single -> spec, nil, nil
	base = &HappeningBase{Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Single without slots"}
	spec, rec, err := eventHappeningSpecAndRecurrence(base, "desc")
	if err != nil || rec != nil || spec.Title != "Single without slots" {
		t.Fatalf("single without slots failed: %v", err)
	}

	// 3. len(v.Slots) != 1
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Two slots",
		Slots: map[string]*HappeningSlot{
			"s1": {},
			"s2": {},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for 2 slots")
	}

	// 4. slotID == "" or slot == nil
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Empty slotID",
		Slots: map[string]*HappeningSlot{"": {}},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for empty slotID")
	}
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Nil slot",
		Slots: map[string]*HappeningSlot{"once": nil},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for nil slot")
	}

	// 5. len(slot.Related) != 0
	slotWithRelated := &HappeningSlot{
		HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodOnce},
	}
	slotWithRelated.Related = dbo4linkage.RelatedModules{"mod": {}}
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Slot with related",
		Slots: map[string]*HappeningSlot{
			"once": slotWithRelated,
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for slot-level related")
	}

	// 6. slot.Pricing != nil
	slotWithPricing := &HappeningSlot{
		HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodOnce},
	}
	slotWithPricing.Pricing = &SlotPaymentTerms{}
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Slot with pricing",
		Slots: map[string]*HappeningSlot{
			"once": slotWithPricing,
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for slot-level pricing")
	}

	// 7. len(slot.Weekdays) != 0 or len(slot.Weeks) != 0
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Slot with weekdays",
		Slots: map[string]*HappeningSlot{
			"once": {
				HappeningSlotTiming: HappeningSlotTiming{
					Repeats:  RepeatPeriodOnce,
					Weekdays: []WeekdayCode{Monday2},
				},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for slot weekdays")
	}
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Slot with weeks",
		Slots: map[string]*HappeningSlot{
			"once": {
				HappeningSlotTiming: HappeningSlotTiming{
					Repeats: RepeatPeriodOnce,
					Weeks:   []int{1},
				},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for slot weeks")
	}

	// 8. Locations: non-physical location or multiple locations
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Virtual location",
		Slots: map[string]*HappeningSlot{
			"once": {
				HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodOnce},
				Locations:           []Location{{Type: "virtual", Title: "Zoom"}},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for virtual location")
	}
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Multiple locations",
		Slots: map[string]*HappeningSlot{
			"once": {
				HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodOnce},
				Locations: []Location{
					{Type: "physical", Title: "Hall A"},
					{Type: "physical", Title: "Hall B"},
				},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for multiple physical locations")
	}

	// 9. Single with wrong slot ID or wrong repeats
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Wrong slot ID",
		Slots: map[string]*HappeningSlot{
			"wrong": {
				HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodOnce},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for wrong slot ID on single event")
	}
	base = &HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Title: "Wrong repeats",
		Slots: map[string]*HappeningSlot{
			EventHappeningSingleSlotID: {
				HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodWeekly},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for wrong repeats on single event")
	}

	// 10. Unsupported Event Happening type
	base = &HappeningBase{
		Type: "unknown", Kind: HappeningKindEvent, Title: "Unknown type",
		Slots: map[string]*HappeningSlot{
			"once": {
				HappeningSlotTiming: HappeningSlotTiming{Repeats: RepeatPeriodOnce},
			},
		},
	}
	if _, _, err := eventHappeningSpecAndRecurrence(base, ""); err == nil {
		t.Fatal("expected error for unsupported event type")
	}
}

func TestValidateEventHappeningBase_Errors(t *testing.T) {
	// Spec validation error (invalid title)
	base := &HappeningBase{
		Type:  HappeningTypeSingle,
		Kind:  HappeningKindEvent,
		Title: "   leading whitespace   ",
	}
	if err := base.validateEventHappeningBase(); err == nil {
		t.Fatal("expected error for invalid spec title")
	}

	// Single event must not have recurrence
	// Single event with valid slot
	single := &HappeningBase{
		Type:  HappeningTypeSingle,
		Kind:  HappeningKindEvent,
		Title: "Valid single",
		Slots: map[string]*HappeningSlot{
			EventHappeningSingleSlotID: {
				HappeningSlotTiming: HappeningSlotTiming{
					Timing: Timing{
						Start:     DateTime{Date: "2026-06-01", Time: "10:00"},
						TimeZone:  "Europe/Dublin",
						UTCOffset: "+01:00",
					},
					Repeats: RepeatPeriodOnce,
				},
				Locations: []Location{{Type: "physical", Title: "Clubhouse"}},
			},
		},
	}
	if err := single.validateEventHappeningBase(); err != nil {
		t.Fatalf("expected valid single event, got %v", err)
	}

	// Recurring event carrying concrete schedule -> error (line 68)
	recWithSchedule := recurringEventHappeningBase(RepeatPeriodWeekly)
	recWithSchedule.Slots[EventHappeningYearlySlotID].Start = DateTime{Date: "2026-01-01"}
	if err := recWithSchedule.validateEventHappeningBase(); err == nil {
		t.Fatal("expected error for recurring event carrying concrete schedule")
	}

	// Unsupported type
	unsupported := &HappeningBase{
		Type:  "course",
		Kind:  HappeningKindEvent,
		Title: "Course",
	}
	if err := unsupported.validateEventHappeningBase(); err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestApplyEventHappeningPlan(t *testing.T) {
	// 1. !needsSlot
	dbo := &HappeningDbo{}
	if err := dbo.ApplyEventHappeningPlan(
		calendariusmodels.EventHappeningTypeSingle,
		nil,
		calendariusmodels.EventHappeningSpec{Title: "Unscheduled Single", Description: "No schedule"},
	); err != nil {
		t.Fatal(err)
	}
	if dbo.Slots != nil || dbo.DateMin != "" || dbo.DateMax != "" || len(dbo.Dates) != 0 {
		t.Fatalf("expected no slots and empty dates, got %+v", dbo)
	}

	// 2. needsSlot recurring but nil recurrence -> error
	dbo = &HappeningDbo{}
	if err := dbo.ApplyEventHappeningPlan(
		calendariusmodels.EventHappeningTypeRecurring,
		nil,
		calendariusmodels.EventHappeningSpec{Title: "Recurring No Rec"},
	); err == nil {
		t.Fatal("expected error for recurring without recurrence")
	}

	// 3. needsSlot recurring with valid recurrence
	if err := dbo.ApplyEventHappeningPlan(
		calendariusmodels.EventHappeningTypeRecurring,
		&calendariusmodels.EventHappeningRecurrence{Repeats: RepeatPeriodYearly},
		calendariusmodels.EventHappeningSpec{Title: "Annual Cup", Location: "Stadium"},
	); err != nil {
		t.Fatal(err)
	}
	if len(dbo.Slots) != 1 || dbo.Slots[EventHappeningYearlySlotID] == nil || dbo.Slots[EventHappeningYearlySlotID].Repeats != RepeatPeriodYearly {
		t.Fatalf("recurring slots: %+v", dbo.Slots)
	}

	// 4. needsSlot single with schedule, duration, location, date ranges
	dbo = &HappeningDbo{}
	if err := dbo.ApplyEventHappeningPlan(
		calendariusmodels.EventHappeningTypeSingle,
		nil,
		calendariusmodels.EventHappeningSpec{
			Title:           "Tournament",
			Date:            "2026-06-15",
			Time:            "09:00",
			EndDate:         "2026-06-12", // tests DateMin / DateMax sorting
			EndTime:         "18:00",
			DurationMinutes: 540,
			Location:        "Main Hall",
		},
	); err != nil {
		t.Fatal(err)
	}
	if dbo.DateMin != "2026-06-12" || dbo.DateMax != "2026-06-15" {
		t.Fatalf("expected min=2026-06-12 max=2026-06-15, got min=%s max=%s", dbo.DateMin, dbo.DateMax)
	}
	if len(dbo.Slots[EventHappeningSingleSlotID].Locations) != 1 || dbo.Slots[EventHappeningSingleSlotID].Locations[0].Title != "Main Hall" {
		t.Fatalf("slot location: %+v", dbo.Slots[EventHappeningSingleSlotID].Locations)
	}
}

func TestEventHappeningPricesProjection(t *testing.T) {
	hp := WithHappeningPrices{
		Prices: []*HappeningPrice{
			nil,
			{
				ID:              "p1",
				Term:            Term{Unit: TermUnitMonth, Length: 1},
				Amount:          money.NewAmount(money.CurrencyEUR, 100),
				ExpenseQuantity: 1,
			},
		},
	}
	proj := hp.eventHappeningPricesProjection()
	if len(proj.Prices) != 2 || proj.Prices[0] != nil || proj.Prices[1].ID != "p1" {
		t.Fatalf("prices projection: %+v", proj)
	}
}


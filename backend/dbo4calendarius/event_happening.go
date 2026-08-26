package dbo4calendarius

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

const (
	// EventHappeningSingleSlotID and EventHappeningYearlySlotID reuse the
	// existing Calendarius slot authority. They are storage conventions, not a
	// second Event schedule or recurrence aggregate. EventHappeningYearlySlotID
	// is the fixed storage key for the sole recurring slot regardless of its
	// actual repeats cadence -- it predates the general repeats vocabulary
	// below and is not renamed here to avoid an unrelated storage-format churn.
	EventHappeningSingleSlotID = "once"
	EventHappeningYearlySlotID = "yearly"
)

// eventHappeningRecurringRepeats is the TS-declared RepeatPeriod vocabulary
// (sneat-libs libs/extensions/calendarius/contract/src/lib/dto/happening-types.ts,
// published as @sneat/extension-calendarius-contract@0.27.1) minus the two
// values "once" and "UNKNOWN" that its assertTypeAndRecurrence validator
// rejects for a recurring Happening. Kept as an explicit literal set rather
// than reused from KnownRepeatPeriods: this package's own RepeatPeriod
// vocabulary (above, in slot_time.go) differs structurally from the TS
// contract -- Go additionally defines RepeatPeriodDaily (not part of the
// active TS union, which comments it out), while the TS union additionally
// declares "fortnightly" and "UNKNOWN" (neither has a Go constant here).
// This set implements the TS-declared vocabulary exactly, mirroring
// calendariusmodels.EventHappeningRecurrence.Validate in the ext-calendarius
// contract module.
var eventHappeningRecurringRepeats = map[RepeatPeriod]bool{
	RepeatPeriodWeekly:  true,
	"fortnightly":       true,
	RepeatPeriodMonthly: true,
	RepeatPeriodYearly:  true,
}

// validateEventHappeningBase applies event-only progressive-planning rules.
// All other Happening kinds continue through HappeningSlot.Validate and retain
// their existing required schedule behavior.
func (v *HappeningBase) validateEventHappeningBase() error {
	spec, recurrence, err := eventHappeningSpecAndRecurrence(v, "")
	if err != nil {
		return err
	}
	if err = spec.Validate(); err != nil {
		return err
	}
	switch v.Type {
	case HappeningTypeSingle:
		if recurrence != nil {
			return fmt.Errorf("single Event Happening must not have recurrence")
		}
	case HappeningTypeRecurring:
		if recurrence == nil {
			return fmt.Errorf("recurring Event Happening requires canonical recurrence")
		}
		if err = recurrence.Validate(); err != nil {
			return err
		}
		if spec.Date != "" || spec.Time != "" || spec.UTCOffset != "" ||
			spec.EndDate != "" || spec.EndTime != "" || spec.EndUTCOffset != "" ||
			spec.DurationMinutes != 0 {
			return fmt.Errorf("recurring Event Happening must use Calendarius recurrence instead of a concrete schedule")
		}
	default:
		return fmt.Errorf("unsupported Event Happening type %q", v.Type)
	}
	return nil
}

// eventHappeningSpecAndRecurrence projects the canonical Happening DBO fields
// used by the public Event facade. It rejects slot data that the finite Event
// projection cannot represent rather than silently redacting it.
func (v *HappeningDbo) eventHappeningSpecAndRecurrence() (
	calendariusmodels.EventHappeningSpec,
	*calendariusmodels.EventHappeningRecurrence,
	error,
) {
	return eventHappeningSpecAndRecurrence(&v.HappeningBase, v.Description)
}

// EventHappeningSpecAndRecurrence returns the public plan derived from the
// canonical Happening fields. Callers still validate the complete projection,
// including identity, version, prices and Linkage hierarchy.
func (v *HappeningDbo) EventHappeningSpecAndRecurrence() (
	calendariusmodels.EventHappeningSpec,
	*calendariusmodels.EventHappeningRecurrence,
	error,
) {
	return v.eventHappeningSpecAndRecurrence()
}

func eventHappeningSpecAndRecurrence(
	v *HappeningBase,
	description string,
) (
	spec calendariusmodels.EventHappeningSpec,
	recurrence *calendariusmodels.EventHappeningRecurrence,
	err error,
) {
	spec.Title = v.Title
	spec.Description = description
	if len(v.Slots) == 0 {
		if v.Type == HappeningTypeRecurring {
			return spec, nil, fmt.Errorf("recurring Event Happening requires one yearly slot")
		}
		return spec, nil, nil
	}
	if len(v.Slots) != 1 {
		return spec, nil, fmt.Errorf("event Happening requires at most one canonical slot, got %d", len(v.Slots))
	}
	var slotID string
	var slot *HappeningSlot
	for slotID, slot = range v.Slots {
	}
	if strings.TrimSpace(slotID) == "" || slot == nil {
		return spec, nil, fmt.Errorf("event Happening slot ID and value are required")
	}
	if len(slot.Related) != 0 {
		return spec, nil, fmt.Errorf("event Happening slot-level related items cannot be projected")
	}
	if slot.Pricing != nil {
		return spec, nil, fmt.Errorf("event Happening slot-level pricing cannot be projected; use canonical Happening prices")
	}
	if len(slot.Weekdays) != 0 || len(slot.Weeks) != 0 {
		return spec, nil, fmt.Errorf("event Happening slot cannot use weekday or monthly-week expansion")
	}
	for i, location := range slot.Locations {
		if location.Type != "physical" || spec.Location != "" {
			return spec, nil, fmt.Errorf("event Happening locations[%d] must be the sole physical location", i)
		}
		spec.Location = location.Title
	}
	spec.Date = slot.Start.Date
	spec.Time = slot.Start.Time
	spec.TimeZone = slot.TimeZone
	spec.UTCOffset = slot.UTCOffset
	spec.EndDate = slot.End.Date
	spec.EndTime = slot.End.Time
	spec.EndUTCOffset = slot.EndUTCOffset
	spec.DurationMinutes = slot.DurationInMinutes

	switch v.Type {
	case HappeningTypeSingle:
		if slotID != EventHappeningSingleSlotID {
			return spec, nil, fmt.Errorf("single Event Happening slot ID=%q, want %q", slotID, EventHappeningSingleSlotID)
		}
		if slot.Repeats != RepeatPeriodOnce {
			return spec, nil, fmt.Errorf("single Event Happening slot repeats=%q, want %q", slot.Repeats, RepeatPeriodOnce)
		}
	case HappeningTypeRecurring:
		if slotID != EventHappeningYearlySlotID {
			return spec, nil, fmt.Errorf("recurring Event Happening slot ID=%q, want %q", slotID, EventHappeningYearlySlotID)
		}
		if !eventHappeningRecurringRepeats[slot.Repeats] {
			return spec, nil, fmt.Errorf("recurring Event Happening slot repeats=%q, want one of weekly, fortnightly, monthly, or yearly", slot.Repeats)
		}
		recurrence = &calendariusmodels.EventHappeningRecurrence{Repeats: slot.Repeats}
	default:
		return spec, nil, fmt.Errorf("unsupported Event Happening type %q", v.Type)
	}
	return spec, recurrence, nil
}

// ApplyEventHappeningPlan writes the public Event plan into the canonical
// Happening title, description, dates index, physical location and slot fields.
// Linkage and Happening-owned prices are deliberately untouched.
func (v *HappeningDbo) ApplyEventHappeningPlan(
	eventType calendariusmodels.EventHappeningType,
	recurrence *calendariusmodels.EventHappeningRecurrence,
	spec calendariusmodels.EventHappeningSpec,
) error {
	v.Type = string(eventType)
	v.Kind = HappeningKindEvent
	v.Title = spec.Title
	v.Description = spec.Description

	needsSlot := eventType == calendariusmodels.EventHappeningTypeRecurring ||
		spec.Date != "" || spec.Time != "" || spec.TimeZone != "" || spec.UTCOffset != "" ||
		spec.EndDate != "" || spec.EndTime != "" || spec.EndUTCOffset != "" ||
		spec.Location != "" || spec.DurationMinutes != 0
	if !needsSlot {
		v.Slots = nil
	} else {
		repeats := RepeatPeriodOnce
		slotID := EventHappeningSingleSlotID
		if eventType == calendariusmodels.EventHappeningTypeRecurring {
			if recurrence == nil {
				return fmt.Errorf("recurring Event Happening requires recurrence")
			}
			repeats = recurrence.Repeats
			slotID = EventHappeningYearlySlotID
		}
		slot := &HappeningSlot{
			HappeningSlotTiming: HappeningSlotTiming{
				Timing: Timing{
					Start:             DateTime{Date: spec.Date, Time: spec.Time},
					End:               DateTime{Date: spec.EndDate, Time: spec.EndTime},
					DurationInMinutes: spec.DurationMinutes,
					TimeZone:          spec.TimeZone,
					UTCOffset:         spec.UTCOffset,
					EndUTCOffset:      spec.EndUTCOffset,
				},
				Repeats: repeats,
			},
		}
		if spec.Location != "" {
			slot.Locations = []Location{{Type: "physical", Title: spec.Location}}
		}
		v.Slots = map[string]*HappeningSlot{slotID: slot}
	}
	v.Dates = eventHappeningDates(spec)
	v.DateMin = ""
	v.DateMax = ""
	for _, date := range v.Dates {
		if v.DateMin == "" || date < v.DateMin {
			v.DateMin = date
		}
		if date > v.DateMax {
			v.DateMax = date
		}
	}
	return nil
}

func eventHappeningDates(spec calendariusmodels.EventHappeningSpec) []string {
	dates := make([]string, 0, 2)
	if spec.Date != "" {
		dates = append(dates, spec.Date)
	}
	if spec.EndDate != "" && spec.EndDate != spec.Date {
		dates = append(dates, spec.EndDate)
	}
	slices.Sort(dates)
	return dates
}

func (v WithHappeningPrices) eventHappeningPricesProjection() calendariusmodels.WithHappeningPrices {
	result := calendariusmodels.WithHappeningPrices{
		Prices: make([]*calendariusmodels.HappeningPrice, len(v.Prices)),
	}
	for i, price := range v.Prices {
		if price == nil {
			continue
		}
		result.Prices[i] = &calendariusmodels.HappeningPrice{
			ID: price.ID,
			Term: calendariusmodels.Term{
				Unit:   calendariusmodels.TermUnit(price.Term.Unit),
				Length: price.Term.Length,
			},
			Amount:          price.Amount,
			ExpenseQuantity: price.ExpenseQuantity,
		}
	}
	return result
}

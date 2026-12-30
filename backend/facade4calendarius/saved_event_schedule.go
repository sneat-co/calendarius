package facade4calendarius

import (
	"encoding/json"
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
)

// savedEventSchedule isolates the canonical schedule from mutable contact
// links and prices. The exact reviewed record is checked separately.
type savedEventSchedule struct {
	Kind   dbo4calendarius.HappeningKind
	SlotID string
	Timing dbo4calendarius.HappeningSlotTiming
}

func (s savedEventSchedule) fingerprint() string {
	// The schedule representation contains only scalar fields and slices of
	// scalars, which JSON can always encode.
	encoded, _ := json.Marshal(s)
	return savedEventFingerprint(encoded)
}

func savedEventScheduleOf(event *dbo4calendarius.HappeningDbo) (savedEventSchedule, error) {
	if event.Type != dbo4calendarius.HappeningTypeSingle || event.Status != dbo4calendarius.HappeningStatusActive || event.Cancellation != nil ||
		event.SourceLinkedDateTask != nil || len(event.Ext) != 0 || !event.Adjustments.IsEmpty() ||
		(event.Kind != "" && event.Kind != dbo4calendarius.HappeningKindEvent) {
		return savedEventSchedule{}, ErrSavedEventUnavailable
	}
	for slotID, slot := range event.Slots {
		if len(event.Slots) != 1 || slot == nil || !validSavedEventItemID(slotID) || !validSavedEventScheduleTiming(slot.HappeningSlotTiming) {
			return savedEventSchedule{}, ErrSavedEventUnavailable
		}
		return savedEventSchedule{Kind: event.Kind, SlotID: slotID, Timing: slot.HappeningSlotTiming}, nil
	}
	return savedEventSchedule{}, ErrSavedEventUnavailable
}

func validSavedEventScheduleTiming(timing dbo4calendarius.HappeningSlotTiming) bool {
	const localMinute = "2006-01-02 15:04"
	if timing.Repeats != dbo4calendarius.RepeatPeriodOnce || len(timing.Weeks) != 0 ||
		timing.Validate() != nil || timing.TimeZone == "" || timing.TimeZone == "Local" {
		return false
	}
	zone, err := time.LoadLocation(timing.TimeZone)
	if err != nil {
		return false
	}
	startText := timing.Start.Date + " " + timing.Start.Time
	start, err := time.ParseInLocation(localMinute, startText, zone)
	if err != nil || start.Year() < 1900 || start.Format(localMinute) != startText {
		return false
	}
	endDate := timing.End.Date
	if endDate == "" {
		endDate = timing.Start.Date
		if timing.End.Time < timing.Start.Time {
			endDate = start.AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
	endText := endDate + " " + timing.End.Time
	end, err := time.ParseInLocation(localMinute, endText, zone)
	return err == nil && end.After(start) && end.Format(localMinute) == endText
}

func canAddSavedEventCost(event *dbo4calendarius.HappeningDbo, schedule savedEventSchedule) bool {
	return event.PriceRevision == 0 && len(event.Prices) == 0 && event.Slots[schedule.SlotID].Pricing == nil
}

package facade4calendarius

import (
	"fmt"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
)

// defaultSlotDurationMinutes is the duration applied to a one-time ("once") slot
// that has a start time but neither an explicit end time nor a duration. It
// mirrors the calendar UI's default duration so callers that only know "when it
// starts" (e.g. eventus events) can create a happening without inventing an end
// time of their own.
const defaultSlotDurationMinutes = dbo4calendarius.DefaultSlotDurationMinutes

// fillOnceSlotEnds derives the end time of every "once" slot that has a start
// time but no end time, from the slot's DurationInMinutes (defaulting to
// defaultSlotDurationMinutes). It is a no-op for slots that already carry an end
// time, for non-"once" slots, and for slots without a start time. The end is
// clamped to 23:59 on the same day rather than spilling past midnight.
//
// This lets the deduction live in one server-authoritative place (the facade)
// instead of every caller re-deriving it; the validator still requires an end
// time for "once" slots, so this runs before validation.
func fillOnceSlotEnds(request dto4calendarius.CreateHappeningRequest) {
	if request.Happening == nil {
		return
	}
	// Canonical Event Happenings retain an explicit duration, or a zero value
	// that selects the documented 60-minute Event default. Synthesizing an end
	// here would create a forbidden end+duration pair and cannot safely choose a
	// DST offset; the Event validator governs that contract instead.
	if request.Happening.Kind == dbo4calendarius.HappeningKindEvent {
		return
	}
	for _, slot := range request.Happening.Slots {
		if slot == nil {
			continue
		}
		if slot.Repeats != dbo4calendarius.RepeatPeriodOnce {
			continue
		}
		if slot.Start.Time == "" || slot.End.Time != "" {
			continue
		}
		duration := slot.DurationInMinutes
		if duration <= 0 {
			duration = defaultSlotDurationMinutes
		}
		slot.End.Time = endTimeFromStart(slot.Start.Time, duration)
	}
}

// endTimeFromStart returns start ("HH:MM") plus durationMinutes as "HH:MM",
// clamped to "23:59" if it would reach or pass midnight. start is assumed valid
// (the validator enforces HH:MM); a malformed start is returned unchanged-safe
// by yielding "23:59".
func endTimeFromStart(start string, durationMinutes int) string {
	var h, m int
	if _, err := fmt.Sscanf(start, "%2d:%2d", &h, &m); err != nil {
		return "23:59"
	}
	total := h*60 + m + durationMinutes
	if total >= 24*60 {
		total = 24*60 - 1
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

package facade4calendarius

import (
	"testing"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
)

func onceSlot(startTime, endTime string, duration int) *dbo4calendarius.HappeningSlot {
	return &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start:             dbo4calendarius.DateTime{Date: "2026-01-02", Time: startTime},
				End:               dbo4calendarius.DateTime{Time: endTime},
				DurationInMinutes: duration,
			},
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
	}
}

func requestWith(slot *dbo4calendarius.HappeningSlot) dto4calendarius.CreateHappeningRequest {
	return dto4calendarius.CreateHappeningRequest{
		Happening: &dbo4calendarius.HappeningBrief{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type:  dbo4calendarius.HappeningTypeSingle,
				Slots: map[string]*dbo4calendarius.HappeningSlot{"s1": slot},
			},
		},
	}
}

func TestFillOnceSlotEnds(t *testing.T) {
	t.Run("default 60m when no end and no duration", func(t *testing.T) {
		s := onceSlot("10:00", "", 0)
		fillOnceSlotEnds(requestWith(s))
		if s.End.Time != "11:00" {
			t.Fatalf("want end 11:00, got %q", s.End.Time)
		}
	})

	t.Run("uses explicit duration", func(t *testing.T) {
		s := onceSlot("10:00", "", 90)
		fillOnceSlotEnds(requestWith(s))
		if s.End.Time != "11:30" {
			t.Fatalf("want end 11:30, got %q", s.End.Time)
		}
	})

	t.Run("no-op when end already set", func(t *testing.T) {
		s := onceSlot("10:00", "12:34", 0)
		fillOnceSlotEnds(requestWith(s))
		if s.End.Time != "12:34" {
			t.Fatalf("want end unchanged 12:34, got %q", s.End.Time)
		}
	})

	t.Run("no-op when no start time", func(t *testing.T) {
		s := onceSlot("", "", 0)
		fillOnceSlotEnds(requestWith(s))
		if s.End.Time != "" {
			t.Fatalf("want end empty, got %q", s.End.Time)
		}
	})

	t.Run("no-op for non-once slot", func(t *testing.T) {
		s := onceSlot("10:00", "", 0)
		s.Repeats = dbo4calendarius.RepeatPeriodWeekly
		fillOnceSlotEnds(requestWith(s))
		if s.End.Time != "" {
			t.Fatalf("want end empty for weekly, got %q", s.End.Time)
		}
	})

	t.Run("canonical Event retains duration instead of synthesizing an end", func(t *testing.T) {
		s := onceSlot("10:00", "", 90)
		request := requestWith(s)
		request.Happening.Kind = dbo4calendarius.HappeningKindEvent
		fillOnceSlotEnds(request)
		if s.End.Time != "" || s.DurationInMinutes != 90 {
			t.Fatalf("want Event duration retained without end, got end=%q duration=%d", s.End.Time, s.DurationInMinutes)
		}
	})

	t.Run("clamps past midnight to 23:59", func(t *testing.T) {
		s := onceSlot("23:30", "", 60)
		fillOnceSlotEnds(requestWith(s))
		if s.End.Time != "23:59" {
			t.Fatalf("want clamped end 23:59, got %q", s.End.Time)
		}
	})

	t.Run("nil happening is a no-op", func(t *testing.T) {
		fillOnceSlotEnds(dto4calendarius.CreateHappeningRequest{})
	})

	t.Run("nil slot is skipped", func(t *testing.T) {
		req := requestWith(nil)
		fillOnceSlotEnds(req)
	})

	t.Run("malformed start yields 23:59", func(t *testing.T) {
		if got := endTimeFromStart("invalid", 60); got != "23:59" {
			t.Fatalf("want 23:59, got %q", got)
		}
	})
}

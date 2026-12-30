package facade4calendarius

import (
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"github.com/stretchr/testify/require"
)

func TestCalendarFileFirstOccurrence(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, zone)
	s := agendaSlot{eventID: "a", slotID: "s1", HappeningSlot: new(dbo4calendarius.HappeningSlot), zone: zone}
	s.Start.Time = "01:30"
	s.DurationInMinutes = 60
	s.Repeats = "weekly"
	s.Weekdays = []string{"su"}
	require.False(t, s.indexedMove("2026-01-04", nil))
	events, problem := s.exportWeekly(icalendar.Event{UID: "a"}, "", nil, nil, now)
	require.Empty(t, problem)
	require.Equal(t, events[0].Start.Format("15:04"), events[0].End.Format("15:04"))
	data, ok := icalendar.Encode(events, now)
	require.True(t, ok)
	require.Contains(t, data, "DURATION:PT3600S")
	require.NotContains(t, data, "DTEND")
	s.zone = time.UTC
	s.Start.Time = "25:00"
	_, problem = s.exportWeekly(icalendar.Event{}, "", nil, nil, now)
	require.NotEmpty(t, problem)
	s.Start.Time = "09:00"
	s.Weekdays = []string{"mo"}
	prior := "2026-10-26"
	move := new(dbo4calendarius.HappeningSlot)
	move.Start = dbo4calendarius.DateTime{Date: "2026-11-02", Time: "09:00"}
	move.End = dbo4calendarius.DateTime{Date: "2026-11-02", Time: "10:00"}
	move.TimeZone = "UTC"
	move.DurationInMinutes = 60
	days := exportDays{prior: {HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{"a": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": {Adjustment: move}}}}}}
	_, problem = s.exportWeekly(icalendar.Event{}, "", nil, days, now)
	require.Contains(t, problem, "earlier occurrence")
	one, problem := s.exportWeekly(icalendar.Event{}, prior, nil, days, now)
	require.Empty(t, problem)
	require.Equal(t, "2026-11-02", one[0].Start.Format(time.DateOnly))
	move.Start.Date = "2026-10-28"
	move.End.Date = move.Start.Date
	_, problem = s.exportWeekly(icalendar.Event{}, "", nil, days, now)
	require.Empty(t, problem)
}

func TestCalendarMovedFold(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	const original = "2026-11-01"
	slot := &dbo4calendarius.HappeningSlot{}
	slot.Repeats, slot.Weekdays, slot.TimeZone = "weekly", []string{"su"}, zone.String()
	slot.Start = dbo4calendarius.DateTime{Date: "2026-10-25", Time: "09:00"}
	slot.End.Date, slot.DurationInMinutes = "2026-11-08", 120
	s := agendaSlot{eventID: "e", slotID: "s1", zone: zone, HappeningSlot: slot, dates: []string{original}}
	change := *slot
	change.Start = dbo4calendarius.DateTime{Date: original, Time: "00:30"}
	change.End = dbo4calendarius.DateTime{Time: "01:30"}
	days := exportDays{original: {HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{"e": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": {Adjustment: &change}}}}}}
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for _, scope := range []string{original, ""} {
		events, problem := s.exportWeekly(icalendar.Event{UID: "uid", Title: "Practice"}, scope, nil, days, now)
		require.Empty(t, problem)
		body, ok := icalendar.Encode(events, now)
		require.True(t, ok)
		require.Contains(t, body, "DTSTART:20261101T043000Z")
		require.Contains(t, body, "DTEND:20261101T063000Z")
		if scope == "" {
			require.Contains(t, body, "RECURRENCE-ID;TZID=America/New_York:20261101T090000")
		}
	}
	a := agendaInZone(dto4calendarius.AgendaRequest{From: original, To: original}, zone, zone.String())
	a.publishing = true
	a.addWeekly(s, nil, days)
	events, err := a.forPublication(feedSelection{SpaceID: "family"})
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, 2*time.Hour, events[0].End.Sub(events[0].Start))
	change.DurationInMinutes = 0
	_, end, reason := s.occurrence(original, &change)
	require.Equal(t, agendaPlaced, reason)
	require.Equal(t, "2026-11-01T05:30:00Z", end.UTC().Format(time.RFC3339))
}

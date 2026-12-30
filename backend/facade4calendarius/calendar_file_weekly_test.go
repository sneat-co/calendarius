package facade4calendarius

import (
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
	move.Start.Date = "2026-11-02"
	days := exportDays{prior: {HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{"a": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": {Adjustment: move}}}}}}
	_, problem = s.exportWeekly(icalendar.Event{}, "", nil, days, now)
	require.Contains(t, problem, "earlier occurrence")
	one, problem := s.exportWeekly(icalendar.Event{}, prior, nil, days, now)
	require.Empty(t, problem)
	require.Equal(t, "2026-11-02", one[0].Start.Format(time.DateOnly))
	move.Start.Date = "2026-10-28"
	_, problem = s.exportWeekly(icalendar.Event{}, "", nil, days, now)
	require.Empty(t, problem)
}

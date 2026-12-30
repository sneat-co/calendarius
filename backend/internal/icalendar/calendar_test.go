package icalendar

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEncode(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	event := func(name string) Event {
		zone, err := time.LoadLocation(name)
		require.NoError(t, err)
		return Event{UID: UID("s", "h", name, ""), Title: "Gym", Weekdays: []string{"th"}, Start: now.In(zone), End: now.Add(time.Hour).In(zone)}
	}
	a, b, c := event("Europe/Dublin"), event("America/New_York"), event("UTC")
	a.Title = strings.Repeat("🎻", 27)
	a.Excluded = []time.Time{a.Start}
	moved := Event{UID: a.UID, Title: "Other", RecurrenceID: a.Start, Start: a.Start.Add(time.Hour), End: a.End.Add(time.Hour)}
	allDay := Event{UID: UID("s", "h", "d", ""), AllDay: true, Start: now, End: now.AddDate(0, 0, 1)}
	a.Until = now.AddDate(1, 0, 0)
	later := a
	later.Until = now.AddDate(2, 0, 0)
	content, ok := Encode([]Event{a, later, b, c, moved, allDay}, now)
	require.True(t, ok)
	for _, line := range []string{"TZID:Europe/Dublin", "TZOFFSETFROM:-0500", "TZOFFSETTO:+0100", "BYDAY=2SU", "DTSTART:20260101T090000Z", "SEQUENCE:0"} {
		require.Contains(t, content, line)
	}
	a.Until = time.Time{}
	content, ok = Encode([]Event{later, a}, now)
	require.True(t, ok)
	require.Contains(t, content, "BYDAY=-1SU")
	bad := event("Africa/Casablanca")
	_, ok = Encode([]Event{bad}, now)
	require.False(t, ok)
	bad.Start = now.In(time.FixedZone("zone\r\nbroken", 0))
	_, ok = Encode([]Event{bad}, now)
	require.False(t, ok)
	bad.Start = now.In(time.FixedZone("fixed", 3600))
	_, ok = Encode([]Event{bad}, now)
	require.True(t, ok)
	require.NotEqual(t, UID("a", "b/c", "d", ""), UID("a/b", "c", "d", ""))
	require.Equal(t, "a\\,b\\;c\\\\d\\ne", safeText("a,b;c\\d\r\ne\x00"))
}

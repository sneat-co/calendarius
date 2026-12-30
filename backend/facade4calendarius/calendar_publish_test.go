package facade4calendarius

import (
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestInvalidPublicationNeverReturnsPartialCalendar(t *testing.T) {
	item := agendaItem{AgendaEvent: dto4calendarius.AgendaEvent{EventID: "x", Status: dto4calendarius.AgendaStatusActive, AllDay: true, Start: "2026-03-08", End: "2026-03-08"}}
	sel := feedSelection{SpaceID: "s"}
	events, err := publicationEvents([]agendaItem{item, item}, sel)
	require.Error(t, err)
	require.Nil(t, events)
	item.Start = "bad"
	_, err = publicationEvents([]agendaItem{item}, sel)
	require.Error(t, err)
	p := &privateSettings{calendarSettings: calendarSettings{Feeds: make([]feedSelection, 11)}}
	require.ErrorIs(t, (CalendarConnections{}).save(t.Context(), nil, p), errCalendarLimit)
}

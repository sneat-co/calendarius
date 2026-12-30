package facade4calendarius

import (
	"context"
	"fmt"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"time"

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

type calendarOversizeReader struct{ dal.ReadTransaction }

func (calendarOversizeReader) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return dal.NewRecordsReader([]record.Record{dbo4calendarius.NewHappeningEntry("family", "sport").Record}), nil
}

type calendarBrokenReader struct{ dal.ReadTransaction }

func (calendarBrokenReader) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return dal.NewRecordsReader(nil), nil
}
func TestIncompleteSnapshots(t *testing.T) {
	a, _ := newAgenda(dto4calendarius.AgendaRequest{From: "2026-03-08", To: "2026-03-09"}, "UTC")
	require.NoError(t, a.publicationSingles(t.Context(), calendarOversizeReader{}, "family", nil, 0))
	require.True(t, a.limited)
	require.Error(t, a.publicationSingles(t.Context(), calendarBrokenReader{}, "family", nil, 2))
	_, problem := a.forPublication(feedSelection{})
	require.Error(t, problem)
	a.limited = false
	for i := range 101 {
		a.items = append(a.items, agendaItem{AgendaEvent: dto4calendarius.AgendaEvent{Status: dto4calendarius.AgendaStatusActive, EventID: fmt.Sprint(i)}})
	}
	outPage := dto4calendarius.CalendarConnections{}
	a.addUnreadable("one", "Lesson", "2026-03-08", agendaBadLength)
	a.addUnreadable("two", "Lesson", "2026-03-09", agendaBadLength)
	a.preview(&outPage, []string{"100"}, time.Now())
	require.Equal(t, "100", outPage.Choices[0].ID)
	require.Len(t, outPage.Warnings, 2)
	require.Contains(t, outPage.Warnings[0], "2026-03-08")
	require.Len(t, outPage.Choices, 100)
	require.True(t, outPage.More)
	last := dto4calendarius.CalendarConnections{Offset: 100}
	a.preview(&last, []string{"100"}, time.Now())
	require.Len(t, last.Choices, 1)
	require.False(t, last.More)
	out, err := encodeSnapshot(nil, time.Now(), func([]icalendar.Event, time.Time) (string, bool) { return "partial", false })
	require.Error(t, err)
	require.Empty(t, out)
}

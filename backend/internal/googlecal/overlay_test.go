package googlecal

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	cal "google.golang.org/api/calendar/v3"
)

func TestPrivateCatalog(t *testing.T) {
	for _, mode := range []string{"ok", "loop", "denied"} {
		seen := 0
		s := service(t, func(r *http.Request) (*http.Response, error) {
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "100", r.URL.Query().Get("maxResults"))
			seen++
			if mode == "denied" {
				return apiError(401, "gone")
			}
			page := cal.CalendarList{Items: []*cal.CalendarListEntry{
				{Id: "managed", AccessRole: "owner"},
				{Id: "gone", Deleted: true},
				{Id: "foreign", AccessRole: "reader", Description: destination().description()},
				{Id: "subscription@import.calendar.google.com", AccessRole: "reader"},
				{Id: "busy", AccessRole: "freeBusyReader"},
				{Id: "school", AccessRole: "reader", Summary: "School"},
				{Id: "work", AccessRole: "owner", SummaryOverride: "Mine"},
				{Id: "family", AccessRole: "writer"},
			}}
			if seen == 1 || mode == "loop" {
				page.NextPageToken = "p"
			}
			return response(200, page)
		})
		sources, err := Catalog(t.Context(), s, "grant", "managed")
		if mode != "ok" {
			require.Error(t, err)
			require.Nil(t, sources)
			continue
		}
		require.NoError(t, err)
		require.Len(t, sources, 3)
		for key, src := range sources {
			require.Len(t, key, 64)
			require.NotEqual(t, src.ID, key)
			require.Contains(t, []string{"School", "Mine", "family"}, src.Label)
		}
	}
}
func TestPrivateOverlay(t *testing.T) {
	z, err := time.LoadLocation("Europe/Dublin")
	require.NoError(t, err)
	from := time.Date(2026, 3, 29, 0, 0, 0, 0, z)
	to := from.AddDate(0, 0, 1)
	src := Source{ID: "work"}
	for _, mode := range []string{"busy", "titles", "denied", "access", "loop", "duplicate", "broken", "badDate", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			titles := mode == "titles"
			s := service(t, func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "GET", r.Method)
				q := r.URL.Query()
				require.Equal(t, "true", q.Get("singleEvents"))
				require.Equal(t, "2026-03-30T00:00:00+01:00", q.Get("timeMax"))
				require.Equal(t, titles, strings.Contains(q.Get("fields"), "summary"))
				if mode == "access" {
					return response(200, cal.Events{AccessRole: "freeBusyReader"})
				}
				page := cal.Events{AccessRole: "reader", NextPageToken: "p", Items: []*cal.Event{
					{Id: "unavailable", Status: "cancelled"}, {Id: "managed", ICalUID: "test@sneat.app"},
					{Id: "private", RecurringEventId: "series", OriginalStartTime: instant(from, false), Summary: "Do not share", Start: instant(from.Add(time.Hour), false), End: instant(from.Add(2*time.Hour), false)},
				}}
				if q.Get("pageToken") != "" {
					allDay := &cal.Event{Id: "day", Start: instant(from, true), End: instant(to, true)}
					page.Items = []*cal.Event{allDay}
					page.NextPageToken = ""
					switch mode {
					case "denied":
						return apiError(401, "gone")
					case "loop":
						page.NextPageToken = "p"
					case "duplicate":
						allDay.Id = "private"
					case "broken":
						allDay.End = nil
					case "badDate":
						allDay.End = instant(from, true)
					case "overflow":
						for i := range 99 {
							e := *allDay
							e.Id = fmt.Sprint(i)
							page.Items = append(page.Items, &e)
						}
					}
				}
				return response(200, page)
			})
			rows, err := src.Visible(t.Context(), s, from, to, titles, &Page{Limit: 100})
			if mode != "busy" && !titles {
				require.Error(t, err)
				require.Nil(t, rows)
				return
			}
			require.NoError(t, err)
			require.Len(t, rows, 2)
			require.Equal(t, "2026-03-29T02:00:00+01:00", rows[0].Display.Start)
			require.Equal(t, "2026-03-30", rows[1].Display.End)
			if titles {
				require.Equal(t, "Do not share", rows[0].Display.Title)
				require.Equal(t, "private", rows[0].ID)
			} else {
				require.Empty(t, rows[0].ID)
				require.Equal(t, "Busy", rows[0].Display.Title)
			}
		})
	}
}

func TestDateOnlyAndOpenEvents(t *testing.T) {
	start := sample().Start
	src := Source{ID: "test"}
	s := service(t, func(r *http.Request) (*http.Response, error) {
		return response(200, cal.Events{AccessRole: "reader", Items: []*cal.Event{
			{Id: "y", Start: instant(start.AddDate(0, 0, -1), true), End: instant(start, true)},
			{Id: "z", Start: instant(start, false), End: instant(start, false), Transparency: "transparent"},
			{Id: "u", RecurringEventId: "s", Start: instant(start, false), EndTimeUnspecified: true},
		}})
	})
	events, err := src.Visible(t.Context(), s, start, start.AddDate(0, 0, 1), false, &Page{Limit: 100})
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, "Free", events[0].Display.Title)
	require.Empty(t, events[1].Display.End)
}

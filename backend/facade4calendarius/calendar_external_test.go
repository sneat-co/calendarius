package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
	cal "google.golang.org/api/calendar/v3"
)

type overlayProvider struct {
	*googleEnv
}

func (p overlayProvider) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/calendarList") {
		if p.fail == "list" {
			return nil, errors.New("offline")
		}
		page := cal.CalendarList{Items: []*cal.CalendarListEntry{{Id: "work", Summary: "Work", AccessRole: "reader"}, {Id: "managed@example.com", Description: "Managed by Sneat App · marker", AccessRole: "owner"}}}
		if p.fail != "missing" {
			page.Items = append(page.Items, &cal.CalendarListEntry{Id: "family", Summary: "Family", AccessRole: "owner"})
		}
		return googleResponse(page)
	}
	if strings.HasSuffix(r.URL.Path, "/events") {
		if p.fail == "family" && strings.Contains(r.URL.Path, "/family/") {
			return nil, errors.New("offline")
		}
		title := "Personal"
		if strings.Contains(r.URL.Path, "/work/") {
			title = "Work private"
		}
		if p.fail == "page" && title == "Personal" && r.URL.Query().Get("pageToken") == "" {
			page := cal.Events{AccessRole: "reader", NextPageToken: "continue"}
			for i := range 50 {
				page.Items = append(page.Items, &cal.Event{Id: fmt.Sprint(i), Start: &cal.EventDateTime{Date: "2026-03-08"}, End: &cal.EventDateTime{Date: "2026-03-09"}})
			}
			return googleResponse(page)
		}
		return googleResponse(cal.Events{AccessRole: "reader", Items: []*cal.Event{
			{Id: "event", Summary: title, Start: &cal.EventDateTime{Date: "2026-03-08"}, End: &cal.EventDateTime{Date: "2026-03-09"}},
		}})
	}
	return p.googleEnv.RoundTrip(r)
}
func TestPrivateCalendars(t *testing.T) {
	g := newGoogleEnv(t)
	g.c.Google.Transport = overlayProvider{g}
	r := dto4calendarius.ExternalCalendarCommand{SpaceRequest: g.cmd.SpaceRequest, ConnectionID: "test"}
	run := func(action string, success bool) dto4calendarius.ExternalView {
		t.Helper()
		r.Action = action
		v, err := g.c.External(g.user, r)
		if success {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
			require.Zero(t, v)
		}
		return v
	}
	run("unknown", false)
	run("catalog", false)
	g.begin("begin_read")
	r.ConnectionID = g.must("finish").Status.ID
	for _, fail := range []string{"list", "refresh"} {
		g.fail = fail
		run("catalog", false)
	}
	g.fail = ""
	g.db.writes = 0
	v := run("catalog", true)
	require.Len(t, v.Calendars, 2)
	require.Equal(t, "Family", v.Calendars[0].Label)
	r.Days = 1
	require.True(t, run("events", true).EmptySelection)
	r.Selection = []dto4calendarius.ExternalChoice{{Key: strings.Repeat("a", 64)}}
	run("select", false)
	require.Zero(t, g.db.writes)
	r.Selection = []dto4calendarius.ExternalChoice{{Key: v.Calendars[1].Key}, {Key: v.Calendars[0].Key, Titles: true}}
	result := run("select", true)
	require.Equal(t, 1, g.db.writes)
	run("events", false)
	r.ConnectionID = result.ConnectionID
	require.NotEmpty(t, run("events", true).Date)
	r.Date = "2026-03-08"
	r.Days = 7
	v = run("events", true)
	require.Equal(t, "2026-03-02", v.Date)
	require.Len(t, v.Events, 2)
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "Work private")
	require.Contains(t, string(raw), "Personal")
	require.Contains(t, string(raw), "Busy")
	require.Equal(t, r.Selection, run("catalog", true).Selection)
	g.fail = "page"
	first := run("events", true)
	require.Len(t, first.Events, 51)
	require.NotEmpty(t, first.Next)
	r.Cursor = first.Next
	g.fail = "missing"
	require.Contains(t, run("events", true).Problem, "unavailable")
	g.fail = "page"
	require.Len(t, run("events", true).Events, 1)
	r.Date = "2026-04-04"
	run("events", false)
	r.Date = "2026-03-08"
	r.Cursor = ""
	box := g.c.Cipher.(*fakeCalendarBox)
	box.fail = "overlay"
	run("events", false)
	box.fail = ""
	g.fail = "family"
	run("events", false)
	g.fail = "missing"
	require.Contains(t, run("events", true).Problem, "unavailable")
	require.Equal(t, 1, run("catalog", true).Missing)
	g.fail = ""
	require.Equal(t, 1, g.db.writes)
	g.db.failRead = func(string) error { return errors.New("db down") }
	run("catalog", false)
	g.db.failRead = nil
	g.setSpace(envSpace, func(s *dbo4spaceus.SpaceDbo) { calendarZone(s); s.Timezone.Iana = "Invalid/Zone" })
	run("events", false)
	g.setSpace(envSpace, func(s *dbo4spaceus.SpaceDbo) { calendarZone(s); s.Timezone = nil })
	require.Contains(t, run("events", true).Problem, "time zone")
	g.removeMember(envMember)
	run("catalog", false)
	bad := facade.WithSneatDBProvider(t.Context(), func(context.Context) (dal.DB, error) { return nil, errors.New("down") })
	g.user = facade.NewContextWithUserID(bad, envMember)
	run("catalog", false)
	g.c.Google = nil
	run("catalog", false)
}

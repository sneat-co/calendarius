package facade4calendarius_test

import (
	"context"
	"errors"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/stretchr/testify/require"
	cal "google.golang.org/api/calendar/v3"
)

type linkEnv struct {
	overlayProvider
	choice dto4calendarius.ExternalCalendarCommand
	r      dto4calendarius.CalendarLinkCommand
	item   cal.Event
	later  bool
}

func (p *linkEnv) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/calendars/family/events") {
		require.Equal(p.t, "GET", r.Method)
		if strings.HasSuffix(r.URL.Path, "/master") || strings.HasSuffix(r.URL.Path, "/copy-master") {
			master := p.item
			master.Id = p.item.RecurringEventId
			master.OriginalStartTime = nil
			master.RecurringEventId = ""
			master.Recurrence = []string{"RRULE:FREQ=WEEKLY;COUNT=2"}
			return googleResponse(master)
		}
		if strings.HasSuffix(r.URL.Path, "/instances") || p.later {
			next := p.item
			next.Id = "next"
			a, _ := time.Parse(time.RFC3339, p.item.Start.DateTime)
			next.Start = &cal.EventDateTime{DateTime: a.AddDate(0, 0, 7).Format(time.RFC3339)}
			next.End = &cal.EventDateTime{DateTime: a.AddDate(0, 0, 7).Add(time.Hour).Format(time.RFC3339)}
			next.OriginalStartTime = next.Start
			if !strings.HasSuffix(r.URL.Path, "/instances") {
				if strings.HasSuffix(r.URL.Path, "/events") {
					return googleResponse(cal.Events{AccessRole: "owner", Items: []*cal.Event{&next}})
				}
				return googleResponse(next)
			}
			return googleResponse(cal.Events{Items: []*cal.Event{&p.item, &next}})
		}
		if strings.HasSuffix(r.URL.Path, "/events") {
			return googleResponse(cal.Events{AccessRole: "owner", Items: []*cal.Event{&p.item}})
		}
		if p.fail == "get" {
			return nil, errors.New("offline")
		}
		return googleResponse(p.item)
	}
	if strings.Contains(r.URL.Path, "/calendars/managed@") {
		return p.googleEnv.RoundTrip(r)
	}
	return p.overlayProvider.RoundTrip(r)
}
func linkFixture(t *testing.T) *linkEnv {
	g := newGoogleEnv(t)
	p := &linkEnv{overlayProvider: overlayProvider{g}}
	today := time.Now().UTC().Format(time.DateOnly)
	p.item = cal.Event{Id: "source", Etag: "first", Status: "confirmed", Summary: "School", ICalUID: "origin", Organizer: &cal.EventOrganizer{Email: "owner@example.com"}, Start: &cal.EventDateTime{DateTime: today + "T10:00:00Z"}, End: &cal.EventDateTime{DateTime: today + "T11:00:00Z"}}
	g.c.Google.Transport = p
	g.begin("begin_read")
	p.choice = dto4calendarius.ExternalCalendarCommand{SpaceRequest: g.cmd.SpaceRequest, ConnectionID: g.must("finish").Status.ID, Action: "catalog"}
	catalog, err := g.c.External(g.user, p.choice)
	require.NoError(t, err)
	p.choice.Selection = []dto4calendarius.ExternalChoice{{Key: catalog.Calendars[0].Key, Titles: true}}
	p.choice.Action = "select"
	selected, err := g.c.External(g.user, p.choice)
	require.NoError(t, err)
	p.choice.ConnectionID = selected.ConnectionID
	p.choice.Action = "events"
	p.choice.Date = today
	p.choice.Days = 1
	g.cmd.ConnectionID = selected.ConnectionID
	p.r = dto4calendarius.CalendarLinkCommand{SpaceRequest: g.cmd.SpaceRequest, ConnectionID: selected.ConnectionID, Reference: p.visible().Reference, Scope: "one"}
	require.NotEmpty(t, p.r.Reference)
	return p
}
func (p *linkEnv) visible() dto4calendarius.ExternalEvent {
	view, err := p.c.External(p.user, p.choice)
	require.NoError(p.t, err)
	require.Len(p.t, view.Events, 1)
	return view.Events[0]
}
func (p *linkEnv) link(action string) dto4calendarius.CalendarComparison {
	p.t.Helper()
	p.r.Action = action
	result, err := p.c.Link(p.user, p.r)
	require.NoError(p.t, err, "%s", action)
	if action == "preview" || action == "manage" {
		p.r.Preview = result.Preview
	}
	return result
}
func TestManualCalendarLink(t *testing.T) {
	p := linkFixture(t)
	p.db.writes = 0
	v := p.link("preview")
	require.Equal(t, "new", v.State, v.Problem)
	require.Zero(t, p.db.writes)
	p.item.Etag = "changed"
	require.NotEmpty(t, p.link("import").Problem)
	require.Zero(t, p.db.writes)
	p.link("preview")
	imported := p.link("import")
	require.True(t, imported.Saved, imported.Problem)
	require.NotEmpty(t, imported.Target)
	writes := p.db.writes
	again := p.link("import")
	require.Equal(t, imported.Target, again.Target, again.Problem)
	require.Equal(t, writes, p.db.writes)
	require.True(t, p.visible().Recognized)
	v = p.link("preview")
	require.Equal(t, "import", v.State)
	previous := p.r
	p.r.Reference = ""
	p.r.Target = imported.Target
	require.NotEmpty(t, p.link("preview").Problem)
	p.r = previous
	p.item.RecurringEventId = "master"
	p.item.OriginalStartTime = p.item.Start
	require.False(t, p.visible().Recognized)
	p.item.RecurringEventId = ""
	p.item.OriginalStartTime = nil
	require.True(t, v.Suppressed)
	p.r.Title, p.r.Time = "keep", "keep"
	require.True(t, p.link("link").Saved)
	p.item.Summary = "Updated"
	p.item.Start.DateTime = p.choice.Date + "T10:30:00Z"
	v = p.link("preview")
	require.Equal(t, "link", v.State)
	require.Equal(t, []string{"title", "time"}, v.SourceChanges)
	require.Empty(t, v.NativeChanges)
	p.r.Title = "source"
	updated := p.link("apply")
	require.True(t, updated.Saved)
	require.Equal(t, "Updated", updated.Native.Title)
	require.Contains(t, updated.Native.Start, "10:00")
	p.link("preview")
	require.True(t, p.link("unlink").Saved)
	v = p.link("preview")
	require.True(t, v.Suppressed)
	require.Equal(t, "ended", v.State)
	require.True(t, p.link("publish").Saved)
	require.False(t, p.link("preview").Suppressed)
	require.True(t, p.link("suppress").Saved)
	p.link("preview")
	require.True(t, p.link("link").Saved)
	p.r.Reference = ""
	p.r.ConnectionID = ""
	p.r.Target = "unavailable"
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Target = imported.Target
	require.Equal(t, "link", p.link("preview").State)
	p.item.Status = "cancelled"
	require.True(t, p.link("preview").Source.Cancelled)
	require.NotEmpty(t, p.link("apply").Problem)
	p.r.Cancellation = "keep"
	require.True(t, p.link("apply").Saved)
	p.link("preview")
	p.r.Cancellation = "cancel"
	require.True(t, p.link("apply").Saved)
	require.True(t, p.link("apply").Saved)
	require.NotEmpty(t, p.link("preview").Problem)
}
func TestChangedGroupingAfterReload(t *testing.T) {
	p := linkFixture(t)
	p.link("preview")
	imported := p.link("import")
	require.True(t, imported.Saved)
	writes := p.db.writes
	p.item.ICalUID = "changed"
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Reference = p.visible().Reference
	require.NotEmpty(t, p.link("preview").Problem)
	p.item.ICalUID = "origin"
	p.item.Organizer.Email = "changed@example.com"
	p.r.Reference = p.visible().Reference
	require.NotEmpty(t, p.link("preview").Problem)
	require.Equal(t, writes, p.db.writes)
	p.item.Organizer.Email = "owner@example.com"
	p.item.Id = "other-copy"
	p.r.Reference = p.visible().Reference
	p.r.Target = imported.Target
	require.Equal(t, "candidate", p.link("preview").State)
	require.True(t, p.link("match").Saved)
	require.True(t, p.link("match").Saved)
	require.True(t, p.visible().Recognized)
	p.link("preview")
	require.True(t, p.link("publish").Saved)
	writes = p.db.writes
	require.True(t, p.link("publish").Saved)
	require.Equal(t, writes, p.db.writes)
	p.item.Id = "third-copy"
	require.False(t, p.visible().Recognized)
}
func TestLinkedCommandRetries(t *testing.T) {
	p := linkFixture(t)
	p.item.RecurringEventId = "master"
	p.item.Start.TimeZone = "UTC"
	p.item.OriginalStartTime = p.item.Start
	p.r.Reference = p.visible().Reference
	p.r.Scope = "future"
	p.link("preview")
	result := p.link("link")
	require.True(t, result.Saved, result.Problem)
	require.Equal(t, "future", p.visible().Scope)
	p.r.Reference = p.visible().Reference
	require.Equal(t, "link", p.link("preview").State)
	p.r.Reference, p.r.Target, p.r.ConnectionID = "", result.Target, ""
	require.Equal(t, "link", p.link("preview").State)
	require.True(t, p.link("unlink").Saved)
	before := p.db.writes
	require.True(t, p.link("unlink").Saved)
	require.Equal(t, before, p.db.writes)
}
func TestConfirmedFutureCopyUsesOriginalAnchor(t *testing.T) {
	p := linkFixture(t)
	p.item.RecurringEventId = "master"
	p.item.Start.TimeZone = "UTC"
	p.item.OriginalStartTime = p.item.Start
	p.r.Scope = "future"
	p.r.Reference = p.visible().Reference
	p.link("preview")
	result := p.link("import")
	require.True(t, result.Saved, result.Problem)
	p.item.RecurringEventId = "copy-master"
	p.item.Id = "copy"
	p.r.Reference = p.visible().Reference
	p.r.Target = result.Target
	require.Equal(t, "candidate", p.link("preview").State)
	require.True(t, p.link("match").Saved)
	p.later = true
	row := p.visible()
	require.True(t, row.Recognized)
	require.Equal(t, "future", row.Scope)
	p.r.Reference = row.Reference
	v := p.link("preview")
	require.Equal(t, "matched", v.State, v.Problem)
	require.Contains(t, v.Source.Start, p.choice.Date)
}
func TestManageWithoutGoogle(t *testing.T) {
	p := linkFixture(t)
	p.link("preview")
	created := p.link("link")
	p.fail = "get"
	p.r.Reference, p.r.Target = "", created.Target
	require.Equal(t, "link", p.link("manage").State)
	p.calendarContact(envSpace, envMember, "f")
	require.Equal(t, "ended", p.link("manage").State)
	p.calendarContact(envSpace, envMember, "b")
	p.r.Management = true
	p.r.Preview = strings.Repeat("x", 64)
	require.NotEmpty(t, p.link("unlink").Problem)
	require.True(t, p.link("manage").Suppressed)
	require.True(t, p.link("unlink").Saved)
	require.True(t, p.link("unlink").Saved)
	require.Equal(t, "ended", p.link("manage").State)
	require.True(t, p.link("publish").Saved)
	require.False(t, p.link("manage").Suppressed)
	require.True(t, p.link("suppress").Saved)
	require.True(t, p.link("manage").Suppressed)
	require.NotEmpty(t, p.link("unlink").Problem)
	p.r.Target = "missing"
	require.NotEmpty(t, p.link("manage").Problem)
	p.r.ConnectionID = "other"
	require.NotEmpty(t, p.link("manage").Problem)
	p.cmd.ConnectionID = p.status().ID
	_, err := p.send("stop_read")
	require.ErrorIs(t, err, facade.ErrConflict)
	require.True(t, p.status().Reading)
	p.must("disconnect")
	require.NoError(t, p.deliver())
	require.Equal(t, 1, p.revokes)
	p.r.ConnectionID = ""
	p.r.Target = created.Target
	require.True(t, p.link("manage").Suppressed)
}
func TestBindExistingCalendarEntry(t *testing.T) {
	p := linkFixture(t)
	target := once("Original", p.choice.Date, "09:30", "", "10:30")
	target.UserIDs = []string{envMember, envKeeper}
	target.Version = 1
	target.RelatedIDs = []string{"-"}
	require.NoError(t, target.Validate())
	p.setHappenings(happenings{"target": target})
	p.r.Target = "target"
	prior := p.r
	p.r.Reference = ""
	require.NotEmpty(t, p.link("manage").Problem)
	p.r = prior
	v := p.link("preview")
	require.Equal(t, "existing", v.State, v.Problem)
	require.NotEmpty(t, p.link("import").Problem)
	require.NotEmpty(t, p.link("link").Problem)
	p.r.Time, p.r.Title = "source", "keep"
	result := p.link("link")
	require.True(t, result.Saved, result.Problem)
	require.Equal(t, "Original", result.Native.Title)
	require.Contains(t, result.Native.Start, "10:00")
	p.item.Start.DateTime = "2026-03-26T14:00:00Z"
	p.item.End.DateTime = "2026-03-26T15:00:00Z"
	p.link("preview")
	require.True(t, p.link("apply").Saved)
	entry := dbo4calendarius.NewHappeningEntry(envSpace, "target")
	require.NoError(t, p.db.RunReadonlyTransaction(t.Context(), func(ctx context.Context, tx dal.ReadTransaction) error { return tx.Get(ctx, entry.Record) }))
	require.Equal(t, "2026-03-26", entry.Data.DateMin)
	require.Equal(t, entry.Data.DateMin, entry.Data.DateMax)
	p.item.ICalUID = "other"
	p.item.Id = "other-event"
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Reference = p.visible().Reference
	require.NotEmpty(t, p.link("preview").Problem)
}

func TestCalendarLinkSeries(t *testing.T) {
	p := linkFixture(t)
	p.item.RecurringEventId = "master"
	p.item.Start.TimeZone = "UTC"
	require.Empty(t, p.visible().Reference)
	p.item.OriginalStartTime = p.item.Start
	p.r.Reference = p.visible().Reference
	p.r.Scope = "one"
	require.NotEmpty(t, p.link("preview").Preview)
	p.r.Scope = "series"
	v := p.link("preview")
	require.NotEmpty(t, v.Preview, v.Problem)
	box := p.c.Cipher.(*fakeCalendarBox)
	box.fail = "external"
	_, err := p.c.Link(p.user, func() dto4calendarius.CalendarLinkCommand { r := p.r; r.Action = "link"; return r }())
	require.Error(t, err)
	box.fail = ""
	p.db.attempts = 2
	result := p.link("link")
	require.True(t, result.Saved, result.Problem)
	require.Equal(t, result.Target, p.link("link").Target)
	p.db.attempts = 1
	module := dal4calendarius.NewCalendariusSpaceEntry(envSpace)
	require.NoError(t, p.db.RunReadonlyTransaction(t.Context(), func(ctx context.Context, tx dal.ReadTransaction) error { return tx.Get(ctx, module.Record) }))
	require.Len(t, module.Data.RecurringHappenings, 1)
	require.NotNil(t, module.Data.RecurringHappenings[result.Target])
	require.True(t, p.visible().Recognized)
	require.Equal(t, result.Target, p.visible().LinkedTarget)
	require.Equal(t, "series", p.visible().Scope)
	p.item.OriginalStartTime = &cal.EventDateTime{DateTime: "2027-01-01T10:00:00Z"}
	require.True(t, p.visible().Recognized)
	p.item.OriginalStartTime = p.item.Start
	p.r.Scope = "one"
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Scope = "series"
	previous := p.r
	p.r.Reference, p.r.Target = "", result.Target
	p.item.Id = "shifted"
	require.Equal(t, "link", p.link("preview").State)
	p.r.Title, p.r.Time = "keep", "keep"
	require.True(t, p.link("apply").Saved)
	require.True(t, p.link("apply").Saved)
	p.item.Status = "cancelled"
	require.True(t, p.link("preview").Source.Cancelled)
	p.item.Status = "confirmed"
	p.r = previous
	p.r.Reference = p.visible().Reference
	p.item.Summary = "Updated series"
	require.Equal(t, "link", p.link("preview").State)
	p.r.Title, p.r.Time = "source", "keep"
	require.True(t, p.link("apply").Saved)
	require.Equal(t, "Updated series", p.link("preview").Native.Title)
	day := dbo4calendarius.NewCalendarDayEntry(envSpace, p.choice.Date)
	p.set(day.Key, map[string]any{"happeningIDs": []string{result.Target}})
	require.NotEmpty(t, p.link("preview").Problem)
}
func TestCalendarLinkOwnerAndMatch(t *testing.T) {
	p := linkFixture(t)
	p.link("preview")
	result := p.link("link")
	require.True(t, result.Saved)
	p.r.Target = "another"
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Target = ""
	p.calendarContact(envSpace, envMember, "f")
	require.Empty(t, p.visible().LinkedTarget)
	require.Equal(t, "ended", p.link("preview").State)
	require.NotEmpty(t, p.link("apply").Problem)
	p.calendarContact(envSpace, envMember, "b")
	p.link("preview")
	require.NotEmpty(t, p.link("link").Problem)
	p.user = facade.NewContextWithUserID(facade.WithSneatDB(t.Context(), p.db), envKeeper)
	require.NotEmpty(t, p.link("preview").Problem)
	p.cmd.ConnectionID = ""
	p.subject = "second"
	p.begin("begin_read")
	p.choice.ConnectionID = p.must("finish").Status.ID
	p.choice.Action = "catalog"
	catalog, err := p.c.External(p.user, p.choice)
	require.NoError(t, err)
	p.choice.Selection = []dto4calendarius.ExternalChoice{{Key: catalog.Calendars[0].Key, Titles: true}}
	p.choice.Action = "select"
	selected, err := p.c.External(p.user, p.choice)
	require.NoError(t, err)
	p.choice.ConnectionID = selected.ConnectionID
	p.choice.Action = "events"
	p.r.ConnectionID = selected.ConnectionID
	p.r.Reference = p.visible().Reference
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Target = result.Target
	original := p.r
	p.r.Reference = ""
	require.NotEmpty(t, p.link("manage").Problem)
	p.r = original
	require.Equal(t, "candidate", p.link("preview").State)
	require.NotEmpty(t, p.link("link").Problem)
	require.True(t, p.link("match").Saved)
	require.True(t, p.visible().Recognized)
	require.Equal(t, "matched", p.link("preview").State)
	p.r.Reference = ""
	p.r.Management = true
	require.Equal(t, "matched", p.link("manage").State)
	require.NotEmpty(t, p.link("unlink").Problem)
	require.True(t, p.link("publish").Saved)
	require.True(t, p.link("publish").Saved)
	p.r = original
	require.Equal(t, "candidate", p.link("preview").State)
	require.True(t, p.link("match").Saved)
	p.link("preview")
	require.True(t, p.link("publish").Saved)
	require.True(t, p.link("publish").Saved)
	require.False(t, p.visible().Recognized)
	p.cmd.ConnectionID = p.status().ID
	p.begin("begin_publish")
	p.must("finish")
	p.cmd.EntireSpace = true
	p.c.Google.Enqueue = func(_ context.Context, uid, generation string, due int64, _ time.Duration) error {
		p.generation, p.due = generation, due
		return nil
	}
	p.must("publish")
	require.NoError(t, p.c.DeliverGoogle(p.user, envKeeper, p.generation, p.due))
	require.Equal(t, 1, p.posts)
}
func TestCalendarLinkRefusals(t *testing.T) {
	p := linkFixture(t)
	p.r.Target = "missing"
	require.NotEmpty(t, p.link("preview").Problem)
	p.r.Target = ""
	p.link("preview")
	for _, action := range []string{"apply", "unlink", "publish", "match"} {
		require.NotEmpty(t, p.link(action).Problem)
	}
	p.item.End.DateTime = p.item.Start.DateTime
	require.NotEmpty(t, p.link("preview").Problem)
	p.item.End.DateTime = p.choice.Date + "T11:00:00Z"
	p.item.Summary = "    "
	require.NotEmpty(t, p.link("preview").Problem)
	p.item.Summary = "bad\ntitle"
	require.NotEmpty(t, p.link("preview").Problem)
	p.item.Status = "cancelled"
	require.NotEmpty(t, p.link("preview").Problem)
	p.item.Status = "confirmed"
	p.item.Summary = ""
	require.Contains(t, p.link("preview").Problem, "View only")
	p.item.Summary = "School"
	p.link("preview")
	p.r.Action = "import"
	failing := facade.NewContextWithUserID(facade.WithSneatDB(t.Context(), noInsertDB{p.db}), envMember)
	_, errInsert := p.c.Link(failing, p.r)
	require.Error(t, errInsert)
	p.r.Action = "preview"
	check := func() { t.Helper(); _, err := p.c.Link(p.user, p.r); require.Error(t, err) }
	for _, failure := range []string{"refresh", "list", "get"} {
		p.fail = failure
		check()
	}
	p.fail = "missing"
	require.NotEmpty(t, p.link("preview").Problem)
	p.fail = ""
	for _, col := range []string{"ext", "calendariusSources", "users"} {
		p.db.failRead = func(collection string) error {
			if col == collection {
				return errors.New("db down")
			}
			return nil
		}
		check()
	}
	count := 0
	p.db.failRead = func(col string) error {
		if col == "ext" {
			count++
			if count == 2 {
				return errors.New("db down")
			}
		}
		return nil
	}
	check()
	p.db.failRead = func(col string) error {
		if col == "calendariusSources" {
			return errors.New("down")
		}
		return nil
	}
	_, err := p.c.External(p.user, p.choice)
	require.Error(t, err)
	p.db.failRead = nil
	box := p.c.Cipher.(*fakeCalendarBox)
	box.fail = "external"
	_, err = p.c.External(p.user, p.choice)
	require.Error(t, err)
	box.fail = ""
	p.setSpace(envSpace, func(s *dbo4spaceus.SpaceDbo) { calendarZone(s); s.Timezone = nil })
	check()
	p.setSpace(envSpace, func(s *dbo4spaceus.SpaceDbo) { calendarZone(s); s.Timezone.Iana = "Nowhere/Unknown" })
	check()
	p.setSpace(envSpace, func(s *dbo4spaceus.SpaceDbo) { calendarZone(s); s.InviteGate = "gate" })
	check()
	p.c.Google = nil
	require.Contains(t, p.link("preview").Problem, "unavailable")
	p.r.Action = "bad"
	check()
}
func TestLinkedDeliverySuppressesSource(t *testing.T) {
	p := linkFixture(t)
	p.link("preview")
	result := p.link("import")
	require.True(t, result.Saved)
	previous := p.r
	p.item.Id = "copy"
	p.r.Reference = p.visible().Reference
	p.r.Target = result.Target
	require.True(t, p.link("preview").OwnerCopy)
	require.True(t, p.link("match").Saved)
	p.r = previous
	p.item.Id = "source"
	p.begin("begin_publish")
	p.must("finish")
	p.cmd.HappeningIDs = []string{result.Target}
	p.must("publish")
	cmd := dto4calendarius.CalendarCommand{SpaceRequest: p.cmd.SpaceRequest, Action: "status", GoogleSelection: true, Discover: true}
	show := func() dto4calendarius.CalendarConnections {
		t.Helper()
		out, err := p.c.Command(p.user, cmd)
		require.NoError(t, err)
		return out
	}
	writes := p.db.writes
	require.Equal(t, result.Target, show().Choices[0].ID)
	cmd.Discover, cmd.Preview, cmd.EntireSpace = false, true, true
	out := show()
	require.Empty(t, out.Choices)
	require.Equal(t, 1, out.ExcludedCopies)
	cmd.GoogleSelection = false
	require.Len(t, show().Choices, 1)
	cmd.GoogleSelection = true
	cmd.EntireSpace, cmd.HappeningIDs = false, p.cmd.HappeningIDs
	p.db.failRead = func(col string) error {
		if col == "query" {
			return errors.New("unavailable")
		}
		return nil
	}
	require.Contains(t, show().Problem, "duplicate")
	p.db.failRead = nil
	require.Equal(t, writes, p.db.writes)
	require.NoError(t, p.deliver())
	require.Zero(t, p.posts)
	p.r.ConnectionID = p.status().ID
	p.link("preview")
	require.True(t, p.link("publish").Saved)
	require.Len(t, show().Choices, 1)
	p.must("retry")
	require.NoError(t, p.deliver())
	require.Equal(t, 1, p.posts, p.status().Problem)
}

type noInsertDB struct{ dal.DB }
type noInsertTx struct{ dal.ReadwriteTransaction }

func (db noInsertDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, opts ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return worker(ctx, noInsertTx{tx}) }, opts...)
}
func (noInsertTx) Insert(context.Context, record.Record, ...dal.InsertOption) error {
	return errors.New("injected")
}

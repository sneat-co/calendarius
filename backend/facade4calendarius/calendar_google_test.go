package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
	cal "google.golang.org/api/calendar/v3"
)

type googleEnv struct {
	*apiEnv
	user                      facade.ContextWithUser
	c                         facade4calendarius.CalendarConnections
	cmd                       dto4calendarius.GoogleCalendarCommand
	generation, subject, desc string
	due                       int64
	creates, posts, revokes   int
	fail, scope               string
}

func newGoogleEnv(t *testing.T) *googleEnv {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	g := &googleEnv{apiEnv: env, subject: "sub", user: facade.NewContextWithUserID(facade.WithSneatDB(t.Context(), env.db), envMember)}
	g.c, _ = fakeCalendarService()
	g.c.Google = &facade4calendarius.GoogleOptions{ClientID: "app", ClientSecret: "private-client", RedirectURL: "https://api.example/v0/calendar/google/callback", AppOrigin: "https://app.example", Transport: g, Enqueue: func(_ context.Context, uid, generation string, due int64, _ time.Duration) error {
		require.Equal(t, envMember, uid)
		if g.fail == "seed" {
			return errors.New("down")
		}
		g.generation, g.due = generation, due
		return nil
	}}
	g.cmd.SpaceID = envSpace
	return g
}
func (g *googleEnv) RoundTrip(r *http.Request) (*http.Response, error) {
	path := r.URL.Path
	if strings.HasSuffix(path, "/token") {
		if g.fail == "grant" {
			resp, _ := googleResponse(map[string]any{"error": "invalid_grant"})
			resp.StatusCode = 400
			return resp, nil
		}
		if g.fail == "exchange" || g.fail == "refresh" && r.PostFormValue("grant_type") == "refresh_token" {
			return nil, errors.New("fail")
		}
		return googleResponse(map[string]any{"access_token": "private-access", "refresh_token": "private-refresh", "scope": g.scope, "expires_in": 3600, "token_type": "Bearer"})
	}
	if strings.HasSuffix(path, "/revoke") {
		g.revokes++
		if g.fail == "revoke" {
			return nil, errors.New("down")
		}
		return googleResponse(nil)
	}
	if strings.Contains(path, "userinfo") {
		return googleResponse(map[string]any{"id": g.subject, "email": "owner@example.com", "verified_email": true})
	}
	if strings.HasSuffix(path, "/calendars") && r.Method == "POST" {
		var dest cal.Calendar
		require.NoError(g.t, json.NewDecoder(r.Body).Decode(&dest))
		g.desc = dest.Description
		g.creates++
		if g.fail == "lost" {
			return nil, errors.New("lost response")
		}
		return googleResponse(cal.Calendar{Id: "managed@example.com", Description: g.desc})
	}
	if strings.HasSuffix(path, "/events") {
		if r.Method == "POST" {
			g.posts++
			var item cal.Event
			require.NoError(g.t, json.NewDecoder(r.Body).Decode(&item))
			require.Equal(g.t, "Busy", item.Summary)
			item.Etag = "revision"
			item.Organizer = &cal.EventOrganizer{Email: "managed@example.com", Self: true}
			return googleResponse(item)
		}
		return googleResponse(cal.Events{AccessRole: "owner", NextSyncToken: "complete"})
	}
	if strings.Contains(path, "/events/") {
		resp, err := googleResponse(map[string]any{"error": map[string]any{"code": 404}})
		resp.StatusCode = 404
		return resp, err
	}
	return googleResponse(cal.Calendar{Id: "managed@example.com", Description: g.desc})
}
func googleResponse(obj any) (*http.Response, error) {
	body, _ := json.Marshal(obj)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

func (g *googleEnv) send(action string) (dto4calendarius.GoogleCalendarResult, error) {
	g.cmd.Action = action
	result, err := g.c.GoogleCommand(g.user, g.cmd)
	if err == nil {
		g.cmd.ConnectionID = result.Status.ID
	}
	return result, err
}
func (g *googleEnv) must(action string) dto4calendarius.GoogleCalendarResult {
	g.t.Helper()
	result, err := g.send(action)
	require.NoError(g.t, err, action)
	return result
}
func (g *googleEnv) begin(action string) {
	g.t.Helper()
	request := g.must(action)
	u, err := url.Parse(request.AuthorizationURL)
	require.NoError(g.t, err)
	require.Equal(g.t, "https://api.example", request.RedirectOrigin)
	g.cmd.State, g.cmd.Code, g.scope = u.Query().Get("state"), "code", u.Query().Get("scope")
}
func (g *googleEnv) status() dto4calendarius.GoogleCalendarStatus {
	state, err := g.c.Command(g.user, dto4calendarius.CalendarCommand{SpaceRequest: g.cmd.SpaceRequest, Action: "status"})
	require.NoError(g.t, err)
	require.NotNil(g.t, state.Google)
	g.cmd.ConnectionID = state.Google.ID
	return *state.Google
}
func (g *googleEnv) deliver() error {
	return g.c.DeliverGoogle(g.user, envMember, g.generation, g.due)
}

func TestCalendarAvailabilityNeedsNoDatabase(t *testing.T) {
	g := newGoogleEnv(t)
	user := facade.NewContextWithUserID(t.Context(), envMember)
	r := dto4calendarius.CalendarCommand{SpaceRequest: g.cmd.SpaceRequest, Action: "availability"}
	state, err := g.c.Command(user, r)
	require.NoError(t, err)
	require.Equal(t, dto4calendarius.CalendarConnections{GoogleAvailable: true, AppleAvailable: true}, state)
	state, err = (facade4calendarius.CalendarConnections{}).Command(user, r)
	require.NoError(t, err)
	require.Empty(t, state)
}

func TestGoogleSetupRecovery(t *testing.T) {
	g := newGoogleEnv(t)
	require.Empty(t, (facade4calendarius.CalendarConnections{}).GoogleOrigin())
	require.Equal(t, "https://app.example", g.c.GoogleOrigin())
	require.NotEmpty(t, g.c.GoogleOrigin())
	g.db.writes = 0
	g.begin("begin_publish")
	g.fail = "lost"
	before := g.cmd
	result := g.must("finish")
	require.True(t, result.Status.Pending)
	require.Equal(t, 3, g.db.writes)
	g.cmd = before
	_, err := g.send("finish")
	require.ErrorIs(t, err, facade.ErrConflict)
	require.True(t, g.status().Pending)
	g.fail = ""
	g.begin("begin_publish")
	result = g.must("finish")
	require.True(t, result.Status.Pending)
	require.Equal(t, 1, g.creates)
	g.cmd.CalendarID = "wrong@example.com"
	_, err = g.send("recover")
	require.Error(t, err)
	g.status()
	g.cmd.CalendarID = "managed@example.com"
	result = g.must("recover")
	require.True(t, result.Status.Connected)
	require.Equal(t, 1, g.creates)
	_, err = g.send("recover")
	require.Error(t, err)
	g.begin("begin_read")
	g.subject = "other"
	_, err = g.send("finish")
	require.Error(t, err)
	require.False(t, g.status().Reading)
	g.subject = "sub"
	g.begin("begin_read")
	require.True(t, g.must("finish").Status.Reading)
	require.False(t, g.must("stop_read").Status.Reading)
	require.True(t, g.status().Connected)
}

func TestGoogleDelivery(t *testing.T) {
	g := newGoogleEnv(t)
	g.db.writes = 0
	g.begin("begin_publish")
	require.True(t, g.must("finish").Status.Connected)
	require.Error(t, g.c.DeliverGoogle(g.user, envMember, "not-committed", time.Now().Unix()))
	require.Equal(t, 4, g.db.writes)
	require.Equal(t, 1, g.creates)
	g.cmd.EntireSpace = true
	today := time.Now().UTC().Format(time.DateOnly)
	g.setHappenings(happenings{"practice": once("Private", today, "10:00", "", "11:00")})
	require.True(t, g.must("publish").Status.Publishing)
	require.NotEmpty(t, g.generation)
	original, due := g.generation, g.due
	require.NoError(t, g.deliver())
	require.Equal(t, 1, g.posts)
	require.NotEmpty(t, g.status().LastSuccess)
	require.NoError(t, g.c.DeliverGoogle(g.user, envMember, original, due))
	require.Equal(t, 1, g.posts)
	require.Greater(t, g.due, due)
	require.Error(t, g.deliver())
	require.True(t, g.must("publish").Status.Publishing)
	require.NotEqual(t, original, g.generation)
	require.Error(t, g.c.DeliverGoogle(g.user, envMember, original, due))
	require.NoError(t, g.c.DeliverGoogle(g.user, envMember, original, due-301))
	require.Equal(t, 1, g.posts)
	g.fail = "seed"
	_, err := g.send("retry")
	require.Error(t, err)
	g.fail = ""
	g.status()
	g.must("retry")
	g.fail = "refresh"
	require.NoError(t, g.deliver())
	require.NotEmpty(t, g.status().Problem)
	g.fail = ""
	g.must("stop_publish")
	require.True(t, g.status().Cleaning)
	require.NoError(t, g.deliver())
	require.Equal(t, 1, g.posts)
	g.must("disconnect")
	_, err = g.send("begin_publish")
	require.Error(t, err)
	g.must("revoke_now")
	require.NoError(t, g.deliver())
	require.False(t, g.status().Connected)
	require.NotEmpty(t, g.status().Problem)
	require.Equal(t, 1, g.revokes)
}

func TestGoogleFailures(t *testing.T) {
	g := newGoogleEnv(t)
	_, err := g.send("unknown")
	require.Error(t, err)
	g.cmd.EntireSpace = true
	for _, action := range []string{"stop_publish", "retry", "publish", "finish"} {
		_, err = g.send(action)
		require.Error(t, err)
	}
	g.begin("begin_publish")
	state := g.cmd.State
	g.cmd.State = "wrong"
	_, err = g.send("finish")
	require.Error(t, err)
	g.cmd.State = state
	g.fail = "exchange"
	_, err = g.send("finish")
	require.Error(t, err)
	g.status()
	g.begin("begin_publish")
	g.fail = "refresh"
	_, err = g.send("finish")
	require.Error(t, err)
	require.False(t, g.status().Pending)
	g.fail = ""
	g.begin("begin_publish")
	require.True(t, g.must("finish").Status.Connected)
	g.fail = ""
	g.status()
	g.must("disconnect")
	g.fail = "revoke"
	require.NoError(t, g.deliver())
	require.NotEmpty(t, g.status().Problem)
	g.fail = ""
	g.must("revoke_now")
	require.NoError(t, g.deliver())
	require.False(t, g.status().Connected)
	g.removeMember(envMember)
	_, err = g.send("begin_read")
	require.Error(t, err)
	bad := facade.WithSneatDBProvider(t.Context(), func(context.Context) (dal.DB, error) { return nil, fmt.Errorf("offline") })
	g.user = facade.NewContextWithUserID(bad, envMember)
	_, err = g.send("begin_read")
	require.Error(t, err)
	require.Error(t, g.deliver())
	g.c.Google = nil
	_, err = g.send("begin_read")
	require.Error(t, err)
	require.Error(t, g.deliver())
}
func TestGoogleAuthorityLoss(t *testing.T) {
	g := newGoogleEnv(t)
	g.begin("begin_publish")
	g.must("finish")
	g.cmd.EntireSpace = true
	g.must("publish")
	g.db.failRead = func(col string) error {
		if col == "ext" {
			return errors.New("db down")
		}
		return nil
	}
	require.Error(t, g.deliver())
	_, err := g.send("publish")
	require.Error(t, err)
	g.db.failRead = nil
	require.NoError(t, g.c.DeliverGoogle(g.user, envMember, g.generation, g.due+1)) // a wrong timestamp is a replay
	for _, fail := range []string{"users", "query"} {
		g.db.failRead = func(col string) error {
			if col == fail {
				return errors.New("db down")
			}
			return nil
		}
		_, err = g.send("publish")
		require.Error(t, err)
		require.NoError(t, g.deliver())
		g.db.failRead = nil
		require.NotEmpty(t, g.status().Problem)
		g.must("retry")
	}
	g.fail = "grant"
	require.NoError(t, g.deliver())
	require.Contains(t, g.status().Problem, "Reconnect")
	g.fail = ""
	g.must("retry")
	g.removeMember(envMember)
	require.NoError(t, g.deliver())
	require.True(t, g.status().Cleaning)
	g.must("disconnect")
	_, err = g.send("stop_read")
	require.Error(t, err)
	g.fail = "revoke"
	g.must("revoke_now")
	require.NoError(t, g.deliver())
	require.Contains(t, g.status().Problem, "permissions")
}

func TestConcurrentDestinationsAndReplacement(t *testing.T) {
	g := newGoogleEnv(t)
	g.begin("begin_publish")
	g.must("finish")
	_, err := g.send("forget")
	require.ErrorIs(t, err, facade.ErrConflict)
	apple := dto4calendarius.CalendarCommand{SpaceRequest: g.cmd.SpaceRequest, Action: "apple_create", EntireSpace: true, OtherID: g.cmd.ConnectionID}
	g.cmd.EntireSpace = true
	g.must("publish")
	_, err = g.c.Command(g.user, apple)
	require.ErrorIs(t, err, facade.ErrConflict)
	apple.OtherID = g.cmd.ConnectionID
	_, err = g.c.Command(g.user, apple)
	require.ErrorIs(t, err, facade.ErrConflict)
	apple.AllowOverlap = true
	result, err := g.c.Command(g.user, apple)
	require.NoError(t, err)
	require.NotNil(t, result.Apple)
	_, err = g.send("publish")
	require.ErrorIs(t, err, facade.ErrConflict)
	g.cmd.AllowOverlap = true
	g.cmd.OtherID = result.Apple.ID
	g.must("publish")
	previous := g.generation
	g.begin("begin_publish")
	g.must("finish")
	require.NotEqual(t, previous, g.generation)
	require.Equal(t, 1, g.creates)
	prev := g.cmd.ConnectionID
	g.fail = "seed"
	_, err = g.send("disconnect")
	require.Error(t, err)
	require.Equal(t, prev, g.status().ID)
	g.fail = ""
	g.must("revoke_now")
	require.NoError(t, g.deliver())
	g.status()
	require.Empty(t, g.must("forget").Status.Email)
	g.subject = "new"
	g.begin("begin_publish")
	require.True(t, g.must("finish").Status.Connected)
	require.Equal(t, 2, g.creates)
}

func TestSeedBeforeCommitAndDisabledGoogle(t *testing.T) {
	g := newGoogleEnv(t)
	g.begin("begin_publish")
	g.must("finish")
	g.cmd.EntireSpace = true
	enqueue := g.c.Google.Enqueue
	g.c.Google.Enqueue = func(ctx context.Context, uid, generation string, due int64, delay time.Duration) error {
		require.Error(t, g.c.DeliverGoogle(g.user, uid, generation, due))
		return enqueue(ctx, uid, generation, due, delay)
	}
	g.must("publish")
	g.c.Google.Enqueue = enqueue
	require.NoError(t, g.deliver())
	disabled := g.c
	disabled.Google = nil
	cmd := dto4calendarius.CalendarCommand{SpaceRequest: g.cmd.SpaceRequest, Action: "status"}
	state, err := disabled.Command(g.user, cmd)
	require.NoError(t, err)
	require.Equal(t, g.cmd.ConnectionID, state.PausedGoogleID)
	cmd.Action = "apple_create"
	cmd.EntireSpace = true
	cmd.OtherID = state.PausedGoogleID
	cmd.AllowOverlap = true
	_, err = disabled.Command(g.user, cmd)
	require.NoError(t, err)
	g.must("revoke_now")
	g.fail = "revoke"
	require.NoError(t, g.deliver())
	require.Contains(t, g.status().Problem, "permissions")
	g.fail = ""
	g.begin("begin_publish")
	require.NotContains(t, g.must("finish").Status.Problem, "permissions")
}

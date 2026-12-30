package googlecal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"github.com/stretchr/testify/require"
	cal "google.golang.org/api/calendar/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func response(code int, out any) (*http.Response, error) {
	data, _ := json.Marshal(out)
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
}
func apiError(code int, reason string) (*http.Response, error) {
	return response(code, map[string]any{"error": map[string]any{"code": code, "message": "private", "errors": []map[string]string{{"reason": reason}}}})
}
func service(t *testing.T, fn roundTrip) *cal.Service {
	t.Helper()
	s, err := cal.NewService(t.Context(), option.WithHTTPClient(&http.Client{Transport: fn}))
	require.NoError(t, err)
	return s
}
func destination() Destination {
	return Destination{Subject: "account", CalendarID: "secondary", Marker: "random"}
}
func sample() icalendar.Event {
	start := time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC)
	return icalendar.Event{UID: "original", Title: "Practice", Start: start, End: start.Add(time.Hour)}
}
func managed(d Destination) *cal.Event {
	e := sample()
	return &cal.Event{Id: d.key(e.UID) + "0", Summary: e.Title, Status: "confirmed", Start: instant(e.Start, false), End: instant(e.End, false), Etag: "current", Organizer: &cal.EventOrganizer{Email: d.CalendarID, Self: true}, ExtendedProperties: &cal.EventExtendedProperties{Private: map[string]string{marker: d.key(e.UID)}}}
}
func ok(context.Context) error { return nil }

func TestDeliveryConverges(t *testing.T) {
	d := destination()
	ctx := t.Context()
	other := &cal.Event{Id: "unrelated", Summary: "Other"}
	var current *cal.Event
	inserts, patches, deletes := 0, 0, 0
	stale, badPatch, denyDelete := false, false, false
	s := service(t, func(r *http.Request) (*http.Response, error) {
		path := r.URL.Path
		q := r.URL.Query()
		if strings.HasSuffix(path, "/secondary") {
			return response(200, cal.Calendar{Id: d.CalendarID, Description: d.description()})
		}
		if r.Method == "GET" && strings.HasSuffix(path, "/events") {
			require.Equal(t, "true", q.Get("showDeleted"))
			require.Equal(t, "100", q.Get("maxResults"))
			if q.Get("pageToken") == "" {
				return response(200, cal.Events{AccessRole: "owner", NextPageToken: "2", Items: []*cal.Event{other, {Id: "gone", Status: "cancelled"}}})
			}
			page := cal.Events{AccessRole: "owner", NextSyncToken: "complete"}
			if current != nil && current.Status != "cancelled" {
				page.Items = []*cal.Event{current}
			}
			return response(200, page)
		}
		if r.Method == "GET" {
			if current == nil {
				return apiError(404, "notFound")
			}
			return response(200, current)
		}
		require.Equal(t, "none", q.Get("sendUpdates"))
		if r.Method == "POST" {
			inserts++
			var next cal.Event
			require.NoError(t, json.NewDecoder(r.Body).Decode(&next))
			require.Equal(t, managed(d).Id, next.Id)
			require.Nil(t, next.Attendees)
			next.Organizer = managed(d).Organizer
			next.Etag = "current"
			current = &next
			return apiError(503, "lostResponse")
		}
		require.True(t, strings.HasSuffix(path, current.Id))
		require.Equal(t, "current", r.Header.Get("If-Match"))
		if r.Method == "PATCH" {
			var patch cal.Event
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(body, &patch))
			if patch.Start.Date != "" {
				require.Contains(t, string(body), "\"dateTime\":null")
				require.Contains(t, string(body), "\"timeZone\":null")
			} else {
				require.Contains(t, string(body), "\"date\":null")
			}
			require.Nil(t, patch.Attendees)
			require.Nil(t, patch.Reminders)
			require.Empty(t, patch.Description)
			if stale {
				return apiError(412, "conditionNotMet")
			}
			if badPatch {
				return response(200, other)
			}
			patches++
			current.Summary, current.Start, current.End = patch.Summary, patch.Start, patch.End
			current.Status, current.Transparency = patch.Status, patch.Transparency
			return response(200, current)
		}
		require.Equal(t, "DELETE", r.Method)
		if denyDelete {
			return apiError(429, "busy")
		}
		deletes++
		current.Status = "cancelled"
		return response(204, nil)
	})
	e := sample()
	run := func(expected error) {
		more, err := d.Reconcile(ctx, s, []icalendar.Event{e}, ok)
		require.ErrorIs(t, err, expected)
		require.False(t, more)
	}
	run(ErrRetry)
	run(nil)
	require.Equal(t, 1, inserts)
	e.Title = "Moved"
	e.Start = e.Start.Add(time.Hour)
	e.End = e.End.Add(time.Hour)
	current.Attendees = []*cal.EventAttendee{{Email: "guest@example.com"}}
	run(ErrUnsafe)
	current.Attendees = nil
	current.AttendeesOmitted = true
	run(ErrUnsafe)
	current.AttendeesOmitted = false
	stale = true
	run(ErrRetry)
	stale = false
	badPatch = true
	run(ErrUnsafe)
	badPatch = false
	run(nil)
	run(nil)
	require.Equal(t, 1, patches)
	require.Equal(t, "Moved", current.Summary)
	_, err := d.Reconcile(ctx, s, nil, func(context.Context) error { return ErrGrant })
	require.ErrorIs(t, err, ErrGrant)
	denyDelete = true
	_, err = d.Reconcile(ctx, s, nil, ok)
	require.ErrorIs(t, err, ErrRetry)
	denyDelete = false
	_, err = d.Reconcile(ctx, s, nil, ok)
	require.NoError(t, err)
	_, err = d.Reconcile(ctx, s, nil, ok)
	require.NoError(t, err)
	require.Equal(t, 1, deletes)
	run(nil)
	run(nil)
	require.Equal(t, 1, inserts)
	require.Equal(t, 2, patches)
	require.Equal(t, "confirmed", current.Status)
	e.AllDay = true
	e.End = e.Start.AddDate(0, 0, 1)
	run(nil)
	e.AllDay = false
	run(nil)
	_, err = d.Reconcile(ctx, s, []icalendar.Event{e, e}, ok)
	require.ErrorIs(t, err, ErrIncomplete)
}

func TestUnsafeInventories(t *testing.T) {
	d := destination()
	for _, tc := range []struct {
		name     string
		code     int
		page     cal.Events
		expected error
	}{
		{"access", 401, cal.Events{}, ErrGrant},
		{"notOwner", 200, cal.Events{AccessRole: "reader"}, ErrIncomplete},
		{"noCompletion", 200, cal.Events{AccessRole: "owner"}, ErrIncomplete},
		{"loop", 200, cal.Events{AccessRole: "owner", NextPageToken: "loop"}, ErrIncomplete},
		{"duplicate", 200, cal.Events{AccessRole: "owner", Items: []*cal.Event{managed(d), managed(d)}}, ErrIncomplete},
		{"missingMarker", 200, cal.Events{AccessRole: "owner", Items: []*cal.Event{{Id: managed(d).Id}}}, ErrUnsafe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := service(t, func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "GET", r.Method)
				if strings.HasSuffix(r.URL.Path, "/secondary") {
					return response(200, cal.Calendar{Id: d.CalendarID, Description: d.description()})
				}
				return response(tc.code, tc.page)
			})
			_, err := d.Reconcile(t.Context(), s, nil, ok)
			require.ErrorIs(t, err, tc.expected)
		})
	}
	i := 0
	ctx, cancel := context.WithCancel(t.Context())
	_, err := d.inventory(ctx, service(t, func(r *http.Request) (*http.Response, error) {
		i++
		if i == 103 {
			cancel()
		}
		return response(200, cal.Events{AccessRole: "owner", NextPageToken: fmt.Sprint(i)})
	}))
	require.ErrorIs(t, err, ErrIncomplete)
	require.ErrorIs(t, (Destination{}).verify(t.Context(), nil), ErrUnsafe)
	for _, code := range []int{200, 404, 403} {
		_, err = d.Reconcile(t.Context(), service(t, func(*http.Request) (*http.Response, error) { return response(code, cal.Calendar{Id: "wrong"}) }), nil, ok)
		require.ErrorIs(t, err, ErrUnsafe)
	}
	require.ErrorIs(t, classify(&googleapi.Error{Code: 403, Errors: []googleapi.ErrorItem{{Reason: "rateLimitExceeded"}}}), ErrRetry)
	require.True(t, sameTime(instant(sample().Start, true), &cal.EventDateTime{Date: "2026-03-08"}))
	require.False(t, sameTime(nil, nil))
}

func TestGenerationRecovery(t *testing.T) {
	d := destination()
	first := managed(d)
	key := markerOf(first)
	for _, mode := range []string{"wrong", "missing", "timeout", "guest", "already", "limit", "purged", "unsafe", "expired", "lost", "uncertain"} {
		t.Run(mode, func(t *testing.T) {
			op := change{key: key, want: &cal.Event{Status: "confirmed", Summary: first.Summary, Start: first.Start, End: first.End}}
			inv := inventory{deleted: map[string]bool{first.Id: true}}
			s := service(t, func(r *http.Request) (*http.Response, error) {
				if r.Method == "POST" {
					require.True(t, mode == "purged" || mode == "unsafe")
					var e cal.Event
					require.NoError(t, json.NewDecoder(r.Body).Decode(&e))
					require.Equal(t, key+"1", e.Id)
					if mode == "unsafe" {
						return response(200, first)
					}
					e.Organizer = first.Organizer
					e.Etag = "new"
					return response(200, e)
				}
				switch mode {
				case "wrong":
					return response(200, cal.Event{Id: "other"})
				case "missing":
					return response(200, cal.Event{Id: first.Id, Status: "cancelled"})
				case "timeout":
					return nil, errors.New("offline")
				case "guest":
					return response(200, cal.Event{Id: first.Id})
				case "already":
					return response(200, first)
				case "limit":
					return apiError(410, "deleted")
				case "expired":
					return apiError(401, "expired")
				case "lost":
					return apiError(404, "notFound")
				case "uncertain":
					return apiError(410, "other")
				}
				if strings.HasSuffix(r.URL.Path, first.Id) {
					return apiError(410, "deleted")
				}
				return apiError(404, "notFound")
			})
			err := d.apply(t.Context(), s, inv, op)
			switch mode {
			case "purged":
				require.NoError(t, err)
			case "timeout", "already", "lost":
				require.ErrorIs(t, err, ErrRetry)
			case "expired":
				require.ErrorIs(t, err, ErrGrant)
			default:
				require.ErrorIs(t, err, ErrUnsafe)
			}
		})
	}
}

type batchContext struct {
	context.Context
	remaining time.Duration
}

func (c *batchContext) Deadline() (time.Time, bool) { return time.Now().Add(c.remaining), true }

func TestDeliveryBudget(t *testing.T) {
	require.ErrorIs(t, classify(errors.New("offline")), ErrRetry)
	for _, v := range []string{"15", time.Now().UTC().Add(time.Hour).Format(http.TimeFormat)} {
		e := classify(&googleapi.Error{Code: 429, Header: http.Header{"Retry-After": []string{v}}})
		require.Equal(t, ErrRetry.Error(), e.Error())
		require.ErrorIs(t, e, ErrRetry)
		var r RetryAfter
		require.ErrorAs(t, e, &r)
		require.True(t, r.Until.After(time.Now()))
	}
	require.NoError(t, Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return response(400, map[string]string{"error": "invalid_token"})
	})}.Revoke(t.Context(), Grant{}))
	d := destination()
	for _, mode := range []string{"budget", "initial", "cancel"} {
		base, cancel := context.WithCancel(t.Context())
		ctx := &batchContext{base, time.Minute}
		if mode == "initial" {
			ctx.remaining = time.Second
		}
		deleted := 0
		s := service(t, func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/secondary") {
				return response(200, cal.Calendar{Id: d.CalendarID, Description: d.description()})
			}
			if r.Method == "DELETE" {
				deleted++
				if mode == "budget" {
					ctx.remaining = time.Second
				}
				if mode == "cancel" && deleted == 2 {
					cancel()
					return nil, context.Canceled
				}
				return response(204, nil)
			}
			second := managed(d)
			second.Id = d.key("b") + "0"
			second.ExtendedProperties.Private[marker] = d.key("b")
			return response(200, cal.Events{Items: []*cal.Event{managed(d), second}, AccessRole: "owner", NextSyncToken: "done"})
		})
		more, err := d.Reconcile(ctx, s, nil, ok)
		cancel()
		if mode == "initial" {
			require.ErrorIs(t, err, ErrRetry)
			require.Zero(t, deleted)
		} else {
			require.True(t, more)
			require.NoError(t, err)
		}
	}
}

func TestInventoryReserve(t *testing.T) {
	d := destination()
	ctx := &batchContext{t.Context(), 9 * time.Second}
	cleanup := false
	s := service(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == "DELETE" {
			cleanup = true
			return response(204, nil)
		}
		require.Equal(t, "GET", r.Method)
		if strings.HasSuffix(r.URL.Path, "/secondary") {
			return response(200, cal.Calendar{Id: d.CalendarID, Description: d.description()})
		}
		page := cal.Events{AccessRole: "owner", NextSyncToken: "done"}
		if !cleanup {
			page.Items = []*cal.Event{managed(d)}
		}
		return response(200, page)
	})
	item := sample()
	item.UID = "another"
	more, err := d.Reconcile(ctx, s, []icalendar.Event{item}, ok)
	require.NoError(t, err)
	require.True(t, more)
	require.True(t, cleanup)
	_, err = d.Reconcile(ctx, s, []icalendar.Event{item}, ok)
	require.ErrorIs(t, err, ErrIncomplete)
}

func TestExistingCorrectionsBeforeInsertReserve(t *testing.T) {
	d := destination()
	old := managed(d)
	current := sample()
	current.Title = "Moved"
	fresh := sample()
	for i := 0; d.key(fresh.UID) >= d.key(current.UID); i++ {
		fresh.UID = fmt.Sprint(i)
	}
	changes, err := d.plan([]icalendar.Event{fresh, current}, inventory{live: map[string]*cal.Event{markerOf(old): old}})
	require.NoError(t, err)
	require.Len(t, changes, 2)
	require.Same(t, old, changes[0].old)
	require.Nil(t, changes[1].old)
}

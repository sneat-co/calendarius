// Package googlecal implements Google Calendar protocol operations. It never
// reads a Space or stores a token. The caller supplies a fresh, authorized
// snapshot and fences each batch against current membership and settings.
package googlecal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	cal "google.golang.org/api/calendar/v3"
	"google.golang.org/api/googleapi"
)

var (
	ErrUnsafe     = errors.New("check the destination calendar, ownership and guests before retrying")
	ErrIncomplete = errors.New("calendar inventory incomplete")
	ErrRetry      = errors.New("calendar changed or temporarily unavailable")
	ErrGrant      = errors.New("reconnect the same Google account")
)

const marker = "sneatCalendar"
const maxWrites = 10

// Retain the deadline alone. API error bodies can include private details.
type RetryAfter struct{ Until time.Time }

func (RetryAfter) Error() string { return ErrRetry.Error() }
func (RetryAfter) Unwrap() error { return ErrRetry }
func transient(api *googleapi.Error) error {
	value := api.Header.Get("Retry-After")
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return RetryAfter{time.Now().Add(time.Duration(seconds) * time.Second)}
	}
	if deadline, err := http.ParseTime(value); err == nil {
		return RetryAfter{deadline}
	}
	return ErrRetry
}

// Destination is sealed with the signed-in user's credentials. Marker is
// generated once before calendars.insert. Never discover a calendar by name.
type Destination struct {
	Subject, CalendarID, Marker string
	Scope                       string
}

func (d Destination) description() string { return "Managed by Sneat App · " + d.Marker }
func (d Destination) verify(ctx context.Context, s *cal.Service) error {
	if d.Subject == "" || d.CalendarID == "" || d.Marker == "" {
		return ErrUnsafe
	}
	calendar, err := s.Calendars.Get(d.CalendarID).Context(ctx).Do()
	if err != nil {
		return classify(err)
	}
	if calendar.Id != d.CalendarID || calendar.Description != d.description() {
		return ErrUnsafe
	}
	return nil
}

// Stable opaque keys are scoped to this account and calendar. The final
// decimal component advances only after proof of a permanent deletion.
func (d Destination) prefix() string {
	return fmt.Sprintf("5ea7%x", sha256.Sum256([]byte(d.Subject+"\x00"+d.CalendarID+"\x00"+d.Marker+"\x00"+d.Scope)))[:24]
}
func (d Destination) key(uid string) string {
	return fmt.Sprintf("%s%x", d.prefix(), sha256.Sum256([]byte(d.Marker+"\x00"+uid)))
}
func markerOf(e *cal.Event) string {
	if e.ExtendedProperties == nil {
		return ""
	}
	return e.ExtendedProperties.Private[marker]
}
func (d Destination) owned(e *cal.Event, key string) bool {
	if len(key) != 88 || strings.Trim(key[24:], "0123456789abcdef") != "" || !strings.HasPrefix(key, d.prefix()) || !strings.HasPrefix(e.Id, key) || markerOf(e) != key {
		return false
	}
	generation, err := strconv.ParseUint(e.Id[len(key):], 10, 32)
	return err == nil && strconv.FormatUint(generation, 10) == e.Id[len(key):] &&
		e.Organizer != nil && e.Organizer.Self && e.Organizer.Email == d.CalendarID &&
		e.Etag != "" && e.Etag != "*" && !e.AttendeesOmitted && len(e.Attendees) == 0 && len(e.Recurrence) == 0 && e.RecurringEventId == "" && !e.Locked &&
		(e.EventType == "" || e.EventType == "default") && (e.Status == "confirmed" || e.Status == "tentative")
}
func classify(err error) error {
	var api *googleapi.Error
	if errors.As(err, &api) {
		switch api.Code {
		case 401:
			return ErrGrant
		case 400, 404, 410:
			return ErrUnsafe
		case 403:
			for _, detail := range api.Errors {
				if strings.HasSuffix(detail.Reason, "LimitExceeded") {
					return transient(api)
				}
			}
			return ErrUnsafe
		}
		return transient(api)
	}
	return ErrRetry
}

// Only a single generation of a key can be live at once.
type inventory struct {
	live    map[string]*cal.Event
	deleted map[string]bool
}

func (d Destination) inventory(ctx context.Context, s *cal.Service) (inventory, error) {
	var zero inventory
	found := inventory{live: map[string]*cal.Event{}, deleted: map[string]bool{}}
	seen := map[string]bool{}
	tokens := map[string]bool{}
	token := ""
	// Do not impose a page count ceiling. Tombstones and unrelated entries
	// must never exhaust the space available for cleanup. The caller bounds
	// this read by time, and expired reads cannot authorize any mutation.
	for {
		if ctx.Err() != nil {
			return zero, ErrIncomplete
		}
		tokens[token] = true
		page, err := s.Events.List(d.CalendarID).ShowDeleted(true).MaxResults(100).PageToken(token).Context(ctx).Do()
		if err != nil {
			return zero, classify(err)
		}
		if page.AccessRole != "owner" || len(page.Items) > 100 || page.NextPageToken != "" && page.NextSyncToken != "" {
			return zero, ErrIncomplete
		}
		for _, e := range page.Items {
			if e == nil || e.Id == "" || seen[e.Id] {
				return zero, ErrIncomplete
			}
			seen[e.Id] = true
			if e.Status == "cancelled" {
				found.deleted[e.Id] = true
				continue
			}
			key := markerOf(e)
			if !strings.HasPrefix(key, d.prefix()) && !strings.HasPrefix(e.Id, d.prefix()) {
				continue
			}
			if !d.owned(e, key) || found.live[key] != nil {
				return zero, ErrUnsafe
			}
			found.live[key] = e
		}
		token = page.NextPageToken
		if token == "" && page.NextSyncToken != "" {
			return found, nil
		}
		if tokens[token] {
			return zero, ErrIncomplete
		}
	}
}

func instant(t time.Time, allDay bool) *cal.EventDateTime {
	if allDay {
		return &cal.EventDateTime{Date: t.Format(time.DateOnly)}
	}
	return &cal.EventDateTime{DateTime: t.UTC().Format(time.RFC3339)}
}
func sameTime(a, b *cal.EventDateTime) bool {
	if a == nil || b == nil || a.Date != b.Date {
		return false
	}
	if b.Date != "" {
		return a.DateTime == ""
	}
	l, err := time.Parse(time.RFC3339, a.DateTime)
	r, _ := time.Parse(time.RFC3339, b.DateTime)
	return err == nil && l.Equal(r)
}
func same(e, want *cal.Event) bool {
	return (e.Transparency == "" || e.Transparency == "opaque") && e.Status == "confirmed" && e.Summary == want.Summary && sameTime(e.Start, want.Start) && sameTime(e.End, want.End)
}

type change struct {
	key       string
	old, want *cal.Event
}

func (d Destination) plan(events []icalendar.Event, inv inventory) ([]change, error) {
	desired := map[string]*cal.Event{}
	for _, event := range events {
		key := d.key(event.UID)
		if event.UID == "" || event.Title == "" || !event.Start.Before(event.End) || desired[key] != nil || len(event.Weekdays) > 0 {
			return nil, ErrIncomplete
		}
		desired[key] = &cal.Event{Summary: event.Title, Status: "confirmed", Transparency: "opaque", Start: instant(event.Start, event.AllDay), End: instant(event.End, event.AllDay)}
	}
	var changes []change
	// Obsolete rows go first. Cleanup must still make progress if the
	// calendar is too large to safely add any more rows.
	for _, key := range slices.Sorted(maps.Keys(inv.live)) {
		if desired[key] == nil {
			changes = append(changes, change{key, inv.live[key], nil})
		}
	}
	var additions []change
	for _, key := range slices.Sorted(maps.Keys(desired)) {
		e, want := inv.live[key], desired[key]
		if e == nil {
			additions = append(additions, change{key, nil, want})
		} else if !same(e, want) {
			changes = append(changes, change{key, e, want})
		}
	}
	return append(changes, additions...), nil
}

// Reconcile never interprets a missing page as a deletion. Every fresh
// attempt, including after a lost response, begins with a complete read.
// More indicates that another bounded pass is needed.
func (d Destination) Reconcile(ctx context.Context, s *cal.Service, events []icalendar.Event, authorize func(context.Context) error) (more bool, err error) {
	if err = d.verify(ctx, s); err != nil {
		return false, err
	}
	inv, err := d.inventory(ctx, s)
	if err != nil {
		return false, err
	}
	changes, err := d.plan(events, inv)
	if err != nil {
		return false, err
	}
	if err = authorize(ctx); err != nil {
		return false, err
	}
	for index, op := range changes[:min(len(changes), maxWrites)] {
		if until, ok := ctx.Deadline(); ok && time.Until(until) < 3*time.Second {
			if index > 0 {
				return true, nil
			}
			return false, ErrRetry
		}
		// Require at least two thirds of the 15 second worker budget for
		// new rows. That leaves room to re-read the inventory and a new
		// page at the observed rate, plus time to remove managed rows.
		if until, ok := ctx.Deadline(); ok && op.old == nil && time.Until(until) < 10*time.Second {
			if index > 0 {
				return true, nil
			}
			return false, ErrIncomplete
		}
		if err = d.apply(ctx, s, inv, op); err != nil {
			if index > 0 && ctx.Err() != nil {
				return true, nil
			}
			return false, err
		}
	}
	return len(changes) > maxWrites, nil
}

func (d Destination) apply(ctx context.Context, s *cal.Service, inv inventory, op change) error {
	if op.old == nil {
		return d.insert(ctx, s, inv, op)
	}
	// The conditional header also protects against a guest added since List.
	if op.want == nil {
		call := s.Events.Delete(d.CalendarID, op.old.Id).SendUpdates("none").Context(ctx)
		call.Header().Set("If-Match", op.old.Etag)
		if err := call.Do(); err != nil {
			return classify(err)
		}
		return nil
	}
	for _, value := range []*cal.EventDateTime{op.want.Start, op.want.End} {
		if value.Date != "" {
			value.NullFields = []string{"DateTime", "TimeZone"}
		} else {
			value.NullFields = []string{"Date"}
		}
	}
	call := s.Events.Patch(d.CalendarID, op.old.Id, op.want).SendUpdates("none").Context(ctx)
	call.Header().Set("If-Match", op.old.Etag)
	updated, err := call.Do()
	if err != nil {
		return classify(err)
	}
	if updated.Id != op.old.Id || !d.owned(updated, op.key) || !same(updated, op.want) {
		return ErrUnsafe
	}
	return nil
}

func (d Destination) insert(ctx context.Context, s *cal.Service, inv inventory, op change) error {
	for i := range 100 {
		id := op.key + strconv.Itoa(i)
		// Deleted events may be omitted from later lists. Probe each candidate
		// ID. A bare 404 is not proof of permanent deletion.
		existing, err := s.Events.Get(d.CalendarID, id).Context(ctx).Do()
		if err == nil {
			if existing.Id != id {
				return ErrUnsafe
			}
			if existing.Status == "cancelled" {
				// A tombstone is not proof of permanent deletion. Restore
				// only the proven, guest-free original with If-Match.
				existing.Status = "confirmed"
				if !d.owned(existing, op.key) {
					return ErrUnsafe
				}
				op.old = existing
				return d.apply(ctx, s, inv, op)
			}
			if !d.owned(existing, op.key) {
				return ErrUnsafe
			}
			return ErrRetry
		}
		var api *googleapi.Error
		if !errors.As(err, &api) {
			return ErrRetry
		}
		if api.Code == 410 && slices.ContainsFunc(api.Errors, func(e googleapi.ErrorItem) bool { return e.Reason == "deleted" }) {
			continue
		}
		if api.Code != 404 {
			return classify(err)
		}
		if inv.deleted[id] {
			return ErrRetry
		}
		op.want.Id = id
		op.want.ExtendedProperties = &cal.EventExtendedProperties{Private: map[string]string{marker: op.key}}
		result, err := s.Events.Insert(d.CalendarID, op.want).SendUpdates("none").Context(ctx).Do()
		if err != nil {
			return classify(err)
		}
		if result.Id != id || !d.owned(result, op.key) || !same(result, op.want) {
			return ErrUnsafe
		}
		return nil
	}
	return ErrUnsafe
}

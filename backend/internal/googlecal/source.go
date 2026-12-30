package googlecal

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	cal "google.golang.org/api/calendar/v3"
)

// Facts are transient. Only authenticated provider responses populate them.
type Fact struct {
	UID, Organizer, Series, Original, Title, Revision string
	Start, End                                        time.Time
	WeeklyThrough                                     string
	Cancelled                                         bool
}

var ErrViewOnly = errors.New("keep this event private: the schedule or source could not be represented safely")

func identity(e *cal.Event) (uid, organizer string) {
	if e.Organizer != nil {
		organizer = strings.ToLower(strings.TrimSpace(e.Organizer.Email))
	}
	return e.ICalUID, organizer
}
func (src Source) get(ctx context.Context, s *cal.Service, id string) (*cal.Event, error) {
	if id == "" || strings.ContainsAny(id, "/\\?#\x00") || id == "." || id == ".." {
		return nil, ErrViewOnly
	}
	e, err := s.Events.Get(src.ID, id).Context(ctx).Do()
	if err != nil {
		return nil, classify(err)
	}
	if e.Id != id || FromSneat(e) || e.Etag == "" || e.EventType != "" && e.EventType != "default" {
		return nil, ErrViewOnly
	}
	return e, nil
}
func instants(e *cal.Event, zone *time.Location) (time.Time, time.Time, bool) {
	a, b, ok := eventRange(e, zone)
	start, err := time.Parse(time.RFC3339, a)
	end, err2 := time.Parse(time.RFC3339, b)
	return start.In(zone), end.In(zone), ok && err == nil && err2 == nil && start.Second() == 0 && end.Second() == 0 && start.In(zone).Format(time.DateOnly) == end.In(zone).Format(time.DateOnly)
}
func (src Source) ReadFact(ctx context.Context, s *cal.Service, id, scope string, zone *time.Location) (Fact, error) {
	var zero Fact
	e, err := src.get(ctx, s, id)
	if err != nil {
		return zero, err
	}
	f := Fact{Series: e.Id, Revision: e.Etag, Title: strings.TrimSpace(e.Summary), Cancelled: e.Status == "cancelled"}
	f.UID, f.Organizer = identity(e)
	if f.UID == "" || f.Organizer == "" || len(e.Recurrence) > 0 {
		return zero, ErrViewOnly
	}
	if e.RecurringEventId != "" {
		if e.OriginalStartTime == nil {
			return zero, ErrViewOnly
		}
		original, err := time.Parse(time.RFC3339, e.OriginalStartTime.DateTime)
		if err != nil {
			return zero, ErrViewOnly
		}
		f.Original = original.UTC().Format(time.RFC3339Nano)
		f.Series = e.RecurringEventId
		master, err := src.get(ctx, s, f.Series)
		if err != nil {
			return zero, err
		}
		uid, org := identity(master)
		if uid != f.UID || org != f.Organizer || master.RecurringEventId != "" || master.Status != "confirmed" || len(master.Recurrence) == 0 {
			return zero, ErrViewOnly
		}
		f.Revision += "|" + master.Etag
		if scope != "one" {
			return src.weekly(ctx, s, master, e, f, scope, zone)
		}
	} else if scope != "one" {
		return zero, ErrViewOnly
	}
	if f.Cancelled {
		return f, nil
	}
	var ok bool
	f.Start, f.End, ok = instants(e, zone)
	if !ok || f.Title == "" || len(f.Title) > 100 || e.Status != "confirmed" {
		return zero, ErrViewOnly
	}
	return f, nil
}

// Only accept a bounded weekly rule whose complete provider instance list
// matches the native series. An exception, split or missing page is never
// flattened into a series of independent happenings.
func weeklyCount(rule string, first time.Time) int {
	body, ok := strings.CutPrefix(rule, "RRULE:")
	if !ok {
		return 0
	}
	attrs := map[string]string{}
	for _, piece := range strings.Split(body, ";") {
		k, v, ok := strings.Cut(piece, "=")
		if !ok || v == "" || attrs[k] != "" {
			return 0
		}
		switch k {
		case "COUNT", "UNTIL", "FREQ", "INTERVAL", "BYDAY", "WKST":
		default:
			return 0
		}
		attrs[k] = v
	}
	day := strings.ToUpper(first.Weekday().String()[:2])
	if attrs["FREQ"] != "WEEKLY" || attrs["INTERVAL"] != "" && attrs["INTERVAL"] != "1" || attrs["BYDAY"] != "" && attrs["BYDAY"] != day {
		return 0
	}
	if n, err := strconv.Atoi(attrs["COUNT"]); err == nil && n > 0 && n <= 100 && attrs["UNTIL"] == "" {
		return n
	}
	until, err := time.Parse("20060102T150405Z", attrs["UNTIL"])
	if err != nil || attrs["COUNT"] != "" {
		return 0
	}
	for i := 0; i <= 100; i++ {
		if first.AddDate(0, 0, i*7).After(until) {
			return i
		}
	}
	return 0
}

func (src Source) weekly(ctx context.Context, s *cal.Service, master, selected *cal.Event, f Fact, scope string, zone *time.Location) (Fact, error) {
	var zero Fact
	start, end, ok := instants(master, zone)
	if !ok || len(master.Recurrence) != 1 || master.Start.TimeZone != zone.String() || f.Title == "" || len(f.Title) > 100 {
		return zero, ErrViewOnly
	}
	count := weeklyCount(master.Recurrence[0], start)
	if count < 1 {
		return zero, ErrViewOnly
	}
	instances := map[string]*cal.Event{}
	pages := map[string]bool{}
	token := ""
	for {
		pages[token] = true
		page, err := s.Events.Instances(src.ID, master.Id).ShowDeleted(true).MaxResults(100).PageToken(token).Context(ctx).Do()
		if err != nil {
			return zero, classify(err)
		}
		for _, item := range page.Items {
			if item == nil || item.OriginalStartTime == nil || len(instances) >= count {
				return zero, ErrViewOnly
			}
			key := item.OriginalStartTime.DateTime
			instances[key] = item
		}
		token = page.NextPageToken
		if token == "" {
			break
		}
		if pages[token] {
			return zero, ErrIncomplete
		}
	}
	if len(instances) != count {
		return zero, ErrViewOnly
	}
	found := false
	f.Start, f.End = start, end
	for i := range count {
		a, b := start.AddDate(0, 0, 7*i), end.AddDate(0, 0, 7*i)
		date := a.Format(time.RFC3339)
		item := instances[date]
		if item == nil || item.RecurringEventId != master.Id || item.Id == "" || item.Etag == "" || FromSneat(item) {
			return zero, ErrViewOnly
		}
		if item.Id == selected.Id {
			if item.Etag != selected.Etag || found {
				return zero, ErrViewOnly
			}
			found = true
			if scope == "future" {
				f.Start, f.End = a, b
			}
		}
		if scope == "future" && !found {
			continue
		}
		actual, finish, valid := instants(item, zone)
		uid, org := identity(item)
		if !valid || uid != f.UID || org != f.Organizer || item.Status != "confirmed" || item.Summary != master.Summary || strings.TrimSpace(item.Summary) != f.Title || !actual.Equal(a) || !finish.Equal(b) || a.Format("15:04") != start.Format("15:04") || b.Format("15:04") != end.Format("15:04") {
			return zero, ErrViewOnly
		}
		f.Revision += "|" + item.Etag
		f.WeeklyThrough = a.Format(time.DateOnly)
	}
	if !found {
		return zero, ErrViewOnly
	}
	if scope == "series" {
		f.Original = ""
	}
	return f, nil
}

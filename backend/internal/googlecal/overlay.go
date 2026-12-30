package googlecal

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	cal "google.golang.org/api/calendar/v3"
	"google.golang.org/api/googleapi"
)

// Only the server resolves selectable keys to current Google calendar IDs.
// Keys are scoped to this grant and cannot select another account's calendar.
type Source struct {
	dto4calendarius.ExternalCalendar
	ID string
}

func Catalog(ctx context.Context, s *cal.Service, generation, destination string) (map[string]Source, error) {
	sources := map[string]Source{}
	pages := map[string]bool{}
	token := ""
	for {
		pages[token] = true
		page, err := s.CalendarList.List().MaxResults(100).PageToken(token).MinAccessRole("reader").Context(ctx).Do()
		if err != nil {
			return nil, classify(err)
		}
		for _, v := range page.Items {
			if v == nil || v.Deleted || v.Hidden || v.Id == "" || v.Id == destination || strings.ContainsAny(v.Id, "/\\?#\x00") || strings.HasPrefix(v.Description, "Managed by Sneat App") || strings.HasSuffix(v.Id, "@import.calendar.google.com") || (v.AccessRole != "reader" && v.AccessRole != "writer" && v.AccessRole != "owner") {
				continue
			}
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(generation+"\x00"+v.Id)))
			label := v.SummaryOverride
			if label == "" {
				label = v.Summary
			}
			if label == "" {
				label = v.Id
			}
			sources[key] = Source{ID: v.Id, ExternalCalendar: dto4calendarius.ExternalCalendar{Key: key, Label: label}}
		}
		token = page.NextPageToken
		if token == "" {
			return sources, nil
		}
		if pages[token] {
			return nil, ErrIncomplete
		}
	}
}

// ExternalRow has no raw event payload. In Busy mode even the reference is
// empty. The caller must never serialize any provider identifiers.
type ExternalRow struct {
	Display                          dto4calendarius.ExternalEvent
	ID                               string
	UID, Organizer, Series, Original string
}

func FromSneat(e *cal.Event) bool {
	return markerOf(e) != "" || strings.HasSuffix(strings.ToLower(e.ICalUID), "@sneat.app") || (strings.HasPrefix(e.Id, "5ea7") && len(e.Id) >= 89) || (strings.HasPrefix(e.ICalUID, "5ea7") && len(e.ICalUID) >= 89)
}
func eventRange(e *cal.Event, zone *time.Location) (string, string, bool) {
	if e.Start == nil || e.End == nil && !e.EndTimeUnspecified {
		return "", "", false
	}
	if e.EndTimeUnspecified {
		start, err := time.Parse(time.RFC3339, e.Start.DateTime)
		return start.In(zone).Format(time.RFC3339), "", err == nil
	}
	if e.Start.Date != "" || e.End.Date != "" {
		a, err := time.Parse(time.DateOnly, e.Start.Date)
		b, err2 := time.Parse(time.DateOnly, e.End.Date)
		return e.Start.Date, e.End.Date, err == nil && err2 == nil && a.Before(b) && e.Start.DateTime == "" && e.End.DateTime == ""
	}
	a, err := time.Parse(time.RFC3339, e.Start.DateTime)
	b, err2 := time.Parse(time.RFC3339, e.End.DateTime)
	return a.In(zone).Format(time.RFC3339), b.In(zone).Format(time.RFC3339), err == nil && err2 == nil && !b.Before(a)
}

type Page struct {
	Token string
	Limit int
}

func (src Source) Visible(ctx context.Context, s *cal.Service, from, to time.Time, titles bool, cursor *Page) ([]ExternalRow, error) {
	var rows []ExternalRow
	token := cursor.Token
	seen := map[string]bool{}
	pages := map[string]bool{}
	for {
		pages[token] = true
		call := s.Events.List(src.ID).MaxResults(int64(cursor.Limit - len(rows))).PageToken(token).SingleEvents(true).OrderBy("startTime").TimeMin(from.Format(time.RFC3339)).TimeMax(to.Format(time.RFC3339)).TimeZone(from.Location().String()).Context(ctx)
		fields := "nextPageToken,accessRole,items(id,iCalUID,organizer/email,originalStartTime,recurringEventId,status,start,end,transparency,endTimeUnspecified,extendedProperties/private)"
		if titles {
			fields = "nextPageToken,accessRole,items(id,iCalUID,organizer/email,originalStartTime,recurringEventId,status,start,end,transparency,endTimeUnspecified,extendedProperties/private,summary)"
		}
		page, err := call.Fields(googleapi.Field(fields)).Do()
		if err != nil {
			return nil, classify(err)
		}
		if page.AccessRole != "reader" && page.AccessRole != "writer" && page.AccessRole != "owner" {
			return nil, ErrGrant
		}
		for _, e := range page.Items {
			if e == nil || e.Id == "" || seen[e.Id] {
				return nil, ErrIncomplete
			}
			seen[e.Id] = true
			if e.Status == "cancelled" || FromSneat(e) {
				continue
			}
			start, end, ok := eventRange(e, from.Location())
			if !ok || len(rows) >= cursor.Limit {
				return nil, ErrIncomplete
			}
			if e.Start.Date != "" && (start >= to.Format(time.DateOnly) || end <= from.Format(time.DateOnly)) {
				continue
			}
			row := ExternalRow{Display: dto4calendarius.ExternalEvent{Title: "Busy", Start: start, End: end}}
			row.UID, row.Organizer = identity(e)
			row.Series = e.Id
			if e.RecurringEventId != "" {
				row.Series = e.RecurringEventId
				if e.OriginalStartTime != nil {
					if date, err := time.Parse(time.RFC3339, e.OriginalStartTime.DateTime); err == nil {
						row.Original = date.UTC().Format(time.RFC3339Nano)
					}
				}
				if row.Original == "" {
					row.UID = ""
				}
			}
			if e.Transparency == "transparent" {
				row.Display.Title = "Free"
			}
			if titles && strings.TrimSpace(e.Summary) != "" {
				row.Display.Title = e.Summary
				row.ID = e.Id
			}
			rows = append(rows, row)
		}
		token = page.NextPageToken
		if token != "" && pages[token] {
			return nil, ErrIncomplete
		}
		if token == "" || len(rows) == cursor.Limit {
			cursor.Token = token
			return rows, nil
		}
	}
}

package googlecal

import (
	"fmt"
	"github.com/stretchr/testify/require"
	cal "google.golang.org/api/calendar/v3"
	"net/http"
	"strings"
	"testing"
	"time"
)

func sourceInstance(i int) *cal.Event {
	a := time.Date(2026, 1, 6, 9, 0, 0, 0, time.UTC).AddDate(0, 0, i*7)
	return &cal.Event{Id: fmt.Sprintf("event%d", i), Etag: "etag", ICalUID: "origin", Organizer: &cal.EventOrganizer{Email: "OWNER@EXAMPLE.COM"}, RecurringEventId: "series", Summary: "School", OriginalStartTime: instant(a, false), Start: instant(a, false), End: instant(a.Add(time.Hour), false), Status: "confirmed"}
}
func TestSourceRule(t *testing.T) {
	day := time.Date(2026, 1, 6, 9, 0, 0, 0, time.UTC)
	for rule, n := range map[string]int{
		"RRULE:FREQ=WEEKLY;COUNT=3":                     3,
		"RRULE:FREQ=WEEKLY;UNTIL=20260120T090000Z":      3,
		"RRULE:FREQ=WEEKLY;UNTIL=20300120T090000Z":      0,
		"RRULE:FREQ=WEEKLY;INTERVAL=1;BYDAY=TU;COUNT=1": 1,
		"RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=10":           0,
		"RRULE:FREQ=WEEKLY;COUNT=101":                   0,
		"RRULE:FREQ=WEEKLY;COUNT=2;COUNT=3":             0,
		"RRULE:FREQ=WEEKLY;BYMONTH=1;COUNT=1":           0,
		"RRULE:FREQ=WEEKLY":                             0,
		"RRULE:FREQ=DAILY":                              0,
		"EXDATE:20260117":                               0,
	} {
		require.Equal(t, n, weeklyCount(rule, day), rule)
	}
}
func TestSourceProjection(t *testing.T) {
	for _, mode := range []string{"future-later", "invalid-anchor", "master-link", "bad-master", "master-offline", "missing-uid", "draft", "draft-master", "master-cancel", "exception-cancel", "rule-cancel", "malformed", "series", "future", "one", "single", "cancel", "id", "offline", "wrong", "organizer", "master", "date", "master-fail", "mismatch", "unbounded", "empty", "instance-fail", "missing", "extra", "cycle", "corrupt", "etag", "moved", "unlisted", "single-series", "no-time"} {
		t.Run(mode, func(t *testing.T) {
			src := Source{ID: "calendar"}
			scope, id := "series", "event1"
			if mode == "id" {
				id = "."
			}
			switch mode {
			case "one", "single", "cancel", "no-time", "exception-cancel":
				scope = "one"
			case "future", "future-later", "invalid-anchor":
				scope = "future"
			}
			s := service(t, func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "GET", r.Method)
				if strings.HasSuffix(r.URL.Path, "/instances") {
					require.Equal(t, "true", r.URL.Query().Get("showDeleted"))
					page := cal.Events{Items: []*cal.Event{sourceInstance(0), sourceInstance(1), sourceInstance(2)}}
					switch mode {
					case "master-link":
						require.Equal(t, "UTC", r.URL.Query().Get("timeZone"))
						page.Items[1].OriginalStartTime.DateTime = "2026-01-13T04:00:00-05:00"
					case "malformed":
						page.Items[1].OriginalStartTime.DateTime = "bad"
					case "instance-fail":
						return apiError(500, "offline")
					case "missing":
						page.Items = page.Items[:1]
					case "extra":
						page.Items = append(page.Items, sourceInstance(3))
					case "cycle":
						page.Items = nil
						page.NextPageToken = "same"
					case "corrupt":
						page.Items[0].RecurringEventId = "bad"
					case "etag":
						page.Items[1].Etag = "changed"
					case "moved":
						page.Items[2].Start = page.Items[1].Start
					case "unlisted":
						page.Items[1].Id = "other"
					}
					return response(200, page)
				}
				if strings.HasSuffix(r.URL.Path, "/series") {
					master := sourceInstance(0)
					master.Id = "series"
					master.RecurringEventId = ""
					master.OriginalStartTime = nil
					master.Start.TimeZone = "UTC"
					master.Recurrence = []string{"RRULE:FREQ=WEEKLY;COUNT=3"}
					switch mode {
					case "draft", "draft-master":
						master.Status = "tentative"
					case "master-cancel", "rule-cancel":
						master.Status = "cancelled"
					case "missing-uid":
						master.ICalUID = ""
					case "master-fail", "master-offline":
						return apiError(403, "denied")
					case "mismatch":
						master.ICalUID = "other"
					case "unbounded":
						master.Recurrence = []string{"RRULE:FREQ=WEEKLY"}
					case "empty":
						master.Start.TimeZone = ""
					}
					return response(200, master)
				}
				e := sourceInstance(1)
				switch mode {
				case "exception-cancel":
					e.Status = "cancelled"
					e.Organizer = nil
					e.ICalUID = ""
				case "offline":
					return apiError(503, "offline")
				case "wrong":
					e.Id = "other"
				case "organizer":
					e.Organizer = nil
				case "master":
					e.OriginalStartTime = nil
				case "date":
					e.OriginalStartTime.DateTime = "invalid"
				case "single", "single-series":
					e.RecurringEventId = ""
				case "cancel":
					e.Status = "cancelled"
				case "no-time":
					e.End = nil
				}
				return response(200, e)
			})
			var fact Fact
			var err error
			switch mode {
			case "master-link", "master-offline", "missing-uid", "draft-master", "master-cancel":
				fact, err = src.ReadMaster(t.Context(), s, "series", time.UTC)
			case "bad-master":
				fact, err = src.ReadMaster(t.Context(), s, "event1", time.UTC)
			default:
				anchor := ""
				if mode == "future-later" {
					anchor = "2026-01-06T09:00:00Z"
				}
				if mode == "invalid-anchor" {
					anchor = "2026-01-20T09:00:00Z"
				}
				fact, err = src.ReadFact(t.Context(), s, id, scope, time.UTC, anchor)
			}
			switch mode {
			case "future-later":
				require.NoError(t, err)
				require.Equal(t, 6, fact.Start.Day())
			case "exception-cancel", "master-cancel", "rule-cancel":
				require.NoError(t, err)
				require.True(t, fact.Cancelled)
				require.Equal(t, "owner@example.com", fact.Organizer)
			case "one", "single", "cancel", "series", "future", "master-link":
				require.NoError(t, err)
				require.Equal(t, "owner@example.com", fact.Organizer)
				if mode == "series" || mode == "future" || mode == "master-link" {
					require.Equal(t, "2026-01-20", fact.WeeklyThrough)
					if mode == "future" {
						require.Equal(t, 13, fact.Start.Day())
					} else {
						require.Equal(t, 6, fact.Start.Day())
					}
				}
			default:
				require.Error(t, err)
			}
		})
	}
}

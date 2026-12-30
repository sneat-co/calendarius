package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/stretchr/testify/require"
)

func TestAgendaSingleReadsDependOnDatesAndNotEventCount(t *testing.T) {
	const day = "2027-01-11"
	for _, size := range []int{5, 100} {
		for _, window := range []struct {
			last    string
			dayKeys int
		}{{day, 3}, {"2027-01-17", 9}} {
			t.Run(fmt.Sprintf("%d_%d-date-keys", size, window.dayKeys), func(t *testing.T) {
				env := newAPIEnv(t)
				all := make(happenings, size)
				for i := range size {
					all[fmt.Sprintf("e%03d", i)] = once("Short", day, "12:00", "", "13:00")
				}
				env.setHappenings(all)
				reads := make(map[string]int)
				env.db.observeRead = func(r record.Record) { reads[r.Key().Collection()]++ }
				env.db.failRead = func(collection string) error {
					if collection == "query" || collection == "happenings" {
						return errors.New("requires only keys and compact rows")
					}
					return nil
				}
				result := env.agenda(agendaQuery(day, window.last, "UTC"))
				require.Len(t, result.Events, size)
				require.Equal(t, map[string]int{"spaces": 1, "ext": 1, "days": window.dayKeys}, reads)
				require.Zero(t, env.db.writes)
			})
		}
	}
}

func TestAgendaOnlyReadsRelevantSingleReferencesByKey(t *testing.T) {
	const day = "2027-03-28"
	env := newAPIEnv(t)
	env.setHappenings(happenings{
		"inRange": inZone("Europe/Dublin", once("Long", "2027-03-01", "10:00", "2027-04-04", "11:00")),
		"later":   once("Later", "2027-04-10", "10:00", "2027-05-04", "11:00"),
		"undated": changed(once("Private title", "", "", "", ""), func(h *dbo4calendarius.HappeningDbo, _ *dbo4calendarius.HappeningSlot) {
			h.Kind = dbo4calendarius.HappeningKindEvent
		}),
		"short": once("Short", day, "23:00", "2027-03-29", "01:00"),
	})
	space := dal4calendarius.NewCalendariusSpaceEntry(envSpace)
	require.NoError(t, env.db.Get(context.Background(), space.Record))
	space.Data.SingleRefs["partial"] = dbo4calendarius.SingleCalendarRef{DateMin: new(day)}
	space.Data.SingleRefs["malformed"] = dbo4calendarius.SingleCalendarRef{DateMax: new("")}
	env.set(space.Key, space.Data)
	var detailKeys []string
	env.db.observeRead = func(r record.Record) {
		if r.Key().Collection() == "happenings" {
			detailKeys = append(detailKeys, r.Key().ID.(string))
		}
	}
	env.db.failRead = func(collection string) error {
		if collection == "query" {
			return errors.New("calendar read must be keyed")
		}
		return nil
	}
	response := env.agenda(agendaQuery(day, "2027-03-29", "Europe/Dublin"))
	require.Equal(t, []string{"inRange", "short"}, eventIDs(response.Events))
	require.Equal(t, []string{"inRange"}, detailKeys)
	require.Equal(t, []dto4calendarius.AgendaUnreadable{{EventID: "undated", Reason: "it has no date"}}, response.Unreadable)
	require.Zero(t, env.db.writes)
}

func eventIDs(events []dto4calendarius.AgendaEvent) []string {
	ids := make([]string, len(events))
	for i, event := range events {
		ids[i] = event.EventID
	}
	return ids
}

func TestOrdinarySingleCalendarWritersOnRetry(t *testing.T) {
	const first, next, other = "2027-03-27", "2027-03-28", "2027-03-29"
	env := newAPIEnv(t)
	env.db.attempts = 2
	env.db.forbidReadAfterWrite = true
	create := func(title, requestID string) string {
		response := env.mustCall(envMember, "POST /v0/happenings/create_happening", fmt.Sprintf(`{"spaceID":"space1","requestID":%q,"happening":{"type":"single","status":"active","title":%q,"slots":{"s":{"repeats":"once","start":{"date":%q,"time":"23:30"},"end":{"date":%q,"time":"02:45"},"timeZone":"Europe/Dublin"}}}}`, requestID, title, first, next))
		var created dto4calendarius.CreateHappeningResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
		return created.ID
	}
	const walkRequest = "123e4567-e89b-12d3-a456-426614174000"
	id := create("walk", walkRequest)
	require.Equal(t, id, create("walk", walkRequest))
	companion := create("companion", "123e4567-e89b-12d3-a456-426614174001")
	require.Len(t, env.loadDay(first).Data.Singles, 2)
	require.Len(t, env.loadDay(next).Data.Singles, 2)
	env.mustCall(envMember, "POST /v0/happenings/update_happening_texts", fmt.Sprintf(`{"spaceID":"space1","happeningType":"single","happeningID":%q,"title":"Updated","description":"Private details"}`, id))
	require.Equal(t, "Updated", env.loadDay(first).Data.Singles[id].Title)
	require.Equal(t, "Updated", env.loadDay(next).Data.Singles[id].Title)
	target := fmt.Sprintf(`{"spaceID":"space1","happeningType":"single","happeningID":%q`, id)
	env.setContacts()
	require.Equal(t, []string{}, *env.loadDay(first).Data.Singles[id].ContactIDs)
	env.mustCall(envMember, "POST /v0/happenings/add_participants", target+`,"contacts":[{"id":"cm","spaceID":"space1","role":"participant"}]}`)
	require.Equal(t, []string{"cm"}, *env.loadDay(first).Data.Singles[id].ContactIDs)
	require.Equal(t, []string{"cm"}, *env.loadDay(next).Data.Singles[id].ContactIDs)
	env.mustCall(envMember, "POST /v0/happenings/remove_participants", target+`,"contacts":[{"id":"cm","spaceID":"space1","role":"participant"}]}`)
	require.Equal(t, []string{}, *env.loadDay(first).Data.Singles[id].ContactIDs)
	env.mustCall(envMember, "POST /v0/happenings/cancel_happening", target+`,"reason":"Private reason"}`)
	require.Equal(t, dbo4calendarius.HappeningStatusCanceled, env.loadDay(next).Data.Singles[id].Status)
	env.mustCall(envMember, "POST /v0/happenings/revoke_happening_cancellation", target+`}`)
	require.Equal(t, dbo4calendarius.HappeningStatusActive, env.loadDay(next).Data.Singles[id].Status)
	env.mustCall(envMember, "POST /v0/happenings/update_slot", target+fmt.Sprintf(`,"slot":{"id":"s","repeats":"once","start":{"date":%q,"time":"10:00"},"end":{"time":"11:00"}}}`, other))
	require.NotContains(t, env.loadDay(first).Data.Singles, id)
	require.Contains(t, env.loadDay(first).Data.Singles, companion)
	require.NotContains(t, env.loadDay(next).Data.Singles, id)
	require.Contains(t, env.loadDay(other).Data.Singles, id)
	env.mustCall(envMember, "DELETE /v0/happenings/delete_slot", target+`,"slotID":"s"}`)
	require.NotContains(t, env.loadDay(other).Data.Singles, id)
	env.mustCall(envMember, "DELETE /v0/happenings/delete_happening", fmt.Sprintf(`{"spaceID":"space1","happeningType":"single","happeningID":%q}`, companion))
	require.NotContains(t, env.loadDay(first).Data.Singles, companion)
	require.NotContains(t, env.loadDay(next).Data.Singles, companion)
}

func TestAgendaKeepsDateOnlyEventsOnSkippedCivilDates(t *testing.T) {
	const day = "2011-12-30" // skipped when Samoa crossed the date line
	env := newAPIEnv(t)
	env.setHappenings(happenings{"dated": once("Whole day", day, "", "", "")})
	result := env.agenda(agendaQuery(day, day, "Pacific/Apia"))
	require.Equal(t, []string{"dated"}, eventIDs(result.Events))
	require.True(t, result.Events[0].AllDay)
}

func TestAgendaNamesMalformedDatedSlotsAndIgnoresInvalidBriefs(t *testing.T) {
	const day = "2027-01-11"
	env := newAPIEnv(t)
	h := once("Incomplete", day, "10:00", "", "11:00")
	h.Slots["s1"].Start.Date = ""
	env.setHappenings(happenings{
		"incomplete": h,
		"long":       once("authoritative", day, "10:00", "2027-01-25", "11:00"),
	})
	d := env.loadDay(day)
	d.Data.Singles["nil"] = nil
	d.Data.Singles["wrong-type"] = &dbo4calendarius.SingleCalendarBrief{Type: dbo4calendarius.HappeningTypeRecurring}
	d.Data.Singles["long"] = &dbo4calendarius.SingleCalendarBrief{Type: dbo4calendarius.HappeningTypeSingle, Title: "stale"}
	env.set(d.Key, d.Data)
	response := env.agenda(agendaQuery(day, day, "UTC"))
	require.Equal(t, []string{"long"}, eventIDs(response.Events))
	require.Equal(t, "authoritative", response.Events[0].Title)
	require.Equal(t, []dto4calendarius.AgendaUnreadable{{EventID: "incomplete", Title: "Incomplete", When: "10:00 - 11:00", Reason: "it has no date"}}, response.Unreadable)
}

func TestSingleCalendarRouteReadFailureRollsBackCanonicalMutation(t *testing.T) {
	const day = "2027-01-11"
	env := newAPIEnv(t)
	change := once("Existing", day, "10:00", "", "11:00")
	env.setHappenings(happenings{"existing": change})
	env.db.failRead = func(collection string) error {
		if collection == "days" {
			return errors.New("day read failed")
		}
		return nil
	}
	create := env.call(envMember, "POST /v0/happenings/create_happening",
		`{"spaceID":"space1","happening":{"type":"single","status":"active","title":"New","slots":{"s":{"repeats":"once","start":{"date":"2027-01-11","time":"09:00"},"end":{"time":"10:00"}}}}}`)
	require.GreaterOrEqual(t, create.Code, 400)
	require.Contains(t, create.Body.String(), "day read failed")
	remove := env.call(envMember, "DELETE /v0/happenings/delete_happening",
		`{"spaceID":"space1","happeningType":"single","happeningID":"existing"}`)
	require.GreaterOrEqual(t, remove.Code, 400)
	require.Contains(t, remove.Body.String(), "day read failed")
	require.Zero(t, env.db.writes)
	require.Contains(t, env.loadDay(day).Data.Singles, "existing")
	entry := dbo4calendarius.NewHappeningEntry(envSpace, "existing")
	require.NoError(t, env.db.Get(context.Background(), entry.Record))
}

package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/require"
)

const exportRoute = "POST /v0/happenings/calendar_file"

func (env *apiEnv) download(id, slot, date string) dto4calendarius.CalendarFile {
	env.t.Helper()
	payload := fmt.Sprintf(`{"spaceID":"space1","happeningID":%q,"slotID":%q,"originalDate":%q}`, id, slot, date)
	w := env.mustCall(envMember, exportRoute, payload)
	require.Contains(env.t, w.Header().Get("Cache-Control"), "no-store")
	var response dto4calendarius.CalendarFile
	require.NoError(env.t, json.Unmarshal(w.Body.Bytes(), &response))
	for _, line := range strings.Split(response.Content, "\r\n") {
		require.LessOrEqual(env.t, len(line), 75)
		require.True(env.t, utf8.ValidString(line))
		require.NotContains(env.t, line, "\n")
	}
	response.Content = strings.ReplaceAll(response.Content, "\r\n ", "")
	return response
}

func TestCalendarFileSingle(t *testing.T) {
	env := newAPIEnv(t)
	h := inZone("Europe/Dublin", once("One; two, "+strings.Repeat("🎻", 58)+"\r\nATTENDEE:bad\t", "2027-03-29", "23:30", "", "00:30"))
	h.Description = "private"
	h.Slots["s2"] = slotFor("2027-04-04", "", "2027-04-05", "")
	env.setHappenings(happenings{"a": h})
	all := env.download("a", "", "")
	require.Empty(t, all.Problem)
	require.Equal(t, 2, strings.Count(all.Content, "BEGIN:VEVENT"))
	require.Contains(t, all.Content, "DTSTART:20270329T223000Z\r\nDTEND:20270329T233000Z")
	require.Contains(t, all.Content, "DTSTART;VALUE=DATE:20270404\r\nDTEND;VALUE=DATE:20270406")
	require.Contains(t, all.Content, `SUMMARY:One\; two\, `+strings.Repeat("🎻", 58)+`\nATTENDEE:bad`)
	require.NotContains(t, all.Content, "private")
	require.NotContains(t, all.Content, "\r\nATTENDEE")
	h.Title = "Other"
	env.setHappenings(happenings{"a": h})
	first := env.download("a", "s1", "")
	require.Equal(t, 1, strings.Count(first.Content, "BEGIN:VEVENT"))
	require.Equal(t, strings.Split(all.Content, "\r\n")[5], strings.Split(first.Content, "\r\n")[5])
	require.NotEmpty(t, env.download("a", "missing", "").Problem)
	require.NotEmpty(t, env.download("a", "s1", "2027-03-29").Problem)
}

func TestCalendarFileWeekly(t *testing.T) {
	env := newAPIEnv(t)
	h := inZone("America/New_York", weekly("Swim", "09:00", "10:00", "su"))
	slot := h.Slots["s1"]
	slot.Start.Date = "2026-03-01"
	slot.End.Date = "2026-11-15"
	env.setHappenings(happenings{"swim": h})
	env.setDay("2026-03-08", "swim", dbo4calendarius.SlotAdjustment{Cancellation: &dbo4calendarius.Cancellation{At: time.Now()}})
	env.setDay("2026-03-15", "swim", dbo4calendarius.SlotAdjustment{Adjustment: slotFor("2026-03-16", "10:00", "", "11:30")})
	env.setDay("2026-03-22", "swim", dbo4calendarius.SlotAdjustment{})
	full := env.download("swim", "", "")
	require.Empty(t, full.Problem)
	require.Equal(t, 2, strings.Count(full.Content, "BEGIN:VEVENT"), full.Content)
	require.Contains(t, full.Content, "BEGIN:VTIMEZONE")
	require.Contains(t, full.Content, "DTSTART;TZID=America/New_York:20260301T090000")
	require.Contains(t, full.Content, "RRULE:FREQ=WEEKLY;BYDAY=SU;UNTIL=20261116T045959Z")
	require.Contains(t, full.Content, "EXDATE;TZID=America/New_York:20260308T090000")
	require.Contains(t, full.Content, "RECURRENCE-ID;TZID=America/New_York:20260315T090000")
	require.Contains(t, full.Content, "DTSTART:20260316T140000Z")
	require.Contains(t, full.Content, "DTEND:20260316T153000Z")
	moved := env.download("swim", "s1", "2026-03-15")
	require.Contains(t, moved.Content, "DTSTART:20260316T140000Z")
	require.NotContains(t, moved.Content, "RRULE")
	require.NotContains(t, moved.Content, "RECURRENCE-ID")
	require.NotEmpty(t, env.download("swim", "s1", "2026-03-08").Problem)
	require.NotEmpty(t, env.download("swim", "s1", "2026-03-16").Problem)
	require.Contains(t, env.download("swim", "s1", "2026-11-01").Content, "DTSTART:20261101T140000Z")
	slot.End.Date = ""
	env.setHappenings(happenings{"swim": h})
	require.Contains(t, env.download("swim", "", "").Content, "RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU")
	slot.Start.Time = "02:30"
	slot.End.Time = "04:00"
	env.setHappenings(happenings{"gap": h})
	require.NotEmpty(t, env.download("gap", "", "").Problem)
	require.Contains(t, env.download("gap", "s1", "2026-03-08").Content, "DTSTART:20260308T073000Z")
	slot.Start.Time = "01:30"
	env.setHappenings(happenings{"fold": h})
	require.Contains(t, env.download("fold", "s1", "2026-11-01").Content, "DTSTART:20261101T053000Z")
}

func TestCalendarFileFailures(t *testing.T) {
	const body = `{"spaceID":"space1","happeningID":"a"}`
	env := newAPIEnv(t)
	env.setHappenings(happenings{"a": inZone("UTC", weekly("Private", "10:00", "11:00", "mo"))})
	for _, invalid := range []string{"{", "{}", `{"spaceID":"space1","happeningID":"a/b"}`, `{"spaceID":"space1","happeningID":"a","originalDate":"x"}`} {
		require.Equal(t, http.StatusBadRequest, env.call(envMember, exportRoute, invalid).Code)
	}
	for _, collection := range []string{"happenings", "query"} {
		env.db.failRead = func(c string) error {
			if c == collection {
				return errors.New("unavailable")
			}
			return nil
		}
		require.Equal(t, http.StatusInternalServerError, env.call(envMember, exportRoute, body).Code)
	}
	env.db.failRead = nil
	env.removeMember(envMember)
	require.Equal(t, http.StatusUnauthorized, env.call(envMember, exportRoute, body).Code)
	unavailable := errors.New("unavailable")
	ctx := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) { return nil, unavailable })
	var r dto4calendarius.CalendarFileRequest
	_, invalidErr := facade4calendarius.CalendarFileForHappening(facade.NewContextWithUserID(ctx, envMember), r)
	require.Error(t, invalidErr)
	r.SpaceID, r.HappeningID = envSpace, "a"
	_, err := facade4calendarius.CalendarFileForHappening(facade.NewContextWithUserID(ctx, envMember), r)
	require.ErrorIs(t, err, unavailable)
}

func TestCalendarFileGuardrails(t *testing.T) {
	env := newAPIEnv(t)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.Timezone = &dbmodels.Timezone{Iana: "Europe/Dublin"} })
	h := weekly("School", "11:30", "12:00", "mo")
	slot := h.Slots["s1"]
	slot.Start.Date = "2026-03-01"
	env.setHappenings(happenings{
		"a": h,
		"b": withStatus(dbo4calendarius.HappeningStatusCanceled, once("Private", "2026-02-01", "", "", "")),
		"c": once("bad", "", "", "", ""),
		"d": once("bad", "2026-02-01", "broken", "", "09:00"),
		"e": once("bad", "2026-02-01", "12:30", "", ""),
		"f": inZone("Invalid/Zone", once("bad", "2026-02-01", "12:30", "", "13:30")),
		"g": weekly("bad", "12:30", "13:30"),
		"h": weekly("bad", "12:30", "", "tu"),
	})
	for _, id := range []string{"b", "c", "d", "e", "f", "g", "h"} {
		res := env.download(id, "", "")
		require.Empty(t, res.Content, id)
		require.NotEmpty(t, res.Problem, id)
	}
	env.setDay("2026-02-02", "a", dbo4calendarius.SlotAdjustment{Cancellation: &dbo4calendarius.Cancellation{}})
	require.Contains(t, env.download("a", "", "").Content, "TZID:Europe/Dublin")
	slot.Weeks = []int{1}
	env.setHappenings(happenings{"a": h})
	require.NotEmpty(t, env.download("a", "", "").Problem)
	slot.Weeks = nil
	slot.End.Date = "2140-01-01"
	env.setHappenings(happenings{"a": h})
	require.NotEmpty(t, env.download("a", "", "").Problem)
	slot.End.Date = ""
	slot.Start.Date = "1960-01-01"
	env.setHappenings(happenings{"a": h})
	require.NotEmpty(t, env.download("a", "", "").Problem)
	slot.Start.Date = "2026-03-01"
	slot.End.Time = "invalid"
	env.setHappenings(happenings{"a": h})
	require.NotEmpty(t, env.download("a", "", "").Problem)
	slot.End.Time = "12:00"
	h.Adjustments.Slots = map[string]*dbo4calendarius.SlotAdjustment{"s1": {Adjustment: slotFor("2026-03-02", "11:30", "", "12:00"), Cancellation: &dbo4calendarius.Cancellation{}}}
	env.setHappenings(happenings{"a": h})
	require.Contains(t, env.download("a", "", "").Content, "EXDATE;TZID=Europe/Dublin:20260302T113000")
	env.setDay("2026-03-09", "a", dbo4calendarius.SlotAdjustment{Adjustment: slotFor("2026-03-09", "broken", "", "12:00")})
	require.NotEmpty(t, env.download("a", "s1", "2026-03-09").Problem)
	require.NotEmpty(t, env.download("a", "", "").Problem)
	for i := range 101 {
		env.setDay(time.Date(2026, 4, i+1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), "a", dbo4calendarius.SlotAdjustment{})
	}
	require.Contains(t, env.download("a", "", "").Problem, "one occurrence")
}

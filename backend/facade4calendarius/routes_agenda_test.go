package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const agendaRoute = "GET /v0/happenings/agenda"

func agendaQuery(from, to, zone string) url.Values {
	query := url.Values{"spaceID": {string(envSpace)}, "from": {from}, "to": {to}}
	if zone != "" {
		query.Set("timeZone", zone)
	}
	return query
}

func (env *apiEnv) agenda(query url.Values) (response dto4calendarius.AgendaResponse) {
	env.t.Helper()
	body := env.mustCall(envMember, agendaRoute, query).Body.Bytes()
	require.NoError(env.t, json.Unmarshal(body, &response))
	return response
}

// lines shows events as "id start end status".
func lines(events []dto4calendarius.AgendaEvent) []string {
	result := []string{}
	for _, e := range events {
		line := e.EventID + " " + e.Start + " " + e.End
		if e.Status != dto4calendarius.AgendaStatusActive {
			line += " " + e.Status
		}
		result = append(result, line)
	}
	return result
}

type happenings = map[string]*dbo4calendarius.HappeningDbo

func inZone(zone string, happening *dbo4calendarius.HappeningDbo) *dbo4calendarius.HappeningDbo {
	return changed(happening, func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) { slot.TimeZone = zone })
}

func changed(happening *dbo4calendarius.HappeningDbo, change func(happening *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot)) *dbo4calendarius.HappeningDbo {
	change(happening, happening.Slots["s1"])
	return happening
}

func withStatus(status string, happening *dbo4calendarius.HappeningDbo) *dbo4calendarius.HappeningDbo {
	happening.Status = status
	return happening
}

func (env *apiEnv) setDay(date, happeningID string, change dbo4calendarius.SlotAdjustment) {
	env.set(dbo4calendarius.NewCalendarDayKey(envSpace, date), &dbo4calendarius.CalendarDayDbo{
		HappeningIDs: []string{happeningID},
		HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{
			happeningID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": &change}},
		},
	})
}

func movedAgendaFixture(id, origin, destination, start, end, zone string) dbo4calendarius.MovedOccurrence {
	return dbo4calendarius.MovedOccurrence{
		HappeningID: id, SlotID: "s1", OriginalDate: origin, TimeZone: zone,
		Start: dbo4calendarius.DateTime{Date: destination, Time: start},
		End:   dbo4calendarius.DateTime{Date: destination, Time: end},
	}
}

// Store both sides of fixtures that represent moves produced by the writer.
func (env *apiEnv) setIndexedAgendaMoves(moves ...dbo4calendarius.MovedOccurrence) {
	days := make(map[string]*dbo4calendarius.CalendarDayDbo)
	for _, move := range moves {
		days[move.Start.Date] = &dbo4calendarius.CalendarDayDbo{}
	}
	for _, move := range moves {
		day := days[move.Start.Date]
		day.MovedHere = append(day.MovedHere, move)
		source := slotFor(move.Start.Date, move.Start.Time, move.End.Date, move.End.Time)
		source.TimeZone = move.TimeZone
		env.setDay(move.OriginalDate, move.HappeningID, dbo4calendarius.SlotAdjustment{Adjustment: source})
	}
	for date, day := range days {
		env.set(dbo4calendarius.NewCalendarDayKey(envSpace, date), day)
	}
}

func TestAgendaPlacesEvents(t *testing.T) {
	const (
		dublin = "Europe/Dublin"      // 2027: +01:00 from 28 March to 31 October
		east   = "Pacific/Kiritimati" // +14:00
		west   = "Pacific/Pago_Pago"  // -11:00
		cairo  = "Africa/Cairo"       // 2027-04-30 starts at 01:00
		lisbon = "Atlantic/Azores"    // 2027-10-31 has 00:00 twice
		mo, su = dbo4calendarius.Monday2, dbo4calendarius.Sunday2
	)
	at := func(year, month, day int) *dbo4calendarius.Cancellation {
		return &dbo4calendarius.Cancellation{At: time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC), By: dbmodels.ByUser{UID: envMember}}
	}
	moved := func(startDate, startTime, endTime string) dbo4calendarius.SlotAdjustment {
		return dbo4calendarius.SlotAdjustment{Adjustment: slotFor(startDate, startTime, "", endTime)}
	}
	for _, tt := range []struct {
		name           string
		from, to, zone string
		happenings     happenings
		days           map[string]dbo4calendarius.SlotAdjustment // of "a"
		moves          []dbo4calendarius.MovedOccurrence
		want           []string
	}{
		{
			name: "a weekly event keeps its local time when summer time starts", from: "2027-03-21", to: "2027-03-28", zone: dublin,
			happenings: happenings{"a": inZone(dublin, weekly("A", "16:00", "17:00", su))},
			want:       []string{"a 2027-03-21T16:00:00+00:00 2027-03-21T17:00:00+00:00", "a 2027-03-28T16:00:00+01:00 2027-03-28T17:00:00+01:00"},
		},
		{
			name: "and when it ends", from: "2027-10-24", to: "2027-10-31", zone: dublin,
			happenings: happenings{"a": inZone(dublin, weekly("A", "16:00", "17:00", su))},
			want:       []string{"a 2027-10-24T16:00:00+01:00 2027-10-24T17:00:00+01:00", "a 2027-10-31T16:00:00+00:00 2027-10-31T17:00:00+00:00"},
		},
		{
			name: "a night shift ends by the clock when the clocks change", from: "2027-03-27", to: "2027-03-28", zone: dublin,
			happenings: happenings{
				"a": inZone(dublin, weekly("A", "23:00", "07:00", dbo4calendarius.Saturday2)),
				"b": inZone(dublin, once("B", "2027-03-27", "23:30", "", "07:30")),
			},
			want: []string{"a 2027-03-27T23:00:00+00:00 2027-03-28T07:00:00+01:00", "b 2027-03-27T23:30:00+00:00 2027-03-28T07:30:00+01:00"},
		},
		{
			name: "an event in the skipped hour moves an hour later", from: "2027-03-28", to: "2027-03-28", zone: dublin,
			happenings: happenings{
				"a": inZone(dublin, weekly("A", "01:15", "01:45", su)),
				"b": inZone(dublin, once("B", "2027-03-28", "01:45", "2027-03-28", "02:00")),
			},
			want: []string{"a 2027-03-28T02:15:00+01:00 2027-03-28T02:45:00+01:00", "b 2027-03-28T02:45:00+01:00 2027-03-28T03:00:00+01:00"},
		},
		{
			name: "an event with offsets in the repeated hour", from: "2027-10-31", to: "2027-10-31", zone: dublin,
			happenings: happenings{"a": changed(inZone(dublin, once("A", "2027-10-31", "01:50", "", "01:10")),
				func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.UTCOffset, slot.EndUTCOffset = "+01:00", "+00:00"
				})},
			want: []string{"a 2027-10-31T01:50:00+01:00 2027-10-31T01:10:00+00:00"},
		},
		{
			name: "a day without midnight starts an hour later", from: "2027-04-30", to: "2027-04-30", zone: cairo,
			happenings: happenings{
				"a": inZone(cairo, once("A", "2027-04-29", "23:00", "", "23:59")),
				"b": inZone(cairo, once("B", "2027-04-30", "01:00", "", "02:00")),
			},
			want: []string{"b 2027-04-30T01:00:00+03:00 2027-04-30T02:00:00+03:00"},
		},
		{
			name: "a day with two midnights starts at the first", from: "2027-10-31", to: "2027-10-31", zone: lisbon,
			happenings: happenings{"a": changed(inZone(lisbon, once("A", "2027-10-31", "00:15", "", "00:30")),
				func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.UTCOffset, slot.EndUTCOffset = "+00:00", "+00:00"
				})},
			want: []string{"a 2027-10-31T00:15:00+00:00 2027-10-31T00:30:00+00:00"},
		},
		{
			name: "seen from the other side of the date line, two dates earlier", from: "2027-01-08", to: "2027-01-08", zone: west,
			happenings: happenings{
				"a": inZone(east, weekly("A", "00:30", "00:45", su)),
				"b": inZone(east, once("B", "2027-01-10", "00:30", "", "00:45")),
			},
			want: []string{"a 2027-01-08T23:30:00-11:00 2027-01-08T23:45:00-11:00", "b 2027-01-08T23:30:00-11:00 2027-01-08T23:45:00-11:00"},
		},
		{
			name: "and two dates later", from: "2027-01-10", to: "2027-01-10", zone: east,
			happenings: happenings{
				"a": inZone(west, weekly("A", "23:30", "23:45", dbo4calendarius.Friday2)),
				"b": inZone(west, once("B", "2027-01-08", "23:30", "", "23:45")),
			},
			want: []string{"a 2027-01-10T00:30:00+14:00 2027-01-10T00:45:00+14:00", "b 2027-01-10T00:30:00+14:00 2027-01-10T00:45:00+14:00"},
		},
		{
			name: "an event across midnight is on both days", from: "2027-01-11", to: "2027-01-11", zone: dublin,
			happenings: happenings{
				"a":       weekly("A", "23:00", "01:00", su, mo),
				"b":       once("B", "2027-01-10", "23:30", "2027-01-11", "00:30"),
				"touches": once("C", "2027-01-10", "23:00", "2027-01-11", "00:00"),
				"next":    once("D", "2027-01-12", "00:00", "", "01:00"),
				"instant": once("E", "2027-01-11", "00:00", "", "00:00"),
			},
			want: []string{
				"a 2027-01-10T23:00:00+00:00 2027-01-11T01:00:00+00:00",
				"b 2027-01-10T23:30:00+00:00 2027-01-11T00:30:00+00:00",
				"instant 2027-01-11T00:00:00+00:00 2027-01-11T00:00:00+00:00",
				"a 2027-01-11T23:00:00+00:00 2027-01-12T01:00:00+00:00",
			},
		},
		{
			name: "an occurrence that is moved out of the range", from: "2027-01-11", to: "2027-01-11", zone: dublin,
			happenings: happenings{"a": weekly("A", "16:00", "17:00", mo)},
			moves:      []dbo4calendarius.MovedOccurrence{movedAgendaFixture("a", "2027-01-11", "2027-01-12", "16:00", "17:00", dublin)},
			want:       []string{},
		},
		{
			name: "occurrences that are moved into the range", from: "2027-01-13", to: "2027-01-13", zone: dublin,
			happenings: happenings{"a": weekly("A", "16:00", "17:00", mo)},
			moves: []dbo4calendarius.MovedOccurrence{
				movedAgendaFixture("a", "2027-01-11", "2027-01-13", "18:00", "20:30", dublin),
				movedAgendaFixture("a", "2027-01-18", "2027-01-13", "16:00", "17:00", dublin),
				movedAgendaFixture("a", "2027-01-25", "2027-01-13", "09:00", "10:00", dublin),
			},
			want: []string{
				"a 2027-01-13T09:00:00+00:00 2027-01-13T10:00:00+00:00",
				"a 2027-01-13T16:00:00+00:00 2027-01-13T17:00:00+00:00",
				"a 2027-01-13T18:00:00+00:00 2027-01-13T20:30:00+00:00",
			},
		},
		{
			name: "an occurrence that is moved to another zone", from: "2027-01-11", to: "2027-01-11", zone: dublin,
			happenings: happenings{"a": weekly("A", "16:00", "17:00", mo)},
			days: map[string]dbo4calendarius.SlotAdjustment{"2027-01-11": func() dbo4calendarius.SlotAdjustment {
				change := moved("2027-01-11", "10:00", "11:00")
				change.Adjustment.TimeZone = "Europe/Paris"
				return change
			}()},
			want: []string{"a 2027-01-11T09:00:00+00:00 2027-01-11T10:00:00+00:00"},
		},
		{
			name: "cancelled events stay, deleted and archived ones do not", from: "2027-01-04", to: "2027-01-11", zone: dublin,
			happenings: happenings{
				"a":        weekly("A", "16:00", "17:00", mo),
				"b":        withStatus("canceled", weekly("B", "18:00", "19:00", mo)),
				"c":        withStatus("canceled", once("C", "2027-01-05", "10:00", "", "11:00")),
				"deleted":  withStatus("deleted", weekly("D", "16:00", "17:00", mo)),
				"archived": withStatus("archived", once("E", "2027-01-05", "10:00", "", "11:00")),
				"legacy": changed(weekly("F", "20:00", "21:00", mo), func(happening *dbo4calendarius.HappeningDbo, _ *dbo4calendarius.HappeningSlot) {
					happening.Adjustments.Slots = map[string]*dbo4calendarius.SlotAdjustment{"s1": {
						Cancellation: at(2027, 1, 1), Adjustment: slotFor("2027-01-04", "20:00", "", "21:00"),
					}}
				}),
			},
			days: map[string]dbo4calendarius.SlotAdjustment{"2027-01-11": {Cancellation: at(2027, 1, 1)}},
			want: []string{
				"a 2027-01-04T16:00:00+00:00 2027-01-04T17:00:00+00:00",
				"b 2027-01-04T18:00:00+00:00 2027-01-04T19:00:00+00:00 cancelled",
				"legacy 2027-01-04T20:00:00+00:00 2027-01-04T21:00:00+00:00 cancelled",
				"c 2027-01-05T10:00:00+00:00 2027-01-05T11:00:00+00:00 cancelled",
				"a 2027-01-11T16:00:00+00:00 2027-01-11T17:00:00+00:00 cancelled",
				"b 2027-01-11T18:00:00+00:00 2027-01-11T19:00:00+00:00 cancelled",
				"legacy 2027-01-11T20:00:00+00:00 2027-01-11T21:00:00+00:00",
			},
		},
		{
			name: "events of several days", from: "2027-07-10", to: "2027-07-11", zone: dublin,
			happenings: happenings{
				// Neither of its dates is near the agenda, and only the first is recorded.
				"camp": once("Camp", "2026-07-20", "10:00", "2027-08-01", "10:00"),
				// An Event is found however long ago it began.
				"kept": changed(once("Exhibition", "2020-01-01", "10:00", "2030-01-01", "10:00"), func(happening *dbo4calendarius.HappeningDbo, _ *dbo4calendarius.HappeningSlot) {
					happening.Kind = dbo4calendarius.HappeningKindEvent
					happening.AddDate("2030-01-01")
				}),
				"lasting": changed(once("Course", "2027-07-01", "10:00", "", ""), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.DurationInMinutes = 10 * 24 * 60
				}),
				"over": once("Over", "2027-07-01", "10:00", "2027-07-09", "10:00"),
				"year": changed(once("Over", "2026-07-20", "10:00", "", ""), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.DurationInMinutes = 2 * 24 * 60
				}),
			},
			want: []string{
				"kept 2020-01-01T10:00:00+00:00 2030-01-01T10:00:00+00:00",
				"camp 2026-07-20T10:00:00+01:00 2027-08-01T10:00:00+01:00",
				"lasting 2027-07-01T10:00:00+01:00 2027-07-11T10:00:00+01:00",
			},
		},
		{
			// The app adds a duration to the start without a carry.
			name: "ends past 59 minutes and past 23 hours", from: "2027-01-11", to: "2027-01-12", zone: dublin,
			happenings: happenings{
				"a": weekly("A", "18:30", "18:60", mo, dbo4calendarius.Tuesday2),
				"b": weekly("B", "23:00", "24:00", mo),
				"c": once("C", "2027-01-11", "18:30", "", "18:60"),
				"d": once("D", "2027-01-11", "23:00", "", "24:00"),
				"e": once("E", "2027-01-11", "23:30", "2027-01-11", "25:15"),
				"f": once("F", "2027-01-11", "18:60", "", "19:00"), // not a day later
			},
			days: map[string]dbo4calendarius.SlotAdjustment{"2027-01-12": moved("2027-01-12", "22:45", "23:75")},
			want: []string{
				"a 2027-01-11T18:30:00+00:00 2027-01-11T19:00:00+00:00",
				"c 2027-01-11T18:30:00+00:00 2027-01-11T19:00:00+00:00",
				"f 2027-01-11T19:00:00+00:00 2027-01-11T19:00:00+00:00",
				"b 2027-01-11T23:00:00+00:00 2027-01-12T00:00:00+00:00",
				"d 2027-01-11T23:00:00+00:00 2027-01-12T00:00:00+00:00",
				"e 2027-01-11T23:30:00+00:00 2027-01-12T01:15:00+00:00",
				"a 2027-01-12T22:45:00+00:00 2027-01-13T00:15:00+00:00",
			},
		},
		{
			name: "starts past 59 minutes and past 23 hours, when summer time starts", from: "2027-03-28", to: "2027-03-28", zone: dublin,
			happenings: happenings{
				"a": weekly("A", "27:00", "28:30", dbo4calendarius.Saturday2),
				"b": weekly("B", "22:60", "23:30", su),
				"c": once("C", "2027-03-27", "27:00", "2027-03-28", "04:30"),
			},
			want: []string{
				"a 2027-03-28T03:00:00+01:00 2027-03-28T04:30:00+01:00",
				"c 2027-03-28T03:00:00+01:00 2027-03-28T04:30:00+01:00",
				"b 2027-03-28T23:00:00+01:00 2027-03-28T23:30:00+01:00",
			},
		},
		{
			name: "a move to a time past 23 hours", from: "2027-01-12", to: "2027-01-12", zone: dublin,
			happenings: happenings{"a": weekly("A", "18:30", "18:60", mo)},
			days:       map[string]dbo4calendarius.SlotAdjustment{"2027-01-11": moved("", "24:15", "")},
			want:       []string{"a 2027-01-12T00:15:00+00:00 2027-01-12T00:45:00+00:00"},
		},
		{
			name: "a series ends after its last date", from: "2027-01-11", to: "2027-01-25", zone: dublin,
			happenings: happenings{
				"a": changed(weekly("A", "10:00", "11:00", mo), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.End.Date = "2027-01-18"
				}),
				"b": changed(weekly("B", "12:00", "13:00", mo), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.End.Date = "2027-01-17"
				}),
				"over": changed(weekly("C", "12:00", "13:00", mo), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.End.Date = "2027-01-10"
				}),
			},
			// The last date itself was moved to a later one.
			moves: []dbo4calendarius.MovedOccurrence{movedAgendaFixture("a", "2027-01-18", "2027-01-20", "10:00", "11:00", dublin)},
			want: []string{
				"a 2027-01-11T10:00:00+00:00 2027-01-11T11:00:00+00:00",
				"b 2027-01-11T12:00:00+00:00 2027-01-11T13:00:00+00:00",
				"a 2027-01-20T10:00:00+00:00 2027-01-20T11:00:00+00:00",
			},
		},
		{
			name: "a legacy source-only adjustment keeps its original date", from: "2027-01-11", to: "2027-01-11", zone: dublin,
			happenings: happenings{"a": weekly("A", "10:00", "11:00", mo)},
			days:       map[string]dbo4calendarius.SlotAdjustment{"2027-01-11": moved("2026-09-07", "12:00", "13:00")},
			want:       []string{"a 2027-01-11T12:00:00+00:00 2027-01-11T13:00:00+00:00"},
		},
		{
			name: "legacy forms", from: "2027-01-11", to: "2027-01-11", zone: dublin,
			happenings: happenings{
				"noEnd": once("A", "2027-01-11", "10:00", "", ""),
				"noRepeats": changed(once("B", "2027-01-11", "11:00", "", "11:30"), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.Repeats = ""
				}),
				"noDateMin": changed(once("C", "2027-01-11", "12:00", "", "12:30"), func(happening *dbo4calendarius.HappeningDbo, _ *dbo4calendarius.HappeningSlot) {
					happening.DateMin, happening.DateMax = "", ""
				}),
				"onceInSeries": changed(weekly("D", "13:00", "14:00", mo), func(happening *dbo4calendarius.HappeningDbo, _ *dbo4calendarius.HappeningSlot) {
					happening.Slots = once("", "2027-01-11", "13:00", "", "14:00").Slots
				}),
				// The app keeps the dates of a whole series in its slot.
				"seriesDates": changed(weekly("E", "15:00", "", mo), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.Start.Date, slot.End.Date = "2027-01-01", "2027-06-01"
				}),
				"startsLater": changed(weekly("F", "15:00", "16:00", mo), func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
					slot.Start.Date = "2027-02-01"
				}),
			},
			want: []string{
				"noEnd 2027-01-11T10:00:00+00:00 2027-01-11T11:00:00+00:00",
				"noRepeats 2027-01-11T11:00:00+00:00 2027-01-11T11:30:00+00:00",
				"noDateMin 2027-01-11T12:00:00+00:00 2027-01-11T12:30:00+00:00",
				"onceInSeries 2027-01-11T13:00:00+00:00 2027-01-11T14:00:00+00:00",
				"seriesDates 2027-01-11T15:00:00+00:00 2027-01-11T16:00:00+00:00",
			},
		},
		{
			name: "all-day events keep their dates in every zone", from: "2027-01-11", to: "2027-01-12", zone: west,
			happenings: happenings{
				"a":      inZone(east, once("A", "2027-01-11", "", "", "")),
				"b":      once("B", "2027-01-09", "", "2027-01-11", ""),
				"before": once("C", "2027-01-10", "", "", ""),
				"after":  once("D", "2027-01-13", "", "", ""),
			},
			want: []string{"b 2027-01-09 2027-01-11", "a 2027-01-11 2027-01-11"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newAPIEnv(t)
			env.setHappenings(tt.happenings)
			for date, change := range tt.days {
				env.setDay(date, "a", change)
			}
			env.setIndexedAgendaMoves(tt.moves...)
			response := env.agenda(agendaQuery(tt.from, tt.to, tt.zone))
			assert.Equal(t, tt.want, lines(response.Events))
			assert.Empty(t, response.Unreadable)
			assert.Empty(t, response.NextCursor)
			assert.Equal(t, tt.zone, response.TimeZone)
		})
	}
}

// Nothing is left out silently: what cannot be placed is named.
func TestAgendaNamesWhatItCannotPlace(t *testing.T) {
	const day = "2027-01-11" // a Monday
	single := func(change func(happening *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot)) *dbo4calendarius.HappeningDbo {
		return changed(once("T", day, "10:00", "", "11:00"), change)
	}
	series := func(change func(happening *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot)) *dbo4calendarius.HappeningDbo {
		return changed(weekly("T", "10:00", "11:00", dbo4calendarius.Monday2), change)
	}
	repeats := func(period string) *dbo4calendarius.HappeningDbo {
		return series(func(_ *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot) {
			slot.Repeats, slot.Weekdays, slot.Start.Date = period, nil, day
		})
	}
	dateOnly := func(date string) dbo4calendarius.DateTime { return dbo4calendarius.DateTime{Date: date} }
	type (
		dbo  = *dbo4calendarius.HappeningDbo
		slot = *dbo4calendarius.HappeningSlot
	)
	const (
		noDate      = "it has no date"
		badStart    = "its start is not a valid date and time"
		badEnd      = "its end is not a valid date and time"
		endsEarly   = "it ends before it starts"
		badLength   = "its duration is not valid"
		badWeekdays = "its days of the week are not valid"
		badRepeats  = "it repeats in a way that the agenda cannot show yet"
		badChange   = "a change of one of its dates is not valid"
	)
	const (
		onDay   = "2027-01-11 10:00 - 11:00"
		mondays = "mo 10:00 - 11:00"
	)
	for name, tt := range map[string]struct {
		happening *dbo4calendarius.HappeningDbo
		change    *dbo4calendarius.HappeningSlot // of the Monday
		when      string
		reason    string
	}{
		"daily":                     {happening: repeats("daily"), when: onDay, reason: badRepeats},
		"fortnightly":               {happening: repeats("fortnightly"), when: onDay, reason: badRepeats},
		"monthly":                   {happening: repeats("monthly"), when: onDay, reason: badRepeats},
		"yearly":                    {happening: repeats("yearly"), when: onDay, reason: badRepeats},
		"no repeats in a series":    {happening: repeats(""), when: onDay, reason: badRepeats},
		"weekly but single":         {happening: single(func(_ dbo, s slot) { s.Repeats = "weekly" }), when: onDay, reason: badRepeats},
		"no slots":                  {happening: series(func(h dbo, _ slot) { h.Slots = nil }), reason: noDate},
		"empty slot":                {happening: series(func(h dbo, _ slot) { h.Slots["s1"] = nil }), reason: "a part of it is empty"},
		"empty slot of a single":    {happening: single(func(h dbo, _ slot) { h.Slots["s1"] = nil }), reason: "a part of it is empty"},
		"Event without a date":      {happening: single(func(h dbo, _ slot) { h.Kind, h.Slots, h.Dates = "event", nil, nil }), reason: noDate},
		"cancelled Event":           {happening: single(func(h dbo, _ slot) { h.Kind, h.Slots, h.Dates, h.Status = "event", nil, nil, "canceled" }), reason: noDate},
		"Event with only times":     {happening: single(func(h dbo, s slot) { h.Kind, h.Dates, s.Start.Date = "event", nil, "" }), when: "10:00 - 11:00", reason: noDate},
		"unknown zone":              {happening: single(func(_ dbo, s slot) { s.TimeZone = "Mars/Base" }), when: onDay, reason: "its time zone is not known"},
		"unknown zone of a series":  {happening: series(func(_ dbo, s slot) { s.TimeZone = "Mars/Base" }), when: mondays, reason: "its time zone is not known"},
		"start time":                {happening: single(func(_ dbo, s slot) { s.Start.Time = "9:30" }), when: "2027-01-11 9:30 - 11:00", reason: badStart},
		"start offset":              {happening: single(func(_ dbo, s slot) { s.UTCOffset = "one" }), when: onDay, reason: badStart},
		"start date":                {happening: single(func(_ dbo, s slot) { s.Start.Date = "11/01/2027" }), when: "11/01/2027 10:00 - 11:00", reason: badStart},
		"all-day start date":        {happening: single(func(_ dbo, s slot) { s.Start, s.End = dateOnly("11/01/2027"), dateOnly("") }), when: "11/01/2027", reason: badStart},
		"all-day end date":          {happening: single(func(_ dbo, s slot) { s.Start, s.End = dateOnly(day), dateOnly("2027-02-30") }), when: "2027-01-11 - 2027-02-30", reason: badEnd},
		"all-day ends early":        {happening: single(func(_ dbo, s slot) { s.Start, s.End = dateOnly(day), dateOnly("2027-01-10") }), when: "2027-01-11 - 2027-01-10", reason: endsEarly},
		"end time":                  {happening: single(func(_ dbo, s slot) { s.End.Time = "30:00" }), when: "2027-01-11 10:00 - 30:00", reason: badEnd},
		"end offset":                {happening: single(func(_ dbo, s slot) { s.EndUTCOffset = "one" }), when: onDay, reason: badEnd},
		"end date without a time":   {happening: single(func(_ dbo, s slot) { s.End = dateOnly("2027-01-12") }), when: "2027-01-11 10:00 - 2027-01-12", reason: badEnd},
		"ends early":                {happening: single(func(_ dbo, s slot) { s.End.Date = "2027-01-10" }), when: "2027-01-11 10:00 - 2027-01-10 11:00", reason: endsEarly},
		"negative duration":         {happening: single(func(_ dbo, s slot) { s.DurationInMinutes = -1 }), when: onDay, reason: badLength},
		"endless duration":          {happening: single(func(_ dbo, s slot) { s.DurationInMinutes = 1 << 50 }), when: onDay, reason: badLength},
		"series without a time":     {happening: series(func(_ dbo, s slot) { s.Start = dateOnly(day) }), when: "mo 2027-01-11 - 11:00", reason: badStart},
		"series start date":         {happening: series(func(_ dbo, s slot) { s.Start.Date = "soon" }), when: "mo soon 10:00 - 11:00", reason: badStart},
		"series end date":           {happening: series(func(_ dbo, s slot) { s.End.Date = "later" }), when: "mo 10:00 - later 11:00", reason: badEnd},
		"series without weekdays":   {happening: series(func(_ dbo, s slot) { s.Weekdays = nil }), when: "10:00 - 11:00", reason: badWeekdays},
		"series with a bad weekday": {happening: series(func(_ dbo, s slot) { s.Weekdays = []string{"mo", "monday"} }), when: "mo,monday 10:00 - 11:00", reason: badWeekdays},
		"series end time":           {happening: series(func(_ dbo, s slot) { s.End.Time = "noon" }), when: "mo 10:00 - noon", reason: badEnd},
		"longer than a week":        {happening: series(func(_ dbo, s slot) { s.End.Time = ""; s.DurationInMinutes = 8 * 24 * 60 }), when: "mo 10:00", reason: badLength},
		"moved to no real date": {
			happening: weekly("T", "10:00", "11:00", dbo4calendarius.Monday2), change: slotFor("2027-02-30", "10:00", "", "11:00"),
			when: "2027-01-11: 2027-02-30 10:00 - 11:00", reason: badChange,
		},
		"moved to an unknown zone": {
			happening: weekly("T", "10:00", "11:00", dbo4calendarius.Monday2),
			change:    inZone("Mars/Base", &dbo4calendarius.HappeningDbo{HappeningBase: dbo4calendarius.HappeningBase{Slots: map[string]slot{"s1": slotFor("", "12:00", "", "13:00")}}}).Slots["s1"],
			when:      "2027-01-11: 12:00 - 13:00", reason: badChange,
		},
		"changed to a bad end": {
			happening: weekly("T", "10:00", "11:00", dbo4calendarius.Monday2), change: slotFor(day, "10:00", "", "late"),
			when: "2027-01-11: 2027-01-11 10:00 - late", reason: badEnd,
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAPIEnv(t)
			env.setHappenings(happenings{"bad": tt.happening, "good": once("Good", day, "10:00", "", "11:00")})
			if tt.change != nil {
				env.setDay(day, "bad", dbo4calendarius.SlotAdjustment{Adjustment: tt.change})
			}
			response := env.agenda(agendaQuery(day, day, "Europe/Dublin"))
			assert.Equal(t, []dto4calendarius.AgendaUnreadable{{EventID: "bad", Title: "T", When: tt.when, Reason: tt.reason}}, response.Unreadable)
			assert.Equal(t, []string{"good 2027-01-11T10:00:00+00:00 2027-01-11T11:00:00+00:00"}, lines(response.Events))
		})
	}

	t.Run("a bad end of one date is not named on an agenda far from it", func(t *testing.T) {
		env := newAPIEnv(t)
		env.setHappenings(happenings{"bad": weekly("T", "10:00", "11:00", dbo4calendarius.Monday2)})
		env.setDay(day, "bad", dbo4calendarius.SlotAdjustment{Adjustment: slotFor(day, "10:00", "", "late")})
		assert.Empty(t, env.agenda(agendaQuery("2027-02-01", "2027-02-01", "Europe/Dublin")).Unreadable)
	})
	t.Run("an empty brief", func(t *testing.T) {
		env := newAPIEnv(t)
		env.set(dbo4spaceus.NewSpaceModuleKey(envSpace, const4calendarius.ExtensionID),
			&dbo4calendarius.CalendariusSpaceDbo{RecurringHappenings: map[string]*dbo4calendarius.CalendarHappeningBrief{"b": nil, "a": nil}})
		assert.Equal(t, []dto4calendarius.AgendaUnreadable{{EventID: "a", Reason: "a part of it is empty"}, {EventID: "b", Reason: "a part of it is empty"}},
			env.agenda(agendaQuery(day, day, "Europe/Dublin")).Unreadable)
	})
	t.Run("not when its dates are far away", func(t *testing.T) {
		env := newAPIEnv(t)
		env.setHappenings(happenings{"bad": single(func(_ dbo, s slot) { s.End.Date = "2027-01-10" })})
		assert.Empty(t, env.agenda(agendaQuery("2027-03-01", "2027-03-31", "Europe/Dublin")).Unreadable)
	})
}

func TestAgendaReturnsTheContractFields(t *testing.T) {
	env := newAPIEnv(t)
	env.setHappenings(happenings{
		"h1": weekly("Swimming", "16:00", "17:00", dbo4calendarius.Sunday2),
		"h2": once("Holiday", "2027-01-11", "", "2027-01-12", ""),
		"h3": weekly("Rent", "16:00", "17:00"),
	})
	assert.JSONEq(t, `{"timeZone": "Europe/London", "events": [
		{"eventID": "h1", "localDate": "2027-01-10", "slotID": "s1", "title": "Swimming", "start": "2027-01-10T16:00:00+00:00", "end": "2027-01-10T17:00:00+00:00", "allDay": false, "repeats": true, "status": "active"},
		{"eventID": "h2", "slotID": "s1", "title": "Holiday", "start": "2027-01-11", "end": "2027-01-12", "allDay": true, "repeats": false, "status": "active"}
	], "unreadable": [{"eventID": "h3", "title": "Rent", "when": "16:00 - 17:00", "reason": "its days of the week are not valid"}]}`,
		env.mustCall(envMember, agendaRoute, agendaQuery("2027-01-10", "2027-01-11", "Europe/London")).Body.String())

	env = newAPIEnv(t)
	assert.JSONEq(t, `{"timeZone": "UTC", "events": []}`,
		env.mustCall(envMember, agendaRoute, agendaQuery("2027-01-10", "2027-01-11", "UTC")).Body.String())
}

// What create_happening stores is on the agenda, also an Event with a date and
// no time.
func TestAgendaShowsWhatWasCreated(t *testing.T) {
	env := newAPIEnv(t)
	for _, happening := range []string{
		`{"type":"single","kind":"event","status":"active","title":"Fair","slots":{"once":{"repeats":"once","start":{"date":"2027-01-11"}}}}`,
		`{"type":"single","status":"active","title":"Party","slots":{"x":{"repeats":"once","start":{"date":"2027-01-11","time":"20:00"},"end":{"date":"2027-01-12","time":"02:00"},"timeZone":"Europe/Dublin"}}}`,
		`{"type":"recurring","status":"active","title":"Yoga","slots":{"y":{"repeats":"weekly","weekdays":["tu"],"start":{"time":"07:00"},"end":{"time":"08:00"},"timeZone":"Europe/Dublin"}}}`,
	} {
		env.mustCall(envMember, "POST /v0/happenings/create_happening", `{"spaceID":"space1","happening":`+happening+`}`)
	}
	response := env.agenda(agendaQuery("2027-01-12", "2027-01-12", "Europe/Dublin"))
	var titles []string
	for _, e := range response.Events {
		titles = append(titles, e.Title+" "+e.Start)
	}
	assert.Equal(t, []string{"Party 2027-01-11T20:00:00+00:00", "Yoga 2027-01-12T07:00:00+00:00"}, titles)

	response = env.agenda(agendaQuery("2027-01-11", "2027-01-11", "Europe/Dublin"))
	require.Len(t, response.Events, 2)
	assert.Equal(t, []any{"Fair", true, "2027-01-11", "2027-01-11"},
		[]any{response.Events[0].Title, response.Events[0].AllDay, response.Events[0].Start, response.Events[0].End})
}

// The app stores ends such as 18:60 and 24:00. create_happening and adjust_slot
// take and keep them, and the agenda reads them.
func TestAgendaShowsTimesThatTheAppDidNotCarry(t *testing.T) {
	env := newAPIEnv(t)
	create := func(happening string) string {
		body := env.mustCall(envMember, "POST /v0/happenings/create_happening", `{"spaceID":"space1","happening":`+happening+`}`).Body.Bytes()
		var created dto4calendarius.CreateHappeningResponse
		require.NoError(t, json.Unmarshal(body, &created))
		return created.ID
	}
	party := create(`{"type":"single","status":"active","title":"Party","slots":{"s1":{"repeats":"once","start":{"date":"2027-01-11","time":"23:00"},"end":{"time":"24:00"}}}}`)
	yoga := create(`{"type":"recurring","status":"active","title":"Yoga","slots":{"s1":{"repeats":"weekly","weekdays":["mo"],"start":{"time":"18:30"},"end":{"time":"18:60"}}}}`)
	env.mustCall(envMember, "POST /v0/happenings/adjust_slot", `{"spaceID":"space1","happeningType":"recurring","happeningID":"`+yoga+`","date":"2027-01-18",
		"slot":{"id":"s1","repeats":"weekly","weekdays":["mo"],"start":{"time":"23:15"},"end":{"time":"23:60"}}}`)

	stored := dbo4calendarius.NewHappeningEntry(envSpace, party)
	require.NoError(t, env.db.Get(context.Background(), stored.Record))
	assert.Equal(t, "24:00", stored.Data.Slots["s1"].End.Time, "stored as it was sent")

	response := env.agenda(agendaQuery("2027-01-11", "2027-01-18", "Europe/Dublin"))
	assert.Empty(t, response.Unreadable)
	assert.Equal(t, []string{
		yoga + " 2027-01-11T18:30:00+00:00 2027-01-11T19:00:00+00:00",
		party + " 2027-01-11T23:00:00+00:00 2027-01-12T00:00:00+00:00",
		yoga + " 2027-01-18T23:15:00+00:00 2027-01-19T00:00:00+00:00",
	}, lines(response.Events))
}

// GetActiveSingleHappenings reads at most 100 records of any date. The agenda
// must not lose an event among others.
func TestAgendaFindsAnEventAmongManyOthers(t *testing.T) {
	env := newAPIEnv(t)
	all := happenings{"wanted": once("Wanted", "2027-03-14", "10:00", "", "11:00")}
	for i := range 150 {
		date := time.Date(2026, 6, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		all[fmt.Sprintf("old%03d", i)] = once("Old", date, "10:00", "", "11:00")
	}
	env.setHappenings(all)
	// The longest agenda has more dates than one query can take.
	response := env.agenda(agendaQuery("2027-01-11", "2027-03-14", "Europe/Dublin"))
	assert.Equal(t, []string{"wanted 2027-03-14T10:00:00+00:00 2027-03-14T11:00:00+00:00"}, lines(response.Events))
}

func TestAgendaTimeZone(t *testing.T) {
	setZone := func(env *apiEnv, zone string) {
		env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.Timezone = &dbmodels.Timezone{Iana: zone} })
		env.setHappenings(happenings{"a": once("A", "2027-01-11", "10:00", "", "11:00")})
	}
	t.Run("the Space's time zone applies if none is given", func(t *testing.T) {
		env := newAPIEnv(t)
		setZone(env, "Europe/Paris")
		response := env.agenda(agendaQuery("2027-01-11", "2027-01-11", ""))
		assert.Equal(t, "Europe/Paris", response.TimeZone)
		assert.Equal(t, []string{"a 2027-01-11T10:00:00+01:00 2027-01-11T11:00:00+01:00"}, lines(response.Events))
	})
	t.Run("an event without a zone is in the Space's time", func(t *testing.T) {
		env := newAPIEnv(t)
		setZone(env, "Europe/Paris")
		assert.Equal(t, []string{"a 2027-01-11T09:00:00+00:00 2027-01-11T10:00:00+00:00"},
			lines(env.agenda(agendaQuery("2027-01-11", "2027-01-11", "Europe/London")).Events))
	})
	for name, zone := range map[string]string{"no time zone": "", "a bad time zone": "Mars/Base"} {
		t.Run(name+" of the Space", func(t *testing.T) {
			env := newAPIEnv(t)
			if zone != "" {
				setZone(env, zone)
			}
			response := env.call(envMember, agendaRoute, agendaQuery("2027-01-11", "2027-01-11", ""))
			assert.Equal(t, http.StatusBadRequest, response.Code)
			assert.Contains(t, response.Body.String(), "timeZone")
			env.mustCall(envMember, agendaRoute, agendaQuery("2027-01-11", "2027-01-11", "Europe/London"))
		})
	}
}

func TestAgendaPages(t *testing.T) {
	const day = "2027-01-11"
	newEnv := func(t *testing.T) (*apiEnv, happenings) {
		env := newAPIEnv(t)
		all := happenings{"bad": weekly("Bad", "10:00", "11:00")}
		for i := range 7 { // all at the same time
			all[fmt.Sprintf("e%d", i)] = once("E", day, "10:00", "", "11:00")
		}
		// One series that is on twice at the same time, after a move.
		all["w"] = weekly("W", "10:00", "11:00", dbo4calendarius.Monday2)
		env.setHappenings(all)
		env.setIndexedAgendaMoves(movedAgendaFixture("w", "2027-01-18", day, "10:00", "11:00", "Europe/Dublin"))
		return env, all
	}
	query := func(cursor string) url.Values {
		q := agendaQuery(day, day, "Europe/Dublin")
		q.Set("limit", "4")
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		return q
	}
	ids := func(response dto4calendarius.AgendaResponse) (ids []string) {
		for _, e := range response.Events {
			ids = append(ids, e.EventID)
		}
		return ids
	}

	t.Run("every event once", func(t *testing.T) {
		env, _ := newEnv(t)
		first := env.agenda(query(""))
		second := env.agenda(query(first.NextCursor))
		third := env.agenda(query(second.NextCursor))
		assert.Equal(t, []string{"e0", "e1", "e2", "e3"}, ids(first))
		assert.Equal(t, []string{"e4", "e5", "e6", "w"}, ids(second))
		assert.Equal(t, []string{"w"}, ids(third))
		assert.Equal(t, day, second.Events[3].LocalDate)
		assert.Equal(t, "2027-01-18", third.Events[0].LocalDate)
		assert.Equal(t, second.Events[3].Start, third.Events[0].Start)
		assert.Empty(t, third.NextCursor)
		assert.Len(t, first.Unreadable, 1)
		assert.Empty(t, second.Unreadable, "only the first page names them")
		assert.Equal(t, first, env.agenda(query("")), "the order is fixed")
	})
	t.Run("100 without a limit", func(t *testing.T) {
		env := newAPIEnv(t)
		all := happenings{}
		for i := range 101 {
			all[fmt.Sprintf("e%03d", i)] = once("E", day, "10:00", "", "11:00")
		}
		env.setHappenings(all)
		response := env.agenda(agendaQuery(day, day, "Europe/Dublin"))
		assert.Len(t, response.Events, 100)
		assert.NotEmpty(t, response.NextCursor)
	})

	for name, tt := range map[string]struct {
		change func(all happenings)
		want   int
	}{
		"an event was added before the next page":   {func(all happenings) { all["a"] = once("A", day, "09:00", "", "09:30") }, http.StatusConflict},
		"an event was removed before the next page": {func(all happenings) { all["e0"].Status = "deleted" }, http.StatusConflict},
		"an event moved to an earlier page":         {func(all happenings) { all["e6"].Slots["s1"].Start.Time = "08:00" }, http.StatusConflict},
		"more cannot be placed":                     {func(all happenings) { all["bad2"] = weekly("Bad", "10:00", "11:00") }, http.StatusConflict},
		"almost all events are gone": {func(all happenings) {
			for id := range all {
				if id != "e0" {
					all[id].Status = "deleted"
				}
			}
		}, http.StatusConflict},
		"an event was added after it": {func(all happenings) { all["z"] = once("Z", day, "23:00", "", "23:30") }, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			env, all := newEnv(t)
			first := env.agenda(query(""))
			tt.change(all)
			env.setHappenings(all)
			assert.Equal(t, tt.want, env.call(envMember, agendaRoute, query(first.NextCursor)).Code)
		})
	}

	t.Run("a cursor of another request", func(t *testing.T) {
		env, _ := newEnv(t)
		cursor := env.agenda(query("")).NextCursor
		for name, value := range map[string]string{"from": "2027-01-10", "to": "2027-01-12", "timeZone": "Europe/London", "cursor": "abc"} {
			q := query(cursor)
			q.Set(name, value)
			assert.Equal(t, http.StatusBadRequest, env.call(envMember, agendaRoute, q).Code, name)
		}
	})
}

func TestAgendaRefusesBadRequests(t *testing.T) {
	env := newAPIEnv(t)
	good := agendaQuery("2027-01-01", "2027-03-04", "Europe/Dublin")
	env.mustCall(envMember, agendaRoute, good)
	for name, value := range map[string]string{
		"spaceID": "", "from": "2026-12-31", "to": "2026-12-31", "timeZone": "Local", "limit": "0", "cursor": "MC4u",
	} {
		q := maps.Clone(good)
		q.Set(name, value)
		assert.Equal(t, http.StatusBadRequest, env.call(envMember, agendaRoute, q).Code, "%s=%s", name, value)
	}
}

// A person who is not a member cannot tell whether a Space exists.
func TestAgendaOfAMissingSpace(t *testing.T) {
	env := newAPIEnv(t)
	q := agendaQuery("2027-01-01", "2027-01-02", "Europe/Dublin")
	strange := env.call(envOutsider, agendaRoute, q)
	q.Set("spaceID", "space9")
	missing := env.call(envOutsider, agendaRoute, q)
	assert.Equal(t, http.StatusUnauthorized, missing.Code)
	assert.Equal(t, strange.Body.String(), missing.Body.String())
}

func TestAgendaFailsIfItCannotReadEverything(t *testing.T) {
	for _, what := range []string{"spaces", "ext", "days", "query"} {
		t.Run(what, func(t *testing.T) {
			env := newAPIEnv(t)
			env.setTennis()
			env.db.failRead = func(collection string) error {
				if collection == what {
					return errors.New("unavailable")
				}
				return nil
			}
			response := env.call(envMember, agendaRoute, agendaQuery("2027-01-01", "2027-01-31", "Europe/Dublin"))
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			assert.False(t, strings.Contains(response.Body.String(), "Secret"))
		})
	}
}

func TestAgendaWithoutADatabase(t *testing.T) {
	unavailable := errors.New("unavailable")
	ctx := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) { return nil, unavailable })
	request := dto4calendarius.AgendaRequest{From: "2027-01-01", To: "2027-01-02"}
	request.SpaceID = envSpace
	_, err := facade4calendarius.GetAgenda(facade.NewContextWithUserID(ctx, envMember), request)
	assert.ErrorIs(t, err, unavailable)
}

func TestAgendaOmitsStaleAndMalformedIncomingRows(t *testing.T) {
	env := newAPIEnv(t)
	const date = "2027-02-03" // Wednesday
	env.setHappenings(happenings{"a": weekly("A", "12:00", "13:00", dbo4calendarius.Sunday2)})
	missing := movedAgendaFixture("a", "2027-01-03", date, "11:00", "12:00", "UTC")
	missing.SlotID = "removed"
	wrongDay := movedAgendaFixture("a", "2027-01-10", "2027-02-04", "11:00", "12:00", "UTC")
	badZone := movedAgendaFixture("a", "2027-01-17", date, "11:00", "12:00", "Mars/Olympus")
	deletedSeries := movedAgendaFixture("deleted", "2027-01-24", date, "11:00", "12:00", "UTC")
	env.set(dbo4calendarius.NewCalendarDayKey(envSpace, date), &dbo4calendarius.CalendarDayDbo{
		MovedHere: []dbo4calendarius.MovedOccurrence{missing, wrongDay, badZone, deletedSeries},
	})
	response := env.agenda(agendaQuery(date, date, "UTC"))
	require.Empty(t, response.Events)
}

func TestAgendaCarriesOccurrenceThroughSkippedCivilDay(t *testing.T) {
	env := newAPIEnv(t)
	const friday, saturday, zone = "2011-12-30", "2011-12-31", "Pacific/Apia"
	series := weekly("A", "12:00", "13:00", dbo4calendarius.Friday2)
	series.Slots["s1"].TimeZone = zone
	env.setHappenings(happenings{"a": series})
	response := env.agenda(agendaQuery(saturday, saturday, zone))
	require.Len(t, response.Events, 1)
	require.Equal(t, friday, response.Events[0].LocalDate)
	require.Equal(t, "2011-12-31T12:00:00+14:00", response.Events[0].Start)
}

func TestAgendaReportsMalformedLegacyAdjustmentClock(t *testing.T) {
	env := newAPIEnv(t)
	const date = "2027-02-07"
	env.setHappenings(happenings{"a": weekly("A", "12:00", "13:00", dbo4calendarius.Sunday2)})
	env.setDay(date, "a", dbo4calendarius.SlotAdjustment{Adjustment: slotFor(date, "invalid", "", "13:00")})
	response := env.agenda(agendaQuery(date, date, "UTC"))
	require.Len(t, response.Unreadable, 1)
	require.Empty(t, response.Events)
}

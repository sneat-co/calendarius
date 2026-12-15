package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rsReservation is a reservation of the conformance contact on the Thursday
// 2026-10-22 occurrence of the conformance happening (18:00-19:00
// Europe/Dublin, UTC+1 that day).
func rsReservation(hour, minute, minutes int, holder, requestID string) calendariusmodels.SlotReservation {
	dublin, _ := time.LoadLocation("Europe/Dublin")
	return calendariusmodels.SlotReservation{
		StartsAt: time.Date(2026, time.October, 22, hour, minute, 0, 0, dublin),
		Minutes:  minutes, Resource: facade4calendariustest.ConformanceReservationResource,
		Holder: rsHolder(holder), RequestID: requestID,
	}
}

// rsHolder is the conformance holder ref with itemID.
func rsHolder(itemID string) coretypes.ItemRef {
	return facade4calendariustest.ConformanceReservationHolder(itemID)
}

// rsListed lists the reservations of happeningID on the Dublin day of
// 2026-10-22.
func rsListed(t *testing.T, f *RecurringScheduleFacade, happeningID string) []calendariusmodels.OccurrenceSlotReservation {
	t.Helper()
	dublin, _ := time.LoadLocation("Europe/Dublin")
	from := time.Date(2026, time.October, 22, 0, 0, 0, 0, dublin)
	listed, err := f.ListSlotReservations(context.Background(), rsSpace, calendariusmodels.SlotReservationQuery{
		From: from, To: from.AddDate(0, 0, 1), HappeningID: happeningID,
	})
	require.NoError(t, err)
	return listed
}

// rsErr drops ReserveSlot's disposition.
func rsReleaseErr(_ calendariusmodels.SlotReleaseMutation, err error) error {
	return err
}

func rsErr(_ calendariusmodels.SlotReservationMutation, err error) error {
	return err
}

func rsDayOn(t *testing.T, db dal.DB, date string) (dbo4calendarius.CalendarDayEntry, bool) {
	t.Helper()
	day := dbo4calendarius.NewCalendarDayEntry(rsSpace, date)
	err := db.Get(context.Background(), day.Record)
	if dalrecord.IsNotFound(err) {
		return day, false
	}
	require.NoError(t, err)
	return day, true
}

func rsDay(t *testing.T, db dal.DB) (dbo4calendarius.CalendarDayEntry, bool) {
	t.Helper()
	return rsDayOn(t, db, "2026-10-22")
}

func rsSaveDay(t *testing.T, db dal.DB, day dbo4calendarius.CalendarDayEntry) {
	t.Helper()
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, day.Record)
	}))
}

func rsCreate(t *testing.T, f *RecurringScheduleFacade, request calendariusmodels.CreateRecurringHappeningRequest) string {
	t.Helper()
	created, err := f.CreateRecurringHappening(context.Background(), rsUser, rsSpace, request)
	require.NoError(t, err)
	return created.HappeningID
}

// rsAucklandRequest is a Friday 06:00 Pacific/Auckland happening: its
// 2026-10-23 occurrence (NZDT) is the same instant as the Dublin Thursday
// 2026-10-22 18:00 (IST) one, on the next day's record.
func rsAucklandRequest(requestID string) calendariusmodels.CreateRecurringHappeningRequest {
	request := facade4calendariustest.ConformanceRecurringRequest(requestID)
	request.TimeZone = "Pacific/Auckland"
	request.Slots[0].Weekdays = []calendariusmodels.WeekdayCode{calendariusmodels.Friday}
	request.Slots[0].Start = "06:00"
	return request
}

// rsFarZoneRequest is a weekly happening in zone; rsFarZoneHold is
// 2026-12-21 10:15Z-10:45Z, which is Sunday Dec 20 23:15 in Pacific/Pago_Pago
// (UTC-11) and Tuesday Dec 22 00:15 in Pacific/Kiritimati (UTC+14).
func rsFarZoneRequest(requestID, zone string, weekday calendariusmodels.WeekdayCode, start string) calendariusmodels.CreateRecurringHappeningRequest {
	request := facade4calendariustest.ConformanceRecurringRequest(requestID)
	request.TimeZone = zone
	request.Slots[0].Weekdays = []calendariusmodels.WeekdayCode{weekday}
	request.Slots[0].Start = start
	return request
}

func rsFarZoneHold(holder string) calendariusmodels.SlotReservation {
	return calendariusmodels.SlotReservation{
		StartsAt: time.Date(2026, time.December, 21, 10, 15, 0, 0, time.UTC), Minutes: 30,
		Resource: facade4calendariustest.ConformanceReservationResource, Holder: rsHolder(holder), RequestID: "r1",
	}
}

func TestReserveSlot_FarZonesTwoDayRecordsApart(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	westID := rsCreate(t, f, rsFarZoneRequest("west", "Pacific/Pago_Pago", calendariusmodels.Sunday, "23:00"))
	eastID := rsCreate(t, f, rsFarZoneRequest("east", "Pacific/Kiritimati", calendariusmodels.Tuesday, "00:00"))
	// East first this time (the conformance suite books west first).
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, eastID, "0", "2026-12-22", rsFarZoneHold("b"))))
	assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, westID, "0", "2026-12-20", rsFarZoneHold("a"))), contract4calendarius.ErrSlotTaken)
	_, westDay := rsDayOn(t, db, "2026-12-20")
	assert.False(t, westDay, "the refused reservation wrote nothing")
}

func TestReservationDayDates(t *testing.T) {
	assert.Equal(t, []string{"2026-12-19", "2026-12-20", "2026-12-21", "2026-12-22", "2026-12-23"}, reservationDayDates("2026-12-21"))
	assert.Equal(t, []string{"9999-12-29", "9999-12-30", "9999-12-31"}, reservationDayDates("9999-12-31"))
	assert.Equal(t, []string{"0001-01-01", "0001-01-02", "0001-01-03"}, reservationDayDates("0001-01-01"))
}

func TestReserveSlot_LastDayOfTheCalendar(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	request := facade4calendariustest.ConformanceRecurringRequest("far-future")
	request.Slots[0].Weekdays = []calendariusmodels.WeekdayCode{calendariusmodels.Friday} // 9999-12-31 is a Friday
	id := rsCreate(t, f, request)
	dublin, _ := time.LoadLocation("Europe/Dublin")
	held := rsReservation(18, 0, 30, "h", "r1")
	held.StartsAt = time.Date(9999, time.December, 31, 18, 0, 0, 0, dublin)
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "9999-12-31", held)))
	day, exists := rsDayOn(t, db, "9999-12-31")
	require.True(t, exists)
	assert.Len(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations, 1)
}

func TestReserveSlot_YearZeroIsRefused(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	request := facade4calendariustest.ConformanceRecurringRequest("year-zero")
	request.TimeZone = "UTC"
	request.StartDate = "0000-12-01"
	request.Slots[0].Weekdays = []calendariusmodels.WeekdayCode{calendariusmodels.Sunday} // 0000-12-31 is a Sunday
	id := rsCreate(t, f, request)
	held := rsReservation(18, 0, 30, "h", "r1")
	held.StartsAt = time.Date(0, time.December, 31, 18, 0, 0, 0, time.UTC)
	err := rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "0000-12-31", held))
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorContains(t, err, "years 0001..9999")
	_, exists := rsDayOn(t, db, "0001-01-01")
	assert.False(t, exists)
}

// A year-zero local date is refused whatever the timestamps: here the
// reservation itself lies in year 1 (it used to reach a nil day record).
func TestOccurrenceWrites_YearZeroLocalDateIsRefused(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	request := facade4calendariustest.ConformanceRecurringRequest("year-zero-date")
	request.TimeZone = "UTC"
	request.StartDate = "0000-12-01"
	request.Slots[0].Weekdays = []calendariusmodels.WeekdayCode{calendariusmodels.Sunday} // 0000-12-31 is a Sunday
	id := rsCreate(t, f, request)
	held := rsReservation(18, 0, 30, "h", "r1")
	held.StartsAt = time.Date(1, time.January, 1, 1, 0, 0, 0, time.UTC)
	for name, call := range map[string]func() error{
		"reserve": func() error { return rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "0000-12-31", held)) },
		"release": func() error {
			return rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "0000-12-31", held.Holder, held.RequestID))
		},
		"cancel": func() error { return f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "0000-12-31", "", "c1") },
		"reschedule": func() error {
			return f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", "0000-12-31", held.StartsAt, "m1")
		},
	} {
		assert.NotPanics(t, func() {
			assert.ErrorIs(t, call(), calendariusmodels.ErrInvalidRecurringRequest, name)
		}, name)
	}
}

func TestReserveSlot_WholeMinuteIsCheckedInUTC(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	dublin, _ := time.LoadLocation("Europe/Dublin")
	lmt := rsReservation(18, 0, 30, "h", "r1")
	lmt.StartsAt = time.Date(1900, time.January, 1, 18, 0, 0, 0, dublin) // 18:25:21Z
	assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", lmt)), calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", func() calendariusmodels.SlotReservation {
		lmt.StartsAt = lmt.StartsAt.UTC()
		return lmt
	}())), calendariusmodels.ErrInvalidRecurringRequest)
}

func TestReleaseMarkersNeverMatchRequestIDs(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	marker := dbo4calendarius.ReleasedReservationKey(rsHolder("h"), "r1")

	// Release first: an ordinary write cannot use the marker as its ID.
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))))
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("h"), "r1")))
	assert.ErrorIs(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", marker), calendariusmodels.ErrInvalidRecurringRequest)
	day, _ := rsDay(t, db)
	assert.Nil(t, day.Data.HappeningAdjustments[id].Slots["0"].Cancellation)

	// An ordinary ID first, on the next week's occurrence: an ID shaped like
	// a marker but without the reserved prefix does not count as a release,
	// so h/r1 still holds there.
	require.NoError(t, f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-29", time.Date(2026, time.October, 29, 19, 0, 0, 0, time.UTC), marker[1:]))
	nextWeek := rsReservation(18, 0, 30, "h", "r1")
	nextWeek.StartsAt = nextWeek.StartsAt.AddDate(0, 0, 7)
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-29", nextWeek)))
	day, _ = rsDayOn(t, db, "2026-10-29")
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Len(t, adjustment.Reservations, 1)
	assert.Equal(t, []string{marker[1:]}, adjustment.RequestIDs)
}

func TestReserveSlot_StoresApprovedShapeAndReleaseIsFinal(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))

	held := rsReservation(18, 30, 30, "ab12", "r1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	day, exists := rsDay(t, db)
	require.True(t, exists)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	raw, err := json.Marshal(adjustment)
	require.NoError(t, err)
	assert.JSONEq(t, `{"reservations":[{"startsAt":"2026-10-22T17:30:00Z","minutes":30,`+
		`"resource":{"module":"contactus","collection":"contacts","itemID":"c_ana"},`+
		`"holder":{"module":"commitius","collection":"orders","itemID":"ab12"},"requestID":"r1"}]}`, string(raw))
	assert.Equal(t, []string{id}, day.Data.HappeningIDs)

	// Releasing remembers the pair on the occurrence, so the slot adjustment
	// and the day stay, and a late retry of the reservation holds nothing.
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("ab12"), "r1")))
	day, exists = rsDay(t, db)
	require.True(t, exists)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Empty(t, adjustment.Reservations)
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey(rsHolder("ab12"), "r1")}, adjustment.RequestIDs)
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	day, _ = rsDay(t, db)
	assert.Empty(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations)

	// A fresh request ID holds again, and a cancel keeps it and the history.
	held.RequestID = "r2"
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel"))
	day, _ = rsDay(t, db)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.NotNil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey(rsHolder("ab12"), "r1"), "cancel"}, adjustment.RequestIDs)
}

func TestReserveSlot_ZonelessSlotIsRefusedAndTheSlotZoneDecidesTheDay(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	dublin, _ := time.LoadLocation("Europe/Dublin")

	// A slot at 00:30 Dublin: on 2026-10-22 (IST) that is 23:30Z on the 21st,
	// yet it is the 22nd's occurrence and is stored on the 22nd's record.
	request := facade4calendariustest.ConformanceRecurringRequest("night")
	request.Slots[0].Start = "00:30"
	id := rsCreate(t, f, request)
	night := rsReservation(0, 30, 30, "h", "r1")
	require.Equal(t, "2026-10-21T23:30:00Z", night.StartsAt.UTC().Format(time.RFC3339))
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", night)))
	day, _ := rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations, 1)
	from := time.Date(2026, time.October, 21, 0, 0, 0, 0, dublin)
	occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 2))
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	assert.Equal(t, "2026-10-22", occurrences[0].LocalDate)
	listed, err := f.ListSlotReservations(ctx, rsSpace, calendariusmodels.SlotReservationQuery{From: from, To: from.AddDate(0, 0, 2), HappeningID: id})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "2026-10-22", listed[0].LocalDate)
	// 23:30Z on the 22nd is 00:30 on the 23rd in Dublin: not the 22nd's.
	late := rsReservation(0, 30, 30, "h", "r2")
	late.StartsAt = time.Date(2026, time.October, 22, 23, 30, 0, 0, time.UTC)
	assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", late)), calendariusmodels.ErrInvalidRecurringRequest)

	// A legacy slot without a stored zone: ExpandOccurrences would take the
	// caller's zone, ReserveSlot has none, so it refuses rather than guess.
	legacyID := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("legacy"))
	legacy := dbo4calendarius.NewHappeningEntry(rsSpace, legacyID)
	require.NoError(t, db.Get(ctx, legacy.Record))
	legacy.Data.Slots["0"].TimeZone = ""
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, legacy.Record)
	}))
	assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, legacyID, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r3"))), calendariusmodels.ErrInvalidRecurringRequest)
}

func TestReleaseSlotReservation_DeletedHappeningKeepsBlocking(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	retired := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("old-hours"))
	current := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("new-hours"))
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, retired, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "a1"))))

	// The mentor retires the availability happening while the booking stands.
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
	require.NoError(t, DeleteHappening(userCtx, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: retired, HappeningType: dbo4calendarius.HappeningTypeRecurring,
	}))
	_, err := f.GetRecurring(ctx, rsSpace, retired)
	require.Error(t, err, "the happening is deleted")
	day, _ := rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[retired].Slots["0"].Reservations, 1)

	other := rsReservation(18, 15, 30, "b", "b1")
	assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, current, "0", "2026-10-22", other)), contract4calendarius.ErrSlotTaken)
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, retired, "0", "2026-10-22", rsHolder("a"), "a1")))
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, current, "0", "2026-10-22", other)))
}

func TestReserveSlot_InputValidation(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	ok := rsReservation(18, 0, 30, "h", "r1")
	invalid := ok
	invalid.Minutes = 0
	nonASCII := ok
	nonASCII.Resource.ItemID = "c_é"
	for name, err := range map[string]error{
		"reserve no slot":       rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "", "2026-10-22", ok)),
		"reserve bad date":      rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "", ok)),
		"reserve bad interval":  rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", invalid)),
		"release no slot":       rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "", "2026-10-22", rsHolder("h"), "r1")),
		"release spaced holder": rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("h "), "r1")),
		"release no request ID": rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("h"), "")),
		"reserve non-ASCII ID":  rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", nonASCII)),
	} {
		assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest, name)
	}
}

// reservationDaysTx fails GetMulti, or corrupts the first (previous-day)
// record after reading it with nil adjustments a stored record cannot have.
type reservationDaysTx struct {
	dal.ReadwriteTransaction
	fail bool
}

func (tx reservationDaysTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if records[0].Key().Collection() != dbo4calendarius.DaysCollection {
		return tx.ReadwriteTransaction.GetMulti(ctx, records)
	}
	if tx.fail {
		return errors.New("simulated get multi error")
	}
	err := tx.ReadwriteTransaction.GetMulti(ctx, records)
	day := records[0].Data().(*dbo4calendarius.CalendarDayDbo)
	day.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		"nil-happening": nil,
		"nil-slot":      {Slots: map[string]*dbo4calendarius.SlotAdjustment{"x": nil}},
	}
	return err
}

func TestReserveSlot_DayReads(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	wrap := func(tx reservationDaysTx) *RecurringScheduleFacade {
		return NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			tx.ReadwriteTransaction = inner
			return tx
		}})
	}
	held := rsReservation(18, 0, 30, "h", "r1")
	assert.ErrorContains(t, rsErr(wrap(reservationDaysTx{fail: true}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)), "simulated get multi error")
	require.NoError(t, rsErr(wrap(reservationDaysTx{}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	// Replay and released read localDate's record alone: unreadable
	// neighbouring records or contact do not stop them.
	result, err := wrap(reservationDaysTx{fail: true}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition)
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held.Holder, held.RequestID)))
	result, err = wrap(reservationDaysTx{fail: true}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReleased, result.Disposition)
	// A cancelled occurrence is refused from what is already read, before
	// the neighbouring records and the contact.
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "", "cancel-1"))
	_, err = wrap(reservationDaysTx{fail: true}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(19, 0, 30, "n", "n1"))
	assert.ErrorIs(t, err, contract4calendarius.ErrOccurrenceCancelled)
}

// Replay and released never read the Happening: neither an unreadable
// Happening nor one that a write guard refuses stops them, while a new hold
// is refused.
func TestReserveSlot_ReplayNeedsNoHappening(t *testing.T) {
	ctx := context.Background()
	happeningKey := dbo4calendarius.NewHappeningKey(rsSpace, "x")
	for name, c := range map[string]struct {
		change func(t *testing.T, db dal.DB, id string) dal.DB
		newErr func(t *testing.T, err error)
	}{
		"unreadable": {func(_ *testing.T, db dal.DB, _ string) dal.DB {
			return financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: happeningKey.Collection()}
			}}
		}, func(t *testing.T, err error) { assert.ErrorContains(t, err, "simulated get error") }},
		"managed show": {func(t *testing.T, db dal.DB, id string) dal.DB {
			registerShowExt(t)
			rsEditHappening(t, db, id, func(h *dbo4calendarius.HappeningDbo) {
				h.Ext = map[coretypes.ExtID]any{testShowExt.ID: map[string]any{"kind": dal4calendarius.ManagedShowKind}}
			})
			return db
		}, func(t *testing.T, err error) { assert.True(t, isManagedEntryError(err), "%v", err) }},
		"source-linked task": {func(_ *testing.T, db dal.DB, _ string) dal.DB {
			return financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
				return sourceLinkedHappeningTx{inner}
			}}
		}, func(t *testing.T, err error) { assert.ErrorContains(t, err, "source-linked date task") }},
	} {
		t.Run(name, func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			held, released := rsReservation(18, 0, 30, "a", "a1"), rsReservation(19, 0, 30, "b", "b1")
			require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
			require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", released)))
			require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", released.Holder, released.RequestID)))

			g := NewRecurringScheduleFacade(c.change(t, db, id))
			for r, want := range map[*calendariusmodels.SlotReservation]calendariusmodels.SlotReservationDisposition{
				&held: calendariusmodels.SlotReservationReplayed, &released: calendariusmodels.SlotReservationReleased,
			} {
				result, err := g.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", *r)
				require.NoError(t, err, r.RequestID)
				assert.Equal(t, want, result.Disposition, r.RequestID)
			}
			result, err := g.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(20, 0, 30, "c", "c1"))
			c.newErr(t, err)
			assert.Empty(t, result.Disposition)
		})
	}
}

// sourceLinkedHappeningTx reads every Happening as a source-linked task's,
// which only its source owner may change.
type sourceLinkedHappeningTx struct {
	dal.ReadwriteTransaction
}

func (tx sourceLinkedHappeningTx) Get(ctx context.Context, r dalrecord.Record) error {
	err := tx.ReadwriteTransaction.Get(ctx, r)
	if happening, ok := r.Data().(*dbo4calendarius.HappeningDbo); ok && err == nil {
		happening.SourceLinkedDateTask = &dbo4calendarius.SourceLinkedDateTaskDbo{}
	}
	return err
}

// rsEditHappening changes the stored Happening directly.
func rsEditHappening(t *testing.T, db dal.DB, id string, edit func(*dbo4calendarius.HappeningDbo)) {
	t.Helper()
	ctx := context.Background()
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, happening.Record))
	edit(happening.Data)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, happening.Record)
	}))
}

// A release that finds nothing held fences the pair, unless the Happening or
// slot is missing; reading the Happening for it can fail.
func TestReleaseSlotReservation_Fence(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	result, err := f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("a"), "a1")
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReleaseFenced, result.Disposition)
	day, ok := rsDay(t, db)
	require.True(t, ok)
	assert.Contains(t, day.Data.HappeningIDs, id)
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey(rsHolder("a"), "a1")}, day.Data.HappeningAdjustments[id].Slots["0"].RequestIDs)
	// The in-flight reserve that the caller gave up on holds nothing.
	reserved, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "a1"))
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReleased, reserved.Disposition)

	failing := NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: dbo4calendarius.NewHappeningKey(rsSpace, id).Collection()}
	}})
	_, err = failing.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("b"), "b1")
	assert.ErrorContains(t, err, "failed to get happening")
	// Already fenced: answered from the day record, without the Happening,
	// and with no write.
	noWrite := NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: dbo4calendarius.NewHappeningKey(rsSpace, id).Collection(), failSet: true}
	}})
	result, err = noWrite.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("a"), "a1")
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReleaseFenced, result.Disposition)
	result, err = failing.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("a"), "a1")
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReleaseFenced, result.Disposition)
}

// reservationCorruptDayTx corrupts a day record after reading it.
type reservationCorruptDayTx struct {
	dal.ReadwriteTransaction
}

// Get makes another happening's adjustment invalid after the day record is
// read (a stored record cannot be invalid).
func (tx reservationCorruptDayTx) Get(ctx context.Context, r dalrecord.Record) error {
	err := tx.ReadwriteTransaction.Get(ctx, r)
	if day, ok := r.Data().(*dbo4calendarius.CalendarDayDbo); ok && err == nil {
		day.HappeningAdjustments["other"] = &dbo4calendarius.HappeningAdjustment{Slots: map[string]*dbo4calendarius.SlotAdjustment{"x": {Cancellation: &dbo4calendarius.Cancellation{}}}}
	}
	return err
}

func TestReleaseSlotReservation_TransactionErrors(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	wrap := func(wrapper func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction) *RecurringScheduleFacade {
		return NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: wrapper})
	}
	release := func(f *RecurringScheduleFacade) error {
		return rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("h"), "r1"))
	}

	byDays := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: dbo4calendarius.DaysCollection}
	})
	assert.ErrorContains(t, release(byDays), "simulated get error")

	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))))
	// A slot the Happening does not have takes no hold: absent, nothing stored.
	absent, err := f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "7", "2026-10-22", rsHolder("h"), "r1")
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReleaseAbsent, absent.Disposition)
	bySet := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failSet: true}
	})
	assert.ErrorContains(t, release(bySet), "simulated set error")
	corrupt := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return reservationCorruptDayTx{inner}
	})
	assert.ErrorContains(t, release(corrupt), "not valid")
	day, _ := rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations, 1, "failed releases must not change the day")
}

func TestRecurringWriteAuthority_ReservationFields(t *testing.T) {
	ctx := context.Background()
	_, db := newRecurringScheduleTestFacade(t)
	var seen []RecurringWriteRequest
	f, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, func(_ context.Context, _ dal.ReadwriteTransaction, r RecurringWriteRequest) error {
		seen = append(seen, r)
		return nil
	})
	require.NoError(t, err)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("guarded"))
	held := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("a"), "a1")))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "", "cancel"))
	require.Len(t, seen, 4)
	normalized := held
	normalized.StartsAt = held.StartsAt.UTC()
	assert.Equal(t, RecurringWriteRequest{
		SpaceID: rsSpace, ActorUID: rsUser, HappeningID: id, RequestID: "a1", Action: RecurringWriteReserveSlot,
		SlotID: "0", LocalDate: "2026-10-22", Holder: rsHolder("a"), Reservation: &normalized,
	}, seen[1])
	assert.Equal(t, time.UTC, seen[1].Reservation.StartsAt.Location(), "the authorizer sees the stored (UTC) instant")
	assert.Equal(t, RecurringWriteRequest{
		SpaceID: rsSpace, ActorUID: rsUser, HappeningID: id, RequestID: "a1", Action: RecurringWriteReleaseReservation,
		SlotID: "0", LocalDate: "2026-10-22", Holder: rsHolder("a"),
	}, seen[2])
	assert.Equal(t, "2026-10-22", seen[3].LocalDate)
	assert.Equal(t, "0", seen[3].SlotID)
}

// raceReservations runs reservations at the same moment and returns their
// errors.
func raceReservations(f *RecurringScheduleFacade, reserve ...func(*RecurringScheduleFacade) error) []error {
	errs := make([]error, len(reserve))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, run := range reserve {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = run(f)
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

func requireExactlyOneCommitted(t *testing.T, errs []error) {
	t.Helper()
	succeeded := 0
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, contract4calendarius.ErrSlotTaken), sneatcoretesting.IsTransactionConflict(err):
		default:
			t.Errorf("reservation %d: unexpected error %v", i, err)
		}
	}
	require.Equal(t, 1, succeeded, "exactly one of the conflicting reservations commits: %v", errs)
}

func countReservations(t *testing.T, db dal.DB, dates ...string) int {
	t.Helper()
	n := 0
	for _, date := range dates {
		day, exists := rsDayOn(t, db, date)
		if !exists {
			continue
		}
		for _, happeningAdjustment := range day.Data.HappeningAdjustments {
			for _, adjustment := range happeningAdjustment.Slots {
				n += len(adjustment.Reservations)
			}
		}
	}
	return n
}

func TestReserveSlot_ConcurrentReservationsOfOneContactSerialise(t *testing.T) {
	ctx := context.Background()
	reserveAs := func(happeningID, slotID, localDate string, r calendariusmodels.SlotReservation) func(*RecurringScheduleFacade) error {
		return func(f *RecurringScheduleFacade) error {
			return rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, happeningID, slotID, localDate, r))
		}
	}
	for range 10 {
		t.Run("one slot, eight buyers", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			var runs []func(*RecurringScheduleFacade) error
			for i := range 8 {
				runs = append(runs, reserveAs(id, "0", "2026-10-22", rsReservation(18, i, 30, fmt.Sprintf("buyer_%d", i), "r")))
			}
			requireExactlyOneCommitted(t, raceReservations(f, runs...))
			assert.Equal(t, 1, countReservations(t, db, "2026-10-22"))
		})
		t.Run("two happenings", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			first := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("first"))
			second := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("second"))
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(first, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "a")),
				reserveAs(second, "0", "2026-10-22", rsReservation(18, 10, 30, "b", "b"))))
			assert.Equal(t, 1, countReservations(t, db, "2026-10-22"))
		})
		t.Run("two slots", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			request := facade4calendariustest.ConformanceRecurringRequest("slots")
			request.Slots = append(request.Slots, calendariusmodels.RecurringWeeklySlot{
				ID: "late", Weekdays: []calendariusmodels.WeekdayCode{calendariusmodels.Thursday}, Start: "18:30", DurationMinutes: 60,
			})
			id := rsCreate(t, f, request)
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(id, "0", "2026-10-22", rsReservation(18, 15, 30, "a", "a")),
				reserveAs(id, "late", "2026-10-22", rsReservation(18, 30, 30, "b", "b"))))
			assert.Equal(t, 1, countReservations(t, db, "2026-10-22"))
		})
		t.Run("day records two days apart", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			westID := rsCreate(t, f, rsFarZoneRequest("west", "Pacific/Pago_Pago", calendariusmodels.Sunday, "23:00"))
			eastID := rsCreate(t, f, rsFarZoneRequest("east", "Pacific/Kiritimati", calendariusmodels.Tuesday, "00:00"))
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(westID, "0", "2026-12-20", rsFarZoneHold("a")),
				reserveAs(eastID, "0", "2026-12-22", rsFarZoneHold("b"))))
			assert.Equal(t, 1, countReservations(t, db, "2026-12-20", "2026-12-22"))
		})
		t.Run("neighbouring day records", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			dublinID := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("dublin"))
			aucklandID := rsCreate(t, f, rsAucklandRequest("auckland"))
			inAuckland := rsReservation(18, 0, 30, "b", "b")
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(dublinID, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "a")),
				reserveAs(aucklandID, "0", "2026-10-23", inAuckland)))
			assert.Equal(t, 1, countReservations(t, db, "2026-10-22", "2026-10-23"))
		})
	}
}

func TestLegacyWritersKeepReservations(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	reserve := func() {
		t.Helper()
		require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))))
	}
	happeningRequest := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id}
	inTx := func(work func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error) error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
			if err := tx.Get(ctx, day.Record); err != nil {
				return err
			}
			return work(ctx, tx, day)
		})
	}
	reserve()

	// A legacy single-date cancel of a reservations-only slot adjustment
	// adds only the cancellation: no same-slot copy.
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, happening.Record))
	params := &dal4calendarius.HappeningWorkerParams{Happening: happening}
	cancellation := dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: rsUser}}
	cancelRequest := dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
	require.NoError(t, inTx(func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
		return addCancellationToCalendarDayAdjustments(ctx, tx, cancelRequest, params, cancellation, day)
	}))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Adjustment)
	assert.NotNil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)

	// Cancelling the slot adjustment drops the change, keeps the reservation.
	adjustRequest := dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
	assert.ErrorContains(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return cancelAdjustment(ctx, recurringFailTx{ReadwriteTransaction: tx, failSet: true}, nil, adjustRequest)
	}), "simulated set error")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return cancelAdjustment(ctx, tx, nil, adjustRequest)
	}))
	day, _ = rsDay(t, db)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Adjustment)
	assert.Nil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)

	// A legacy cancel naming a slot the happening does not have is refused.
	cancelRequest.SlotID = "9"
	assert.ErrorContains(t, inTx(func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
		return addCancellationToCalendarDayAdjustments(ctx, tx, cancelRequest, params, cancellation, day)
	}), "slot not found")
}

func TestRemoveCancellationFromCalendarDay_SavesWhatRemains(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	revoke := func(wrap func(dal.ReadwriteTransaction) dal.ReadwriteTransaction) error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
			if err := tx.Get(ctx, day.Record); err != nil {
				return err
			}
			return removeCancellationFromCalendarDay(ctx, wrap(tx), id, "0", day)
		})
	}
	same := func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction { return tx }

	// A cancelled occurrence holding a reservation: the cancellation goes,
	// the reservation stays and the day is saved.
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel"))
	assert.ErrorContains(t, revoke(func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: tx, failSet: true}
	}), "simulated set error")
	require.NoError(t, revoke(same))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)

	// A cancellation-only adjustment next to another happening's: the
	// happening leaves the day, the other adjustment is kept.
	cancellation := dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: rsUser}}
	day.Data.HappeningIDs = []string{id, "other"}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		id:      {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Cancellation: &cancellation}}},
		"other": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"x": {Cancellation: &cancellation}}},
	}
	rsSaveDay(t, db, day)
	require.NoError(t, revoke(same))
	day, _ = rsDay(t, db)
	assert.Equal(t, []string{"other"}, day.Data.HappeningIDs)
	assert.NotContains(t, day.Data.HappeningAdjustments, id)
}

func TestLegacyWritersKeepAppliedRequestIDs(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	happeningRequest := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id}
	adjustRequest := dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
	cancelled := func() bool {
		t.Helper()
		dublin, _ := time.LoadLocation("Europe/Dublin")
		from := time.Date(2026, time.October, 22, 0, 0, 0, 0, dublin)
		occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 1))
		require.NoError(t, err)
		require.Len(t, occurrences, 1)
		return occurrences[0].Cancelled
	}

	// Resetting a cancel made under a request ID keeps the ID, so a late
	// retry of that cancel does not cancel the occurrence again.
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel-1"))
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return cancelAdjustment(ctx, tx, nil, adjustRequest)
	}))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Cancellation)
	assert.Equal(t, []string{"cancel-1"}, adjustment.RequestIDs)
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel-1"))
	assert.False(t, cancelled(), "a retried cancel stays a no-op")

	// A legacy single-date cancel of that history-only entry adds only the
	// cancellation, and revoking it keeps the IDs.
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, happening.Record))
	params := &dal4calendarius.HappeningWorkerParams{Happening: happening}
	cancellation := dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: rsUser}}
	cancelRequest := dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
	inDay := func(work func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error) {
		t.Helper()
		require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
			if err := tx.Get(ctx, day.Record); err != nil {
				return err
			}
			return work(ctx, tx, day)
		}))
	}
	inDay(func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
		return addCancellationToCalendarDayAdjustments(ctx, tx, cancelRequest, params, cancellation, day)
	})
	day, _ = rsDay(t, db)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Adjustment)
	assert.NotNil(t, adjustment.Cancellation)
	inDay(func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
		return removeCancellationFromCalendarDay(ctx, tx, id, "0", day)
	})
	day, _ = rsDay(t, db)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Cancellation)
	assert.Equal(t, []string{"cancel-1"}, adjustment.RequestIDs)
}

func TestReleaseSlotReservation_MaximumLengths(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	part := func(c string) string { return strings.Repeat(c, calendariusmodels.SlotReservationRefPartMaxBytes) }
	holder := coretypes.ItemRef{ExtID: coretypes.ExtID(part("m")), Collection: part("c"), ItemID: part("h")}
	requestID := strings.Repeat("r", calendariusmodels.SlotReservationRequestIDMaxBytes)
	held := rsReservation(18, 0, 30, "h", requestID)
	held.Holder = holder
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", holder, requestID)))
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Empty(t, adjustment.Reservations, "the late retry holds nothing")
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey(holder, requestID)}, adjustment.RequestIDs)
}

// A single-date cancel and its revoke leave no timing override behind, with
// or without a reservation on the date and through either cancel writer:
// when the weekly slot later moves from 18:00 to 19:00, that date follows
// it. A new hold on a cancelled occurrence is refused
// (TestReserveSlot_LegacyHappeningLevelCancellation, conformance).
func TestCancelRevokeLeavesNoTimingOverride(t *testing.T) {
	for entry, cancel := range cancelEntryPoints {
		for _, reserve := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, reservation=%v", entry, reserve), func(t *testing.T) {
				x := newCancelCopyFixture(t)
				if reserve {
					require.NoError(t, rsErr(x.f.ReserveSlot(context.Background(), rsUser, rsSpace, x.id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))))
				}
				require.NoError(t, cancel(x))
				require.NoError(t, RevokeHappeningCancellation(x.userCtx, x.request))
				x.changeSeries(toNineteen)

				got, cancelled := x.start()
				assert.Equal(t, "19:00", got)
				assert.False(t, cancelled)
				if adjustment := x.adjustment(); adjustment != nil {
					assert.Nil(t, adjustment.Adjustment)
					assert.Nil(t, adjustment.Cancellation)
				}
				if reserve {
					assert.Len(t, rsListed(t, x.f, x.id), 1, "the reservation stays")
				}
			})
		}
	}
}

// TestRevokeKeepsARealTimeOverride: a date's time change (AdjustSlot 18:00
// -> 18:30) survives cancel then revoke, in both shapes clients send: the UI
// sends a "once" slot with a duration, sneat-cli a full weekly copy. Both are
// "empty" by HappeningSlot.IsEmpty.
func TestRevokeKeepsARealTimeOverride(t *testing.T) {
	shapes := map[string]func(series dbo4calendarius.HappeningSlot) dbo4calendarius.HappeningSlot{
		"UI once slot": func(series dbo4calendarius.HappeningSlot) dbo4calendarius.HappeningSlot {
			var slot dbo4calendarius.HappeningSlot
			slot.Repeats = dbo4calendarius.RepeatPeriodOnce
			slot.Start = dbo4calendarius.DateTime{Date: "2026-10-22", Time: "18:30"}
			slot.End = series.End
			slot.DurationInMinutes = series.DurationInMinutes
			return slot
		},
		"sneat-cli weekly copy": func(series dbo4calendarius.HappeningSlot) dbo4calendarius.HappeningSlot {
			series.Start.Date, series.Start.Time, series.End.Time = "2026-10-22", "18:30", "19:30"
			return series
		},
	}
	for shape, adjusted := range shapes {
		for _, reserve := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, reservation=%v", shape, reserve), func(t *testing.T) {
				ctx := context.Background()
				f, db := newRecurringScheduleTestFacade(t)
				id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
				userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
				happeningRequest := dto4calendarius.HappeningRequest{
					SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id, HappeningType: dbo4calendarius.HappeningTypeRecurring,
				}
				happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
				require.NoError(t, db.Get(ctx, happening.Record))
				moved := adjusted(*happening.Data.Slots["0"])
				require.True(t, moved.IsEmpty(), "HappeningSlot.IsEmpty calls this change empty")
				require.NoError(t, AdjustSlot(userCtx, dto4calendarius.HappeningSlotDateRequest{
					HappeningRequest: happeningRequest, Date: "2026-10-22",
					Slot: dto4calendarius.HappeningSlotWithID{ID: "0", HappeningSlot: moved},
				}))
				if reserve {
					require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "h", "r1"))))
				}
				request := dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
				require.NoError(t, CancelHappening(userCtx, request))
				require.NoError(t, RevokeHappeningCancellation(userCtx, request))

				dublin, _ := time.LoadLocation("Europe/Dublin")
				from := time.Date(2026, time.October, 22, 0, 0, 0, 0, dublin)
				occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 1))
				require.NoError(t, err)
				require.Len(t, occurrences, 1)
				o := occurrences[0]
				assert.Equal(t, "18:30", o.Start.In(dublin).Format("15:04"), "the override stays")
				assert.False(t, o.Cancelled)
				if reserve {
					assert.Len(t, rsListed(t, f, id), 1, "the reservation stays")
				}
			})
		}
	}
}

func TestSpaceLevelWritesRefuseAMalformedSpaceID(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	_, err := f.CreateRecurringHappening(ctx, rsUser, "bad-space", facade4calendariustest.ConformanceRecurringRequest("c"))
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, "bad-space", "h", "0", "2026-10-22", rsHolder("h"), "r1")), calendariusmodels.ErrInvalidRecurringRequest)
	assert.Error(t, rsErr(f.ReserveSlot(ctx, rsUser, "bad-space", "h", "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))))
}

func TestWritesRefuseABlankUserID(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	for _, userID := range []string{"", "  "} {
		_, err := f.CreateRecurringHappening(ctx, userID, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningUnauthorized)
		assert.ErrorIs(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, userID, rsSpace, "h", "0", "2026-10-22", rsHolder("h"), "r1")), contract4calendarius.ErrEventHappeningUnauthorized)
		assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, userID, rsSpace, "h", "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1"))), contract4calendarius.ErrEventHappeningUnauthorized)
	}
}

// A legacy happening-level cancellation (HappeningDbo.Adjustments) leaves the
// occurrence out of the expansion; ReserveSlot refuses a new hold on it too,
// while a hold already on its day record stays listed and releasable.
func TestReserveSlot_LegacyHappeningLevelCancellation(t *testing.T) {
	ctx := context.Background()
	x := newCancelCopyFixture(t)
	f, db, id := x.f, x.db, x.id
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "r1"))))

	happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, happening.Record))
	copied := *happening.Data.Slots["0"]
	copied.Start.Date = "2026-10-22"
	cancellation := CreateCancellation(rsUser, "")
	happening.Data.Adjustments.Slots = map[string]*dbo4calendarius.SlotAdjustment{"0": {Adjustment: &copied, Cancellation: &cancellation}}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, happening.Record)
	}))
	dublin, _ := time.LoadLocation("Europe/Dublin")
	from := time.Date(2026, time.October, 22, 0, 0, 0, 0, dublin)
	occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Empty(t, occurrences, "the legacy cancellation suppresses the occurrence")

	result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "a", "r2"))
	assert.ErrorIs(t, err, contract4calendarius.ErrOccurrenceCancelled)
	assert.Empty(t, result.Disposition)
	result, err = f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "r1"))
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition, "a replay still answers")
	assert.Len(t, rsListed(t, f, id), 1, "the existing hold stays listed")
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsHolder("a"), "r1")))
	assert.Empty(t, rsListed(t, f, id))
}

// setContactStatus rewrites the conformance contact's status.
func setContactStatus(t *testing.T, db dal.DB, contactID, status string) {
	t.Helper()
	data := map[string]any{"title": contactID, "status": status}
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dal4contactus.NewContactKey(rsSpace, contactID), &data))
	}))
}

// A contact deleted after it was reserved: new holds are refused, the
// existing one still replays and releases.
func TestReserveSlot_ContactDeletedAfterTheHold(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	held := rsReservation(18, 0, 30, "a", "r1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	setContactStatus(t, db, facade4calendariustest.ConformanceReservationResource.ItemID, briefs4contactus.ContactStatusDeleted)

	_, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "a", "r2"))
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorContains(t, err, "not an active contact")
	result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition)
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held.Holder, held.RequestID)))
	result, err = f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReleased, result.Disposition)

	// A contact record without a status is not deleted.
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		data := map[string]any{"title": "no status"}
		return tx.Set(ctx, dalrecord.NewRecordWithData(dal4contactus.NewContactKey(rsSpace, facade4calendariustest.ConformanceReservationResource.ItemID), &data))
	}))
	assert.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "a", "r3"))))
}

// The day record's reservation count is capped across happenings and slots.
func TestReserveSlot_DayCapacityCountsTheWholeDay(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	first := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("first"))
	second := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("second"))
	day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
	day.Data.HappeningIDs = []string{first}
	held := make([]dbo4calendarius.SlotReservation, calendariusmodels.SlotReservationsPerDayMax)
	for i := range held {
		held[i] = dbo4calendarius.NewSlotReservation(rsReservation(18, 0, 30, "a", fmt.Sprintf("r%03d", i)))
	}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{first: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Reservations: held}},
	}}
	rsSaveDay(t, db, day)
	_, err := f.ReserveSlot(ctx, rsUser, rsSpace, second, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "over"))
	assert.ErrorIs(t, err, contract4calendarius.ErrDayReservationCapacity)
}

// The authorizer sees the complete reservation: it can refuse an interval
// it did not approve even when holder, resource and request ID match.
func TestRecurringWriteAuthority_DeniesAnUnapprovedInterval(t *testing.T) {
	ctx := context.Background()
	_, db := newRecurringScheduleTestFacade(t)
	approved := rsReservation(18, 0, 30, "a", "a1")
	notApproved := errors.New("interval not approved")
	f, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, func(_ context.Context, _ dal.ReadwriteTransaction, r RecurringWriteRequest) error {
		if r.Action == RecurringWriteReserveSlot &&
			(!r.Reservation.StartsAt.Equal(approved.StartsAt) || r.Reservation.Minutes != approved.Minutes) {
			return notApproved
		}
		return nil
	})
	require.NoError(t, err)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("guarded"))
	for name, change := range map[string]func(*calendariusmodels.SlotReservation){
		"start":   func(r *calendariusmodels.SlotReservation) { r.StartsAt = r.StartsAt.Add(15 * time.Minute) },
		"minutes": func(r *calendariusmodels.SlotReservation) { r.Minutes = 45 },
	} {
		other := approved
		change(&other)
		assert.ErrorIs(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", other)), notApproved, name)
	}
	_, exists := rsDay(t, db)
	assert.False(t, exists, "a denied reservation writes nothing")
	result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", approved)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationAcquired, result.Disposition)
}

// Every authorization attempt gets a fresh copy: a change the authorizer
// makes on an attempt that is then retried is not seen by the retry.
func TestRecurringWriteAuthority_FreshReservationCopyPerAttempt(t *testing.T) {
	ctx := context.Background()
	_, db := newRecurringScheduleTestFacade(t)
	retry := &recurringAuthRetryDB{DB: db, afterFirst: func() {}}
	var seen []int
	f, err := NewRecurringScheduleFacadeWithWriteAuthorization(retry, func(_ context.Context, _ dal.ReadwriteTransaction, r RecurringWriteRequest) error {
		if r.Reservation != nil {
			seen = append(seen, r.Reservation.Minutes)
			r.Reservation.Minutes = 60
		}
		return nil
	})
	require.NoError(t, err)
	created, err := NewRecurringScheduleFacade(db).CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("guarded"))
	require.NoError(t, err)
	retry.attempts = 0
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "a1"))))
	assert.Equal(t, 2, retry.attempts, "the first attempt was rolled back and retried")
	assert.Equal(t, []int{30, 30}, seen)
	listed := rsListed(t, f, created.HappeningID)
	require.Len(t, listed, 1)
	assert.Equal(t, 30, listed[0].Reservation.Minutes)
}

// The authorizer gets a copy: changing it does not change what is stored.
func TestRecurringWriteAuthority_ReservationIsACopy(t *testing.T) {
	ctx := context.Background()
	_, db := newRecurringScheduleTestFacade(t)
	f, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, func(_ context.Context, _ dal.ReadwriteTransaction, r RecurringWriteRequest) error {
		if r.Reservation != nil {
			r.Reservation.Minutes = 60
			r.Reservation.Resource.ItemID = "c_bob"
		}
		return nil
	})
	require.NoError(t, err)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("guarded"))
	held := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held)))
	listed := rsListed(t, f, id)
	require.Len(t, listed, 1)
	assert.Equal(t, 30, listed[0].Reservation.Minutes)
	assert.Equal(t, held.Resource, listed[0].Reservation.Resource)
}

// listFailDB fails every GetMulti outside a transaction.
type listFailDB struct{ dal.DB }

func (listFailDB) GetMulti(context.Context, []dalrecord.Record) error {
	return errors.New("simulated list error")
}

func TestReservationStorageErrors(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	bySet := NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failSet: true}
	}})
	result, err := bySet.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "r1"))
	assert.ErrorContains(t, err, "simulated set error")
	assert.Empty(t, result.Disposition)
	byDay := NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: dbo4calendarius.DaysCollection}
	}})
	result, err = byDay.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "a", "r1"))
	assert.ErrorContains(t, err, "simulated get error")
	assert.Empty(t, result.Disposition)
	_, err = NewRecurringScheduleFacade(listFailDB{db}).ListSlotReservations(ctx, rsSpace, calendariusmodels.SlotReservationQuery{
		From: time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.October, 23, 0, 0, 0, 0, time.UTC),
	})
	assert.ErrorContains(t, err, "simulated list error")
}

// rsMaxRef is a 64-byte holder part (the longest allowed).
func rsMaxRef(fill byte) string {
	return strings.Repeat(string(fill), calendariusmodels.SlotReservationRefPartMaxBytes)
}

// Release records accumulate per occurrence and nothing bounds a day's
// occurrences, so the day record is budgeted by size: one hold at a time,
// with 20 longest release records on each of many occurrences, a full day
// takes no new hold, while releasing the outstanding hold and an ordinary
// cancellation still succeed.
func TestReserveSlot_DayByteBudgetCountsReleaseRecords(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("churn"))
	other := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("churn-other"))
	outstanding := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding)))

	holder := coretypes.ItemRef{ExtID: coretypes.ExtID(rsMaxRef('m')), Collection: rsMaxRef('c'), ItemID: rsMaxRef('i')}
	releasedOccurrence := func(n int) *dbo4calendarius.HappeningAdjustment {
		adjustment := &dbo4calendarius.SlotAdjustment{}
		for i := range 20 {
			requestID := fmt.Sprintf("%03d%03d%s", n, i, strings.Repeat("r", calendariusmodels.SlotReservationRequestIDMaxBytes-6))
			adjustment.RequestIDs = calendariusmodels.AppendRequestID(adjustment.RequestIDs, dbo4calendarius.ReleasedReservationKey(holder, requestID))
		}
		return &dbo4calendarius.HappeningAdjustment{Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": adjustment}}
	}
	addOccurrence := func(day dbo4calendarius.CalendarDayEntry, n int) {
		churned := fmt.Sprintf("churned%03d", n)
		day.Data.HappeningIDs = append(day.Data.HappeningIDs, churned)
		day.Data.HappeningAdjustments[churned] = releasedOccurrence(n)
	}
	day, _ := rsDay(t, db)
	perOccurrence := dayRecordSize(day.Data)
	addOccurrence(day, 0)
	perOccurrence = dayRecordSize(day.Data) - perOccurrence
	assert.Greater(t, perOccurrence, 20*300, "20 longest release records")
	n := 1
	for ; dayRecordSize(day.Data)+perOccurrence < reservationDayBytesMax; n++ {
		addOccurrence(day, n)
	}
	rsSaveDay(t, db, day)

	// Just under the budget a new hold is taken, and its release does not
	// grow the record.
	held := rsReservation(19, 0, 30, "b", "b1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, other, "0", "2026-10-22", held)))
	day, _ = rsDay(t, db)
	before := dayRecordSize(day.Data)
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, other, "0", "2026-10-22", held.Holder, held.RequestID)))
	day, _ = rsDay(t, db)
	assert.LessOrEqual(t, dayRecordSize(day.Data), before, "a release never grows the record")

	// At the budget, a new hold is refused on any happening of the day.
	addOccurrence(day, n)
	rsSaveDay(t, db, day)
	require.GreaterOrEqual(t, dayRecordSize(day.Data), reservationDayBytesMax)
	for _, happeningID := range []string{id, other} {
		_, err := f.ReserveSlot(ctx, rsUser, rsSpace, happeningID, "0", "2026-10-22", rsReservation(20, 0, 30, "c", "c1"))
		assert.ErrorIs(t, err, contract4calendarius.ErrDayReservationCapacity)
	}
	// The outstanding hold still replays, is released, and an ordinary
	// cancellation still fits: the record stays well under 1 MiB.
	result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition)
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding.Holder, outstanding.RequestID)))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, other, "0", "2026-10-22", "closed today", "cancel-1"))
	day, _ = rsDay(t, db)
	assert.Empty(t, day.Data.Reservations())
	assert.Less(t, dayRecordSize(day.Data), reservationDayBytesMax+16<<10)
}

// A day record that cannot be encoded counts as full.
func TestDayRecordSize_UnencodableIsFull(t *testing.T) {
	day := &dbo4calendarius.CalendarDayDbo{HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{
		"h": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {
			Cancellation: &dbo4calendarius.Cancellation{At: time.Date(10001, time.January, 1, 0, 0, 0, 0, time.UTC)},
		}}},
	}}
	assert.Equal(t, math.MaxInt, dayRecordSize(day))
}

// Replay and released answers come from the stored day record: after the
// series moves to another weekday or zone, a retry of a hold made before
// still answers and its release works, while a new hold on the old date is
// refused.
func TestReserveSlot_RetryAfterTheSeriesChanged(t *testing.T) {
	ctx := context.Background()
	editSlot := func(change func(*dbo4calendarius.HappeningSlot)) func(*testing.T, *RecurringScheduleFacade, dal.DB, string) {
		return func(t *testing.T, _ *RecurringScheduleFacade, db dal.DB, id string) {
			happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
			require.NoError(t, db.Get(ctx, happening.Record))
			if change == nil {
				happening.Data.Slots["1"] = happening.Data.Slots["0"]
				delete(happening.Data.Slots, "0")
			} else {
				change(happening.Data.Slots["0"])
			}
			require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Set(ctx, happening.Record)
			}))
		}
	}
	for name, c := range map[string]struct {
		change func(*testing.T, *RecurringScheduleFacade, dal.DB, string)
		newErr error
	}{
		"to Fridays": {editSlot(func(slot *dbo4calendarius.HappeningSlot) {
			slot.Weekdays = []dbo4calendarius.WeekdayCode{dbo4calendarius.Friday2}
		}), contract4calendarius.ErrOccurrenceNotFound},
		// 18:00 in Dublin is Friday 06:00 in Auckland: not on the date.
		"to another zone": {editSlot(func(slot *dbo4calendarius.HappeningSlot) {
			slot.TimeZone = "Pacific/Auckland"
		}), calendariusmodels.ErrInvalidRecurringRequest},
		"slot removed": {editSlot(nil), contract4calendarius.ErrRecurringHappeningNotFound},
		"happening cancelled": {func(t *testing.T, f *RecurringScheduleFacade, _ dal.DB, id string) {
			require.NoError(t, f.CancelHappening(ctx, rsUser, rsSpace, id, "closed", "close"))
		}, contract4calendarius.ErrRecurringHappeningClosed},
		"happening deleted": {func(t *testing.T, _ *RecurringScheduleFacade, db dal.DB, id string) {
			require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Delete(ctx, dbo4calendarius.NewHappeningEntry(rsSpace, id).Key)
			}))
		}, contract4calendarius.ErrRecurringHappeningNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("moving"))
			kept, released := rsReservation(18, 0, 30, "a", "a1"), rsReservation(19, 0, 30, "b", "b1")
			for _, r := range []calendariusmodels.SlotReservation{kept, released} {
				require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", r)))
			}
			require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", released.Holder, released.RequestID)))

			c.change(t, f, db, id)

			for r, want := range map[*calendariusmodels.SlotReservation]calendariusmodels.SlotReservationDisposition{
				&kept: calendariusmodels.SlotReservationReplayed, &released: calendariusmodels.SlotReservationReleased,
			} {
				result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", *r)
				require.NoError(t, err, r.RequestID)
				assert.Equal(t, want, result.Disposition, r.RequestID)
			}
			moved := kept
			moved.Minutes = 45
			_, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", moved)
			assert.ErrorIs(t, err, contract4calendarius.ErrRequestIDConflict)
			result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(20, 0, 30, "c", "c1"))
			assert.ErrorIs(t, err, c.newErr, "a new hold needs an open Happening and a current occurrence")
			assert.Empty(t, result.Disposition)
			require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", kept.Holder, kept.RequestID)))
			if day, ok := rsDay(t, db); ok {
				assert.Empty(t, day.Data.Reservations())
			}
			assert.Empty(t, rsListed(t, f, id))
		})
	}
}

package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
		Holder: holder, RequestID: requestID,
	}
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
		Resource: facade4calendariustest.ConformanceReservationResource, Holder: holder, RequestID: "r1",
	}
}

func TestReserveSlot_FarZonesTwoDayRecordsApart(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	westID := rsCreate(t, f, rsFarZoneRequest("west", "Pacific/Pago_Pago", calendariusmodels.Sunday, "23:00"))
	eastID := rsCreate(t, f, rsFarZoneRequest("east", "Pacific/Kiritimati", calendariusmodels.Tuesday, "00:00"))
	// East first this time (the conformance suite books west first).
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, eastID, "0", "2026-12-22", rsFarZoneHold("booking/b")))
	assert.ErrorIs(t, f.ReserveSlot(ctx, rsUser, rsSpace, westID, "0", "2026-12-20", rsFarZoneHold("booking/a")), contract4calendarius.ErrSlotTaken)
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
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "9999-12-31", held))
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
	err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "0000-12-31", held)
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorContains(t, err, "years 0001..9999")
	_, exists := rsDayOn(t, db, "0001-01-01")
	assert.False(t, exists)
}

func TestReserveSlot_WholeMinuteIsCheckedInUTC(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	dublin, _ := time.LoadLocation("Europe/Dublin")
	lmt := rsReservation(18, 0, 30, "h", "r1")
	lmt.StartsAt = time.Date(1900, time.January, 1, 18, 0, 0, 0, dublin) // 18:25:21Z
	assert.ErrorIs(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", lmt), calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", func() calendariusmodels.SlotReservation {
		lmt.StartsAt = lmt.StartsAt.UTC()
		return lmt
	}()), calendariusmodels.ErrInvalidRecurringRequest)
}

func TestReleaseMarkersNeverMatchRequestIDs(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	marker := dbo4calendarius.ReleasedReservationKey("h", "r1")

	// Release first: an ordinary write cannot use the marker as its ID.
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h", "r1"))
	assert.ErrorIs(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", marker), calendariusmodels.ErrInvalidRecurringRequest)
	day, _ := rsDay(t, db)
	assert.Nil(t, day.Data.HappeningAdjustments[id].Slots["0"].Cancellation)

	// An ordinary ID first, on the next week's occurrence: an ID shaped like
	// a marker but without the reserved prefix does not count as a release,
	// so h/r1 still holds there.
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-29", "away", marker[1:]))
	nextWeek := rsReservation(18, 0, 30, "h", "r1")
	nextWeek.StartsAt = nextWeek.StartsAt.AddDate(0, 0, 7)
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-29", nextWeek))
	day, _ = rsDayOn(t, db, "2026-10-29")
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Len(t, adjustment.Reservations, 1)
	assert.Equal(t, []string{marker[1:]}, adjustment.RequestIDs)
}

func TestReserveSlot_StoresApprovedShapeAndReleaseIsFinal(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))

	held := rsReservation(18, 30, 30, "cmSessions/ab12", "r1")
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
	day, exists := rsDay(t, db)
	require.True(t, exists)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	raw, err := json.Marshal(adjustment)
	require.NoError(t, err)
	assert.JSONEq(t, `{"reservations":[{"startsAt":"2026-10-22T17:30:00Z","minutes":30,`+
		`"resource":{"module":"contactus","collection":"contacts","itemID":"c_ana"},`+
		`"holder":"cmSessions/ab12","requestID":"r1"}]}`, string(raw))
	assert.Equal(t, []string{id}, day.Data.HappeningIDs)

	// Releasing remembers the pair on the occurrence, so the slot adjustment
	// and the day stay, and a late retry of the reservation holds nothing.
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "cmSessions/ab12", "r1"))
	day, exists = rsDay(t, db)
	require.True(t, exists)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Empty(t, adjustment.Reservations)
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey("cmSessions/ab12", "r1")}, adjustment.RequestIDs)
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
	day, _ = rsDay(t, db)
	assert.Empty(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations)

	// A fresh request ID holds again, and a cancel keeps it and the history.
	held.RequestID = "r2"
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel"))
	day, _ = rsDay(t, db)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.NotNil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey("cmSessions/ab12", "r1"), "cancel"}, adjustment.RequestIDs)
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
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", night))
	day, _ := rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations, 1)
	from := time.Date(2026, time.October, 21, 0, 0, 0, 0, dublin)
	occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 2))
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	assert.Equal(t, "2026-10-22", occurrences[0].LocalDate)
	assert.Len(t, occurrences[0].Reservations, 1)
	// 23:30Z on the 22nd is 00:30 on the 23rd in Dublin: not the 22nd's.
	late := rsReservation(0, 30, 30, "h", "r2")
	late.StartsAt = time.Date(2026, time.October, 22, 23, 30, 0, 0, time.UTC)
	assert.ErrorIs(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", late), calendariusmodels.ErrInvalidRecurringRequest)

	// A legacy slot without a stored zone: ExpandOccurrences would take the
	// caller's zone, ReserveSlot has none, so it refuses rather than guess.
	legacyID := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("legacy"))
	legacy := dbo4calendarius.NewHappeningEntry(rsSpace, legacyID)
	require.NoError(t, db.Get(ctx, legacy.Record))
	legacy.Data.Slots["0"].TimeZone = ""
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, legacy.Record)
	}))
	assert.ErrorIs(t, f.ReserveSlot(ctx, rsUser, rsSpace, legacyID, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r3")), calendariusmodels.ErrInvalidRecurringRequest)
}

func TestReleaseSlotReservation_DeletedHappeningKeepsBlocking(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	retired := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("old-hours"))
	current := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("new-hours"))
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, retired, "0", "2026-10-22", rsReservation(18, 0, 30, "booking/a", "a1")))

	// The mentor retires the availability happening while the booking stands.
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
	require.NoError(t, DeleteHappening(userCtx, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: retired, HappeningType: dbo4calendarius.HappeningTypeRecurring,
	}))
	_, err := f.GetRecurring(ctx, rsSpace, retired)
	require.Error(t, err, "the happening is deleted")
	day, _ := rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[retired].Slots["0"].Reservations, 1)

	other := rsReservation(18, 15, 30, "booking/b", "b1")
	assert.ErrorIs(t, f.ReserveSlot(ctx, rsUser, rsSpace, current, "0", "2026-10-22", other), contract4calendarius.ErrSlotTaken)
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, retired, "0", "2026-10-22", "booking/a", "a1"))
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, current, "0", "2026-10-22", other))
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
		"reserve no slot":       f.ReserveSlot(ctx, rsUser, rsSpace, id, "", "2026-10-22", ok),
		"reserve bad date":      f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "", ok),
		"reserve bad interval":  f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", invalid),
		"release no slot":       f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "", "2026-10-22", "h", "r1"),
		"release spaced holder": f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h ", "r1"),
		"release no request ID": f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h", ""),
		"reserve non-ASCII ID":  f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", nonASCII),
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
	assert.ErrorContains(t, wrap(reservationDaysTx{fail: true}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held), "simulated get multi error")
	require.NoError(t, wrap(reservationDaysTx{}).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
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
		return f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h", "r1")
	}

	byDays := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: dbo4calendarius.DaysCollection}
	})
	assert.ErrorContains(t, release(byDays), "simulated get error")

	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
	// A slot that was never adjusted on that day is a no-op.
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "7", "2026-10-22", "h", "r1"))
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
	held := rsReservation(18, 0, 30, "booking/a", "a1")
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "booking/a", "a1"))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "", "cancel"))
	require.Len(t, seen, 4)
	assert.Equal(t, RecurringWriteRequest{
		SpaceID: rsSpace, ActorUID: rsUser, HappeningID: id, RequestID: "a1", Action: RecurringWriteReserveSlot,
		SlotID: "0", LocalDate: "2026-10-22", Holder: "booking/a", Resource: facade4calendariustest.ConformanceReservationResource,
	}, seen[1])
	assert.Equal(t, RecurringWriteRequest{
		SpaceID: rsSpace, ActorUID: rsUser, HappeningID: id, RequestID: "a1", Action: RecurringWriteReleaseReservation,
		SlotID: "0", LocalDate: "2026-10-22", Holder: "booking/a",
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
			return f.ReserveSlot(ctx, rsUser, rsSpace, happeningID, slotID, localDate, r)
		}
	}
	for range 10 {
		t.Run("one slot, eight buyers", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			var runs []func(*RecurringScheduleFacade) error
			for i := range 8 {
				runs = append(runs, reserveAs(id, "0", "2026-10-22", rsReservation(18, i, 30, fmt.Sprintf("buyer/%d", i), "r")))
			}
			requireExactlyOneCommitted(t, raceReservations(f, runs...))
			assert.Equal(t, 1, countReservations(t, db, "2026-10-22"))
		})
		t.Run("two happenings", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			first := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("first"))
			second := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("second"))
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(first, "0", "2026-10-22", rsReservation(18, 0, 30, "booking/a", "a")),
				reserveAs(second, "0", "2026-10-22", rsReservation(18, 10, 30, "booking/b", "b"))))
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
				reserveAs(id, "0", "2026-10-22", rsReservation(18, 15, 30, "booking/a", "a")),
				reserveAs(id, "late", "2026-10-22", rsReservation(18, 30, 30, "booking/b", "b"))))
			assert.Equal(t, 1, countReservations(t, db, "2026-10-22"))
		})
		t.Run("day records two days apart", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			westID := rsCreate(t, f, rsFarZoneRequest("west", "Pacific/Pago_Pago", calendariusmodels.Sunday, "23:00"))
			eastID := rsCreate(t, f, rsFarZoneRequest("east", "Pacific/Kiritimati", calendariusmodels.Tuesday, "00:00"))
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(westID, "0", "2026-12-20", rsFarZoneHold("booking/a")),
				reserveAs(eastID, "0", "2026-12-22", rsFarZoneHold("booking/b"))))
			assert.Equal(t, 1, countReservations(t, db, "2026-12-20", "2026-12-22"))
		})
		t.Run("neighbouring day records", func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			dublinID := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("dublin"))
			aucklandID := rsCreate(t, f, rsAucklandRequest("auckland"))
			inAuckland := rsReservation(18, 0, 30, "booking/b", "b")
			requireExactlyOneCommitted(t, raceReservations(f,
				reserveAs(dublinID, "0", "2026-10-22", rsReservation(18, 0, 30, "booking/a", "a")),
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
		require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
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
			return removeCancellationFromCalendarDay(ctx, wrap(tx), id, "0", nil, "2026-10-22", day)
		})
	}
	same := func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction { return tx }

	// A cancelled occurrence holding a reservation: the cancellation goes,
	// the reservation stays and the day is saved.
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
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
		return removeCancellationFromCalendarDay(ctx, tx, id, "0", nil, "2026-10-22", day)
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
	holder := strings.Repeat("h", calendariusmodels.SlotReservationHolderMaxBytes)
	requestID := strings.Repeat("r", calendariusmodels.RecurringRequestIDMaxBytes)
	held := rsReservation(18, 0, 30, holder, requestID)
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", holder, requestID))
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", held))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Empty(t, adjustment.Reservations, "the late retry holds nothing")
	assert.Equal(t, []string{dbo4calendarius.ReleasedReservationKey(holder, requestID)}, adjustment.RequestIDs)
}

// A single-date cancel and its revoke leave no timing override behind: when
// the weekly slot later moves from 18:00 to 19:00, that date follows it.
// "reserve after cancel" is the case where the cancel's same-slot copy sits
// next to a reservation, so revoke must recognise and drop it.
func TestLegacyCancelRevokeLeavesNoTimingOverride(t *testing.T) {
	for _, reserve := range []string{"never", "before cancel", "after cancel"} {
		t.Run(reserve, func(t *testing.T) {
			ctx := context.Background()
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			hold := func() {
				t.Helper()
				require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
			}
			userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
			request := dto4calendarius.CancelHappeningRequest{
				HappeningRequest: dto4calendarius.HappeningRequest{
					SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id, HappeningType: dbo4calendarius.HappeningTypeRecurring,
				},
				Date: "2026-10-22", SlotID: "0",
			}
			if reserve == "before cancel" {
				hold()
			}
			require.NoError(t, CancelHappening(userCtx, request))
			if reserve == "after cancel" {
				hold()
			}
			require.NoError(t, RevokeHappeningCancellation(userCtx, request))

			happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
			require.NoError(t, db.Get(ctx, happening.Record))
			happening.Data.Slots["0"].Start.Time = "19:00"
			happening.Data.Slots["0"].End.Time = "20:00"
			require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Set(ctx, happening.Record)
			}))

			dublin, _ := time.LoadLocation("Europe/Dublin")
			from := time.Date(2026, time.October, 22, 0, 0, 0, 0, dublin)
			occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 1))
			require.NoError(t, err)
			require.Len(t, occurrences, 1)
			o := occurrences[0]
			assert.Equal(t, "19:00", o.Start.In(dublin).Format("15:04"))
			assert.False(t, o.Cancelled)
			assert.False(t, o.Rescheduled)
			if reserve == "never" {
				_, exists := rsDay(t, db)
				assert.False(t, exists, "nothing is left on the day")
			} else {
				assert.Len(t, o.Reservations, 1, "the reservation stays")
			}
		})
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
					require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "h", "r1")))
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
					assert.Len(t, o.Reservations, 1, "the reservation stays")
				}
			})
		}
	}
}

func TestIsCancellationCopy(t *testing.T) {
	slot := &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2026-10-01", Time: "18:00"}},
	}}
	cancelCopy := *slot
	cancelCopy.Start.Date = "2026-10-22"
	moved := cancelCopy
	moved.Start.Time = "18:30"
	assert.True(t, isCancellationCopy(&cancelCopy, slot, "2026-10-22"))
	assert.False(t, isCancellationCopy(&moved, slot, "2026-10-22"), "a real time change")
	assert.False(t, isCancellationCopy(&cancelCopy, slot, "2026-10-29"), "another date")
	assert.False(t, isCancellationCopy(nil, slot, "2026-10-22"))
	assert.False(t, isCancellationCopy(&cancelCopy, nil, "2026-10-22"), "the slot is gone")
}

func TestSpaceLevelWritesRefuseAMalformedSpaceID(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	_, err := f.CreateRecurringHappening(ctx, rsUser, "bad-space", facade4calendariustest.ConformanceRecurringRequest("c"))
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, f.ReleaseSlotReservation(ctx, rsUser, "bad-space", "h", "0", "2026-10-22", "h", "r1"), calendariusmodels.ErrInvalidRecurringRequest)
	assert.Error(t, f.ReserveSlot(ctx, rsUser, "bad-space", "h", "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
}

func TestWritesRefuseABlankUserID(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	for _, userID := range []string{"", "  "} {
		_, err := f.CreateRecurringHappening(ctx, userID, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
		assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningUnauthorized)
		assert.ErrorIs(t, f.ReleaseSlotReservation(ctx, userID, rsSpace, "h", "0", "2026-10-22", "h", "r1"), contract4calendarius.ErrEventHappeningUnauthorized)
		assert.ErrorIs(t, f.ReserveSlot(ctx, userID, rsSpace, "h", "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")), contract4calendarius.ErrEventHappeningUnauthorized)
	}
}

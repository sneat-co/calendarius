package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/require"
)

const originalMoveDate = "2026-10-22"

func moveHappeningRequest(id string) dto4calendarius.HappeningRequest {
	return dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id}
}

func moveSlotRequest(id, destination string) dto4calendarius.HappeningSlotDateRequest {
	return dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: moveHappeningRequest(id), Date: originalMoveDate,
		Slot: dto4calendarius.HappeningSlotWithID{ID: "0", HappeningSlot: dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Repeats: dbo4calendarius.RepeatPeriodOnce,
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: destination, Time: "12:00"},
					End:   dbo4calendarius.DateTime{Time: "13:00"},
				},
			},
		}},
	}
}

func TestMovedOccurrenceOrdinaryWritesAndRollback(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("move"))
	user := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
	const first, second = "2027-02-04", "2027-03-04"
	adjust := moveSlotRequest(id, first)
	adjust.Slot.Locations = []dbo4calendarius.Location{{Type: "physical", Title: "Library"}}
	cancel := dto4calendarius.CancelHappeningRequest{HappeningRequest: adjust.HappeningRequest, SlotID: "0", Date: originalMoveDate, Reason: "private reason"}
	restore := dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: adjust.HappeningRequest, SlotID: "0", Date: originalMoveDate}
	wrongDay := adjust
	wrongDay.Date = "2026-10-23"
	require.ErrorContains(t, AdjustSlot(user, wrongDay), "original date")
	require.NoError(t, AdjustSlot(user, adjust))
	firstDay, exists := rsDayOn(t, db, first)
	require.True(t, exists)
	require.Len(t, firstDay.Data.MovedHere, 1)
	require.Empty(t, firstDay.Data.HappeningIDs)
	want := firstDay.Data.MovedHere[0]
	require.Equal(t, originalMoveDate, want.OriginalDate)

	failure := errors.New("synthetic destination read error")
	brokenDB := financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return failingMoveRead{ReadwriteTransaction: tx, date: first, err: failure}
	}}
	brokenUser := facade.NewContextWithUserID(facade.WithSneatDB(ctx, brokenDB), rsUser)
	require.ErrorIs(t, CancelHappening(brokenUser, cancel), failure)
	require.ErrorIs(t, CancelSlotAdjustment(brokenUser, restore), failure)
	require.ErrorIs(t, AdjustSlot(brokenUser, moveSlotRequest(id, second)), failure)
	firstDay, _ = rsDayOn(t, db, first)
	require.Equal(t, []dbo4calendarius.MovedOccurrence{want}, firstDay.Data.MovedHere)
	require.NoError(t, CancelHappening(user, cancel))
	require.ErrorIs(t, RevokeHappeningCancellation(brokenUser, cancel), failure)
	firstDay, _ = rsDayOn(t, db, first)
	require.True(t, firstDay.Data.MovedHere[0].Canceled)
	require.NoError(t, RevokeHappeningCancellation(user, cancel))
	firstDay, _ = rsDayOn(t, db, first)
	require.Equal(t, []dbo4calendarius.MovedOccurrence{want}, firstDay.Data.MovedHere)

	// The transaction rolls the destination back if saving the source fails.
	brokenWriteDB := financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: tx, failSetID: originalMoveDate}
	}}
	start := time.Date(2027, 3, 4, 18, 0, 0, 0, time.UTC)
	require.ErrorContains(t, rsFacade(brokenWriteDB).RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, start, "atomic"), "simulated set error")
	_, exists = rsDayOn(t, db, second)
	require.False(t, exists)
	firstDay, exists = rsDayOn(t, db, first)
	require.True(t, exists)
	require.Equal(t, []dbo4calendarius.MovedOccurrence{want}, firstDay.Data.MovedHere)

	require.NoError(t, f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, start, "second"))
	sourceDay, _ := rsDay(t, db)
	_, sourceChange := sourceDay.Data.GetAdjustment(id, "0")
	require.Equal(t, adjust.Slot.Locations, sourceChange.Adjustment.Locations)
	_, exists = rsDayOn(t, db, first)
	require.False(t, exists)
	// With the original weekday gone, the explicit destination link still
	// permits edits to the moved occurrence. A destination read error propagates.
	entry := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	entry.Data.Slots["0"].Weekdays = []dbo4calendarius.WeekdayCode{dbo4calendarius.Friday2}
	saveMoveTestRecord(t, db, entry.Record)
	brokenDB = financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return failingMoveRead{ReadwriteTransaction: tx, date: second, err: failure}
	}}
	brokenUser = facade.NewContextWithUserID(facade.WithSneatDB(ctx, brokenDB), rsUser)
	require.ErrorIs(t, AdjustSlot(brokenUser, moveSlotRequest(id, first)), failure)
	require.ErrorIs(t, rsFacade(brokenDB).CancelOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, "", "failed"), failure)
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, "", "live-moved"))
	require.NoError(t, CancelSlotAdjustment(user, restore))
	_, exists = rsDayOn(t, db, second)
	require.False(t, exists)
	// The receipt survives restoring the schedule.
	require.NoError(t, f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, start, "second"))
	_, exists = rsDayOn(t, db, second)
	require.False(t, exists)
}

type failingMoveRead struct {
	dal.ReadwriteTransaction
	date string
	err  error
}

func (tx failingMoveRead) Get(ctx context.Context, r record.Record) error {
	if r.Key().Collection() == dbo4calendarius.DaysCollection && r.Key().ID == tx.date {
		return tx.err
	}
	return tx.ReadwriteTransaction.Get(ctx, r)
}

func saveMoveTestRecord(t *testing.T, db dal.DB, r record.Record) {
	t.Helper()
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, r)
	}))
}

func TestMoveCapacityProtectsBothDays(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("move"))
	user := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
	const destination = "2027-02-04"
	from := time.Date(2027, 2, 4, 12, 0, 0, 0, time.UTC)
	move := func(request string) error {
		return f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, from, request)
	}
	adjust := moveSlotRequest(id, destination)
	fullDest := dbo4calendarius.NewCalendarDayEntry(rsSpace, destination)
	padMoveDay(t, fullDest.Data, reservationDayBytesMax)
	rsSaveDay(t, db, fullDest)
	require.ErrorContains(t, move("destination-full"), "calendar day is full")
	_, exists := rsDay(t, db)
	require.False(t, exists)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, fullDest.Key)
	}))
	fullSource := dbo4calendarius.NewCalendarDayEntry(rsSpace, originalMoveDate)
	padMoveDay(t, fullSource.Data, reservationDayBytesMax)
	rsSaveDay(t, db, fullSource)
	require.ErrorContains(t, move("source-full"), "calendar day is full")
	require.ErrorContains(t, AdjustSlot(user, adjust), "calendar day is full")
	_, exists = rsDayOn(t, db, destination)
	require.False(t, exists)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, fullSource.Key)
	}))

	require.NoError(t, move("accepted"))
	source, _ := rsDay(t, db)
	padMoveDay(t, source.Data, reservationDayBytesMax-50)
	rsSaveDay(t, db, source)
	cancel := dto4calendarius.CancelHappeningRequest{HappeningRequest: adjust.HappeningRequest, SlotID: "0", Date: originalMoveDate, Reason: strings.Repeat("x", 100)}
	require.ErrorContains(t, CancelHappening(user, cancel), "calendar day is full")
	day, _ := rsDayOn(t, db, destination)
	require.False(t, day.Data.MovedHere[0].Canceled)

	// Revoking an existing projection removes an indexed field even on a full destination.
	padMoveDay(t, day.Data, reservationDayBytesMax+100)
	rsSaveDay(t, db, day)
	require.ErrorContains(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, "", "full-destination"), "calendar day is full")
	// Simulate older ordinary writes filling a day after it was cancelled.
	day, _ = rsDayOn(t, db, destination)
	day.Data.MovedHere[0].Canceled = true
	// The existing padding keeps the record over the limit after shrinking.
	rsSaveDay(t, db, day)
	_, change := source.Data.GetAdjustment(id, "0")
	canceled := CreateCancellation("u", "")
	change.Cancellation = &canceled
	rsSaveDay(t, db, source)
	require.NoError(t, RevokeHappeningCancellation(user, cancel))
	day, _ = rsDayOn(t, db, destination)
	require.False(t, day.Data.MovedHere[0].Canceled)
	require.Greater(t, measureMoveDay(day.Data).bytes, reservationDayBytesMax)

	// A copied series date remains source-only through either cancellation entry point.
	const copiedDate = "2026-08-06"
	legacy := dbo4calendarius.NewCalendarDayEntry(rsSpace, originalMoveDate)
	legacy.Data.HappeningIDs = []string{id}
	change = slotAdjustmentForWrite(legacy.Data, id, "0")
	change.Adjustment = &dbo4calendarius.HappeningSlot{}
	change.Adjustment.Start.Date = copiedDate
	rsSaveDay(t, db, legacy)
	require.NoError(t, CancelHappening(user, cancel))
	require.NoError(t, RevokeHappeningCancellation(user, cancel))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, "", "cancel-source-only"))
	require.NoError(t, RevokeHappeningCancellation(user, cancel))
	legacy, _ = rsDay(t, db)
	_, change = legacy.Data.GetAdjustment(id, "0")
	require.Nil(t, change.Cancellation)
	require.Equal(t, copiedDate, change.Adjustment.Start.Date)
	require.Empty(t, change.Adjustment.End.Time)
	_, exists = rsDayOn(t, db, copiedDate)
	require.False(t, exists)
}

func padMoveDay(t *testing.T, day *dbo4calendarius.CalendarDayDbo, wantBytes int) {
	t.Helper()
	for i := 0; ; i++ {
		id := fmt.Sprintf("padding-%d", i)
		day.HappeningIDs = append(day.HappeningIDs, id)
		adjustment := slotAdjustmentForWrite(day, id, "0")
		cancellation := CreateCancellation(rsUser, "x")
		adjustment.Cancellation = &cancellation
		remaining := wantBytes - measureMoveDay(day).bytes
		require.GreaterOrEqual(t, remaining, 0)
		if remaining <= 9998 {
			adjustment.Cancellation.Reason = strings.Repeat("x", remaining+1)
			break
		}
		adjustment.Cancellation.Reason = strings.Repeat("x", 9000)
	}
	require.Equal(t, wantBytes, measureMoveDay(day).bytes)
}

type moveReadLog struct {
	t              *testing.T
	dayKeys        []string
	failDate       string
	failCollection string
}

func (log *moveReadLog) add(records ...record.Record) error {
	for _, r := range records {
		if r.Key().Collection() == log.failCollection {
			return errors.New("synthetic collection outage")
		}
		if r.Key().Collection() == dbo4calendarius.DaysCollection {
			date := r.Key().ID.(string)
			log.dayKeys = append(log.dayKeys, date)
			if date == log.failDate {
				return errors.New("synthetic original day outage")
			}
		}
	}
	return nil
}

type moveReadDB struct {
	dal.DB
	log *moveReadLog
}

func (db moveReadDB) GetMulti(ctx context.Context, records []record.Record) error {
	if err := db.log.add(records...); err != nil {
		return err
	}
	return db.DB.GetMulti(ctx, records)
}

func (db moveReadDB) RunReadwriteTransaction(context.Context, dal.RWTxWorker, ...dal.TransactionOption) error {
	db.log.t.Fatal("recurring display opened a write transaction")
	return nil
}

func (db moveReadDB) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	db.log.t.Fatal("recurring display ran a query")
	return nil, nil
}

type moveReadTx struct {
	dal.ReadTransaction
	log *moveReadLog
}

func (tx moveReadTx) GetMulti(ctx context.Context, records []record.Record) error {
	if err := tx.log.add(records...); err != nil {
		return err
	}
	return tx.ReadTransaction.GetMulti(ctx, records)
}

func (tx moveReadTx) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	tx.log.t.Fatal("recurring agenda ran a query")
	return nil, nil
}

func TestMovedOccurrenceReadsByKeyIndependentOfRowCount(t *testing.T) {
	const date = "2027-02-04"
	from := time.Date(2027, 2, 4, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()
	for _, count := range []int{5, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("move"))
			day := dbo4calendarius.NewCalendarDayEntry(rsSpace, date)
			for i := 1; i <= count; i++ {
				day.Data.MovedHere = append(day.Data.MovedHere, dbo4calendarius.MovedOccurrence{
					HappeningID: id, SlotID: "0", OriginalDate: from.AddDate(0, 0, -7*i).Format(time.DateOnly),
					Start: dbo4calendarius.DateTime{Date: date, Time: "18:00"}, TimeZone: "UTC",
					End: dbo4calendarius.DateTime{Date: date, Time: "19:00"}, Canceled: i == 1,
				})
			}
			rsSaveDay(t, db, day)
			log := &moveReadLog{t: t}
			occurrences, err := NewRecurringFacade(moveReadDB{DB: db, log: log}).ExpandOccurrences(ctx, rsSpace, id, "", from, from.AddDate(0, 0, 1))
			require.NoError(t, err)
			require.Len(t, occurrences, count+1)
			require.Equal(t, []string{"2027-02-03", date, "2027-02-05"}, log.dayKeys)
			require.True(t, occurrences[count-1].Cancelled)
			require.False(t, occurrences[count].Rescheduled)
			require.Equal(t, date, occurrences[count].LocalDate)

			log.dayKeys = nil
			a, err := newAgenda(dto4calendarius.AgendaRequest{From: date, To: date, TimeZone: "UTC"}, "UTC")
			require.NoError(t, err)
			require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				return a.readRecurring(ctx, moveReadTx{ReadTransaction: tx, log: log}, rsSpace)
			}))
			var expectedKeys []string
			for i := -8; i <= 1; i++ {
				expectedKeys = append(expectedKeys, from.AddDate(0, 0, i).Format(time.DateOnly))
			}
			require.ElementsMatch(t, expectedKeys, log.dayKeys)
			require.Len(t, a.items, count+1)
		})
	}
}

func TestMovedOccurrenceResolvesAmbiguousEndAndFiltersDeletedSeries(t *testing.T) {
	const origin, dest = "2026-10-01", "2026-10-25"
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("fold"))
	space := dbo4spaceus.NewSpaceEntry(rsSpace)
	require.NoError(t, db.Get(ctx, space.Record))
	space.Data.Timezone = &dbmodels.Timezone{Iana: "Europe/Dublin"}
	saveMoveTestRecord(t, db, space.Record)
	series := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, series.Record))
	series.Data.Slots["0"].TimeZone = "" // a legacy slot gets its zone from the Space
	saveMoveTestRecord(t, db, series.Record)

	firstFold := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)
	require.NoError(t, f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", origin, firstFold, "move"))
	day, exists := rsDayOn(t, db, dest)
	require.True(t, exists)
	require.Len(t, day.Data.MovedHere, 1)
	require.Equal(t, day.Data.MovedHere[0].Start, day.Data.MovedHere[0].End)
	log := &moveReadLog{t: t}
	r := NewRecurringFacade(moveReadDB{DB: db, log: log})
	read := func() ([]calendariusmodels.Occurrence, error) {
		return r.ExpandOccurrences(ctx, rsSpace, id, "Europe/Dublin", firstFold, firstFold.Add(time.Minute))
	}
	events, err := read()
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.True(t, firstFold.Add(time.Hour).Equal(events[0].End))
	require.Equal(t, []string{"2026-10-24", dest, origin}, log.dayKeys)
	log.failDate = origin
	_, err = read()
	require.ErrorContains(t, err, "original day outage")
	a, err := newAgenda(dto4calendarius.AgendaRequest{From: dest, To: dest, TimeZone: "Europe/Dublin"}, "Europe/Dublin")
	require.NoError(t, err)
	require.ErrorContains(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return a.readRecurring(ctx, moveReadTx{ReadTransaction: tx, log: log}, rsSpace)
	}), "original day outage")
	log.failDate = ""
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return a.readRecurring(ctx, moveReadTx{ReadTransaction: tx, log: log}, rsSpace)
	}))
	require.Len(t, a.items, 1)
	require.Equal(t, "2026-10-25T01:30:00+00:00", a.items[0].End)

	series.Data.Status = dbo4calendarius.HappeningStatusDeleted
	saveMoveTestRecord(t, db, series.Record)
	events, err = read()
	require.NoError(t, err)
	require.Empty(t, events)

	// A nearby legacy slot in an adjacent timezone can still fall outside the view.
	out, err := newAgenda(dto4calendarius.AgendaRequest{From: originalMoveDate, To: originalMoveDate, TimeZone: "Pacific/Kiritimati"}, "Europe/Dublin")
	require.NoError(t, err)
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return out.readRecurring(ctx, tx, rsSpace)
	}))
	require.Empty(t, out.items)
}

func TestMovedOccurrenceValidatesLegacyTiming(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(*dbo4calendarius.HappeningSlot, *dbo4calendarius.HappeningSlot)
		want string
	}{
		"base zone":   {func(base, _ *dbo4calendarius.HappeningSlot) { base.TimeZone = "Mars/Olympus" }, "not an IANA"},
		"move zone":   {func(_, move *dbo4calendarius.HappeningSlot) { move.TimeZone = "Mars/Olympus" }, "not an IANA"},
		"start clock": {func(_, move *dbo4calendarius.HappeningSlot) { move.Start.Time = "bad" }, "valid moved start"},
		"end clock":   {func(_, move *dbo4calendarius.HappeningSlot) { move.End.Time = "bad" }, "place the moved end"},
		"wrong key":   {func(_, move *dbo4calendarius.HappeningSlot) { move.Start.Time, move.End.Time = "25:00", "26:00" }, "cannot be represented"},
	} {
		t.Run(name, func(t *testing.T) {
			base := &dbo4calendarius.HappeningSlot{}
			move := moveSlotRequest("h", "2027-02-04").Slot.HappeningSlot
			tc.set(base, &move)
			err := syncMovedOccurrence(context.Background(), nil, rsSpace, "h", "0", originalMoveDate, "",
				base, &dbo4calendarius.SlotAdjustment{Adjustment: &move}, time.UTC)
			require.ErrorContains(t, err, tc.want)
		})
	}
	_, err := snapshotMovedOccurrence("h", "0", originalMoveDate, nil, nil, time.UTC)
	require.ErrorContains(t, err, "selected slot is unavailable")

	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("move"))
	user := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
	outOfBounds := time.Date(9999, 12, 31, 23, 30, 0, 0, time.UTC)
	require.ErrorContains(t, f.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", originalMoveDate, outOfBounds, "year"), "moved end")
	entry := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	entry.Data.Slots["0"].TimeZone = "Mars/Olympus"
	saveMoveTestRecord(t, db, entry.Record)
	require.ErrorContains(t, AdjustSlot(user, moveSlotRequest(id, "2027-02-04")), "not an IANA")
}

func TestLoadedSameDayAdjustmentUsesItsOwnZone(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, slotZone, adjustedZone, adjustedClock, endClock, viewDate, wantStart string
	}{
		{"east", "America/Los_Angeles", "Europe/Dublin", "07:00", "08:00", "2026-10-21", "2026-10-21T23:00:00-07:00"},
		{"west", "Europe/Dublin", "America/Los_Angeles", "23:00", "00:00", "2026-10-23", "2026-10-23T07:00:00+01:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			request := facade4calendariustest.ConformanceRecurringRequest("zone-change")
			request.TimeZone = tc.slotZone
			id := rsCreate(t, f, request)
			user := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
			adjustment := moveSlotRequest(id, originalMoveDate)
			adjustment.Slot.TimeZone = tc.adjustedZone
			adjustment.Slot.Start.Time = tc.adjustedClock
			adjustment.Slot.End.Time = tc.endClock
			adjustment.Slot.DurationInMinutes = 60
			require.NoError(t, AdjustSlot(user, adjustment))
			zone, err := time.LoadLocation(tc.slotZone)
			require.NoError(t, err)
			from, err := time.ParseInLocation(time.DateOnly, tc.viewDate, zone)
			require.NoError(t, err)
			occurrences, err := f.ExpandOccurrences(ctx, rsSpace, id, tc.slotZone, from, from.AddDate(0, 0, 1))
			require.NoError(t, err)
			require.Len(t, occurrences, 1)
			require.Equal(t, originalMoveDate, occurrences[0].LocalDate)
			require.Equal(t, tc.wantStart, occurrences[0].Start.In(zone).Format(agendaTimeLayout))
			a, err := newAgenda(dto4calendarius.AgendaRequest{From: tc.viewDate, To: tc.viewDate, TimeZone: tc.slotZone}, tc.slotZone)
			require.NoError(t, err)
			require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				return a.readRecurring(ctx, tx, rsSpace)
			}))
			require.Len(t, a.items, 1)
			require.Equal(t, tc.wantStart, a.items[0].Start)
		})
	}
}

func TestAgendaUsesLoadedLongSameDayAdjustment(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	request := facade4calendariustest.ConformanceRecurringRequest("long-adjustment")
	request.TimeZone = "UTC"
	id := rsCreate(t, f, request)
	user := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser)
	adjustment := moveSlotRequest(id, originalMoveDate)
	adjustment.Slot.End = dbo4calendarius.DateTime{Date: "2026-10-26", Time: "12:00"}
	adjustment.Slot.DurationInMinutes = 4 * 24 * 60
	require.NoError(t, AdjustSlot(user, adjustment))
	const viewDate = "2026-10-25"
	a, err := newAgenda(dto4calendarius.AgendaRequest{From: viewDate, To: viewDate, TimeZone: "UTC"}, "UTC")
	require.NoError(t, err)
	log := &moveReadLog{t: t, failCollection: "happenings"}
	read := func() error {
		return db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
			return a.readRecurring(ctx, moveReadTx{ReadTransaction: tx, log: log}, rsSpace)
		})
	}
	require.ErrorContains(t, read(), "load happenings for adjusted occurrences")
	log.failCollection, log.dayKeys = "", nil
	require.NoError(t, read())
	require.Len(t, a.items, 1)
	require.Equal(t, originalMoveDate, a.items[0].LocalDate)
	require.Equal(t, "2026-10-26T12:00:00+00:00", a.items[0].End)
	require.Len(t, log.dayKeys, 10)
}

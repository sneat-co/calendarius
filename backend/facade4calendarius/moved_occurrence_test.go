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
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func readMoveDay(t *testing.T, ctx context.Context, db dal.DB, date string) []dbo4calendarius.MovedOccurrence {
	t.Helper()
	day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date)
	require.NoError(t, db.Get(ctx, day.Record))
	return day.Data.MovedHere
}

func TestMovedOccurrenceRemainsOnDestinationAfterSeriesEdit(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	const original, destination = "2027-01-03", "2027-02-03"
	target.Date = original
	seedMovedTimingOccurrence(t, ctx, target, destination, "12:00")

	series := slotTimingTarget(id)
	before := loadTimingView(t, ctx, series)
	before.Schedule.StartTime = "11:59"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: series, Revision: before.Revision, Schedule: &before.Schedule,
	}))
	require.Equal(t, "12:00", loadTimingView(t, ctx, target).Schedule.StartTime)

	view, err := newAgenda(dto4calendarius.AgendaRequest{From: destination, To: destination}, "UTC")
	require.NoError(t, err)
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return view.readRecurring(ctx, tx, pricesTestSpaceID)
	}))
	require.Len(t, view.items, 1)
	require.Equal(t, "2027-02-03T12:00:00+00:00", view.items[0].Start)
	require.Equal(t, "2027-02-03T13:30:00+00:00", view.items[0].End)
	require.Equal(t, original, view.items[0].localDate)

	from, err := time.Parse(time.DateOnly, original)
	require.NoError(t, err)
	occurrences, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "UTC", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Empty(t, occurrences)
}

func TestMovedOccurrenceReMoveReplayCancelRestoreAndCleanup(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const first, second = "2027-04-04", "2027-05-04"
	writer := rsFacade(db)
	move := func(date, request string) error {
		at, err := time.Parse(editScheduleDateTime, date+"T12:00")
		require.NoError(t, err)
		return writer.RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID, target.Date, at, request)
	}
	require.NoError(t, move(first, "first"))
	require.NoError(t, move(second, "second"))
	require.NoError(t, move(first, "first"))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, first).Record), record.ErrRecordNotFound)
	rows := readMoveDay(t, ctx, db, second)
	require.Len(t, rows, 1)
	require.False(t, rows[0].Canceled)

	request := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date,
		SlotID:           target.SlotID,
		Reason:           "Fixture cancellation details",
	}
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.NoError(t, CancelHappening(user, request))
	rows = readMoveDay(t, ctx, db, second)
	require.Len(t, rows, 1)
	require.True(t, rows[0].Canceled)
	require.NoError(t, RevokeHappeningCancellation(user, request))
	rows = readMoveDay(t, ctx, db, second)
	require.Len(t, rows, 1)
	require.False(t, rows[0].Canceled)

	timing := loadTimingView(t, ctx, target)
	require.True(t, timing.CanRestore)
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: timing.Revision, Restore: true,
	}))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, second).Record), record.ErrRecordNotFound)
	source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	require.NoError(t, db.Get(ctx, source.Record))
	_, saved := source.Data.GetAdjustment(id, target.SlotID)
	require.Equal(t, dbo4calendarius.Timing{}, saved.Adjustment.Timing)
	require.Equal(t, "Café", saved.Adjustment.Locations[0].Title)
	require.Equal(t, []string{"first", "second"}, saved.RequestIDs)
	require.Equal(t, target.Date, loadTimingView(t, ctx, target).Schedule.StartDate)

	base := slotTimingTarget(id)
	series := loadTimingView(t, ctx, base)
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: base, Revision: series.Revision, Schedule: &series.Schedule,
		Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
	}))
	require.NoError(t, move(first, "first"))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, first).Record), record.ErrRecordNotFound)
}

type moveReadCounts struct {
	t        *testing.T
	keys     []string
	other    []string
	failDate string
	failure  error
}

func (c *moveReadCounts) add(records ...record.Record) error {
	for _, r := range records {
		if r.Key().Collection() == dbo4calendarius.DaysCollection {
			date := r.Key().ID.(string)
			c.keys = append(c.keys, date)
			if date == c.failDate {
				return c.failure
			}
		} else {
			c.other = append(c.other, r.Key().Collection())
		}
	}
	return nil
}

type moveCountDB struct {
	dal.DB
	counts *moveReadCounts
}

func (db moveCountDB) Get(ctx context.Context, r record.Record) error {
	if err := db.counts.add(r); err != nil {
		return err
	}
	return db.DB.Get(ctx, r)
}

func (db moveCountDB) GetMulti(ctx context.Context, rs []record.Record) error {
	if err := db.counts.add(rs...); err != nil {
		return err
	}
	return db.DB.GetMulti(ctx, rs)
}

func (db moveCountDB) RunReadwriteTransaction(context.Context, dal.RWTxWorker, ...dal.TransactionOption) error {
	db.counts.t.Fatal("display attempted a write transaction")
	return nil
}

func (db moveCountDB) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	db.counts.t.Fatal("display attempted a query")
	return nil, nil
}

type moveCountTx struct {
	dal.ReadTransaction
	counts *moveReadCounts
}

func (tx moveCountTx) Get(ctx context.Context, r record.Record) error {
	if err := tx.counts.add(r); err != nil {
		return err
	}
	return tx.ReadTransaction.Get(ctx, r)
}

func (tx moveCountTx) GetMulti(ctx context.Context, rs []record.Record) error {
	if err := tx.counts.add(rs...); err != nil {
		return err
	}
	return tx.ReadTransaction.GetMulti(ctx, rs)
}

func (tx moveCountTx) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	tx.counts.t.Fatal("recurring agenda attempted a query")
	return nil, nil
}

func TestMovedOccurrenceDiscoveryHasSameReadCountForFiveAndHundredMoves(t *testing.T) {
	for _, n := range []int{5, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			ctx, db, id := seedHappeningEdit(t, true)
			const date = "2027-02-07"
			from, err := time.Parse(time.DateOnly, date)
			require.NoError(t, err)

			series := slotTimingTarget(id)
			view := loadTimingView(t, ctx, series)
			view.Schedule.StartDate = date // an ordinary lesson on the destination
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
				SlotTimingTarget: series, Revision: view.Revision, Schedule: &view.Schedule,
			}))
			day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date)
			for i := 1; i <= n; i++ {
				day.Data.MovedHere = append(day.Data.MovedHere, dbo4calendarius.MovedOccurrence{
					HappeningID: id, SlotID: series.SlotID, OriginalDate: from.AddDate(0, 0, -7*i).Format(time.DateOnly),
					Start: dbo4calendarius.DateTime{Date: date, Time: "12:00"},
					End:   dbo4calendarius.DateTime{Date: date, Time: "13:30"}, TimeZone: "UTC", Canceled: i == 1,
				})
			}
			saveTimingRecord(t, ctx, db, day.Record)
			counts := &moveReadCounts{t: t}
			recurring := NewRecurringFacade(moveCountDB{DB: db, counts: counts})
			occurrences, err := recurring.ExpandOccurrences(ctx, series.SpaceID, id, "UTC", from, from.AddDate(0, 0, 1))
			require.NoError(t, err)
			require.Len(t, occurrences, n+1)
			require.Equal(t, []string{"2027-02-06", date, "2027-02-08"}, counts.keys)
			require.Equal(t, []string{"happenings"}, counts.other)
			require.False(t, occurrences[n].Rescheduled)
			require.Equal(t, date, occurrences[n].LocalDate)
			require.True(t, occurrences[n-1].Cancelled)

			counts.keys = nil
			agenda, err := newAgenda(dto4calendarius.AgendaRequest{From: date, To: date}, "UTC")
			require.NoError(t, err)
			require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				return agenda.readRecurring(ctx, moveCountTx{ReadTransaction: tx, counts: counts}, pricesTestSpaceID)
			}))
			require.ElementsMatch(t, displayDays(from.AddDate(0, 0, -8), 10), counts.keys)
			require.Len(t, agenda.items, n+1)
		})
	}
}

type failMoveWriteTx struct {
	dal.ReadwriteTransaction
	date     string
	err      error
	failRead bool
}

func (tx failMoveWriteTx) Get(ctx context.Context, r record.Record) error {
	if tx.failRead && r.Key().Collection() == dbo4calendarius.DaysCollection && r.Key().ID == tx.date {
		return tx.err
	}
	return tx.ReadwriteTransaction.Get(ctx, r)
}

func (tx failMoveWriteTx) Set(ctx context.Context, r record.Record) error {
	if r.Key().Collection() == dbo4calendarius.DaysCollection && r.Key().ID == tx.date {
		return tx.err
	}
	return tx.ReadwriteTransaction.Set(ctx, r)
}

func TestMovedOccurrenceFailedWriteAndFullDayLeaveSourceAndOldDestination(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const first, next = "2027-04-04", "2027-05-04"
	seedMovedTimingOccurrence(t, ctx, target, first, "12:00")

	at, err := time.Parse(editScheduleDateTime, next+"T12:00")
	require.NoError(t, err)
	tryMove := func(db dal.DB) error {
		return rsFacade(db).RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID, target.Date, at, "attempt")
	}
	before := loadTimingView(t, ctx, target)
	outage := errors.New("synthetic write failure")
	injected := financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return failMoveWriteTx{ReadwriteTransaction: tx, date: target.Date, err: outage}
	}}
	require.ErrorIs(t, tryMove(injected), outage)
	require.Equal(t, before, loadTimingView(t, ctx, target))
	require.Len(t, readMoveDay(t, ctx, db, first), 1)
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, next).Record), record.ErrRecordNotFound)

	full := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, next)
	fillMoveTestDay(full.Data)
	saveTimingRecord(t, ctx, db, full.Record)
	require.ErrorContains(t, tryMove(db), "calendar day is full")
	require.Equal(t, before, loadTimingView(t, ctx, target))
	require.Len(t, readMoveDay(t, ctx, db, first), 1)
	require.Empty(t, readMoveDay(t, ctx, db, next))
}

func fillMoveTestDay(full *dbo4calendarius.CalendarDayDbo) {
	if full.HappeningAdjustments == nil {
		full.HappeningAdjustments = make(map[string]*dbo4calendarius.HappeningAdjustment)
	}
	for i := range 60 {
		happeningID := fmt.Sprint(i)
		full.HappeningIDs = append(full.HappeningIDs, happeningID)
		cancel := CreateCancellation(pricesTestUserID, strings.Repeat("x", 9000))
		full.HappeningAdjustments[happeningID] = &dbo4calendarius.HappeningAdjustment{
			Slots: map[string]*dbo4calendarius.SlotAdjustment{"s": {Cancellation: &cancel}},
		}
	}
}

func TestSlotTimingChangesOccurrenceDateAndRestoresOriginal(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-02-07"
	schedule := HappeningEditSchedule{
		StartDate: destination, StartTime: "23:00", EndDate: "2027-02-08", EndTime: "01:00",
	}
	before := loadTimingView(t, ctx, target)
	change := SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &schedule}
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrSlotMoveTimeZoneRequired)
	setTimingSpaceZone(t, ctx, db, "UTC")
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrHappeningEditStale)
	change.Revision = loadTimingView(t, ctx, target).Revision
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.Equal(t, schedule, loadTimingView(t, ctx, target).Schedule)
	rows := readMoveDay(t, ctx, db, destination)
	require.Len(t, rows, 1)
	require.Equal(t, "2027-02-08", rows[0].End.Date)

	// A second source can land on the same day as both the first move and
	// the normal Sunday instance of the series.
	other := target
	other.Date = "2027-01-10"
	seedMovedTimingOccurrence(t, ctx, other, destination, "12:00")
	from, err := time.Parse(time.DateOnly, destination)
	require.NoError(t, err)
	events, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "UTC", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Len(t, events, 3)
	require.Equal(t, other.Date, events[0].LocalDate)
	require.Equal(t, destination, events[1].LocalDate)
	require.Equal(t, target.Date, events[2].LocalDate)

	require.NoError(t, CancelSlotAdjustment(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.HappeningDateSlotIDRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date,
		SlotID:           target.SlotID,
	}))
	rows = readMoveDay(t, ctx, db, destination)
	require.Len(t, rows, 1)
	require.Equal(t, other.Date, rows[0].OriginalDate)
	require.Equal(t, target.Date, loadTimingView(t, ctx, target).Schedule.StartDate)
}

func displayDays(first time.Time, count int) (keys []string) {
	for i := range count {
		keys = append(keys, first.AddDate(0, 0, i).Format(time.DateOnly))
	}
	return keys
}

func TestRecurringAgendaReadsRequestedAndOvernightDaysWithoutSourceHalo(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true) // unbounded Sunday 12:00–13:30
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-02-03" // Wednesday has no regular slot
	view := loadTimingView(t, ctx, target)
	schedule := HappeningEditSchedule{
		StartDate: destination, StartTime: "23:00", EndDate: "2027-02-04", EndTime: "01:30",
	}
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &schedule,
	}))
	for _, tc := range []struct {
		request string
	}{
		{destination},
		{"2027-02-04"},
	} {
		a, err := newAgenda(dto4calendarius.AgendaRequest{From: tc.request, To: tc.request}, "UTC")
		require.NoError(t, err)
		counts := &moveReadCounts{t: t}
		require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
			return a.readRecurring(ctx, moveCountTx{ReadTransaction: tx, counts: counts}, pricesTestSpaceID)
		}))
		day, err := time.Parse(time.DateOnly, tc.request)
		require.NoError(t, err)
		require.ElementsMatch(t, displayDays(day.AddDate(0, 0, -8), 10), counts.keys)
		require.Equal(t, []string{"ext", "happenings"}, counts.other) // one authoritative legacy cancellation check
		require.Len(t, a.items, 1)
		require.Equal(t, "2027-02-04T01:30:00+00:00", a.items[0].End)
	}
}

func TestRecurringPartialDayFindsAnEarlierSameDayAdjustment(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	view := loadTimingView(t, ctx, target)
	view.Schedule.StartTime, view.Schedule.EndTime = "09:00", "10:00"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule,
	}))
	counts := &moveReadCounts{t: t}
	r := NewRecurringFacade(moveCountDB{DB: db, counts: counts})
	from, err := time.Parse(editScheduleDateTime, target.Date+"T08:00")
	require.NoError(t, err)
	events, err := r.ExpandOccurrences(ctx, target.SpaceID, id, "UTC", from, from.Add(2*time.Hour))
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "09:00", events[0].Start.UTC().Format("15:04"))
	require.Equal(t, "10:00", events[0].End.UTC().Format("15:04"))
	require.Equal(t, []string{"2027-01-02", target.Date}, counts.keys)
	events, err = r.ExpandOccurrences(ctx, target.SpaceID, id, "UTC", from.Add(4*time.Hour), from.Add(5*time.Hour))
	require.NoError(t, err)
	require.Empty(t, events)
}

func TestMovedOccurrenceReadsSourceOnlyForAmbiguousDublinEnd(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	view := loadTimingView(t, ctx, target)
	view.Schedule.StartTime, view.Schedule.EndTime = "12:00", "13:00"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule,
	}))
	target.Date = "2026-10-04"
	const movedDate = "2026-10-25"
	firstFold := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)
	writer := rsFacade(db)
	require.NoError(t, writer.RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID,
		target.Date, firstFold, "move"))
	row := readMoveDay(t, ctx, db, movedDate)[0]
	require.Equal(t, row.Start, row.End) // both are 01:30 locally
	counts := &moveReadCounts{t: t}
	reader := NewRecurringFacade(moveCountDB{DB: db, counts: counts})
	events, err := reader.ExpandOccurrences(ctx, target.SpaceID, id, "Europe/Dublin", firstFold, firstFold.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, time.Hour, events[0].End.Sub(events[0].Start))
	require.Equal(t, []string{"2026-10-24", movedDate, target.Date}, counts.keys)
	agenda, err := newAgenda(dto4calendarius.AgendaRequest{From: movedDate, To: movedDate, TimeZone: "Europe/Dublin"}, "Europe/Dublin")
	require.NoError(t, err)
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return agenda.readRecurring(ctx, tx, pricesTestSpaceID)
	}))
	agenda.sort()
	require.Equal(t, "2026-10-25T01:30:00+01:00", agenda.items[0].Start)
	require.Equal(t, "2026-10-25T01:30:00+00:00", agenda.items[0].End)
	counts.failDate, counts.failure = target.Date, errors.New("original day unavailable")
	_, err = reader.ExpandOccurrences(ctx, target.SpaceID, id, "Europe/Dublin", firstFold, firstFold.Add(time.Minute))
	require.ErrorIs(t, err, counts.failure)
	require.ErrorIs(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return agenda.readRecurring(ctx, moveCountTx{ReadTransaction: tx, counts: counts}, pricesTestSpaceID)
	}), counts.failure)

	for _, bad := range []time.Time{{}, time.Date(0, 8, 1, 0, 0, 0, 0, time.UTC), time.Date(10000, 1, 10, 0, 0, 0, 0, time.UTC), firstFold.Add(time.Hour)} {
		require.Error(t, writer.RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID,
			target.Date, bad, "invalid"))
	}
}

func TestMovedWriterFailureLeavesBothDaysIntact(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-02-03"
	seedMovedTimingOccurrence(t, ctx, target, destination, "12:00")
	outage := errors.New("destination day read failed")
	injected := financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return failMoveWriteTx{ReadwriteTransaction: tx, date: destination, err: outage, failRead: true}
	}}
	failingCtx := facade.WithSneatDB(ctx, injected)
	request := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date,
		SlotID:           target.SlotID,
	}
	user := facade.NewContextWithUserID(failingCtx, pricesTestUserID)
	before := loadTimingView(t, ctx, target)
	schedule := before.Schedule
	schedule.EndTime = "14:00"
	for name, apply := range map[string]func() error{
		"cancel": func() error { return CancelHappening(user, request) },
		"restore": func() error {
			return SaveSlotTiming(failingCtx, pricesTestUserID, SlotTimingChange{
				SlotTimingTarget: target, Revision: before.Revision, Restore: true,
			})
		},
		"legacy restore": func() error {
			return CancelSlotAdjustment(user, dto4calendarius.HappeningDateSlotIDRequest{
				HappeningRequest: request.HappeningRequest, Date: target.Date, SlotID: target.SlotID,
			})
		},
		"edit": func() error {
			return SaveSlotTiming(failingCtx, pricesTestUserID, SlotTimingChange{
				SlotTimingTarget: target, Revision: before.Revision, Schedule: &schedule,
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, apply(), outage)
			require.Equal(t, before, loadTimingView(t, ctx, target))
			require.False(t, readMoveDay(t, ctx, db, destination)[0].Canceled)
		})
	}
	require.NoError(t, CancelHappening(facade.NewContextWithUserID(ctx, pricesTestUserID), request))
	require.ErrorIs(t, RevokeHappeningCancellation(user, request), outage)
	require.True(t, readMoveDay(t, ctx, db, destination)[0].Canceled)
}

func TestMoveSnapshotRejectsInvalidClockAndZone(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(*dbo4calendarius.HappeningSlot, *dbo4calendarius.HappeningSlot)
		want string
	}{
		"base zone":   {func(base, _ *dbo4calendarius.HappeningSlot) { base.TimeZone = "Mars/Olympus" }, "not an IANA"},
		"move zone":   {func(_, move *dbo4calendarius.HappeningSlot) { move.TimeZone = "Mars/Olympus" }, "not an IANA"},
		"start clock": {func(_, move *dbo4calendarius.HappeningSlot) { move.Start.Time = "bad" }, "valid moved start"},
		"end clock":   {func(_, move *dbo4calendarius.HappeningSlot) { move.End.Time = "bad" }, "place the moved end"},
		"next day stored under the wrong key": {
			func(_, move *dbo4calendarius.HappeningSlot) { move.Start.Time = "25:00"; move.End.Time = "26:00" }, "cannot be represented",
		},
	} {
		t.Run(name, func(t *testing.T) {
			base := &dbo4calendarius.HappeningSlot{}
			move := &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2027-02-03", Time: "12:00"},
					End:   dbo4calendarius.DateTime{Time: "13:00"},
				},
			}}
			tc.set(base, move)
			err := syncMovedOccurrence(context.Background(), nil, pricesTestSpaceID, "h", "s", "2027-01-03", "",
				base, &dbo4calendarius.SlotAdjustment{Adjustment: move}, time.UTC, true)
			require.ErrorContains(t, err, tc.want)
		})
	}
	err := normalizeOccurrenceTiming(nil, nil, time.UTC, true)
	require.ErrorContains(t, err, "selected slot is unavailable")
}

func TestLegacyCopiedDateRemainsOrdinaryThroughEditingAndCancellation(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const copiedDate = "2027-02-03"
	day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	day.Data.HappeningIDs = append(day.Data.HappeningIDs, id)
	adjusted := slotAdjustmentForWrite(day.Data, id, target.SlotID)
	adjusted.Adjustment = &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: copiedDate, Time: "09:00"}},
		Repeats: dbo4calendarius.RepeatPeriodOnce,
	}}
	saveTimingRecord(t, ctx, db, day.Record)

	// Neither cancellation path nor a time edit needs the copied date key.
	noCopiedDate := financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return failMoveWriteTx{ReadwriteTransaction: tx, date: copiedDate, err: errors.New("unexpected copied-date read"), failRead: true}
	}}
	failingCtx := facade.WithSneatDB(ctx, noCopiedDate)
	user := facade.NewContextWithUserID(failingCtx, pricesTestUserID)
	request := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date, SlotID: target.SlotID,
	}
	view := loadTimingView(t, failingCtx, target)
	require.Empty(t, view.Reason)
	require.Equal(t, target.Date, view.Schedule.StartDate)
	require.Equal(t, "09:00", view.Schedule.StartTime)
	require.Equal(t, copiedDate, view.Adjustment.StartDate)
	require.True(t, view.CanRestore)
	require.NoError(t, CancelHappening(user, request))
	require.NotEmpty(t, loadTimingView(t, failingCtx, target).Reason)
	require.NoError(t, RevokeHappeningCancellation(user, request))
	require.NoError(t, rsFacade(noCopiedDate).CancelOccurrence(ctx, pricesTestUserID, target.SpaceID, id,
		target.SlotID, target.Date, "test cancel", "legacy-cancel"))
	require.NoError(t, RevokeHappeningCancellation(user, request))

	view = loadTimingView(t, failingCtx, target)
	require.Equal(t, copiedDate, view.Adjustment.StartDate)
	require.NoError(t, SaveSlotTiming(failingCtx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Restore: true,
	}))
	require.Equal(t, "12:00", loadTimingView(t, failingCtx, target).Schedule.StartTime)

	// Simulate the old editor again, then keep the selected occurrence's day
	// when changing the clock with no Space timezone configured.
	saveTimingRecord(t, ctx, db, day.Record)
	view = loadTimingView(t, failingCtx, target)
	view.Schedule.StartTime, view.Schedule.EndTime = "10:00", "11:00"
	require.NoError(t, SaveSlotTiming(failingCtx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule,
	}))
	require.Equal(t, "10:00", loadTimingView(t, failingCtx, target).Schedule.StartTime)
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, copiedDate).Record), record.ErrRecordNotFound)
}

func TestSlotTimingNormalizesSpringGapAndKeepsLocalEnd(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-03-21"
	const destination = "2027-03-28"
	schedule := HappeningEditSchedule{
		StartDate: destination, StartTime: "01:30", EndDate: destination, EndTime: "03:00",
	}
	view := loadTimingView(t, ctx, target)
	gap := schedule
	gap.EndTime = "02:30"
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &gap}), "clock change")
	require.Equal(t, view, loadTimingView(t, ctx, target))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &schedule,
	}))
	view = loadTimingView(t, ctx, target)
	require.Equal(t, "02:30", view.Schedule.StartTime)
	require.Equal(t, "03:00", view.Schedule.EndTime)
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule,
	}))
	row := readMoveDay(t, ctx, db, destination)[0]
	start, end, alternate, ok := row.Times()
	require.True(t, ok)
	require.True(t, alternate.IsZero())
	require.Equal(t, 30*time.Minute, end.Sub(start))
}

func TestMoveCapacityOnOriginalDayRollsBackDestination(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-05-04"
	source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	fillMoveTestDay(source.Data)
	saveTimingRecord(t, ctx, db, source.Record)
	newStart, err := time.Parse(editScheduleDateTime, destination+"T12:00")
	require.NoError(t, err)
	require.ErrorContains(t, rsFacade(db).RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID,
		target.Date, newStart, "too-full"), "calendar day is full")
	require.ErrorContains(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date,
		Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: destination, Time: "12:00"},
					End:   dbo4calendarius.DateTime{Time: "13:00"},
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		}},
	}), "calendar day is full")
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
}

func TestAgendaFiltersCandidateOutsidePartialLocalDate(t *testing.T) {
	ctx, db, _ := seedHappeningEdit(t, true)
	const date = "2027-02-07"
	a, err := newAgenda(dto4calendarius.AgendaRequest{From: date, To: date, TimeZone: "Pacific/Kiritimati"}, "UTC")
	require.NoError(t, err)
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return a.readRecurring(ctx, tx, pricesTestSpaceID)
	}))
	require.Empty(t, a.items) // Sunday 12:00 UTC is Monday in the display zone.
}

func TestSlotTimingMoveUsesCallerZoneOnlyWithoutSpaceZone(t *testing.T) {
	const destination = "2027-02-03"
	for _, tc := range []struct{ space, caller, want string }{
		{"", "Europe/Dublin", "Europe/Dublin"},
		{"America/New_York", "Europe/Dublin", "America/New_York"},
		{"", "Not/AZone", ""},
		{"", "Local", ""},
	} {
		t.Run(tc.space+"_"+tc.caller, func(t *testing.T) {
			ctx, db, id := seedHappeningEdit(t, true)
			if tc.space != "" {
				setTimingSpaceZone(t, ctx, db, tc.space)
			}
			target := slotTimingTarget(id)
			target.Date = "2027-01-03"
			original := loadTimingView(t, ctx, target)
			schedule := HappeningEditSchedule{StartDate: destination, StartTime: "12:00", EndDate: destination, EndTime: "13:00"}
			change := SlotTimingChange{SlotTimingTarget: target, Revision: original.Revision, Schedule: &schedule, TimeZone: tc.caller}
			if tc.want == "" {
				require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrSlotMoveTimeZoneRequired)
				return
			}
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
			rows := readMoveDay(t, ctx, db, destination)
			require.Len(t, rows, 1)
			require.Equal(t, tc.want, rows[0].TimeZone)

			// The moved occurrence stays editable, can move again and can
			// return to its original date and time.
			moved := loadTimingView(t, ctx, target)
			require.Empty(t, moved.Reason)
			require.Equal(t, schedule, moved.Schedule)
			again := HappeningEditSchedule{StartDate: "2027-02-04", StartTime: "12:00", EndDate: "2027-02-04", EndTime: "13:00"}
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
				SlotTimingTarget: target, Revision: moved.Revision, Schedule: &again, TimeZone: tc.caller,
			}))
			requireNoMoveDay(t, ctx, db, destination)
			require.Len(t, readMoveDay(t, ctx, db, "2027-02-04"), 1)
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
				SlotTimingTarget: target, Revision: loadTimingView(t, ctx, target).Revision, Restore: true,
			}))
			requireNoMoveDay(t, ctx, db, "2027-02-04")
			require.Equal(t, original.Schedule, loadTimingView(t, ctx, target).Schedule)
		})
	}
}

func requireNoMoveDay(t *testing.T, ctx context.Context, db dal.DB, date string) {
	t.Helper()
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date).Record), record.ErrRecordNotFound)
}

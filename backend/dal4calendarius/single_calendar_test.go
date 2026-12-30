package dal4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
)

const calendarTestSpace = "calendarTest"
const calendarTestDate = "2027-03-28"
const calendarTestEvent = "e-one"

func newSingleTestProjection(title string) dbo4calendarius.SingleCalendarProjection {
	return dbo4calendarius.SingleCalendarProjection{Days: map[string]*dbo4calendarius.SingleCalendarBrief{
		calendarTestDate: {Type: dbo4calendarius.HappeningTypeSingle, Status: dbo4calendarius.HappeningStatusActive, Title: title,
			Slots: map[string]*dbo4calendarius.SingleCalendarSlot{"slot": {Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: calendarTestDate}}, Repeats: dbo4calendarius.RepeatPeriodOnce}}},
	}}
}

func writeTestProjection(t *testing.T, db dal.DB, eventID string, before, after dbo4calendarius.SingleCalendarProjection) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return WriteSingleCalendarChange(ctx, tx, nil, calendarTestSpace, eventID, before, after)
	}))
}

func TestSingleCalendarPlanPreservesExistingFields(t *testing.T) {
	db := sneatcoretesting.NewMemoryDB()
	ctx := context.Background()
	key := dbo4calendarius.NewCalendarDayKey(calendarTestSpace, calendarTestDate)
	first := newSingleTestProjection("first")
	second := newSingleTestProjection("second")
	var empty dbo4calendarius.SingleCalendarProjection

	writeTestProjection(t, db, calendarTestEvent, empty, first)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, key, []update.Update{update.ByFieldName("unrelated", "retain")})
	}))
	writeTestProjection(t, db, "other", empty, first)
	writeTestProjection(t, db, calendarTestEvent, first, second)
	writeTestProjection(t, db, calendarTestEvent, empty, second)
	writeTestProjection(t, db, calendarTestEvent, second, empty)
	writeTestProjection(t, db, calendarTestEvent, second, empty)

	read := record.NewRecordWithData(key, new(map[string]any))
	require.NoError(t, db.Get(ctx, read))
	require.Equal(t, "retain", (*read.Data().(*map[string]any))["unrelated"])
	day := dbo4calendarius.NewCalendarDayEntry(calendarTestSpace, calendarTestDate)
	require.NoError(t, db.Get(ctx, day.Record))
	require.Equal(t, first.Days[calendarTestDate], day.Data.Singles["other"])
	require.NotContains(t, day.Data.Singles, calendarTestEvent)
}

func TestSingleCalendarPlanChangesReferencesAndStagesModuleWrite(t *testing.T) {
	db := sneatcoretesting.NewMemoryDB()
	ctx := context.Background()
	space := NewCalendariusSpaceEntry(calendarTestSpace)
	var empty dbo4calendarius.SingleCalendarProjection
	undated := dbo4calendarius.SingleCalendarProjection{Ref: &dbo4calendarius.SingleCalendarRef{}}
	long := dbo4calendarius.SingleCalendarProjection{Ref: &dbo4calendarius.SingleCalendarRef{DateMin: new(calendarTestDate), DateMax: new("2027-05-01")}}
	short := newSingleTestProjection("short")

	writeTestProjection(t, db, calendarTestEvent, empty, undated)
	writeTestProjection(t, db, calendarTestEvent, empty, undated)
	writeTestProjection(t, db, "other", empty, long)
	writeTestProjection(t, db, calendarTestEvent, undated, short)
	writeTestProjection(t, db, calendarTestEvent, undated, short)
	writeTestProjection(t, db, calendarTestEvent, short, long)
	require.NoError(t, db.Get(ctx, space.Record))
	require.Len(t, space.Data.SingleRefs, 2)
	require.Equal(t, *long.Ref, space.Data.SingleRefs[calendarTestEvent])

	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		params := &CalendariusSpaceWorkerParams{SpaceModuleEntry: NewCalendariusSpaceEntry(calendarTestSpace)}
		require.NoError(t, tx.Get(ctx, params.SpaceModuleEntry.Record))
		params.SpaceModuleEntry.Data.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
			"existing": {HappeningBase: dbo4calendarius.HappeningBase{Type: dbo4calendarius.HappeningTypeRecurring, Title: "Existing recurring schedule"}},
		}

		require.NoError(t, WriteSingleCalendarChange(ctx, tx, params, calendarTestSpace, calendarTestEvent, long, undated))
		require.Len(t, params.SpaceModuleUpdates, 1)
		require.True(t, params.SpaceModuleEntry.Record.HasChanged())
		require.Equal(t, *undated.Ref, params.SpaceModuleEntry.Data.SingleRefs[calendarTestEvent])
		return tx.Update(ctx, params.SpaceModuleEntry.Key, params.SpaceModuleUpdates)
	}))
	require.NoError(t, db.Get(ctx, space.Record))
	require.Equal(t, *undated.Ref, space.Data.SingleRefs[calendarTestEvent])
	require.Equal(t, *long.Ref, space.Data.SingleRefs["other"])
	day := dbo4calendarius.NewCalendarDayEntry(calendarTestSpace, calendarTestDate)
	require.NoError(t, db.Get(ctx, day.Record))
	require.Empty(t, day.Data.Singles)
}

type failCalendarTx struct {
	dal.ReadwriteTransaction
	multiErr, getErr, insertErr, updateErr error
	daysOnly                               bool
}

func (tx failCalendarTx) GetMulti(ctx context.Context, read []record.Record) error {
	if tx.multiErr != nil && (!tx.daysOnly || read[0].Key().Collection() == dbo4calendarius.DaysCollection) {
		return tx.multiErr
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, read)
}

func (tx failCalendarTx) Get(ctx context.Context, r record.Record) error {
	if tx.getErr != nil {
		return tx.getErr
	}
	return tx.ReadwriteTransaction.Get(ctx, r)
}

func (tx failCalendarTx) Insert(ctx context.Context, r record.Record, opts ...dal.InsertOption) error {
	if tx.insertErr != nil {
		return tx.insertErr
	}
	return tx.ReadwriteTransaction.Insert(ctx, r, opts...)
}

func (tx failCalendarTx) Update(ctx context.Context, key *record.Key, updates []update.Update, pre ...dal.Precondition) error {
	if tx.updateErr != nil {
		return tx.updateErr
	}
	return tx.ReadwriteTransaction.Update(ctx, key, updates, pre...)
}

func TestSingleCalendarPlanSurfacesReadAndWriteErrors(t *testing.T) {
	db := sneatcoretesting.NewMemoryDB()
	ctx := context.Background()
	fault := errors.New("storage unavailable")
	var empty dbo4calendarius.SingleCalendarProjection
	short := newSingleTestProjection("short")
	undated := dbo4calendarius.SingleCalendarProjection{Ref: &dbo4calendarius.SingleCalendarRef{}}
	for _, tt := range []struct {
		stub       failCalendarTx
		projection dbo4calendarius.SingleCalendarProjection
		message    string
	}{
		{failCalendarTx{multiErr: fault}, short, "load one-off calendar days"},
		{failCalendarTx{getErr: fault}, undated, "load Calendarius Space"},
		{failCalendarTx{insertErr: fault}, short, "save one-off calendar day"},
		{failCalendarTx{insertErr: fault}, undated, "save Calendarius Space"},
	} {
		err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			stub := tt.stub
			stub.ReadwriteTransaction = tx
			return WriteSingleCalendarChange(ctx, stub, nil, calendarTestSpace, calendarTestEvent, empty, tt.projection)
		})
		require.ErrorIs(t, err, fault)
		require.ErrorContains(t, err, tt.message)
	}
	writeTestProjection(t, db, calendarTestEvent, empty, short)
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return WriteSingleCalendarChange(ctx, failCalendarTx{ReadwriteTransaction: tx, updateErr: fault}, nil,
			calendarTestSpace, calendarTestEvent, short, empty)
	})
	require.ErrorIs(t, err, fault)
}

func TestSingleCalendarPlanCapacityStopsGrowingDocuments(t *testing.T) {
	db := sneatcoretesting.NewMemoryDB()
	ctx := context.Background()
	var empty dbo4calendarius.SingleCalendarProjection
	overlong := strings.Repeat("x", 512<<10)
	large := newSingleTestProjection(overlong)
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return WriteSingleCalendarChange(ctx, tx, nil, calendarTestSpace, calendarTestEvent, empty, large)
	})
	require.ErrorContains(t, err, "calendar day is full")
	oversizeID := strings.Repeat("x", 65536)
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		next := dbo4calendarius.SingleCalendarProjection{Ref: &dbo4calendarius.SingleCalendarRef{
			DateMin: new(overlong), DateMax: new(overlong),
		}}
		return WriteSingleCalendarChange(ctx, tx, nil, calendarTestSpace, oversizeID, empty, next)
	})
	require.ErrorContains(t, err, "calendar's unscheduled and long events list is full")

	budget := calendarRecordMeasure{}
	require.True(t, (calendarRecordMeasure{indexes: 25_000}).growsPastLimit(budget))
	require.True(t, (calendarRecordMeasure{indexBytes: 7 << 20}).growsPastLimit(budget))
	require.False(t, (calendarRecordMeasure{indexBytes: 7 << 20}).growsPastLimit(calendarRecordMeasure{indexBytes: 8 << 20}))
	key := NewCalendariusSpaceKey(calendarTestSpace)
	require.True(t, measureCalendarRecord(key, make(chan string)).growsPastLimit(budget))
	require.True(t, measureCalendarRecord(key, "not a record").growsPastLimit(budget))
	require.False(t, measureCalendarRecord(key, map[string]any{"array": []string{"test"}}).growsPastLimit(budget))
}

func TestWorkerPropagatesSingleCalendarReadFailure(t *testing.T) {
	db := sneatcoretesting.NewMemoryDB()
	const user = "calendarUser"
	seedTestSpace(t, db, calendarTestSpace, user)
	seedHappening(t, db, calendarTestSpace, user, calendarTestEvent, dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningTypeSingle)
	ctx := facade.NewContextWithUserID(context.Background(), user)
	fault := errors.New("day read lost")
	err := db.RunReadwriteTransaction(ctx, func(_ context.Context, tx dal.ReadwriteTransaction) error {
		return RunHappeningSpaceWorkerTx(ctx, failCalendarTx{ReadwriteTransaction: tx, multiErr: fault, daysOnly: true}, dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: calendarTestSpace}, HappeningID: calendarTestEvent, HappeningType: dbo4calendarius.HappeningTypeSingle,
		}, func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
			params.Happening.Data.Title = "A new title"
			params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", params.Happening.Data.Title))
			return nil
		})
	})
	require.ErrorIs(t, err, fault)
	require.ErrorContains(t, err, "load one-off calendar days")
}

func TestSingleCalendarGuardMeasuresUnrelatedStoredFields(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewMemoryDB()
	key := dbo4calendarius.NewCalendarDayKey(calendarTestSpace, calendarTestDate)
	seed := func(key *record.Key, fields map[string]any) {
		t.Helper()
		require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Set(ctx, record.NewRecordWithData(key, &fields))
		}))
	}
	var empty dbo4calendarius.SingleCalendarProjection
	after := newSingleTestProjection("compact")
	seed(key, map[string]any{"unrelated": strings.Repeat("x", 512<<10)})
	change := func(next dbo4calendarius.SingleCalendarProjection) error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return WriteSingleCalendarChange(ctx, tx, nil, calendarTestSpace, calendarTestEvent, empty, next)
		})
	}
	require.ErrorContains(t, change(after), "calendar day is full")
	seed(key, map[string]any{"singles": []string{"unexpected format"}})
	require.ErrorContains(t, change(after), "expected a map")
	spaceKey := NewCalendariusSpaceKey(calendarTestSpace)
	seed(spaceKey, map[string]any{"unrelated": strings.Repeat("x", 512<<10)})
	require.ErrorContains(t, change(dbo4calendarius.SingleCalendarProjection{Ref: &dbo4calendarius.SingleCalendarRef{}}), "events list is full")
	fault := errors.New("full space snapshot unavailable")
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		params := &CalendariusSpaceWorkerParams{SpaceModuleEntry: NewCalendariusSpaceEntry(calendarTestSpace)}
		require.NoError(t, tx.Get(ctx, params.SpaceModuleEntry.Record))
		return WriteSingleCalendarChange(ctx, failCalendarTx{ReadwriteTransaction: tx, getErr: fault},
			params, calendarTestSpace, calendarTestEvent, empty, dbo4calendarius.SingleCalendarProjection{Ref: &dbo4calendarius.SingleCalendarRef{}})
	})
	require.ErrorIs(t, err, fault)
}

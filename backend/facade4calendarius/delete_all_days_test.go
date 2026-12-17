package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedCalendarDay(t *testing.T, db dal.DB, spaceID coretypes.SpaceID, date string) {
	t.Helper()
	err := db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		day := &dbo4calendarius.CalendarDayDbo{HappeningIDs: []string{"h1"}}
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewCalendarDayKey(spaceID, date), day))
	})
	require.NoError(t, err)
}

func seedForeignDay(t *testing.T, db dal.DB, spaceID coretypes.SpaceID, date string) {
	t.Helper()
	err := db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		key := dbo4spaceus.NewSpaceModuleItemKey(spaceID, "other_ext", dbo4calendarius.DaysCollection, date)
		return tx.Set(ctx, dalrecord.NewRecordWithData(key, &map[string]any{"keep": true}))
	})
	require.NoError(t, err)
}

func TestDeleteAllCalendarDays_DryRunAndApplyAndIdempotent(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()

	seedCalendarDay(t, db, "space_a", "2026-12-10")
	seedCalendarDay(t, db, "space_a", "2026-12-11")
	seedCalendarDay(t, db, "space_b", "2026-12-12")
	seedForeignDay(t, db, "space_a", "2026-12-10")

	// Dry run counts everything and deletes nothing.
	dry, err := DeleteAllCalendarDays(ctx, db, DeleteAllCalendarDaysOptions{})
	require.NoError(t, err)
	assert.Equal(t, 4, dry.Scanned)
	assert.Equal(t, 3, dry.Matched)
	assert.Equal(t, 0, dry.Deleted)
	assert.Equal(t, 1, dry.SkippedOtherCollections)
	assert.Equal(t, map[string]int{"space_a": 2, "space_b": 1}, dry.BySpace)
	assert.Empty(t, dry.FailedBatches)

	// Apply with small batch size deletes only Calendarius day records.
	applied, err := DeleteAllCalendarDays(ctx, db, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 2})
	require.NoError(t, err)
	assert.Equal(t, 4, applied.Scanned)
	assert.Equal(t, 3, applied.Matched)
	assert.Equal(t, 3, applied.Deleted)
	assert.Equal(t, 1, applied.SkippedOtherCollections)
	assert.Equal(t, map[string]int{"space_a": 2, "space_b": 1}, applied.BySpace)
	assert.Empty(t, applied.FailedBatches)

	// Foreign extension "days" document must survive untouched.
	foreignRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleItemKey("space_a", "other_ext", dbo4calendarius.DaysCollection, "2026-12-10"),
		new(map[string]any),
	)
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return tx.Get(ctx, foreignRec)
	}))
	assert.True(t, foreignRec.Exists())

	// Re-running Apply is idempotent (0 matched, 0 deleted).
	again, err := DeleteAllCalendarDays(ctx, db, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 999})
	require.NoError(t, err)
	assert.Equal(t, 1, again.Scanned)
	assert.Equal(t, 0, again.Matched)
	assert.Equal(t, 0, again.Deleted)
	assert.Equal(t, 1, again.SkippedOtherCollections)
}

func TestDeleteAllCalendarDays_ErrorsAndCancellation(t *testing.T) {
	ctx := context.Background()
	_, err := DeleteAllCalendarDays(ctx, nil, DeleteAllCalendarDaysOptions{})
	require.Error(t, err)

	db := sneatcoretesting.NewInMemoryTestDB()
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = DeleteAllCalendarDays(canceledCtx, db, DeleteAllCalendarDaysOptions{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = DeleteAllCalendarDays(ctx, failingQueryDB{DB: db, err: errors.New("boom")}, DeleteAllCalendarDaysOptions{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

type failingDeleteBatchDB struct {
	dal.DB
	failOnCall int
	calls      int
	err        error
}

func (f *failingDeleteBatchDB) RunReadwriteTransaction(ctx context.Context, fn dal.RWTxWorker, options ...dal.TransactionOption) error {
	f.calls++
	if f.calls == f.failOnCall {
		return f.err
	}
	return f.DB.RunReadwriteTransaction(ctx, fn, options...)
}

func TestDeleteAllCalendarDays_FailedBatchContinuesAndReports(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	seedCalendarDay(t, db, "space_a", "2026-12-10")
	seedCalendarDay(t, db, "space_b", "2026-12-11")

	wrapped := &failingDeleteBatchDB{DB: db, failOnCall: 1, err: errors.New("transient tx fail")}
	res, err := DeleteAllCalendarDays(ctx, wrapped, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 1})
	require.NoError(t, err)
	assert.Equal(t, 2, res.Matched)
	assert.Equal(t, 1, res.Deleted)
	require.Len(t, res.FailedBatches, 1)
	assert.Contains(t, res.FailedBatches[0], "space_a/2026-12-10")
	assert.Contains(t, res.FailedBatches[0], "transient tx fail")
}

func TestCalendariusDayLocation(t *testing.T) {
	_, _, ok := calendariusDayLocation(nil)
	assert.False(t, ok)

	s, d, ok := calendariusDayLocation(dbo4calendarius.NewCalendarDayKey("sp1", "2026-12-21"))
	assert.True(t, ok)
	assert.Equal(t, "sp1", s)
	assert.Equal(t, "2026-12-21", d)

	s, d, ok = calendariusDayLocation(dalrecord.NewKeyWithID("days", "spaces/sp2/ext/calendarius/days/2026-12-22"))
	assert.True(t, ok)
	assert.Equal(t, "sp2", s)
	assert.Equal(t, "2026-12-22", d)

	_, _, ok = calendariusDayLocation(dalrecord.NewKeyWithID("days", "spaces/sp2/ext/other/days/2026-12-22"))
	assert.False(t, ok)
}

type deleteAllDaysFailTx struct {
	dal.ReadwriteTransaction
	err error
}

func (f deleteAllDaysFailTx) Delete(context.Context, *dalrecord.Key) error {
	return f.err
}

type failingDeleteTxDB struct {
	dal.DB
	err          error
	cancelOnCall int
	cancel       context.CancelFunc
	calls        int
}

func (f *failingDeleteTxDB) RunReadwriteTransaction(ctx context.Context, fn dal.RWTxWorker, options ...dal.TransactionOption) error {
	f.calls++
	if f.cancel != nil && f.calls == f.cancelOnCall {
		f.cancel()
		return f.err
	}
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if f.err != nil {
			return fn(ctx, deleteAllDaysFailTx{ReadwriteTransaction: tx, err: f.err})
		}
		return fn(ctx, tx)
	}, options...)
}

func TestDeleteAllCalendarDays_TxDeleteErrorAndMidLoopCancel(t *testing.T) {
	baseCtx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	seedCalendarDay(t, db, "space_a", "2026-12-10")
	seedCalendarDay(t, db, "space_a", "2026-12-11")

	// tx.Delete error inside transaction is recorded in FailedBatches.
	res, err := DeleteAllCalendarDays(baseCtx, &failingDeleteTxDB{DB: db, err: errors.New("delete denied")}, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 1})
	require.NoError(t, err)
	assert.Equal(t, 0, res.Deleted)
	assert.Len(t, res.FailedBatches, 2)

	// Context cancelled during a batch returns context.Canceled immediately.
	ctx1, cancel1 := context.WithCancel(baseCtx)
	_, err = DeleteAllCalendarDays(ctx1, &failingDeleteTxDB{DB: db, err: errors.New("aborted"), cancelOnCall: 1, cancel: cancel1}, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 1})
	require.ErrorIs(t, err, context.Canceled)

	// Context cancelled after batch 1 succeeds stops before batch 2.
	ctx2, cancel2 := context.WithCancel(baseCtx)
	var calls int
	afterFirstDB := &callbackRWDB{DB: db, after: func() {
		calls++
		if calls == 1 {
			cancel2()
		}
	}}
	res, err = DeleteAllCalendarDays(ctx2, afterFirstDB, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 1})
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, res.Deleted)
}

type callbackRWDB struct {
	dal.DB
	after func()
}

func (c *callbackRWDB) RunReadwriteTransaction(ctx context.Context, fn dal.RWTxWorker, options ...dal.TransactionOption) error {
	err := c.DB.RunReadwriteTransaction(ctx, fn, options...)
	if c.after != nil {
		c.after()
	}
	return err
}

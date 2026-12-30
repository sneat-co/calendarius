package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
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
	require.Error(t, err)
	assert.Contains(t, err.Error(), "1 batch(es) failed")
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

	// Flat slash-containing IDs must be rejected (Key.String escapes '/').
	_, _, ok = calendariusDayLocation(dalrecord.NewKeyWithID("days", "spaces/sp2/ext/calendarius/days/2026-12-22"))
	assert.False(t, ok)

	// Parent with slash or escaped char (e.g. '.') must be rejected so PathFromKey matches exactly.
	parentWithSlash := dalrecord.NewKeyWithParentAndID(
		dalrecord.NewKeyWithParentAndID(dalrecord.NewKeyWithID("spaces", "sp/bad"), "ext", "calendarius"),
		"days", "2026-12-22",
	)
	_, _, ok = calendariusDayLocation(parentWithSlash)
	assert.False(t, ok)

	escapedDay := dalrecord.NewKeyWithParentAndID(
		dalrecord.NewKeyWithParentAndID(dalrecord.NewKeyWithID("spaces", "sp1"), "ext", "calendarius"),
		"days", "2026.12.22",
	)
	_, _, ok = calendariusDayLocation(escapedDay)
	assert.False(t, ok)

	percentDay := dalrecord.NewKeyWithParentAndID(
		dalrecord.NewKeyWithParentAndID(dalrecord.NewKeyWithID("spaces", "sp1"), "ext", "calendarius"),
		"days", "2026%12",
	)
	_, _, ok = calendariusDayLocation(percentDay)
	assert.False(t, ok)

	_, _, ok = calendariusDayLocation(dbo4spaceus.NewSpaceModuleItemKey("sp2", "other", "days", "2026-12-22"))
	assert.False(t, ok)
}

type cancelOnCloseReader struct {
	dal.RecordsReader
	cancel context.CancelFunc
}

func (r cancelOnCloseReader) Close() error {
	err := r.RecordsReader.Close()
	r.cancel()
	return err
}

type cancelAfterQueryDB struct {
	dal.DB
	cancel context.CancelFunc
}

func (c *cancelAfterQueryDB) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	r, err := c.DB.ExecuteQueryToRecordsReader(ctx, query)
	if err != nil {
		return nil, err
	}
	return cancelOnCloseReader{RecordsReader: r, cancel: c.cancel}, nil
}

func TestDeleteAllCalendarDays_CanceledAfterScan(t *testing.T) {
	db := sneatcoretesting.NewInMemoryTestDB()
	seedCalendarDay(t, db, "space_a", "2026-12-10")

	// Cancelled after scan with records present stops inside counting loop.
	ctx1, cancel1 := context.WithCancel(context.Background())
	_, err := DeleteAllCalendarDays(ctx1, &cancelAfterQueryDB{DB: db, cancel: cancel1}, DeleteAllCalendarDaysOptions{})
	require.ErrorIs(t, err, context.Canceled)

	// Cancelled after scan with 0 records stops on post-loop check.
	emptyDB := sneatcoretesting.NewInMemoryTestDB()
	ctx2, cancel2 := context.WithCancel(context.Background())
	_, err = DeleteAllCalendarDays(ctx2, &cancelAfterQueryDB{DB: emptyDB, cancel: cancel2}, DeleteAllCalendarDaysOptions{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestDeleteAllCalendarDays_BatchCapAt400(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	for i := range 405 {
		dayID := fmt.Sprintf("2026-01-%03d", i)
		seedCalendarDay(t, db, "space_cap", dayID)
	}
	var batchSizes []int
	countingDB := &countingDeleteDB{DB: db, onBatch: func(n int) { batchSizes = append(batchSizes, n) }}
	res, err := DeleteAllCalendarDays(ctx, countingDB, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 999})
	require.NoError(t, err)
	assert.Equal(t, 405, res.Matched)
	assert.Equal(t, 405, res.Deleted)
	assert.Equal(t, []int{400, 5}, batchSizes)
}

type countingDeleteTx struct {
	dal.ReadwriteTransaction
	count *int
}

func (c countingDeleteTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	*c.count++
	return c.ReadwriteTransaction.Delete(ctx, key)
}

type countingDeleteDB struct {
	dal.DB
	onBatch func(int)
}

func (c *countingDeleteDB) RunReadwriteTransaction(ctx context.Context, fn dal.RWTxWorker, options ...dal.TransactionOption) error {
	var n int
	err := c.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return fn(ctx, countingDeleteTx{ReadwriteTransaction: tx, count: &n})
	}, options...)
	if c.onBatch != nil {
		c.onBatch(n)
	}
	return err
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

	// tx.Delete error inside transaction is recorded in FailedBatches and returns an aggregate error.
	res, err := DeleteAllCalendarDays(baseCtx, &failingDeleteTxDB{DB: db, err: errors.New("delete denied")}, DeleteAllCalendarDaysOptions{Apply: true, BatchSize: 1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "2 batch(es) failed")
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

type beforeCalendarCleanupDB struct {
	dal.DB
	before  func(context.Context, dal.ReadwriteTransaction) error
	readErr error
}

func (v beforeCalendarCleanupDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, opts ...dal.TransactionOption) error {
	if v.before != nil {
		if err := v.DB.RunReadwriteTransaction(ctx, v.before); err != nil {
			return err
		}
	}
	return v.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, cleanupDayReadTx{ReadwriteTransaction: tx, err: v.readErr})
	}, opts...)
}

type cleanupDayReadTx struct {
	dal.ReadwriteTransaction
	err error
}

func (v cleanupDayReadTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if v.err != nil {
		return v.err
	}
	return v.ReadwriteTransaction.GetMulti(ctx, records)
}

func TestDeleteCalendarDaysProtectsSinglesFromRetirement(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	const space = "protection"
	ensureSingle := func(ctx context.Context, tx dal.ReadwriteTransaction, key *dalrecord.Key) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(key, &map[string]any{"singles": map[string]any{"e": map[string]any{"title": "keep"}}}))
	}
	first := dbo4calendarius.NewCalendarDayKey(space, "2027-03-27")
	second := dbo4calendarius.NewCalendarDayKey(space, "2027-03-28")
	third := dbo4calendarius.NewCalendarDayKey(space, "2027-03-29")
	seedCalendarDay(t, db, space, "2027-03-28")
	seedCalendarDay(t, db, space, "2027-03-29")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return ensureSingle(ctx, tx, first)
	}))
	dry, err := DeleteAllCalendarDays(ctx, db, DeleteAllCalendarDaysOptions{})
	require.NoError(t, err)
	require.Equal(t, 1, dry.Protected)
	require.Zero(t, dry.Deleted)
	before := beforeCalendarCleanupDB{DB: db, before: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := ensureSingle(ctx, tx, second); err != nil {
			return err
		}
		return tx.Delete(ctx, third)
	}}
	actual, err := DeleteAllCalendarDays(ctx, before, DeleteAllCalendarDaysOptions{Apply: true})
	require.NoError(t, err)
	require.Equal(t, 2, actual.Protected)
	require.Zero(t, actual.Deleted)
	for _, key := range []*dalrecord.Key{first, second} {
		require.NoError(t, db.Get(ctx, dalrecord.NewRecordWithData(key, new(map[string]any))))
	}
	seedCalendarDay(t, db, space, "2027-03-30")
	_, err = DeleteAllCalendarDays(ctx, beforeCalendarCleanupDB{DB: db, readErr: errors.New("reread lost")}, DeleteAllCalendarDaysOptions{Apply: true})
	require.ErrorContains(t, err, "reread lost")
}

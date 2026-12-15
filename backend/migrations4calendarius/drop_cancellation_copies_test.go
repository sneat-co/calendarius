package migrations4calendarius

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testSpace = coretypes.SpaceID(facade4calendariustest.RecurringScheduleConformanceSpaceID)
	testUser  = facade4calendariustest.RecurringScheduleConformanceUserID
	testDate  = "2026-10-22" // a Thursday: the conformance series is Thursdays 18:00
)

// fixture is a memory database with the conformance Space and its
// happenings.
type fixture struct {
	t  *testing.T
	db dal.DB
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := sneatcoretesting.NewMemoryDB()
	now := time.Unix(1, 0).UTC()
	space := dbo4spaceus.NewSpaceEntry(testSpace)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Cleanup"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = "seed"
	space.Data.UserIDs = []string{testUser}
	space.Data.IncreaseVersion(now, "seed")
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}))
	return fixture{t: t, db: db}
}

func (x fixture) createHappening(requestID string) string {
	x.t.Helper()
	created, err := facade4calendarius.NewRecurringScheduleFacade(x.db).CreateRecurringHappening(
		context.Background(), testUser, string(testSpace), facade4calendariustest.ConformanceRecurringRequest(requestID))
	require.NoError(x.t, err)
	return created.HappeningID
}

func (x fixture) happening(id string) dbo4calendarius.HappeningEntry {
	x.t.Helper()
	happening := dbo4calendarius.NewHappeningEntry(testSpace, id)
	require.NoError(x.t, x.db.Get(context.Background(), happening.Record))
	return happening
}

// seriesCopy is the stored copy an earlier release's cancel wrote: the
// happening's current slot "0" with the date swapped in.
func (x fixture) seriesCopy(id string) *dbo4calendarius.HappeningSlot {
	copied := *x.happening(id).Data.Slots["0"]
	copied.Start.Date = testDate
	return &copied
}

func (x fixture) save(r dalrecord.Record) {
	x.t.Helper()
	require.NoError(x.t, x.db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, r)
	}))
}

func (x fixture) dayJSON(date string) string {
	x.t.Helper()
	day := dbo4calendarius.NewCalendarDayEntry(testSpace, date)
	err := x.db.Get(context.Background(), day.Record)
	if dalrecord.IsNotFound(err) {
		return ""
	}
	require.NoError(x.t, err)
	raw, err := json.Marshal(day.Data)
	require.NoError(x.t, err)
	return string(raw)
}

func cancellation() *dbo4calendarius.Cancellation {
	return &dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: testUser}}
}

// seed stores, on testDate: happening "copy" with a provable copy next to a
// cancellation and a reservation; "moved" with a copy whose series changed
// since; "plain" with only a cancellation; "gone" (no happening record) with
// a copy; and on the next day a time change without a cancellation. It
// returns the "copy" and "moved" happening IDs.
func (x fixture) seed() (copyID, movedID string) {
	copyID, movedID = x.createHappening("copy"), x.createHappening("moved")
	plainID := x.createHappening("plain")
	movedCopy := x.seriesCopy(movedID)
	moved := x.happening(movedID)
	moved.Data.Slots["0"].Start.Time, moved.Data.Slots["0"].End.Time = "19:00", "20:00"
	x.save(moved.Record)

	reservation := dbo4calendarius.NewSlotReservation(calendariusmodels.SlotReservation{
		StartsAt: time.Date(2026, 10, 22, 17, 0, 0, 0, time.UTC), Minutes: 30,
		Resource:  facade4calendariustest.ConformanceReservationResource,
		Holder:    facade4calendariustest.ConformanceReservationHolder("h"),
		RequestID: "r1",
	})
	day := dbo4calendarius.NewCalendarDayEntry(testSpace, testDate)
	day.Data.HappeningIDs = []string{copyID, movedID, plainID, "gone"}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		copyID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {
			Adjustment: x.seriesCopy(copyID), Cancellation: cancellation(),
			Reservations: []dbo4calendarius.SlotReservation{reservation}, RequestIDs: []string{"c1"},
		}}},
		movedID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Adjustment: movedCopy, Cancellation: cancellation()}}},
		plainID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Cancellation: cancellation()}}},
		"gone":  {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Adjustment: movedCopy, Cancellation: cancellation()}}},
	}
	x.save(day.Record)

	next := dbo4calendarius.NewCalendarDayEntry(testSpace, "2026-10-29")
	timeChange := x.seriesCopy(copyID)
	timeChange.Start.Date, timeChange.Start.Time = "2026-10-29", "18:30"
	next.Data.HappeningIDs = []string{copyID}
	next.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		copyID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Adjustment: timeChange}}},
	}
	x.save(next.Record)
	return copyID, movedID
}

func TestDropCancellationCopies_DryRunThenApplyThenRerun(t *testing.T) {
	ctx := context.Background()
	x := newFixture(t)
	copyID, movedID := x.seed()
	// Another module's "days" record is not a Calendarius day.
	foreign := map[string]any{"title": "not a calendar day"}
	x.save(dalrecord.NewRecordWithData(dbo4spaceus.NewSpaceModuleItemKey(testSpace, "other", dbo4calendarius.DaysCollection, testDate), &foreign))
	before, next := x.dayJSON(testDate), x.dayJSON("2026-10-29")

	dropped := []SlotOccurrence{{SpaceID: string(testSpace), Date: testDate, HappeningID: copyID, SlotID: "0"}}
	ambiguous := []SlotOccurrence{
		{SpaceID: string(testSpace), Date: testDate, HappeningID: "gone", SlotID: "0"},
		{SpaceID: string(testSpace), Date: testDate, HappeningID: movedID, SlotID: "0"},
	}
	if movedID < "gone" {
		ambiguous[0], ambiguous[1] = ambiguous[1], ambiguous[0]
	}

	dry, err := DropCancellationCopies(ctx, x.db, DropCancellationCopiesOptions{})
	require.NoError(t, err)
	assert.Equal(t, DropCancellationCopiesResult{DaysScanned: 2, Candidates: 3, Dropped: dropped, Ambiguous: ambiguous}, dry)
	assert.Equal(t, before, x.dayJSON(testDate), "a dry run writes nothing")

	applied, err := DropCancellationCopies(ctx, x.db, DropCancellationCopiesOptions{Apply: true})
	require.NoError(t, err)
	dry.Applied = true
	assert.Equal(t, dry, applied, "the dry run is the real run's plan")
	day := dbo4calendarius.NewCalendarDayEntry(testSpace, testDate)
	require.NoError(t, x.db.Get(ctx, day.Record))
	_, kept := day.Data.GetAdjustment(copyID, "0")
	assert.Nil(t, kept.Adjustment, "the copy is gone")
	assert.NotNil(t, kept.Cancellation)
	assert.Len(t, kept.Reservations, 1)
	assert.Equal(t, []string{"c1"}, kept.RequestIDs)
	_, moved := day.Data.GetAdjustment(movedID, "0")
	assert.NotNil(t, moved.Adjustment, "an ambiguous copy stays")
	assert.Equal(t, next, x.dayJSON("2026-10-29"), "a time change without a cancellation is untouched")

	again, err := DropCancellationCopies(ctx, x.db, DropCancellationCopiesOptions{Apply: true})
	require.NoError(t, err)
	assert.Equal(t, DropCancellationCopiesResult{Applied: true, DaysScanned: 2, Candidates: 2, Ambiguous: ambiguous}, again, "idempotent")
}

func TestCalendarDayOf(t *testing.T) {
	spaceID, date, ok := calendarDayOf(dbo4calendarius.NewCalendarDayKey(testSpace, testDate))
	assert.True(t, ok)
	assert.Equal(t, testSpace, spaceID)
	assert.Equal(t, testDate, date)
	for name, key := range map[string]*dalrecord.Key{
		"no ID":           dalrecord.NewKeyWithParentAndID(dbo4spaceus.NewSpaceModuleKey(testSpace, "calendarius"), dbo4calendarius.DaysCollection, ""),
		"root collection": dalrecord.NewKeyWithID(dbo4calendarius.DaysCollection, testDate),
		"no space":        dalrecord.NewKeyWithParentAndID(dalrecord.NewKeyWithID("ext", "calendarius"), dbo4calendarius.DaysCollection, testDate),
		"bad space ID":    dalrecord.NewKeyWithParentAndID(dalrecord.NewKeyWithParentAndID(dalrecord.NewKeyWithID("spaces", "bad-space"), "ext", "calendarius"), dbo4calendarius.DaysCollection, testDate),
		"other module":    dbo4spaceus.NewSpaceModuleItemKey(testSpace, "other", dbo4calendarius.DaysCollection, testDate),
	} {
		_, _, ok = calendarDayOf(key)
		assert.False(t, ok, name)
	}
}

// failingDB injects read and write failures and corrupt day records.
type failingDB struct {
	dal.DB
	getErr, getMultiErr, setErr error
	// clearHappeningIDs empties a read day record's happening IDs, which a
	// stored record must have.
	clearHappeningIDs bool
	// nilEntries adds nil adjustments a stored record cannot have.
	nilEntries bool
	queryErr   error
}

func (db failingDB) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	if db.queryErr != nil {
		return nil, db.queryErr
	}
	return db.DB.ExecuteQueryToRecordsReader(ctx, query)
}

func (db failingDB) Get(ctx context.Context, r dalrecord.Record) error {
	if db.getErr != nil {
		return db.getErr
	}
	return db.corrupt(r, db.DB.Get(ctx, r))
}

// corrupt applies clearHappeningIDs and nilEntries to a read day record.
func (db failingDB) corrupt(r dalrecord.Record, err error) error {
	if day, ok := r.Data().(*dbo4calendarius.CalendarDayDbo); ok && err == nil {
		if db.clearHappeningIDs {
			day.HappeningIDs = nil
		}
		if db.nilEntries {
			day.HappeningAdjustments["nil-happening"] = nil
			day.HappeningAdjustments["nil-slot"] = &dbo4calendarius.HappeningAdjustment{Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": nil}}
		}
	}
	return err
}

func (db failingDB) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if db.getMultiErr != nil {
		return db.getMultiErr
	}
	return db.DB.GetMulti(ctx, records)
}

func (db failingDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return f(ctx, failingTx{ReadwriteTransaction: tx, db: db})
	}, options...)
}

type failingTx struct {
	dal.ReadwriteTransaction
	db failingDB
}

func (tx failingTx) Get(ctx context.Context, r dalrecord.Record) error {
	if tx.db.getErr != nil {
		return tx.db.getErr
	}
	return tx.db.corrupt(r, tx.ReadwriteTransaction.Get(ctx, r))
}

func (tx failingTx) Set(ctx context.Context, r dalrecord.Record) error {
	if tx.db.setErr != nil {
		return tx.db.setErr
	}
	return tx.ReadwriteTransaction.Set(ctx, r)
}

func TestDropCancellationCopies_Failures(t *testing.T) {
	ctx := context.Background()
	x := newFixture(t)
	x.seed()
	before := x.dayJSON(testDate)
	failure := errors.New("simulated failure")
	for name, c := range map[string]struct {
		db    failingDB
		apply bool
	}{
		"day read":        {failingDB{getErr: failure}, false},
		"happenings read": {failingDB{getMultiErr: failure}, false},
		"day write":       {failingDB{setErr: failure}, true},
		"day read in tx":  {failingDB{getErr: failure}, true},
	} {
		c.db.DB = x.db
		result, err := DropCancellationCopies(ctx, c.db, DropCancellationCopiesOptions{Apply: c.apply})
		assert.ErrorIs(t, err, failure, name)
		assert.Empty(t, result.Dropped, name)
	}
	assert.Equal(t, before, x.dayJSON(testDate), "failed runs write nothing")

	// A day record that is not valid is skipped, with its reason.
	result, err := DropCancellationCopies(ctx, failingDB{DB: x.db, clearHappeningIDs: true}, DropCancellationCopiesOptions{Apply: true})
	require.NoError(t, err)
	require.Len(t, result.Skipped, 1)
	assert.Contains(t, result.Skipped[0].Reason, "not valid after the change")
	assert.Equal(t, before, x.dayJSON(testDate))

	// Nil entries a stored record cannot have are passed over, and the day,
	// not valid, is skipped.
	result, err = DropCancellationCopies(ctx, failingDB{DB: x.db, nilEntries: true}, DropCancellationCopiesOptions{})
	require.NoError(t, err)
	require.Len(t, result.Skipped, 1)
	assert.Contains(t, result.Skipped[0].Reason, "not valid after the change") // either nil entry, in map order

	// The query itself fails.
	_, err = DropCancellationCopies(ctx, failingDB{DB: x.db, queryErr: failure}, DropCancellationCopiesOptions{})
	assert.ErrorIs(t, err, failure)

	// The scan fails, or lists a day deleted since.
	listed := listDayKeys
	t.Cleanup(func() { listDayKeys = listed })
	listDayKeys = func(context.Context, dal.DB) ([]*dalrecord.Key, error) { return nil, failure }
	_, err = DropCancellationCopies(ctx, x.db, DropCancellationCopiesOptions{})
	assert.ErrorIs(t, err, failure)
	listDayKeys = func(context.Context, dal.DB) ([]*dalrecord.Key, error) {
		return []*dalrecord.Key{dbo4calendarius.NewCalendarDayKey(testSpace, "2026-11-05")}, nil
	}
	result, err = DropCancellationCopies(ctx, x.db, DropCancellationCopiesOptions{Apply: true})
	require.NoError(t, err)
	assert.Equal(t, []SkippedDay{{SpaceID: string(testSpace), Date: "2026-11-05", Reason: "gone since the scan"}}, result.Skipped)
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("simulated write error") }

func TestDropCancellationCopiesResult_WriteReport(t *testing.T) {
	result := DropCancellationCopiesResult{
		DaysScanned: 2, Candidates: 2,
		Dropped:   []SlotOccurrence{{SpaceID: "s", Date: testDate, HappeningID: "h1", SlotID: "0"}},
		Ambiguous: []SlotOccurrence{{SpaceID: "s", Date: testDate, HappeningID: "h2", SlotID: "0"}},
		Skipped:   []SkippedDay{{SpaceID: "s", Date: "2026-10-29", Reason: "gone since the scan"}},
	}
	var out bytes.Buffer
	require.NoError(t, result.WriteReport(&out))
	assert.Equal(t, `mode:         DRY RUN: nothing was written
day records:  2 scanned
candidates:   2 (a cancellation next to a stored slot)
would drop:   1
ambiguous:    1 (kept: differs from the current weekly slot)
skipped days: 1
  would drop: space s, day 2026-10-22, happening h1, slot 0
  ambiguous: space s, day 2026-10-22, happening h2, slot 0
  skipped: space s, day 2026-10-29: gone since the scan
`, out.String())
	result.Applied = true
	out.Reset()
	require.NoError(t, result.WriteReport(&out))
	assert.Contains(t, out.String(), "mode:         APPLIED\n")
	assert.Contains(t, out.String(), "dropped:      1\n")
	assert.Error(t, result.WriteReport(failingWriter{}))
}

// A cancelled slot the happening no longer has keeps its stored slot.
func TestDropCancellationCopies_SlotGone(t *testing.T) {
	x := newFixture(t)
	id := x.createHappening("c")
	day := dbo4calendarius.NewCalendarDayEntry(testSpace, testDate)
	day.Data.HappeningIDs = []string{id}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{id: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"9": {Adjustment: x.seriesCopy(id), Cancellation: cancellation()}},
	}}
	x.save(day.Record)
	result, err := DropCancellationCopies(context.Background(), x.db, DropCancellationCopiesOptions{Apply: true})
	require.NoError(t, err)
	assert.Empty(t, result.Dropped)
	assert.Equal(t, []SlotOccurrence{{SpaceID: string(testSpace), Date: testDate, HappeningID: id, SlotID: "9"}}, result.Ambiguous)
}

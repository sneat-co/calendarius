package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/httpserver"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	testShowExt   = dal4calendarius.ManagingExtension{ID: "qnastage", Title: "QnAStage"}
	testShowRef   = ShowEntryRef{SpaceID: pricesTestSpaceID, ShowID: pricesTestHappeningID}
	testShowSched = ShowEntrySchedule{Date: "2026-11-21", Time: "18:00", TimeZone: "Europe/Dublin", UTCOffset: "+00:00", DurationMinutes: 60}
)

const testShowTitle = "AMA: home studios"

// unregisteredShowExtID is never registered in this package's tests: an
// entry marked with it stands for a marker no host guards.
const unregisteredShowExtID coretypes.ExtID = "otherext"

// newShowDB is a strict (Firestore-like) in-memory database with the Space
// seeded and QnAStage registered as a managing extension. Registration lasts
// for the process, as in production, so it stays for the package's tests.
func newShowDB(t *testing.T) (context.Context, dal.DB) {
	t.Helper()
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	dal4calendarius.RegisterManagingExtension(testShowExt)
	return ctx, db
}

func inTx(ctx context.Context, db dal.DB, f func(ctx context.Context, tx dal.ReadwriteTransaction) error) error {
	return db.RunReadwriteTransaction(ctx, f)
}

// createShowEntry creates the entry through the port.
func createShowEntry(t *testing.T, ctx context.Context, db dal.DB, port *ShowEntries) {
	t.Helper()
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.CreateShowEntry(ctx, tx, pricesTestUserID, testShowRef, testShowTitle, testShowSched)
	}))
}

// createUnregisteredShowEntry stores the port's show entry with its marker
// under unregisteredShowExtID: a show entry whose extension no host guards
// (the port cannot create one, so the marker is moved after the create).
func createUnregisteredShowEntry(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	entry := readShowEntry(t, ctx, db)
	entry.Ext = map[coretypes.ExtID]any{unregisteredShowExtID: map[string]any{"kind": dal4calendarius.ManagedShowKind}}
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID), entry))
	}))
}

// readShowEntry returns the stored entry, or nil when there is none.
func readShowEntry(t *testing.T, ctx context.Context, db dal.DB) *dbo4calendarius.HappeningDbo {
	t.Helper()
	entry := dbo4calendarius.NewHappeningEntry(testShowRef.SpaceID, testShowRef.ShowID)
	if err := db.Get(ctx, entry.Record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil
		}
		t.Fatal(err)
	}
	return entry.Data
}

func TestNewShowEntriesRequiresExtension(t *testing.T) {
	assert.Panics(t, func() { NewShowEntries(dal4calendarius.ManagingExtension{Title: "QnAStage"}) })
	assert.Panics(t, func() { NewShowEntries(dal4calendarius.ManagingExtension{ID: "qnastage"}) })
}

func TestCreateShowEntryStoresTheApprovedRecord(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))

	entry := readShowEntry(t, ctx, db)
	require.NotNil(t, entry)
	assert.Equal(t, dbo4calendarius.HappeningTypeSingle, entry.Type)
	assert.Equal(t, dbo4calendarius.HappeningKindEvent, entry.Kind)
	assert.Equal(t, dbo4calendarius.HappeningStatusActive, entry.Status)
	assert.Equal(t, int64(1), entry.Version)
	assert.Equal(t, testShowTitle, entry.Title)
	assert.Equal(t, pricesTestUserID, entry.CreatedBy)
	assert.False(t, entry.CreatedAt.IsZero())
	assert.Equal(t, []string{pricesTestUserID}, entry.UserIDs)
	assert.Equal(t, []string{"2026-11-21"}, entry.Dates)
	assert.Equal(t, "2026-11-21", entry.DateMin)
	assert.Equal(t, "2026-11-21", entry.DateMax)
	require.Len(t, entry.Slots, 1)
	slot := entry.Slots[dbo4calendarius.EventHappeningSingleSlotID]
	require.NotNil(t, slot)
	assert.Equal(t, dbo4calendarius.RepeatPeriodOnce, slot.Repeats)
	assert.Equal(t, dbo4calendarius.DateTime{Date: "2026-11-21", Time: "18:00"}, slot.Start)
	assert.Equal(t, "Europe/Dublin", slot.TimeZone)
	assert.Equal(t, "+00:00", slot.UTCOffset)
	assert.Equal(t, 60, slot.DurationInMinutes)
	assert.Equal(t, map[coretypes.ExtID]any{"qnastage": map[string]any{"kind": "show"}}, entry.Ext)
	assert.Empty(t, entry.Prices)
}

func TestCreateShowEntryRequiresItsExtensionRegistered(t *testing.T) {
	ctx, db := newShowDB(t) // registers testShowExt, never unregisteredShowExtID
	other := NewShowEntries(dal4calendarius.ManagingExtension{ID: unregisteredShowExtID, Title: "Other"})
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return other.CreateShowEntry(ctx, tx, pricesTestUserID, testShowRef, testShowTitle, testShowSched)
	})
	assert.ErrorIs(t, err, ErrShowExtensionNotRegistered)
	assert.Nil(t, readShowEntry(t, ctx, db), "nothing written")
}

func TestCreateShowEntryRefusals(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)

	create := func(actor string, ref ShowEntryRef, title string, schedule ShowEntrySchedule) error {
		return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CreateShowEntry(ctx, tx, actor, ref, title, schedule)
		})
	}
	err := create(pricesTestUserID, testShowRef, "Other title", testShowSched)
	assert.ErrorIs(t, err, ErrShowEntryAlreadyExists)
	assert.Equal(t, testShowTitle, readShowEntry(t, ctx, db).Title, "nothing written")

	other := ShowEntryRef{SpaceID: pricesTestSpaceID, ShowID: "show2"}
	noTime := testShowSched
	noTime.Time = ""
	assert.ErrorIs(t, create(pricesTestUserID, other, testShowTitle, noTime), facade.ErrBadRequest)
	badZone := testShowSched
	badZone.TimeZone = "Mars/Olympus"
	assert.Error(t, create(pricesTestUserID, other, testShowTitle, badZone))
	assert.Error(t, create(pricesTestUserID, other, "", testShowSched), "a title is required")
	assert.Error(t, create("", other, testShowTitle, testShowSched))
	assert.ErrorIs(t, create("stranger", other, testShowTitle, testShowSched), facade.ErrUnauthorized)
	assert.Error(t, port.CreateShowEntry(ctx, nil, pricesTestUserID, other, testShowTitle, testShowSched))

	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, "show2")
	assert.True(t, dalrecord.IsNotFound(db.Get(ctx, entry.Record)), "no refused create wrote an entry")
}

func TestUpdateShowEntrySchedule(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)

	moved := ShowEntrySchedule{Date: "2026-11-28", Time: "19:30", TimeZone: "Europe/Dublin", UTCOffset: "+00:00", DurationMinutes: 90}
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntrySchedule(ctx, tx, pricesTestUserID, testShowRef, moved)
	}))
	entry := readShowEntry(t, ctx, db)
	slot := entry.Slots[dbo4calendarius.EventHappeningSingleSlotID]
	assert.Equal(t, dbo4calendarius.DateTime{Date: "2026-11-28", Time: "19:30"}, slot.Start)
	assert.Equal(t, 90, slot.DurationInMinutes)
	assert.Equal(t, dbo4calendarius.RepeatPeriodOnce, slot.Repeats)
	assert.Equal(t, []string{"2026-11-28"}, entry.Dates)
	assert.Equal(t, "2026-11-28", entry.DateMin)
	assert.Equal(t, "2026-11-28", entry.DateMax)
	assert.Equal(t, int64(2), entry.Version)

	update := func(schedule ShowEntrySchedule) error {
		return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.UpdateShowEntrySchedule(ctx, tx, pricesTestUserID, testShowRef, schedule)
		})
	}
	noDate := moved
	noDate.Date = ""
	assert.ErrorIs(t, update(noDate), facade.ErrBadRequest)
	tooLong := moved
	tooLong.DurationMinutes = calendariusmodels.EventHappeningDurationMaxMinutes + 1
	assert.Error(t, update(tooLong), "event-kind rules apply before the write")
	assert.Equal(t, int64(2), readShowEntry(t, ctx, db).Version, "refused updates wrote nothing")
}

func TestUpdateShowEntryTitle(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	rename := func(title string) error {
		return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, title)
		})
	}
	require.NoError(t, rename(testShowTitle))
	assert.Equal(t, int64(1), readShowEntry(t, ctx, db).Version, "the same title is no change")

	require.NoError(t, rename("AMA: mixing at home"))
	entry := readShowEntry(t, ctx, db)
	assert.Equal(t, "AMA: mixing at home", entry.Title)
	assert.Equal(t, int64(2), entry.Version)

	assert.Error(t, rename(strings.Repeat("x", 101)))
	assert.Equal(t, "AMA: mixing at home", readShowEntry(t, ctx, db).Title)
}

func TestDeleteShowEntry(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	del := func() error {
		return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.DeleteShowEntry(ctx, tx, pricesTestUserID, testShowRef)
		})
	}
	require.NoError(t, del())
	assert.Nil(t, readShowEntry(t, ctx, db))
	assert.ErrorIs(t, del(), ErrShowEntryNotFound)
}

func TestCancelShowEntryByPerson(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	cancel := func(reason string) error {
		return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, reason)
		})
	}
	assert.Error(t, cancel(strings.Repeat("r", dbo4calendarius.ReasonMaxLen+1)))
	assert.Equal(t, dbo4calendarius.HappeningStatusActive, readShowEntry(t, ctx, db).Status)

	require.NoError(t, cancel("cancelled_before_live"))
	entry := readShowEntry(t, ctx, db)
	assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, entry.Status)
	require.NotNil(t, entry.Cancellation)
	assert.Equal(t, pricesTestUserID, entry.Cancellation.By.UID)
	assert.Empty(t, entry.Cancellation.By.Title)
	assert.Equal(t, "cancelled_before_live", entry.Cancellation.Reason)
	assert.False(t, entry.Cancellation.At.IsZero())
	assert.Equal(t, int64(2), entry.Version)

	require.NoError(t, cancel("again"), "an entry already cancelled is left as it is")
	entry = readShowEntry(t, ctx, db)
	assert.Equal(t, int64(2), entry.Version)
	assert.Equal(t, "cancelled_before_live", entry.Cancellation.Reason)
}

func TestCancelShowEntryBySystem(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	cancel := func(ref ShowEntryRef, reason string) error {
		return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntryBySystem(ctx, tx, ref, reason)
		})
	}
	assert.Error(t, port.CancelShowEntryBySystem(ctx, nil, testShowRef, "no_start"))
	assert.Error(t, cancel(ShowEntryRef{ShowID: testShowRef.ShowID}, "no_start"), "a Space is required")
	assert.Error(t, cancel(testShowRef, strings.Repeat("r", dbo4calendarius.ReasonMaxLen+1)))
	assert.ErrorIs(t, cancel(ShowEntryRef{SpaceID: pricesTestSpaceID, ShowID: "absent"}, "no_start"), ErrShowEntryNotFound)

	// The Space record goes: the system cancel reads only the entry.
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dalrecord.NewKeyWithID("spaces", string(pricesTestSpaceID)))
	}))
	require.NoError(t, cancel(testShowRef, " no_start "))
	entry := readShowEntry(t, ctx, db)
	assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, entry.Status)
	require.NotNil(t, entry.Cancellation)
	assert.Equal(t, "qnastage", entry.Cancellation.By.UID)
	assert.Equal(t, "QnAStage", entry.Cancellation.By.Title)
	assert.Equal(t, "no_start", entry.Cancellation.Reason)
	assert.False(t, entry.Cancellation.At.IsZero())
	assert.Equal(t, int64(2), entry.Version, "the system cancel still bumps the event version")

	require.NoError(t, cancel(testShowRef, "payment_returned"), "already cancelled: nothing to do")
	entry = readShowEntry(t, ctx, db)
	assert.Equal(t, int64(2), entry.Version)
	assert.Equal(t, "no_start", entry.Cancellation.Reason)
}

type failShowGetTx struct {
	dal.ReadwriteTransaction
}

func (failShowGetTx) Get(context.Context, dalrecord.Record) error {
	return errors.New("simulated get error")
}

func TestCancelShowEntryBySystemReadError(t *testing.T) {
	err := NewShowEntries(testShowExt).CancelShowEntryBySystem(context.Background(), failShowGetTx{}, testShowRef, "no_start")
	assert.ErrorContains(t, err, "simulated get error")
	assert.NotErrorIs(t, err, ErrShowEntryNotFound)
}

func TestCancelShowEntryBySystemSaveError(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.CancelShowEntryBySystem(ctx, failShowUpdateTx{tx}, testShowRef, "no_start")
	})
	assert.ErrorContains(t, err, "simulated update error")
	assert.Equal(t, dbo4calendarius.HappeningStatusActive, readShowEntry(t, ctx, db).Status)
}

type failShowUpdateTx struct {
	dal.ReadwriteTransaction
}

func (failShowUpdateTx) Update(context.Context, *dalrecord.Key, []update.Update, ...dal.Precondition) error {
	return errors.New("simulated update error")
}

func TestCancelShowEntryBySystemRefusesBadStoredStatus(t *testing.T) {
	ctx, db := newShowDB(t)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID),
			[]update.Update{update.ByFieldName("status", "")})
	}))
	assert.Error(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
	}))
}

// Every operation but create reports an absent entry with
// ErrShowEntryNotFound, and refuses an entry without this extension's marker.
func TestShowEntryOperationsOnAbsentAndUnmarkedEntries(t *testing.T) {
	port := NewShowEntries(testShowExt)
	ops := map[string]func(ctx context.Context, tx dal.ReadwriteTransaction) error{
		"schedule": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.UpdateShowEntrySchedule(ctx, tx, pricesTestUserID, testShowRef, testShowSched)
		},
		"title": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "New")
		},
		"delete": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.DeleteShowEntry(ctx, tx, pricesTestUserID, testShowRef)
		},
		"cancel": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "cancelled_before_live")
		},
		"system cancel": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
		},
	}
	for name, op := range ops {
		t.Run(name+"/absent", func(t *testing.T) {
			ctx, db := newShowDB(t)
			assert.ErrorIs(t, inTx(ctx, db, op), ErrShowEntryNotFound)
		})
		t.Run(name+"/unmarked", func(t *testing.T) {
			ctx, db := newShowDB(t)
			createUnregisteredShowEntry(t, ctx, db)
			assert.ErrorIs(t, inTx(ctx, db, op), ErrNotAShowEntry)
			entry := readShowEntry(t, ctx, db)
			require.NotNil(t, entry)
			assert.Equal(t, int64(1), entry.Version)
		})
	}
}

// Each operation runs inside the caller's transaction, after the caller's own
// reads and before its own writes. A failure after the port's write leaves
// nothing: the entry and the caller's record commit together or not at all.
func TestShowEntryOperationsAreAtomicWithTheCaller(t *testing.T) {
	port := NewShowEntries(testShowExt)
	type op struct {
		seeded bool // the entry exists before the operation
		call   func(ctx context.Context, tx dal.ReadwriteTransaction) error
		check  func(t *testing.T, entry *dbo4calendarius.HappeningDbo)
	}
	ops := map[string]op{
		"create": {false, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CreateShowEntry(ctx, tx, pricesTestUserID, testShowRef, testShowTitle, testShowSched)
		}, func(t *testing.T, entry *dbo4calendarius.HappeningDbo) { assert.NotNil(t, entry) }},
		"schedule": {true, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			moved := testShowSched
			moved.Date = "2026-11-28"
			return port.UpdateShowEntrySchedule(ctx, tx, pricesTestUserID, testShowRef, moved)
		}, func(t *testing.T, entry *dbo4calendarius.HappeningDbo) {
			assert.Equal(t, []string{"2026-11-28"}, entry.Dates)
		}},
		"title": {true, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "Renamed")
		}, func(t *testing.T, entry *dbo4calendarius.HappeningDbo) { assert.Equal(t, "Renamed", entry.Title) }},
		"delete": {true, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.DeleteShowEntry(ctx, tx, pricesTestUserID, testShowRef)
		}, func(t *testing.T, entry *dbo4calendarius.HappeningDbo) { assert.Nil(t, entry) }},
		"cancel": {true, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "cancelled_before_live")
		}, func(t *testing.T, entry *dbo4calendarius.HappeningDbo) {
			assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, entry.Status)
		}},
		"system cancel": {true, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
		}, func(t *testing.T, entry *dbo4calendarius.HappeningDbo) {
			assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, entry.Status)
		}},
	}
	callerKey := dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "caller-record")
	callerRecord := func() dalrecord.Record {
		data := map[string]any{"title": "the caller's own record"}
		return dalrecord.NewRecordWithData(callerKey, &data)
	}
	// The caller's transaction: its own read, the port, its own write.
	callerTx := func(call func(ctx context.Context, tx dal.ReadwriteTransaction) error, failAfterWrite bool) func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			space := dalrecord.NewRecordWithData(dalrecord.NewKeyWithID("spaces", string(pricesTestSpaceID)), new(map[string]any))
			if err := tx.Get(ctx, space); err != nil {
				return err
			}
			if err := call(ctx, tx); err != nil {
				return err
			}
			if err := tx.Set(ctx, callerRecord()); err != nil {
				return err
			}
			if failAfterWrite {
				return errors.New("the caller fails after its write")
			}
			return nil
		}
	}
	for name, o := range ops {
		t.Run(name+"/commit", func(t *testing.T) {
			ctx, db := newShowDB(t)
			if o.seeded {
				createShowEntry(t, ctx, db, port)
			}
			require.NoError(t, inTx(ctx, db, callerTx(o.call, false)))
			o.check(t, readShowEntry(t, ctx, db))
			assert.NoError(t, db.Get(ctx, callerRecord()), "the caller's write committed with the entry")
		})
		t.Run(name+"/rollback", func(t *testing.T) {
			ctx, db := newShowDB(t)
			var before *dbo4calendarius.HappeningDbo
			if o.seeded {
				createShowEntry(t, ctx, db, port)
				before = readShowEntry(t, ctx, db)
			}
			require.Error(t, inTx(ctx, db, callerTx(o.call, true)))
			assert.Equal(t, before, readShowEntry(t, ctx, db), "the entry is as it was")
			assert.True(t, dalrecord.IsNotFound(db.Get(ctx, callerRecord())))
		})
		t.Run(name+"/caller-wrote-first", func(t *testing.T) {
			// The port reads, so it must come before the caller's writes:
			// the strict (Firestore) transaction refuses a read after a write.
			ctx, db := newShowDB(t)
			if o.seeded {
				createShowEntry(t, ctx, db, port)
			}
			before := readShowEntry(t, ctx, db)
			require.Error(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				if err := tx.Set(ctx, callerRecord()); err != nil {
					return err
				}
				return o.call(ctx, tx)
			}))
			assert.Equal(t, before, readShowEntry(t, ctx, db))
		})
	}
}

// --- The "managed in QnAStage" guard on the calendar's own routes ---

func showHappeningRequest() dto4calendarius.HappeningRequest {
	return dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  pricesTestHappeningID,
	}
}

func genericSlot(id string) dto4calendarius.HappeningSlotWithID {
	return dto4calendarius.HappeningSlotWithID{ID: id, HappeningSlot: dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start:        dbo4calendarius.DateTime{Date: "2026-11-21", Time: "19:00"},
				End:          dbo4calendarius.DateTime{Date: "2026-11-21", Time: "20:00"},
				TimeZone:     "Europe/Dublin",
				UTCOffset:    "+00:00",
				EndUTCOffset: "+00:00",
			},
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
	}}
}

type guardedRoute struct {
	name string
	call func(ctx context.Context, db dal.DB) error
}

// eventKindRefuses names the routes that refuse ANY single event entry by the
// event-kind rules, inside their worker and so after the guard: a second slot,
// a per-date slot adjustment.
var eventKindRefuses = map[string]bool{"add_slot": true, "adjust_slot": true, "cancel_adjustment": true}

// assertReachesRoute: on an entry the guard lets through, the route runs as
// it does for any calendar user.
func assertReachesRoute(t *testing.T, route guardedRoute, err error) {
	t.Helper()
	if eventKindRefuses[route.name] {
		assert.Error(t, err)
		assert.False(t, isManagedEntryError(err), "refused by the route, not the guard: %v", err)
		return
	}
	assert.NoError(t, err)
}

// guardedRoutes is every calendar route that changes an entry's time, title,
// existence, cancellation or money, plus the Event contract's update.
func guardedRoutes() []guardedRoute {
	hr := showHappeningRequest()
	user := func(ctx context.Context) facade.ContextWithUser {
		return facade.NewContextWithUserID(ctx, pricesTestUserID)
	}
	title := "Renamed in the calendar"
	return []guardedRoute{
		{"update_happening_texts", func(ctx context.Context, _ dal.DB) error {
			return UpdateHappeningTexts(user(ctx), dto4calendarius.UpdateHappeningRequest{HappeningRequest: hr, Title: &title})
		}},
		{"add_slot", func(ctx context.Context, _ dal.DB) error {
			return UpdateHappeningSlot(user(ctx), AddSlot, dto4calendarius.HappeningSlotRequest{HappeningRequest: hr, Slot: genericSlot("extra")})
		}},
		{"update_slot", func(ctx context.Context, _ dal.DB) error {
			return UpdateHappeningSlot(user(ctx), UpdateSlot, dto4calendarius.HappeningSlotRequest{HappeningRequest: hr, Slot: genericSlot("once")})
		}},
		{"delete_slot", func(ctx context.Context, _ dal.DB) error {
			return DeleteSlot(user(ctx), dto4calendarius.DeleteHappeningSlotRequest{
				HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: hr, SlotID: "once"}})
		}},
		{"adjust_slot", func(ctx context.Context, _ dal.DB) error {
			return AdjustSlot(user(ctx), dto4calendarius.HappeningSlotDateRequest{HappeningRequest: hr, Date: "2026-11-21", Slot: genericSlot("once")})
		}},
		{"cancel_adjustment", func(ctx context.Context, _ dal.DB) error {
			return CancelSlotAdjustment(user(ctx), dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: hr, Date: "2026-11-21", SlotID: "once"})
		}},
		{"delete_happening", func(ctx context.Context, _ dal.DB) error {
			return DeleteHappening(user(ctx), hr)
		}},
		{"cancel_happening", func(ctx context.Context, _ dal.DB) error {
			return CancelHappening(user(ctx), dto4calendarius.CancelHappeningRequest{HappeningRequest: hr, Reason: "from the calendar"})
		}},
		{"revoke_happening_cancellation", func(ctx context.Context, _ dal.DB) error {
			return RevokeHappeningCancellation(user(ctx), dto4calendarius.CancelHappeningRequest{HappeningRequest: hr})
		}},
		{"set_prices", func(ctx context.Context, _ dal.DB) error {
			return SetHappeningPrices(user(ctx), dto4calendarius.HappeningPricesRequest{HappeningRequest: hr,
				WithHappeningPrices: dbo4calendarius.WithHappeningPrices{Prices: []*dbo4calendarius.HappeningPrice{{
					Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1},
					Amount:          money.NewAmount(money.CurrencyEUR, 1500),
					ExpenseQuantity: 1,
				}}}})
		}},
		{"delete_prices", func(ctx context.Context, _ dal.DB) error {
			return DeleteHappeningPrices(user(ctx), dto4calendarius.DeleteHappeningPricesRequest{HappeningRequest: hr, PriceIDs: []string{"p1"}})
		}},
		{"UpdateEventHappening", func(ctx context.Context, db dal.DB) error {
			_, err := NewEventHappeningsFacade(db).UpdateEventHappening(ctx, pricesTestUserID, string(pricesTestSpaceID), pricesTestHappeningID,
				calendariusmodels.UpdateEventHappeningRequest{RequestID: "req-guard", ExpectedVersion: 1, Title: &title})
			return err
		}},
	}
}

func isManagedEntryError(err error) bool {
	var managed *dal4calendarius.ManagedEntryError
	return errors.As(err, &managed)
}

func TestManagedShowEntryGuardOnCalendarRoutes(t *testing.T) {
	for _, route := range guardedRoutes() {
		t.Run(route.name+"/marked", func(t *testing.T) {
			ctx, db := newShowDB(t)
			createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
			before := readShowEntry(t, ctx, db)
			err := route.call(ctx, db)
			require.True(t, isManagedEntryError(err), "want the managed-entry refusal, got %v", err)
			assert.Contains(t, err.Error(), "This show is managed in QnAStage")
			assert.True(t, httpserver.IsBadRequestError(err), "maps to HTTP 400")
			assert.Equal(t, before, readShowEntry(t, ctx, db), "nothing written")
		})
		t.Run(route.name+"/unmarked", func(t *testing.T) {
			ctx, db := newShowDB(t)
			createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
			require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Update(ctx, dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID),
					[]update.Update{update.ByFieldName("ext", update.DeleteField)})
			}))
			assertReachesRoute(t, route, route.call(ctx, db))
		})
		t.Run(route.name+"/unregistered-marker", func(t *testing.T) {
			ctx, db := newShowDB(t)
			createUnregisteredShowEntry(t, ctx, db)
			assertReachesRoute(t, route, route.call(ctx, db))
		})
	}
}

// The guard is inactive for a marker whose extension is not registered, so
// nothing changes for anyone until a host wires a managing extension: the
// unregistered-marker cases above show it per route, and dal4calendarius's
// TestRegisterManagingExtension with nothing registered at all.
func TestManagedShowEntryGuardInactiveForAnUnregisteredExtension(t *testing.T) {
	ctx, db := newShowDB(t)
	createUnregisteredShowEntry(t, ctx, db)
	title := "Renamed"
	require.NoError(t, UpdateHappeningTexts(facade.NewContextWithUserID(ctx, pricesTestUserID),
		dto4calendarius.UpdateHappeningRequest{HappeningRequest: showHappeningRequest(), Title: &title}))
	assert.Equal(t, "Renamed", readShowEntry(t, ctx, db).Title)
}

// People and roles stay open on a show's entry: add_participants and
// remove_participants pass dal4calendarius.AllowManagedEntry.
func TestParticipantRoutesWorkOnAManagedShowEntry(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	seedContacts(t, ctx, db, pricesTestContactID)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)

	require.NoError(t, AddParticipantsToHappening(userCtx, addParticipantsRequest(
		contactRefWithRole(pricesTestContactID, dbo4calendarius.HappeningParticipantRoleParticipant))))
	entry := readShowEntry(t, ctx, db)
	assert.NotNil(t, entry.Related["contactus"]["contacts"][pricesTestContactID])
	assert.Equal(t, int64(2), entry.Version)
	assert.Equal(t, testShowTitle, entry.Title)

	require.NoError(t, RemoveParticipantsFromHappening(userCtx, removeParticipantsRequest(
		dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID})))
	entry = readShowEntry(t, ctx, db)
	assert.Nil(t, entry.Related["contactus"]["contacts"][pricesTestContactID])
	assert.Equal(t, int64(3), entry.Version)
}

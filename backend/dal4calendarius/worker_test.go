package dal4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedTestSpace(t *testing.T, db dal.DB, spaceID coretypes.SpaceID, userID string) {
	t.Helper()
	now := time.Now().UTC()
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = userID
	space.Data.UserIDs = []string{userID}
	space.Data.IncreaseVersion(now, userID)
	require.NoError(t, space.Data.Validate())

	module := record.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID),
		new(dbo4calendarius.CalendariusSpaceDbo),
	)

	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.InsertMulti(ctx, []record.Record{space.Record, module})
	}))
}

func seedHappening(t *testing.T, db dal.DB, spaceID coretypes.SpaceID, userID, happeningID string, kind dbo4calendarius.HappeningKind, hapType dbo4calendarius.HappeningType) {
	t.Helper()
	now := time.Now().UTC()
	happening := dbo4calendarius.NewHappeningEntry(spaceID, happeningID)
	happening.Data.Type = hapType
	happening.Data.Kind = kind
	happening.Data.Status = dbo4calendarius.HappeningStatusActive
	happening.Data.Title = "Test Happening"
	happening.Data.UserIDs = []string{userID}
	happening.Data.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	happening.Data.CreatedAt = now
	happening.Data.CreatedBy = userID
	happening.Data.Version = 1
	if hapType != dbo4calendarius.HappeningTypeRecurring {
		happening.Data.Dates = []string{"2026-07-20"}
	}
	if hapType == dbo4calendarius.HappeningTypeRecurring {
		happening.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
			"s1": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Time: "10:00"},
					End:   dbo4calendarius.DateTime{Time: "11:00"},
				},
				Repeats:  dbo4calendarius.RepeatPeriodWeekly,
				Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
			}},
		}
	} else {
		slotID := "s1"
		if kind == dbo4calendarius.HappeningKindEvent {
			slotID = "once"
		}
		happening.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
			slotID: {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start:        dbo4calendarius.DateTime{Date: "2026-07-20", Time: "10:00"},
					End:          dbo4calendarius.DateTime{Date: "2026-07-20", Time: "11:00"},
					TimeZone:     "UTC",
					UTCOffset:    "+00:00",
					EndUTCOffset: "+00:00",
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			}},
		}
	}
	require.NoError(t, happening.Data.Validate())

	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, happening.Record)
	}))
}

func TestRunCalendariusSpaceWorker(t *testing.T) {
	const (
		spaceID = coretypes.SpaceID("space_csw")
		userID  = "user_csw"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)

	// Success
	err := RunCalendariusSpaceWorker(ctx, dto4spaceus.SpaceRequest{SpaceID: spaceID}, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *CalendariusSpaceWorkerParams) error {
		return nil
	})
	assert.NoError(t, err)

	// Callback error
	err = RunCalendariusSpaceWorker(ctx, dto4spaceus.SpaceRequest{SpaceID: spaceID}, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *CalendariusSpaceWorkerParams) error {
		return errors.New("worker failed")
	})
	assert.Error(t, err)
}

func TestRunHappeningSpaceWorker_Validation(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), "u1")
	err := RunHappeningSpaceWorker(ctx, dto4calendarius.HappeningRequest{}, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		return nil
	})
	assert.Error(t, err)
}

func TestRunHappeningSpaceWorker_NotFoundHappening(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_nf")
		userID      = "user_hsw_nf"
		happeningID = "hap_nf"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)

	req := dto4calendarius.HappeningRequest{
		SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:   happeningID,
		HappeningType: dbo4calendarius.HappeningTypeSingle,
	}

	called := false
	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		called = true
		assert.Equal(t, dbo4calendarius.HappeningTypeSingle, params.Happening.Data.Type)
		assert.False(t, params.Happening.Record.Exists())
		return nil
	})
	assert.NoError(t, err)
	assert.True(t, called)
}

type failGetTx struct {
	dal.ReadwriteTransaction
}

func (f *failGetTx) Get(ctx context.Context, rec record.Record) error {
	if rec.Key().Collection() == const4calendarius.HappeningsCollection {
		return errors.New("simulated happening get failure")
	}
	return f.ReadwriteTransaction.Get(ctx, rec)
}

type failGetDB struct {
	dal.DB
}

func (d *failGetDB) RunReadwriteTransaction(ctx context.Context, f func(ctx context.Context, tx dal.ReadwriteTransaction) error, options ...dal.TransactionOption) error {
	return d.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return f(ctx, &failGetTx{ReadwriteTransaction: tx})
	}, options...)
}

func TestRunHappeningSpaceWorker_GetHappeningError(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_ge")
		userID      = "user_hsw_ge"
		happeningID = "hap_ge"
	)
	rawDb := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, rawDb, spaceID, userID)

	wrappedDb := &failGetDB{DB: rawDb}
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), wrappedDb), userID)

	req := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:  happeningID,
	}

	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		return nil
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get happening")
}

func TestRunHappeningSpaceWorker_SourceLinkedDateTaskRejection(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_sldt")
		userID      = "user_hsw_sldt"
		happeningID = "hap_sldt"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	seedHappening(t, db, spaceID, userID, happeningID, dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningTypeRecurring)

	// Update happening with SourceLinkedDateTask
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, dbo4calendarius.NewHappeningKey(spaceID, happeningID), []update.Update{
			update.ByFieldPath([]string{"sourceLinkedDateTask"}, &dbo4calendarius.SourceLinkedDateTaskDbo{
				Revision: 1,
			}),
		})
	}))

	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)
	req := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:  happeningID,
	}

	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		return nil
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "source-linked date task must be changed through its source owner")
}

func TestRunHappeningSpaceWorker_WorkerError(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_we")
		userID      = "user_hsw_we"
		happeningID = "hap_we"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	seedHappening(t, db, spaceID, userID, happeningID, dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningTypeRecurring)

	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)
	req := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:  happeningID,
	}

	workerErr := errors.New("custom worker error")
	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		return workerErr
	})
	assert.ErrorIs(t, err, workerErr)
}

func TestRunHappeningSpaceWorker_EventMutation(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_em")
		userID      = "user_hsw_em"
		happeningID = "hap_em"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	seedHappening(t, db, spaceID, userID, happeningID, dbo4calendarius.HappeningKindEvent, dbo4calendarius.HappeningTypeSingle)

	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)
	req := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:  happeningID,
	}

	// Normal event mutation: version bumped
	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", "New Title"))
		return nil
	})
	assert.NoError(t, err)

	// Version exceeds max safe integer
	err = RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		params.Happening.Data.Version = calendariusmodels.EventHappeningMaxSafeInteger
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", "Another Title"))
		return nil
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "event Happening version cannot be incremented beyond")

	// Invalid after mutation
	err = RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		params.Happening.Data.Title = ""
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", ""))
		return nil
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "event Happening is invalid after mutation")
}

type failUpdateTx struct {
	dal.ReadwriteTransaction
}

func (f *failUpdateTx) Update(ctx context.Context, key *record.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	return errors.New("simulated update failure")
}

type failUpdateDB struct {
	dal.DB
}

func (d *failUpdateDB) RunReadwriteTransaction(ctx context.Context, f func(ctx context.Context, tx dal.ReadwriteTransaction) error, options ...dal.TransactionOption) error {
	return d.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return f(ctx, &failUpdateTx{ReadwriteTransaction: tx})
	}, options...)
}

func TestRunHappeningSpaceWorker_UpdateFailure(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_uf")
		userID      = "user_hsw_uf"
		happeningID = "hap_uf"
	)
	rawDb := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, rawDb, spaceID, userID)
	seedHappening(t, rawDb, spaceID, userID, happeningID, dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningTypeRecurring)

	wrappedDb := &failUpdateDB{DB: rawDb}
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), wrappedDb), userID)

	req := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:  happeningID,
	}

	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", "New Title"))
		return nil
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to update happening record")
}

func TestRunHappeningSpaceWorker_RecurringBriefSync(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_hsw_rbs")
		userID      = "user_hsw_rbs"
		happeningID = "hap_rbs"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	seedHappening(t, db, spaceID, userID, happeningID, dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningTypeRecurring)

	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)
	req := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		HappeningID:  happeningID,
	}

	// 1. With RecurringHappenings == nil
	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		require.NoError(t, params.GetRecords(ctx, tx))
		params.SpaceModuleEntry.Data.RecurringHappenings = nil
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", "Updated 1"))
		return nil
	})
	assert.NoError(t, err)

	// 2. With RecurringHappenings != nil
	err = RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		require.NoError(t, params.GetRecords(ctx, tx))
		assert.NotNil(t, params.SpaceModuleEntry.Data.RecurringHappenings)
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", "Updated 2"))
		return nil
	})
	assert.NoError(t, err)
}

// A worker that moved the version itself gets exactly one increment, for an
// event and for any other kind, and a version-only write leaves the brief alone.
func TestHappeningWorkerParams_IncrementVersion(t *testing.T) {
	const (
		spaceID = coretypes.SpaceID("space_hsw_iv")
		userID  = "user_hsw_iv"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)
	for id, kind := range map[string]dbo4calendarius.HappeningKind{
		"hap_iv_event":    dbo4calendarius.HappeningKindEvent,
		"hap_iv_activity": dbo4calendarius.HappeningKindActivity,
	} {
		hapType := dbo4calendarius.HappeningTypeRecurring
		if kind == dbo4calendarius.HappeningKindEvent {
			hapType = dbo4calendarius.HappeningTypeSingle
		}
		seedHappening(t, db, spaceID, userID, id, kind, hapType)
		stored := dbo4calendarius.NewHappeningEntry(spaceID, id)
		require.NoError(t, db.Get(ctx, stored.Record))
		var params *HappeningWorkerParams
		require.NoError(t, RunHappeningSpaceWorker(ctx, dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, HappeningID: id,
		}, func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, p *HappeningWorkerParams) error {
			params = p
			assert.True(t, p.IncrementVersion())
			return nil
		}))
		assert.Len(t, params.HappeningUpdates, 1, kind)
		assert.Empty(t, params.SpaceModuleUpdates, kind)
		after := dbo4calendarius.NewHappeningEntry(spaceID, id)
		require.NoError(t, db.Get(ctx, after.Record))
		assert.Equal(t, stored.Data.Version+1, after.Data.Version, kind)
	}

	params := &HappeningWorkerParams{Happening: dbo4calendarius.NewHappeningEntry(spaceID, "max")}
	params.Happening.Data.Version = calendariusmodels.EventHappeningMaxSafeInteger
	assert.False(t, params.IncrementVersion())
	assert.Equal(t, int64(calendariusmodels.EventHappeningMaxSafeInteger), params.Happening.Data.Version)
	assert.Empty(t, params.HappeningUpdates)
}

// removeBeforeTxDB takes the user out of the Space when a transaction is asked
// for: after the runner's own check of membership.
type removeBeforeTxDB struct {
	dal.DB
	t       *testing.T
	spaceID coretypes.SpaceID
}

func (db removeBeforeTxDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	require.NoError(db.t, db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, dbo4spaceus.NewSpaceKey(db.spaceID), []update.Update{update.ByFieldName("userIDs", []string{"someone-else"})})
	}))
	return db.DB.RunReadwriteTransaction(ctx, f, options...)
}

func TestRunHappeningSpaceWorkerRefusesAMemberWhoIsBeingRemoved(t *testing.T) {
	ctx, db := sneatcoretesting.SetupMemoryDB(t)
	seedTestSpace(t, db, "space1", "user1")
	seedHappening(t, db, "space1", "user1", "h1", "", dbo4calendarius.HappeningTypeSingle)
	request := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: "space1"}, HappeningID: "h1"}
	err := RunHappeningSpaceWorker(
		facade.NewContextWithUserID(facade.WithSneatDB(ctx, removeBeforeTxDB{DB: db, t: t, spaceID: "space1"}), "user1"), request,
		func(facade.ContextWithUser, dal.ReadwriteTransaction, *HappeningWorkerParams) error {
			t.Error("the worker must not run")
			return nil
		})
	assert.ErrorIs(t, err, facade.ErrUnauthorized)
}

package dal4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/validation"
)

var testManagingExt = ManagingExtension{ID: "askstage", Title: "AskStage"}

func showMarker() map[string]any { return map[string]any{"kind": ManagedShowKind} }

func TestRegisterManagingExtension(t *testing.T) {
	assert.Panics(t, func() { RegisterManagingExtension(ManagingExtension{Title: "AskStage"}) })
	assert.Panics(t, func() { RegisterManagingExtension(ManagingExtension{ID: "askstage"}) })

	entry := &dbo4calendarius.HappeningDbo{}
	entry.Ext = map[coretypes.ExtID]any{"askstage": showMarker()}
	assert.NoError(t, GuardManagedEntry(entry), "nothing registered: the guard is inactive")

	assert.False(t, IsRegisteredManagingExtension("askstage"))
	registerManagingExtensionForTest(t, testManagingExt)
	assert.True(t, IsRegisteredManagingExtension("askstage"))
	assert.False(t, IsRegisteredManagingExtension("eventus"))
	err := GuardManagedEntry(entry)
	var managed *ManagedEntryError
	require.ErrorAs(t, err, &managed)
	assert.Equal(t, testManagingExt, managed.Extension)
	assert.Equal(t, "This show is managed in AskStage", err.Error())
	assert.ErrorIs(t, err, facade.ErrBadRequest)

	assert.NotPanics(t, func() { RegisterManagingExtension(testManagingExt) }, "the same extension again is a no-op")
	assert.True(t, IsRegisteredManagingExtension("askstage"))
	assert.Panics(t, func() { RegisterManagingExtension(ManagingExtension{ID: "askstage", Title: "Other"}) },
		"the same ID with another title")
	assert.Equal(t, "This show is managed in AskStage", GuardManagedEntry(entry).Error(), "the first registration stands")
}

func TestHasShowMarker(t *testing.T) {
	for name, tc := range map[string]struct {
		ext  map[coretypes.ExtID]any
		want bool
	}{
		"no ext":            {nil, false},
		"other extension":   {map[coretypes.ExtID]any{"eventus": showMarker()}, false},
		"not an object":     {map[coretypes.ExtID]any{"askstage": "show"}, false},
		"another kind":      {map[coretypes.ExtID]any{"askstage": map[string]any{"kind": "room"}}, false},
		"no kind":           {map[coretypes.ExtID]any{"askstage": map[string]any{}}, false},
		"the show marker":   {map[coretypes.ExtID]any{"askstage": showMarker()}, true},
		"marker and others": {map[coretypes.ExtID]any{"askstage": showMarker(), "eventus": map[string]any{}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			entry := &dbo4calendarius.HappeningDbo{}
			entry.Ext = tc.ext
			assert.Equal(t, tc.want, HasShowMarker(entry, "askstage"))
		})
	}
}

func TestGuardManagedEntry_OtherRegisteredExtensionDoesNotGuard(t *testing.T) {
	registerManagingExtensionForTest(t, ManagingExtension{ID: "other", Title: "Other"})
	entry := &dbo4calendarius.HappeningDbo{}
	entry.Ext = map[coretypes.ExtID]any{"askstage": showMarker()}
	assert.NoError(t, GuardManagedEntry(entry))
}

func seedMarkedEvent(t *testing.T, db dal.DB, spaceID coretypes.SpaceID, userID, happeningID string) {
	t.Helper()
	seedTestSpace(t, db, spaceID, userID)
	seedHappening(t, db, spaceID, userID, happeningID, dbo4calendarius.HappeningKindEvent, dbo4calendarius.HappeningTypeSingle)
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, dbo4calendarius.NewHappeningKey(spaceID, happeningID), []update.Update{
			update.ByFieldName("ext", map[string]any{"askstage": showMarker()}),
		})
	}))
}

func renameWorker(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
	params.Happening.Data.Title = "Renamed"
	params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("title", "Renamed"))
	return nil
}

func TestRunHappeningSpaceWorker_ManagedEntryGuard(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_managed")
		userID      = "user_managed"
		happeningID = "show1"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedMarkedEvent(t, db, spaceID, userID, happeningID)
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), userID)
	req := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, HappeningID: happeningID}
	readTitle := func() string {
		entry := dbo4calendarius.NewHappeningEntry(spaceID, happeningID)
		require.NoError(t, db.Get(context.Background(), entry.Record))
		return entry.Data.Title
	}

	registerManagingExtensionForTest(t, testManagingExt)
	called := false
	err := RunHappeningSpaceWorker(ctx, req, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		called = true
		return renameWorker(ctx, tx, params)
	})
	var managed *ManagedEntryError
	require.ErrorAs(t, err, &managed)
	assert.Contains(t, err.Error(), "This show is managed in AskStage")
	assert.True(t, validation.IsBadRequestError(err) || errors.Is(err, facade.ErrBadRequest))
	assert.False(t, called, "the guard refuses before the route's worker runs")
	assert.Equal(t, "Test Happening", readTitle())

	// A route that opts in runs, and still bumps the event version.
	require.NoError(t, RunHappeningSpaceWorker(ctx, req, renameWorker, AllowManagedEntry))
	assert.Equal(t, "Renamed", readTitle())
}

func TestRunHappeningSpaceWorkerTx(t *testing.T) {
	const (
		spaceID     = coretypes.SpaceID("space_managed_tx")
		userID      = "user_managed_tx"
		happeningID = "show1"
	)
	db := sneatcoretesting.NewMemoryDB()
	seedMarkedEvent(t, db, spaceID, userID, happeningID)
	registerManagingExtensionForTest(t, testManagingExt)
	ctx := facade.NewContextWithUserID(context.Background(), userID)
	req := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, HappeningID: happeningID}

	run := func(req dto4calendarius.HappeningRequest, options ...HappeningWorkerOption) error {
		return db.RunReadwriteTransaction(ctx, func(txCtx context.Context, tx dal.ReadwriteTransaction) error {
			return RunHappeningSpaceWorkerTx(facade.NewContextWithUserID(txCtx, userID), tx, req, renameWorker, options...)
		})
	}
	err := run(dto4calendarius.HappeningRequest{})
	assert.True(t, validation.IsBadRequestError(err), "invalid request: %v", err)

	var managed *ManagedEntryError
	assert.ErrorAs(t, run(req), &managed, "the Tx variant runs the same guard")

	require.NoError(t, run(req, AllowManagedEntry))
	entry := dbo4calendarius.NewHappeningEntry(spaceID, happeningID)
	require.NoError(t, db.Get(context.Background(), entry.Record))
	assert.Equal(t, "Renamed", entry.Data.Title)
	assert.Equal(t, int64(2), entry.Data.Version)
}

func TestRefuseManagedExtKeys(t *testing.T) {
	assert.NoError(t, RefuseManagedExtKeys(map[string]int{"askstage": 1}), "nothing registered")
	registerManagingExtensionForTest(t, testManagingExt)
	assert.NoError(t, RefuseManagedExtKeys[string, int](nil))
	assert.NoError(t, RefuseManagedExtKeys(map[string]int{"eventus": 1}))
	err := RefuseManagedExtKeys(map[coretypes.ExtID]any{"eventus": 1, "askstage": 2})
	var managed *ManagedEntryError
	require.ErrorAs(t, err, &managed)
	assert.Equal(t, testManagingExt, managed.Extension)
	assert.ErrorIs(t, err, facade.ErrBadRequest)
}

package facade4calendarius

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/httpserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// No calendar writer of ext may write a registered managing extension's key:
// only its show entry port does. Keys of other extensions behave as today.

func registerShowExt(t *testing.T) {
	t.Helper()
	t.Cleanup(dal4calendarius.RegisterManagingExtension(testShowExt))
}

func assertManagedKeyRefused(t *testing.T, err error) {
	t.Helper()
	require.True(t, isManagedEntryError(err), "want the managed-key refusal, got %v", err)
	assert.Contains(t, err.Error(), "This show is managed in AskStage")
	assert.True(t, httpserver.IsBadRequestError(err), "maps to HTTP 400")
}

func createHappeningRequestWithExt(ext map[coretypes.ExtID]any) dto4calendarius.CreateHappeningRequest {
	slot := genericSlot("once")
	return dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening: &dbo4calendarius.HappeningBrief{HappeningBase: dbo4calendarius.HappeningBase{
			Kind: dbo4calendarius.HappeningKindEvent, Type: dbo4calendarius.HappeningTypeSingle,
			Title: "Forged show", Status: "active", Ext: ext,
			Slots: map[string]*dbo4calendarius.HappeningSlot{"once": &slot.HappeningSlot},
		}},
	}
}

func TestCreateHappeningRefusesAManagedExtKey(t *testing.T) {
	ctx, db := newShowDB(t)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Refused before any database access: this context has no database at
	// all, so reaching a read or a write would fail differently.
	noDB := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	_, err := CreateHappening(noDB, createHappeningRequestWithExt(map[coretypes.ExtID]any{"askstage": map[string]any{"kind": "show"}}))
	assertManagedKeyRefused(t, err)

	created, err := CreateHappening(userCtx, createHappeningRequestWithExt(map[coretypes.ExtID]any{"eventus": map[string]any{"kind": "show"}}))
	require.NoError(t, err, "an unregistered extension's key behaves as today")
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, created.ID)
	require.NoError(t, db.Get(ctx, entry.Record))
	assert.Equal(t, map[string]any{"kind": "show"}, entry.Data.Ext["eventus"])
}

func TestCreateRecurringHappeningRefusesAManagedExtKey(t *testing.T) {
	registerShowExt(t)
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)

	request := facade4calendariustest.ConformanceRecurringRequest("managed-key")
	request.Extensions = map[string]json.RawMessage{"askstage": json.RawMessage(`{"kind":"show"}`)}
	_, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, request)
	assertManagedKeyRefused(t, err)
	refused := dbo4calendarius.NewHappeningEntry(rsSpace, recurringScheduleHappeningID(rsSpace, request.RequestID))
	assert.True(t, dalrecord.IsNotFound(db.Get(ctx, refused.Record)), "nothing written")

	request = facade4calendariustest.ConformanceRecurringRequest("other-key")
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, request)
	require.NoError(t, err, "an unregistered extension's key behaves as today")
	stored := dbo4calendarius.NewHappeningEntry(rsSpace, created.HappeningID)
	require.NoError(t, db.Get(ctx, stored.Record))
	assert.Equal(t, map[string]any{"purpose": "availability"}, stored.Data.Ext["commitius"])
}

func TestSetExtensionDataRefusesAManagedExtKey(t *testing.T) {
	registerShowExt(t)
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("set-ext"))
	require.NoError(t, err)
	recurring := NewRecurringFacade(db)

	assertManagedKeyRefused(t, recurring.SetExtensionData(ctx, rsSpace, created.HappeningID, "askstage", json.RawMessage(`{"kind":"show"}`)))
	stored := dbo4calendarius.NewHappeningEntry(rsSpace, created.HappeningID)
	require.NoError(t, db.Get(ctx, stored.Record))
	assert.NotContains(t, stored.Data.Ext, coretypes.ExtID("askstage"), "nothing written")

	require.NoError(t, recurring.SetExtensionData(ctx, rsSpace, created.HappeningID, "eventus", json.RawMessage(`{"v":1}`)),
		"an unregistered extension's key behaves as today")
	require.NoError(t, db.Get(ctx, stored.Record))
	assert.Equal(t, map[string]any{"v": float64(1)}, stored.Data.Ext["eventus"])
}

func TestCreateScheduledResponsibilityRefusesAManagedExtKey(t *testing.T) {
	registerShowExt(t)
	ctx, db, f := newResponsibilityFacade(t)
	request := calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "managed-key",
		Spec:      responsibilitySpec(),
		HappeningFields: &calendariusmodels.ResponsibilityHappeningFields{
			Ext: map[string]json.RawMessage{"askstage": json.RawMessage(`{"kind":"show"}`)},
		},
	}
	_, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), request)
	assertManagedKeyRefused(t, err)
	assert.ErrorIs(t, err, contract4calendarius.ErrResponsibilityInvalid)
	occurrences, listErr := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace),
		responsibilityHappeningID("alice", string(responsibilityTestSpace), request.RequestID),
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	assert.Error(t, listErr, "nothing written")
	assert.Empty(t, occurrences)

	request.RequestID = "other-key"
	request.HappeningFields.Ext = map[string]json.RawMessage{"listus": json.RawMessage(`{"v":1}`)}
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), request)
	require.NoError(t, err, "an unregistered extension's key behaves as today")
	dbo := new(dbo4calendarius.HappeningDbo)
	require.NoError(t, db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(responsibilityTestSpace, created.Responsibility.ID), dbo)))
	assert.Equal(t, map[string]any{"v": float64(1)}, dbo.Ext["listus"])
}

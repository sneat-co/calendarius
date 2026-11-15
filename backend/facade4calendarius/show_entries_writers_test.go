package facade4calendarius

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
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

// Attaching a child changes its parent's relationships and version, so a
// managed show may not be the parent of an Event created in the calendar.
func TestCreateEventHappeningRefusesAManagedShowAsParent(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	before := readShowEntry(t, ctx, db)
	request := calendariusmodels.CreateEventHappeningRequest{
		RequestID: "req-child-of-show", Spec: calendariusmodels.EventHappeningSpec{Title: "Child"},
		ParentHappeningID: pricesTestHappeningID, ExpectedParentVersion: 1,
	}
	_, err := NewEventHappeningsFacade(db).CreateEventHappening(ctx, pricesTestUserID, string(pricesTestSpaceID), request)
	assertManagedKeyRefused(t, err)
	assert.Equal(t, before, readShowEntry(t, ctx, db), "the parent is unchanged")
	child := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, deterministicEventHappeningID(calendariusmodels.EventHappeningRequestScope{
		PrincipalID: pricesTestUserID, SpaceID: string(pricesTestSpaceID), RequestID: request.RequestID}))
	assert.True(t, dalrecord.IsNotFound(db.Get(ctx, child.Record)), "no child written")
}

func TestCreateEventHappeningAcceptsAParentWithAnUnregisteredMarker(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(dal4calendarius.ManagingExtension{ID: "otherext", Title: "Other"}))
	_, err := NewEventHappeningsFacade(db).CreateEventHappening(ctx, pricesTestUserID, string(pricesTestSpaceID), calendariusmodels.CreateEventHappeningRequest{
		RequestID: "req-child", Spec: calendariusmodels.EventHappeningSpec{Title: "Child"},
		ParentHappeningID: pricesTestHappeningID, ExpectedParentVersion: 1,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), readShowEntry(t, ctx, db).Version, "attaching a child changes the parent as today")
}

// Why financial confirm and revoke need no guard of their own: they act only
// on an existing agreement, and none can exist for a show's entry. The marker
// is written only when the port creates the entry, and from that moment
// agreement save and enrolment on it are refused.
func TestNoFinancialAgreementCanExistForAManagedShow(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	service := newTestFinancialAgreementService(db)

	_, err := service.ResolveEnrollment(ctx, pricesTestUserID, validFinancialEnrollmentRequest("enrollment-operation"))
	assertManagedKeyRefused(t, err)
	request := validAgreementSaveRequest("p1", 0)
	_, err = service.Save(ctx, pricesTestUserID, request)
	assertManagedKeyRefused(t, err)

	_, err = service.Confirm(ctx, pricesTestUserID, confirmRequest(request, pricesTestSpaceID, "operation-confirm", 1))
	assert.ErrorIs(t, err, ErrFinancialAgreementNotFound, "confirm has no agreement to act on")
	_, err = service.Revoke(ctx, pricesTestUserID, calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(pricesTestSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-revoke",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)},
	})
	assert.ErrorIs(t, err, ErrFinancialAgreementNotFound, "revoke has no agreement to act on")
}

func TestSetExtensionDataRefusesAnotherKeyOnAManagedShow(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	before := readShowEntry(t, ctx, db)
	err := NewRecurringFacade(db).SetExtensionData(ctx, string(pricesTestSpaceID), pricesTestHappeningID, "eventus", json.RawMessage(`{"v":1}`))
	assertManagedKeyRefused(t, err)
	assert.Equal(t, before, readShowEntry(t, ctx, db), "nothing written")
}

func TestSetExtensionDataAddsAKeyBesideAnUnregisteredMarker(t *testing.T) {
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(dal4calendarius.ManagingExtension{ID: "otherext", Title: "Other"}))
	require.NoError(t, NewRecurringFacade(db).SetExtensionData(ctx, string(pricesTestSpaceID), pricesTestHappeningID, "eventus", json.RawMessage(`{"v":1}`)))
	assert.Equal(t, map[string]any{"v": float64(1)}, readShowEntry(t, ctx, db).Ext["eventus"])
}

// The port's delete goes through PR 149's removal right: deleting the entry
// drops every role on it, so with a host and a moderator on the show only the
// Space's owner or admins may delete it; the entry is kept otherwise.
func TestDeleteShowEntryNeedsTheRightToRemoveItsRoles(t *testing.T) {
	port := NewShowEntries(testShowExt)
	for _, actor := range []string{actorOwner, actorAdmin, actorMember, actorHost, actorModerator} {
		t.Run(actor, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			t.Cleanup(dal4calendarius.RegisterManagingExtension(testShowExt))
			turnIntoShowEntry(t, ctx, db)
			err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return port.DeleteShowEntry(ctx, tx, grantsUser(actor), testShowRef)
			})
			if adminsOnly(actor, "") {
				require.NoError(t, err)
				assert.Nil(t, readHappening(t, ctx, db))
				return
			}
			assert.True(t, isRefusal(err), "err = %v, want the removal-right refusal", err)
			assert.NotNil(t, readHappening(t, ctx, db), "the entry is kept")
		})
	}
}

// turnIntoShowEntry makes the grants world's entry, with its host and
// moderator, the one-off show entry the port creates.
func turnIntoShowEntry(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	entry := readHappening(t, ctx, db)
	_ = entry.ApplyEventHappeningPlan(calendariusmodels.EventHappeningTypeSingle, nil, testShowSched.eventSpec(testShowTitle))
	entry.Version = 1
	entry.CreatedBy = grantsUser(actorOwner)
	entry.CreatedAt = time.Now().UTC()
	entry.Ext = map[coretypes.ExtID]any{testShowExt.ID: map[string]any{"kind": dal4calendarius.ManagedShowKind}}
	require.NoError(t, entry.Validate())
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), entry))
	}))
	require.NotEmpty(t, dbo4calendarius.ShowRolesInRelated(entry.Related), "the show has staff")
}

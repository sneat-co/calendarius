// Copyright 2026 Sneat Co.
package facade4calendarius

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
)

func setCalendarTestGate(t *testing.T, db dal.DB, gate string) {
	setCalendarNamedTestGate(t, db, coretypes.SpaceID(rsSpace), gate)
}
func setCalendarNamedTestGate(t *testing.T, db dal.DB, id coretypes.SpaceID, gate string) {
	t.Helper()
	ctx := context.Background()
	space := dbo4spaceus.NewSpaceEntry(id)
	require.NoError(t, db.Get(ctx, space.Record))
	space.Data.InviteGate = gate
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }))
}

func ordinaryCalendarSnapshot(t *testing.T, db dal.DB, id string) string {
	t.Helper()
	ctx := context.Background()
	happening := dbo4calendarius.NewHappeningEntry(coretypes.SpaceID(rsSpace), id)
	module := new(dbo4calendarius.CalendariusSpaceDbo)
	require.NoError(t, db.Get(ctx, happening.Record))
	require.NoError(t, db.Get(ctx, record.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(coretypes.SpaceID(rsSpace), const4calendarius.ExtensionID), module)))
	day, _ := rsDay(t, db)
	raw, err := json.Marshal([]any{happening.Data, module, day.Data})
	require.NoError(t, err)
	return string(raw)
}

func TestOrdinaryCalendarGatedHomeRefusesPublicAndDefaultWrites(t *testing.T) {
	for _, action := range []string{"public_create", "public_title", "public_cancel", "public_delete", "default_create", "default_create_replay", "default_cancel_occurrence", "default_move", "default_participants", "default_cancel", "default_extension", "default_reserve", "default_confirm", "default_release"} {
		t.Run(action, func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), rsUser)
			input := facade4calendariustest.ConformanceRecurringRequest("ordinary-existing")
			made, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, input)
			require.NoError(t, err)
			request := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(rsSpace)}, HappeningID: made.HappeningID, HappeningType: dbo4calendarius.HappeningTypeRecurring}
			// A real hold on the occurrence's day, so the snapshot covers a
			// day record and the release has something to remove.
			require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, made.HappeningID, "0", "2026-10-22", rsReservation(18, 0, 30, "ordinary", "ordinary-release"), rsHold)))
			setCalendarTestGate(t, db, "example.product")
			before := ordinaryCalendarSnapshot(t, db, made.HappeningID)
			switch action {
			case "public_create":
				_, err = CreateHappening(ctx, dto4calendarius.CreateHappeningRequest{SpaceRequest: request.SpaceRequest, Happening: recurringHappeningBriefWithTags()})
			case "public_title":
				err = UpdateHappeningTexts(ctx, dto4calendarius.UpdateHappeningRequest{HappeningRequest: request, Title: strPtr("forbidden title")})
			case "public_cancel":
				err = CancelHappening(ctx, dto4calendarius.CancelHappeningRequest{HappeningRequest: request, Reason: "not an owning operation"})
			case "public_delete":
				err = DeleteHappening(ctx, request)
			case "default_create":
				input.RequestID = "ordinary-fresh"
				_, err = f.CreateRecurringHappening(ctx, rsUser, rsSpace, input)
			case "default_create_replay":
				_, err = f.CreateRecurringHappening(ctx, rsUser, rsSpace, input)
			case "default_cancel_occurrence":
				err = f.CancelOccurrence(ctx, rsUser, rsSpace, made.HappeningID, "0", "2026-10-22", "skip", "ordinary-skip")
			case "default_move":
				err = f.RescheduleOccurrence(ctx, rsUser, rsSpace, made.HappeningID, "0", "2026-10-22", time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC), "ordinary-move")
			case "default_participants":
				err = f.SetParticipants(ctx, rsUser, rsSpace, made.HappeningID, []string{rsUser}, "ordinary-people")
			case "default_cancel":
				err = f.CancelHappening(ctx, rsUser, rsSpace, made.HappeningID, "skip", "ordinary-cancel")
			case "default_reserve":
				err = rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, made.HappeningID, "0", "2026-10-22", rsReservation(18, 30, 30, "ordinary", "ordinary-reserve"), rsHold))
			case "default_confirm":
				err = rsErr(f.ConfirmSlotReservation(ctx, rsUser, rsSpace, made.HappeningID, "0", "2026-10-22", rsHolder("ordinary"), "ordinary-release", rsLeaseOn(f, rsSpace, "2026-10-22", rsHolder("ordinary"), "ordinary-release")))
			case "default_release":
				err = rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, made.HappeningID, "0", "2026-10-22", rsHolder("ordinary"), "ordinary-release", rsLeaseOn(f, rsSpace, "2026-10-22", rsHolder("ordinary"), "ordinary-release")))
			case "default_extension":
				err = f.SetExtensionData(context.Background(), rsSpace, made.HappeningID, "owner", json.RawMessage(`{"changed":true}`))
			}
			require.Error(t, err, "ordinary write accepted a product-gated home")
			require.Equal(t, before, ordinaryCalendarSnapshot(t, db, made.HappeningID))
		})
	}
}

func TestOrdinaryCalendarRechecksGateOnOwningRetry(t *testing.T) {
	_, db := newRecurringScheduleTestFacade(t)
	retry := &recurringAuthRetryDB{DB: db, afterFirst: func() { setCalendarTestGate(t, db, "example.product") }}
	f := rsFacade(retry)
	_, err := f.CreateRecurringHappening(context.Background(), rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("gate-on-retry"))
	require.Error(t, err)
	require.Equal(t, 2, retry.attempts)
}

func TestOrdinaryCalendarIndependentWritersCannotBypassGate(t *testing.T) {
	t.Run("event_create_update_replay", func(t *testing.T) {
		h := newProductionEventProviderHarness(t)
		ctx := context.Background()
		request := calendariusmodels.CreateEventHappeningRequest{RequestID: "ungated-event", Spec: calendariusmodels.EventHappeningSpec{Title: "Legacy event"}}
		created, err := h.facade.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, request)
		require.NoError(t, err)
		setCalendarNamedTestGate(t, h.db, coretypes.SpaceID(providerPrimarySpace), "example.product")
		_, err = h.facade.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, request)
		require.ErrorIs(t, err, contract.ErrEventHappeningUnauthorized)
		_, err = h.facade.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, created.Event.ID, calendariusmodels.UpdateEventHappeningRequest{RequestID: "gated-update", ExpectedVersion: created.Event.Version, Title: strPtr("forbidden")})
		require.ErrorIs(t, err, contract.ErrEventHappeningUnauthorized)
	})
	t.Run("responsibility_create_complete", func(t *testing.T) {
		ctx, db, f := newResponsibilityFacade(t)
		request := calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "ungated-responsibility", Spec: responsibilitySpec()}
		created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), request)
		require.NoError(t, err)
		occurrences, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		require.NotEmpty(t, occurrences)
		setCalendarNamedTestGate(t, db, responsibilityTestSpace, "example.product")
		_, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), request)
		require.ErrorIs(t, err, contract.ErrResponsibilityUnauthorized)
		_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{RequestID: "gated-complete", Ref: occurrences[0].Ref})
		require.ErrorIs(t, err, contract.ErrResponsibilityUnauthorized)
	})
}

func TestOrdinaryCalendarCrossSpaceConfirmationCannotWriteGatedOwnerOrGrant(t *testing.T) {
	for _, target := range []coretypes.SpaceID{bilateralOwnerSpaceID, bilateralPartySpaceID} {
		t.Run(string(target), func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			input := seedBilateralOffer(t, ctx, db)
			service := newTestFinancialAgreementService(db)
			party, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(input, bilateralPartySpaceID, bilateralConfirmPartyOp, 1))
			require.NoError(t, err)
			setCalendarNamedTestGate(t, db, target, "example.product")
			before, err := json.Marshal(getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, input.AgreementID))
			require.NoError(t, err)
			_, err = service.Confirm(ctx, bilateralOwnerUserID, confirmRequest(input, bilateralOwnerSpaceID, bilateralConfirmOwnerOp, party.Revision))
			require.Error(t, err)
			after, err := json.Marshal(getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, input.AgreementID))
			require.NoError(t, err)
			require.Equal(t, string(before), string(after))
			_, exists := getFinancialAgreementGrant(ctx, db, target, string(bilateralOwnerSpaceID), input.AgreementID)
			require.False(t, exists, "denied confirmation wrote a cross-space grant")
		})
	}
}

func TestOrdinaryCalendarSharedPublicWorkerRechecksGateOnRetry(t *testing.T) {
	f, db := newRecurringScheduleTestFacade(t)
	made, err := f.CreateRecurringHappening(context.Background(), rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("shared-retry"))
	require.NoError(t, err)
	retry := &recurringAuthRetryDB{DB: db, afterFirst: func() { setCalendarTestGate(t, db, "example.product") }}
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), retry), rsUser)
	before := ordinaryCalendarSnapshot(t, db, made.HappeningID)
	err = UpdateHappeningTexts(ctx, dto4calendarius.UpdateHappeningRequest{HappeningRequest: dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(rsSpace)}, HappeningID: made.HappeningID, HappeningType: dbo4calendarius.HappeningTypeRecurring}, Title: strPtr("rolled-back")})
	require.Error(t, err)
	require.Equal(t, 2, retry.attempts)
	require.Equal(t, before, ordinaryCalendarSnapshot(t, db, made.HappeningID))
}

func TestOrdinaryCalendarCounterpartyCannotConfirmGatedAgreementOwner(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(t.Context())
	input := seedBilateralOffer(t, ctx, db)
	before := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, input.AgreementID)
	setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, "example.product")
	// The caller legitimately owns the UNGATED counterpart, so the owner
	// policy must refuse independently of the caller-space membership check.
	request := confirmRequest(input, bilateralPartySpaceID, "gated-owner-party-confirm", 1)
	_, err := newTestFinancialAgreementService(db).Confirm(ctx, bilateralPartyUserID, request)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	require.Equal(t, before, getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, input.AgreementID))
	for _, target := range []coretypes.SpaceID{bilateralOwnerSpaceID, bilateralPartySpaceID} {
		_, exists := getFinancialAgreementGrant(ctx, db, target, string(bilateralOwnerSpaceID), input.AgreementID)
		require.False(t, exists, "denied owner policy must not mint either reporting grant")
	}
	operation := dbo4calendarius.NewFinancialAgreementOperationRecord(bilateralOwnerSpaceID, input.AgreementID, request.OperationID, new(dbo4calendarius.FinancialAgreementOperationDbo))
	exists, err := db.Exists(ctx, operation.Key())
	require.NoError(t, err)
	require.False(t, exists, "the refusal must not create a replay receipt")
	grantReads := 0
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		// Exercise the grant loader's independent owner boundary directly.
		// It must refuse BEFORE even querying the foreign grant records.
		guarded := confirmEdgeMockTx{ReadwriteTransaction: tx, failGetMulti: func([]record.Record) error { grantReads++; return nil }}
		_, err := loadFinancialAgreementGrantRecords(ctx, guarded, input.OwnerSpaceID, input.AgreementID, before.FinancialAgreementSnapshotDbo)
		return err
	})
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	require.Zero(t, grantReads)
	setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, "")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		grants, err := loadFinancialAgreementGrantRecords(ctx, tx, input.OwnerSpaceID, input.AgreementID, before.FinancialAgreementSnapshotDbo)
		require.NoError(t, err)
		require.Len(t, grants.targets, 2)
		require.Len(t, grants.records, 2)
		return nil
	}))
}

package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contractfacade "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
	"github.com/strongo/strongoapp/with"
)

type uncomparableDateTaskTransaction struct {
	dal.ReadwriteTransaction
	payload []byte
}

func TestSourceTaskTransactionIdentityRejectsUncomparableWrapper(t *testing.T) {
	// A struct containing an interface has a comparable type, but comparing its
	// values can still panic when that interface holds a provider with slices.
	wrapped := struct{ dal.ReadwriteTransaction }{
		ReadwriteTransaction: uncomparableDateTaskTransaction{payload: []byte{1}},
	}
	if sameSourceTaskTransaction(wrapped, wrapped) {
		t.Fatal("a value wrapper cannot establish transaction identity")
	}
	if !sameSourceTaskTransaction(&wrapped, &wrapped) {
		t.Fatal("the same pointer must preserve transaction identity")
	}
	other := wrapped
	if sameSourceTaskTransaction(&wrapped, &other) {
		t.Fatal("distinct transaction wrappers must not share identity")
	}
}

func linkedDateTaskRequest(operationID, dueDate string, revision int64, state calendariusmodels.SourceLinkedDateTaskState) calendariusmodels.MutateSourceLinkedDateTaskRequest {
	return calendariusmodels.MutateSourceLinkedDateTaskRequest{OperationID: operationID, ExpectedRevision: revision, Source: calendariusmodels.SourceLinkedDateTaskRef{Namespace: "debtus", OwnerSpaceID: string(pricesTestSpaceID), RecordID: "bill1", LineID: "guest-share"}, Title: "Pay electricity bill", DueDate: dueDate, State: state, ActionID: "open-source", ActionDisposition: calendariusmodels.SourceLinkedDateTaskNavigate, Related: []calendariusmodels.SourceLinkedDateTaskRelatedRef{{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill1"}, Role: "source"}}}
}

func TestSourceLinkedDateTaskRejectsOrdinaryHappeningMutation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()
	request := linkedDateTaskRequest("due-guard", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	var created calendariusmodels.SourceLinkedDateTaskMutation
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		prepared, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
		if err != nil {
			return err
		}
		created = prepared.Result()
		return prepared.Apply(ctx, tx)
	}); err != nil {
		t.Fatal(err)
	}

	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	err := dal4calendarius.RunHappeningSpaceWorker(userCtx, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  created.Task.HappeningID,
	}, func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		params.Happening.Data.Title = "forged rename"
		params.Happening.Record.MarkAsChanged()
		return nil
	})
	if err == nil {
		t.Fatal("ordinary mutation of source-linked task succeeded")
	}
	stored := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, created.Task.HappeningID)
	if err := db.Get(ctx, stored.Record); err != nil {
		t.Fatal(err)
	}
	if stored.Data.Title != request.Title {
		t.Fatalf("title changed despite rejected transaction: %q", stored.Data.Title)
	}
}

func TestSourceLinkedDateTaskCreateReplayRescheduleAndComplete(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()
	apply := func(request calendariusmodels.MutateSourceLinkedDateTaskRequest) calendariusmodels.SourceLinkedDateTaskMutation {
		var result calendariusmodels.SourceLinkedDateTaskMutation
		if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			prepared, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
			if err != nil {
				return err
			}
			result = prepared.Result()
			return prepared.Apply(ctx, tx)
		}); err != nil {
			t.Fatal(err)
		}
		return result
	}
	readDay := func(date string) *dbo4calendarius.CalendarDayDbo {
		day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date)
		require.NoError(t, db.Get(ctx, day.Record))
		return day.Data
	}
	created := apply(linkedDateTaskRequest("due-create", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive))
	require.Contains(t, readDay("2026-09-30").Singles, created.Task.HappeningID)

	if created.Task.Revision != 1 || created.Task.HappeningID == "" {
		t.Fatalf("created=%+v", created)
	}
	replayed := apply(linkedDateTaskRequest("due-create", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive))
	if replayed.Disposition != "replayed" || replayed.Task.HappeningID != created.Task.HappeningID {
		t.Fatalf("replayed=%+v", replayed)
	}
	// Simulate unrelated owner metadata added after creation. A source task
	// reschedule must retain it while reconciling only its own recorded refs.
	existing := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, created.Task.HappeningID)
	if err := db.Get(ctx, existing.Record); err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Data.AddRelationshipAndID(time.Now().UTC(), pricesTestUserID, pricesTestSpaceID, dbo4linkage.RelationshipItemRolesCommand{ItemRef: coretypes.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "friend"}, Add: &dbo4linkage.RolesCommand{RolesToItem: []string{"attendee"}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, existing.Record) }); err != nil {
		t.Fatal(err)
	}
	updated := apply(linkedDateTaskRequest("due-move", "2026-10-05", 1, calendariusmodels.SourceLinkedDateTaskActive))
	require.NotContains(t, readDay("2026-09-30").Singles, created.Task.HappeningID)
	require.Contains(t, readDay("2026-10-05").Singles, created.Task.HappeningID)

	if updated.Task.HappeningID != created.Task.HappeningID || updated.Task.Revision != 2 {
		t.Fatalf("updated=%+v", updated)
	}
	dbo := new(dbo4calendarius.HappeningDbo)
	if err := db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, created.Task.HappeningID), dbo)); err != nil {
		t.Fatal(err)
	}
	if len(dbo.Dates) != 1 || dbo.Dates[0] != "2026-10-05" || dbo.Slots[dbo4calendarius.SourceLinkedDateTaskSlotID].Start.Time != "" || dbo.Related["contactus"]["contacts"]["friend"] == nil {
		t.Fatalf("stored=%+v", dbo)
	}
	sourceLink := dbo.Related["debtus"]["sourceObligations"]["bill1"]
	if sourceLink.RolesOfItem["source"] == nil || sourceLink.RolesToItem["date-task"] == nil || sourceLink.RolesToItem["source"] != nil {
		t.Fatalf("source relationship direction is incorrect: %+v", sourceLink)
	}
	completed := apply(linkedDateTaskRequest("due-complete", "", 2, calendariusmodels.SourceLinkedDateTaskCompleted))
	require.NotContains(t, readDay("2026-10-05").Singles, created.Task.HappeningID)

	if completed.Task.Revision != 3 {
		t.Fatalf("completed=%+v", completed)
	}
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, created.Task.HappeningID)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatal(err)
	}
	if entry.Data.Status != dbo4calendarius.HappeningStatusArchived || len(entry.Data.Dates) != 1 || entry.Data.Dates[0] != "2026-10-05" || entry.Data.Slots[dbo4calendarius.SourceLinkedDateTaskSlotID] == nil {
		t.Fatalf("completed dbo=%+v", entry.Data)
	}
}

func TestPreparedSourceLinkedDateTaskMutationIsOneShot(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		prepared, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, linkedDateTaskRequest("due-one-shot", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive))
		if err != nil {
			return err
		}
		if err := prepared.Apply(ctx, tx); err != nil {
			return err
		}
		if err := prepared.Apply(ctx, tx); err == nil {
			return errors.New("second apply unexpectedly succeeded")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSourceLinkedDateTaskRequiresCurrentMembershipBeforeReplay(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()
	request := linkedDateTaskRequest("due-auth", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
		if err != nil {
			return err
		}
		return p.Apply(ctx, tx)
	}); err != nil {
		t.Fatal(err)
	}
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	if err := db.Get(ctx, space.Record); err != nil {
		t.Fatal(err)
	}
	space.Data.UserIDs = nil
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
		return err
	})
	if err == nil || !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("replay after removal err=%v", err)
	}
}

type mockDateTaskTx struct {
	dal.ReadwriteTransaction
	getMultiCount      int
	failGetMultiAfter  int
	failInsert         bool
	failRevisionInsert bool
	failSet            bool
}

func (m *mockDateTaskTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	m.getMultiCount++
	if m.failGetMultiAfter > 0 && m.getMultiCount >= m.failGetMultiAfter {
		return errors.New("simulated get multi error")
	}
	return m.ReadwriteTransaction.GetMulti(ctx, records)
}

func (m *mockDateTaskTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	if m.failInsert && record.Key().Collection() == happeningsCollection {
		return errors.New("simulated insert error")
	}
	if m.failRevisionInsert && record.Key().Collection() == "linkedDateTaskRevisions" {
		return errors.New("simulated revision insert error")
	}
	return m.ReadwriteTransaction.Insert(ctx, record, opts...)
}

func (m *mockDateTaskTx) Set(ctx context.Context, record dalrecord.Record) error {
	if m.failSet {
		return errors.New("simulated set error")
	}
	return m.ReadwriteTransaction.Set(ctx, record)
}

func TestPreparedSourceLinkedDateTaskMutation_ApplyErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)

	var nilPrepared *preparedSourceLinkedDateTaskMutation
	if err := nilPrepared.Apply(ctx, nil); err == nil || err.Error() != "source-linked date task plan is empty" {
		t.Fatalf("unexpected nil error: %v", err)
	}

	emptyPrepared := &preparedSourceLinkedDateTaskMutation{}
	if err := emptyPrepared.Apply(ctx, nil); err == nil || err.Error() != "source-linked date task plan is empty" {
		t.Fatalf("unexpected empty error: %v", err)
	}

	if sameSourceTaskTransaction(nil, nil) {
		t.Fatal("nil transactions should not be equal")
	}
	var dummyTx1, dummyTx2 uncomparableDateTaskTransaction
	if sameSourceTaskTransaction(dummyTx1, nil) || sameSourceTaskTransaction(nil, dummyTx2) {
		t.Fatal("nil check failed in sameSourceTaskTransaction")
	}

	tx1 := &mockDateTaskTx{}
	tx2 := &mockDateTaskTx{}
	prep := &preparedSourceLinkedDateTaskMutation{
		tx:    tx1,
		apply: func(context.Context, dal.ReadwriteTransaction) error { return nil },
	}
	if err := prep.Apply(ctx, tx2); err == nil || err.Error() != "source-linked date task plan must be applied to the transaction that prepared it" {
		t.Fatalf("unexpected mismatch tx error: %v", err)
	}
}

func TestPlanSourceLinkedDateTask_ValidationAndNilErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()

	req := linkedDateTaskRequest("due-test", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)

	// nil tx
	if _, err := provider.PlanSourceLinkedDateTask(ctx, nil, pricesTestUserID, req); err == nil || err.Error() != "transaction and actorUserID are required" {
		t.Fatalf("expected tx required error, got: %v", err)
	}

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		// empty actorUserID
		if _, err := provider.PlanSourceLinkedDateTask(ctx, tx, "", req); err == nil || err.Error() != "transaction and actorUserID are required" {
			t.Fatalf("expected actorUserID required error, got: %v", err)
		}

		// invalid request
		if _, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, calendariusmodels.MutateSourceLinkedDateTaskRequest{}); err == nil {
			t.Fatal("expected request validation error")
		}
		return nil
	})
}

func TestPlanSourceLinkedDateTask_SortSliceMultipleRelated(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()

	req := linkedDateTaskRequest("due-sort", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	req.Related = []calendariusmodels.SourceLinkedDateTaskRelatedRef{
		{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill2"}, Role: "role-b"},
		{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill1"}, Role: "role-z"},
		{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill3"}, Role: "role-a"},
	}

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		prep, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err != nil {
			return err
		}
		return prep.Apply(ctx, tx)
	}); err != nil {
		t.Fatal(err)
	}

	tieReq := req
	tieReq.Related = []calendariusmodels.SourceLinkedDateTaskRelatedRef{
		{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill1"}, Role: "role-z"},
		{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill1"}, Role: "role-a"},
	}
	_, _ = sourceLinkedDateTaskFingerprint(tieReq)
}

func TestPlanSourceLinkedDateTask_ReceiptConflicts(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()

	req := linkedDateTaskRequest("due-conflict", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	receiptID := sourceLinkedDateTaskReceiptID(req.Source, pricesTestUserID, req.OperationID)

	// Seed receipt with different fingerprint
	badReceipt := &dbo4calendarius.SourceLinkedDateTaskReceiptDbo{
		Fingerprint: "diff-fp",
		Mutation:    calendariusmodels.SourceLinkedDateTaskMutation{Task: calendariusmodels.SourceLinkedDateTask{Source: req.Source}},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(pricesTestSpaceID, receiptID), badReceipt))
	}); err != nil {
		t.Fatal(err)
	}

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err == nil || !strings.Contains(err.Error(), "source-linked date task operation conflict") {
			t.Fatalf("expected conflict error, got: %v", err)
		}
		return nil
	})

	// Seed receipt with matching fingerprint but different source
	fp, _ := sourceLinkedDateTaskFingerprint(req)
	diffSource := req.Source
	diffSource.RecordID = "other-record"
	badReceipt.Fingerprint = fp
	badReceipt.Mutation.Task.Source = diffSource
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(pricesTestSpaceID, receiptID), badReceipt))
	}); err != nil {
		t.Fatal(err)
	}

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err == nil || !strings.Contains(err.Error(), "source-linked date task operation conflict") {
			t.Fatalf("expected conflict error for source mismatch, got: %v", err)
		}
		return nil
	})
}

func TestPlanSourceLinkedDateTask_IdentityCollisionAndRevisionConflict(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()

	req := linkedDateTaskRequest("due-collision", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	_, happeningID := sourceLinkedDateTaskFingerprint(req)

	// Happening exists but SourceLinkedDateTask is nil
	hap := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, happeningID)
	hap.Data.Title = "Existing Title"
	hap.Data.Status = dbo4calendarius.HappeningStatusActive
	hap.Data.Type = dbo4calendarius.HappeningTypeSingle
	hap.Data.Kind = dbo4calendarius.HappeningKindTask
	hap.Data.Dates = []string{"2026-09-30"}
	hap.Data.UserIDs = []string{pricesTestUserID}
	hap.Data.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	hap.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"slot1": {
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2026-09-30", Time: "10:00"},
					End:   dbo4calendarius.DateTime{Date: "2026-09-30", Time: "11:00"},
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		},
	}
	hapRecord := hap.Record
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, hapRecord)
	}); err != nil {
		t.Fatal(err)
	}

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err == nil || !strings.Contains(err.Error(), "source-linked date task identity collision") {
			t.Fatalf("expected identity collision error, got: %v", err)
		}
		return nil
	})

	// Happening exists but SourceLinkedDateTask.Source is different
	diffHap := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindTask,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Existing Title",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				dbo4calendarius.SourceLinkedDateTaskSlotID: {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2026-09-30"}},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				},
			},
			SourceLinkedDateTask: &dbo4calendarius.SourceLinkedDateTaskDbo{
				Source:   calendariusmodels.SourceLinkedDateTaskRef{Namespace: "other", OwnerSpaceID: string(pricesTestSpaceID), RecordID: "rec", LineID: "line"},
				Revision: 1,
				Related: []calendariusmodels.SourceLinkedDateTaskRelatedRef{
					{ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill1"}, Role: "source"},
				},
			},
		},
		DatesFields: with.DatesFields{
			Dates: []string{"2026-09-30"},
		},
	}
	diffHap.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	diffHap.UserIDs = []string{pricesTestUserID}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), diffHap))
	}); err != nil {
		t.Fatal(err)
	}

	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err == nil || !strings.Contains(err.Error(), "source-linked date task identity collision") {
			t.Fatalf("expected identity collision error for different source, got: %v", err)
		}
		return nil
	})

	// Revision conflict: current is 1, expected is 5
	diffHap.SourceLinkedDateTask.Source = req.Source
	diffHap.SourceLinkedDateTask.Revision = 1
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), diffHap))
	}); err != nil {
		t.Fatal(err)
	}

	reqBadRev := req
	reqBadRev.ExpectedRevision = 5
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, reqBadRev)
		if err == nil || !strings.Contains(err.Error(), "source-linked date task revision conflict: expected 5, current 1") {
			t.Fatalf("expected revision conflict, got: %v", err)
		}
		return nil
	})

	// after.Validate() failure when current revision == MaxSafeInteger
	diffHap.SourceLinkedDateTask.Revision = calendariusmodels.SourceLinkedDateTaskMaxSafeInteger
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), diffHap))
	}); err != nil {
		t.Fatal(err)
	}
	reqMaxRev := req
	reqMaxRev.ExpectedRevision = calendariusmodels.SourceLinkedDateTaskMaxSafeInteger
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, reqMaxRev)
		if err == nil {
			t.Fatal("expected after.Validate() error for revision exceeding max safe int")
		}
		return nil
	})
}

func TestPlanSourceLinkedDateTask_BuildDboErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)

	req := linkedDateTaskRequest("due-build-err", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	_, happeningID := sourceLinkedDateTaskFingerprint(req)

	// Test oldManagedRelated failure: corrupt itemRef in existing.SourceLinkedDateTask.Related
	badExisting := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindTask,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Existing Title",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				dbo4calendarius.SourceLinkedDateTaskSlotID: {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2026-09-30"}},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				},
			},
			SourceLinkedDateTask: &dbo4calendarius.SourceLinkedDateTaskDbo{
				Source:   req.Source,
				Revision: 0,
				Related: []calendariusmodels.SourceLinkedDateTaskRelatedRef{
					{ItemRef: coretypes.ItemRef{ExtID: "invalid space"}, Role: "bad"},
				},
			},
		},
		DatesFields: with.DatesFields{
			Dates: []string{"2026-09-30"},
		},
	}
	// Bypass Validate() by writing directly if possible or setting badRelated in memory
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		// Call buildSourceLinkedDateTaskDbo directly with bad existing
		params := &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: &dal4spaceus.SpaceWorkerParams{
				Space: dbo4spaceus.NewSpaceEntry(pricesTestSpaceID),
			},
		}
		task := calendariusmodels.SourceLinkedDateTask{
			HappeningID: happeningID,
			Revision:    1,
			Source:      req.Source,
			Title:       "Test",
			DueDate:     "2026-09-30",
			State:       calendariusmodels.SourceLinkedDateTaskActive,
		}
		_, err := buildSourceLinkedDateTaskDbo(params, pricesTestUserID, time.Now().UTC(), task, req.Related, badExisting)
		if err == nil {
			t.Fatal("expected build error due to corrupt oldManagedRelated")
		}
		return nil
	})

	// Test next.Validate() failure: existing with invalid Levels
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		badLevelsExisting := &dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type:   dbo4calendarius.HappeningTypeSingle,
				Kind:   dbo4calendarius.HappeningKindTask,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Existing Title",
				Levels: []string{" leading-space"},
				SourceLinkedDateTask: &dbo4calendarius.SourceLinkedDateTaskDbo{
					Source:   req.Source,
					Revision: 0,
				},
			},
			DatesFields: with.DatesFields{
				Dates: []string{"2026-09-30"},
			},
		}
		params := &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: &dal4spaceus.SpaceWorkerParams{
				Space: dbo4spaceus.NewSpaceEntry(pricesTestSpaceID),
			},
		}
		task := calendariusmodels.SourceLinkedDateTask{
			HappeningID: happeningID,
			Revision:    1,
			Source:      req.Source,
			Title:       "Test",
			DueDate:     "2026-09-30",
			State:       calendariusmodels.SourceLinkedDateTaskActive,
		}
		_, err := buildSourceLinkedDateTaskDbo(params, pricesTestUserID, time.Now().UTC(), task, req.Related, badLevelsExisting)
		if err == nil {
			t.Fatal("expected build error due to invalid Levels in existing")
		}
		return nil
	})

	// Direct test of buildSourceLinkedDateTaskDbo with invalid related ref to cover line 219
	params := &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
		SpaceWorkerParams: &dal4spaceus.SpaceWorkerParams{
			Space: dbo4spaceus.NewSpaceEntry(pricesTestSpaceID),
		},
	}
	task := calendariusmodels.SourceLinkedDateTask{
		HappeningID: happeningID,
		Revision:    1,
		Source:      req.Source,
		Title:       "Test",
		DueDate:     "2026-09-30",
		State:       calendariusmodels.SourceLinkedDateTaskActive,
	}
	invalidRelated := []calendariusmodels.SourceLinkedDateTaskRelatedRef{
		{ItemRef: coretypes.ItemRef{ExtID: "invalid space in ext"}, Role: "role"},
	}
	if _, err := buildSourceLinkedDateTaskDbo(params, pricesTestUserID, time.Now().UTC(), task, invalidRelated, nil); err == nil {
		t.Fatal("expected build error with invalid related ref")
	}

	// Trigger buildErr inside PlanSourceLinkedDateTask
	provider := NewSourceLinkedDateTaskProvider()
	badLevelsDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindTask,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Existing Title",
			Levels: []string{" leading-space"},
			SourceLinkedDateTask: &dbo4calendarius.SourceLinkedDateTaskDbo{
				Source:   req.Source,
				Revision: 0,
			},
		},
		DatesFields: with.DatesFields{
			Dates: []string{"2026-09-30"},
		},
	}
	badLevelsDbo.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	badLevelsDbo.UserIDs = []string{pricesTestUserID}
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), badLevelsDbo))
	})
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err == nil {
			t.Fatal("expected build error in PlanSourceLinkedDateTask")
		}
		return nil
	})
}

func TestPlanSourceLinkedDateTask_TxErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()

	req := linkedDateTaskRequest("due-tx-err", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)

	// 1. failGetMultiAfter 2 in PlanSourceLinkedDateTask (space loads on 1st call, worker params.GetRecords fails on 2nd)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mtx := &mockDateTaskTx{ReadwriteTransaction: tx, failGetMultiAfter: 2}
		_, err := provider.PlanSourceLinkedDateTask(ctx, mtx, pricesTestUserID, req)
		if err == nil || !strings.Contains(err.Error(), "simulated get multi error") {
			t.Fatalf("expected get multi error, got: %v", err)
		}
		return nil
	})

	// 2. failInsert for happening in Apply
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mtx := &mockDateTaskTx{ReadwriteTransaction: tx}
		prep, err := provider.PlanSourceLinkedDateTask(ctx, mtx, pricesTestUserID, req)
		if err != nil {
			t.Fatal(err)
		}
		mtx.failInsert = true
		if err := prep.Apply(ctx, mtx); err == nil || err.Error() != "simulated insert error" {
			t.Fatalf("expected insert error, got: %v", err)
		}
		return nil
	})

	// 3. failRevisionInsert in Apply
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mtx := &mockDateTaskTx{ReadwriteTransaction: tx}
		prep, err := provider.PlanSourceLinkedDateTask(ctx, mtx, pricesTestUserID, req)
		if err != nil {
			t.Fatal(err)
		}
		mtx.failRevisionInsert = true
		if err := prep.Apply(ctx, mtx); err == nil || err.Error() != "simulated revision insert error" {
			t.Fatalf("expected revision insert error, got: %v", err)
		}
		return nil
	})

	// 4. failSet in Apply (when happening already exists)
	var prep contractfacade.PreparedSourceLinkedDateTaskMutation
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, req)
		if err != nil {
			return err
		}
		return p.Apply(ctx, tx)
	})

	// Now update it with failSet
	req2 := linkedDateTaskRequest("due-tx-err-2", "2026-10-01", 1, calendariusmodels.SourceLinkedDateTaskActive)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mtx := &mockDateTaskTx{ReadwriteTransaction: tx}
		var err error
		prep, err = provider.PlanSourceLinkedDateTask(ctx, mtx, pricesTestUserID, req2)
		if err != nil {
			t.Fatal(err)
		}
		mtx.failSet = true
		if err := prep.Apply(ctx, mtx); err == nil || err.Error() != "simulated set error" {
			t.Fatalf("expected set error, got: %v", err)
		}
		return nil
	})
}

func TestSourceLinkedDateTaskRefusesGatedHomeBeforeCreateReplayOrUpdate(t *testing.T) {
	for _, action := range []string{"create", "replay", "update"} {
		t.Run(action, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			provider := NewSourceLinkedDateTaskProvider()
			original := linkedDateTaskRequest("gated-original", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
			apply := func(request calendariusmodels.MutateSourceLinkedDateTaskRequest) error {
				return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					plan, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
					if err != nil {
						if plan != nil {
							t.Fatal("refusal returned an applicable plan")
						}
						return err
					}
					return plan.Apply(ctx, tx)
				})
			}
			request := original
			if action != "create" {
				if err := apply(original); err != nil {
					t.Fatal("ordinary ungated creation failed", err)
				}
			}
			if action == "update" {
				request.OperationID = "gated-update"
				request.ExpectedRevision = 1
				request.DueDate = "2026-10-05"
			}
			_, happeningID := sourceLinkedDateTaskFingerprint(request)
			rows := []dalrecord.Record{
				dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), new(dbo4calendarius.HappeningDbo)),
				dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskRevisionKey(pricesTestSpaceID, happeningID, 1), new(dbo4calendarius.SourceLinkedDateTaskRevisionDbo)),
				dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskRevisionKey(pricesTestSpaceID, happeningID, 2), new(dbo4calendarius.SourceLinkedDateTaskRevisionDbo)),
				dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(pricesTestSpaceID, sourceLinkedDateTaskReceiptID(original.Source, pricesTestUserID, original.OperationID)), new(dbo4calendarius.SourceLinkedDateTaskReceiptDbo)),
				dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(pricesTestSpaceID, sourceLinkedDateTaskReceiptID(request.Source, pricesTestUserID, request.OperationID)), new(dbo4calendarius.SourceLinkedDateTaskReceiptDbo)),
			}
			snapshot := func() string {
				t.Helper()
				values := make([]any, len(rows))
				for i, row := range rows {
					if err := db.Get(ctx, row); err != nil {
						if !dalrecord.IsNotFound(err) {
							t.Fatal(err)
						}
					} else {
						values[i] = row.Data()
					}
				}
				raw, err := json.Marshal(values)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			setCalendarNamedTestGate(t, db, pricesTestSpaceID, "example.product")
			before := snapshot()
			if err := apply(request); !errors.Is(err, facade.ErrUnauthorized) {
				t.Fatal("gated source-linked write or replay admitted", action, err)
			}
			if after := snapshot(); after != before {
				t.Fatal("refusal changed happening/revision/receipt", before, after)
			}
			// Removing the gate permits the same ordinary request; no owner exemption
			// or alternative authority route is introduced for this source provider.
			setCalendarNamedTestGate(t, db, pricesTestSpaceID, "")
			if err := apply(request); err != nil {
				t.Fatal("ordinary ungated request refused", err)
			}
		})
	}
}

func TestSourceLinkedDateTaskRechecksGateOnCallerTransactionRetry(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	provider := NewSourceLinkedDateTaskProvider()
	request := linkedDateTaskRequest("gated-retry", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	wrapped := &recurringAuthRetryDB{DB: db, afterFirst: func() { setCalendarNamedTestGate(t, db, pricesTestSpaceID, "example.product") }}
	err := wrapped.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		plan, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
		if err != nil {
			return err
		}
		return plan.Apply(ctx, tx)
	})
	if !errors.Is(err, facade.ErrUnauthorized) || wrapped.attempts != 2 {
		t.Fatal("retry did not use current caller-TX gate", wrapped.attempts, err)
	}
	_, id := sourceLinkedDateTaskFingerprint(request)
	for _, key := range []*dalrecord.Key{
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, id),
		dbo4calendarius.NewSourceLinkedDateTaskRevisionKey(pricesTestSpaceID, id, 1),
		dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(pricesTestSpaceID, sourceLinkedDateTaskReceiptID(request.Source, pricesTestUserID, request.OperationID)),
	} {
		if err := db.Get(ctx, dalrecord.NewRecordWithData(key, new(map[string]any))); !dalrecord.IsNotFound(err) {
			t.Fatal("aborted/refused attempt persisted a record", key, err)
		}
	}
}

package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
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
	created := apply(linkedDateTaskRequest("due-create", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive))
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

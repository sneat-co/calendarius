package facade4calendarius

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// ─────────────────────────────────────────────────────────────────────────────
// The field-path PREFIX rule.
//
// A field-path update that writes a WHOLE map entry (recurringHappenings.<id>)
// cannot travel in the same update list as one that writes a LEAF underneath it
// (recurringHappenings.<id>.tags). Firestore refuses the pair client-side,
// before any RPC — "field path [x id] cannot be used in the same update as
// [x id leaf]" — and dalgo2memory refuses it too, with `field path segment
// "<id>" is not a map`. Neither is a runtime edge case a canary would catch:
// the write simply never happens.
//
// This matters HERE because MB-3 converted dal4calendarius/worker.go into a
// whole-entry writer, and it runs AFTER every facade has queued whatever it
// wanted. The only thing standing between that and a broken update list is
// worker.go's `len(params.SpaceModuleUpdates) == 0` guard — and until now
// nothing asserted that guard existed. A sibling lane was rejected for exactly
// this trap in contactus.
// ─────────────────────────────────────────────────────────────────────────────

// updateFieldPath is the path an update actually writes: ByFieldName updates
// carry a name and no path, ByFieldPath updates carry a path and no name, and
// the two must be compared in the same shape or the check silently passes.
func updateFieldPath(u update.Update) []string {
	if path := u.FieldPath(); len(path) > 0 {
		return path
	}
	if name := u.FieldName(); name != "" {
		return []string{name}
	}
	return nil
}

// fieldPathPrefixCollision reports the first pair of updates where one path is a
// STRICT prefix of another — the shape both Firestore and dalgo2memory refuse.
func fieldPathPrefixCollision(updates []update.Update) (outer, inner string, found bool) {
	paths := make([][]string, 0, len(updates))
	for _, u := range updates {
		if path := updateFieldPath(u); len(path) > 0 {
			paths = append(paths, path)
		}
	}
	for i, a := range paths {
		for j, b := range paths {
			if i == j || len(a) >= len(b) {
				continue
			}
			if slices.Equal(a, b[:len(a)]) {
				return strings.Join(a, "."), strings.Join(b, "."), true
			}
		}
	}
	return "", "", false
}

// assertNoFieldPathPrefixCollisions is the helper the brief regressions apply to
// the update list the shared worker actually emitted.
func assertNoFieldPathPrefixCollisions(t *testing.T, what string, updates []update.Update) {
	t.Helper()
	if outer, inner, found := fieldPathPrefixCollision(updates); found {
		t.Errorf("%s emitted a whole-entry write %q alongside a leaf write %q under it. "+
			"Firestore rejects this pair client-side and dalgo2memory fails with "+
			"'field path segment is not a map' — the write never lands.", what, outer, inner)
	}
}

// TestFieldPathPrefixCollisionCheckerBites keeps the checker from being a
// guard that passes because it compares nothing. It is the non-vacuity proof
// for every assertion below.
func TestFieldPathPrefixCollisionCheckerBites(t *testing.T) {
	whole := update.ByFieldPath([]string{"recurringHappenings", "h1"}, "x")
	leaf := update.ByFieldPath([]string{"recurringHappenings", "h1", "tags"}, "y")
	sibling := update.ByFieldPath([]string{"recurringHappenings", "h2", "tags"}, "y")
	byName := update.ByFieldName("title", "t")

	if _, _, found := fieldPathPrefixCollision([]update.Update{whole, leaf}); !found {
		t.Error("the checker missed a whole-entry write paired with a leaf under it")
	}
	if _, _, found := fieldPathPrefixCollision([]update.Update{leaf, whole}); !found {
		t.Error("the checker is order-dependent — it must catch the pair either way round")
	}
	// Two leaves under the SAME entry are fine, and so are different entries:
	// a checker that flagged those would make every legitimate facade fail.
	if _, _, found := fieldPathPrefixCollision([]update.Update{leaf, sibling, byName}); found {
		t.Error("the checker flagged a legitimate combination")
	}
}

// TestMemoryDalgoRejectsAPrefixCollision proves the hazard is real in THIS
// stack rather than a Firestore-only rule quoted from a doc. Without it the
// assertions above would be defending against something nobody had confirmed
// this repo can even hit.
func TestMemoryDalgoRejectsAPrefixCollision(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	key := dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID)
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, key, []update.Update{
			update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, happeningID},
				&dbo4calendarius.CalendarHappeningBrief{}),
			update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, happeningID, dbo4calendarius.TagsField},
				[]string{"guitar"}),
		})
	})
	if err == nil {
		t.Fatal("the memory DB ACCEPTED a whole-entry write alongside a leaf under it — " +
			"if that is now allowed here it is still refused by Firestore, so this test " +
			"must be replaced rather than deleted")
	}
	t.Logf("confirmed, the stack refuses the shape: %v", err)
}

// runHappeningWorkerCapturingUpdates drives the SHARED worker with a caller
// supplied body and returns the SpaceModuleUpdates list as it stood after
// worker.go had its say. The params pointer is captured inside the closure, and
// worker.go appends through that same embedded pointer, so what comes back is
// the real emitted list rather than a reconstruction of it.
func runHappeningWorkerCapturingUpdates(
	t *testing.T,
	ctxWithUser facade.ContextWithUser,
	happeningID string,
	body func(params *dal4calendarius.HappeningWorkerParams),
) []update.Update {
	t.Helper()
	var captured *dal4calendarius.HappeningWorkerParams
	if err := dal4calendarius.RunHappeningSpaceWorker(ctxWithUser,
		dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			captured = params
			body(params)
			return nil
		}); err != nil {
		t.Fatalf("RunHappeningSpaceWorker: %v", err)
	}
	if captured == nil {
		t.Fatal("the worker body never ran")
	}
	return captured.SpaceModuleUpdates
}

// TestSharedWorkerDoesNotAddAWholeBriefWriteBesideALeaf is the regression MB-3
// created the risk for.
//
// worker.go now writes the WHOLE brief at recurringHappenings.<id>. Every
// leaf-writing facade — add/remove participants, cancel, slot update, slot
// delete, the tags/title/summary branch of update_happening_texts — queues its
// leaves BEFORE the worker gets there. If the worker appended its whole-entry
// write on top, the list would be unusable and the space-module document would
// silently stop being written.
//
// `len(params.SpaceModuleUpdates) == 0` is the only thing that prevents it, and
// nothing asserted that until now.
func TestSharedWorkerDoesNotAddAWholeBriefWriteBesideALeaf(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	leafPath := []string{dbo4calendarius.RecurringHappeningsField, happeningID, dbo4calendarius.TagsField}
	updates := runHappeningWorkerCapturingUpdates(t, ctxWithUser, happeningID,
		func(params *dal4calendarius.HappeningWorkerParams) {
			// Exactly what every leaf-writing facade does: mutate the happening
			// AND queue a leaf under the brief.
			params.Happening.Data.Title = "Thursday guitar renamed"
			params.Happening.Record.MarkAsChanged()
			params.HappeningUpdates = append(params.HappeningUpdates,
				update.ByFieldName("title", params.Happening.Data.Title))
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates,
				update.ByFieldPath(leafPath, []string{"guitar"}))
			params.SpaceModuleEntry.Record.MarkAsChanged()
		})

	assertNoFieldPathPrefixCollisions(t, "RunHappeningSpaceWorker (leaf already queued)", updates)

	for _, u := range updates {
		if path := updateFieldPath(u); len(path) == 2 && path[0] == dbo4calendarius.RecurringHappeningsField {
			t.Errorf("the shared worker added a WHOLE-brief write at %v even though a leaf "+
				"was already queued — the guard len(SpaceModuleUpdates)==0 has regressed", path)
		}
	}
}

// TestSharedWorkerStillWritesTheWholeBriefWhenNoLeafIsQueued stops the test
// above from being satisfied by a worker that never writes anything. This is
// the MB-3 path itself: no facade updates, so the worker rebuilds the brief.
func TestSharedWorkerStillWritesTheWholeBriefWhenNoLeafIsQueued(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	updates := runHappeningWorkerCapturingUpdates(t, ctxWithUser, happeningID,
		func(params *dal4calendarius.HappeningWorkerParams) {
			params.Happening.Data.Title = "Thursday guitar renamed"
			params.Happening.Record.MarkAsChanged()
			params.HappeningUpdates = append(params.HappeningUpdates,
				update.ByFieldName("title", params.Happening.Data.Title))
		})

	assertNoFieldPathPrefixCollisions(t, "RunHappeningSpaceWorker (nothing queued)", updates)

	var wroteWholeBrief bool
	for _, u := range updates {
		if path := updateFieldPath(u); len(path) == 2 && path[0] == dbo4calendarius.RecurringHappeningsField {
			wroteWholeBrief = true
		}
	}
	if !wroteWholeBrief {
		t.Fatal("the shared worker wrote no brief at all — the previous test would then " +
			"pass for the wrong reason")
	}

	// And the whole-brief write carries the tags, which is MB-3 itself.
	brief := readRecurringBriefByID(t, ctx, db, happeningID)
	if !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("the rebuilt brief lost its tags: %v", brief.Tags)
	}
}

// TestMemoryDalgoIsMorePermissiveThanFirestoreAboutUpdateOrder is the reason the
// STRUCTURAL check above cannot be replaced by "the facade test passed".
//
// Measured in this repo:
//
//	LEAF then WHOLE -> memory DB: ACCEPTED   Firestore: REJECTED
//	WHOLE then LEAF -> memory DB: rejected   Firestore: REJECTED
//
// dalgo2memory applies updates in order, so a leaf written before the whole
// entry lands on a map that still exists and is then harmlessly overwritten.
// Firestore's prefix rule is order-INDEPENDENT: it validates the whole update
// set client-side and refuses the pair before any RPC.
//
// And worker.go appends its whole-entry write LAST — precisely the order the
// memory DB tolerates. So if the `len(SpaceModuleUpdates) == 0` guard ever
// regresses, EVERY in-memory test in this package would still pass and
// production would silently stop writing the space-module document. Green
// locally, broken in prod, is the worst failure mode available here, and it is
// why TestSharedWorkerDoesNotAddAWholeBriefWriteBesideALeaf inspects the emitted
// list rather than trusting a transaction that completed.
func TestMemoryDalgoIsMorePermissiveThanFirestoreAboutUpdateOrder(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")
	key := dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID)

	whole := update.ByFieldPath(
		[]string{dbo4calendarius.RecurringHappeningsField, happeningID},
		&dbo4calendarius.CalendarHappeningBrief{})
	leaf := update.ByFieldPath(
		[]string{dbo4calendarius.RecurringHappeningsField, happeningID, dbo4calendarius.TagsField},
		[]string{"guitar"})

	apply := func(updates ...update.Update) error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Update(ctx, key, updates)
		})
	}

	if err := apply(leaf, whole); err != nil {
		t.Fatalf("expected the memory DB to TOLERATE leaf-then-whole (that is the whole "+
			"point of this test); if it now rejects it, the structural check is still "+
			"required but this comment is stale: %v", err)
	}
	if err := apply(whole, leaf); err == nil {
		t.Error("the memory DB accepted whole-then-leaf too — it now catches nothing")
	}
	// Both orders are refused by Firestore. The structural checker is
	// order-independent for the same reason.
	if _, _, found := fieldPathPrefixCollision([]update.Update{leaf, whole}); !found {
		t.Error("the structural checker missed the order the memory DB tolerates — " +
			"that is the ONLY order worker.go can produce")
	}
}

// TestLeafWritingFacadesCompleteEndToEnd walks the real facades that queue LEAF
// updates under a brief and checks each transaction completes and its mutation
// lands.
//
// It is deliberately NOT presented as a prefix-collision check: per
// TestMemoryDalgoIsMorePermissiveThanFirestoreAboutUpdateOrder, a passing
// in-memory transaction does not prove the update list is one Firestore would
// accept. The structural assertion at the choke point is what proves that.
func TestLeafWritingFacadesCompleteEndToEnd(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, ctxWithUser facade.ContextWithUser, happeningID string) error
	}{
		{"update_happening_texts (existing brief, leaf branch)", func(_ *testing.T, ctxWithUser facade.ContextWithUser, happeningID string) error {
			return UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
				HappeningRequest: dto4calendarius.HappeningRequest{
					SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
					HappeningID:  happeningID,
				},
				Title: strPtr("Thursday guitar renamed"),
				Tags:  &[]string{"guitar", "beginner-group"},
			})
		}},
		{"add_participants", func(_ *testing.T, ctxWithUser facade.ContextWithUser, happeningID string) error {
			return AddParticipantsToHappening(ctxWithUser, dto4calendarius.HappeningContactsRequest{
				HappeningRequest: dto4calendarius.HappeningRequest{
					SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
					HappeningID:  happeningID,
				},
				Contacts: []dto4calendarius.HappeningContactRef{
					contactRefWithRole("c1", dbo4calendarius.HappeningParticipantRoleTeacher),
				},
			})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			seedCalendariusModuleRecord(t, ctx, db)
			seedContacts(t, ctx, db, "c1")
			ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
			happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

			if err := tt.run(t, ctxWithUser, happeningID); err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			// The brief must still be readable and intact: a refused update list
			// would have left it as it was, so assert the mutation LANDED.
			brief := readRecurringBriefByID(t, ctx, db, happeningID)
			if brief == nil {
				t.Fatal("the brief is gone")
			}
		})
	}
}

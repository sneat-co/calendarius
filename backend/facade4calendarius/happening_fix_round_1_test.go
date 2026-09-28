package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/validation"
)

// strPtr is the &"literal" Go will not let you write. Summary and Description
// are pointers so ABSENT can mean "leave the stored text alone" — see the DTO.
func strPtr(s string) *string { return &s }

func relatedContactWithRoles(contactID string, rolesOfItem ...string) dbo4linkage.RelatedModules {
	roles := make(dbo4linkage.RelationshipRoles, len(rolesOfItem))
	for _, role := range rolesOfItem {
		roles[role] = &dbo4linkage.RelationshipRole{}
	}
	return dbo4linkage.RelatedModules{
		dbo4calendarius.ParticipantRolesModuleID: dbo4linkage.RelatedCollections{
			dbo4calendarius.ParticipantRolesCollectionID: dbo4linkage.RelatedItems{
				contactID: &dbo4linkage.RelatedItem{RolesOfItem: roles},
			},
		},
	}
}

func createHappeningWithRelated(
	ctxWithUser facade.ContextWithUser,
	related dbo4linkage.RelatedModules,
) (dto4calendarius.CreateHappeningResponse, error) {
	brief := recurringHappeningBriefWithTags()
	brief.Related = related
	return CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
}

// ─── MB-1: the closed vocabulary is enforced on EVERY caller-supplied path ───

// TestCreateHappeningRejectsUnknownRoleInRelated is the probe that rejected this
// PR. `add_participants` refused an unknown role; `create_happening` copied the
// caller's whole related map into the record, so the "closed" vocabulary stored
// [Teacher owner principal] — including `owner`, the authorization word the
// vocabulary rejected SpaceMemberRole for allowing.
func TestCreateHappeningRejectsUnknownRoleInRelated(t *testing.T) {
	for _, role := range []string{"owner", "principal", "student", "event-attendee"} {
		t.Run(role, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			seedCalendariusModuleRecord(t, ctx, db)
			seedContacts(t, ctx, db, "c1")
			ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

			_, err := createHappeningWithRelated(ctxWithUser, relatedContactWithRoles("c1", role))
			if err == nil {
				t.Fatalf("create_happening accepted unknown role %q", role)
			}
			// It must be the caller's error, not the server's: a 500 here would
			// be the same wrong answer the participant DTO documents.
			if !validation.IsBadRequestError(err) {
				t.Errorf("unknown role %q gave a non-400 error: %v", role, err)
			}
		})
	}
}

// TestCreateHappeningRejectsCaseVariantRole: roles are NOT normalised the way
// tags are — "Teacher" is a different map key from "teacher" in storage, and
// silently repairing it would make the stored value differ from what was sent.
func TestCreateHappeningRejectsCaseVariantRole(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	for _, role := range []string{"Teacher", "TEACHER", " teacher"} {
		if _, err := createHappeningWithRelated(ctxWithUser, relatedContactWithRoles("c1", role)); err == nil {
			t.Errorf("create_happening accepted case/padding variant %q", role)
		} else if !validation.IsBadRequestError(err) {
			t.Errorf("variant %q gave a non-400 error: %v", role, err)
		}
	}
}

// TestCreateHappeningAcceptsKnownRolesInRelated: the guard must not break the
// legitimate case it exists to protect — a school creating a lesson with its
// teacher already attached, in one call.
func TestCreateHappeningAcceptsKnownRolesInRelated(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	response, err := createHappeningWithRelated(ctxWithUser,
		relatedContactWithRoles("c1", dbo4calendarius.HappeningParticipantRoleTeacher))
	if err != nil {
		t.Fatalf("create_happening refused a known role: %v", err)
	}
	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, response.ID), happening)
	if err = db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	item := happening.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID]["c1"]
	if item == nil {
		t.Fatalf("the contact link was not stored: %+v", happening.Related)
	}
	if item.RolesOfItem[dbo4calendarius.HappeningParticipantRoleTeacher] == nil {
		t.Errorf("teacher role was not stored, got %+v", item.RolesOfItem)
	}
}

// TestCreateHappeningRejectsRolesToItemOnAContactLink: rolesToItem on this link
// would be the HAPPENING's role toward the contact. calendarius defines no such
// vocabulary and writes none, so a caller-supplied one is unvalidatable data on
// a self-service route. Closing rolesOfItem and leaving this open would be the
// same half-closure the review caught between create and add_participants.
func TestCreateHappeningRejectsRolesToItemOnAContactLink(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	related := relatedContactWithRoles("c1", dbo4calendarius.HappeningParticipantRoleTeacher)
	related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID]["c1"].RolesToItem =
		dbo4linkage.RelationshipRoles{"employer": &dbo4linkage.RelationshipRole{}}

	if _, err := createHappeningWithRelated(ctxWithUser, related); err == nil {
		t.Fatal("create_happening accepted a caller-supplied rolesToItem")
	} else if !validation.IsBadRequestError(err) {
		t.Errorf("rolesToItem gave a non-400 error: %v", err)
	}
}

// TestCreateHappeningRejectsUnknownRoleOnASlot: a slot carries its own related
// map, and a slot's contact links are participants of that occurrence. A guard
// that covered only the happening-level map would leave the identical hole one
// level down — and add_slot/update_slot post exactly this shape.
func TestCreateHappeningRejectsUnknownRoleOnASlot(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := recurringHappeningBriefWithTags()
	brief.Slots["weekly"].Related = relatedContactWithRoles("c1", "owner")
	if _, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	}); err == nil {
		t.Fatal("create_happening accepted an unknown role on a slot's related map")
	} else if !validation.IsBadRequestError(err) {
		t.Errorf("unknown slot role gave a non-400 error: %v", err)
	}
}

// ─── MB-2: a tag-only update must not erase the texts ───

// TestUpdateHappeningTagsKeepsSummaryAndDescription is the probe that rejected
// this PR, as a permanent test.
//
// Summary and Description used to be plain strings documented as "always sent".
// They were not: this feature's own tag-save posts {spaceID, happeningID, title,
// tags}, so an absent key decoded to "" and the worker wrote "" over whatever
// the school had written. A teacher who typed "Bring your own guitar. Parents
// welcome." lost it by adding the tag `beginner-group`, with no warning and no
// undo — the participant-wipe defect one layer up.
func TestUpdateHappeningTagsKeepsSummaryAndDescription(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	const summary = "Weekly guitar lesson"
	const description = "Bring your own guitar. Parents welcome."

	brief := recurringHappeningBriefWithTags()
	brief.Summary = summary
	response, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
	if err != nil {
		t.Fatalf("CreateHappening: %v", err)
	}
	happeningID := response.ID

	// Seed the description through the route that owns it, so this test starts
	// from a state a real school reaches rather than one only a test can build.
	if err = UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title:       strPtr("Thursday guitar"),
		Summary:     strPtr(summary),
		Description: strPtr(description),
	}); err != nil {
		t.Fatalf("seeding texts: %v", err)
	}

	// Exactly what the UI's onTagsChange sends: no summary, no description.
	if err = UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		// No title either: the UI's tag save now sends {spaceID, happeningID,
		// tags} and nothing else, so the request under test is byte-for-byte
		// what the client posts.
		Tags: &[]string{"guitar", "beginner-group"},
	}); err != nil {
		t.Fatalf("tag-only update: %v", err)
	}

	stored := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), stored)
	if err = db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	if stored.Summary != summary {
		t.Errorf("adding a tag changed the summary to %q, want %q", stored.Summary, summary)
	}
	if stored.Description != description {
		t.Errorf("adding a tag changed the description to %q, want %q", stored.Description, description)
	}
	if !slices.Equal(stored.Tags, []string{"guitar", "beginner-group"}) {
		t.Errorf("the tags did not land: %v", stored.Tags)
	}
}

// TestUpdateHappeningTextsCanStillClearASummary: absent means "leave alone", so
// there must still be a way to say "make it empty" — an explicitly sent "",
// exactly as an explicitly sent [] clears the tags.
func TestUpdateHappeningTextsCanStillClearASummary(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := recurringHappeningBriefWithTags()
	brief.Summary = "Weekly guitar lesson"
	response, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
	if err != nil {
		t.Fatalf("CreateHappening: %v", err)
	}

	if err = UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  response.ID,
		},
		Summary: strPtr(""),
	}); err != nil {
		t.Fatalf("UpdateHappeningTexts: %v", err)
	}

	stored := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, response.ID), stored)
	if err = db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	if stored.Summary != "" {
		t.Errorf("an explicit empty summary did not clear it: %q", stored.Summary)
	}
}

// ─── MB-3: the shared worker path keeps tags ───

// TestSharedWorkerBriefRebuildKeepsTags reaches dal4calendarius/worker.go — the
// brief-write site WINDOW-MODEL.md calls "the one a search for 'where is the
// brief written' is most likely to miss".
//
// It is reached by any happening mutation that appends no SpaceModuleUpdates of
// its own, which is why none of the three existing brief regressions touched
// it: every facade they exercise short-circuits it. SetHappeningPrices does
// not. With the brief deleted first, that path had to CREATE one — and it
// hand-assembled it from two fields, so the tags were gone.
func TestSharedWorkerBriefRebuildKeepsTags(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	deleteRecurringBrief(t, ctx, db, happeningID)

	if err := SetHappeningPrices(ctxWithUser, dto4calendarius.HappeningPricesRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{{
				Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1},
				Amount:          money.NewAmount(money.CurrencyEUR, 1500),
				ExpenseQuantity: 1,
			}},
		},
	}); err != nil {
		t.Fatalf("SetHappeningPrices: %v", err)
	}

	// The same path, re-driven through the worker with the update list captured,
	// so this regression also pins the field-path PREFIX rule: worker.go's
	// whole-entry write must never travel beside a leaf under it. See
	// brief_field_path_prefix_test.go -- the memory DB would NOT catch that, so
	// SetHappeningPrices completing above is not evidence on its own.
	assertNoFieldPathPrefixCollisions(t, "SetHappeningPrices via the shared worker",
		runHappeningWorkerCapturingUpdates(t, ctxWithUser, happeningID,
			func(params *dal4calendarius.HappeningWorkerParams) {
				params.Happening.Record.MarkAsChanged()
			}))

	brief := readRecurringBriefByID(t, ctx, db, happeningID)
	if !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("the shared worker rebuilt the brief without tags: %v", brief.Tags)
	}
	if brief.Title != "Thursday guitar" {
		t.Errorf("the rebuilt brief lost its title: %q", brief.Title)
	}
}

// deleteRecurringBrief removes one brief from the space-module record, putting
// the space in the state the shared worker's create branch exists to handle.
func deleteRecurringBrief(t *testing.T, ctx context.Context, db dal.DB, happeningID string) {
	t.Helper()
	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	key := dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID)
	rec := dalrecord.NewRecordWithData(key, moduleDbo)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Get(ctx, rec); err != nil {
			return err
		}
		delete(moduleDbo.RecurringHappenings, happeningID)
		return tx.Set(ctx, rec)
	}); err != nil {
		t.Fatalf("delete recurring brief: %v", err)
	}
}

// ─── SF-1: remove_participants no longer advertises a role it discards ───

// TestRemoveRequestCarriesNoRole pins the DTO shape itself. The remove route
// used to share HappeningContactsRequest, so it VALIDATED contacts[].role — an
// unknown one was a 400 — and then unlinked the whole related item regardless.
// Probed: c1 added as `teacher` and again as `organizer`, removed naming
// `role: "teacher"`, and c1 was gone entirely.
//
// The fix is to stop advertising the field, not to start honouring it, so the
// thing to pin is that a body naming a role no longer changes anything about
// the request — it is data the type does not have.
func TestRemoveRequestCarriesNoRole(t *testing.T) {
	body := []byte(`{"spaceID":"space1","happeningID":"h1",` +
		`"contacts":[{"id":"c1","role":"teacher"}]}`)

	var request dto4calendarius.RemoveHappeningContactsRequest
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(request.Contacts) != 1 || request.Contacts[0].ID != "c1" {
		t.Fatalf("the contact ref did not survive decoding: %+v", request.Contacts)
	}
	// The compile-time half of the claim: the ref type has no Role field, so no
	// facade can read one and no caller can be told it was honoured.
	if _, hasRole := reflect.TypeOf(request.Contacts[0]).FieldByName("Role"); hasRole {
		t.Error("the remove request's contact ref still carries a Role the route cannot honour")
	}
	// And the ADD request still does carry one -- the fix must not have removed
	// the feature along with the false promise.
	var addRequest dto4calendarius.HappeningContactsRequest
	if err := json.Unmarshal(body, &addRequest); err != nil {
		t.Fatalf("decode add: %v", err)
	}
	if addRequest.Contacts[0].Role != dbo4calendarius.HappeningParticipantRoleTeacher {
		t.Errorf("add_participants stopped reading the role: %+v", addRequest.Contacts[0])
	}
}

// TestRemoveParticipantsStillRefusesAForeignSpaceRef: the remove request is a
// new type, and the cross-space guard (B'-GAP-1/GAP-2) must still run over it.
// It does because AsHappeningContactsRequest adapts to the SHARED guard rather
// than the remove path growing its own copy -- a copy is what would drift.
func TestRemoveParticipantsStillRefusesAForeignSpaceRef(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	err := RemoveParticipantsFromHappening(ctxWithUser, dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: "victimcontact", SpaceID: "otherschool"},
		},
	})
	if err == nil {
		t.Fatal("the remove path accepted a foreign-space contact ref")
	}
	if !errors.Is(err, facade.ErrForbidden) {
		t.Errorf("a policy refusal must wrap ErrForbidden (403), got: %v", err)
	}
}

// ─── SF-3: the lazily-rebuilt brief must be applicable, not a 500 ───

// TestUpdateHappeningTextsWithAMissingBriefDoesNotFail is the reviewer's probe.
// update_happening_texts appends a SpaceModuleUpdates entry for an absent brief
// and never marked the record changed, so dal4spaceus refused the very update it
// had just been handed: "space module record should be marked as changed before
// applying updates". This PR found and fixed the identical omission in
// delays4calendarius, quoting that exact error string, and left this one three
// lines above it in the file it was already editing.
func TestUpdateHappeningTextsWithAMissingBriefDoesNotFail(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	deleteRecurringBrief(t, ctx, db, happeningID)

	if err := UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title: strPtr("Thursday guitar renamed"),
	}); err != nil {
		t.Fatalf("UpdateHappeningTexts with a missing brief: %v", err)
	}

	// And the rebuilt brief is the SHARED projection, so it carries the tags.
	brief := readRecurringBriefByID(t, ctx, db, happeningID)
	if !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("the rebuilt brief lost its tags: %v", brief.Tags)
	}
	if brief.Title != "Thursday guitar renamed" {
		t.Errorf("the rebuilt brief has the wrong title: %q", brief.Title)
	}
}

func TestUpdateHappeningTexts_MissingHappeningFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	req := dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "non-existent",
		},
		Title: strPtr("New Title"),
	}
	err := UpdateHappeningTexts(ctxWithUser, req)
	if err == nil {
		t.Fatal("expected error for non-existent happening")
	}
}

type failGetMultiTx struct {
	dal.ReadwriteTransaction
	err error
}

func (tx failGetMultiTx) GetMulti(context.Context, []dalrecord.Record) error {
	return tx.err
}

func TestUpdateHappeningTextsTxWorker_GetRecordsFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: &dal4spaceus.SpaceWorkerParams{
				Space: space,
			},
			SpaceModuleEntry: spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, "h1"),
	}
	tx := failGetMultiTx{err: errors.New("simulated get multi error")}
	err := updateHappeningTextsTxWorker(ctxWithUser, tx, params, dto4calendarius.UpdateHappeningRequest{})
	assert.Error(t, err)
}

// ─── MB-1-R: adjust_slot stored roles outside the vocabulary ───

// TestAdjustSlotRejectsUnknownRoleAndStoresNothing is the round-2 probe as a
// permanent test.
//
// adjust_slot was the FOURTH caller-supplied rolesOfItem path and the one this
// PR's own comments claimed did not exist. happening_slot_adjust.go assigns
// `slotAdjustment.Adjustment = &request.Slot.HappeningSlot` — the caller's slot
// verbatim — so [Teacher owner principal] landed at
// days/{date}.happeningAdjustments.{id}.slots.{id}.adjustment.related.
// contactus.contacts.{id}.rolesOfItem, `owner` included.
//
// Refusal is not enough on its own: the test also reads the day document back
// and requires that NOTHING was written, which is the half a 400 that fires too
// late would not satisfy.
func TestAdjustSlotRejectsUnknownRoleAndStoresNothing(t *testing.T) {
	const adjustDate = "2020-01-02"
	for _, role := range []string{"owner", "principal", "Teacher"} {
		t.Run(role, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			seedCalendariusModuleRecord(t, ctx, db)
			seedContacts(t, ctx, db, "c1")
			ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
			happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

			request := dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: dto4calendarius.HappeningRequest{
					SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
					HappeningID:  happeningID,
				},
				Date: adjustDate,
				Slot: dto4calendarius.HappeningSlotWithID{
					ID: "weekly",
					HappeningSlot: dbo4calendarius.HappeningSlot{
						HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Timing: dbo4calendarius.Timing{
								Start: dbo4calendarius.DateTime{Date: adjustDate, Time: "17:00"},
								End:   dbo4calendarius.DateTime{Time: "18:00"},
							},
							Repeats: dbo4calendarius.RepeatPeriodOnce,
						},
						WithRelated: dbo4linkage.WithRelated{
							Related: relatedContactWithRoles("c1", role),
						},
					},
				},
			}

			err := AdjustSlot(ctxWithUser, request)
			if err == nil {
				t.Fatalf("adjust_slot accepted the unknown role %q", role)
			}
			if !validation.IsBadRequestError(err) {
				t.Errorf("unknown role %q gave a non-400 error: %v", role, err)
			}

			// Nothing may have reached the calendar-day document.
			day := new(dbo4calendarius.CalendarDayDbo)
			rec := dalrecord.NewRecordWithData(
				dbo4calendarius.NewCalendarDayKey(pricesTestSpaceID, adjustDate), day)
			if getErr := db.Get(ctx, rec); getErr == nil && rec.Exists() {
				if len(day.HappeningAdjustments) > 0 {
					t.Errorf("the refused adjustment was stored anyway: %+v", day.HappeningAdjustments)
				}
			}
		})
	}
}

// TestAdjustSlotAcceptsAKnownRole keeps the guard from refusing the legitimate
// case: moving one occurrence of a lesson, with its teacher still attached.
func TestAdjustSlotAcceptsAKnownRole(t *testing.T) {
	const adjustDate = "2020-01-02"
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "c1")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	if err := AdjustSlot(ctxWithUser, dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date: adjustDate,
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "weekly",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: adjustDate, Time: "17:00"},
						End:   dbo4calendarius.DateTime{Time: "18:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
				WithRelated: dbo4linkage.WithRelated{
					Related: relatedContactWithRoles("c1", dbo4calendarius.HappeningParticipantRoleTeacher),
				},
			},
		},
	}); err != nil {
		t.Fatalf("adjust_slot refused a known role: %v", err)
	}
}

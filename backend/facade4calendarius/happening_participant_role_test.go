package facade4calendarius

import (
	"context"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/validation"
)

// participantRolesOf reads the role KEYS stored for one contact on a happening
// record. This is the shape a reader (schoolus' lesson detail, the budget
// projection) has to work with, so the tests assert on it rather than on an
// internal Go value.
func participantRolesOf(t *testing.T, ctx context.Context, db dal.DB, contactID string) []string {
	t.Helper()
	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	item := happening.Related["contactus"]["contacts"][contactID]
	if item == nil {
		t.Fatalf("contact %q is not related to the happening at all", contactID)
	}
	roles := make([]string, 0, len(item.RolesOfItem))
	for role := range item.RolesOfItem {
		roles = append(roles, role)
	}
	return roles
}

func briefParticipantRolesOf(t *testing.T, ctx context.Context, db dal.DB, contactID string) []string {
	t.Helper()
	brief := readRecurringBrief(t, ctx, db)
	item := brief.Related["contactus"]["contacts"][contactID]
	if item == nil {
		t.Fatalf("contact %q is not related to the happening BRIEF", contactID)
	}
	roles := make([]string, 0, len(item.RolesOfItem))
	for role := range item.RolesOfItem {
		roles = append(roles, role)
	}
	return roles
}

func removeParticipantsRequest(contacts ...dbo4linkage.ShortSpaceModuleItemRef) dto4calendarius.RemoveHappeningContactsRequest {
	return dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: contacts,
	}
}

func addParticipantsRequest(contacts ...dto4calendarius.HappeningContactRef) dto4calendarius.HappeningContactsRequest {
	return dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: contacts,
	}
}

func contactRefWithRole(contactID, role string) dto4calendarius.HappeningContactRef {
	return dto4calendarius.HappeningContactRef{
		ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: contactID},
		Role:                    role,
	}
}

// TestAddParticipantWithTeacherRoleStoresThatRole is AC:role-travels-on-the-wire:
// a request naming the "teacher" role must produce a related entry whose
// rolesOfItem contains "teacher", read back from the STORED happening — not
// from an in-memory value the facade happened to build.
func TestAddParticipantWithTeacherRoleStoresThatRole(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "teachercontact")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := addParticipantsRequest(
		contactRefWithRole("teachercontact", dbo4calendarius.HappeningParticipantRoleTeacher))
	if err := AddParticipantsToHappening(ctxWithUser, request); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}

	roles := participantRolesOf(t, ctx, db, "teachercontact")
	if len(roles) != 1 || roles[0] != dbo4calendarius.HappeningParticipantRoleTeacher {
		t.Errorf("happening.related roles = %v, want [teacher]", roles)
	}
	// The brief is what the client reads, so a role only on the record would be
	// invisible to every consumer.
	briefRoles := briefParticipantRolesOf(t, ctx, db, "teachercontact")
	if len(briefRoles) != 1 || briefRoles[0] != dbo4calendarius.HappeningParticipantRoleTeacher {
		t.Errorf("brief.related roles = %v, want [teacher]", briefRoles)
	}
}

// TestAddParticipantWithoutRoleStillMeansParticipant is
// AC:absent-role-still-means-participant. Every deployed caller sends no role,
// and must keep producing exactly today's entry.
func TestAddParticipantWithoutRoleStillMeansParticipant(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "studentcontact")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := addParticipantsRequest(dto4calendarius.HappeningContactRef{
		ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: "studentcontact"},
	})
	if err := AddParticipantsToHappening(ctxWithUser, request); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}

	roles := participantRolesOf(t, ctx, db, "studentcontact")
	if len(roles) != 1 || roles[0] != dbo4calendarius.HappeningParticipantRoleParticipant {
		t.Errorf("happening.related roles = %v, want [participant]", roles)
	}
	briefRoles := briefParticipantRolesOf(t, ctx, db, "studentcontact")
	if len(briefRoles) != 1 || briefRoles[0] != dbo4calendarius.HappeningParticipantRoleParticipant {
		t.Errorf("brief.related roles = %v, want [participant]", briefRoles)
	}
}

// TestAddParticipantsWithDifferentRolesInOneRequest is the case the schoolus
// plan calls out as the reason a per-CONTACT role is needed rather than one
// role per request: an adult learner who teaches one lesson and attends another
// is ordinary in a music school.
func TestAddParticipantsWithDifferentRolesInOneRequest(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "contact1", "contact2")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := addParticipantsRequest(
		contactRefWithRole("contact1", dbo4calendarius.HappeningParticipantRoleTeacher),
		dto4calendarius.HappeningContactRef{
			ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: "contact2"},
		},
	)
	if err := AddParticipantsToHappening(ctxWithUser, request); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}

	if roles := participantRolesOf(t, ctx, db, "contact1"); len(roles) != 1 || roles[0] != dbo4calendarius.HappeningParticipantRoleTeacher {
		t.Errorf("contact1 roles = %v, want [teacher]", roles)
	}
	if roles := participantRolesOf(t, ctx, db, "contact2"); len(roles) != 1 || roles[0] != dbo4calendarius.HappeningParticipantRoleParticipant {
		t.Errorf("contact2 roles = %v, want [participant]", roles)
	}
}

// TestAddParticipantWithUnknownRoleIsBadRequest: the linkage primitive accepts
// any non-empty role string, so the DTO gate is the ONLY thing standing between
// a typo and a permanently stored junk role. It must answer 400, not 500 — an
// ErrBadRecordFieldValue here would surface to the caller as a server error for
// their own bad input.
func TestAddParticipantWithUnknownRoleIsBadRequest(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "contact1")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	for _, role := range []string{"student", "Teacher", "owner", "event-attendee", " teacher"} {
		t.Run(role, func(t *testing.T) {
			err := AddParticipantsToHappening(ctxWithUser, addParticipantsRequest(contactRefWithRole("contact1", role)))
			if err == nil {
				t.Fatalf("role %q was accepted; the vocabulary is supposed to be closed", role)
			}
			if !validation.IsBadRequestError(err) {
				t.Errorf("role %q produced %T (%v), want a bad-request error", role, err, err)
			}
		})
	}
}

// TestRemoveParticipantIsRoleAgnostic: removal must not care which role the
// contact holds. A remove path that only knew how to unlink "participant" would
// leave a teacher permanently attached to a lesson.
func TestRemoveParticipantIsRoleAgnostic(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "teachercontact")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	if err := AddParticipantsToHappening(ctxWithUser,
		addParticipantsRequest(contactRefWithRole("teachercontact", dbo4calendarius.HappeningParticipantRoleTeacher))); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}

	// Remove names no role AT ALL: RemoveHappeningContactsRequest has no such
	// field, because removal unlinks the contact rather than un-naming one of
	// their roles. SF-1 -- the route used to validate a role and discard it.
	removeRequest := removeParticipantsRequest(
		dbo4linkage.ShortSpaceModuleItemRef{ID: "teachercontact"})
	if err := RemoveParticipantsFromHappening(ctxWithUser, removeRequest); err != nil {
		t.Fatalf("RemoveParticipantsFromHappening: %v", err)
	}

	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	if item := happening.Related["contactus"]["contacts"]["teachercontact"]; item != nil {
		t.Errorf("the teacher is still linked after removal: %v", item)
	}
	brief := readRecurringBrief(t, ctx, db)
	if item := brief.Related["contactus"]["contacts"]["teachercontact"]; item != nil {
		t.Errorf("the teacher is still linked on the BRIEF after removal: %v", item)
	}
}

package facade4calendarius

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// TestAddParticipantWithShowRoleStoresThatRole: on a single happening (the
// shape of a live show), add_participants naming host, moderator, caller or speaker
// stores exactly that role key, read back from the stored record.
func TestAddParticipantWithShowRoleStoresThatRole(t *testing.T) {
	for _, role := range []string{
		dbo4calendarius.HappeningParticipantRoleHost,
		dbo4calendarius.HappeningParticipantRoleModerator,
		dbo4calendarius.HappeningParticipantRoleCaller,
		dbo4calendarius.HappeningParticipantRoleSpeaker,
	} {
		t.Run(role, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			seedContacts(t, ctx, db, pricesTestContactID, "showcontact")
			seedSingleHappeningWithParticipant(t, ctx, db)
			seedSpaceOwnerContact(t, ctx, db, "showcontact") // show roles need the owner, admins or the show staff

			ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
			if err := AddParticipantsToHappening(ctxWithUser,
				addParticipantsRequest(contactRefWithRole("showcontact", role))); err != nil {
				t.Fatalf("AddParticipantsToHappening: %v", err)
			}
			if roles := participantRolesOf(t, ctx, db, "showcontact"); !slices.Equal(roles, []string{role}) {
				t.Errorf("roles = %v, want [%s]", roles, role)
			}
			// The contact already on the happening keeps exactly its role.
			if roles := participantRolesOf(t, ctx, db, pricesTestContactID); !slices.Equal(roles,
				[]string{dbo4calendarius.HappeningParticipantRoleParticipant}) {
				t.Errorf("existing contact roles = %v, want [participant]", roles)
			}
		})
	}
}

// TestGrantingCallerToAnAttendeeAddsTheRoleBeside: what a host's grant looks
// like through the existing route. add_participants on a contact already on
// the happening adds the role key beside the one it holds; it does not replace
// it. Revoking is remove_participants, which unlinks the contact with every
// role (pinned in TestRemoveParticipantIsRoleAgnostic): there is no route that
// takes back one role and keeps the others.
func TestGrantingCallerToAnAttendeeAddsTheRoleBeside(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID)
	seedSingleHappeningWithParticipant(t, ctx, db)
	seedSpaceOwnerContact(t, ctx, db) // show roles need the owner, admins or the show staff

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	if err := AddParticipantsToHappening(ctxWithUser, addParticipantsRequest(
		contactRefWithRole(pricesTestContactID, dbo4calendarius.HappeningParticipantRoleCaller))); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}
	roles := participantRolesOf(t, ctx, db, pricesTestContactID)
	slices.Sort(roles)
	if want := []string{"caller", "participant"}; !slices.Equal(roles, want) {
		t.Errorf("roles = %v, want %v", roles, want)
	}

	if err := RemoveParticipantsFromHappening(ctxWithUser, removeParticipantsRequest(
		dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID})); err != nil {
		t.Fatalf("RemoveParticipantsFromHappening: %v", err)
	}
	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	if item := happening.Related["contactus"]["contacts"][pricesTestContactID]; item != nil {
		t.Errorf("remove_participants left the contact linked: %v", item)
	}
}

// TestNonMemberCannotGrantOrRevokeShowRoles pins the only gate in front of
// these roles today: the caller must be a member of the happening's Space.
// A user who is not (for example a viewer who is only a contact, or holds
// `caller`) can neither put a role on a contact nor remove one, and nothing is
// written. Any member CAN do both, for any contact; see the PR's "Not an
// authority yet".
func TestNonMemberCannotGrantOrRevokeShowRoles(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID, "showcontact")
	seedSingleHappeningWithParticipant(t, ctx, db)

	outsider := facade.NewContextWithUserID(ctx, "not-a-member")
	for _, role := range []string{
		dbo4calendarius.HappeningParticipantRoleHost,
		dbo4calendarius.HappeningParticipantRoleModerator,
		dbo4calendarius.HappeningParticipantRoleCaller,
		dbo4calendarius.HappeningParticipantRoleSpeaker,
	} {
		err := AddParticipantsToHappening(outsider, addParticipantsRequest(contactRefWithRole("showcontact", role)))
		if !errors.Is(err, facade.ErrUnauthorized) {
			t.Errorf("non-member adding %q: err = %v, want facade.ErrUnauthorized", role, err)
		}
	}
	err := RemoveParticipantsFromHappening(outsider, removeParticipantsRequest(
		dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID}))
	if !errors.Is(err, facade.ErrUnauthorized) {
		t.Errorf("non-member removing: err = %v, want facade.ErrUnauthorized", err)
	}

	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	if item := happening.Related["contactus"]["contacts"]["showcontact"]; item != nil {
		t.Errorf("a non-member's grant was stored: %v", item)
	}
	if roles := participantRolesOf(t, ctx, db, pricesTestContactID); !slices.Equal(roles,
		[]string{dbo4calendarius.HappeningParticipantRoleParticipant}) {
		t.Errorf("a non-member's removal changed the existing contact: roles = %v", roles)
	}
}

// TestCallerThenSpeakerThroughTodaysRoutes records the show's path
// spectator -> caller -> speaker -> removed with the existing routes only.
// Granting speaker to a caller ADDS it: the contact then holds participant,
// caller and speaker, because no route takes back one role. Taking them off
// the call is remove_participants, which unlinks the contact with all roles.
func TestCallerThenSpeakerThroughTodaysRoutes(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID)
	seedSingleHappeningWithParticipant(t, ctx, db)
	seedSpaceOwnerContact(t, ctx, db) // show roles need the owner, admins or the show staff

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	for _, role := range []string{
		dbo4calendarius.HappeningParticipantRoleCaller,
		dbo4calendarius.HappeningParticipantRoleSpeaker,
	} {
		if err := AddParticipantsToHappening(ctxWithUser, addParticipantsRequest(
			contactRefWithRole(pricesTestContactID, role))); err != nil {
			t.Fatalf("grant %s: %v", role, err)
		}
	}
	roles := participantRolesOf(t, ctx, db, pricesTestContactID)
	slices.Sort(roles)
	if want := []string{"caller", "participant", "speaker"}; !slices.Equal(roles, want) {
		t.Errorf("roles = %v, want %v", roles, want)
	}

	if err := RemoveParticipantsFromHappening(ctxWithUser, removeParticipantsRequest(
		dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID})); err != nil {
		t.Fatalf("RemoveParticipantsFromHappening: %v", err)
	}
	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	if item := happening.Related["contactus"]["contacts"][pricesTestContactID]; item != nil {
		t.Errorf("the speaker is still linked after removal: %v", item)
	}
}

// seedSpaceOwnerContact makes the test user the owner of the Space in its
// contact list, so it may set any show role.
// seedSpaceOwnerContact binds the test user to an owner contact; each of
// members becomes a contact of its own member user ("u"+contactID), since a
// host or moderator must be a member of the Space.
func seedSpaceOwnerContact(t *testing.T, ctx context.Context, db dal.DB, members ...string) {
	t.Helper()
	contacts := new(contactusSpaceProjection)
	brief := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: "owner"}
	brief.UserID = pricesTestUserID
	brief.Roles = []string{const4contactus.SpaceMemberRoleMember, const4contactus.SpaceMemberRoleOwner}
	contacts.Contacts = map[string]*briefs4contactus.ContactBrief{"cowner": brief}
	for _, contactID := range members {
		member := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: contactID}
		member.UserID, member.Roles = "u"+contactID, []string{const4contactus.SpaceMemberRoleMember}
		contacts.Contacts[contactID] = member
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
		if len(members) > 0 {
			if err := tx.Get(ctx, space.Record); err != nil {
				return err
			}
		}
		if err := tx.Set(ctx, dalrecord.NewRecordWithData(
			coretypes.NewSpaceModuleKey(pricesTestSpaceID, const4contactus.ExtensionID), contacts)); err != nil {
			return err
		}
		if len(members) > 0 {
			for _, contactID := range members {
				space.Data.UserIDs = append(space.Data.UserIDs, "u"+contactID)
				if err := seedContactDoc(ctx, tx, contactID, "u"+contactID, "active", const4contactus.SpaceMemberRoleMember); err != nil {
					return err
				}
			}
			if err := tx.Set(ctx, space.Record); err != nil {
				return err
			}
		}
		return seedContactDoc(ctx, tx, "cowner", pricesTestUserID, "active", brief.Roles...)
	}); err != nil {
		t.Fatalf("seed owner contact: %v", err)
	}
}

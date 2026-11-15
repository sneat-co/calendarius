package facade4calendarius

import (
	"context"
	"slices"
	"testing"

	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// TestAddParticipantWithShowRoleStoresThatRole: on a single happening (the
// shape of a live show), add_participants naming host, moderator or caller
// stores exactly that role key, read back from the stored record.
func TestAddParticipantWithShowRoleStoresThatRole(t *testing.T) {
	for _, role := range []string{
		dbo4calendarius.HappeningParticipantRoleHost,
		dbo4calendarius.HappeningParticipantRoleModerator,
		dbo4calendarius.HappeningParticipantRoleCaller,
	} {
		t.Run(role, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			seedContacts(t, ctx, db, pricesTestContactID, "showcontact")
			seedSingleHappeningWithParticipant(t, ctx, db)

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

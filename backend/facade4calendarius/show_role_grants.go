package facade4calendarius

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// Who may add or remove a live-show role on a calendar entry (owner decision
// of 2026-11-15, option B, "owner, admins, and the show's host for
// moderators"):
//
//	host              the Space's owner or admins
//	moderator         the Space's owner or admins, or a holder of host on the entry
//	caller, speaker   the Space's owner or admins, or a holder of host or
//	                  moderator on the entry (the coordinator's proposal; the
//	                  owner did not object)
//
// Every other role (participant, teacher, organizer, assistant) keeps the rule
// it had: any member of the Space. Those requests do not reach this file at
// all, so they read nothing more than before.
//
// "On the entry" means the happening's own related map, as it was BEFORE the
// request: a request can never use a role it is itself granting. A slot's or a
// day adjustment's related map gives no authority.

// showRoleChange is one show role added to, or removed from, one contact.
type showRoleChange struct {
	contactID string
	role      dbo4calendarius.HappeningParticipantRole
	removed   bool
}

// showRoleActor is what the acting user is in the Space and on the entry.
type showRoleActor struct {
	contactID  string
	spaceAdmin bool
	entryRoles []dbo4calendarius.HappeningParticipantRole
}

func (a showRoleActor) holds(role dbo4calendarius.HappeningParticipantRole) bool {
	return slices.Contains(a.entryRoles, role)
}

// mayChange is the rule table above.
func (a showRoleActor) mayChange(role dbo4calendarius.HappeningParticipantRole) bool {
	if a.spaceAdmin {
		return true
	}
	switch role {
	case dbo4calendarius.HappeningParticipantRoleModerator:
		return a.holds(dbo4calendarius.HappeningParticipantRoleHost)
	case dbo4calendarius.HappeningParticipantRoleCaller, dbo4calendarius.HappeningParticipantRoleSpeaker:
		return a.holds(dbo4calendarius.HappeningParticipantRoleHost) ||
			a.holds(dbo4calendarius.HappeningParticipantRoleModerator)
	default: // host
		return false
	}
}

func whoMayChange(role dbo4calendarius.HappeningParticipantRole) string {
	switch role {
	case dbo4calendarius.HappeningParticipantRoleHost:
		return "the Space's owner or admins"
	case dbo4calendarius.HappeningParticipantRoleModerator:
		return "the Space's owner or admins, or the entry's host"
	default:
		return "the Space's owner or admins, or the entry's host or moderator"
	}
}

// isSpaceAdminBrief reports whether a contact brief is the Space's owner or an
// admin of it.
func isSpaceAdminBrief(brief *briefs4contactus.ContactBrief) bool {
	return brief.HasRole(const4contactus.SpaceMemberRoleOwner) || brief.HasRole(const4contactus.SpaceMemberRoleAdmin)
}

// actorContact maps the acting user to ONE contact of the Space: the contact
// whose userID is the user. Contactus does not keep that binding unique, so
// with several the LEAST-authority one is taken (not owner or admin first,
// then by contact ID), as invitus does for the same lookup: a stale duplicate
// can cost a grant, never give one.
func actorContact(contacts map[string]*briefs4contactus.ContactBrief, userID string) (string, *briefs4contactus.ContactBrief) {
	var ids []string
	for id, brief := range contacts {
		if brief != nil && userID != "" && brief.UserID == userID {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "", nil
	}
	rank := func(id string) int {
		if isSpaceAdminBrief(contacts[id]) {
			return 1
		}
		return 0
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a, b))
	})
	return ids[0], contacts[ids[0]]
}

// loadShowRoleActor reads the Space's contact list (the contactus Space
// record, the same record responsibilities read) inside the transaction. A
// Space without one gives no authority.
func loadShowRoleActor(ctx context.Context, tx dal.ReadSession, spaceID coretypes.SpaceID, userID string, entry dbo4linkage.RelatedModules) (actor showRoleActor, err error) {
	data := new(contactusSpaceProjection)
	r := dalrecord.NewRecordWithData(coretypes.NewSpaceModuleKey(spaceID, const4contactus.ExtensionID), data)
	if err = tx.Get(ctx, r); err != nil {
		if dalrecord.IsNotFound(err) {
			return actor, nil
		}
		return actor, fmt.Errorf("failed to read the Space's contacts to check show roles: %w", err)
	}
	contactID, brief := actorContact(data.Contacts, userID)
	if brief == nil {
		return actor, nil
	}
	actor.contactID = contactID
	actor.spaceAdmin = isSpaceAdminBrief(brief)
	actor.entryRoles = dbo4calendarius.ShowRolesInRelated(entry)[contactID]
	return actor, nil
}

// authorizeShowRoleChanges refuses the request when the acting user may not
// make one of the changes. With no change it reads nothing.
func authorizeShowRoleChanges(
	ctx context.Context, tx dal.ReadSession,
	spaceID coretypes.SpaceID, userID string,
	entry dbo4linkage.RelatedModules,
	changes []showRoleChange,
) error {
	if len(changes) == 0 {
		return nil
	}
	actor, err := loadShowRoleActor(ctx, tx, spaceID, userID, entry)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if actor.mayChange(change.role) {
			continue
		}
		verb := "add"
		if change.removed {
			verb = "remove"
		}
		return fmt.Errorf("%w: only %s may %s the %q role (contact %q)",
			facade.ErrUnauthorized, whoMayChange(change.role), verb, change.role, change.contactID)
	}
	return nil
}

// showRoleChangesBetween lists the show roles added and removed when a related
// map is replaced by another (a slot or a day adjustment written whole).
func showRoleChangesBetween(before, after dbo4linkage.RelatedModules) (changes []showRoleChange) {
	beforeRoles := dbo4calendarius.ShowRolesInRelated(before)
	afterRoles := dbo4calendarius.ShowRolesInRelated(after)
	for contactID, roles := range afterRoles {
		for _, role := range roles {
			if !slices.Contains(beforeRoles[contactID], role) {
				changes = append(changes, showRoleChange{contactID: contactID, role: role})
			}
		}
	}
	for contactID, roles := range beforeRoles {
		for _, role := range roles {
			if !slices.Contains(afterRoles[contactID], role) {
				changes = append(changes, showRoleChange{contactID: contactID, role: role, removed: true})
			}
		}
	}
	slices.SortFunc(changes, func(a, b showRoleChange) int {
		return cmp.Or(strings.Compare(a.contactID, b.contactID), strings.Compare(a.role, b.role))
	})
	return changes
}

// slotRelated is the related map of a slot that may be absent.
func slotRelated(slot *dbo4calendarius.HappeningSlot) dbo4linkage.RelatedModules {
	if slot == nil {
		return nil
	}
	return slot.Related
}

// refuseShowRolesInRelated is for writers that are not a person's grant at
// all (scheduled responsibilities): they may not carry a show role.
func refuseShowRolesInRelated(related dbo4linkage.RelatedModules) error {
	held := dbo4calendarius.ShowRolesInRelated(related)
	contactIDs := slices.Sorted(maps.Keys(held))
	if len(contactIDs) == 0 {
		return nil
	}
	return fmt.Errorf("related.%s.%s.%s.rolesOfItem: the show role %q cannot be set here",
		dbo4calendarius.ParticipantRolesModuleID, dbo4calendarius.ParticipantRolesCollectionID,
		contactIDs[0], held[contactIDs[0]][0])
}

// refuseShowRoleRefs is the same refusal for the source-linked date-task
// provider, whose links name a role per item ref.
func refuseShowRoleRefs(refs []calendariusmodels.SourceLinkedDateTaskRelatedRef) error {
	for i, ref := range refs {
		if string(ref.ItemRef.ExtID) == dbo4calendarius.ParticipantRolesModuleID &&
			ref.ItemRef.Collection == dbo4calendarius.ParticipantRolesCollectionID &&
			dbo4calendarius.IsHappeningShowRole(ref.Role) {
			return fmt.Errorf("related[%d].role: the show role %q cannot be set by a source-linked date task", i, ref.Role)
		}
	}
	return nil
}

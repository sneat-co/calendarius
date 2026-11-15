package facade4calendarius

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/strongo/strongoapp/with"
)

// Who may add or remove a live-show role on a calendar entry (owner decision
// of 2026-11-15, option B, "owner, admins, and the show's host for
// moderators"):
//
//	host              the Space's owner or admins
//	moderator         the Space's owner or admins, or a valid host of the entry
//	caller, speaker   the Space's owner or admins, or a valid host or moderator
//	                  of the entry (the coordinator's proposal; the owner did
//	                  not object)
//
// Every other role (participant, teacher, organizer, assistant) keeps the rule
// it had: any member of the Space. Requests that change no show role do not
// reach the checks here and read nothing more than before.
//
// # Who the acting user is (identity)
//
// All of it is read in the transaction that makes the write:
//
//  1. the Space record the worker loaded in that transaction lists the user in
//     userIDs (the worker's own membership check runs BEFORE the transaction);
//  2. the contactus Space record (spaces/{space}/ext/contactus) has EXACTLY ONE
//     contact brief whose userID is the user and that holds `member` and
//     neither `excluded` nor `ex-member`. None, or more than one, gives no
//     authority (briefs of that user that are not active members are ignored);
//  3. that contact's document (spaces/{space}/ext/contactus/contacts/{id})
//     exists, is active, has the same userID, holds `member` and neither
//     `excluded` nor `ex-member`.
//
// Owner or admin means `owner` or `admin` on BOTH the brief and the document.
// A stale brief, a stale document or a duplicate binding can therefore only
// take authority away. The user record (users/{user}.spaces) is not read: its
// path is not in this repository's Firestore path snapshot.
//
// # What an entry role is worth (provenance)
//
// Only the happening's own related map counts, as it was BEFORE the request.
// A slot's or a day adjustment's roles give no authority. A stored key gives
// authority only through who created it (created.by, which every server-side
// writer stamps with the acting user):
//
//	host       valid when created.by is NOW the Space's owner or an admin
//	moderator  valid when created.by is NOW owner or admin, or NOW holds a
//	           valid host on the same entry (one level, no recursion)
//
// A key without created.by gives nothing. An entry made by
// /v0/responsibilities/create gives nothing either: that route copied the
// caller's whole related map, created.by included, before this change.
//
// INTERIM: the owner ruled on 2026-11-15 that a properly granted role
// survives its appointer losing owner/admin status ("Role survive"). The rule
// above does not do that yet (it fails closed instead), and it cannot tell a
// key forged before v0.9.0 from a real grant. Which record proves a grant is
// awaiting the owner (PR #149); until then no reader may treat these roles as
// authority.
//
// # Who may hold host or moderator
//
// Only a member of the Space (owner decision 2026-11-15): a grant of host or
// moderator names a contact bound to a user who passes the identity rule
// above as that same contact. Removal never needs that, so a departed holder
// can always be cleaned up. A holder who leaves the Space loses the
// authority at once, because the acting user must pass the identity rule.
//
// # Where provenance comes from (created)
//
// Every route that writes a whole related map (create_happening, add_slot,
// update_slot, adjust_slot) settles its show-role keys before writing: a key
// the place already had keeps its stored created; a new key gets the acting
// user and now. A request can therefore neither forge nor erase created.
//
// # Ending a show
//
// Cancelling a show, one date of it, or revoking either, ends or restarts the
// show for its readers (AskStage refunds a cancelled show), so it needs the
// same right as removing every show role it carries (coordinator ruling,
// 2026-11-15). Deleting or replacing a day's adjustment needs the right to
// remove every show-role key stored on it, except an exact copy of the slot's
// own key (same contact, role and created), which drops no grant.

// showRoleChange is one show role added to, or removed from, one contact, in
// one place (the entry, a slot or a day's adjustment).
type showRoleChange struct {
	contactID string
	role      dbo4calendarius.HappeningParticipantRole
	removed   bool
	place     string
}

const showRolePlaceEntry = "the entry"

// showRoleIdentity is a user resolved by the identity rule above.
type showRoleIdentity struct {
	contactID  string
	spaceAdmin bool
}

// showRoleAuthority answers who may change show roles on one entry, reading
// lazily inside one transaction.
type showRoleAuthority struct {
	ctx          context.Context
	tx           dal.ReadSession
	spaceID      coretypes.SpaceID
	spaceUserIDs []string
	entry        dbo4linkage.RelatedModules
	trustEntry   bool

	contactsLoaded bool
	contacts       map[string]*briefs4contactus.ContactBrief
	identities     map[string]*showRoleIdentity
}

type contactDocProjection struct {
	UserID string          `json:"userID,omitempty" firestore:"userID,omitempty"`
	Roles  []string        `json:"roles,omitempty" firestore:"roles,omitempty"`
	Status dbmodels.Status `json:"status" firestore:"status"`
}

func isActiveMember(roles []string) bool {
	return slices.Contains(roles, const4contactus.SpaceMemberRoleMember) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleExcluded) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleExMember)
}

func isOwnerOrAdmin(roles []string) bool {
	return slices.Contains(roles, const4contactus.SpaceMemberRoleOwner) ||
		slices.Contains(roles, const4contactus.SpaceMemberRoleAdmin)
}

// identity resolves a user, or returns nil when the user has none.
func (a *showRoleAuthority) identity(userID string) (*showRoleIdentity, error) {
	if found, ok := a.identities[userID]; ok {
		return found, nil
	}
	resolved, err := a.resolveIdentity(userID)
	if err != nil {
		return nil, err
	}
	if a.identities == nil {
		a.identities = make(map[string]*showRoleIdentity, 2)
	}
	a.identities[userID] = resolved
	return resolved, nil
}

func (a *showRoleAuthority) loadContacts() error {
	if a.contactsLoaded {
		return nil
	}
	data := new(contactusSpaceProjection)
	r := dalrecord.NewRecordWithData(coretypes.NewSpaceModuleKey(a.spaceID, const4contactus.ExtensionID), data)
	if err := a.tx.Get(a.ctx, r); err != nil && !dalrecord.IsNotFound(err) {
		return fmt.Errorf("failed to read the Space's contacts to check show roles: %w", err)
	}
	a.contacts, a.contactsLoaded = data.Contacts, true
	return nil
}

func (a *showRoleAuthority) resolveIdentity(userID string) (*showRoleIdentity, error) {
	if userID == "" || !slices.Contains(a.spaceUserIDs, userID) {
		return nil, nil
	}
	if err := a.loadContacts(); err != nil {
		return nil, err
	}
	// Only briefs that claim active membership compete: a contact some member
	// created with another user's ID but no `member` role cannot make that
	// user ambiguous. Two member briefs for one user still give nothing.
	var bound []string
	for id, brief := range a.contacts {
		if brief != nil && brief.UserID == userID && isActiveMember(brief.Roles) {
			bound = append(bound, id)
		}
	}
	if len(bound) != 1 {
		return nil, nil
	}
	contactID, brief := bound[0], a.contacts[bound[0]]
	doc := new(contactDocProjection)
	if err := a.tx.Get(a.ctx, dalrecord.NewRecordWithData(dal4contactus.NewContactKey(a.spaceID, contactID), doc)); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read the acting contact to check show roles: %w", err)
	}
	if doc.UserID != userID || doc.Status != dbmodels.StatusActive || !isActiveMember(doc.Roles) {
		return nil, nil
	}
	return &showRoleIdentity{contactID: contactID, spaceAdmin: isOwnerOrAdmin(brief.Roles) && isOwnerOrAdmin(doc.Roles)}, nil
}

// isMemberContact: the contact is bound to a user who is a member now and
// whose one contact (identity rule) it is. Called only after the actor was
// resolved, so the contact list is loaded.
func (a *showRoleAuthority) isMemberContact(contactID string) (bool, error) {
	brief := a.contacts[contactID]
	if brief == nil || brief.UserID == "" {
		return false, nil
	}
	holder, err := a.identity(brief.UserID)
	return holder != nil && holder.contactID == contactID, err
}

// grantedBy is who created a role key a contact holds on the entry, or "".
func (a *showRoleAuthority) grantedBy(contactID string, role dbo4calendarius.HappeningParticipantRole) string {
	item := a.entry[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
	if !a.trustEntry || item == nil || item.RolesOfItem[role] == nil {
		return ""
	}
	return item.RolesOfItem[role].Created.By
}

// isValidHost: the contact holds host, created by a CURRENT owner or admin.
func (a *showRoleAuthority) isValidHost(contactID string) (bool, error) {
	by := a.grantedBy(contactID, dbo4calendarius.HappeningParticipantRoleHost)
	if by == "" {
		return false, nil
	}
	granter, err := a.identity(by)
	return granter != nil && granter.spaceAdmin, err
}

// isValidModerator: the contact holds moderator, created by a CURRENT owner or
// admin, or by a user who is now a valid host of the entry.
func (a *showRoleAuthority) isValidModerator(contactID string) (bool, error) {
	by := a.grantedBy(contactID, dbo4calendarius.HappeningParticipantRoleModerator)
	if by == "" {
		return false, nil
	}
	granter, err := a.identity(by)
	if err != nil || granter == nil {
		return false, err
	}
	if granter.spaceAdmin {
		return true, nil
	}
	return a.isValidHost(granter.contactID)
}

// mayChange is the rule table at the top of this file.
func (a *showRoleAuthority) mayChange(actor *showRoleIdentity, role dbo4calendarius.HappeningParticipantRole) (bool, error) {
	if actor == nil {
		return false, nil
	}
	if actor.spaceAdmin {
		return true, nil
	}
	if role == dbo4calendarius.HappeningParticipantRoleHost {
		return false, nil
	}
	if host, err := a.isValidHost(actor.contactID); err != nil || host {
		return host, err
	}
	if role == dbo4calendarius.HappeningParticipantRoleModerator {
		return false, nil
	}
	return a.isValidModerator(actor.contactID)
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

// authorizeShowRoleChanges refuses the request when the acting user may not
// make one of the changes. space is the Space record the worker read in this
// transaction; entry is the happening as read in this transaction, before the
// request. With no change it reads nothing.
func authorizeShowRoleChanges(
	ctx context.Context, tx dal.ReadSession,
	space dbo4spaceus.SpaceEntry, userID string,
	entry *dbo4calendarius.HappeningDbo,
	changes []showRoleChange,
) error {
	return authorizeShowRoles(ctx, tx, space, userID, entry, changes, false)
}

// authorizeShowRoleGrants is authorizeShowRoleChanges for the routes that
// grant roles from a request: a host or moderator added there must also be a
// member of the Space.
func authorizeShowRoleGrants(
	ctx context.Context, tx dal.ReadSession,
	space dbo4spaceus.SpaceEntry, userID string,
	entry *dbo4calendarius.HappeningDbo,
	changes []showRoleChange,
) error {
	return authorizeShowRoles(ctx, tx, space, userID, entry, changes, true)
}

func authorizeShowRoles(
	ctx context.Context, tx dal.ReadSession,
	space dbo4spaceus.SpaceEntry, userID string,
	entry *dbo4calendarius.HappeningDbo,
	changes []showRoleChange,
	grants bool,
) error {
	if len(changes) == 0 {
		return nil
	}
	authority := &showRoleAuthority{ctx: ctx, tx: tx, spaceID: space.ID}
	if space.Data != nil {
		authority.spaceUserIDs = space.Data.UserIDs
	}
	if entry != nil {
		authority.entry = entry.Related
		authority.trustEntry = entry.Responsibility == nil
	}
	actor, err := authority.identity(userID)
	if err != nil {
		return err
	}
	for _, change := range changes {
		allowed, err := authority.mayChange(actor, change.role)
		if err != nil {
			return err
		}
		if allowed {
			if grants && !change.removed && (change.role == dbo4calendarius.HappeningParticipantRoleHost ||
				change.role == dbo4calendarius.HappeningParticipantRoleModerator) {
				member, err := authority.isMemberContact(change.contactID)
				if err != nil {
					return err
				}
				if !member {
					return fmt.Errorf("%w: the %q role can only be given to a member of the Space, and contact %q (on %s) is not bound to one",
						facade.ErrBadRequest, change.role, change.contactID, change.place)
				}
			}
			continue
		}
		verb := "add"
		if change.removed {
			verb = "remove"
		}
		return fmt.Errorf("%w: only %s may %s the %q role (contact %q, on %s)",
			facade.ErrUnauthorized, whoMayChange(change.role), verb, change.role, change.contactID, change.place)
	}
	return nil
}

// showRoleChangesBetween lists the show roles added and removed in one place
// when its related map is replaced by another.
func showRoleChangesBetween(place string, before, after dbo4linkage.RelatedModules) (changes []showRoleChange) {
	beforeRoles := dbo4calendarius.ShowRolesInRelated(before)
	afterRoles := dbo4calendarius.ShowRolesInRelated(after)
	for contactID, roles := range afterRoles {
		for _, role := range roles {
			if !slices.Contains(beforeRoles[contactID], role) {
				changes = append(changes, showRoleChange{contactID: contactID, role: role, place: place})
			}
		}
	}
	for contactID, roles := range beforeRoles {
		for _, role := range roles {
			if !slices.Contains(afterRoles[contactID], role) {
				changes = append(changes, showRoleChange{contactID: contactID, role: role, removed: true, place: place})
			}
		}
	}
	slices.SortFunc(changes, func(a, b showRoleChange) int {
		return cmp.Or(strings.Compare(a.contactID, b.contactID), strings.Compare(a.role, b.role))
	})
	return changes
}

func slotPlace(slotID string) string { return "slot " + slotID }

// happeningShowRoleChanges lists the show-role changes when an entry and its
// slots go from before to after. A nil after means the entry is deleted.
func happeningShowRoleChanges(
	beforeEntry dbo4linkage.RelatedModules, beforeSlots map[string]*dbo4calendarius.HappeningSlot,
	afterEntry dbo4linkage.RelatedModules, afterSlots map[string]*dbo4calendarius.HappeningSlot,
) []showRoleChange {
	changes := showRoleChangesBetween(showRolePlaceEntry, beforeEntry, afterEntry)
	slotIDs := slices.Sorted(maps.Keys(beforeSlots))
	for id := range afterSlots {
		if beforeSlots[id] == nil {
			slotIDs = append(slotIDs, id)
		}
	}
	slices.Sort(slotIDs)
	for _, slotID := range slotIDs {
		changes = append(changes, showRoleChangesBetween(slotPlace(slotID),
			slotRelated(beforeSlots[slotID]), slotRelated(afterSlots[slotID]))...)
	}
	return changes
}

// slotRelated is the related map of a slot that may be absent.
func slotRelated(slot *dbo4calendarius.HappeningSlot) dbo4linkage.RelatedModules {
	if slot == nil {
		return nil
	}
	return slot.Related
}

// occurrenceRelated is the related map that applies to one occurrence: the
// day's adjustment when there is one, else the slot it repeats.
func occurrenceRelated(slot *dbo4calendarius.HappeningSlot, adjustment *dbo4calendarius.SlotAdjustment) dbo4linkage.RelatedModules {
	if adjustment != nil && adjustment.Adjustment != nil {
		return adjustment.Adjustment.Related
	}
	return slotRelated(slot)
}

func adjustmentPlace(slotID, date string) string { return "slot " + slotID + " on " + date }

// keepShowRoles is what a slot or adjustment written WITHOUT related keeps:
// the show-role keys it had (so leaving related out changes no show role).
// Other roles keep today's behaviour: written whole, an omitted related drops
// them, as it always did.
func keepShowRoles(before dbo4linkage.RelatedModules) dbo4linkage.RelatedModules {
	held := dbo4calendarius.ShowRolesInRelated(before)
	if len(held) == 0 {
		return nil
	}
	items := make(dbo4linkage.RelatedItems, len(held))
	for contactID, roles := range held {
		previous := before[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
		item := &dbo4linkage.RelatedItem{RolesOfItem: make(dbo4linkage.RelationshipRoles, len(roles))}
		for _, role := range roles {
			item.RolesOfItem[role] = previous.RolesOfItem[role]
		}
		items[contactID] = item
	}
	return dbo4linkage.RelatedModules{
		dbo4calendarius.ParticipantRolesModuleID: {dbo4calendarius.ParticipantRolesCollectionID: items},
	}
}

// roleKey is one stored role key, or nil.
func roleKey(related dbo4linkage.RelatedModules, contactID, role string) *dbo4linkage.RelationshipRole {
	item := related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
	if item == nil {
		return nil
	}
	return item.RolesOfItem[role]
}

// settleShowRoles sets created on every show-role key of a caller-supplied
// related map that is about to be written over before: a key before already
// had keeps its stored created, a new key gets the acting user and now. So a
// stored created is always the server's: a request can neither forge it nor
// erase it, and one that changes only created changes nothing.
func settleShowRoles(before, after dbo4linkage.RelatedModules, userID string, now time.Time) {
	for contactID, roles := range dbo4calendarius.ShowRolesInRelated(after) {
		item := after[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
		for _, role := range roles {
			if kept := roleKey(before, contactID, role); kept != nil {
				stored := *kept
				item.RolesOfItem[role] = &stored
				continue
			}
			item.RolesOfItem[role] = &dbo4linkage.RelationshipRole{CreatedField: with.CreatedField{
				Created: with.Created{By: userID, At: now.UTC().Format(time.RFC3339)},
			}}
		}
	}
}

// droppedAdjustmentKeys lists, as removals, the show-role keys stored on a
// day's adjustment that is deleted or replaced, where after (what the
// occurrence has then) keeps the role only through a different key. A key
// after lacks altogether is already a removal by showRoleChangesBetween; a key
// that is an exact copy of after's (same created) drops no grant.
func droppedAdjustmentKeys(place string, dropped, after dbo4linkage.RelatedModules) (changes []showRoleChange) {
	held := dbo4calendarius.ShowRolesInRelated(dropped)
	for _, contactID := range slices.Sorted(maps.Keys(held)) {
		for _, role := range held[contactID] {
			kept := roleKey(after, contactID, role)
			if kept == nil || kept.Created == roleKey(dropped, contactID, role).Created {
				continue
			}
			changes = append(changes, showRoleChange{contactID: contactID, role: role, removed: true, place: place})
		}
	}
	return changes
}

// showEndingChanges is what cancelling (or revoking a cancellation) needs the
// right to: removing every show role the show carries. Without a date that is
// the whole entry and its slots; with one, the entry and that occurrence.
func showEndingChanges(entry *dbo4calendarius.HappeningDbo, slotID, date string, adjustment *dbo4calendarius.SlotAdjustment) []showRoleChange {
	if date == "" {
		return happeningShowRoleChanges(entry.Related, entry.Slots, nil, nil)
	}
	return append(showRoleChangesBetween(showRolePlaceEntry, entry.Related, nil),
		showRoleChangesBetween(adjustmentPlace(slotID, date), occurrenceRelated(entry.GetSlot(slotID), adjustment), nil)...)
}

const showEndingSuffix = "; cancelling a show or one date of it, or revoking that, ends or restarts the show, which needs the right to remove its show roles"

// forgetRole drops one role key of one contact, so that adding it again
// stamps a new created (a re-grant).
func forgetRole(related dbo4linkage.RelatedModules, contactID, role string) {
	if item := related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]; item != nil {
		delete(item.RolesOfItem, role)
	}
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

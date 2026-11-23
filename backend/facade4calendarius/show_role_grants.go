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
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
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

// Live-show roles live on the WHOLE entry
// only (owner, 2026-11-15: "A. Whole entry only"). A slot or a day adjustment
// may not carry one: every route that writes their related map refuses it
// (refuseSlotShowRoles). A slot or adjustment that somehow already holds one
// gives no authority and is not protected.
//
// Who may add or remove a show role on the entry (owner decision of
// 2026-11-15, option B, "owner, admins, and the show's host for moderators"):
//
//	host              the Space's owner or admins
//	moderator,
//	follow-upper,
//	viewer and
//	guest             the Space's owner or admins, or the entry's host
//	caller, speaker   the Space's owner or admins, or the entry's host or
//	                  moderator (the coordinator's proposal; the owner did
//	                  not object)
//
// Every other role (participant, teacher, organizer, assistant) keeps the rule
// it had: any member of the Space. Requests that change no show role do not
// reach the checks here and read nothing more than before.
//
// A host or moderator key on the entry counts as it stands, whoever wrote it
// and whatever its created says, while its holder passes the identity rule
// below (owner, 2026-11-15: "No grantedAs - do not overcomplicate. Role
// always can be removed manually"). Every route that writes the entry's
// related map applies this rule, the generic linkage routes of
// sneat-core-modules too (happening_linkage_policy.go), provided the host
// binds HappeningRelationshipPolicyBinding; while it does not, core refuses
// every generic relationship change of an entry. A key that is already
// stored, whoever wrote it (keys stored before these guards, through the
// generic linkage endpoint or data from before September 2026), is honoured
// until an owner or admin removes it: nothing here cleans or re-checks
// stored keys. A grant of host or moderator must name a contact bound to a
// member; removal never needs that.
//
// Deleting the entry, or its last slot (which marks the entry deleted),
// removes every role on it, so it needs the right to remove each show role
// on it. Ending, restarting or moving a show is not a role change and is not
// guarded here: an AMAStage show's schedule and existence are protected by
// the "managed in AMAStage" guard (owner decision 2026-11-15, separate PR).
//
// Host, moderator and follow-upper must be held by a member of the Space; caller,
// speaker, viewer and guest may be held by a contact who is not a member (owner,
// 2026-11-15: "Hosts and moderators must be members").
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
// The user record (users/{user}.spaces) is not read: its path is not in this
// repository's Firestore path snapshot.

// showRoleChange is one show role added to, or removed from, one contact on
// the entry.
type showRoleChange struct {
	contactID string
	role      dbo4calendarius.HappeningParticipantRole
	removed   bool
}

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

// holds: the contact holds the role on the entry (as it was before the request).
func (a *showRoleAuthority) holds(contactID string, role dbo4calendarius.HappeningParticipantRole) bool {
	return roleKey(a.entry, contactID, role) != nil
}

// mayChange is the rule table at the top of this file.
func (a *showRoleAuthority) mayChange(actor *showRoleIdentity, role dbo4calendarius.HappeningParticipantRole) bool {
	switch {
	case actor == nil:
		return false
	case actor.spaceAdmin:
		return true
	case role == dbo4calendarius.HappeningParticipantRoleHost:
		return false
	case a.holds(actor.contactID, dbo4calendarius.HappeningParticipantRoleHost):
		return true
	case role == dbo4calendarius.HappeningParticipantRoleModerator || role == dbo4calendarius.HappeningParticipantRoleFollowUpper ||
		role == dbo4calendarius.HappeningParticipantRoleViewer || role == dbo4calendarius.HappeningParticipantRoleGuest:
		return false // owner, admins or the host only ("Host adds viewers": a moderator may not; a guest is invited like a viewer)
	case role == dbo4calendarius.HappeningParticipantRoleCaller || role == dbo4calendarius.HappeningParticipantRoleSpeaker:
		return a.holds(actor.contactID, dbo4calendarius.HappeningParticipantRoleModerator)
	default:
		return false // fail closed: a show role added later needs its own rule
	}
}

func whoMayChange(role dbo4calendarius.HappeningParticipantRole) string {
	switch role {
	case dbo4calendarius.HappeningParticipantRoleHost:
		return "the Space's owner or admins"
	case dbo4calendarius.HappeningParticipantRoleModerator, dbo4calendarius.HappeningParticipantRoleFollowUpper,
		dbo4calendarius.HappeningParticipantRoleViewer, dbo4calendarius.HappeningParticipantRoleGuest:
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
	}
	actor, err := authority.identity(userID)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if !authority.mayChange(actor, change.role) {
			verb := "add"
			if change.removed {
				verb = "remove"
			}
			return fmt.Errorf("%w: only %s may %s the %q role (contact %q, on the entry)",
				facade.ErrUnauthorized, whoMayChange(change.role), verb, change.role, change.contactID)
		}
		if grants && !change.removed && (change.role == dbo4calendarius.HappeningParticipantRoleHost ||
			change.role == dbo4calendarius.HappeningParticipantRoleModerator || change.role == dbo4calendarius.HappeningParticipantRoleFollowUpper) {
			member, err := authority.isMemberContact(change.contactID)
			if err != nil {
				return err
			}
			if !member {
				return fmt.Errorf("%w: the %q role can only be given to a member of the Space, and contact %q is not bound to one",
					facade.ErrBadRequest, change.role, change.contactID)
			}
		}
	}
	return nil
}

// showRoleChangesBetween lists the show roles added and removed when the
// entry's related map is replaced by another (nil: the entry is deleted).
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

// roleKey is one stored role key, or nil.
func roleKey(related dbo4linkage.RelatedModules, contactID, role string) *dbo4linkage.RelationshipRole {
	item := related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
	if item == nil {
		return nil
	}
	return item.RolesOfItem[role]
}

// stampShowRoles sets created on every show-role key of a caller-supplied
// entry related map to the acting user and now: created records who granted
// a role and when, and is never the caller's.
func stampShowRoles(related dbo4linkage.RelatedModules, userID string, now time.Time) {
	for contactID, roles := range dbo4calendarius.ShowRolesInRelated(related) {
		item := related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
		for _, role := range roles {
			item.RolesOfItem[role] = &dbo4linkage.RelationshipRole{CreatedField: with.CreatedField{
				Created: with.Created{By: userID, At: now.UTC().Format(time.RFC3339)},
			}}
		}
	}
}

// forgetRole drops one role key of one contact, so that adding it again
// stamps a new created (a re-grant).
func forgetRole(related dbo4linkage.RelatedModules, contactID, role string) {
	if item := related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]; item != nil {
		delete(item.RolesOfItem, role)
	}
}

// refuseShowRolesInRelated is for writers that may not carry a show role at
// all: scheduled responsibilities, slots and day adjustments.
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

// refuseSlotShowRoles is the one check for every route that writes a slot's
// or a day adjustment's related map: show roles go on the whole entry only.
func refuseSlotShowRoles(place string, related dbo4linkage.RelatedModules) error {
	if err := refuseShowRolesInRelated(related); err != nil {
		return fmt.Errorf("%w: %s: show roles go on the whole entry only: %v",
			facade.ErrBadRequest, place, err)
	}
	return nil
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

// refuseDirectViewerChange: on a show entry managed by a registered extension
// (AMAStage), the calendar's own add_participants and remove_participants may
// not add or remove the viewer or guest role: viewer changes only through the
// extension's staff-grant port, which enforces the viewer caps and the
// text-show refusal, and guest only through its invitation flow
// (PrepareShowGuestInTx).
func refuseDirectViewerChange(entry *dbo4calendarius.HappeningDbo, changes []showRoleChange) error {
	for _, change := range changes {
		if change.role == dbo4calendarius.HappeningParticipantRoleViewer || change.role == dbo4calendarius.HappeningParticipantRoleGuest {
			return dal4calendarius.GuardManagedEntry(entry)
		}
	}
	return nil
}

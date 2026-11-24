package dbo4calendarius

import (
	"fmt"
	"slices"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
)

// HappeningParticipantRole is the role a contact holds ON a happening — the key
// stored in the related item's `rolesOfItem` map. It answers "what is this
// person to this lesson?", not "what may this person do in this Space".
//
// The vocabulary is CLOSED and calendarius-owned. Three existing fleet
// vocabularies were considered first and each was rejected for being a
// different axis, not a smaller version of this one:
//
//   - const4contactus.SpaceMemberRole ("member", "admin", "owner", "child",
//     "customer", …) is the SPACE-MEMBERSHIP/authorization axis. A contact can
//     be a teacher of one happening and a student of another inside one Space,
//     so a per-Space role cannot express this. Reusing it would also mean a
//     happening link could name "owner" — an authorization word — which is
//     exactly the conflation Decision 0001 warns about.
//   - dbo4linkage.RelationshipRole* ("spouse", "parent", "manager", …) is the
//     CONTACT↔CONTACT axis, with registered opposite roles. A happening is not
//     a person and has no opposite role.
//   - eventius.RoleAttendee/RoleHost ("event-attendee"/"event-host") is the
//     closest in spirit, but it is a RECIPROCAL host↔responder edge owned by
//     eventius, and it does not contain "participant" — the value calendarius
//     has already written to every existing happening. Adopting it would rename
//     deployed data.
//
// KNOWN GAP (deferred, pilot-acceptable): a role is set when the link is
// CREATED and cannot be changed afterwards. add_participants names it,
// remove_participants is role-agnostic, and no route or screen edits one in
// place -- so correcting a contact added as `participant` who is really the
// `teacher` means removing them from the happening and adding them back, and
// the badge row that would show the mistake is aggregate and read-only. When
// this is built it wants its own route (set_participant_role), not an extra key
// bolted onto add_participants.
//
// So this is not a fifth invented vocabulary: calendarius already had a
// de-facto vocabulary of exactly one hardcoded literal, "participant". This
// promotes that literal to a named, closed, tested constant set and adds the
// three roles a school (or a club, or a venue) needs beside it.
type HappeningParticipantRole = string

const (
	// HappeningParticipantRoleParticipant is the DEFAULT and the only role
	// calendarius ever wrote before this vocabulary existed. A request that
	// supplies no role produces exactly this value, so no stored happening
	// needs migrating.
	HappeningParticipantRoleParticipant HappeningParticipantRole = "participant"

	// HappeningParticipantRoleTeacher is the person who delivers the happening
	// — the music-school lesson's teacher, a coach, an instructor. Distinct
	// from the organizer: the teacher does the teaching, the organizer runs the
	// schedule.
	HappeningParticipantRoleTeacher HappeningParticipantRole = "teacher"

	// HappeningParticipantRoleOrganizer is the person accountable for the
	// happening existing — who scheduled it and who to ask about it.
	HappeningParticipantRoleOrganizer HappeningParticipantRole = "organizer"

	// HappeningParticipantRoleAssistant is a helper attached to the happening
	// who is neither delivering it nor attending it as a participant — a
	// teaching assistant, a chaperone, a second pair of hands.
	HappeningParticipantRoleAssistant HappeningParticipantRole = "assistant"

	// The roles below are for a happening that is a live show with a
	// video room (QnAStage). Each is an ordinary role key on the same
	// `related.contactus.contacts.{id}.rolesOfItem` map, so adding them changes
	// no field, path or index. Calendarius only accepts and stores them; what a
	// role ALLOWS (running the show, moderating questions, being called in) is
	// decided by the product that reads it, not here.
	//
	// A show's audience member moves spectator (no show role) -> caller
	// (asked or queued to be called in) -> speaker (may be in the call right
	// now); taking them off the call revokes the role. "participant" keeps its
	// meaning above (an ordinary attendee, and what a contact with no role
	// reads as) and never means "admitted to the call".

	// HappeningParticipantRoleHost runs a live show: puts questions on air,
	// pauses or closes submissions, calls people in. Distinct from the
	// organizer, who is accountable for the happening existing.
	HappeningParticipantRoleHost HappeningParticipantRole = "host"

	// HappeningParticipantRoleModerator approves, rejects and hides the
	// audience's questions during a live show.
	HappeningParticipantRoleModerator HappeningParticipantRole = "moderator"

	// HappeningParticipantRoleCaller is a member of a live show's audience who
	// has asked, or been queued, to be called in. Holding it does not admit
	// anyone to the call.
	HappeningParticipantRoleCaller HappeningParticipantRole = "caller"

	// HappeningParticipantRoleSpeaker is a member of a live show's audience who
	// may be in the call right now (owner decision of 2026-11-15). Removing
	// them from the call revokes it.
	HappeningParticipantRoleSpeaker HappeningParticipantRole = "speaker"

	// HappeningParticipantRoleViewer is a view-only person in a live show's
	// call: they watch it but may not speak. Like caller and speaker, it may be
	// held by a Space member or by a contact who is not a member.
	HappeningParticipantRoleViewer HappeningParticipantRole = "viewer"

	// HappeningParticipantRoleGuest is an invited guest of a live show: they
	// may be in the show's call with camera and microphone backstage, and are
	// on air only when the host puts them on stage and they gave broadcast
	// consent (the product that reads the role decides both). It may be held
	// by a Space member or by a contact who is not a member, and it grants no
	// host or moderator authority (owner decision of 2026-11-19, storage S3).
	HappeningParticipantRoleGuest HappeningParticipantRole = "guest"

	// HappeningParticipantRoleFollowUpper is a staff assignment for a private
	// follow-up room on this show. It grants no host or moderator authority.
	HappeningParticipantRoleFollowUpper HappeningParticipantRole = "follow-upper"
)

// HappeningParticipantWellKnownRoles lists every HappeningParticipantRole
// constant declared above.
//
// The list is maintained BY HAND next to the constants, deliberately following
// const4contactus.SpaceMemberWellKnownRoles — including the failure mode that
// list learned the hard way: adding a constant and forgetting the list makes
// the new role look "unreasoned-about" to every consumer that checks
// membership. TestEveryHappeningParticipantRoleConstIsWellKnown enforces the
// pairing so that cannot happen silently.
var HappeningParticipantWellKnownRoles = []HappeningParticipantRole{
	HappeningParticipantRoleParticipant,
	HappeningParticipantRoleTeacher,
	HappeningParticipantRoleOrganizer,
	HappeningParticipantRoleAssistant,
	HappeningParticipantRoleHost,
	HappeningParticipantRoleModerator,
	HappeningParticipantRoleCaller,
	HappeningParticipantRoleSpeaker,
	HappeningParticipantRoleViewer,
	HappeningParticipantRoleFollowUpper,
	HappeningParticipantRoleGuest,
}

// HappeningShowRoles are the live-show roles. Adding or removing one is
// restricted (owner decision of 2026-11-15, see
// facade4calendarius/show_role_grants.go); every other role keeps the
// any-member rule.
var HappeningShowRoles = []HappeningParticipantRole{
	HappeningParticipantRoleHost,
	HappeningParticipantRoleModerator,
	HappeningParticipantRoleCaller,
	HappeningParticipantRoleSpeaker,
	HappeningParticipantRoleViewer,
	HappeningParticipantRoleFollowUpper,
	HappeningParticipantRoleGuest,
}

// IsHappeningShowRole reports whether role is one of HappeningShowRoles.
func IsHappeningShowRole(role HappeningParticipantRole) bool {
	return slices.Contains(HappeningShowRoles, role)
}

// ShowRolesInRelated returns, for each participant link in related, the show
// roles it carries in rolesOfItem, sorted. Links without one are left out.
func ShowRolesInRelated(related dbo4linkage.RelatedModules) map[string][]HappeningParticipantRole {
	var result map[string][]HappeningParticipantRole
	for contactID, item := range related[ParticipantRolesModuleID][ParticipantRolesCollectionID] {
		if item == nil {
			continue
		}
		for role := range item.RolesOfItem {
			if IsHappeningShowRole(role) {
				if result == nil {
					result = make(map[string][]HappeningParticipantRole)
				}
				result[contactID] = append(result[contactID], role)
			}
		}
		slices.Sort(result[contactID])
	}
	return result
}

// IsKnownHappeningParticipantRole reports whether role is in the closed
// vocabulary.
//
// Unlike const4contactus.IsKnownSpaceMemberRole, this has NO per-space escape
// hatch and NO nil-means-anything branch. The empty string is NOT known —
// callers that mean "default" must resolve it to
// HappeningParticipantRoleParticipant before asking (see
// dto4calendarius.HappeningContactRef.RoleOrDefault).
//
// This function only ANSWERS the question; it does not enforce anything on its
// own. "An unknown role is a 400, never a value that quietly becomes storage"
// is true only where a request layer actually calls a guard, and the honest
// statement is the list of routes that do:
//
//	create_happening   happening-level related  -> dto4calendarius/create_happening.go
//	create_happening   per-slot related         -> dto4calendarius/create_happening.go
//	add_slot / update_slot                      -> dto4calendarius/happening_slot_request.go
//	adjust_slot                                 -> dto4calendarius/happening_slot_date_request.go
//	add_participants                            -> HappeningContactRef.Validate
//
// The earlier version of this comment asserted the invariant unconditionally
// while adjust_slot was open, and it stored [Teacher owner principal] under a
// probe. A comment promising a guarantee the code does not have is exactly what
// MB-3 was blocked for; keep this list in step with the call sites, or say
// nothing.
func IsKnownHappeningParticipantRole(role HappeningParticipantRole) bool {
	return slices.Contains(HappeningParticipantWellKnownRoles, role)
}

// The participant link is `related["contactus"]["contacts"][contactID]`. The
// closed vocabulary governs THAT link and no other: `related["calendarius"]
// ["happenings"]` carries the linkage engine's own parent/child roles (see
// facade4calendarius/event_happening_hierarchy.go), which are a different axis
// with a different owner, and a future `related["assetus"]["assets"]` room link
// will be a third. Widening this guard to every module would refuse roles
// calendarius does not own.
const (
	ParticipantRolesModuleID     = "contactus"
	ParticipantRolesCollectionID = "contacts"
)

// ValidateHappeningParticipantRolesInRelated enforces the closed vocabulary on a
// CALLER-SUPPLIED related map.
//
// Why this exists at all: `dbo4linkage` accepts any non-empty role key —
// `RelatedItem.validateRelationships` checks only non-emptiness and
// `RelationshipRole.Validate` is `return nil`. `add_participants` refused an
// unknown role at its DTO, but `create_happening` copies the caller's whole
// `related` map verbatim into the record, so the "closed" vocabulary was closed
// on one route and wide open on another — the worst of both, and it falsified
// AC:role-is-authorized-like-the-ref-is (the refs went through
// ValidateCallerSuppliedRelatedRefs; the roles went through nothing). Probed:
// create stored [Teacher owner principal], including the authorization word the
// vocabulary rejected SpaceMemberRole for allowing.
//
// # This is a REQUEST-LAYER guard on purpose, and must never become a record one
//
// create_happening has accepted arbitrary role keys for its whole life, so
// spaces in production may already hold role keys outside this set. Validating
// them at the record layer would make CalendariusSpaceDbo.Validate fail for such
// a space and take its ENTIRE calendar down (one malformed brief poisons the
// whole document — see schoolus/spec/plans/family-window-v1.md). New input is
// refused with a 400; stored history is left alone and simply renders as
// `participant` in the UI. Cleaning history, if it is ever wanted, is a
// migration with its own lane.
//
// Errors are returned plain rather than as validation.NewErrBadRecordFieldValue:
// that constructor wraps errBadRecord, which IsBadRequestError does NOT match,
// so it would answer a caller's bad input with a 500. The request layer wraps
// what comes back here in NewErrBadRequestFieldValue.
func ValidateHappeningParticipantRolesInRelated(related dbo4linkage.RelatedModules) error {
	for itemID, item := range related[ParticipantRolesModuleID][ParticipantRolesCollectionID] {
		if item == nil {
			continue
		}
		for role := range item.RolesOfItem {
			if !IsKnownHappeningParticipantRole(role) {
				return fmt.Errorf(
					"related.%s.%s.%s.rolesOfItem: unknown role %q, expected one of %v",
					ParticipantRolesModuleID, ParticipantRolesCollectionID, itemID,
					role, HappeningParticipantWellKnownRoles)
			}
		}
		// rolesToItem on this link would be the HAPPENING's role toward the
		// contact. calendarius defines no vocabulary for that direction and
		// writes none, so a caller-supplied one is unvalidatable data on a
		// self-service route — the same shape as the unknown role above, and
		// refused for the same reason rather than left as the half-closure the
		// review caught.
		if len(item.RolesToItem) > 0 {
			return fmt.Errorf(
				"related.%s.%s.%s.rolesToItem: not supported — a happening has no role toward a contact",
				ParticipantRolesModuleID, ParticipantRolesCollectionID, itemID)
		}
	}
	return nil
}

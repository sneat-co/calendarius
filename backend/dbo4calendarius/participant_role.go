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
}

// IsKnownHappeningParticipantRole reports whether role is in the closed
// vocabulary.
//
// Unlike const4contactus.IsKnownSpaceMemberRole, this has NO per-space escape
// hatch and NO nil-means-anything branch: an unknown role here is a caller
// error answered with 400, never a value that quietly becomes storage. The
// empty string is NOT known — callers that mean "default" must resolve it to
// HappeningParticipantRoleParticipant before asking (see
// dto4calendarius.HappeningContactRef.RoleOrDefault).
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

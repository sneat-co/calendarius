package dbo4calendarius

import "slices"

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

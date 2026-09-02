package dto4calendarius

import (
	"fmt"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/strongo/validation"
)

// HappeningContactRef names one contact to add to (or remove from) a happening,
// optionally saying WHICH role that contact holds on it.
//
// ShortSpaceModuleItemRef is EMBEDDED rather than wrapped so the JSON shape is
// unchanged: a body that used to send {"id":"c1","spaceID":"s1"} still parses
// byte for byte, and "role" is a new optional key beside them. This is an
// additive wire change, not a breaking one.
type HappeningContactRef struct {
	dbo4linkage.ShortSpaceModuleItemRef

	// Role is the role this contact holds ON the happening, from the closed
	// dbo4calendarius.HappeningParticipantWellKnownRoles vocabulary. Empty
	// means the caller did not say, which resolves to "participant" — the exact
	// value every pre-existing caller produced, so no request changes behaviour
	// and no stored happening needs migrating.
	Role dbo4calendarius.HappeningParticipantRole `json:"role,omitempty"`
}

// RoleOrDefault resolves the role to store: the supplied one, or "participant"
// when the caller said nothing.
//
// Every write path must go through this rather than reading v.Role directly —
// that is what keeps "absent means participant" true in one place instead of
// three.
func (v HappeningContactRef) RoleOrDefault() dbo4calendarius.HappeningParticipantRole {
	if v.Role == "" {
		return dbo4calendarius.HappeningParticipantRoleParticipant
	}
	return v.Role
}

// Validate returns an error if the ref is not valid.
func (v HappeningContactRef) Validate() error {
	if err := v.ShortSpaceModuleItemRef.Validate(); err != nil {
		return err
	}
	// An unsupplied role is valid (it means "participant"); a SUPPLIED role
	// outside the vocabulary is a caller error. The linkage primitive
	// underneath accepts any non-empty string, so this is the only place an
	// unknown role can be refused before it becomes storage.
	if v.Role != "" && !dbo4calendarius.IsKnownHappeningParticipantRole(v.Role) {
		return validation.NewErrBadRequestFieldValue("role",
			fmt.Sprintf("unknown role %q, expected one of %v",
				v.Role, dbo4calendarius.HappeningParticipantWellKnownRoles))
	}
	return nil
}

// HappeningContactsRequest is the ADD-participants request: every ref may name
// the role the contact will hold on the happening.
type HappeningContactsRequest struct {
	HappeningRequest
	Contacts []HappeningContactRef `json:"contacts"`
}

// RemoveHappeningContactsRequest is the REMOVE-participants request, and it is a
// separate type from HappeningContactsRequest for one honest reason: removal is
// role-agnostic.
//
// Both routes used to share HappeningContactsRequest, so `remove_participants`
// VALIDATED a `role` (an unknown one was a 400) and then discarded it:
// RemoveRelatedAndID unlinks the whole related item. Probed: add c1 as
// `teacher`, add c1 again as `organizer`, remove naming `role: "teacher"` — and
// the contact is gone entirely, both roles with them. A caller reading the
// compatibility table would believe they had un-named one role.
//
// Of the two honest answers — implement per-role removal, or stop advertising a
// field the route cannot honour — this is the second, and it is the simpler
// one. Per-role removal is a genuinely different operation ("stop being the
// teacher of this lesson, stay a participant"), it has no caller and no screen
// today, and inventing it here would ship an untested second write path through
// the linkage engine to satisfy a table entry. When a product needs it, it
// wants its own route with its own name, not an optional key that silently
// changes what `remove_participants` means.
//
// Wire effect: none for any real caller. The UI's uncheck path sends
// {"id":"c1"}, and a body that did carry a stray `role` key is now ignored by
// the decoder instead of validated and then ignored by the facade — the same
// outcome, minus the promise.
type RemoveHappeningContactsRequest struct {
	HappeningRequest
	Contacts []dbo4linkage.ShortSpaceModuleItemRef `json:"contacts"`
}

func (v RemoveHappeningContactsRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	// A 400, not a 500 — see the note on HappeningContactsRequest.Validate.
	if len(v.Contacts) == 0 {
		return validation.NewErrBadRequestFieldValue("contacts", "must not be empty")
	}
	for i, contact := range v.Contacts {
		if err := contact.Validate(); err != nil {
			return validation.NewErrBadRequestFieldValue(fmt.Sprintf("contacts[%d]", i), err.Error())
		}
	}
	return nil
}

// AsHappeningContactsRequest adapts a remove request to the shape the shared
// guards take (validateCallerSuppliedContactSpaces, getHappeningContactRecords).
//
// Adapting rather than duplicating is deliberate: those guards are where
// B'-GAP-1/GAP-2 were closed, and a remove path with its OWN copy of the
// cross-space check is a copy that can drift out of date silently. The refs
// arrive with no role, which is exactly what the remove path means.
func (v RemoveHappeningContactsRequest) AsHappeningContactsRequest() HappeningContactsRequest {
	contacts := make([]HappeningContactRef, len(v.Contacts))
	for i, ref := range v.Contacts {
		contacts[i] = HappeningContactRef{ShortSpaceModuleItemRef: ref}
	}
	return HappeningContactsRequest{HappeningRequest: v.HappeningRequest, Contacts: contacts}
}

func (v HappeningContactsRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	// These are REQUEST fields, so a malformed one is a BAD REQUEST (400).
	// validation.NewErrBadRecordFieldValue wraps errBadRecord, which
	// IsBadRequestError does NOT match -- so it falls through to a 500. Using it
	// here meant a caller sending a malformed contact ref got a server error for
	// their own bad input, which is the same wrong answer the nil-To panic gave,
	// just by a tidier route.
	if len(v.Contacts) == 0 {
		return validation.NewErrBadRequestFieldValue("contacts", "must not be empty")
	}
	for i, contact := range v.Contacts {
		if err := contact.Validate(); err != nil {
			return validation.NewErrBadRequestFieldValue(fmt.Sprintf("contacts[%d]", i), err.Error())
		}
	}
	return nil
}

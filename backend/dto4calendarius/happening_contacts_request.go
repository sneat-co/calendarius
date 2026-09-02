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

type HappeningContactsRequest struct {
	HappeningRequest
	Contacts []HappeningContactRef `json:"contacts"`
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

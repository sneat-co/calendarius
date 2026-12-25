package dto4calendarius

import (
	"fmt"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/strongo/validation"
)

// CreateHappeningRequest DTO
type CreateHappeningRequest struct {
	dto4spaceus.SpaceRequest
	receipts4spaceus.WithRequestID
	Happening *dbo4calendarius.HappeningBrief `json:"happening"`
}

// NormalizeTags canonicalises the caller's tags in place, so a school sending
// "Guitar " is stored as "guitar" rather than refused for a difference no
// filter can see.
//
// N-2: this lives in the DTO layer beside UpdateHappeningRequest.NormalizedTags
// because both routes must apply the SAME rules, and a rule that lives in the
// facade on one route and the DTO on the other is a rule that will diverge —
// silently, since the two produce identical-looking output until the day one of
// them changes.
//
// MUST run before Validate: Validate checks the NORMALIZED form, which is what
// will be stored. nil-safe on purpose — a body with no "happening" key falls
// through to Validate's 400 instead of panicking here (validate-before-deref,
// the class that produced four 500s in one week).
func (v CreateHappeningRequest) NormalizeTags() {
	if v.Happening == nil {
		return
	}
	v.Happening.Tags = dbo4calendarius.NormalizeHappeningTags(v.Happening.Tags)
}

// Validate returns error if not valid
func (v CreateHappeningRequest) Validate() error {
	if err := v.SpaceRequest.Validate(); err != nil {
		return fmt.Errorf("space request is not valid: %w", err)
	}
	if err := v.ValidateRequestID(); err != nil {
		return err
	}
	if v.Happening == nil {
		return validation.NewErrRequestIsMissingRequiredField("happening")
	}
	if v.Happening.SourceLinkedDateTask != nil {
		return validation.NewErrBadRequestFieldValue("happening.sourceLinkedDateTask", "is server-managed")
	}
	if err := v.Happening.Validate(); err != nil {
		return validation.NewErrBadRequestFieldValue("happening", err.Error())
	}
	// MB-1: the ref guard in the facade (ValidateCallerSuppliedRelatedRefs)
	// checks WHO a caller may link; nothing checked WHAT ROLE it may name them
	// with, so create_happening was a hole straight through the closed
	// vocabulary that add_participants enforces. Same request layer, same 400.
	if err := dbo4calendarius.ValidateHappeningParticipantRolesInRelated(v.Happening.Related); err != nil {
		return validation.NewErrBadRequestFieldValue("happening.related", err.Error())
	}
	// Slots carry their own related map (HappeningSlot embeds WithRelated), and
	// a slot's contact links are participants of that occurrence. A guard that
	// covered only the happening-level map would leave the identical hole one
	// level down.
	//
	// No nil-slot guard here, and that is not an oversight: v.Happening.Validate()
	// three lines above refuses a nil slot outright (it used to PANIC on one —
	// see TestHappeningBaseValidateRefusesANilSlotWithoutPanicking, found by
	// this loop's own test). A second check would be unreachable code pretending
	// to be safety, which is the shape SF-2 objected to.
	for slotID, slot := range v.Happening.Slots {
		if err := dbo4calendarius.ValidateHappeningParticipantRolesInRelated(slot.Related); err != nil {
			return validation.NewErrBadRequestFieldValue(
				fmt.Sprintf("happening.slots[%s].related", slotID), err.Error())
		}
	}
	return nil
}

// CreateHappeningResponse DTO
type CreateHappeningResponse struct {
	// ID and Dbo are absent only if AlreadyApplied is set and the happening has
	// been deleted since.
	ID  string                       `json:"id,omitempty"`
	Dbo dbo4calendarius.HappeningDbo `json:"dbo,omitzero"`
	// AlreadyApplied is set if a request with the same requestID has created
	// the happening before. Dbo is then its current state.
	AlreadyApplied *receipts4spaceus.Applied `json:"alreadyApplied,omitempty"`
}

// Validate returns error if not valid
func (v CreateHappeningResponse) Validate() error {
	if v.AlreadyApplied != nil {
		return nil // a stored record is a fact, valid or not
	}
	if v.ID == "" {
		return validation.NewErrRecordIsMissingRequiredField("id")
	}
	if err := v.Dbo.Validate(); err != nil {
		return validation.NewErrBadRecordFieldValue("dbo", err.Error())
	}
	return nil
}

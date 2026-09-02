package dto4calendarius

import (
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/strongo/validation"
)

// HappeningSlotRequest updates slot
type HappeningSlotRequest struct {
	HappeningRequest
	Slot HappeningSlotWithID `json:"slot"`
}

// Validate returns error if not valid
func (v HappeningSlotRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	if err := v.Slot.Validate(); err != nil {
		// These are REQUEST fields, so a malformed one is a 400. Returning
		// v.Slot.Validate()'s record-level error unwrapped answered a caller's
		// own bad input with a 500 -- the same defect the participant DTO
		// documents, in the route next door.
		return validation.NewErrBadRequestFieldValue("slot", err.Error())
	}
	// MB-1: add_slot / update_slot are the other two routes that take a
	// caller-supplied rolesOfItem map, via the slot's own WithRelated.
	if err := dbo4calendarius.ValidateHappeningParticipantRolesInRelated(v.Slot.Related); err != nil {
		return validation.NewErrBadRequestFieldValue("slot.related", err.Error())
	}
	return nil
}

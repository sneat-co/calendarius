package dto4calendarius

import (
	"strings"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-go-core/validate"
	"github.com/strongo/validation"
)

// HappeningSlotDateRequest updates slot
type HappeningSlotDateRequest struct {
	HappeningRequest
	Date string              `json:"date"`
	Slot HappeningSlotWithID `json:"slot"`
}

// Validate returns error if not valid
func (v HappeningSlotDateRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(v.Date) == "" {
		return validation.NewErrRecordIsMissingRequiredField("date")
	}
	if _, err := validate.DateString(v.Date); err != nil {
		return validation.NewErrBadRequestFieldValue("date", err.Error())
	}
	if err := v.Slot.Validate(); err != nil {
		// A REQUEST field, so a malformed one is a 400 -- the record-level error
		// returned unwrapped answered a caller's own bad input with a 500, the
		// same defect the participant DTO documents.
		return validation.NewErrBadRequestFieldValue("slot", err.Error())
	}
	// MB-1-R: adjust_slot is the FOURTH caller-supplied rolesOfItem path, and it
	// was missed. HappeningSlotWithID embeds dbo4calendarius.HappeningSlot, which
	// embeds dbo4linkage.WithRelated, and happening_slot_adjust.go stores the
	// slot VERBATIM as a calendar-day adjustment -- so a probe planted
	// [Teacher owner principal] at
	// days/{date}.happeningAdjustments.{id}.slots.{id}.adjustment.related…rolesOfItem,
	// `owner` included: the authorization word the vocabulary rejected
	// SpaceMemberRole for allowing.
	//
	// No reader consumes a day adjustment's related map today (no Go reader, and
	// the frontend reads only adjustment.start/end/canceled), so this was the
	// vocabulary CLAIM being false rather than a live grant vector. That is
	// still worth closing: the claim is what the next consumer will trust.
	if err := dbo4calendarius.ValidateHappeningParticipantRolesInRelated(v.Slot.Related); err != nil {
		return validation.NewErrBadRequestFieldValue("slot.related", err.Error())
	}
	return nil
}

type HappeningDateSlotIDRequest struct {
	HappeningRequest
	Date   string `json:"date"`
	SlotID string `json:"slotID"`
}

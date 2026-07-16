package dbo4calendarius

import "fmt"

// ConfirmationMode declares whether a booking created from this availability
// happening requires vendor confirmation: auto | manual.
// It is a whole-value happening-level override of the asset-level default
// (assetus); the effective mode is resolved by eventius as
// happening-override → asset-default → auto. Empty means no override.
// REQ:confirmation-mode (eventius/asset-bookings, owner decision 2026-07-16).
type ConfirmationMode string

const (
	ConfirmationModeAuto   ConfirmationMode = "auto"
	ConfirmationModeManual ConfirmationMode = "manual"
)

// WithConfirmationMode is an optional additive mixin for HappeningDbo carrying
// the whole-value confirmation-mode override. omitempty: existing happenings
// without an override are unaffected.
type WithConfirmationMode struct {
	ConfirmationMode ConfirmationMode `json:"confirmationMode,omitempty" firestore:"confirmationMode,omitempty"`
}

// Validate accepts empty (no override), auto, manual.
func (w WithConfirmationMode) Validate() error {
	switch w.ConfirmationMode {
	case "", ConfirmationModeAuto, ConfirmationModeManual:
		return nil
	default:
		return fmt.Errorf("invalid confirmationMode: %q", w.ConfirmationMode)
	}
}

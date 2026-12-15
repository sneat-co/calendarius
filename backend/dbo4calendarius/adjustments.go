package dbo4calendarius

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/strongo/validation"
)

// HappeningAdjustment at the moment supposed to be used only for recurring happenings
type HappeningAdjustment struct {
	Slots map[string]*SlotAdjustment `json:"slots,omitempty" firestore:"slots,omitempty"`
}

func (v *HappeningAdjustment) IsEmpty() bool {
	return v == nil || len(v.Slots) == 0
}

func (v *HappeningAdjustment) Validate() error {
	if v == nil {
		return nil
	}
	for happeningID, slot := range v.Slots {
		if err := slot.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue(fmt.Sprintf("slots[%v]", happeningID), err.Error())
		}

	}
	return nil
}

type SlotAdjustment struct {
	Adjustment   *HappeningSlot `json:"adjustment,omitempty" firestore:"adjustment,omitempty"`
	Cancellation *Cancellation  `json:"canceled,omitempty" firestore:"canceled,omitempty"`
	// RequestIDs are the recurring-schedule request IDs already applied to
	// this occurrence (most recent last, bounded); a repeat is a no-op.
	RequestIDs []string `json:"requestIDs,omitempty" firestore:"requestIDs,omitempty"`
	// Reservations hold intervals of this occurrence for consumer holders
	// (see calendariusmodels.SlotReservation), ordered by
	// calendariusmodels.CompareSlotReservations. They never change the
	// occurrence's timing.
	Reservations []SlotReservation `json:"reservations,omitempty" firestore:"reservations,omitempty"`
}

// SlotReservation is the stored form of calendariusmodels.SlotReservation,
// e.g. {"startsAt":"2026-12-21T10:00:00Z","minutes":30,"holder":"cmSessions/ab12","requestID":"r1"}.
type SlotReservation struct {
	StartsAt  time.Time `json:"startsAt" firestore:"startsAt"` // UTC
	Minutes   int       `json:"minutes" firestore:"minutes"`
	Holder    string    `json:"holder" firestore:"holder"`
	RequestID string    `json:"requestID" firestore:"requestID"`
}

// Model returns the contract projection of the stored reservation.
func (v SlotReservation) Model() calendariusmodels.SlotReservation {
	return calendariusmodels.SlotReservation{StartsAt: v.StartsAt, Minutes: v.Minutes, Holder: v.Holder, RequestID: v.RequestID}
}

// NewSlotReservation returns the stored form of a contract reservation.
func NewSlotReservation(v calendariusmodels.SlotReservation) SlotReservation {
	return SlotReservation{StartsAt: v.StartsAt.UTC(), Minutes: v.Minutes, Holder: v.Holder, RequestID: v.RequestID}
}

// SlotReservationModels returns the contract projections in stored order, or
// nil when there are none.
func SlotReservationModels(reservations []SlotReservation) []calendariusmodels.SlotReservation {
	if len(reservations) == 0 {
		return nil
	}
	result := make([]calendariusmodels.SlotReservation, len(reservations))
	for i, reservation := range reservations {
		result[i] = reservation.Model()
	}
	return result
}

// IsEmpty reports whether the adjustment carries nothing for the occurrence:
// no cancellation, no slot change and no reservation.
func (v *SlotAdjustment) IsEmpty() bool {
	return v.Cancellation == nil && v.Adjustment.IsEmpty() && len(v.Reservations) == 0
}

func (v *SlotAdjustment) Validate() error {
	if v == nil {
		return errors.New("nil")
	}

	if v.Cancellation != nil {
		if err := v.Cancellation.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue("cancellation", err.Error())
		}
	}
	for i, reservation := range v.Reservations {
		field := fmt.Sprintf("reservations[%d]", i)
		model := reservation.Model()
		if err := model.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue(field, err.Error())
		}
		for _, earlier := range v.Reservations[:i] {
			if earlier.Holder == reservation.Holder && earlier.RequestID == reservation.RequestID {
				return validation.NewErrBadRecordFieldValue(field, "duplicate holder and requestID")
			}
			if earlier.Holder != reservation.Holder && earlier.Model().Overlaps(model) {
				return validation.NewErrBadRecordFieldValue(field, "overlaps a reservation of another holder")
			}
		}
	}
	if !slices.IsSortedFunc(v.Reservations, func(a, b SlotReservation) int {
		return calendariusmodels.CompareSlotReservations(a.Model(), b.Model())
	}) {
		return validation.NewErrBadRecordFieldValue("reservations", "not ordered by startsAt, holder, requestID")
	}
	return nil
}

// FindReservation returns the index of the reservation of holder made under
// requestID, or -1.
func (v *SlotAdjustment) FindReservation(holder, requestID string) int {
	return slices.IndexFunc(v.Reservations, func(r SlotReservation) bool {
		return r.Holder == holder && r.RequestID == requestID
	})
}

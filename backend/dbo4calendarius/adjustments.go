package dbo4calendarius

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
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
// e.g. {"startsAt":"2026-12-21T10:00:00Z","minutes":30,
// "resource":{"module":"contactus","collection":"contacts","itemID":"c_ana"},
// "holder":{"module":"commitius","collection":"orders","itemID":"o_ab12"},
// "requestID":"r1","expiresAt":"2026-12-16T10:30:00.123456Z",
// "leaseID":"KZ3N7Q2X5V4RWHJ6PA0TCMDB8E"}. ExpiresAt is set on a lease and
// absent once the hold is confirmed (a pointer, so a confirmed hold stores no
// field in either encoding). LeaseID identifies the acquisition and stays
// once the hold is confirmed.
type SlotReservation struct {
	StartsAt  time.Time         `json:"startsAt" firestore:"startsAt"` // UTC
	Minutes   int               `json:"minutes" firestore:"minutes"`
	Resource  coretypes.ItemRef `json:"resource" firestore:"resource"`
	Holder    coretypes.ItemRef `json:"holder" firestore:"holder"`
	RequestID string            `json:"requestID" firestore:"requestID"`
	ExpiresAt *time.Time        `json:"expiresAt,omitempty" firestore:"expiresAt,omitempty"` // UTC, microseconds
	LeaseID   string            `json:"leaseID" firestore:"leaseID"`
}

// Model returns the contract projection of the stored reservation, with its
// instants in UTC whatever location the decoder gave them.
func (v SlotReservation) Model() calendariusmodels.SlotReservation {
	r := calendariusmodels.SlotReservation{
		StartsAt: v.StartsAt.UTC(), Minutes: v.Minutes, Resource: v.Resource, Holder: v.Holder, RequestID: v.RequestID, LeaseID: v.LeaseID,
	}
	if v.ExpiresAt != nil {
		r.ExpiresAt = v.ExpiresAt.UTC()
	}
	return r
}

// NewSlotReservation returns the stored form of a contract reservation.
func NewSlotReservation(v calendariusmodels.SlotReservation) SlotReservation {
	r := SlotReservation{StartsAt: v.StartsAt.UTC(), Minutes: v.Minutes, Resource: v.Resource, Holder: v.Holder, RequestID: v.RequestID, LeaseID: v.LeaseID}
	if !v.Confirmed() {
		expiresAt := v.ExpiresAt.UTC()
		r.ExpiresAt = &expiresAt
	}
	return r
}

// IsEmpty reports whether the adjustment carries nothing for the occurrence:
// no cancellation, no slot change, no reservation and no applied request ID.
// Unlike main before reservations (where IsEmpty ignored RequestIDs and
// cancelAdjustment deleted the whole slot adjustment), the applied request
// IDs now keep the adjustment: a reset no longer forgets them, so a late
// retry of an applied cancel or reschedule stays a no-op instead of being
// applied again.
// Any stored slot change counts: HappeningSlot.IsEmpty treats a weekly slot
// (weekdays or a duration) as empty, but as an adjustment it is a real time
// override.
func (v *SlotAdjustment) IsEmpty() bool {
	return v.Cancellation == nil && v.Adjustment == nil && len(v.Reservations) == 0 && len(v.RequestIDs) == 0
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
	type holdKey struct {
		holder    coretypes.ItemRef
		requestID string
	}
	holds := make(map[holdKey]bool, len(v.Reservations))
	for i, reservation := range v.Reservations {
		field := fmt.Sprintf("reservations[%d]", i)
		if err := reservation.Model().Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue(field, err.Error())
		}
		if err := calendariusmodels.ValidateSlotReservationLeaseID(reservation.LeaseID); err != nil {
			return validation.NewErrBadRecordFieldValue(field+".leaseID", err.Error())
		}
		key := holdKey{reservation.Holder, reservation.RequestID}
		if holds[key] {
			return validation.NewErrBadRecordFieldValue(field, "duplicate holder and requestID")
		}
		holds[key] = true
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
func (v *SlotAdjustment) FindReservation(holder coretypes.ItemRef, requestID string) int {
	return slices.IndexFunc(v.Reservations, func(r SlotReservation) bool {
		return r.Holder == holder && r.RequestID == requestID
	})
}

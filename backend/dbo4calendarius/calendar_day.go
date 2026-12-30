package dbo4calendarius

import (
	"errors"
	"fmt"
	"slices"
	"time"

	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/validate"
	"github.com/strongo/validation"
)

const ReasonMaxLen = 10000

const DaysCollection = "days"

// CalendarDayDbo is a record in "spaces/{spaceID}/calendarius/days" collection with ContactID=YYYY-MM-DD
// It's needed to store adjustments of recurring happenings for a specific days like:
// - canceled slots
// - changed slot times
// - changed slot locations
// - changed slot participants
type CalendarDayDbo struct {
	Singles              map[string]*SingleCalendarBrief `json:"singles,omitempty" firestore:"singles,omitempty"`
	MovedHere            []MovedOccurrence               `json:"movedHere,omitempty" firestore:"movedHere,omitempty"`
	HappeningIDs         []string                        `json:"happeningIDs,omitempty" firestore:"happeningIDs,omitempty"`
	HappeningAdjustments map[string]*HappeningAdjustment `json:"happeningAdjustments,omitempty" firestore:"happeningAdjustments,omitempty"`
}

// GetAdjustment returns adjustments for happening and slot for a specific day
func (v CalendarDayDbo) GetAdjustment(happeningID, slotID string) (
	happeningAdjustment *HappeningAdjustment,
	slotAdjustment *SlotAdjustment,
) {

	if happeningAdjustment = v.HappeningAdjustments[happeningID]; happeningAdjustment != nil && len(happeningAdjustment.Slots) > 0 {
		if slotID == "" {
			return happeningAdjustment, nil
		}
		return happeningAdjustment, happeningAdjustment.Slots[slotID]
	}
	return happeningAdjustment, nil
}

// IsEmpty is true when the day has no single events, moves or adjustments.
func (v CalendarDayDbo) IsEmpty() bool {
	return len(v.Singles) == 0 && len(v.MovedHere) == 0 && len(v.HappeningIDs) == 0 && len(v.HappeningAdjustments) == 0
}

// Validate returns error if not valid
func (v CalendarDayDbo) Validate() error {
	if len(v.HappeningIDs) == 0 && (len(v.HappeningAdjustments) != 0 || (len(v.MovedHere) == 0 && len(v.Singles) == 0)) {
		return validation.NewErrRecordIsMissingRequiredField("happeningIDs")
	}
	for happeningID, adjustment := range v.HappeningAdjustments {
		if adjustment == nil {
			return validation.NewErrRecordIsMissingRequiredField(fmt.Sprintf("happeningAdjustments[%v]", happeningID))
		}
		if err := adjustment.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue(fmt.Sprintf("happeningAdjustments[%v]", happeningID), err.Error())
		}
	}
	moves := make(map[[3]string]struct{}, len(v.MovedHere))
	for _, moved := range v.MovedHere {
		key := [3]string{moved.HappeningID, moved.SlotID, moved.OriginalDate}
		if _, exists := moves[key]; exists {
			return validation.NewErrBadRecordFieldValue("movedHere", "duplicate original occurrence")
		}
		if _, _, _, valid := moved.Times(); !valid || moved.HappeningID == "" || moved.SlotID == "" ||
			!validMovedOriginal(moved.OriginalDate, moved.Start.Date) {
			return validation.NewErrBadRecordFieldValue("movedHere", "invalid moved occurrence")
		}
		moves[key] = struct{}{}
	}
	reservations := v.Reservations()
	if len(reservations) > calendariusmodels.SlotReservationsPerDayMax {
		return validation.NewErrBadRecordFieldValue("happeningAdjustments",
			fmt.Sprintf("%d reservations, at most %d", len(reservations), calendariusmodels.SlotReservationsPerDayMax))
	}
	if a, b, found := calendariusmodels.SlotReservationConflict(reservations); found {
		return validation.NewErrBadRecordFieldValue("happeningAdjustments",
			fmt.Sprintf("reservations of %s by %v (%s) and %v (%s) overlap", a.Resource.ItemID, a.Holder, a.RequestID, b.Holder, b.RequestID))
	}
	return nil
}

// PruneExpiredReservations removes the leases that expired at now
// (calendariusmodels.SlotReservation.LiveAt), dropping each slot or happening
// adjustment it leaves empty (with its happening ID), and reports whether it
// removed any.
func (v *CalendarDayDbo) PruneExpiredReservations(now time.Time) bool {
	return v.removeReservations(func(r calendariusmodels.SlotReservation) bool { return !r.LiveAt(now) })
}

// RemoveExpiredConflicts removes the leases that expired at now and conflict
// with reservation (calendariusmodels.SlotReservation.Conflicts), like
// PruneExpiredReservations, and reports whether it removed any.
func (v *CalendarDayDbo) RemoveExpiredConflicts(reservation calendariusmodels.SlotReservation, now time.Time) bool {
	return v.removeReservations(func(r calendariusmodels.SlotReservation) bool {
		return !r.LiveAt(now) && reservation.Conflicts(r)
	})
}

// removeReservations removes the reservations remove selects (see
// RemoveReservation) and reports whether it removed any.
func (v *CalendarDayDbo) removeReservations(remove func(calendariusmodels.SlotReservation) bool) (removed bool) {
	for happeningID, happeningAdjustment := range v.HappeningAdjustments {
		if happeningAdjustment == nil {
			continue
		}
		for slotID, adjustment := range happeningAdjustment.Slots {
			if adjustment == nil {
				continue
			}
			for i := len(adjustment.Reservations) - 1; i >= 0; i-- {
				if remove(adjustment.Reservations[i].Model()) {
					v.RemoveReservation(happeningID, slotID, i)
					removed = true
				}
			}
		}
	}
	return removed
}

// RemoveReservation removes the i-th reservation of the slot adjustment
// (happeningID, slotID), which must exist, and drops the slot adjustment and
// then the happening adjustment (with its happening ID) when that leaves them
// empty.
func (v *CalendarDayDbo) RemoveReservation(happeningID, slotID string, i int) {
	happeningAdjustment := v.HappeningAdjustments[happeningID]
	adjustment := happeningAdjustment.Slots[slotID]
	adjustment.Reservations = slices.Delete(adjustment.Reservations, i, i+1)
	if !adjustment.IsEmpty() {
		return
	}
	delete(happeningAdjustment.Slots, slotID)
	if happeningAdjustment.IsEmpty() {
		delete(v.HappeningAdjustments, happeningID)
		v.HappeningIDs = slices.DeleteFunc(v.HappeningIDs, func(id string) bool { return id == happeningID })
	}
}

// Reservations lists every reservation stored on the day, of all happenings
// and slots, in no particular order.
func (v CalendarDayDbo) Reservations() (reservations []calendariusmodels.SlotReservation) {
	v.ForEachReservation(func(_, _ string, reservation calendariusmodels.SlotReservation) {
		reservations = append(reservations, reservation)
	})
	return reservations
}

// ForEachReservation calls f for every reservation stored on the day with
// its happening and slot IDs, in no particular order.
func (v CalendarDayDbo) ForEachReservation(f func(happeningID, slotID string, reservation calendariusmodels.SlotReservation)) {
	for happeningID, happeningAdjustment := range v.HappeningAdjustments {
		if happeningAdjustment == nil {
			continue
		}
		for slotID, adjustment := range happeningAdjustment.Slots {
			if adjustment == nil {
				continue
			}
			for _, reservation := range adjustment.Reservations {
				f(happeningID, slotID, reservation.Model())
			}
		}
	}
}

// CalendarDayEntry is a helper type to work with CalendarDayDbo and it's key
type CalendarDayEntry = dalrecord.DataWithID[string, *CalendarDayDbo]

// NewCalendarDayKey returns key for a record in spaces/{spaceID}/calendarius/days collection with ContactID=YYYY-MM-DD
func NewCalendarDayKey(spaceID coretypes.SpaceID, date string) *dalrecord.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, DaysCollection, date)
}

// NewCalendarDayEntry creates a new instance of CalendarDayEntry
func NewCalendarDayEntry(spaceID coretypes.SpaceID, date string) CalendarDayEntry {
	if spaceID == "" {
		panic(errors.New("required parameter 'spaceID' is empty string"))
	}
	if _, err := validate.DateString(date); err != nil {
		panic(err)
	}
	dto := new(CalendarDayDbo)
	return NewCalendarDayEntryWithDbo(spaceID, date, dto)
}

// NewCalendarDayEntryWithDbo creates a new instance of CalendarDayEntry with provided CalendarDayDbo
func NewCalendarDayEntryWithDbo(spaceID coretypes.SpaceID, date string, dbo *CalendarDayDbo) (calendarDay CalendarDayEntry) {
	if dbo == nil {
		panic("dbo is nil")
	}
	key := NewCalendarDayKey(spaceID, date)
	calendarDay.ID = date
	calendarDay.Key = key
	calendarDay.Data = dbo
	calendarDay.Record = dalrecord.NewRecordWithData(key, dbo)
	return
}

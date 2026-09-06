package dbo4calendarius

import (
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"strconv"
)

const PriceRevisionsCollection = "priceRevisions"

//const SingleHappeningsCollection = "single_happenings"

// NewHappeningKey creates a new happening key
func NewHappeningKey(spaceID coretypes.SpaceID, happeningID string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, happeningID)
}

func NewHappeningPriceRevisionRecord(spaceID coretypes.SpaceID, happeningID string, revision int64, data *HappeningPriceRevisionDbo) record.Record {
	if data == nil {
		data = new(HappeningPriceRevisionDbo)
	}
	key := record.NewKeyWithParentAndID(NewHappeningKey(spaceID, happeningID), PriceRevisionsCollection, strconv.FormatInt(revision, 10))
	return record.NewRecordWithData(key, data)
}

// HappeningType is either "recurring" or "single"
type HappeningType = string

const (
	// HappeningTypeRecurring = "recurring"
	HappeningTypeRecurring HappeningType = "recurring"

	// HappeningTypeSingle = "single"
	HappeningTypeSingle HappeningType = "single"
)

// HappeningKind is the semantic kind of a happening (orthogonal to
// HappeningType, which is about timing: single vs recurring). It mirrors the
// frontend `HappeningKind` union and lets a module mark a happening as one it
// hosts — e.g. eventus marks its happenings HappeningKindEvent so they can be
// queried (kind == "event") without a separate marker document.
type HappeningKind = string

const (
	// HappeningKindAppointment is a calendar appointment.
	HappeningKindAppointment HappeningKind = "appointment"
	// HappeningKindActivity is a recurring activity.
	HappeningKindActivity HappeningKind = "activity"
	// HappeningKindTask is a task-like happening.
	HappeningKindTask HappeningKind = "task"
	// HappeningKindEvent is a canonical event node. Eventius, Competios, and
	// other products may add profiles without creating a parallel Event row.
	HappeningKindEvent HappeningKind = "event"
	// HappeningKindAvailability is a recurring availability template attached to a
	// bookable asset via the slot's Locations/WithRelated ref. Occurrences represent
	// bookable session times. Registered additively for eventius/asset-bookings.
	HappeningKindAvailability HappeningKind = "availability"
	// HappeningKindBooking is a single non-repeating happening created from an
	// availability occurrence when a customer books an asset. It carries one-way
	// refs to the asset, the availability schedule, and the customer contact.
	// Registered additively for eventius/asset-bookings.
	HappeningKindBooking HappeningKind = "booking"
)

// IsKnownHappeningKind reports whether kind is a recognised HappeningKind.
// The empty kind is allowed (kind is optional) and is NOT reported here.
func IsKnownHappeningKind(kind HappeningKind) bool {
	switch kind {
	case HappeningKindAppointment, HappeningKindActivity, HappeningKindTask, HappeningKindEvent, HappeningKindAvailability, HappeningKindBooking:
		return true
	}
	return false
}

const (
	HappeningStatusActive   = "active"
	HappeningStatusArchived = "archived"
	HappeningStatusCanceled = "canceled"
	HappeningStatusDeleted  = "deleted"
)

// IsKnownHappeningStatus detects if a string is a know happening status
func IsKnownHappeningStatus(status string) bool {
	switch status {
	case HappeningStatusActive, HappeningStatusArchived, HappeningStatusCanceled, HappeningStatusDeleted:
		return true
	}
	return false
}

func NewHappeningEntry(spaceID coretypes.SpaceID, happeningID string) (v HappeningEntry) {
	return NewHappeningEntryWithDbo(spaceID, happeningID, new(HappeningDbo))
}

func NewHappeningEntryWithDbo(spaceID coretypes.SpaceID, happeningID string, dto *HappeningDbo) (v HappeningEntry) {
	v.ID = happeningID
	v.Key = NewHappeningKey(spaceID, happeningID)
	v.Data = dto
	v.Record = record.NewRecordWithData(v.Key, dto)
	return
}

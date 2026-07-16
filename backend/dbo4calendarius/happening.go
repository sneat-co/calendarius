package dbo4calendarius

import (
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// systemNamespaceExtCollection mirrors coremodels.ExtCollection ("ext").
// The system-namespace root for spaceless happenings is /ext/calendarius/...
// (sneat-specs Decision 0002). We declare this locally so the key builder
// does not depend on a published sneat-core-modules that already has the
// spaceless NewSpaceModuleKey branch (that guard was added after v0.38.60).
const systemNamespaceExtCollection = "ext"

//const SingleHappeningsCollection = "single_happenings"

// NewHappeningKey creates a new happening key
func NewHappeningKey(spaceID coretypes.SpaceID, happeningID string) *dal.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, happeningID)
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
	// HappeningKindEvent is an eventus-hosted event (host + invitations + RSVPs).
	HappeningKindEvent HappeningKind = "event"
)

// IsKnownHappeningKind reports whether kind is a recognised HappeningKind.
// The empty kind is allowed (kind is optional) and is NOT reported here.
func IsKnownHappeningKind(kind HappeningKind) bool {
	switch kind {
	case HappeningKindAppointment, HappeningKindActivity, HappeningKindTask, HappeningKindEvent:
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
	v.Record = dal.NewRecordWithData(v.Key, dto)
	return
}

// NewSystemHappeningKey creates a happening key under the spaceless system
// namespace /ext/calendarius/happenings/{happeningID} as specified by
// sneat-specs Decision 0002 (spaceless system namespace).
//
// This is the storage location for host-less activities such as ToGethered
// Regular Activities (HappeningKindActivity) that belong to no space.
//
// Implementation note: we build the key path directly rather than routing
// through NewHappeningKey("", ...) because the published sneat-core-modules
// dependency (≤ v0.38.60) does not yet have the spaceless guard in
// NewSpaceModuleKey and panics on an empty spaceID. The guard was added in
// the local sneat-core-modules source but has not been cut to a published
// release. Once the dependency is bumped past that release the local constant
// and direct key builder below can be removed and replaced with a call to
// NewHappeningKey("", happeningID).
//
// Path: ext/calendarius/happenings/{happeningID}
func NewSystemHappeningKey(happeningID string) *dal.Key {
	// /ext/{ext-id} — the system-namespace module root for this extension.
	extModuleKey := dal.NewKeyWithID(systemNamespaceExtCollection, string(const4calendarius.ExtensionID))
	// /ext/{ext-id}/happenings/{happeningID}
	return dal.NewKeyWithParentAndID(extModuleKey, const4calendarius.HappeningsCollection, happeningID)
}

// NewSystemHappeningEntry creates a HappeningEntry in the spaceless system
// namespace. See NewSystemHappeningKey for path semantics.
func NewSystemHappeningEntry(happeningID string) (v HappeningEntry) {
	return NewSystemHappeningEntryWithDbo(happeningID, new(HappeningDbo))
}

// NewSystemHappeningEntryWithDbo creates a HappeningEntry in the spaceless
// system namespace with a pre-populated DBO. See NewSystemHappeningKey.
func NewSystemHappeningEntryWithDbo(happeningID string, dto *HappeningDbo) (v HappeningEntry) {
	v.ID = happeningID
	v.Key = NewSystemHappeningKey(happeningID)
	v.Data = dto
	v.Record = dal.NewRecordWithData(v.Key, dto)
	return
}

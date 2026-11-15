package dal4calendarius

import (
	"sync"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// ManagedShowKind is the marker kind an extension stores at
// ext[<extension ID>].kind on a calendar entry it manages as a show.
const ManagedShowKind = "show"

// ManagingExtension is an extension whose show entries the calendar's own
// routes may not change: its ID is the key of the marker in a happening's ext
// map, its Title is the product name shown to the user.
type ManagingExtension struct {
	ID    coretypes.ExtID
	Title string
}

var (
	managingExtensionsMu sync.RWMutex
	managingExtensions   = map[coretypes.ExtID]ManagingExtension{}
)

// RegisterManagingExtension is called by the host when it wires an extension
// that manages show entries. Until one is registered the guard is inactive.
//
// Registration lasts for the process: there is no unregister. Registering the
// same extension again is a no-op; the same ID with another title panics.
// Rolling back the host wiring to a build without registration leaves show
// entries unguarded for that time; the pre-wiring production check (entries
// with the marker, and any prices/agreements on them) must be repeated before
// re-enabling.
func RegisterManagingExtension(ext ManagingExtension) {
	if ext.ID == "" || ext.Title == "" {
		panic("managing extension requires an ID and a title")
	}
	managingExtensionsMu.Lock()
	defer managingExtensionsMu.Unlock()
	if registered, ok := managingExtensions[ext.ID]; ok && registered != ext {
		panic("managing extension " + string(ext.ID) + " is already registered with another title")
	}
	managingExtensions[ext.ID] = ext
}

// IsRegisteredManagingExtension reports whether extID is registered now.
func IsRegisteredManagingExtension(extID coretypes.ExtID) bool {
	managingExtensionsMu.RLock()
	defer managingExtensionsMu.RUnlock()
	_, registered := managingExtensions[extID]
	return registered
}

// ManagedEntryError refuses a calendar route on an entry that a registered
// extension manages. It is a bad request (HTTP 400), as the source-linked
// guard beside it.
type ManagedEntryError struct {
	Extension ManagingExtension
}

func (e *ManagedEntryError) Error() string {
	return "This show is managed in " + e.Extension.Title
}

func (e *ManagedEntryError) Unwrap() error {
	return facade.ErrBadRequest
}

// HasShowMarker reports whether the entry carries ext[extID] = {"kind": "show"}.
func HasShowMarker(happening *dbo4calendarius.HappeningDbo, extID coretypes.ExtID) bool {
	marker, ok := happening.Ext[extID].(map[string]any)
	return ok && marker["kind"] == ManagedShowKind
}

// GuardManagedEntry returns a *ManagedEntryError when the entry carries the
// show marker of a registered managing extension.
func GuardManagedEntry(happening *dbo4calendarius.HappeningDbo) error {
	if len(happening.Ext) == 0 {
		return nil
	}
	managingExtensionsMu.RLock()
	defer managingExtensionsMu.RUnlock()
	for extID, ext := range managingExtensions {
		if HasShowMarker(happening, extID) {
			return &ManagedEntryError{Extension: ext}
		}
	}
	return nil
}

// RefuseManagedExtKeys refuses caller-supplied ext data that names a
// registered managing extension: only that extension's show entry port writes
// its key. Keys of unregistered extensions pass as before.
func RefuseManagedExtKeys[K ~string, V any](ext map[K]V) error {
	if len(ext) == 0 {
		return nil
	}
	managingExtensionsMu.RLock()
	defer managingExtensionsMu.RUnlock()
	for key := range ext {
		if managing, isManaging := managingExtensions[coretypes.ExtID(key)]; isManaging {
			return &ManagedEntryError{Extension: managing}
		}
	}
	return nil
}

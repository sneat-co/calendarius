package dbo4calendarius

import (
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// NewFooBarKey builds a key in a collection that sneat-datatug does not
// define. THROWAWAY: it exists only to show the firestore-collections check
// failing, and is reverted by the next commit.
func NewFooBarKey(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, "fooBars", id)
}

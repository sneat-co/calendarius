package dbo4calendarius

import (
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// THROWAWAY: each function adds a Firestore path the check must fail on, one
// per finding of the review of sneat-co/cicd#49. Reverted by the next commit.

// newCollectionRed is a plain new collection.
func newCollectionRed(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, "fooBars", id)
}

// funcValueRed (B1) calls a constructor through a func value.
func funcValueRed(id string) *record.Key {
	f := record.NewKeyWithID[string]
	return f("viaFuncValue", id)
}

// otherModuleRed (B2) uses a helper in another module that builds from a field.
func otherModuleRed(spaceID coretypes.SpaceID, ref dbo4linkage.ItemRef) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKeyFromItemRef(spaceID, ref)
}

// guardRed (M1) hides a new collection under an `if id == ""` branch.
func guardRed(id string) *record.Key {
	if id == "" {
		return record.NewKeyWithID("sneakyNew", "x")
	}
	return nil
}

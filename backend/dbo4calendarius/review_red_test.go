package dbo4calendarius

import (
	"testing"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
)

func TestReviewRed(t *testing.T) {
	if newCollectionRed("space1", "f1") == nil || funcValueRed("f1") == nil || guardRed("") == nil || guardRed("x") != nil {
		t.Fatal("unexpected keys")
	}
	defer func() { _ = recover() }()
	_ = otherModuleRed("space1", dbo4linkage.ItemRef{})
}

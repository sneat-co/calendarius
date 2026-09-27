package calendariusext

import (
	"testing"

	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-go-core/extension"
)

func TestModule(t *testing.T) {
	m := Extension()
	extension.AssertExtension(t, m, extension.Expected{
		ExtID:         const4calendarius.ExtensionID,
		HandlersCount: 26,
		DelayersCount: 1,
	})

	if item := happeningDboFactory.NewItemDbo(); item == nil {
		t.Fatal("expected non-nil item dbo")
	}
	if mod := happeningDboFactory.NewSpaceModuleDbo(); mod == nil {
		t.Fatal("expected non-nil space module dbo")
	}
}

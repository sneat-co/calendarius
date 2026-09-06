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
		HandlersCount: 23,
		DelayersCount: 1,
	})
}

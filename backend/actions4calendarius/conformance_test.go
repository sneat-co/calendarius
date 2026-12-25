package actions4calendarius

import (
	"testing"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendariustest"
)

// TestMemoryServiceConformsToContract runs the shared convo4calendarius
// conformance suite against memoryService, the fake used throughout this
// package's tests. A fake that behaves BETTER than the real service hides
// exactly the bug this suite exists to catch: memoryService here used to
// return a ClarificationError from ResolveContacts itself, which let the
// real convoservice4calendarius implementation return a bare, unwrapped
// error on the same path while every test using this fake kept passing.
// Users saw "calendarius contact resolver returned 0 contacts for 1
// participants" before that was fixed reactively.
// Running the identical suite here and against the real service in the
// calendarius repo is what would have caught that drift immediately.
func TestMemoryServiceConformsToContract(t *testing.T) {
	convo4calendariustest.RunServiceConformance(t, func(t *testing.T, contacts []convo4calendarius.Contact) convo4calendarius.Service {
		t.Helper()
		return &memoryService{contacts: contacts}
	})
}

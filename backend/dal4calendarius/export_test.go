package dal4calendarius

import (
	"testing"

	"github.com/sneat-co/sneat-go-core/coretypes"
)

// registerManagingExtensionForTest registers ext for one test and removes it
// when the test ends. Only this package's tests can unregister: production has
// no way to, because a registration lasts for the life of the process.
func registerManagingExtensionForTest(t *testing.T, ext ManagingExtension) {
	t.Helper()
	RegisterManagingExtension(ext)
	t.Cleanup(func() { unregisterManagingExtension(ext.ID) })
}

func unregisterManagingExtension(id coretypes.ExtID) {
	managingExtensionsMu.Lock()
	defer managingExtensionsMu.Unlock()
	delete(managingExtensions, id)
}

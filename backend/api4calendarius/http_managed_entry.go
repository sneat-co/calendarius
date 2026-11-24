package api4calendarius

import (
	"errors"

	"github.com/sneat-co/calendarius/backend/dal4calendarius"
)

// managedEntryCode is the error code of the managed-entry refusal in the
// routes that map their errors themselves.
const managedEntryCode = "managed_entry"

// managedEntryMessage returns the refusal's own message ("This show is
// managed in QnAStage") when err is a managed-entry refusal, else "".
func managedEntryMessage(err error) string {
	var managed *dal4calendarius.ManagedEntryError
	if errors.As(err, &managed) {
		return managed.Error()
	}
	return ""
}

package facade4calendarius

import (
	"fmt"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
)

// validateCallerSuppliedContactSpaces refuses a participant reference naming a
// Space other than the one the request is authorized for.
//
// The contact refs on this request are caller-supplied: a ShortSpaceModuleItemRef
// carries its own SpaceID, and a value different from the request's produces a
// full cross-space ItemRef that used to be persisted unchecked. Two consequences,
// and the second is why this runs FIRST:
//
//  1. the forged ref persists on the happening and renders as a phantom roster
//     entry -- a data-integrity defect today, and a self-service authorization
//     grant once a Window is derived from such a link;
//  2. getHappeningContactRecords loads each contact from the CALLER-SUPPLIED
//     spaceID, so an ungated request performs a cross-space READ whose
//     found/not-found outcome is an existence oracle over another organisation's
//     contacts.
//
// So this is called before the records are fetched, not merely before they are
// written: refusing after the read would leave the oracle open.
//
// The rule itself lives in linkage and is provenance-scoped -- a CALLER may not
// name a foreign Space, while the storage layer stays free for a future
// server-side link flow holding confirmed authority in both Spaces. See
// facade4linkage.ValidateCallerSuppliedItemRef.
func validateCallerSuppliedContactSpaces(request dto4calendarius.HappeningContactsRequest) error {
	for i, contactRef := range request.Contacts {
		if contactRef.SpaceID == "" || contactRef.SpaceID == request.SpaceID {
			continue // same-space: the normal shape
		}
		ref := facade4contactus.NewContactFullRef(contactRef.SpaceID, contactRef.ID)
		if err := facade4linkage.ValidateCallerSuppliedItemRef(request.SpaceID, ref); err != nil {
			return fmt.Errorf("contacts[%d]: %w", i, err)
		}
	}
	return nil
}

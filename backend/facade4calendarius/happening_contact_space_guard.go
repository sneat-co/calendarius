package facade4calendarius

import (
	"fmt"
	"strings"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
	"github.com/strongo/validation"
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
		// EVERY ref goes through the shared rule -- no short-circuit on an empty
		// SpaceID. That skip was B'-GAP-2: the forged space can ride in the ID
		// field instead ({ID: "victim@otherschool", SpaceID: ""}), which took the
		// "same-space" branch and was never checked. The shared guard parses the
		// suffix out of the ItemID, so building the ref the way the caller's
		// input resolves is enough to catch both spellings.
		var ref dbo4linkage.ItemRef
		if contactRef.SpaceID == "" {
			// R5.2a: refuse a "@"-suffixed bare ID BEFORE calling
			// NewContactRefSameSpace. That constructor's underlying
			// coretypes.NewItemRefSameSpace panics on any "@" in its argument, so
			// letting a smuggled "victim@otherschool" reach it would 500 one stack
			// frame earlier than the original bug this guard exists to close --
			// the exact failure mode this fix is supposed to prevent, not just
			// relocate. dbo4linkage.ShortSpaceModuleItemRef.Validate already
			// refuses this shape at the DTO layer, so in the normal request flow
			// this branch never fires -- but this guard must not depend on that
			// upstream check to stay non-panicking on its own.
			if strings.Contains(contactRef.ID, dbo4linkage.SpaceItemIDSeparator) {
				return validation.NewErrBadRequestFieldValue(fmt.Sprintf("contacts[%d]", i),
					fmt.Sprintf("must be a bare record id without a %q space suffix"+
						" (put the space in the spaceID field): %q", dbo4linkage.SpaceItemIDSeparator, contactRef.ID))
			}
			ref = facade4contactus.NewContactRefSameSpace(contactRef.ID)
		} else {
			ref = facade4contactus.NewContactFullRef(contactRef.SpaceID, contactRef.ID)
		}
		if err := facade4linkage.ValidateCallerSuppliedItemRef(request.SpaceID, ref); err != nil {
			return fmt.Errorf("contacts[%d]: %w", i, err)
		}
	}
	return nil
}

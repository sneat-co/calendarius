package facade4calendarius

import (
	"context"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/strongo/validation"
)

// RemoveParticipantsFromHappening unlinks contacts from a happening. Removal is
// deliberately role-agnostic and the request carries no role -- see
// dto4calendarius.RemoveHappeningContactsRequest for why it is its own type.
func RemoveParticipantsFromHappening(ctx facade.ContextWithUser, request dto4calendarius.RemoveHappeningContactsRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}

	if err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			return removeParticipantsFromHappeningTxWorker(ctx, tx, params, request)
		}, dal4calendarius.AllowManagedEntry); err != nil { // people and roles stay open on a managed show
		return fmt.Errorf("failed to remove participant from happening: %w", err)
	}
	return nil
}

func removeParticipantsFromHappeningTxWorker(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, removeRequest dto4calendarius.RemoveHappeningContactsRequest) error {
	// Adapted once, here, so the cross-space guards below are the SAME code the
	// add path runs rather than a second copy that can drift.
	request := removeRequest.AsHappeningContactsRequest()
	// B': see the add path. Gate caller-supplied foreign spaces before the
	// normalisation below and before any record is fetched.
	if err := validateCallerSuppliedContactSpaces(request); err != nil {
		return err
	}
	for i := range request.Contacts {
		// Contacts splice is holding non-pointer structs so we need to use index
		if request.Contacts[i].SpaceID == "" {
			request.Contacts[i].SpaceID = request.SpaceID
		}
	}
	// Removing a contact removes every role it holds. A show role it holds
	// may only be removed by whoever may remove that role (show_role_grants.go),
	// and that is checked against the stored entry, so a show-role key whose
	// contact document is gone can still be cleaned up.
	// (The callback runs after the happening was read.)
	_, err := getHappeningContactRecordsAllowingMissing(ctx, tx, &request, params, func(contactID string) bool {
		return len(dbo4calendarius.ShowRolesInRelated(happeningOrBrief(params).Related)[contactID]) > 0
	})
	if err != nil {
		return err
	}
	entry := happeningOrBrief(params)
	heldShowRoles := dbo4calendarius.ShowRolesInRelated(entry.Related)
	var showRoleChanges []showRoleChange
	for _, contact := range request.Contacts {
		for _, role := range heldShowRoles[contact.ID] {
			showRoleChanges = append(showRoleChanges, showRoleChange{contactID: contact.ID, role: role, removed: true})
		}
	}
	if err = refuseDirectViewerChange(params.Happening.Data, showRoleChanges); err != nil {
		return err
	}
	if err = authorizeShowRoleChanges(ctx, tx, params.Space, params.UserID(),
		entry, showRoleChanges); err != nil {
		return fmt.Errorf("%w; remove_participants removes every role of a contact", err)
	}
	for _, contact := range request.Contacts {
		switch params.Happening.Data.Type {
		case dbo4calendarius.HappeningTypeSingle:
			// nothing to do
		case dbo4calendarius.HappeningTypeRecurring:
			contactShortRef := dbmodels.NewSpaceItemID(contact.SpaceID, contact.ID)
			updates := removeContactFromHappeningBriefInContactusSpaceDbo(params.SpaceModuleEntry, params.Happening, contactShortRef)
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, updates...)
			params.SpaceModuleEntry.Record.MarkAsChanged()
		default:
			return fmt.Errorf("invalid happenning record: %w",
				validation.NewErrBadRecordFieldValue("type",
					fmt.Sprintf("unknown value: [%v]", params.Happening.Data.Type)))
		}

		contactRef := facade4contactus.NewContactRefSameSpace(contact.ID)
		params.HappeningUpdates = append(
			params.HappeningUpdates,
			dbo4linkage.RemoveRelatedAndID(
				params.Space.ID,
				&params.Happening.Data.WithRelated,
				&params.Happening.Data.WithRelatedIDs,
				contactRef,
			)...,
		)
		params.Happening.Record.MarkAsChanged()
	}

	return nil
}

func removeContactFromHappeningBriefInContactusSpaceDbo(
	calendariusSpace dal4calendarius.CalendariusSpaceEntry,
	happening dbo4calendarius.HappeningEntry,
	contactShortRef dbmodels.SpaceItemID,
) (updates []update.Update) {
	calendarHappeningBrief := calendariusSpace.Data.GetRecurringHappeningBrief(happening.ID)
	if calendarHappeningBrief == nil {
		return nil
	}
	contactRef := facade4contactus.NewContactRefSameSpace(contactShortRef.ItemID())
	updates = calendarHappeningBrief.RemoveRelatedItem(contactRef)
	for i, u := range updates {
		updates[i] = update.ByFieldPath(append([]string{dbo4calendarius.RecurringHappeningsField, happening.ID}, u.FieldPath()...), u.Value())
	}
	return updates
}

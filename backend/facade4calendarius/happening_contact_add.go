package facade4calendarius

import (
	"context"
	"fmt"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func AddParticipantsToHappening(ctx facade.ContextWithUser, request dto4calendarius.HappeningContactsRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}

	if err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			return addParticipantToHappeningTxWorker(ctx, tx, params, request)
		}, dal4calendarius.AllowManagedEntry); err != nil { // people and roles stay open on a managed show
		return fmt.Errorf("failed to add participant to happening: %w", err)
	}
	return nil
}

func addParticipantToHappeningTxWorker(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.HappeningContactsRequest) error {
	// B': before ANY record is fetched -- getHappeningContactRecords reads each
	// contact from the caller-supplied spaceID, so gating after it would leave a
	// cross-space existence oracle open.
	if err := validateCallerSuppliedContactSpaces(request); err != nil {
		return err
	}
	_, err := getHappeningContactRecords(ctx, tx, &request, params)
	if err != nil {
		return err
	}
	// Show roles are restricted; see
	// show_role_grants.go. Other roles keep the any-member rule and read
	// nothing more.
	var showRoleChanges []showRoleChange
	for _, contact := range request.Contacts {
		if role := contact.RoleOrDefault(); dbo4calendarius.IsHappeningShowRole(role) {
			showRoleChanges = append(showRoleChanges, showRoleChange{contactID: contact.ID, role: role})
		}
	}
	if err = refuseDirectViewerChange(params.Happening.Data, showRoleChanges); err != nil {
		return err
	}
	if err = authorizeShowRoleGrants(ctx, tx, params.Space, params.UserID(),
		happeningOrBrief(params), showRoleChanges); err != nil {
		return err
	}
	// Granting a show role the contact already holds is a re-grant: the key is
	// written again with this user as created.by (provenance), on the record
	// and on the recurring brief alike.
	for _, change := range showRoleChanges {
		forgetRole(params.Happening.Data.Related, change.contactID, change.role)
		if params.SpaceModuleEntry.Data != nil {
			if brief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(params.Happening.ID); brief != nil {
				forgetRole(brief.Related, change.contactID, change.role)
			}
		}
	}

	switch params.Happening.Data.Type {
	case dbo4calendarius.HappeningTypeSingle:
		break // No special processing needed
	case dbo4calendarius.HappeningTypeRecurring:
		updates, err := addContactsToHappeningBriefInSpaceDbo(params.Started, params.UserID(), params.SpaceModuleEntry, params.Happening, request.Contacts)
		if err != nil {
			return err
		}
		params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, updates...)
		params.SpaceModuleEntry.Record.MarkAsChanged()
	default:
		return fmt.Errorf("invalid happenning record: %w",
			validation.NewErrBadRecordFieldValue("type",
				fmt.Sprintf("unknown value: [%v]", params.Happening.Data.Type)))
	}

	var updates []update.Update
	for _, contactShortRef := range request.Contacts {
		contactRef := facade4contactus.NewContactRefSameSpace(contactShortRef.ID)
		// APPEND: assigning here would keep only the last contact's updates, so
		// adding several participants at once silently linked just one of them.
		contactUpdates, err := processRelatedCommand(
			&params.Happening.Data.WithRelated,
			params.Started,
			params.UserID(),
			dbo4linkage.RelationshipItemRolesCommand{
				ItemRef: contactRef,
				Add: &dbo4linkage.RolesCommand{
					// Was the hardcoded literal "participant". The role is
					// validated against the closed vocabulary in
					// HappeningContactRef.Validate, which
					// AddParticipantsToHappening runs before this worker.
					// dbo4linkage accepts ANY non-empty role string (see
					// RelatedItem.validateRelationships), so the DTO layer is
					// the only place an unknown role can be refused.
					RolesOfItem: []string{contactShortRef.RoleOrDefault()},
				},
			},
		)
		if err != nil {
			return err
		}
		updates = append(updates, contactUpdates...)
	}
	// Rebuild the denormalized search index once after every relationship has
	// been applied. AddRelationshipAndID emits a relatedIDs update per contact;
	// Firestore rejects duplicate field paths in one Update call.
	updates = append(updates, dbo4linkage.UpdateRelatedIDs(
		params.Space.ID,
		&params.Happening.Data.WithRelated,
		&params.Happening.Data.WithRelatedIDs,
	)...)
	if len(updates) > 0 {
		params.HappeningUpdates = append(params.HappeningUpdates, updates...)
		params.Happening.Record.MarkAsChanged()
	}

	return nil
}

func addContactsToHappeningBriefInSpaceDbo(
	now time.Time,
	userID string,
	calendariusSpace dal4calendarius.CalendariusSpaceEntry,
	happening dbo4calendarius.HappeningEntry,
	contactRefs []dto4calendarius.HappeningContactRef,
) (updates []update.Update, err error) {
	if len(contactRefs) == 0 {
		return nil, nil
	}
	happeningBriefPointer := calendariusSpace.Data.GetRecurringHappeningBrief(happening.ID)
	if happeningBriefPointer == nil {
		// Rebuilt from the record through the ONE shared projection, so adding
		// a participant to a happening whose brief is missing cannot silently
		// drop its tags (or the next field added to the brief).
		happeningBriefPointer = dbo4calendarius.NewCalendarHappeningBriefFromDbo(happening.Data)
	}
	for _, contactShortRef := range contactRefs {
		contactRef := facade4contactus.NewContactRefSameSpace(contactShortRef.ID)

		// APPEND: the previous code both overwrote the accumulated updates.
		contactUpdates, err := processRelatedCommand(
			&happeningBriefPointer.WithRelated,
			now,
			userID,
			dbo4linkage.RelationshipItemRolesCommand{
				ItemRef: contactRef,
				Add: &dbo4linkage.RolesCommand{
					// Must resolve the role the SAME way the happening record
					// does, or the brief and the record would disagree about
					// who the teacher is.
					RolesOfItem: []string{contactShortRef.RoleOrDefault()},
				},
			})
		if err != nil {
			return nil, err
		}
		updates = append(updates, contactUpdates...)
	}

	hFieldPath := []string{dbo4calendarius.RecurringHappeningsField, happening.ID}
	for i, u := range updates {
		updates[i] = update.ByFieldPath(append(hFieldPath, u.FieldPath()...), u.Value())
	}
	if calendariusSpace.Data.RecurringHappenings == nil {
		calendariusSpace.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
	}
	calendariusSpace.Data.RecurringHappenings[happening.ID] = happeningBriefPointer
	return updates, nil
}

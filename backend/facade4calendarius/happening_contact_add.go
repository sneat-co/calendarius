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
	"github.com/sneat-co/sneat-go-core/coretypes"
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
		}); err != nil {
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

	switch params.Happening.Data.Type {
	case dbo4calendarius.HappeningTypeSingle:
		break // No special processing needed
	case dbo4calendarius.HappeningTypeRecurring:
		var updates []update.Update
		if updates, err = addContactsToHappeningBriefInSpaceDbo(ctx, tx, params.Started, params.UserID(), params.SpaceModuleEntry, params.Happening, request.Contacts); err != nil {
			return fmt.Errorf("failed to add member to happening brief in team DTO: %w", err)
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
		if contactShortRef.SpaceID == request.SpaceID {
			contactShortRef.SpaceID = ""
		}
		var contactRef dbo4linkage.ItemRef
		if contactShortRef.SpaceID == "" {
			contactRef = facade4contactus.NewContactRefSameSpace(contactShortRef.ID)
		} else {
			contactRef = facade4contactus.NewContactFullRef(contactShortRef.SpaceID, contactShortRef.ID)
		}
		// APPEND: assigning here would keep only the last contact's updates, so
		// adding several participants at once silently linked just one of them.
		var contactUpdates []update.Update
		if contactUpdates, err = params.Happening.Data.ProcessRelatedCommand(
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
		); err != nil {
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

	return err
}

func addContactsToHappeningBriefInSpaceDbo(
	_ context.Context,
	_ dal.ReadwriteTransaction,
	now time.Time,
	userID string,
	calendariusSpace dal4calendarius.CalendariusSpaceEntry,
	happening dbo4calendarius.HappeningEntry,
	contactRefs []dto4calendarius.HappeningContactRef,
) (updates []update.Update, err error) {
	if len(contactRefs) == 0 {
		return updates, fmt.Errorf("no contacts to add to happening")
	}
	spaceID := coretypes.SpaceID(calendariusSpace.Key.Parent().ID.(string))
	happeningBriefPointer := calendariusSpace.Data.GetRecurringHappeningBrief(happening.ID)
	if happeningBriefPointer == nil {
		// Rebuilt from the record through the ONE shared projection, so adding
		// a participant to a happening whose brief is missing cannot silently
		// drop its tags (or the next field added to the brief).
		happeningBriefPointer = dbo4calendarius.NewCalendarHappeningBriefFromDbo(happening.Data)
	}
	for _, contactShortRef := range contactRefs {
		if contactShortRef.SpaceID == spaceID {
			contactShortRef.SpaceID = ""
		}
		var contactRef dbo4linkage.ItemRef
		if contactShortRef.SpaceID == "" {
			contactRef = facade4contactus.NewContactRefSameSpace(contactShortRef.ID)
		} else {
			contactRef = facade4contactus.NewContactFullRef(contactShortRef.SpaceID, contactShortRef.ID)
		}

		// APPEND, and check the error: the previous code both overwrote the
		// accumulated updates and discarded every error but the last one's.
		var contactUpdates []update.Update
		contactUpdates, err = happeningBriefPointer.ProcessRelatedCommand(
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
			return nil, fmt.Errorf("failed to add participant %s to happening brief: %w", contactRef.ID(), err)
		}
		updates = append(updates, contactUpdates...)
	}

	hFieldPath := []string{dbo4calendarius.RecurringHappeningsField, happening.ID}
	for i, u := range updates {
		v := u.Value()
		if fieldPath := u.FieldPath(); len(fieldPath) == 0 {
			updates[i] = update.ByFieldPath(append(hFieldPath, u.FieldName()), v)
		} else {
			updates[i] = update.ByFieldPath(append(hFieldPath, fieldPath...), v)
		}
	}
	calendariusSpace.Data.RecurringHappenings[happening.ID] = happeningBriefPointer
	return
}

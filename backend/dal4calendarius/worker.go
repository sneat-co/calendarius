package dal4calendarius

import (
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

type CalendariusSpaceWorkerParams = dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]

type HappeningWorkerParams struct {
	*CalendariusSpaceWorkerParams
	Happening        dbo4calendarius.HappeningEntry
	HappeningUpdates []update.Update
}

type HappeningWorker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) (err error)

func RunHappeningSpaceWorker(
	ctx facade.ContextWithUser,
	request dto4calendarius.HappeningRequest,
	happeningWorker HappeningWorker,
) (err error) {
	if err = request.Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}
	moduleSpaceWorker := func(
		ctx facade.ContextWithUser,
		tx dal.ReadwriteTransaction,
		moduleSpaceParams *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo],
	) (err error) {
		params := &HappeningWorkerParams{
			CalendariusSpaceWorkerParams: moduleSpaceParams,
			Happening:                    dbo4calendarius.NewHappeningEntry(request.SpaceID, request.HappeningID),
		}
		if err = tx.Get(ctx, params.Happening.Record); err != nil {
			if record.IsNotFound(err) {
				params.Happening.Data.Type = request.HappeningType
			} else {
				return fmt.Errorf("failed to get happening: %w", err)
			}
		}

		if err = happeningWorker(ctx, tx, params); err != nil {
			return err
		}
		eventMutation := params.Happening.Data.Kind == dbo4calendarius.HappeningKindEvent &&
			(len(params.HappeningUpdates) > 0 || params.Happening.Record.HasChanged())
		if eventMutation {
			if params.Happening.Data.Version >= calendariusmodels.EventHappeningMaxSafeInteger {
				return fmt.Errorf("event Happening version cannot be incremented beyond %d", calendariusmodels.EventHappeningMaxSafeInteger)
			}
			params.Happening.Data.Version++
			params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("version", params.Happening.Data.Version))
			if err = params.Happening.Data.Validate(); err != nil {
				return fmt.Errorf("event Happening is invalid after mutation: %w", err)
			}
		}
		if len(params.HappeningUpdates) > 0 {
			if err = tx.Update(ctx, params.Happening.Key, params.HappeningUpdates); err != nil {
				return fmt.Errorf("failed to update happening record: %w", err)
			}
		}
		// The brief is refreshed FROM the happening record, so it may only be
		// written when that record actually exists. On a brief-only path the
		// happening data is a near-empty shell (its type comes from the request,
		// nothing else), and writing it would replace a real brief -- title,
		// slots, prices, participants and all -- with that shell.
		if len(params.SpaceModuleUpdates) == 0 &&
			params.Happening.Record.Exists() &&
			params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring &&
			(len(params.HappeningUpdates) > 0 || params.Happening.Record.HasChanged()) &&
			params.SpaceModuleEntry.Data != nil /* Special case when for example we cancel happening on a specific date */ {
			recurringHappening := params.SpaceModuleEntry.Data.RecurringHappenings[params.Happening.ID]
			if recurringHappening == nil {
				recurringHappening = new(dbo4calendarius.CalendarHappeningBrief)
				if params.SpaceModuleEntry.Data.RecurringHappenings == nil {
					params.SpaceModuleEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
				}
				params.SpaceModuleEntry.Data.RecurringHappenings[params.Happening.ID] = recurringHappening
			}
			recurringHappening.HappeningBase = params.Happening.Data.HappeningBase
			recurringHappening.WithRelated = params.Happening.Data.WithRelated
			// Write the WHOLE brief. A field-path update replaces the stored value
			// at recurringHappenings.{happeningID}, so writing just HappeningBase
			// here silently drops `related` — losing every participant of the
			// happening from the brief that consumers read for member rollups.
			moduleSpaceParams.SpaceModuleUpdates = append(moduleSpaceParams.SpaceModuleUpdates,
				update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID},
					recurringHappening))
			moduleSpaceParams.SpaceModuleEntry.Record.MarkAsChanged()
		}
		return nil
	}
	return RunCalendariusSpaceWorker(ctx, request.SpaceRequest, moduleSpaceWorker)
}

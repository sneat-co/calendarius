package facade4calendarius

import (
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
)

// DeleteHappening deletes happening
func DeleteHappening(ctx facade.ContextWithUser, request dto4calendarius.HappeningRequest) (err error) {
	if err = request.Validate(); err != nil {
		return
	}
	return dal4calendarius.RunHappeningSpaceWorker(ctx, request,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) (err error) {
			return deleteHappeningTx(ctx, tx, params, request)
		},
	)
}

func deleteHappeningTx(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.HappeningRequest) (err error) {
	if !params.Happening.Record.Exists() || params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
		if err = tx.Get(ctx, params.SpaceModuleEntry.Record); err != nil {
			return
		}
	}
	// Deleting the entry drops every show role on it: each needs the right to
	// remove it (show_role_grants.go).
	entry := happeningOrBrief(params)
	if err = authorizeShowRoleChanges(ctx, tx, params.Space, params.UserID(), entry,
		showRoleChangesBetween(entry.Related, nil)); err != nil {
		return fmt.Errorf("%w; delete_happening removes every role on the entry", err)
	}
	if !params.Happening.Record.Exists() || params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
		if happeningBrief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(request.HappeningID); happeningBrief != nil {
			delete(params.SpaceModuleEntry.Data.RecurringHappenings, request.HappeningID)
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates,
				update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID}, update.DeleteField))
			params.SpaceModuleEntry.Record.MarkAsChanged()
		}
	}
	if params.Happening.Record.Exists() {
		if err = dal4calendarius.WriteSingleCalendarChange(ctx, tx, params.CalendariusSpaceWorkerParams, request.SpaceID, request.HappeningID,
			dbo4calendarius.ProjectSingleCalendar(request.SpaceID, entry), dbo4calendarius.SingleCalendarProjection{}); err != nil {
			return err
		}
		if err = tx.Delete(ctx, params.Happening.Key); err != nil {
			return fmt.Errorf("failed to delete happening record: %w", err)
		}
	}
	return err
}

// happeningOrBrief is the entry as stored: its own record when there is one,
// else (an old recurring happening kept only as a brief) its brief.
func happeningOrBrief(params *dal4calendarius.HappeningWorkerParams) *dbo4calendarius.HappeningDbo {
	if params.Happening.Record.Exists() {
		return params.Happening.Data
	}
	entry := new(dbo4calendarius.HappeningDbo)
	if params.SpaceModuleEntry.Data != nil {
		if brief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(params.Happening.ID); brief != nil {
			entry.HappeningBase = brief.HappeningBase
			entry.Related = brief.Related
		}
	}
	return entry
}

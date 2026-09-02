package delays4calendarius

import (
	"context"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/delaying"
)

func InitDelaying(mustRegisterFunc func(key string, i any) delaying.Delayer) {
	updateHappeningBriefDelayer = mustRegisterFunc(delayUpdateHappeningBriefName, delayedUpdateHappeningBrief)
}

func DelayUpdateHappeningBrief(ctx context.Context, userID string, spaceID coretypes.SpaceID, happeningID string) (err error) {
	return updateHappeningBriefDelayer.EnqueueWork(ctx, delaying.With(const4calendarius.QueueHappeningBrief, delayUpdateHappeningBriefName, 0), userID, spaceID, happeningID)
}

const delayUpdateHappeningBriefName = "updateHappeningBriefDelayer"

var updateHappeningBriefDelayer delaying.Delayer

func delayedUpdateHappeningBrief(ctx context.Context, userID string, spaceID coretypes.SpaceID, happeningID string) (err error) {
	request := dto4spaceus.SpaceItemRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		ID:           happeningID,
	}
	ctxWithUser := facade.NewContextWithUserID(ctx, userID)
	return dal4spaceus.RunSpaceItemWorker(ctxWithUser,
		request,
		const4calendarius.ExtensionID,
		new(dbo4calendarius.CalendariusSpaceDbo),
		const4calendarius.HappeningsCollection,
		new(dbo4calendarius.HappeningDbo),
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.SpaceItemWorkerParams[*dbo4calendarius.CalendariusSpaceDbo, *dbo4calendarius.HappeningDbo]) (err error) {
			if err = params.GetRecords(ctx, tx, params.SpaceModuleEntry.Record); err != nil {
				return err
			}
			if params.SpaceItem.Record.Exists() {
				// This worker REPLACES the whole brief, so anything the
				// projection forgets is erased -- the participant-wipe bug
				// class. Build it through the one shared projection so a new
				// brief field cannot be lost here again.
				brief := dbo4calendarius.NewCalendarHappeningBriefFromDbo(params.SpaceItem.Data)
				if params.SpaceModuleEntry.Data.RecurringHappenings == nil {
					params.SpaceModuleEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief, 1)
				}
				params.SpaceModuleEntry.Data.RecurringHappenings[params.SpaceItem.ID] = brief
				params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, params.SpaceItem.ID}, *brief))
				// PRE-EXISTING DEFECT, surfaced by
				// TestDelayedUpdateHappeningBriefKeepsTags: neither branch here
				// marked the record as changed, and dal4spaceus refuses to
				// apply updates to an unmarked record
				// ("space module record should be marked as changed before
				// applying updates"), so this worker could never have written
				// anything. It is latent rather than live -- nothing enqueues
				// DelayUpdateHappeningBrief today -- but it is the brief write
				// path tags must survive, so it is fixed here rather than left
				// as a trap for the first caller.
				params.SpaceModuleEntry.Record.MarkAsChanged()
			} else if params.SpaceModuleEntry.Data.RecurringHappenings[params.SpaceItem.ID] != nil {
				delete(params.SpaceModuleEntry.Data.RecurringHappenings, params.SpaceItem.ID)
				params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.DeleteByFieldPath(dbo4calendarius.RecurringHappeningsField, happeningID))
				params.SpaceModuleEntry.Record.MarkAsChanged()
			}
			return nil
		},
	)
}

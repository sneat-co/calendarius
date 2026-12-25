package facade4calendarius

import (
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
)

// GetRecurringHappeningBriefs returns the recurring-happening briefs stored on the calendarius space document (id → brief).
func GetRecurringHappeningBriefs(ctx facade.ContextWithUser, request dto4spaceus.SpaceRequest) (briefs map[string]*dbo4calendarius.CalendarHappeningBrief, err error) {
	if err = request.Validate(); err != nil {
		return
	}
	err = dal4calendarius.RunCalendariusSpaceWorker(ctx, request,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) (err error) {
			// The runner checks membership only before the transaction: check it again here.
			if err = params.GetRecords(ctx, tx); err != nil {
				return err
			}
			briefs = params.SpaceModuleEntry.Data.RecurringHappenings
			return nil
		},
	)
	if err != nil {
		err = fmt.Errorf("GetRecurringHappeningBriefs(): %w", err)
	}
	return
}

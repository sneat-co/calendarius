package facade4calendarius

import (
	"fmt"
	"reflect"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// happeningsCollectionRef returns the dalgo collection ref that points to
//
//	spaces/{spaceID}/ext/calendarius/happenings
func happeningsCollectionRef(spaceID coretypes.SpaceID) dal.CollectionRef {
	spaceKey := dbo4spaceus.NewSpaceKey(spaceID)
	moduleKey := record.NewKeyWithParentAndID(spaceKey, dbo4spaceus.SpaceModulesCollection, string(moduleID))
	return dal.NewCollectionRef(happeningsCollection, "", moduleKey)
}

// GetActiveSingleHappenings returns active one-time ("single") happenings of the space.
func GetActiveSingleHappenings(ctx facade.ContextWithUser, request dto4spaceus.SpaceRequest) (happenings []dbo4calendarius.HappeningEntry, err error) {
	if err = request.Validate(); err != nil {
		return
	}
	err = dal4calendarius.RunCalendariusSpaceWorker(ctx, request,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) (err error) {
			// The runner checks membership only before the transaction: check it again here.
			if err = params.GetRecords(ctx, tx); err != nil {
				return err
			}
			collRef := happeningsCollectionRef(request.SpaceID)
			q := dal.NewQueryBuilder(dal.From(collRef)).
				WhereField("type", dal.Equal, dbo4calendarius.HappeningTypeSingle).
				WhereField("status", dal.Equal, dbo4calendarius.HappeningStatusActive).
				Limit(100).
				SelectIntoRecord(func() record.Record {
					return record.NewRecordWithIncompleteKey(happeningsCollection, reflect.String, new(dbo4calendarius.HappeningDbo))
				})
			var records []record.Record
			if records, err = dal.ExecuteQueryAndReadAllToRecords(ctx, q, tx); err != nil {
				return fmt.Errorf("failed to query single happenings: %w", err)
			}
			happenings = make([]dbo4calendarius.HappeningEntry, 0, len(records))
			for _, rec := range records {
				id, _ := rec.Key().ID.(string)
				dbo, _ := rec.Data().(*dbo4calendarius.HappeningDbo)
				happenings = append(happenings, dbo4calendarius.NewHappeningEntryWithDbo(request.SpaceID, id, dbo))
			}
			return nil
		},
	)
	if err != nil {
		err = fmt.Errorf("GetActiveSingleHappenings(): %w", err)
	}
	return
}

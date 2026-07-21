package facade4calendarius

import (
	"context"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// GetByID loads a happening by ID into dto and returns its record. dto MUST be a
// pointer: dal.Get unmarshals the stored data into it, so a value copy would
// leave the caller's struct unpopulated.
func GetByID(ctx context.Context, getter dal.ReadSession, spaceID coretypes.SpaceID, happeningID string, dto *dbo4calendarius.HappeningDbo) (record dalrecord.Record, err error) {
	record = dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), dto)
	return record, getter.Get(ctx, record)
}

// GetForUpdate loads a happening for update inside a transaction (see GetByID).
func GetForUpdate(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, happeningID string, dto *dbo4calendarius.HappeningDbo) (record dalrecord.Record, err error) {
	return GetByID(ctx, tx, spaceID, happeningID, dto)
}

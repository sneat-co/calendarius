package facade4calendarius

import (
	"context"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
)

// GetSystemHappeningByID loads a happening from the spaceless system namespace
// /ext/calendarius/happenings/{happeningID} as specified by sneat-specs
// Decision 0002.  Use this for happenings that belong to no space, such as
// ToGethered Regular Activities (HappeningKindActivity).
func GetSystemHappeningByID(ctx context.Context, getter dal.ReadSession, happeningID string) (entry dbo4calendarius.HappeningEntry, err error) {
	entry = dbo4calendarius.NewSystemHappeningEntry(happeningID)
	err = getter.Get(ctx, entry.Record)
	return
}

// GetSystemHappeningForUpdate loads a system-namespace happening within a
// read-write transaction.  See GetSystemHappeningByID for path semantics.
func GetSystemHappeningForUpdate(ctx context.Context, tx dal.ReadwriteTransaction, happeningID string) (entry dbo4calendarius.HappeningEntry, err error) {
	return GetSystemHappeningByID(ctx, tx, happeningID)
}

// InsertSystemHappening inserts a new happening in the spaceless system
// namespace.  The caller is responsible for populating entry.Data before
// calling this function and for running inside a transaction when atomicity
// with other writes is required.
func InsertSystemHappening(ctx context.Context, tx dal.ReadwriteTransaction, happeningID string, dto *dbo4calendarius.HappeningDbo) (entry dbo4calendarius.HappeningEntry, err error) {
	entry = dbo4calendarius.NewSystemHappeningEntryWithDbo(happeningID, dto)
	err = tx.Insert(ctx, entry.Record)
	return
}

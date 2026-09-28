package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteHappening_RequestValidationFails(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	err := DeleteHappening(ctx, dto4calendarius.HappeningRequest{})
	assert.Error(t, err)
}

func TestDeleteHappening_SingleHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Single to delete",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"once": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-10", Time: "16:00"},
						End:   dbo4calendarius.DateTime{Time: "17:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				}},
			},
		},
	}
	resp, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
	require.NoError(t, err)

	err = DeleteHappening(ctxWithUser, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  resp.ID,
	})
	require.NoError(t, err)

	// Verify happening record is deleted
	hRecord := dalrecord.NewRecord(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, resp.ID))
	err = db.Get(ctx, hRecord)
	assert.True(t, dalrecord.IsNotFound(err))
}

func TestDeleteHappening_RecurringHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	err := DeleteHappening(ctxWithUser, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  happeningID,
	})
	require.NoError(t, err)

	// Verify happening record is deleted
	hRecord := dalrecord.NewRecord(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID))
	err = db.Get(ctx, hRecord)
	assert.True(t, dalrecord.IsNotFound(err))

	// Verify brief is deleted from space record
	spaceModuleEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, spaceModuleEntry.Record))
	assert.Nil(t, spaceModuleEntry.Data.GetRecurringHappeningBrief(happeningID))
}

func TestDeleteHappening_RecurringHappeningBriefAlreadyMissing(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	// Remove brief beforehand
	spaceModuleEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Get(ctx, spaceModuleEntry.Record); err != nil {
			return err
		}
		delete(spaceModuleEntry.Data.RecurringHappenings, happeningID)
		return tx.Set(ctx, spaceModuleEntry.Record)
	}))

	err := DeleteHappening(ctxWithUser, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  happeningID,
	})
	require.NoError(t, err)

	// Verify happening record is deleted
	hRecord := dalrecord.NewRecord(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID))
	err = db.Get(ctx, hRecord)
	assert.True(t, dalrecord.IsNotFound(err))
}

func TestDeleteHappening_BriefOnlyExists(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Seed brief directly into space module record, but no happening record
	const briefOnlyID = "brief-only-1"
	spaceModuleEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Get(ctx, spaceModuleEntry.Record); err != nil {
			return err
		}
		if spaceModuleEntry.Data.RecurringHappenings == nil {
			spaceModuleEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
		}
		spaceModuleEntry.Data.RecurringHappenings[briefOnlyID] = &dbo4calendarius.CalendarHappeningBrief{
			HappeningBase: recurringHappeningBriefWithTags().HappeningBase,
		}
		return tx.Set(ctx, spaceModuleEntry.Record)
	}))

	err := DeleteHappening(ctxWithUser, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  briefOnlyID,
	})
	require.NoError(t, err)

	// Verify brief was deleted from space module record
	freshSpaceModuleEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, freshSpaceModuleEntry.Record))
	assert.Nil(t, freshSpaceModuleEntry.Data.GetRecurringHappeningBrief(briefOnlyID))
}

type failingGetSpaceModuleDB struct {
	dal.DB
	err error
}

func (f *failingGetSpaceModuleDB) RunReadwriteTransaction(ctx context.Context, fTx dal.RWTxWorker, options ...dal.TransactionOption) error {
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrappedTx := &failingGetSpaceModuleTx{
			ReadwriteTransaction: tx,
			err:                  f.err,
		}
		return fTx(ctx, wrappedTx)
	}, options...)
}

type failingGetSpaceModuleTx struct {
	dal.ReadwriteTransaction
	err error
}

func (f *failingGetSpaceModuleTx) Get(ctx context.Context, record dalrecord.Record) error {
	if record.Key().Collection() == dbo4spaceus.SpaceModulesCollection {
		return f.err
	}
	return f.ReadwriteTransaction.Get(ctx, record)
}

func TestDeleteHappening_GetSpaceModuleFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	failDB := &failingGetSpaceModuleDB{
		DB:  db,
		err: errors.New("failed to get space module"),
	}
	ctxFail := facade.WithSneatDB(ctx, failDB)
	ctxFailWithUser := facade.NewContextWithUserID(ctxFail, pricesTestUserID)

	err := DeleteHappening(ctxFailWithUser, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  happeningID,
	})
	assert.Error(t, err)
}

func TestDeleteHappening_DeleteHappeningRecordFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	failDB := &failingDeleteDB{
		DB:  db,
		err: errors.New("disk failure on delete"),
	}
	ctxFail := facade.WithSneatDB(ctx, failDB)
	ctxFailWithUser := facade.NewContextWithUserID(ctxFail, pricesTestUserID)

	err := DeleteHappening(ctxFailWithUser, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  happeningID,
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to delete happening record")
}

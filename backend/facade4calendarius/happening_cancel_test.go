package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCancelHappening_RequestValidationFails(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	err := CancelHappening(ctx, dto4calendarius.CancelHappeningRequest{})
	assert.Error(t, err)
}

func TestCancelHappening_MissingOrUnknownType(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Happening with missing type (use raw map to bypass Set validation)
	rawNoType := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-no-type"),
		map[string]any{
			"title":  "No Type",
			"status": dbo4calendarius.HappeningStatusActive,
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rawNoType)
	}))

	err := CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "h-no-type",
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening record has no type")

	// Happening with unknown type
	rawUnknownType := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-unknown-type"),
		map[string]any{
			"type":   "alien",
			"title":  "Alien Type",
			"status": dbo4calendarius.HappeningStatusActive,
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rawUnknownType)
	}))

	err = CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "h-unknown-type",
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening has unknown type: alien")
}

func TestCancelSingleHappening_Statuses(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Missing status
	rawNoStatus := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-no-status"),
		map[string]any{
			"type":  dbo4calendarius.HappeningTypeSingle,
			"title": "No Status",
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rawNoStatus)
	}))

	err := CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "h-no-status",
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "[status]")

	// Invalid record on validate (e.g. empty Title)
	rawBadValidate := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-bad-validate"),
		map[string]any{
			"type":   dbo4calendarius.HappeningTypeSingle,
			"status": dbo4calendarius.HappeningStatusActive,
			"title":  "",
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rawBadValidate)
	}))

	err = CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "h-bad-validate",
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening record is not valid")

	// Already canceled or deleted
	for _, status := range []string{
		dbo4calendarius.HappeningStatusCanceled,
		dbo4calendarius.HappeningStatusDeleted,
	} {
		rawCanceled := dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-"+status),
			map[string]any{
				"type":   dbo4calendarius.HappeningTypeSingle,
				"status": status,
				"title":  "Happening " + status,
			},
		)
		require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Set(ctx, rawCanceled)
		}))

		err = CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  "h-" + status,
			},
		})
		assert.NoError(t, err)
	}

	// Unknown or unsupported status (e.g. "paused")
	rawPaused := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-paused"),
		map[string]any{
			"type":   dbo4calendarius.HappeningTypeSingle,
			"status": "paused",
			"title":  "Paused Happening",
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rawPaused)
	}))

	err = CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "h-paused",
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "only active happening can be canceled but happening is in status=[paused]")
}

func TestCancelRecurringHappening_BriefMissingOrInvalid(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Create a real happening, then remove brief from space record
	happeningID := createTaggedHappening(t, ctxWithUser)
	spaceModuleEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Get(ctx, spaceModuleEntry.Record); err != nil {
			return err
		}
		delete(spaceModuleEntry.Data.RecurringHappenings, happeningID)
		return tx.Set(ctx, spaceModuleEntry.Record)
	}))

	err := CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening brief is not found in space record")

	// Recurring happening whose brief fails validation (e.g. invalid tag with space)
	hBadBriefID := createTaggedHappening(t, ctxWithUser)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Get(ctx, spaceModuleEntry.Record); err != nil {
			return err
		}
		brief := spaceModuleEntry.Data.GetRecurringHappeningBrief(hBadBriefID)
		brief.Tags = []string{" invalid tag "}
		return dal.WithoutValidation(tx).Set(ctx, spaceModuleEntry.Record)
	}))

	err = CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  hBadBriefID,
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening brief in team record is not valid")
}

func TestCancelRecurringHappening_GetMultiFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	failDB := &failingGetMultiDB{
		DB:  db,
		err: errors.New("db getmulti network error"),
	}
	ctxFail := facade.WithSneatDB(ctx, failDB)
	ctxFailWithUser := facade.NewContextWithUserID(ctxFail, pricesTestUserID)

	err := CancelHappening(ctxFailWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to cancel happening")
}

func TestCancelRecurringHappening_CalendarDayValidationFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	// Seed calendar day with a corrupt adjustment (use raw map to bypass Set validation)
	rawDay := dalrecord.NewRecordWithData(
		dbo4calendarius.NewCalendarDayKey(pricesTestSpaceID, "2026-09-10"),
		map[string]any{
			"happeningIDs": []string{happeningID},
			"happeningAdjustments": map[string]any{
				"corrupt": nil,
			},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rawDay)
	}))

	err := CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "calendar day record is not valid")
}

type failingInsertDB struct {
	dal.DB
	err error
}

func (f *failingInsertDB) RunReadwriteTransaction(ctx context.Context, fTx dal.RWTxWorker, options ...dal.TransactionOption) error {
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrappedTx := &failingInsertTx{
			ReadwriteTransaction: tx,
			err:                  f.err,
		}
		return fTx(ctx, wrappedTx)
	}, options...)
}

type failingInsertTx struct {
	dal.ReadwriteTransaction
	err error
}

func (f *failingInsertTx) Insert(ctx context.Context, record dalrecord.Record, options ...dal.InsertOption) error {
	return f.err
}

func TestCancelRecurringHappening_InsertFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	failDB := &failingInsertDB{
		DB:  db,
		err: errors.New("insert calendar day failed"),
	}
	ctxFail := facade.WithSneatDB(ctx, failDB)
	ctxFailWithUser := facade.NewContextWithUserID(ctxFail, pricesTestUserID)

	err := CancelHappening(ctxFailWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to create calendar day record")
}

type failingUpdateDB struct {
	dal.DB
	err error
}

func (f *failingUpdateDB) RunReadwriteTransaction(ctx context.Context, fTx dal.RWTxWorker, options ...dal.TransactionOption) error {
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrappedTx := &failingUpdateTx{
			ReadwriteTransaction: tx,
			err:                  f.err,
		}
		return fTx(ctx, wrappedTx)
	}, options...)
}

type failingUpdateTx struct {
	dal.ReadwriteTransaction
	err error
}

func (f *failingUpdateTx) Update(ctx context.Context, key *dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	return f.err
}

func TestCancelRecurringHappening_UpdateFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	// First create the calendar day record with one cancellation
	require.NoError(t, CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
		Reason: "reason 1",
	}))

	// Now try to update with a new reason, but fail Update
	failDB := &failingUpdateDB{
		DB:  db,
		err: errors.New("update calendar day failed"),
	}
	ctxFail := facade.WithSneatDB(ctx, failDB)
	ctxFailWithUser := facade.NewContextWithUserID(ctxFail, pricesTestUserID)

	err := CancelHappening(ctxFailWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
		Reason: "reason 2",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to update calendar day record")
}

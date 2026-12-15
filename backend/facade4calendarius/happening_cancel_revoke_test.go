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
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRevokeHappeningCancellation_ValidationFailed(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	req := dto4calendarius.CancelHappeningRequest{}
	err := RevokeHappeningCancellation(ctx, req)
	assert.Error(t, err)
}

func TestRevokeHappeningCancellation_SingleHappeningWithDateRejection(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "One-off event",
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

	err = RevokeHappeningCancellation(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  resp.ID,
		},
		Date:   "2026-09-10",
		SlotID: "once",
	})
	assert.Error(t, err)
	assert.True(t, errors.Is(err, facade.ErrBadRequest))
}

func TestRevokeHappeningCancellation_SingleHappeningWithoutDate(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "One-off event",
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

	// Cancel the single happening
	cancelReq := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  resp.ID,
		},
		Reason: "personal reasons",
	}
	require.NoError(t, CancelHappening(ctxWithUser, cancelReq))

	// Verify it was canceled
	happeningDbo := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, resp.ID), happeningDbo)
	require.NoError(t, db.Get(ctx, rec))
	assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, happeningDbo.Status)
	assert.NotNil(t, happeningDbo.Cancellation)

	// Revoke cancellation
	revokeReq := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  resp.ID,
		},
	}
	require.NoError(t, RevokeHappeningCancellation(ctxWithUser, revokeReq))

	// Verify cancellation removed using fresh struct
	freshHappeningDbo := new(dbo4calendarius.HappeningDbo)
	freshRec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, resp.ID), freshHappeningDbo)
	require.NoError(t, db.Get(ctx, freshRec))
	assert.Equal(t, dbo4calendarius.HappeningStatusActive, freshHappeningDbo.Status)
	assert.Nil(t, freshHappeningDbo.Cancellation)
}

func TestRevokeHappeningCancellation_RecurringHappeningWithoutDate(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	// Cancel the recurring happening entirely
	cancelReq := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Reason: "weather",
	}
	require.NoError(t, CancelHappening(ctxWithUser, cancelReq))

	// Verify brief in space record is canceled
	spaceBrief := readRecurringBriefByID(t, ctx, db, happeningID)
	assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, spaceBrief.Status)
	assert.NotNil(t, spaceBrief.Cancellation)

	// Revoke cancellation
	revokeReq := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
	}
	require.NoError(t, RevokeHappeningCancellation(ctxWithUser, revokeReq))

	// Verify brief in space record has cancellation removed
	spaceBrief = readRecurringBriefByID(t, ctx, db, happeningID)
	assert.Equal(t, dbo4calendarius.HappeningStatusActive, spaceBrief.Status)
	assert.Nil(t, spaceBrief.Cancellation)
}

func TestRemoveCancellationFromHappeningBriefInSpaceModuleEntry_BriefMissing(t *testing.T) {
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, "missing-h")

	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID),
			SpaceModuleEntry:  spaceModule,
		},
		Happening: happening,
	}
	params.Space = space

	// Should safely return without panicking or modifying updates
	removeCancellationFromHappeningBriefInSpaceModuleEntry(params)
	assert.Empty(t, params.SpaceModuleUpdates)
}

type mockDeleteTx struct {
	dal.ReadwriteTransaction
	deleteFn func(ctx context.Context, key *dalrecord.Key) error
}

func (m mockDeleteTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, key)
	}
	return nil
}

func TestRemoveCancellationFromCalendarDay_DeleteFails(t *testing.T) {
	ctx := context.Background()
	tx := mockDeleteTx{
		deleteFn: func(ctx context.Context, key *dalrecord.Key) error {
			return errors.New("delete failed")
		},
	}

	calendarDay := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2026-09-10")
	cancellation := dbo4calendarius.Cancellation{Reason: "sick"}
	calendarDay.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		"h1": {
			Slots: map[string]*dbo4calendarius.SlotAdjustment{
				"s1": {
					Cancellation: &cancellation,
				},
			},
		},
	}

	err := removeCancellationFromCalendarDay(ctx, tx, "h1", "s1", nil, "", calendarDay)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to delete calendar day record")
}

func TestRevokeHappeningCancellation_GetMultiFails(t *testing.T) {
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

	err := RevokeHappeningCancellation(ctxFailWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to revoke happening cancellation")
}

type failingGetMultiDB struct {
	dal.DB
	err error
}

func (f *failingGetMultiDB) RunReadwriteTransaction(ctx context.Context, fTx dal.RWTxWorker, options ...dal.TransactionOption) error {
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrappedTx := &failingGetMultiTx{
			ReadwriteTransaction: tx,
			err:                  f.err,
		}
		return fTx(ctx, wrappedTx)
	}, options...)
}

type failingGetMultiTx struct {
	dal.ReadwriteTransaction
	err       error
	callCount int
}

func (f *failingGetMultiTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	f.callCount++
	if f.callCount >= 2 {
		return f.err
	}
	return f.ReadwriteTransaction.GetMulti(ctx, records)
}

func TestRevokeHappeningCancellation_CalendarDayDeleteFailsInRevoke(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	// Cancel a slot occurrence to seed the calendar day record with valid cancellation
	require.NoError(t, CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
		Reason: "sick",
	}))

	failDB := &failingDeleteDB{
		DB:  db,
		err: errors.New("db delete network error"),
	}
	ctxFail := facade.WithSneatDB(ctx, failDB)
	ctxFailWithUser := facade.NewContextWithUserID(ctxFail, pricesTestUserID)

	err := RevokeHappeningCancellation(ctxFailWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "weekly",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to remove cancellation from calendar day record")
}

type failingDeleteDB struct {
	dal.DB
	err error
}

func (f *failingDeleteDB) RunReadwriteTransaction(ctx context.Context, fTx dal.RWTxWorker, options ...dal.TransactionOption) error {
	return f.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrappedTx := &failingDeleteTx{
			ReadwriteTransaction: tx,
			err:                  f.err,
		}
		return fTx(ctx, wrappedTx)
	}, options...)
}

type failingDeleteTx struct {
	dal.ReadwriteTransaction
	err error
}

func (f *failingDeleteTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	return f.err
}

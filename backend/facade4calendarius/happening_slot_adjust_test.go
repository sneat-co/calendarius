package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

type slotAdjustMockTx struct {
	dal.ReadwriteTransaction
	failGet       error
	failUpdate    error
	failDelete    error
	failInsert    error
	mockGetRecord func(record dalrecord.Record) error
}

func (tx slotAdjustMockTx) Get(ctx context.Context, record dalrecord.Record) error {
	if tx.failGet != nil {
		return tx.failGet
	}
	if tx.mockGetRecord != nil {
		return tx.mockGetRecord(record)
	}
	return tx.ReadwriteTransaction.Get(ctx, record)
}

func (tx slotAdjustMockTx) Update(ctx context.Context, key *dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	if tx.failUpdate != nil {
		return tx.failUpdate
	}
	return tx.ReadwriteTransaction.Update(ctx, key, updates, preconditions...)
}

func (tx slotAdjustMockTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	if tx.failDelete != nil {
		return tx.failDelete
	}
	return tx.ReadwriteTransaction.Delete(ctx, key)
}

func (tx slotAdjustMockTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	if tx.failInsert != nil {
		return tx.failInsert
	}
	return tx.ReadwriteTransaction.Insert(ctx, record, opts...)
}

type slotAdjustMockDB struct {
	dal.DB
	txWrapper func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
}

func (m slotAdjustMockDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrapped := tx
		if m.txWrapper != nil {
			wrapped = m.txWrapper(tx)
		}
		return f(ctx, wrapped)
	}, options...)
}

func TestCancelSlotAdjustment_ValidationAndSingleType(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), pricesTestUserID)

	// Validation error (empty space ID)
	if err := CancelSlotAdjustment(ctxWithUser, dto4calendarius.HappeningDateSlotIDRequest{}); err == nil {
		t.Fatal("expected validation error for empty request")
	}

	// Single happening error
	single := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, "single-h")
	single.Data.Type = dbo4calendarius.HappeningTypeSingle
	single.Data.Status = dbo4calendarius.HappeningStatusActive
	single.Data.Title = "Single"
	single.Data.UserIDs = []string{pricesTestUserID}
	single.Data.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	single.Data.Dates = []string{"2026-09-01"}
	single.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"s1": {
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
					End:   dbo4calendarius.DateTime{Date: "2026-09-01", Time: "11:00"},
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, single.Record)
	}); err != nil {
		t.Fatal(err)
	}

	req := dto4calendarius.HappeningDateSlotIDRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:   "single-h",
			HappeningType: dbo4calendarius.HappeningTypeSingle,
		},
		Date:   "2026-09-01",
		SlotID: "s1",
	}
	if err := CancelSlotAdjustment(ctxWithUser, req); err == nil || !strings.Contains(err.Error(), "only recurring happenings can be adjusted") {
		t.Fatalf("expected single happening rejection, got: %v", err)
	}
}

func TestAdjustSlot_ValidationAndSingleType(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), pricesTestUserID)

	// Validation error
	if err := AdjustSlot(ctxWithUser, dto4calendarius.HappeningSlotDateRequest{}); err == nil {
		t.Fatal("expected validation error for empty request")
	}

	// Single happening error
	single := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, "single-h")
	single.Data.Type = dbo4calendarius.HappeningTypeSingle
	single.Data.Status = dbo4calendarius.HappeningStatusActive
	single.Data.Title = "Single"
	single.Data.UserIDs = []string{pricesTestUserID}
	single.Data.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	single.Data.Dates = []string{"2026-09-01"}
	single.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"s1": {
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
					End:   dbo4calendarius.DateTime{Date: "2026-09-01", Time: "11:00"},
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		},
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, single.Record)
	}); err != nil {
		t.Fatal(err)
	}

	req := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:   "single-h",
			HappeningType: dbo4calendarius.HappeningTypeSingle,
		},
		Date: "2026-09-01",
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s1",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
						End:   dbo4calendarius.DateTime{Date: "2026-09-01", Time: "11:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
			},
		},
	}
	if err := AdjustSlot(ctxWithUser, req); err == nil || !strings.Contains(err.Error(), "only recurring happenings can be adjusted") {
		t.Fatalf("expected single happening rejection, got: %v", err)
	}
}

func TestCancelAdjustment_DirectCases(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	req := dto4calendarius.HappeningDateSlotIDRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Date:   "2026-09-01",
		SlotID: "weekly",
	}

	outage := errors.New("outage")

	// 1. CalendarDay not found -> returns nil
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := cancelAdjustment(ctx, tx, nil, req, noShowRoleCancelCheck); err != nil {
			t.Fatalf("expected nil for missing day, got: %v", err)
		}
		return nil
	})

	// 2. tx.Get returns error
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxGetFail := slotAdjustMockTx{ReadwriteTransaction: tx, failGet: outage}
		if err := cancelAdjustment(ctx, mockTxGetFail, nil, req, noShowRoleCancelCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Get, got: %v", err)
		}
		return nil
	})

	saveDay := func(day dbo4calendarius.CalendarDayEntry) {
		if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Set(ctx, day.Record)
		}); err != nil {
			t.Fatal(err)
		}
	}

	// 3. slotAdjustment == nil -> returns nil
	day3 := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2026-09-01")
	day3.Data.HappeningIDs = []string{pricesTestHappeningID}
	saveDay(day3)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := cancelAdjustment(ctx, tx, nil, req, noShowRoleCancelCheck); err != nil {
			t.Fatalf("expected nil for missing slot adjustment, got: %v", err)
		}
		return nil
	})

	// 4a. Single happening & single slot -> Delete fails
	day4 := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2026-09-01")
	day4.Data.HappeningIDs = []string{pricesTestHappeningID}
	day4.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		pricesTestHappeningID: {
			Slots: map[string]*dbo4calendarius.SlotAdjustment{
				"weekly": {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}},
			},
		},
	}
	saveDay(day4)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxDeleteFail := slotAdjustMockTx{ReadwriteTransaction: tx, failDelete: outage}
		if err := cancelAdjustment(ctx, mockTxDeleteFail, nil, req, noShowRoleCancelCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Delete, got: %v", err)
		}
		return nil
	})

	// 4b. Delete succeeds
	saveDay(day4)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := cancelAdjustment(ctx, tx, nil, req, noShowRoleCancelCheck); err != nil {
			t.Fatalf("expected success from Delete, got: %v", err)
		}
		return nil
	})

	// 5. 2 happenings: update fails / succeeds on deleting happening
	req2 := req
	req2.Date = "2026-09-02"
	day5 := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2026-09-02")
	day5.Data.HappeningIDs = []string{pricesTestHappeningID, "other-h"}
	day5.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		pricesTestHappeningID: {
			Slots: map[string]*dbo4calendarius.SlotAdjustment{
				"weekly": {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}},
			},
		},
		"other-h": {
			Slots: map[string]*dbo4calendarius.SlotAdjustment{
				"slot-2": {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}},
			},
		},
	}
	saveDay(day5)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxUpdateFail := slotAdjustMockTx{ReadwriteTransaction: tx, failUpdate: outage}
		if err := cancelAdjustment(ctx, mockTxUpdateFail, nil, req2, noShowRoleCancelCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Update, got: %v", err)
		}
		return nil
	})
	saveDay(day5)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := cancelAdjustment(ctx, tx, nil, req2, noShowRoleCancelCheck); err != nil {
			t.Fatalf("expected success from Update, got: %v", err)
		}
		return nil
	})

	// 6. 1 happening with 2 slots: update fails / succeeds on deleting single slot
	req3 := req
	req3.Date = "2026-09-03"
	day6 := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2026-09-03")
	day6.Data.HappeningIDs = []string{pricesTestHappeningID}
	day6.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		pricesTestHappeningID: {
			Slots: map[string]*dbo4calendarius.SlotAdjustment{
				"weekly": {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}},
				"s2":     {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}},
			},
		},
	}
	saveDay(day6)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxUpdateFail := slotAdjustMockTx{ReadwriteTransaction: tx, failUpdate: outage}
		if err := cancelAdjustment(ctx, mockTxUpdateFail, nil, req3, noShowRoleCancelCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Update slot, got: %v", err)
		}
		return nil
	})
	saveDay(day6)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := cancelAdjustment(ctx, tx, nil, req3, noShowRoleCancelCheck); err != nil {
			t.Fatalf("expected success from Update slot, got: %v", err)
		}
		return nil
	})
}

func TestAdjustSlotInCalendarDay_DirectCases(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	validSlot := dto4calendarius.HappeningSlotWithID{
		ID: "weekly",
		HappeningSlot: dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "14:00"},
					End:   dbo4calendarius.DateTime{Date: "2026-09-01", Time: "15:00"},
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		},
	}
	req := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Date: "2026-09-01",
		Slot: validSlot,
	}

	outage := errors.New("outage")

	// 1. tx.Get fails with non-not-found error
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxGetFail := slotAdjustMockTx{ReadwriteTransaction: tx, failGet: outage}
		if err := adjustSlotInCalendarDay(ctx, mockTxGetFail, nil, req, noShowRoleCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Get, got: %v", err)
		}
		return nil
	})

	// 2. Day doesn't exist -> Insert fails
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxInsertFail := slotAdjustMockTx{ReadwriteTransaction: tx, failInsert: outage}
		if err := adjustSlotInCalendarDay(ctx, mockTxInsertFail, nil, req, noShowRoleCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Insert, got: %v", err)
		}
		return nil
	})

	// 3. Day doesn't exist -> Insert succeeds
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := adjustSlotInCalendarDay(ctx, tx, nil, req, noShowRoleCheck); err != nil {
			t.Fatalf("expected success from Insert, got: %v", err)
		}
		return nil
	})

	// 4. Day exists: slot already exists, happeningID already in happeningIDs (happeningIDsChanged = false)
	// Update fails
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxUpdateFail := slotAdjustMockTx{ReadwriteTransaction: tx, failUpdate: outage}
		if err := adjustSlotInCalendarDay(ctx, mockTxUpdateFail, nil, req, noShowRoleCheck); err == nil || !errors.Is(err, outage) {
			t.Fatalf("expected outage from Update, got: %v", err)
		}
		return nil
	})

	// Update succeeds
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := adjustSlotInCalendarDay(ctx, tx, nil, req, noShowRoleCheck); err != nil {
			t.Fatalf("expected success from Update, got: %v", err)
		}
		return nil
	})

	// 5. Day exists: slot doesn't exist, happeningID is new (happeningIDsChanged = true)
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		reqOtherHappening := req
		reqOtherHappening.HappeningID = "new-h"
		if err := adjustSlotInCalendarDay(ctx, tx, nil, reqOtherHappening, noShowRoleCheck); err != nil {
			t.Fatalf("expected success from new happening adjustment on existing day, got: %v", err)
		}
		return nil
	})

	// 6. Day exists: happeningAdjustment exists but Slots map is nil
	dayEntry := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2026-09-02")
	dayEntry.Data.HappeningIDs = []string{pricesTestHappeningID}
	dayEntry.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		pricesTestHappeningID: {}, // Slots is nil
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dayEntry.Record)
	}); err != nil {
		t.Fatal(err)
	}
	reqDay2 := req
	reqDay2.Date = "2026-09-02"
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := adjustSlotInCalendarDay(ctx, tx, nil, reqDay2, noShowRoleCheck); err != nil {
			t.Fatalf("expected success when happeningAdjustment.Slots was nil, got: %v", err)
		}
		return nil
	})

	// 7. Validation failure: calendarDay data invalid
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		mockTxGetCorrupt := slotAdjustMockTx{
			ReadwriteTransaction: tx,
			mockGetRecord: func(r dalrecord.Record) error {
				day := r.Data().(*dbo4calendarius.CalendarDayDbo)
				day.HappeningIDs = []string{pricesTestHappeningID}
				day.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
					"corrupt": nil,
				}
				return nil
			},
		}
		if err := adjustSlotInCalendarDay(ctx, mockTxGetCorrupt, nil, req, noShowRoleCheck); err == nil {
			t.Fatal("expected validation error for invalid calendar day data")
		}
		return nil
	})
}

func TestCancelSlotAdjustment_And_AdjustSlot_EndToEnd(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), pricesTestUserID)

	adjustReq := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:   pricesTestHappeningID,
			HappeningType: dbo4calendarius.HappeningTypeRecurring,
		},
		Date: "2026-09-01",
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "weekly",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "14:00"},
						End:   dbo4calendarius.DateTime{Date: "2026-09-01", Time: "15:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
			},
		},
	}
	if err := AdjustSlot(ctxWithUser, adjustReq); err != nil {
		t.Fatalf("AdjustSlot failed: %v", err)
	}

	cancelReq := dto4calendarius.HappeningDateSlotIDRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:   pricesTestHappeningID,
			HappeningType: dbo4calendarius.HappeningTypeRecurring,
		},
		Date:   "2026-09-01",
		SlotID: "weekly",
	}
	if err := CancelSlotAdjustment(ctxWithUser, cancelReq); err != nil {
		t.Fatalf("CancelSlotAdjustment failed: %v", err)
	}

	// Worker error: unauthorized user
	ctxUnauthorized := facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), "nonmember")
	if err := AdjustSlot(ctxUnauthorized, adjustReq); err == nil {
		t.Fatal("expected error for unauthorized user")
	}
	if err := CancelSlotAdjustment(ctxUnauthorized, cancelReq); err == nil {
		t.Fatal("expected error for unauthorized user")
	}

	// Worker callback error: mock DB failure on calendar day
	outage := errors.New("outage")
	mockDB := slotAdjustMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return slotAdjustMockTx{
				ReadwriteTransaction: tx,
				mockGetRecord: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.DaysCollection {
						return outage
					}
					return tx.Get(ctx, record)
				},
			}
		},
	}
	ctxMock := facade.NewContextWithUserID(facade.WithSneatDB(ctx, mockDB), pricesTestUserID)
	if err := AdjustSlot(ctxMock, adjustReq); err == nil || !errors.Is(err, outage) {
		t.Fatalf("expected outage from AdjustSlot callback, got: %v", err)
	}
	if err := CancelSlotAdjustment(ctxMock, cancelReq); err == nil || !errors.Is(err, outage) {
		t.Fatalf("expected outage from CancelSlotAdjustment callback, got: %v", err)
	}
}

// noShowRoleCheck stands in for the show-role check in tests of the day
// record itself; the check is tested in show_role_grants_test.go.
func noShowRoleCheck(_ *dbo4calendarius.SlotAdjustment, _ *dbo4calendarius.HappeningSlot) error {
	return nil
}

func noShowRoleCancelCheck(_ *dbo4calendarius.SlotAdjustment) error { return nil }

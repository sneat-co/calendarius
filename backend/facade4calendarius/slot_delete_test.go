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
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteSlot_ValidationFails(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	// Empty request fails validation
	err := DeleteSlot(ctx, dto4calendarius.DeleteHappeningSlotRequest{})
	assert.Error(t, err)
}

func TestDeleteSlot_NonexistentHappeningFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	err := DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  "nonexistent-happening",
			},
			SlotID: "s1",
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to delete happening")
}

func TestDeleteSlot_SingleHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Create single happening with 1 slot: s1
	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Single with 1 slot",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2026-09-10", Time: "10:00"},
							End:   dbo4calendarius.DateTime{Date: "2026-09-10", Time: "11:00"},
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				},
			},
		},
	}
	resp, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
	require.NoError(t, err)

	// 1. Delete slot "s1" (the only slot) -> status becomes deleted
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID: "s1",
		},
	})
	require.NoError(t, err)

	// Verify status is deleted
	hapRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, resp.ID), new(dbo4calendarius.HappeningDbo))
	require.NoError(t, db.Get(ctx, hapRecord))
	hapDbo := hapRecord.Data().(*dbo4calendarius.HappeningDbo)
	assert.Equal(t, dbo4calendarius.HappeningStatusDeleted, hapDbo.Status)

	// 3. Delete nonexistent slot when no slots left or slot not found -> no error
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID: "nonexistent",
		},
	})
	require.NoError(t, err)
}

func TestDeleteSlot_RecurringHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Create recurring happening with 2 slots: s1 (multiple weekdays) and s2
	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Recurring with 2 slots",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Time: "10:00"},
							End:   dbo4calendarius.DateTime{Time: "11:00"},
						},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2, dbo4calendarius.Wednesday2},
					},
				},
				"s2": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Time: "14:00"},
							End:   dbo4calendarius.DateTime{Time: "15:00"},
						},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Friday2},
					},
				},
			},
		},
	}
	resp, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
	require.NoError(t, err)

	// 1. Remove weekday Wednesday from s1
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID:  "s1",
			Weekday: string(dbo4calendarius.Wednesday2),
		},
	})
	require.NoError(t, err)

	// Verify weekday was removed
	hapRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, resp.ID), new(dbo4calendarius.HappeningDbo))
	require.NoError(t, db.Get(ctx, hapRecord))
	hapDbo := hapRecord.Data().(*dbo4calendarius.HappeningDbo)
	slotS1 := hapDbo.GetSlot("s1")
	require.NotNil(t, slotS1)
	assert.Equal(t, []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2}, slotS1.Weekdays)

	// 2. Remove weekday that is NOT present (no change)
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID:  "s1",
			Weekday: string(dbo4calendarius.Friday2),
		},
	})
	require.NoError(t, err)

	// 3. Remove weekday for nonexistent slot
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID:  "nonexistent-slot",
			Weekday: string(dbo4calendarius.Monday2),
		},
	})
	require.NoError(t, err)

	// 4. Delete entire slot "s1" (Weekday == "")
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID: "s1",
		},
	})
	require.NoError(t, err)

	// 5. Delete entire slot "s2" (last slot) -> status becomes deleted
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID: "s2",
		},
	})
	require.NoError(t, err)

	require.NoError(t, db.Get(ctx, hapRecord))
	assert.Equal(t, dbo4calendarius.HappeningStatusDeleted, hapDbo.Status)

	// 6. Delete already-deleted slot when brief status is already deleted (line 103 branch)
	err = DeleteSlot(ctxWithUser, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				HappeningID:  resp.ID,
			},
			SlotID: "s2",
		},
	})
	require.NoError(t, err)
}

func TestDeleteSlotTxWorker_EdgeCases(t *testing.T) {
	ctx := context.Background()

	// 1. Missing happening type
	paramsEmptyType := newSlotWorkerParams("h-empty-type")
	paramsEmptyType.Happening.Data.Type = ""
	err := deleteSlotTxWorker(ctx, nil, paramsEmptyType, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1"},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown happening type")

	// 2. Unknown happening type
	paramsBadType := newSlotWorkerParams("h-bad-type")
	paramsBadType.Happening.Data.Type = "invalid_type"
	err = deleteSlotTxWorker(ctx, nil, paramsBadType, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1"},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening has unknown type")

	// 3. Recurring happening when tx.Get fails
	paramsRecGetFail := newSlotWorkerParams("h-rec-fail")
	paramsRecGetFail.Happening.Data.Type = dbo4calendarius.HappeningTypeRecurring
	txFail := slotFailGetTx{err: errors.New("simulated space module get error")}
	err = deleteSlotTxWorker(ctx, txFail, paramsRecGetFail, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1"},
	})
	assert.EqualError(t, err, "simulated space module get error")

	// 4. removeSlotFromRecurringHappening when SpaceModuleEntry does not exist
	paramsRecNoExist := newSlotWorkerParams("h-rec-noexist")
	paramsRecNoExist.Happening.Data.Type = dbo4calendarius.HappeningTypeRecurring
	// SpaceModuleEntry is empty / not existing
	removeSlotFromRecurringHappening(ctx, paramsRecNoExist, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1"},
	})

	// 5. removeSlotFromHappeningBriefInSpaceRecord when brief is nil
	paramsNoBrief := newSlotWorkerParams("h-rec-nobrief")
	paramsNoBrief.SpaceModuleEntry.Record = dalrecord.NewRecordWithData(
		dal4calendarius.NewCalendariusSpaceKey(pricesTestSpaceID),
		&dbo4calendarius.CalendariusSpaceDbo{},
	)
	removeSlotFromHappeningBriefInSpaceRecord(paramsNoBrief, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1"},
	})

	// 6. removeSlotFromHappeningDbo when len(Slots) == 0
	paramsNoSlots := newSlotWorkerParams("h-no-slots")
	paramsNoSlots.Happening.Data.Slots = nil
	removeSlotFromHappeningDbo(ctx, paramsNoSlots, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1"},
	})

	// 7. removeSlotFromHappeningDbo with Weekday but slot is nil
	paramsSlotNil := newSlotWorkerParams("h-slot-nil")
	paramsSlotNil.Happening.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{}
	removeSlotFromHappeningDbo(ctx, paramsSlotNil, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "s1", Weekday: "mo"},
	})
}

type slotFailGetTx struct {
	dal.ReadwriteTransaction
	err error
}

func (t slotFailGetTx) Get(ctx context.Context, record dalrecord.Record) error {
	return t.err
}

func calendarSingleSlot(date string) dbo4calendarius.HappeningSlot {
	return dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing: dbo4calendarius.Timing{
			Start: dbo4calendarius.DateTime{Date: date, Time: "10:00"},
			End:   dbo4calendarius.DateTime{Date: date, Time: "11:00"},
		},
		Repeats: dbo4calendarius.RepeatPeriodOnce,
	}}
}

func createProjectedSingleFixture(t *testing.T, ctx facade.ContextWithUser, date string) dto4calendarius.HappeningRequest {
	t.Helper()
	slot := calendarSingleSlot(date)
	created, err := CreateHappening(ctx, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening: &dbo4calendarius.HappeningBrief{HappeningBase: dbo4calendarius.HappeningBase{
			Type: dbo4calendarius.HappeningTypeSingle, Kind: dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive, Title: "Walk",
			Slots: map[string]*dbo4calendarius.HappeningSlot{"first": &slot},
		}},
	})
	require.NoError(t, err)
	return dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  created.ID, HappeningType: dbo4calendarius.HappeningTypeSingle,
	}
}

func TestDeleteSingleSlotRefreshesCalendarDaysAndBounds(t *testing.T) {
	const first = "2027-01-11"
	for _, extra := range []string{first, "2027-01-12", "2027-01-18"} {
		t.Run(extra, func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			user := facade.NewContextWithUserID(ctx, pricesTestUserID)
			request := createProjectedSingleFixture(t, user, first)
			require.NoError(t, UpdateHappeningSlot(user, AddSlot, dto4calendarius.HappeningSlotRequest{
				HappeningRequest: request,
				Slot:             dto4calendarius.HappeningSlotWithID{ID: "extra", HappeningSlot: calendarSingleSlot(extra)},
			}))
			space := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
			day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, extra)
			if extra == "2027-01-18" {
				require.NoError(t, db.Get(ctx, space.Record))
				require.Contains(t, space.Data.SingleRefs, request.HappeningID)
				require.True(t, dalrecord.IsNotFound(db.Get(ctx, day.Record)))
			} else {
				require.NoError(t, db.Get(ctx, day.Record))
				require.Contains(t, day.Data.Singles[request.HappeningID].Slots, "extra")
			}

			require.NoError(t, DeleteSlot(user, dto4calendarius.DeleteHappeningSlotRequest{
				HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: request, SlotID: "extra"},
			}))
			record := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, request.HappeningID)
			require.NoError(t, db.Get(ctx, record.Record))
			require.Len(t, record.Data.Slots, 1)
			require.NotContains(t, record.Data.Slots, "extra")
			require.Equal(t, dbo4calendarius.HappeningStatusActive, record.Data.Status)
			require.Equal(t, []string{first}, record.Data.Dates)
			require.Equal(t, first, record.Data.DateMin)
			require.Equal(t, first, record.Data.DateMax)
			firstDay := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, first)
			require.NoError(t, db.Get(ctx, firstDay.Record))
			require.Len(t, firstDay.Data.Singles[request.HappeningID].Slots, 1)
			require.Contains(t, firstDay.Data.Singles[request.HappeningID].Slots, "first")
			if extra == "2027-01-12" {
				day = dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, extra)
				require.NoError(t, db.Get(ctx, day.Record))
				require.NotContains(t, day.Data.Singles, request.HappeningID)
			}
			if extra == "2027-01-18" {
				space = dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
				require.NoError(t, db.Get(ctx, space.Record))
				require.NotContains(t, space.Data.SingleRefs, request.HappeningID)
			}
		})
	}
}

func TestDeleteSlotRebuildsDatesWithAnEmptyLegacySlot(t *testing.T) {
	const date = "2027-01-11"
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	entry.Data.Type = dbo4calendarius.HappeningTypeSingle
	first, extra := calendarSingleSlot(date), calendarSingleSlot("2027-01-18")
	entry.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{"first": &first, "extra": &extra, "legacy": nil}
	params := &dal4calendarius.HappeningWorkerParams{Happening: entry}
	removeSlotFromHappeningDbo(context.Background(), params, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{SlotID: "extra"},
	})
	require.Equal(t, []string{date}, params.Happening.Data.Dates)
}

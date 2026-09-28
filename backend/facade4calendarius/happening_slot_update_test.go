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
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/strongoapp/with"
	"github.com/strongo/validation"
)

type slotFailGetMultiTx struct {
	dal.ReadwriteTransaction
	err error
}

func (t slotFailGetMultiTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	return t.err
}

func newSlotWorkerParams(happeningID string) *dal4calendarius.HappeningWorkerParams {
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	return &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, happeningID),
	}
}

func TestUpdateHappeningSlot_ValidationFails(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	err := UpdateHappeningSlot(ctx, AddSlot, dto4calendarius.HappeningSlotRequest{})
	assert.Error(t, err)
	assert.True(t, validation.IsBadRequestError(err))
}

func TestUpdateHappeningSlot_SingleHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Single with slot",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2026-09-10", Time: "10:00"},
							End:   dbo4calendarius.DateTime{Date: "2026-09-12", Time: "11:00"},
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

	// UpdateSlot on s1 with new dates
	updateReq := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  resp.ID,
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s1",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-08", Time: "09:00"},
						End:   dbo4calendarius.DateTime{Date: "2026-09-18", Time: "12:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
			},
		},
	}
	err = UpdateHappeningSlot(ctxWithUser, UpdateSlot, updateReq)
	require.NoError(t, err)

	// AddSlot with s2 (Start.Date set, End.Date empty)
	addReq := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  resp.ID,
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s2",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-05", Time: "08:00"},
						End:   dbo4calendarius.DateTime{Time: "09:00"},
					},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
			},
		},
	}
	err = UpdateHappeningSlot(ctxWithUser, AddSlot, addReq)
	require.NoError(t, err)
}

func TestUpdateHappeningSlot_RecurringHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Seed a recurring happening with brief in space module entry
	slotS1 := &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "10:00"},
				End:   dbo4calendarius.DateTime{Time: "11:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
		},
	}

	hDbo := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "rec1"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Recurring Happening",
				Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": slotS1},
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
		},
	)

	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		if err := tx.Set(ctx, hDbo); err != nil {
			return err
		}
		spaceEntry.Data.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
			"rec1": dbo4calendarius.NewCalendarHappeningBriefFromDbo(hDbo.Data().(*dbo4calendarius.HappeningDbo)),
		}
		return tx.Set(ctx, spaceEntry.Record)
	}))

	// 1. AddSlot with already existing slot "s1" -> fails
	addExistingReq := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "rec1",
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s1",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Time: "12:00"},
						End:   dbo4calendarius.DateTime{Time: "13:00"},
					},
					Repeats:  dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
				},
			},
		},
	}
	err := UpdateHappeningSlot(ctxWithUser, AddSlot, addExistingReq)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening already have slot")

	// 2. UpdateSlot with nonexistent slot "nonexistent" -> fails
	updateNonexistentReq := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "rec1",
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "nonexistent",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Time: "12:00"},
						End:   dbo4calendarius.DateTime{Time: "13:00"},
					},
					Repeats:  dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
				},
			},
		},
	}
	err = UpdateHappeningSlot(ctxWithUser, UpdateSlot, updateNonexistentReq)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "slot not found by SlotID=nonexistent")

	// 3. UpdateSlot with existing slot "s1" -> succeeds
	updateS1Req := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "rec1",
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s1",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Time: "14:00"},
						End:   dbo4calendarius.DateTime{Time: "15:00"},
					},
					Repeats:  dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Wednesday2},
				},
			},
		},
	}
	err = UpdateHappeningSlot(ctxWithUser, UpdateSlot, updateS1Req)
	require.NoError(t, err)

	// 4. AddSlot with new slot "s2" -> succeeds
	addS2Req := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  "rec1",
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s2",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Time: "16:00"},
						End:   dbo4calendarius.DateTime{Time: "17:00"},
					},
					Repeats:  dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
				},
			},
		},
	}
	err = UpdateHappeningSlot(ctxWithUser, AddSlot, addS2Req)
	require.NoError(t, err)
}

func TestUpdateHappeningSlotTxWorker_EdgeCases(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)

	// 1. GetRecords fails with custom transaction error
	params := newSlotWorkerParams("nonexistent")
	txErr := slotFailGetMultiTx{err: errors.New("simulated get_multi error")}
	req := dto4calendarius.HappeningSlotRequest{
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: "s1",
			HappeningSlot: dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
						End:   dbo4calendarius.DateTime{Time: "11:00"},
					},
				},
			},
		},
	}
	err := updateHappeningSlotTxWorker(ctx, txErr, params, AddSlot, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "simulated get_multi error")

	// 2. Existing slot not found on happening record during UpdateSlot
	hDboWithS1 := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-existing-s1"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeSingle,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Existing S1",
				Slots: map[string]*dbo4calendarius.HappeningSlot{
					"s1": {
						HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Timing: dbo4calendarius.Timing{
								Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
								End:   dbo4calendarius.DateTime{Time: "11:00"},
							},
							Repeats: dbo4calendarius.RepeatPeriodOnce,
						},
					},
				},
			},
			DatesFields: with.DatesFields{Dates: []string{"2026-09-01"}},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, hDboWithS1)
	}))
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-existing-s1")
		missingReq := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{
				ID: "s-missing",
				HappeningSlot: dbo4calendarius.HappeningSlot{
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
							End:   dbo4calendarius.DateTime{Time: "11:00"},
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				},
			},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, UpdateSlot, missingReq)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "slot not found by SlotID=s-missing")
		return nil
	}))

	// 3. Slots == nil on Happening record initializes map and succeeds
	// Also test happening with other type (e.g. unknown type) returns nil
	slot := dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
				End:   dbo4calendarius.DateTime{Time: "11:00"},
			},
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
	}
	hDboNoSlots := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-noslots"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningType("custom"),
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Custom Type",
				Slots:  nil,
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
			DatesFields: with.DatesFields{Dates: []string{"2026-09-01"}},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, hDboNoSlots)
	}))

	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-noslots")
		if err := tx.Get(ctx, p.Happening.Record); err != nil {
			return err
		}
		req := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{ID: "s1", HappeningSlot: slot},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, AddSlot, req)
		assert.NoError(t, err)
		assert.NotNil(t, p.Happening.Data.Slots)
		return nil
	}))

	// 4. Recurring happening where brief is nil (no brief in space module) -> returns nil
	recSlot := dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "10:00"},
				End:   dbo4calendarius.DateTime{Time: "11:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
		},
	}
	hDboRecNoBrief := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-nobrief"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "No Brief",
				Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": &recSlot},
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, hDboRecNoBrief)
	}))
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-nobrief")
		if err := tx.Get(ctx, p.Happening.Record); err != nil {
			return err
		}
		req := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{ID: "s1", HappeningSlot: recSlot},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, UpdateSlot, req)
		assert.NoError(t, err)
		return nil
	}))

	// 5. Recurring happening where brief is invalid BEFORE update
	hDboRecInvalidBrief := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-invalidbrief"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Invalid Brief",
				Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": &recSlot},
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		if err := tx.Set(ctx, hDboRecInvalidBrief); err != nil {
			return err
		}
		if spaceEntry.Data.RecurringHappenings == nil {
			spaceEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
		}
		invalidBrief := dbo4calendarius.NewCalendarHappeningBriefFromDbo(hDboRecInvalidBrief.Data().(*dbo4calendarius.HappeningDbo))
		invalidBrief.Title = "" // makes brief invalid
		spaceEntry.Data.RecurringHappenings["h-invalidbrief"] = invalidBrief
		return dal.WithoutValidation(tx).Set(ctx, spaceEntry.Record)
	}))
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-invalidbrief")
		if err := tx.Get(ctx, p.Happening.Record); err != nil {
			return err
		}
		req := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{ID: "s1", HappeningSlot: recSlot},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, UpdateSlot, req)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "happening brief is not valid before update")
		return nil
	}))

	// 6. Unsupported put mode on recurring happening
	hDboRecValid := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-recvalid"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Valid Recurring",
				Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": &recSlot},
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		if err := tx.Set(ctx, hDboRecValid); err != nil {
			return err
		}
		if spaceEntry.Data.RecurringHappenings == nil {
			spaceEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
		}
		delete(spaceEntry.Data.RecurringHappenings, "h-invalidbrief")
		spaceEntry.Data.RecurringHappenings["h-recvalid"] = dbo4calendarius.NewCalendarHappeningBriefFromDbo(hDboRecValid.Data().(*dbo4calendarius.HappeningDbo))
		return tx.Set(ctx, spaceEntry.Record)
	}))
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-recvalid")
		if err := tx.Get(ctx, p.Happening.Record); err != nil {
			return err
		}
		req := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{ID: "s1", HappeningSlot: recSlot},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, PutMode("Unsupported"), req)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported put mode")
		return nil
	}))

	// 7. happeningBrief.Validate() fails AFTER update:
	// If slot added has invalid data (e.g. invalid weekday), slot.Validate() fails inside brief.Validate()
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-recvalid")
		if err := tx.Get(ctx, p.Happening.Record); err != nil {
			return err
		}
		badSlot := dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Time: "10:00"},
					End:   dbo4calendarius.DateTime{Time: "11:00"},
				},
				Repeats:  "invalid_repeat",
				Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
			},
		}
		req := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{ID: "s1", HappeningSlot: badSlot},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, UpdateSlot, req)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "happening brief is not valid after update")
		return nil
	}))

	// 8. happeningBrief does not have slot during UpdateSlot (even though happening record has it)
	hDboBriefMissingSlot := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "h-briefmissingslot"),
		&dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeRecurring,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Brief Missing Slot",
				Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": &recSlot},
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{pricesTestUserID}},
			WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
				WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
			},
		},
	)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		spaceEntry := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, spaceEntry.Record); err != nil {
			return err
		}
		if err := tx.Set(ctx, hDboBriefMissingSlot); err != nil {
			return err
		}
		briefWithoutS1 := dbo4calendarius.NewCalendarHappeningBriefFromDbo(hDboBriefMissingSlot.Data().(*dbo4calendarius.HappeningDbo))
		briefWithoutS1.Slots = map[string]*dbo4calendarius.HappeningSlot{
			"other": &recSlot,
		}
		spaceEntry.Data.RecurringHappenings["h-briefmissingslot"] = briefWithoutS1
		return tx.Set(ctx, spaceEntry.Record)
	}))
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p := newSlotWorkerParams("h-briefmissingslot")
		if err := tx.Get(ctx, p.Happening.Record); err != nil {
			return err
		}
		req := dto4calendarius.HappeningSlotRequest{
			Slot: dto4calendarius.HappeningSlotWithID{ID: "s1", HappeningSlot: recSlot},
		}
		err := updateHappeningSlotTxWorker(ctx, tx, p, UpdateSlot, req)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "slot not found by SlotID=s1")
		return nil
	}))
}

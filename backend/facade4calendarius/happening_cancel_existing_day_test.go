// Copyright (c) 2026 Sneat.co

package facade4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestAddCancellationToExistingCalendarDayRetainsOtherAdjustments(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	const (
		spaceID     = coretypes.SpaceID("space1")
		date        = "2026-09-08"
		happeningID = "music"
		slotID      = "tuesday"
	)
	existingCancellation := &dbo4calendarius.Cancellation{
		At: time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC),
		By: dbmodels.ByUser{UID: "other-user"},
	}
	day := dbo4calendarius.NewCalendarDayEntryWithDbo(spaceID, date, &dbo4calendarius.CalendarDayDbo{
		HappeningIDs: []string{"other-happening"},
		HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{
			"other-happening": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"other-slot": {Cancellation: existingCancellation}}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, day.Record)
	}); err != nil {
		t.Fatal(err)
	}

	happening := dbo4calendarius.NewHappeningEntry(spaceID, happeningID)
	happening.Data.Slots = map[string]*dbo4calendarius.HappeningSlot{slotID: {}}
	params := &dal4calendarius.HappeningWorkerParams{Happening: happening}
	request := dto4calendarius.CancelHappeningRequest{HappeningRequest: dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, HappeningID: happeningID}, Date: date, SlotID: slotID}
	newCancellation := dbo4calendarius.Cancellation{At: time.Date(2026, 9, 6, 10, 0, 0, 0, time.UTC), By: dbmodels.ByUser{UID: "owner"}}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		loaded := dbo4calendarius.NewCalendarDayEntry(spaceID, date)
		if err := tx.Get(ctx, loaded.Record); err != nil {
			return err
		}
		return addCancellationToCalendarDayAdjustments(ctx, tx, request, params, newCancellation, loaded)
	}); err != nil {
		t.Fatal(err)
	}

	stored := dbo4calendarius.NewCalendarDayEntry(spaceID, date)
	if err := db.Get(ctx, stored.Record); err != nil {
		t.Fatal(err)
	}
	if stored.Data.HappeningAdjustments["other-happening"].Slots["other-slot"].Cancellation.By.UID != "other-user" {
		t.Fatal("existing unrelated adjustment was not retained")
	}
	adjustment := stored.Data.HappeningAdjustments[happeningID]
	if adjustment == nil || adjustment.Slots[slotID] == nil || adjustment.Slots[slotID].Cancellation == nil || adjustment.Slots[slotID].Cancellation.By.UID != "owner" {
		t.Fatalf("new cancellation not persisted in happeningAdjustments: %+v", stored.Data.HappeningAdjustments)
	}
}

// Copyright (c) 2026 Sneat.co

package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// These tests cover "cancel a single occurrence of a recurring happening":
// CancelHappening / RevokeHappeningCancellation called with Date+SlotID.

func readCalendarDay(t *testing.T, ctx context.Context, db interface {
	Get(ctx context.Context, record dalrecord.Record) error
}, date string) *dbo4calendarius.CalendarDayDbo {
	t.Helper()
	entry := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatalf("read calendar day %s: %v", date, err)
	}
	return entry.Data
}

func TestCancelSlotOccurrence_SuppressesOnlyThatDate(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	happeningID := createTaggedHappening(t, ctxWithUser)

	// 2026-09-10 and 2026-09-17 are both Thursdays.
	const cancelledDate = "2026-09-10"
	const nextWeek = "2026-09-17"
	const slotID = "weekly"

	if err := CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   cancelledDate,
		SlotID: slotID,
		Reason: "sick",
	}); err != nil {
		t.Fatalf("CancelHappening: %v", err)
	}

	day := readCalendarDay(t, ctx, db, cancelledDate)
	_, slotAdjustment := day.GetAdjustment(happeningID, slotID)
	if slotAdjustment == nil || slotAdjustment.Cancellation == nil {
		t.Fatalf("expected a stored cancellation, got: %+v", day.HappeningAdjustments)
	}
	if slotAdjustment.Adjustment != nil {
		t.Fatalf("expected only the cancellation (no copy of the weekly slot), got: %+v", slotAdjustment.Adjustment)
	}

	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}

	// The expander reads the day record's cancellation by date: the
	// cancelled date is flagged, next week's occurrence is not.
	loc := time.UTC
	from := time.Date(2026, 9, 8, 0, 0, 0, 0, loc)
	to := time.Date(2026, 9, 22, 0, 0, 0, 0, loc)
	days := map[string]*dbo4calendarius.CalendarDayDbo{cancelledDate: day}
	occurrences, err := dbo4calendarius.ExpandRecurring(happeningID, happening.Slots, &happening.Adjustments, days, from, to, loc)
	if err != nil {
		t.Fatalf("ExpandRecurring: %v", err)
	}
	if len(occurrences) != 2 || occurrences[0].LocalDate != cancelledDate || !occurrences[0].Cancelled ||
		occurrences[0].Start.Format("15:04") != "16:00" || occurrences[1].LocalDate != nextWeek || occurrences[1].Cancelled {
		t.Fatalf("expected %s cancelled at 16:00 and %s live, got %+v", cancelledDate, nextWeek, occurrences)
	}
}

func TestCancelSlotOccurrence_Idempotent(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	const date = "2026-09-10"
	request := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   date,
		SlotID: "weekly",
	}
	for i := 0; i < 2; i++ {
		if err := CancelHappening(ctxWithUser, request); err != nil {
			t.Fatalf("CancelHappening call #%d: %v", i+1, err)
		}
	}
	day := readCalendarDay(t, ctx, db, date)
	_, slotAdjustment := day.GetAdjustment(happeningID, "weekly")
	if slotAdjustment == nil || slotAdjustment.Cancellation == nil {
		t.Fatal("expected the occurrence to remain cancelled after a repeat call")
	}
}

func TestRevokeSlotOccurrenceCancellation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	const date = "2026-09-10"
	request := dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   date,
		SlotID: "weekly",
	}
	if err := CancelHappening(ctxWithUser, request); err != nil {
		t.Fatalf("CancelHappening: %v", err)
	}
	if err := RevokeHappeningCancellation(ctxWithUser, request); err != nil {
		t.Fatalf("RevokeHappeningCancellation: %v", err)
	}

	// The revoke clears the only adjustment on that day for that happening, so
	// the day record itself is cleaned up (mirrors CancelSlotAdjustment's
	// cleanup convention) -- record-not-found here IS the "cancellation
	// cleared" outcome, not a test-setup bug.
	entry := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date)
	if err := db.Get(ctx, entry.Record); err == nil {
		_, slotAdjustment := entry.Data.GetAdjustment(happeningID, "weekly")
		if slotAdjustment != nil && slotAdjustment.Cancellation != nil {
			t.Fatalf("expected cancellation to be cleared, got: %+v", slotAdjustment)
		}
	} else if !dalrecord.IsNotFound(err) {
		t.Fatalf("read calendar day %s: %v", date, err)
	}

	// Revoking again is a no-op, not an error.
	if err := RevokeHappeningCancellation(ctxWithUser, request); err != nil {
		t.Fatalf("RevokeHappeningCancellation (repeat): %v", err)
	}
}

func TestCancelSlotOccurrence_RejectsSingleHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	brief := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "One-off recital",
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
	response, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})
	if err != nil {
		t.Fatalf("CreateHappening: %v", err)
	}

	err = CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  response.ID,
		},
		Date:   "2026-09-10",
		SlotID: "once",
	})
	if err == nil {
		t.Fatal("expected CancelHappening with a Date to be refused for a single happening")
	}
	if !errors.Is(err, facade.ErrBadRequest) {
		t.Errorf("expected a 400, got: %v", err)
	}
}

func TestCancelSlotOccurrence_UnknownSlotIsBadRequest(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser)

	err := CancelHappening(ctxWithUser, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Date:   "2026-09-10",
		SlotID: "does-not-exist",
	})
	if err == nil {
		t.Fatal("expected an error for an unknown slot ID")
	}
	if !errors.Is(err, facade.ErrBadRequest) {
		t.Errorf("expected a 400, got: %v", err)
	}
}

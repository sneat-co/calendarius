package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestMovedOccurrenceCannotReturnToRemovedWeekdayWithoutRestore(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	original := slotTimingTarget(id)
	original.Date = "2027-01-03"
	const destination = "2027-02-03"
	seedMovedTimingOccurrence(t, ctx, original, destination, "12:00")
	series := slotTimingTarget(id)
	weekly := loadTimingView(t, ctx, series)
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: series, Revision: weekly.Revision, Schedule: &weekly.Schedule,
		Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
	}))

	before := loadTimingView(t, ctx, original)
	days := readMoveDay(t, ctx, db, destination)
	schedule := before.Schedule
	schedule.StartDate, schedule.EndDate = original.Date, original.Date
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: original, Revision: before.Revision, Schedule: &schedule,
	}), "original date")
	require.ErrorIs(t, rsFacade(db).RescheduleOccurrence(ctx, pricesTestUserID, original.SpaceID, id, original.SlotID,
		original.Date, time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC), "return"), contract4calendarius.ErrOccurrenceNotFound)
	require.Equal(t, before, loadTimingView(t, ctx, original))
	require.Equal(t, days, readMoveDay(t, ctx, db, destination))
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: original, Revision: before.Revision, Restore: true,
	}))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
}

func TestSameDayReturnFromDifferentZoneUsesLoadedDateKey(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-07-04"
	seedMovedTimingOccurrence(t, ctx, target, "2027-07-08", "12:00")
	start := time.Date(2027, 7, 3, 23, 30, 0, 0, time.UTC)
	require.NoError(t, rsFacade(db).RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID,
		target.Date, start, "return"))
	setTimingSpaceZone(t, ctx, db, "UTC")
	counts := &moveReadCounts{t: t}
	expanded, err := NewRecurringFacade(moveCountDB{DB: db, counts: counts}).ExpandOccurrences(
		ctx, target.SpaceID, id, "", start, start.Add(time.Minute),
	)
	require.NoError(t, err)
	require.Len(t, expanded, 1)
	require.Equal(t, target.Date, expanded[0].LocalDate)
	require.Equal(t, start, expanded[0].Start.UTC())
	require.Equal(t, start.Add(90*time.Minute), expanded[0].End.UTC())
	require.Equal(t, []string{"2027-07-03", target.Date}, counts.keys)

	// A stored override on a different weekday cannot create an occurrence.
	unscheduled := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2027-07-03")
	unscheduled.Data.HappeningIDs = append(unscheduled.Data.HappeningIDs, id)
	adjustment := slotAdjustmentForWrite(unscheduled.Data, id, target.SlotID)
	adjustment.Adjustment = &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "14:00"}},
	}}
	saveTimingRecord(t, ctx, db, unscheduled.Record)

	a, err := newAgenda(dto4calendarius.AgendaRequest{From: "2027-07-03", To: "2027-07-03"}, "UTC")
	require.NoError(t, err)
	counts.keys, counts.other = nil, nil
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return a.readRecurring(ctx, moveCountTx{ReadTransaction: tx, counts: counts}, pricesTestSpaceID)
	}))
	require.Len(t, a.items, 1)
	require.Equal(t, target.Date, a.items[0].LocalDate)
	require.Equal(t, "2027-07-03T23:30:00+00:00", a.items[0].Start)
	require.ElementsMatch(t, displayDays(time.Date(2027, 6, 25, 0, 0, 0, 0, time.UTC), 10), counts.keys)
	require.Equal(t, []string{"ext", "happenings"}, counts.other)

	failure := errors.New("legacy cancellation read failed")
	require.ErrorIs(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return a.readRecurring(ctx, failOverrideHappeningTx{ReadTransaction: tx, failure: failure}, pricesTestSpaceID)
	}), failure)
}

type failOverrideHappeningTx struct {
	dal.ReadTransaction
	failure error
}

func (tx failOverrideHappeningTx) GetMulti(ctx context.Context, records []record.Record) error {
	for _, r := range records {
		if r.Key().Collection() == "happenings" {
			return tx.failure
		}
	}
	return tx.ReadTransaction.GetMulti(ctx, records)
}

func TestOversizedOrdinaryDurationDoesNotGrowAgendaLookup(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	// The recurrence brief can have historically stored an inordinately
	// long duration. It may affect diagnostics, not the read horizon.
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	slot := *entry.Data.GetSlot(target.SlotID)
	slot.DurationInMinutes = 52_560_000
	require.NoError(t, UpdateHappeningSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), UpdateSlot,
		dto4calendarius.HappeningSlotRequest{
			HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
			Slot:             dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: slot},
		}))
	a, err := newAgenda(dto4calendarius.AgendaRequest{From: "2027-02-03", To: "2027-02-03"}, "UTC")
	require.NoError(t, err)
	counts := &moveReadCounts{t: t}
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return a.readRecurring(ctx, moveCountTx{ReadTransaction: tx, counts: counts}, pricesTestSpaceID)
	}))
	require.ElementsMatch(t, displayDays(time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC), 10), counts.keys)
}

func TestNewLegacyMoveCannotExceedSevenElapsedDays(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-10-03"
	request := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date,
		Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: destination, Time: "12:00"},
					End: dbo4calendarius.DateTime{Date: "2027-10-10", Time: "12:01"}},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		}},
	}
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.ErrorIs(t, AdjustSlot(user, request), ErrSlotMoveTimeZoneRequired)
	request.Slot.UTCOffset = "+02:00"
	require.ErrorIs(t, AdjustSlot(user, request), ErrSlotMoveTimeZoneRequired)
	request.Slot.UTCOffset = ""
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
	setTimingSpaceZone(t, ctx, db, "UTC")
	require.ErrorContains(t, AdjustSlot(user, request), "within seven days")
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
	request.Slot.End.Time = "12:00"
	require.NoError(t, AdjustSlot(user, request))
	require.Len(t, readMoveDay(t, ctx, db, destination), 1)
}

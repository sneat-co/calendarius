package facade4calendarius

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestExpandFindsFrozenZoneAfterSeriesAndSpaceZoneChange(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	const date = "2027-07-05"
	// 00:30 in Dublin is the previous UTC date in summer.
	view := loadTimingView(t, ctx, target)
	schedule := HappeningEditSchedule{StartDate: date, StartTime: "00:30", EndDate: date, EndTime: "01:30"}
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: view.Revision, Schedule: &schedule,
	}))
	series := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, series.Record))
	series.Data.Slots[target.SlotID].TimeZone = "America/Los_Angeles"
	saveTimingRecord(t, ctx, db, series.Record)
	setTimingSpaceZone(t, ctx, db, "UTC")

	from := time.Date(2027, 7, 4, 23, 30, 0, 0, time.UTC)
	counts := &moveReadCounts{t: t}
	expanded, err := NewRecurringFacade(moveCountDB{DB: db, counts: counts}).ExpandOccurrences(
		ctx, target.SpaceID, id, "", from, from.Add(time.Minute),
	)
	require.NoError(t, err)
	require.Len(t, expanded, 1)
	require.Equal(t, target.Date, expanded[0].LocalDate)
	require.Equal(t, from, expanded[0].Start.UTC())
	require.Equal(t, []string{"2027-07-04", date}, counts.keys)
	require.Equal(t, []string{"happenings"}, counts.other)

	agenda, err := newAgenda(dto4calendarius.AgendaRequest{From: "2027-07-04", To: "2027-07-04"}, "UTC")
	require.NoError(t, err)
	require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return agenda.readRecurring(ctx, tx, pricesTestSpaceID)
	}))
	require.True(t, agendaHasOriginal(agenda, target.Date))
}

func agendaHasOriginal(a *agenda, original string) bool {
	for _, item := range a.items {
		if item.LocalDate == original {
			return true
		}
	}
	return false
}

func TestFirstMoveRequiresActualScheduledDateAcrossWriters(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	series := loadTimingView(t, ctx, target)
	series.Schedule.EndDate = "2027-01-10"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
		SlotTimingTarget: target, Revision: series.Revision, Schedule: &series.Schedule,
	}))
	for _, date := range []string{"2027-01-05", "2027-01-17"} {
		t.Run(date, func(t *testing.T) {
			target.Date = date
			request := dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
				Date:             target.Date,
				Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: dbo4calendarius.HappeningSlot{
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2027-02-03", Time: "16:00"},
							End:   dbo4calendarius.DateTime{Time: "17:00"},
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				}},
			}
			require.ErrorContains(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), request), "original date")
			require.ErrorIs(t, rsFacade(db).RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID, date,
				time.Date(2027, 2, 3, 16, 0, 0, 0, time.UTC), date), contract4calendarius.ErrOccurrenceNotFound)
			require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date).Record), record.ErrRecordNotFound)
		})
	}
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "2027-02-03").Record), record.ErrRecordNotFound)
}

func TestAgendaElapsedOverlapAcrossShortCivilDayAndLegacyLongMove(t *testing.T) {
	for _, clock := range []struct {
		name, endDate, endTime string
		want                   string
	}{
		{name: "twenty-four-hour", endDate: "2027-03-29", endTime: "00:30", want: "2027-03-29T00:30:00+01:00"},
		{name: "legacy longer", endDate: "2027-03-30", endTime: "00:30", want: "2027-03-30T00:30:00+01:00"},
	} {
		t.Run(clock.name, func(t *testing.T) {
			ctx, db, id := seedHappeningEdit(t, true)
			target := slotTimingTarget(id)
			target.Date = "2027-03-21"
			setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
			require.NoError(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
				Date:             target.Date,
				Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: dbo4calendarius.HappeningSlot{
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2027-03-27", Time: "23:30"},
							End:   dbo4calendarius.DateTime{Date: clock.endDate, Time: clock.endTime},
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				}},
			}))
			a, err := newAgenda(dto4calendarius.AgendaRequest{From: clock.endDate, To: clock.endDate}, "Europe/Dublin")
			require.NoError(t, err)
			require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				return a.readRecurring(ctx, tx, pricesTestSpaceID)
			}))
			require.Len(t, a.items, 1)
			require.Equal(t, target.Date, a.items[0].LocalDate)
			require.Equal(t, clock.want, a.items[0].End)
		})
	}
}

func TestRecurringExpansionRespectsSeriesStatusWithRetainedLastSlot(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-02-03"
	setTimingSpaceZone(t, ctx, db, "UTC")
	seedMovedTimingOccurrence(t, ctx, target, destination, "12:00")
	from, err := time.Parse(time.DateOnly, destination)
	require.NoError(t, err)
	r := NewRecurringFacade(db)
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happening := HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target()
	require.NoError(t, CancelHappening(user, dto4calendarius.CancelHappeningRequest{HappeningRequest: happening}))
	incoming, err := r.ExpandOccurrences(ctx, target.SpaceID, id, "", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Len(t, incoming, 1)
	require.True(t, incoming[0].Cancelled)

	require.NoError(t, DeleteSlot(user, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: happening, SlotID: target.SlotID},
	}))
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	require.Equal(t, dbo4calendarius.HappeningStatusDeleted, entry.Data.Status)
	require.NotNil(t, entry.Data.Slots[target.SlotID])
	incoming, err = r.ExpandOccurrences(ctx, target.SpaceID, id, "", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Empty(t, incoming)

	entry.Data.Status = dbo4calendarius.HappeningStatusArchived
	entry.Data.Cancellation = nil
	saveTimingRecord(t, ctx, db, entry.Record)
	incoming, err = r.ExpandOccurrences(ctx, target.SpaceID, id, "", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Empty(t, incoming)
}

// padMoveSource uses valid cancellation details to reach the intended encoded
// size without relying on fixed JSON overhead or installing a new storage cap.
func padMoveSource(t *testing.T, day *dbo4calendarius.CalendarDayDbo, wantBytes int) {
	t.Helper()
	for i := 0; ; i++ {
		happeningID := fmt.Sprintf("padding-%d", i)
		day.HappeningIDs = append(day.HappeningIDs, happeningID)
		adjustment := slotAdjustmentForWrite(day, happeningID, "s")
		cancellation := CreateCancellation(pricesTestUserID, "x")
		// Keep the encoded length stable across the database round trip.
		// Sub-microsecond precision is lost on Linux nanosecond clocks.
		cancellation.At = time.Date(2026, 12, 31, 12, 0, 0, 123456000, time.UTC)
		adjustment.Cancellation = &cancellation
		delta := wantBytes - measureMoveDay(day).bytes
		require.GreaterOrEqual(t, delta, 0)
		if delta <= 9998 {
			adjustment.Cancellation.Reason = strings.Repeat("x", delta+1)
			break
		}
		adjustment.Cancellation.Reason = strings.Repeat("x", 9000)
	}
	require.Equal(t, wantBytes, measureMoveDay(day).bytes)
}

func TestMoveCapacityIncludesFinalHappeningIDAndCancelDetails(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-02-03"
	writer := rsFacade(db)
	move := func() error {
		return writer.RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID, target.Date,
			time.Date(2027, 2, 3, 16, 0, 0, 0, time.UTC), "fixture")
	}
	require.NoError(t, move())
	source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	require.NoError(t, db.Get(ctx, source.Record))
	padMoveSource(t, source.Data, reservationDayBytesMax)
	source.Data.HappeningIDs = source.Data.HappeningIDs[1:] // the target's ID is added back by the writer
	require.Less(t, measureMoveDay(source.Data).bytes, reservationDayBytesMax)
	delete(source.Data.HappeningAdjustments, id)
	expectedSize := measureMoveDay(source.Data).bytes
	saveTimingRecord(t, ctx, db, source.Record)
	reloaded := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	require.NoError(t, db.Get(ctx, reloaded.Record))
	require.Equal(t, expectedSize, measureMoveDay(reloaded.Data).bytes)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dbo4calendarius.NewCalendarDayKey(pricesTestSpaceID, destination))
	}))
	require.ErrorContains(t, move(), "calendar day is full")
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)

	// A nearly full source can hold a move, but adding cancellation details
	// must leave both documents intact when the final record exceeds capacity.
	ctx, db, id = seedHappeningEdit(t, true)
	target = slotTimingTarget(id)
	target.Date = "2027-01-03"
	setTimingSpaceZone(t, ctx, db, "UTC")
	seedMovedTimingOccurrence(t, ctx, target, destination, "16:00")
	source = dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	require.NoError(t, db.Get(ctx, source.Record))
	padMoveSource(t, source.Data, reservationDayBytesMax-50)
	saveTimingRecord(t, ctx, db, source.Record)
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.ErrorContains(t, CancelHappening(user, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date, SlotID: target.SlotID, Reason: strings.Repeat("x", 100),
	}), "calendar day is full")
	require.False(t, readMoveDay(t, ctx, db, destination)[0].Canceled)
	require.NoError(t, db.Get(ctx, source.Record))
	_, current := source.Data.GetAdjustment(id, target.SlotID)
	require.Nil(t, current.Cancellation)
}

func TestMoveAcceptsHistoricalLocalMinuteAndRefusesEndOutsideStorageYears(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	zone, err := time.LoadLocation("Europe/Dublin")
	require.NoError(t, err)
	local := time.Date(1900, time.July, 1, 12, 0, 0, 0, zone)
	require.NotZero(t, local.UTC().Second())
	writer := rsFacade(db)
	apply := func(start time.Time, request string) error {
		return writer.RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id, target.SlotID, target.Date, start, request)
	}
	require.NoError(t, apply(local, "historical"))
	items, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "", local.UTC(), local.Add(time.Minute).UTC())
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.True(t, local.Equal(items[0].Start))
	require.Equal(t, 90*time.Minute, items[0].End.Sub(items[0].Start))

	before := loadTimingView(t, ctx, target)
	endOutside := time.Date(9999, time.December, 31, 23, 30, 0, 0, zone)
	require.ErrorIs(t, apply(endOutside, "unsupported-end"), calendariusmodels.ErrInvalidRecurringRequest)
	require.Equal(t, before, loadTimingView(t, ctx, target))
	require.Len(t, readMoveDay(t, ctx, db, "1900-07-01"), 1)
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, "9999-12-31").Record), record.ErrRecordNotFound)
}

func TestFirstLegacyMoveRejectsAnInvalidBaseZone(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	dbo := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, dbo.Record))
	dbo.Data.Slots[target.SlotID].TimeZone = "Mars/Olympus"
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, dbo.Record)
	}))
	const destination = "2027-02-03"
	require.ErrorContains(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             "2027-01-03",
		Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: destination, Time: "12:00"},
					End: dbo4calendarius.DateTime{Time: "13:00"}},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		}},
	}), "not an IANA")
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
}

func TestRevokeLegacyCrossDayCancellationLeavesCopiedDateUnindexed(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const destination = "2027-02-03"
	source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	source.Data.HappeningIDs = append(source.Data.HappeningIDs, id)
	adjustment := slotAdjustmentForWrite(source.Data, id, target.SlotID)
	cancellation := CreateCancellation("u", "")
	adjustment.Cancellation = &cancellation
	adjustment.Adjustment = &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: destination}},
	}}
	padMoveSource(t, source.Data, reservationDayBytesMax-1)
	saveTimingRecord(t, ctx, db, source.Record)
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.NoError(t, RevokeHappeningCancellation(user, dto4calendarius.CancelHappeningRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date, SlotID: target.SlotID,
	}))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, destination).Record), record.ErrRecordNotFound)
	require.NoError(t, db.Get(ctx, source.Record))
	_, current := source.Data.GetAdjustment(id, target.SlotID)
	require.Nil(t, current.Cancellation)
	require.Empty(t, current.Adjustment.End.Time)
}

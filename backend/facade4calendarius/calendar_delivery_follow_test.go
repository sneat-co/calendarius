package facade4calendarius

import (
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestNextSpaceAfterGoogleCleanup(t *testing.T) {
	now := time.Now()
	for _, err := range []error{nil, googlecal.ErrRetry} {
		for i := range 3 {
			g := googleSettings{Delivery: deliveryState{Generation: "d"}, Selections: []googleSelection{{}, {}, {}}}
			prior := now.Add(-25 * time.Hour)
			g.Selections[i].stop(prior)
			g.Selections[i].Cleared = prior
			g.Selections[i].Failed = prior
			g.checkpoint(i, now, false, err)
			require.Len(t, g.Selections, 2)
			require.Equal(t, i%2, g.Delivery.Next%2)
		}
	}
}

func TestClockOnlyEditKeepsDestination(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	const moved = "2027-06-08"
	seedMovedTimingOccurrence(t, ctx, target, moved, "12:00")
	request := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: target.Date, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID},
	}
	request.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	request.Slot.Start = dbo4calendarius.DateTime{Date: target.Date, Time: "23:00"}
	request.Slot.End.Time = "01:00"
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.NoError(t, AdjustSlot(user, request))
	require.NoError(t, AdjustSlot(user, request))
	entries := readMoveDay(t, ctx, db, moved)
	require.Len(t, entries, 1)
	require.Equal(t, target.Date, entries[0].OriginalDate)
	require.Equal(t, dbo4calendarius.DateTime{Date: moved, Time: "23:00"}, entries[0].Start)
	require.Equal(t, dbo4calendarius.DateTime{Date: "2027-06-09", Time: "01:00"}, entries[0].End)
	require.Equal(t, moved, loadTimingView(t, ctx, target).Schedule.StartDate)

	// A repeated 01:30 can mean either one or two elapsed hours.
	const autumn = "2027-10-31"
	request.Slot.Start = dbo4calendarius.DateTime{Date: autumn, Time: "00:30"}
	request.Slot.End = dbo4calendarius.DateTime{Date: autumn, Time: "01:30"}
	request.Slot.DurationInMinutes = 120
	require.NoError(t, AdjustSlot(user, request))
	request.Slot.Start.Date, request.Slot.End.Date, request.Slot.DurationInMinutes = target.Date, "", 0
	require.NoError(t, AdjustSlot(user, request))
	require.Equal(t, 120, loadTimingView(t, ctx, target).Adjustment.DurationInMinutes)
}

func TestImportedTimeEditableOnlyInMatchingSpaceZone(t *testing.T) {
	const name = "Europe/Dublin"
	zone, err := time.LoadLocation(name)
	require.NoError(t, err)
	for _, series := range []bool{false, true} {
		ctx, db, id := seedHappeningEdit(t, series)
		setTimingSpaceZone(t, ctx, db, name)
		start := time.Date(2027, 1, 3, 12, 0, 0, 0, zone)
		fact := googlecal.Fact{Title: "Sunday lunch", Start: start, End: start.Add(90 * time.Minute)}
		if series {
			fact.WeeklyThrough = "2027-03-21"
		}
		native, err := nativeSource(fact)
		require.NoError(t, err)
		entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
		require.NoError(t, db.Get(ctx, entry.Record))
		entry.Data.Slots = native.Slots
		saveTimingRecord(t, ctx, db, entry.Record)
		target := slotTimingTarget(id)
		base := loadTimingView(t, ctx, target)
		require.Empty(t, base.Reason)
		base.Schedule.StartTime = "11:00"
		if series {
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: base.Revision, Schedule: &base.Schedule}))
			target.Date = "2027-01-10"
			date := loadTimingView(t, ctx, target)
			require.Empty(t, date.Reason)
			date.Schedule.StartTime = "12:30"
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: date.Revision, Schedule: &date.Schedule}))
			require.Equal(t, date.Schedule, loadTimingView(t, ctx, target).Schedule)
			target.Date = ""
		} else {
			view, readErr := GetHappeningEdit(ctx, pricesTestUserID, target.SpaceID, id)
			require.NoError(t, readErr)
			require.True(t, view.CanReschedule)
			_, err = SaveHappeningEdit(ctx, pricesTestUserID, HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id, Scope: view.Scope, Revision: view.Revision, Schedule: &base.Schedule})
			require.NoError(t, err)
		}
		require.NoError(t, db.Get(ctx, entry.Record))
		require.Equal(t, name, entry.Data.Slots["s1"].TimeZone)
		require.Equal(t, "11:00", entry.Data.Slots["s1"].Start.Time)
		setTimingSpaceZone(t, ctx, db, "America/New_York")
		require.Contains(t, loadTimingView(t, ctx, target).Reason, "time zone")
	}
}

func TestOneOffZoneClockChange(t *testing.T) {
	slot := dbo4calendarius.HappeningSlot{}
	slot.DurationInMinutes = 30
	s := HappeningEditSchedule{StartDate: "2027-03-28", StartTime: "00:30", EndDate: "2027-03-28", EndTime: "02:30"}
	slot.TimeZone = "Mars/Olympus"
	_, err := s.apply(slot)
	require.Error(t, err)
	slot.TimeZone = "Europe/Dublin"
	updated, err := s.apply(slot)
	require.NoError(t, err)
	require.Equal(t, 60, updated.DurationInMinutes)
	s.StartTime = "01:30"
	_, err = s.apply(slot)
	require.Error(t, err)
	s.StartTime, s.EndTime = "00:30", "01:15"
	_, err = s.apply(slot)
	require.Error(t, err)
}

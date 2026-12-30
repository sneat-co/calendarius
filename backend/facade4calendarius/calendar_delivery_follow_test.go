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

func TestClockFormCarryForward(t *testing.T) {
	const original, moved = "2027-01-03", "2027-06-08"
	for _, weekly := range []bool{false, true} {
		ctx, db, id := seedHappeningEdit(t, true)
		setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
		entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
		require.NoError(t, db.Get(ctx, entry.Record))
		slot := entry.Data.Slots["s1"]
		slot.Start.Date, slot.End.Date = "2026-12-01", "2027-03-21"
		saveTimingRecord(t, ctx, db, entry.Record)
		target := slotTimingTarget(id)
		target.Date = original
		seedMovedTimingOccurrence(t, ctx, target, moved, "12:00")
		change := *slot
		if !weekly {
			change.Repeats = dbo4calendarius.RepeatPeriodOnce
			change.Start.Date = original
			change.Weekdays = nil
		}
		change.Start.Time = "11:00"
		request := dto4calendarius.HappeningSlotDateRequest{
			HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: original,
			Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: change},
		}
		require.NoError(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), request))
		require.Equal(t, moved, loadTimingView(t, ctx, target).Schedule.StartDate)
		require.Len(t, readMoveDay(t, ctx, db, moved), 1)
	}
}

func TestClockReplayKeepsRepeatedHour(t *testing.T) {
	const zone, autumn = "America/New_York", "2026-11-01"
	for _, original := range []string{autumn, "2026-10-25", "2026-10-18"} {
		ctx, db, id := seedHappeningEdit(t, true)
		setTimingSpaceZone(t, ctx, db, zone)
		target := slotTimingTarget(id)
		target.Date = original
		stored := &dbo4calendarius.HappeningSlot{}
		stored.Repeats = dbo4calendarius.RepeatPeriodOnce
		stored.Start = dbo4calendarius.DateTime{Date: autumn, Time: "00:30"}
		stored.End = dbo4calendarius.DateTime{Date: autumn, Time: "01:30"}
		stored.TimeZone, stored.DurationInMinutes = zone, 120
		if original != autumn {
			stored.Repeats = dbo4calendarius.RepeatPeriodWeekly
			stored.End.Date = ""
		}
		day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, original)
		day.Data.HappeningIDs = []string{id}
		day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{id: {Slots: map[string]*dbo4calendarius.SlotAdjustment{target.SlotID: {Adjustment: stored, RequestIDs: []string{"legacy"}}}}}
		saveTimingRecord(t, ctx, db, day.Record)
		before := loadTimingView(t, ctx, target)
		require.Empty(t, before.Reason)
		require.Equal(t, "01:30", before.Schedule.EndTime)
		change := dto4calendarius.HappeningSlotDateRequest{
			HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: original, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID},
		}
		change.Slot.Start = dbo4calendarius.DateTime{Date: original, Time: "00:30"}
		change.Slot.End.Time = "01:30"
		change.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
		if original == "2026-10-18" {
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &before.Schedule}))
		} else {
			require.NoError(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), change))
		}
		view := loadTimingView(t, ctx, target)
		require.Equal(t, autumn, view.Schedule.StartDate)
		require.Equal(t, 120, view.Adjustment.DurationInMinutes)
	}
}

func TestImportedWeeklyEditRejectsClockGap(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	s := entry.Data.Slots["s1"]
	s.Start.Date, s.End.Date, s.TimeZone = "2027-01-03", "2027-04-04", "Europe/Dublin"
	saveTimingRecord(t, ctx, db, entry.Record)
	target := slotTimingTarget(id)
	view := loadTimingView(t, ctx, target)
	require.Empty(t, view.Reason)
	for _, pair := range [][2]string{{"01:30", "02:30"}, {"00:30", "01:30"}, {"23:00", "01:30"}} {
		schedule := view.Schedule
		schedule.StartTime, schedule.EndTime = pair[0], pair[1]
		change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &schedule}
		if pair[0] == "23:00" {
			change.Weekdays = []string{"sa"}
		}
		require.Error(t, SaveSlotTiming(ctx, pricesTestUserID, change))
		require.Equal(t, view, loadTimingView(t, ctx, target))
	}
	schedule := view.Schedule
	schedule.EndDate = ""
	_, err := patchBaseSlotTiming(*s, SlotTimingChange{Schedule: &schedule})
	require.Error(t, err)
	schedule.EndDate = "2030-01-01"
	_, err = patchBaseSlotTiming(*s, SlotTimingChange{Schedule: &schedule})
	require.Error(t, err)
}

func TestPriorTypedOvernightRange(t *testing.T) {
	slot := &dbo4calendarius.HappeningSlot{}
	slot.Repeats = dbo4calendarius.RepeatPeriodWeekly
	slot.Start = dbo4calendarius.DateTime{Date: "2027-04-30", Time: "23:00"}
	slot.End.Time = "00:30"
	slot.DurationInMinutes = 90
	slot.TimeZone = "Europe/Dublin"
	prior := &dbo4calendarius.SlotAdjustment{Adjustment: slot, RequestIDs: []string{"legacy"}}
	before, ok := storedOccurrenceRange(&dbo4calendarius.HappeningSlot{}, "2027-01-03", prior)
	require.True(t, ok)
	require.Equal(t, "2027-05-01", before.EndDate)
}

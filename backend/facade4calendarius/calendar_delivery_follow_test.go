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
	for _, tc := range []struct {
		start, end string
		minutes    int
	}{{"00:30", "01:30", 120}, {"01:45", "01:15", 30}, {"01:15", "01:15", 60}} {
		for _, original := range []string{autumn, "2026-10-25"} {
			for _, legacy := range []bool{false, true} {
				for _, form := range []bool{false, true} {
					t.Run(original+"-"+tc.start, func(t *testing.T) {
						ctx, db, id := seedHappeningEdit(t, true)
						setTimingSpaceZone(t, ctx, db, zone)
						target := slotTimingTarget(id)
						target.Date = original
						stored := &dbo4calendarius.HappeningSlot{}
						stored.Repeats = dbo4calendarius.RepeatPeriodOnce
						stored.Start = dbo4calendarius.DateTime{Date: autumn, Time: tc.start}
						stored.End = dbo4calendarius.DateTime{Date: autumn, Time: tc.end}
						stored.TimeZone, stored.DurationInMinutes = zone, tc.minutes
						if legacy {
							stored.Repeats = dbo4calendarius.RepeatPeriodWeekly
							stored.End.Date = ""
						}
						day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, original)
						day.Data.HappeningIDs = []string{id}
						day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{id: {Slots: map[string]*dbo4calendarius.SlotAdjustment{target.SlotID: {Adjustment: stored, RequestIDs: []string{"legacy"}}}}}
						saveTimingRecord(t, ctx, db, day.Record)
						before := loadTimingView(t, ctx, target)
						require.Empty(t, before.Reason)
						require.Equal(t, tc.end, before.Schedule.EndTime)
						require.Equal(t, autumn, before.Schedule.EndDate)
						change := dto4calendarius.HappeningSlotDateRequest{
							HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: original, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID},
						}
						change.Slot.Start = dbo4calendarius.DateTime{Date: original, Time: tc.start}
						change.Slot.End.Time = tc.end
						change.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
						if form {
							require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &before.Schedule}))
						} else {
							require.NoError(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), change))
						}
						view := loadTimingView(t, ctx, target)
						require.Equal(t, autumn, view.Schedule.StartDate)
						require.Equal(t, tc.minutes, view.Adjustment.DurationInMinutes)
					})
				}
			}
		}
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
	slot.DurationInMinutes = 0
	before, ok = storedOccurrenceRange(&dbo4calendarius.HappeningSlot{}, "2027-01-03", prior)
	require.True(t, ok)
	require.Equal(t, "2027-05-01", before.EndDate)
	slot.DurationInMinutes = 1
	_, ok = storedOccurrenceRange(&dbo4calendarius.HappeningSlot{}, slot.Start.Date, prior)
	require.False(t, ok)
}

func TestSameDayWeeklyFormChecksSnapshot(t *testing.T) {
	const day = "2027-03-28"
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = day
	seedMovedTimingOccurrence(t, ctx, target, day, "12:00")
	setTimingSpaceZone(t, ctx, db, "America/New_York")
	before := loadTimingView(t, ctx, target)
	request := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: day, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID}}
	request.Slot.Repeats = dbo4calendarius.RepeatPeriodWeekly
	request.Slot.Weekdays = []string{"su"}
	request.Slot.Start.Time = "01:30"
	request.Slot.End.Time = "02:30"
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.Error(t, AdjustSlot(user, request))
	require.Equal(t, before, loadTimingView(t, ctx, target))
	request.Slot.Start.Time = "00:30"
	require.NoError(t, AdjustSlot(user, request))
	after := loadTimingView(t, ctx, target)
	require.Empty(t, after.Reason)
	require.Equal(t, 60, after.Adjustment.DurationInMinutes)
}

func TestClockEditOnFinalDateAndLongMove(t *testing.T) {
	const day = "2027-01-03"
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = day
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	entry.Data.Slots["s1"].End.Date = day
	saveTimingRecord(t, ctx, db, entry.Record)
	request := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: day, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID}}
	request.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	request.Slot.Start = dbo4calendarius.DateTime{Date: day, Time: "23:00"}
	request.Slot.End = dbo4calendarius.DateTime{Date: day, Time: "01:00"}
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	require.NoError(t, AdjustSlot(user, request))
	require.Equal(t, "2027-01-04", loadTimingView(t, ctx, target).Schedule.EndDate)
	request.Slot.Start.Date, request.Slot.End.Date = "2027-06-08", "2027-06-11"
	require.NoError(t, AdjustSlot(user, request))
	before := readMoveDay(t, ctx, db, "2027-06-08")
	request.Slot.Start.Date, request.Slot.End.Date = day, ""
	require.NoError(t, AdjustSlot(user, request))
	require.Equal(t, before, readMoveDay(t, ctx, db, "2027-06-08"))
	request.Slot.Start.Time = "22:00"
	require.Error(t, AdjustSlot(user, request))
	require.Equal(t, before, readMoveDay(t, ctx, db, "2027-06-08"))
}

func TestFirstClassDoesNotInheritSeriesEnd(t *testing.T) {
	const day, zone = "2026-10-12", "America/New_York"
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, zone)
	target := slotTimingTarget(id)
	target.Date = day
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	base := entry.Data.Slots["s1"]
	base.Start = dbo4calendarius.DateTime{Date: day, Time: "09:00"}
	base.End = dbo4calendarius.DateTime{Date: "2026-11-23", Time: "11:00"}
	base.Weekdays = []string{"mo"}
	base.TimeZone = zone
	saveTimingRecord(t, ctx, db, entry.Record)
	copied := *base
	copied.DurationInMinutes = 120
	source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, day)
	source.Data.HappeningIDs = []string{id}
	adj := slotAdjustmentForWrite(source.Data, id, target.SlotID)
	adj.Adjustment = &copied
	saveTimingRecord(t, ctx, db, source.Record)
	before := loadTimingView(t, ctx, target)
	require.Empty(t, before.Reason)
	require.Equal(t, day, before.Schedule.EndDate)
	require.False(t, hasOccurrenceTimingSnapshot(&copied, day))
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &before.Schedule}))
	require.Equal(t, 120, loadTimingView(t, ctx, target).Adjustment.DurationInMinutes)
	saveTimingRecord(t, ctx, db, source.Record)
	// Treat this as a clock-only change on the original day.
	req := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: day, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: *base}}
	req.Slot.Start.Time = "10:00"
	require.NoError(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), req))
	after := loadTimingView(t, ctx, target)
	require.Empty(t, after.Reason)
	require.Equal(t, day, after.Schedule.EndDate)
	require.Equal(t, 60, after.Adjustment.DurationInMinutes)
	adj.Adjustment.Start.Date = "2026-10-15"
	adj.Adjustment.End.Date = ""
	adj.RequestIDs = []string{"old"}
	adj.Adjustment.TimeZone = "Mars/Olympus"
	saveTimingRecord(t, ctx, db, source.Record)
	require.Contains(t, loadTimingView(t, ctx, target).Reason, "time zone")
}

func TestFirstClockSubmissionPreservesExplicitElapsedTime(t *testing.T) {
	const day = "2026-11-01"
	for _, tc := range []struct {
		start, end, last string
		minutes          int
	}{
		{"01:15", "01:15", day, 60},
		{"01:45", "01:15", day, 30},
		{"00:30", "01:30", day, 120},
		{"09:00", "09:00", "2026-11-02", 1440},
		{"09:00", "09:00", "", 60},
	} {
		for _, repeat := range []dbo4calendarius.RepeatPeriod{dbo4calendarius.RepeatPeriodWeekly, dbo4calendarius.RepeatPeriodOnce} {
			ctx, db, id := seedHappeningEdit(t, true)
			setTimingSpaceZone(t, ctx, db, "America/New_York")
			target := slotTimingTarget(id)
			target.Date = day
			req := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: day, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID}}
			req.Slot.Repeats = repeat
			if repeat == dbo4calendarius.RepeatPeriodWeekly {
				req.Slot.Weekdays = []string{"su"}
			}
			req.Slot.Start = dbo4calendarius.DateTime{Date: day, Time: tc.start}
			req.Slot.End.Time = tc.end
			req.Slot.DurationInMinutes = tc.minutes
			user := facade.NewContextWithUserID(ctx, pricesTestUserID)
			if tc.last == "" {
				require.Error(t, AdjustSlot(user, req))
				continue
			}
			for range 2 {
				require.NoError(t, AdjustSlot(user, req))
				source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, day)
				require.NoError(t, db.Get(ctx, source.Record))
				_, prior := source.Data.GetAdjustment(id, target.SlotID)
				require.Equal(t, tc.last, prior.Adjustment.End.Date)
				require.Equal(t, tc.minutes, prior.Adjustment.DurationInMinutes)
			}
		}
	}
}

func TestRefuseClockEditOfOffsetBoundLegacyMove(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "America/New_York")
	target := slotTimingTarget(id)
	target.Date = "2026-10-25"
	source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	source.Data.HappeningIDs = []string{id}
	adj := slotAdjustmentForWrite(source.Data, id, target.SlotID)
	slot := &dbo4calendarius.HappeningSlot{}
	slot.Repeats = dbo4calendarius.RepeatPeriodWeekly
	slot.Start = dbo4calendarius.DateTime{Date: "2026-11-01", Time: "01:30"}
	slot.End.Time = "02:30"
	slot.TimeZone, slot.UTCOffset, slot.DurationInMinutes = "America/New_York", "-05:00", 60
	adj.Adjustment, adj.RequestIDs = slot, []string{"legacy"}
	saveTimingRecord(t, ctx, db, source.Record)
	before := loadTimingView(t, ctx, target)
	require.Contains(t, before.Reason, "time zone")
	req := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: target.Date, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID}}
	req.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	req.Slot.Start = dbo4calendarius.DateTime{Date: target.Date, Time: "01:30"}
	req.Slot.End.Time = "03:30"
	require.Error(t, AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), req))
	require.Equal(t, before, loadTimingView(t, ctx, target))
}

func TestSequentialClockEditsAcrossFold(t *testing.T) {
	const day = "2026-11-01"
	for _, original := range []string{day, "2026-10-25"} {
		ctx, db, id := seedHappeningEdit(t, true)
		setTimingSpaceZone(t, ctx, db, "America/New_York")
		target := slotTimingTarget(id)
		target.Date = original
		req := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: original, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID}}
		req.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
		user := facade.NewContextWithUserID(ctx, pricesTestUserID)
		req.Slot.Start.Date = day
		for _, tc := range []struct {
			start, end string
			minutes    int
		}{
			{"00:30", "01:30", 60},
			{"00:30", "01:30", 120},
			{"01:15", "01:15", 60},
			{"01:45", "01:15", 30},
			{"00:30", "01:30", 120},
		} {
			req.Slot.Start.Time, req.Slot.End.Time = tc.start, tc.end
			req.Slot.DurationInMinutes = tc.minutes
			for range 2 {
				require.NoError(t, AdjustSlot(user, req))
				view := loadTimingView(t, ctx, target)
				require.Empty(t, view.Reason)
				require.Equal(t, day, view.Schedule.EndDate)
				require.Equal(t, tc.minutes, view.Adjustment.DurationInMinutes)
				if original != day {
					require.Len(t, readMoveDay(t, ctx, db, day), 1)
				}
				req.Slot.Start.Date = original
				req.Slot.DurationInMinutes = 0
			}
		}
	}
}

func TestRepairOfZeroLengthMoveKeepsDestination(t *testing.T) {
	const day, moved = "2027-01-03", "2027-06-08"
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = day
	req := dto4calendarius.HappeningSlotDateRequest{HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(), Date: day, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID}}
	req.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	req.Slot.Start = dbo4calendarius.DateTime{Date: moved, Time: "09:00"}
	req.Slot.End.Time = "09:00"
	require.NoError(t, AdjustSlot(user, req))
	require.Equal(t, moved, loadTimingView(t, ctx, target).Schedule.StartDate)
	req.Slot.Start.Date = day
	req.Slot.End.Time = "10:00"
	require.NoError(t, AdjustSlot(user, req))
	before := readMoveDay(t, ctx, db, moved)
	require.Len(t, before, 1)
	require.Equal(t, moved, loadTimingView(t, ctx, target).Schedule.StartDate)
	req.Slot.End.Time = "09:00"
	require.Error(t, AdjustSlot(user, req))
	require.Equal(t, before, readMoveDay(t, ctx, db, moved))
	req.Slot.DurationInMinutes = 1440
	require.NoError(t, AdjustSlot(user, req))
	after := readMoveDay(t, ctx, db, moved)
	require.Len(t, after, 1)
	require.Equal(t, "2027-06-09", after[0].End.Date)
}

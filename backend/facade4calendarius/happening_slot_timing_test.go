package facade4calendarius

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/require"
)

func slotTimingTarget(id string) SlotTimingTarget {
	return SlotTimingTarget{SpaceID: string(pricesTestSpaceID), HappeningID: id, SlotID: "s1"}
}

func loadTimingView(t *testing.T, ctx context.Context, target SlotTimingTarget) SlotTimingView {
	t.Helper()
	view, err := GetSlotTiming(ctx, pricesTestUserID, target)
	require.NoError(t, err)
	return view
}

func saveTimingRecord(t *testing.T, ctx context.Context, db dal.DB, r record.Record) {
	t.Helper()
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, r)
	}))
}

func TestSlotTimingOneOffPreservesEndDayAndIndexesOvernight(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	slot := entry.Data.Slots["s1"]
	slot.Start.Time, slot.End.Time = "23:00", "01:00"
	saveTimingRecord(t, ctx, db, entry.Record)
	target := slotTimingTarget(id)
	view := loadTimingView(t, ctx, target)
	require.Equal(t, "2027-01-04", view.Schedule.EndDate)
	change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule}
	change.Schedule.EndTime = "01:15"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.NoError(t, db.Get(ctx, entry.Record))
	require.Equal(t, []string{"2027-01-03", "2027-01-04"}, entry.Data.Dates)
	require.Equal(t, "2027-01-04", entry.Data.Slots["s1"].End.Date)
	require.Equal(t, "Café", entry.Data.Slots["s1"].Locations[0].Title)

	view = loadTimingView(t, ctx, target)
	change.Revision, change.Schedule = view.Revision, &view.Schedule
	change.Schedule.StartTime, change.Schedule.EndTime = "08:00", "17:00"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	view = loadTimingView(t, ctx, target)
	change.Revision, change.Schedule = view.Revision, &view.Schedule
	change.Schedule.EndTime = "17:15"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrHappeningEditStale)
	require.NoError(t, db.Get(ctx, entry.Record))
	require.Equal(t, dbo4calendarius.DateTime{Date: "2027-01-04", Time: "17:15"}, entry.Data.Slots["s1"].End)
}

func TestSlotDateIndexKeepsAnotherLegacyOvernightSlot(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	legacy := *entry.Data.Slots["s1"]
	legacy.Start = dbo4calendarius.DateTime{Date: "2027-01-05", Time: "23:00"}
	legacy.End = dbo4calendarius.DateTime{Time: "01:00"}
	entry.Data.Slots["s2"] = &legacy
	params := &dal4calendarius.HappeningWorkerParams{Happening: entry}
	applySingleHappeningDateUpdates(params)
	require.Equal(t, []string{"2027-01-03", "2027-01-05", "2027-01-06"}, entry.Data.Dates)
	require.Equal(t, dbo4calendarius.DateTime{Time: "01:00"}, entry.Data.Slots["s2"].End)
}

func TestSlotTimingRepairsMissingEndAndKeepsExplicitDuration(t *testing.T) {
	for _, duration := range []int{0, 60} {
		t.Run(fmt.Sprint(duration), func(t *testing.T) {
			ctx, db, id := seedHappeningEdit(t, false)
			entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
			require.NoError(t, db.Get(ctx, entry.Record))
			slot := entry.Data.Slots["s1"]
			slot.Start.Time, slot.End, slot.DurationInMinutes = "23:00", dbo4calendarius.DateTime{}, duration
			// Seed a legacy record created before an end clock time was required.
			require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return dal.WithoutValidation(tx).Set(ctx, entry.Record)
			}))
			target := slotTimingTarget(id)
			view := loadTimingView(t, ctx, target)
			require.Empty(t, view.Reason)
			if duration > 0 {
				require.Equal(t, "2027-01-04", view.Schedule.EndDate)
				require.Equal(t, "00:00", view.Schedule.EndTime)
			} else {
				require.Empty(t, view.Schedule.EndTime)
				require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
					SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule,
				}), "complete date and time")
			}
			view.Schedule.EndDate, view.Schedule.EndTime = "2027-01-04", "00:30"
			require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
				SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule,
			}))
			require.NoError(t, db.Get(ctx, entry.Record))
			slot = entry.Data.Slots["s1"]
			require.Equal(t, "Café", slot.Locations[0].Title)
			require.Equal(t, dbo4calendarius.DateTime{Date: "2027-01-04", Time: "00:30"}, slot.End)
			require.Equal(t, []string{"2027-01-03", "2027-01-04"}, entry.Data.Dates)
			if duration > 0 {
				require.Equal(t, 90, slot.DurationInMinutes)
			} else {
				require.Zero(t, slot.DurationInMinutes)
			}
		})
	}
}

func TestSlotTimingRepairsAnInvalidLegacyRange(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	slot := entry.Data.Slots["s1"]
	slot.End = slot.Start
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, entry.Record)
	}))

	target := slotTimingTarget(id)
	view := loadTimingView(t, ctx, target)
	require.Empty(t, view.Reason)
	require.Equal(t, view.Schedule.StartTime, view.Schedule.EndTime)
	change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule}
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "end after the start")
	view.Schedule.EndTime = "13:00"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.NoError(t, db.Get(ctx, entry.Record))
	slot = entry.Data.Slots["s1"]
	require.Equal(t, "Café", slot.Locations[0].Title)
	require.Equal(t, dbo4calendarius.DateTime{Date: "2027-01-03", Time: "13:00"}, slot.End)
	require.Equal(t, []string{"2027-01-03"}, entry.Data.Dates)
}

func TestOneOffTimingDoesNotDeriveAnUnsupportedEnd(t *testing.T) {
	h := new(dbo4calendarius.HappeningDbo)
	slot := new(dbo4calendarius.HappeningSlot)
	slot.Start = dbo4calendarius.DateTime{Date: "2027-01-03", Time: "23:00"}
	slot.DurationInMinutes = 2 * 24 * 60
	view, reason := oneOffEditSchedule(h, slot, true, nil)
	require.Contains(t, reason, "two consecutive dates")
	require.Empty(t, view.EndTime)

	slot.End = dbo4calendarius.DateTime{Date: "2027-01-05", Time: "08:00"}
	_, reason = oneOffEditSchedule(h, slot, true, nil)
	require.Contains(t, reason, "two consecutive dates")
}

func TestSlotTimingWeeklyRefreshesDurationAndRetainsPricingOnConflict(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	entry.Data.Slots["s1"].DurationInMinutes = 60
	saveTimingRecord(t, ctx, db, entry.Record)
	target := slotTimingTarget(id)
	view := loadTimingView(t, ctx, target)
	require.Equal(t, "13:00", view.Schedule.EndTime)
	change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule}
	change.Schedule.EndTime = "14:00"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.NoError(t, db.Get(ctx, entry.Record))
	require.Equal(t, 2*time.Hour, dbo4calendarius.SlotDuration(entry.Data.Slots["s1"]))
	require.Equal(t, "Café", entry.Data.Slots["s1"].Locations[0].Title)
	module := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, module.Record))
	require.Equal(t, 120, module.Data.GetRecurringHappeningBrief(id).Slots["s1"].DurationInMinutes)

	view = loadTimingView(t, ctx, target)
	change.Revision, change.Schedule = view.Revision, &view.Schedule
	entry.Data.Prices = []*dbo4calendarius.HappeningPrice{{
		ID: "existing", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1},
		Amount: money.NewAmount(money.CurrencyEUR, 5000),
	}}
	saveTimingRecord(t, ctx, db, entry.Record)
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrHappeningEditStale)
	view = loadTimingView(t, ctx, target)
	require.Contains(t, view.Reason, "priced")
	change.Revision = view.Revision
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrHappeningEditUnavailable)
	require.NoError(t, db.Get(ctx, entry.Record))
	require.Equal(t, "existing", entry.Data.Prices[0].ID)
}

func TestSlotTimingOccurrencePreservesMetadataAndConcurrentCancellation(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "UTC")
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	day.Data.HappeningIDs = []string{id}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{id: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": {
			Adjustment: &dbo4calendarius.HappeningSlot{
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2027-01-04", Time: "17:00"}},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
				Locations: []dbo4calendarius.Location{{Type: "physical", Title: "Existing address"}},
			},
			RequestIDs: []string{"existing-request"},
		}},
	}}
	saveTimingRecord(t, ctx, db, day.Record)
	view := loadTimingView(t, ctx, target)
	require.Equal(t, target.Date, view.Schedule.StartDate)
	require.Equal(t, "18:30", view.Schedule.EndTime)
	require.Equal(t, &SlotTimingAdjustment{
		HappeningEditSchedule: HappeningEditSchedule{StartDate: "2027-01-04", StartTime: "17:00"},
	}, view.Adjustment)
	change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule}
	change.Schedule.StartTime = "17:15"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.NoError(t, db.Get(ctx, day.Record))
	_, current := day.Data.GetAdjustment(id, "s1")
	require.Equal(t, []string{"existing-request"}, current.RequestIDs)
	require.Equal(t, "Existing address", current.Adjustment.Locations[0].Title)
	require.Equal(t, "18:30", current.Adjustment.End.Time)
	view = loadTimingView(t, ctx, target)
	restore := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Restore: true}
	require.True(t, view.CanRestore)
	require.Equal(t, 75, view.Adjustment.DurationInMinutes)
	cancellation := CreateCancellation(pricesTestUserID, "Changed plans")
	current.Cancellation = &cancellation
	saveTimingRecord(t, ctx, db, day.Record)
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, restore), ErrHappeningEditStale)
	require.NoError(t, db.Get(ctx, day.Record))
	_, current = day.Data.GetAdjustment(id, "s1")
	require.Equal(t, "Changed plans", current.Cancellation.Reason)
	require.Equal(t, "17:15", current.Adjustment.Start.Time)
	current.Cancellation = nil
	saveTimingRecord(t, ctx, db, day.Record)
	restore.Revision = loadTimingView(t, ctx, target).Revision
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, restore))
	require.NoError(t, db.Get(ctx, day.Record))
	_, current = day.Data.GetAdjustment(id, "s1")
	require.Equal(t, []string{"existing-request"}, current.RequestIDs)
	require.Equal(t, "Existing address", current.Adjustment.Locations[0].Title)
	require.Empty(t, current.Adjustment.Start.Time)
	require.Equal(t, "12:00", loadTimingView(t, ctx, target).Schedule.StartTime)
	require.ErrorIs(t, SaveSlotTiming(ctx, "outsider", restore), facade.ErrUnauthorized)
}

func setTimingSpaceZone(t *testing.T, ctx context.Context, db dal.DB, name string) {
	t.Helper()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, space.Record))
	space.Data.Timezone = &dbmodels.Timezone{Iana: name}
	saveTimingRecord(t, ctx, db, space.Record)
}

func seedMovedTimingOccurrence(t *testing.T, ctx context.Context, target SlotTimingTarget, date, startTime string) {
	t.Helper()
	err := AdjustSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: target.HappeningID}.target(),
		Date:             target.Date,
		Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID, HappeningSlot: dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: date, Time: startTime},
					End:   dbo4calendarius.DateTime{Time: "13:30"},
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			},
		}},
	})
	require.NoError(t, err)
}

func TestSlotTimingEditsMovedTimeAcrossDSTBoundary(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2026-10-04"
	const movedDate = "2026-11-04"
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	seedMovedTimingOccurrence(t, ctx, target, movedDate, "11:00")

	before := loadTimingView(t, ctx, target)
	require.Empty(t, before.Reason)
	require.Equal(t, movedDate, before.Schedule.StartDate)
	require.Equal(t, "11:00", before.Schedule.StartTime)
	schedule := before.Schedule
	schedule.StartTime, schedule.EndTime = "11:01", "13:45"
	change := SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &schedule}
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))

	destination := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, movedDate)
	require.NoError(t, db.Get(ctx, destination.Record))
	require.Len(t, destination.Data.MovedHere, 1)
	require.Equal(t, "Europe/Dublin", destination.Data.MovedHere[0].TimeZone)
	from, err := time.Parse(time.DateOnly, movedDate)
	require.NoError(t, err)
	projected, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "Europe/Dublin", from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Len(t, projected, 1)
	require.Equal(t, target.Date, projected[0].LocalDate)
	require.Equal(t, "2026-11-04T11:01:00Z", projected[0].Start.UTC().Format(time.RFC3339))
	require.Equal(t, "2026-11-04T13:45:00Z", projected[0].End.UTC().Format(time.RFC3339))

	before = loadTimingView(t, ctx, target)
	setTimingSpaceZone(t, ctx, db, "UTC")
	change.Revision = before.Revision
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, change), ErrHappeningEditStale)
}

func TestSlotTimingRefusesInvalidTargetsAndEdits(t *testing.T) {
	ctx, _, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	bad := target
	bad.SlotID = ""
	_, err := GetSlotTiming(ctx, pricesTestUserID, bad)
	require.Error(t, err)
	bad = target
	bad.Date = "2027-02-31"
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: bad}), "valid occurrence date")
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Restore: true}), "specify one timing change")
	missing := target
	missing.SlotID = "missing"
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: missing, Schedule: &HappeningEditSchedule{}}), record.ErrRecordNotFound)
	view := loadTimingView(t, ctx, target)
	change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule}
	for _, days := range [][]dbo4calendarius.WeekdayCode{{}, {"su", "su"}, {"wrong"}} {
		change.Weekdays = days
		require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "weekdays")
	}
	change.Weekdays = []dbo4calendarius.WeekdayCode{"mo", "we"}
	change.Schedule.StartDate = "2027-07-07"
	change.Schedule.EndDate = "2027-07-06"
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "valid first and last dates")
	change.Schedule.EndDate = ""
	change.Schedule.EndTime = change.Schedule.StartTime
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "two distinct times")
	change.Schedule.EndTime = "15:00"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	require.Equal(t, []dbo4calendarius.WeekdayCode{"mo", "we"}, loadTimingView(t, ctx, target).Weekdays)

	ctx, _, id = seedHappeningEdit(t, false)
	target = slotTimingTarget(id)
	view = loadTimingView(t, ctx, target)
	change = SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &view.Schedule, Weekdays: []dbo4calendarius.WeekdayCode{"mo"}}
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "weekly schedules only")
}

func TestSlotTimingNewOccurrenceAndRestore(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	target.Date = "2027-01-03"
	view := loadTimingView(t, ctx, target)
	require.Empty(t, view.Reason)
	restore := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Restore: true}
	require.ErrorIs(t, SaveSlotTiming(ctx, pricesTestUserID, restore), ErrHappeningEditUnavailable)
	schedule := HappeningEditSchedule{StartDate: "2027-01-03", StartTime: "23:00", EndDate: "2027-01-04", EndTime: "00:30"}
	change := SlotTimingChange{SlotTimingTarget: target, Revision: view.Revision, Schedule: &schedule}
	schedule.EndTime = schedule.StartTime
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "two distinct times")
	schedule.EndTime = "00:30"
	schedule.StartDate = "2027-01-04"
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, change), "selected occurrence")
	schedule.StartDate = "2027-01-03"
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, change))
	view = loadTimingView(t, ctx, target)
	require.Equal(t, schedule, view.Schedule)
	restore.Revision = view.Revision
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, restore))
	day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	require.ErrorIs(t, db.Get(ctx, day.Record), record.ErrRecordNotFound)
}

func TestSlotTimingReadOnlyShapes(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	target := slotTimingTarget(id)
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, entry.Record))
	slot := entry.Data.Slots["s1"]
	gated, err := slotTimingView(target, entry.Data, nil, true, "")
	require.NoError(t, err)
	require.Contains(t, gated.Reason, "manages this Space")

	target.Date = "2027-01-04"
	require.Contains(t, loadTimingView(t, ctx, target).Reason, "outside this weekly schedule")
	target.Date = "2027-01-03"
	day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, _, err := readSlotTiming(ctx, slotAdjustMockTx{ReadwriteTransaction: tx, failGet: context.Canceled}, target, entry.Data, false, "")
		require.ErrorIs(t, err, context.Canceled)
		return nil
	}))
	setReason := func(reason string) {
		t.Helper()
		view, err := slotTimingView(target, entry.Data, day.Data, false, "")
		require.NoError(t, err)
		require.Contains(t, view.Reason, reason)
	}
	slot.Repeats = dbo4calendarius.RepeatPeriodMonthly
	setReason("repeat pattern")
	slot.Repeats = dbo4calendarius.RepeatPeriodWeekly
	slot.TimeZone = "Europe/Dublin"
	setReason("time zone")
	slot.TimeZone, slot.DurationInMinutes = "", 24*60
	setReason("shorter than 24 hours")
	slot.DurationInMinutes = 0

	current := &dbo4calendarius.SlotAdjustment{}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{id: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": current},
	}}
	current.Adjustment = &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing: dbo4calendarius.Timing{
			Start:    dbo4calendarius.DateTime{Date: "2027-02-03", Time: "12:00"},
			End:      dbo4calendarius.DateTime{Date: "2027-02-03", Time: "13:00"},
			TimeZone: "Mars/Olympus",
		},
	}}
	setReason("time zone")
	current.Adjustment.Start.Date, current.Adjustment.End.Date = target.Date, target.Date
	setReason("time zone")
	current.Adjustment = nil
	cancellation := CreateCancellation(pricesTestUserID, "Canceled")
	current.Cancellation = &cancellation
	setReason("Restore this occurrence")
	current.Cancellation = nil
	current.Reservations = []dbo4calendarius.SlotReservation{{}}
	setReason("reservations")
	entry.Data.Ext = map[coretypes.ExtID]any{"invalid": math.NaN()}
	_, err = slotTimingView(target, entry.Data, day.Data, false, "")
	require.ErrorContains(t, err, "encode happening revision")
}

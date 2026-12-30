package facade4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestMovedReturnKeepsElapsedDublinDuration(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Dublin")
	require.NoError(t, err)
	for _, tc := range []struct {
		name, original, away, agendaStart, agendaEnd string
		startUTC, endUTC                             time.Time
		editor                                       bool
	}{
		{
			name: "editor return across spring gap", original: "2027-03-28", away: "2027-04-04", editor: true,
			startUTC:    time.Date(2027, time.March, 28, 0, 30, 0, 0, time.UTC),
			endUTC:      time.Date(2027, time.March, 28, 1, 30, 0, 0, time.UTC),
			agendaStart: "2027-03-28T00:30:00+00:00", agendaEnd: "2027-03-28T02:30:00+01:00",
		},
		{
			name: "contract return from first to second fall hour", original: "2026-10-25", away: "2026-11-01",
			startUTC:    time.Date(2026, time.October, 25, 0, 30, 0, 0, time.UTC),
			endUTC:      time.Date(2026, time.October, 25, 1, 30, 0, 0, time.UTC),
			agendaStart: "2026-10-25T01:30:00+01:00", agendaEnd: "2026-10-25T01:30:00+00:00",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, db, id := seedHappeningEdit(t, true)
			setTimingSpaceZone(t, ctx, db, zone.String())
			target := slotTimingTarget(id)
			if !tc.editor {
				base := loadTimingView(t, ctx, target)
				base.Schedule.EndTime = "13:00"
				require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
					SlotTimingTarget: target, Revision: base.Revision, Schedule: &base.Schedule,
				}))
			}
			target.Date = tc.original
			seedMovedTimingOccurrence(t, ctx, target, tc.away, "12:00")
			require.Len(t, readMoveDay(t, ctx, db, tc.away), 1)
			endClock := tc.endUTC.In(zone).Format("15:04")
			if tc.editor {
				before := loadTimingView(t, ctx, target)
				invalid := HappeningEditSchedule{
					StartDate: target.Date, StartTime: "25:00",
					EndDate: target.Date, EndTime: "26:00",
				}
				require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
					SlotTimingTarget: target, Revision: before.Revision, Schedule: &invalid,
				}), "cannot be represented")
				require.Equal(t, before, loadTimingView(t, ctx, target))
				require.Len(t, readMoveDay(t, ctx, db, tc.away), 1)
				schedule := HappeningEditSchedule{
					StartDate: target.Date, StartTime: tc.startUTC.In(zone).Format("15:04"),
					EndDate: target.Date, EndTime: endClock,
				}
				require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{
					SlotTimingTarget: target, Revision: before.Revision, Schedule: &schedule,
				}))
			} else {
				require.NoError(t, rsFacade(db).RescheduleOccurrence(ctx, pricesTestUserID, target.SpaceID, id,
					target.SlotID, target.Date, tc.startUTC, "return-fold"))
			}

			require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, tc.away).Record), record.ErrRecordNotFound)
			source := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date)
			require.NoError(t, db.Get(ctx, source.Record))
			_, stored := source.Data.GetAdjustment(id, target.SlotID)
			require.Equal(t, target.Date, stored.Adjustment.End.Date)
			require.Equal(t, endClock, stored.Adjustment.End.Time)
			require.Equal(t, 60, stored.Adjustment.DurationInMinutes)

			expanded, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "",
				tc.startUTC, tc.startUTC.Add(time.Minute))
			require.NoError(t, err)
			require.Len(t, expanded, 1)
			require.Equal(t, target.Date, expanded[0].LocalDate)
			require.Equal(t, tc.startUTC, expanded[0].Start.UTC())
			require.Equal(t, tc.endUTC, expanded[0].End.UTC())

			a, err := newAgenda(dto4calendarius.AgendaRequest{From: target.Date, To: target.Date}, zone.String())
			require.NoError(t, err)
			require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				return a.readRecurring(ctx, tx, pricesTestSpaceID)
			}))
			require.Len(t, a.items, 1)
			require.Equal(t, target.Date, a.items[0].LocalDate)
			require.Equal(t, tc.agendaStart, a.items[0].Start)
			require.Equal(t, tc.agendaEnd, a.items[0].End)
		})
	}
}

func TestFirstSameDayEditKeepsDublinEndAcrossSpringGap(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-03-28"
	before := loadTimingView(t, ctx, target)
	// The missing hour maps both of these clocks to the same instant.
	// Keep the existing event and let the user choose a different time.
	gap := HappeningEditSchedule{StartDate: target.Date, StartTime: "01:30", EndDate: target.Date, EndTime: "02:30"}
	require.ErrorContains(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &gap}), "clock change")
	require.Equal(t, before, loadTimingView(t, ctx, target))
	edit := HappeningEditSchedule{StartDate: target.Date, StartTime: "00:30", EndDate: target.Date, EndTime: "02:30"}
	require.NoError(t, SaveSlotTiming(ctx, pricesTestUserID, SlotTimingChange{SlotTimingTarget: target, Revision: before.Revision, Schedule: &edit}))
	start := time.Date(2027, 3, 28, 0, 30, 0, 0, time.UTC)
	items, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "Europe/Dublin", start, start.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, start.Add(time.Hour), items[0].End.UTC())
	require.Equal(t, edit, loadTimingView(t, ctx, target).Schedule)
}

func TestAppAdjustSlotRejectsCollapsedGapWithoutWriting(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	setTimingSpaceZone(t, ctx, db, "Europe/Dublin")
	target := slotTimingTarget(id)
	target.Date = "2027-03-28"
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := dto4calendarius.HappeningSlotDateRequest{
		HappeningRequest: HappeningEditRequest{SpaceID: target.SpaceID, HappeningID: id}.target(),
		Date:             target.Date, Slot: dto4calendarius.HappeningSlotWithID{ID: target.SlotID},
	}
	request.Slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	request.Slot.Start = dbo4calendarius.DateTime{Date: target.Date, Time: "01:30"}
	request.Slot.End.Time = "02:30"
	request.Slot.DurationInMinutes = 60
	before := loadTimingView(t, ctx, target)
	require.ErrorContains(t, AdjustSlot(user, request), "clock change")
	require.Equal(t, before, loadTimingView(t, ctx, target))
	require.ErrorIs(t, db.Get(ctx, dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, target.Date).Record), record.ErrRecordNotFound)
	request.Slot.Start.Time = "00:30"
	request.Slot.DurationInMinutes = 120
	require.NoError(t, AdjustSlot(user, request))
	start := time.Date(2027, 3, 28, 0, 30, 0, 0, time.UTC)
	items, err := NewRecurringFacade(db).ExpandOccurrences(ctx, target.SpaceID, id, "Europe/Dublin", start, start.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, start.Add(time.Hour), items[0].End.UTC())
	require.Equal(t, "02:30", loadTimingView(t, ctx, target).Schedule.EndTime)
}

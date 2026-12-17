package facade4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cancelCopyFixture is a Thursday 18:00 Dublin series (rsCreate) with the
// helpers to cancel and revoke its 2026-10-22 occurrence and change the
// series.
type cancelCopyFixture struct {
	t       *testing.T
	f       *RecurringScheduleFacade
	db      dal.DB
	id      string
	userCtx facade.ContextWithUser
	request dto4calendarius.CancelHappeningRequest
}

func newCancelCopyFixture(t *testing.T) cancelCopyFixture {
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	return cancelCopyFixture{
		t: t, f: f, db: db, id: id,
		userCtx: facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), rsUser),
		request: dto4calendarius.CancelHappeningRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id, HappeningType: dbo4calendarius.HappeningTypeRecurring,
			},
			Date: "2026-10-22", SlotID: "0",
		},
	}
}

// changeSeries edits the stored weekly slot.
func (x cancelCopyFixture) changeSeries(change func(slot *dbo4calendarius.HappeningSlot)) {
	x.t.Helper()
	ctx := context.Background()
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, x.id)
	require.NoError(x.t, x.db.Get(ctx, happening.Record))
	change(happening.Data.Slots["0"])
	require.NoError(x.t, x.db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, happening.Record)
	}))
}

func (x cancelCopyFixture) series() dbo4calendarius.HappeningSlot {
	x.t.Helper()
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, x.id)
	require.NoError(x.t, x.db.Get(context.Background(), happening.Record))
	return *happening.Data.Slots["0"]
}

// start is the 2026-10-22 occurrence's effective start, Dublin wall clock.
func (x cancelCopyFixture) start() (string, bool) {
	x.t.Helper()
	dublin, _ := time.LoadLocation("Europe/Dublin")
	from := time.Date(2026, time.October, 22, 0, 0, 0, 0, dublin)
	occurrences, err := x.f.ExpandOccurrences(context.Background(), rsSpace, x.id, "", from, from.AddDate(0, 0, 1))
	require.NoError(x.t, err)
	require.Len(x.t, occurrences, 1)
	return occurrences[0].Start.In(dublin).Format("15:04"), occurrences[0].Cancelled
}

func toNineteen(slot *dbo4calendarius.HappeningSlot) {
	slot.Start.Time, slot.End.Time = "19:00", "20:00"
}

// cancelEntryPoints are the two writers of a single-date cancellation: the
// ordinary calendar API and the recurring-schedule facade (CommittedMe's).
var cancelEntryPoints = map[string]func(x cancelCopyFixture) error{
	"CancelHappening": func(x cancelCopyFixture) error { return CancelHappening(x.userCtx, x.request) },
	"CancelOccurrence": func(x cancelCopyFixture) error {
		return x.f.CancelOccurrence(context.Background(), rsUser, rsSpace, x.id, "0", x.request.Date, "away", "cancel-1")
	},
}

// adjustment is the stored slot adjustment of the 2026-10-22 occurrence (nil
// when there is none).
func (x cancelCopyFixture) adjustment() *dbo4calendarius.SlotAdjustment {
	x.t.Helper()
	day, _ := rsDay(x.t, x.db)
	if day.Data == nil {
		return nil
	}
	_, adjustment := day.Data.GetAdjustment(x.id, "0")
	return adjustment
}

func toTwenty(slot *dbo4calendarius.HappeningSlot) {
	slot.Start.Time, slot.End.Time = "20:00", "21:00"
}

// No cancel writer stores a copy of the weekly slot, so a revoke after the
// series changed (time, or location and then time) follows the series.
func TestRevokeFollowsTheSeriesChangedWhileCancelled(t *testing.T) {
	for entry, cancel := range cancelEntryPoints {
		for name, change := range map[string][]func(*dbo4calendarius.HappeningSlot){
			"time": {toNineteen},
			"location, then time after the revoke": {func(slot *dbo4calendarius.HappeningSlot) {
				slot.Locations = []dbo4calendarius.Location{{Type: "online", Title: "Zoom"}}
			}},
		} {
			t.Run(entry+", "+name, func(t *testing.T) {
				x := newCancelCopyFixture(t)
				require.NoError(t, cancel(x))
				adjustment := x.adjustment()
				require.NotNil(t, adjustment.Cancellation)
				assert.Nil(t, adjustment.Adjustment, "no copy of the weekly slot")
				for _, c := range change {
					x.changeSeries(c)
				}
				require.NoError(t, RevokeHappeningCancellation(x.userCtx, x.request))
				if adjustment = x.adjustment(); adjustment != nil {
					// CancelOccurrence's applied request ID stays; nothing else.
					assert.Equal(t, &dbo4calendarius.SlotAdjustment{RequestIDs: []string{"cancel-1"}}, adjustment)
				}
				x.changeSeries(toNineteen)
				got, cancelled := x.start()
				assert.Equal(t, "19:00", got)
				assert.False(t, cancelled)
			})
		}
	}
}

// Revoke never drops a stored time change, even one equal to the series:
// AdjustSlot moves the date to 19:00 (sneat-cli's full weekly copy), the
// series then moves to 19:00 too, the date is cancelled and revoked, and the
// series moves on to 20:00. The date keeps its explicit 19:00.
func TestRevokeKeepsAnOverrideTheSeriesCaughtUpWith(t *testing.T) {
	for entry, cancel := range cancelEntryPoints {
		t.Run(entry, func(t *testing.T) {
			x := newCancelCopyFixture(t)
			moved := x.series()
			moved.Start.Date = x.request.Date
			toNineteen(&moved)
			require.NoError(t, AdjustSlot(x.userCtx, dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: x.request.HappeningRequest, Date: x.request.Date,
				Slot: dto4calendarius.HappeningSlotWithID{ID: "0", HappeningSlot: moved},
			}))
			x.changeSeries(toNineteen)
			require.NoError(t, cancel(x))
			require.NoError(t, RevokeHappeningCancellation(x.userCtx, x.request))
			x.changeSeries(toTwenty)
			got, cancelled := x.start()
			assert.Equal(t, "19:00", got, "the explicit override stays")
			assert.False(t, cancelled)
		})
	}
}

// legacyCancel stores what a cancel of an earlier release stored: the
// cancellation with a copy of the weekly slot, date swapped in.
func (x cancelCopyFixture) legacyCancel() {
	x.t.Helper()
	copied := x.series()
	copied.Start.Date = x.request.Date
	cancellation := CreateCancellation(rsUser, "")
	day := dbo4calendarius.NewCalendarDayEntry(rsSpace, x.request.Date)
	day.Data.HappeningIDs = []string{x.id}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{x.id: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Adjustment: &copied, Cancellation: &cancellation}},
	}}
	rsSaveDay(x.t, x.db, day)
}

// A copy stored by an earlier release reads like a time change, and revoke
// keeps it: nothing infers that a stored slot is cancellation bookkeeping.
func TestRevokeKeepsALegacyCopy(t *testing.T) {
	x := newCancelCopyFixture(t)
	x.legacyCancel()
	got, cancelled := x.start()
	require.Equal(t, "18:00", got)
	require.True(t, cancelled)
	require.NoError(t, RevokeHappeningCancellation(x.userCtx, x.request))
	adjustment := x.adjustment()
	require.NotNil(t, adjustment)
	assert.Nil(t, adjustment.Cancellation)
	assert.NotNil(t, adjustment.Adjustment)
	x.changeSeries(toNineteen)
	got, cancelled = x.start()
	assert.Equal(t, "18:00", got)
	assert.False(t, cancelled)
}

// A dated revoke reinstates only that occurrence: it never reopens a series
// cancelled as a whole, in either order of the two cancellations; only an
// undated revoke does.
func TestDatedRevokeLeavesACancelledSeriesCancelled(t *testing.T) {
	for name, cancelBoth := range map[string]func(x cancelCopyFixture, whole dto4calendarius.CancelHappeningRequest){
		"date, then series": func(x cancelCopyFixture, whole dto4calendarius.CancelHappeningRequest) {
			require.NoError(x.t, CancelHappening(x.userCtx, x.request))
			require.NoError(x.t, CancelHappening(x.userCtx, whole))
		},
		"series, then date": func(x cancelCopyFixture, whole dto4calendarius.CancelHappeningRequest) {
			require.NoError(x.t, CancelHappening(x.userCtx, whole))
			require.NoError(x.t, CancelHappening(x.userCtx, x.request))
		},
	} {
		t.Run(name, func(t *testing.T) {
			x := newCancelCopyFixture(t)
			whole := x.request
			whole.Date, whole.SlotID = "", ""
			cancelBoth(x, whole)
			require.NoError(t, RevokeHappeningCancellation(x.userCtx, x.request))

			happening := dbo4calendarius.NewHappeningEntry(rsSpace, x.id)
			require.NoError(t, x.db.Get(context.Background(), happening.Record))
			assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, happening.Data.Status, "the series stays cancelled")
			assert.NotNil(t, happening.Data.Cancellation)
			if adjustment := x.adjustment(); adjustment != nil {
				assert.Nil(t, adjustment.Cancellation, "the date's own cancellation is revoked")
			}
			nextWeek := rsReservation(18, 0, 30, "h", "r1")
			nextWeek.StartsAt = nextWeek.StartsAt.AddDate(0, 0, 7)
			_, err := x.f.ReserveSlot(context.Background(), rsUser, rsSpace, x.id, "0", "2026-10-29", nextWeek, rsHold)
			require.ErrorIs(t, err, contract4calendarius.ErrRecurringHappeningClosed, "a cancelled series takes no new holds")

			require.NoError(t, RevokeHappeningCancellation(x.userCtx, whole))
			require.NoError(t, x.db.Get(context.Background(), happening.Record))
			assert.Equal(t, dbo4calendarius.HappeningStatusActive, happening.Data.Status, "an undated revoke reopens the series")
		})
	}
}

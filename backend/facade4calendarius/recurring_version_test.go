package facade4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Both facades write one participant list and one version, and a
// participants-only Event update keeps the plan and the Space's brief. The
// shared happening worker moves the version of every event write, so
// SetParticipants on an Event must not move it twice.
func TestRecurringEventParticipantsAreSharedByBothFacades(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	events := NewEventHappeningsFacade(db)
	created, err := events.CreateEventHappening(ctx, rsUser, rsSpace, calendariusmodels.CreateEventHappeningRequest{
		RequestID: "recurring-event", Type: calendariusmodels.EventHappeningTypeRecurring,
		Recurrence:   &calendariusmodels.EventHappeningRecurrence{Repeats: dbo4calendarius.RepeatPeriodWeekly},
		Spec:         calendariusmodels.EventHappeningSpec{Title: "Weekly"},
		Participants: []string{"buyer1"},
	})
	require.NoError(t, err)
	id, version := created.Event.ID, created.Event.Version
	assertStored := func(step string, participants ...string) {
		t.Helper()
		event, err := events.GetEventHappening(ctx, rsUser, rsSpace, id)
		require.NoError(t, err, step)
		recurring, err := f.GetRecurring(ctx, rsSpace, id)
		require.NoError(t, err, step)
		assert.Equal(t, version, event.Version, step)
		assert.Equal(t, version, recurring.Version, step)
		assert.Equal(t, participants, event.ParticipantIDs, step)
		assert.Equal(t, participants, recurring.Participants, step)
	}
	assertStored("create", "buyer1")
	require.NoError(t, f.SetParticipants(ctx, rsUser, rsSpace, id, []string{"buyer1", "mentor1"}, "people"))
	version++
	assertStored("participants", "buyer1", "mentor1")

	load := func() (*dbo4calendarius.CalendariusSpaceDbo, map[string]*dbo4calendarius.HappeningSlot) {
		module := dbo4spaceus.NewSpaceModuleEntry(rsSpace, "calendarius", new(dbo4calendarius.CalendariusSpaceDbo))
		happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
		require.NoError(t, db.Get(ctx, module.Record))
		require.NoError(t, db.Get(ctx, happening.Record))
		return module.Data, happening.Data.Slots
	}
	wantModule, wantSlots := load()
	require.NotNil(t, wantModule.RecurringHappenings[id])
	updated, err := events.UpdateEventHappening(ctx, rsUser, rsSpace, id, calendariusmodels.UpdateEventHappeningRequest{
		RequestID: "clear", ExpectedVersion: version, Participants: &[]string{},
	})
	require.NoError(t, err)
	version++
	assert.Equal(t, calendariusmodels.EventHappeningChanged, updated.Disposition)
	assertStored("clear")
	gotModule, gotSlots := load()
	assert.Equal(t, wantModule, gotModule)
	assert.Equal(t, wantSlots, gotSlots)
}

func setRecurringTestHappening(t *testing.T, db dal.DB, id string, change func(*dbo4calendarius.HappeningDbo)) {
	t.Helper()
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
		if err := tx.Get(ctx, happening.Record); err != nil {
			return err
		}
		change(happening.Data)
		return tx.Set(ctx, happening.Record)
	}))
}

// A version that cannot move refuses a new mutation, writes nothing and does
// not record its request ID; a replay is still a no-op.
func TestRecurringSchedule_VersionCeiling(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("ceiling"))
	require.NoError(t, err)
	id := created.HappeningID
	moved := time.Date(2026, time.October, 22, 10, 0, 0, 0, time.UTC)
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "", "applied"))
	require.NoError(t, f.SetParticipants(ctx, rsUser, rsSpace, id, []string{"a"}, "applied"))

	const ceiling int64 = calendariusmodels.EventHappeningMaxSafeInteger
	load := func() (*dbo4calendarius.HappeningDbo, *dbo4calendarius.CalendarDayDbo) {
		happening, day := dbo4calendarius.NewHappeningEntry(rsSpace, id), dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
		require.NoError(t, db.Get(ctx, happening.Record))
		require.NoError(t, db.Get(ctx, day.Record))
		return happening.Data, day.Data
	}
	setRecurringTestHappening(t, db, id, func(dbo *dbo4calendarius.HappeningDbo) { dbo.Version = ceiling })
	wantHappening, wantDay := load()
	require.Equal(t, ceiling, wantHappening.Version)

	expected := ceiling
	options := calendariusmodels.RecurringMutationOptions{ExpectedVersion: &expected}
	for name, mutate := range map[string]func(requestID string) error{
		"cancel": func(requestID string) error {
			return f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "", requestID)
		},
		"reschedule": func(requestID string) error {
			return f.RescheduleOccurrenceWithOptions(ctx, rsUser, rsSpace, id, "0", "2026-10-22", moved, requestID, options)
		},
		"participants": func(requestID string) error {
			return f.SetParticipantsWithOptions(ctx, rsUser, rsSpace, id, []string{"b"}, requestID, options)
		},
	} {
		assert.ErrorIs(t, mutate("new"), contract4calendarius.ErrEventHappeningVersionConflict, name)
		assert.NoError(t, mutate("applied"), name)
	}
	gotHappening, gotDay := load()
	assert.Equal(t, wantHappening, gotHappening)
	assert.Equal(t, wantDay, gotDay)
}

package facade4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regressions for the lease review (Opus probes, Astra B1/B2, Neon B1/M2).

// rsFailing is a facade on db whose transactions are tx, with f's clock.
func rsFailing(f *RecurringScheduleFacade, db dal.DB, tx recurringFailTx) *RecurringScheduleFacade {
	g := rsFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		tx.ReadwriteTransaction = inner
		return tx
	}})
	g.now = f.now
	return g
}

// rsConfirm confirms holder's requestID on the conformance occurrence of id
// with the lease ID stored for it.
func rsConfirm(f *RecurringScheduleFacade, id string, r calendariusmodels.SlotReservation) (calendariusmodels.SlotReservationMutation, error) {
	return f.ConfirmSlotReservation(context.Background(), rsUser, rsSpace, id, "0", "2026-10-22", r.Holder, r.RequestID,
		rsLeaseOn(f, rsSpace, "2026-10-22", r.Holder, r.RequestID))
}

// A refused late confirm removes the lease and commits that: once the
// competing hold goes, a redelivered confirm is still refused (Opus B1,
// Astra B2). The competing live hold is seeded on Auckland's record directly,
// so no new hold evicts the expired lease first and the confirm takes the
// committed-refusal path (Opus confirm m1).
func TestConfirmSlotReservation_RefusalIsFinal(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	nz := rsCreate(t, f, rsAucklandRequest("nz"))
	mine := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
	leaseID := rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID)
	rsAdvance(f, rsHold)
	x := rsReservation(18, 0, 30, "x", "x1")
	x.ExpiresAt, x.LeaseID = f.now().Add(rsHold), "seeded-x1"
	seeded := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-23")
	seeded.Data.HappeningIDs = []string{nz}
	seeded.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{nz: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Reservations: []dbo4calendarius.SlotReservation{dbo4calendarius.NewSlotReservation(x)}}},
	}}
	rsSaveDay(t, db, seeded)
	require.Equal(t, leaseID, rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID), "nothing evicted the expired lease")

	_, err := f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	require.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
	require.ErrorContains(t, err, contract4calendarius.ErrSlotTaken.Error(), "refused as a new hold, not found missing")
	require.NotErrorIs(t, err, contract4calendarius.ErrSlotTaken)
	assert.Equal(t, rsNoLease, rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID), "the refusal committed the removal")
	released, err := f.ReleaseSlotReservation(ctx, rsUser, rsSpace, nz, "0", "2026-10-23", x.Holder, x.RequestID, x.LeaseID)
	require.NoError(t, err)
	require.Equal(t, calendariusmodels.SlotReleaseRemoved, released.Disposition, "the seeded competing hold was stored and is now gone")

	result, err := f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired, "a redelivered confirm stays refused")
	assert.Empty(t, result.Disposition)
	_, exists := rsDay(t, db)
	assert.False(t, exists, "the refused lease was removed, and nothing else remains")
}

// A refused confirm whose removal cannot be stored returns the storage
// error (retryable) and keeps the lease.
func TestConfirmSlotReservation_RefusalStoreFailure(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	mine := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
	require.NoError(t, f.CancelHappening(ctx, rsUser, rsSpace, id, "closed", "close"))
	_, err := rsConfirm(rsFailing(f, db, recurringFailTx{failDelete: true}), id, mine)
	assert.ErrorContains(t, err, "simulated delete error")
	assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
	assert.NotEqual(t, rsNoLease, rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID))
	_, err = rsConfirm(f, id, mine)
	assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
	assert.ErrorContains(t, err, contract4calendarius.ErrRecurringHappeningClosed.Error())
}

// An expired lease whose contact was deleted meanwhile is refused as a new
// hold would be, and removed.
func TestConfirmSlotReservation_ExpiredLeaseOfADeletedContact(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	mine := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
	leaseID := rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID)
	rsAdvance(f, rsHold)
	setContactStatus(t, db, facade4calendariustest.ConformanceReservationResource.ItemID, briefs4contactus.ContactStatusDeleted)
	_, err := f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
	assert.NotErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorContains(t, err, "not an active contact")
	_, exists := rsDay(t, db)
	assert.False(t, exists, "the refused lease was removed")
}

// A live lease whose occurrence or Happening can no longer be booked is
// voided and removed, so the consumer cancels instead of capturing (Opus M3,
// Neon M2, Astra M1); a failure to read is returned as it is.
func TestConfirmSlotReservation_VoidsALiveLease(t *testing.T) {
	ctx := context.Background()
	contactKey := dal4contactus.NewContactKey(rsSpace, facade4calendariustest.ConformanceReservationResource.ItemID)
	for name, c := range map[string]struct {
		change func(t *testing.T, f *RecurringScheduleFacade, db dal.DB, id string)
		cause  error
	}{
		"occurrence cancelled": {func(t *testing.T, f *RecurringScheduleFacade, _ dal.DB, id string) {
			require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "", "cancel"))
		}, contract4calendarius.ErrOccurrenceCancelled},
		"happening closed": {func(t *testing.T, f *RecurringScheduleFacade, _ dal.DB, id string) {
			require.NoError(t, f.CancelHappening(ctx, rsUser, rsSpace, id, "closed", "close"))
		}, contract4calendarius.ErrRecurringHappeningClosed},
		"contact deleted": {func(t *testing.T, _ *RecurringScheduleFacade, db dal.DB, _ string) {
			require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				data := map[string]any{"title": "gone", "status": briefs4contactus.ContactStatusDeleted}
				return tx.Set(ctx, dalrecord.NewRecordWithData(contactKey, &data))
			}))
		}, calendariusmodels.ErrInvalidRecurringRequest},
		"contact missing": {func(t *testing.T, _ *RecurringScheduleFacade, db dal.DB, _ string) {
			require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Delete(ctx, contactKey)
			}))
		}, calendariusmodels.ErrInvalidRecurringRequest},
	} {
		t.Run(name, func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			mine := rsReservation(18, 0, 30, "a", "a1")
			require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
			leaseID := rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID)
			c.change(t, f, db, id)
			result, err := f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
			assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
			assert.NotErrorIs(t, err, c.cause, "the cause is in the message only")
			assert.ErrorContains(t, err, c.cause.Error())
			assert.Empty(t, result.Disposition)
			assert.Equal(t, rsNoLease, rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID), "the voided lease is removed")
			_, err = f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
			assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired, "and stays gone")
		})
	}

	t.Run("contact unreadable", func(t *testing.T) {
		f, db := newRecurringScheduleTestFacade(t)
		id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
		mine := rsReservation(18, 0, 30, "a", "a1")
		require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
		_, err := rsConfirm(rsFailing(f, db, recurringFailTx{failGetCollection: contactKey.Collection()}), id, mine)
		assert.ErrorContains(t, err, "simulated get error")
		assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
		result, err := rsConfirm(f, id, mine)
		require.NoError(t, err)
		assert.Equal(t, calendariusmodels.SlotReservationConfirmed, result.Disposition)
	})
}

// Two servers whose clocks straddle a lease's ExpiresAt by a second: the
// reserve on another day record removes the expired lease it passes over,
// so the slow server's confirm finds it gone; in the other order the
// confirmed hold blocks the reserve. At most one hold of the interval is
// ever confirmed (Opus M1, Astra B1, Neon B1).
func TestSlotReservations_ClockSkewNeverDoubleBooks(t *testing.T) {
	ctx := context.Background()
	for _, reserveFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "reserve first", false: "confirm first"}[reserveFirst], func(t *testing.T) {
			f, db := newRecurringScheduleTestFacade(t)
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			nz := rsCreate(t, f, rsAucklandRequest("nz"))
			mine := rsReservation(18, 0, 30, "a", "a1")
			require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
			rsAdvance(f, rsHold-time.Second) // f: 1 s before ExpiresAt
			g := rsFacade(db)
			rsAdvance(g, rsHold+time.Second) // g: 1 s after ExpiresAt
			x := rsReservation(18, 0, 30, "x", "x1")
			if reserveFirst {
				require.NoError(t, rsErr(g.ReserveSlot(ctx, rsUser, rsSpace, nz, "0", "2026-10-23", x, rsHold)))
				_, exists := rsDay(t, db)
				assert.False(t, exists, "the reserve removed a1, and its emptied day record")
				_, err := rsConfirm(f, id, mine)
				assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
				require.NoError(t, rsErr(g.ConfirmSlotReservation(ctx, rsUser, rsSpace, nz, "0", "2026-10-23", x.Holder, x.RequestID,
					rsLeaseOn(g, rsSpace, "2026-10-23", x.Holder, x.RequestID))))
			} else {
				require.NoError(t, rsErr(rsConfirm(f, id, mine)))
				assert.ErrorIs(t, rsErr(g.ReserveSlot(ctx, rsUser, rsSpace, nz, "0", "2026-10-23", x, rsHold)), contract4calendarius.ErrSlotTaken)
			}
			rsAdvance(g, 48*time.Hour)
			listed, err := g.ListSlotReservations(ctx, rsSpace, calendariusmodels.SlotReservationQuery{
				From: time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.October, 23, 0, 0, 0, 0, time.UTC),
				Resource: facade4calendariustest.ConformanceReservationResource,
			})
			require.NoError(t, err)
			assert.Len(t, listed, 1, "one confirmed hold of the interval")
		})
	}
}

// A reserve that removes an expired conflicting lease from a neighbouring
// day record saves what else that record holds, and a failure to store it
// rolls the reserve back.
func TestReserveSlot_EvictsNeighbouringExpiredLeases(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	nz := rsCreate(t, f, rsAucklandRequest("nz"))
	mine, kept := rsReservation(18, 0, 30, "a", "a1"), rsReservation(19, 0, 30, "b", "b1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", kept, rsHold)))
	require.NoError(t, rsErr(rsConfirm(f, id, kept)))
	rsAdvance(f, rsHold)
	x := rsReservation(18, 0, 30, "x", "x1")

	err := rsErr(rsFailing(f, db, recurringFailTx{failSetID: "2026-10-22"}).ReserveSlot(ctx, rsUser, rsSpace, nz, "0", "2026-10-23", x, rsHold))
	assert.ErrorContains(t, err, "simulated set error")
	_, exists := rsDayOn(t, db, "2026-10-23")
	assert.False(t, exists, "nothing was stored")
	assert.NotEqual(t, rsNoLease, rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID))

	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, nz, "0", "2026-10-23", x, rsHold)))
	day, exists := rsDay(t, db)
	require.True(t, exists)
	assert.Equal(t, []string{"b1"}, func() (ids []string) {
		for _, r := range day.Data.Reservations() {
			ids = append(ids, r.RequestID)
		}
		return ids
	}(), "a1 is removed, the confirmed b1 stays")
}

// An expired lease confirmed as a new hold removes the expired conflicting
// leases it passes over on neighbouring records, and a failure to store
// them rolls the confirm back.
func TestConfirmSlotReservation_ExpiredEvicts(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	nz := rsCreate(t, f, rsAucklandRequest("nz"))
	mine := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
	// A conflicting expired lease on Auckland's record, as only an earlier
	// release could have left it.
	stale := rsReservation(18, 0, 30, "y", "y1")
	expiresAt := rsNow.Add(rsHold)
	stale.ExpiresAt = expiresAt
	auckland := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-23")
	auckland.Data.HappeningIDs = []string{nz}
	addReservation(auckland.Data, nz, "0", stale)
	rsSaveDay(t, db, auckland)
	rsAdvance(f, rsHold)

	_, err := rsConfirm(rsFailing(f, db, recurringFailTx{failDeleteID: "2026-10-23"}), id, mine)
	assert.ErrorContains(t, err, "simulated delete error")
	_, exists := rsDayOn(t, db, "2026-10-23")
	assert.True(t, exists, "rolled back")

	result, err := rsConfirm(f, id, mine)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationConfirmed, result.Disposition)
	_, exists = rsDayOn(t, db, "2026-10-23")
	assert.False(t, exists, "the stale lease and its emptied record are gone")
}

// rsOrdinaryClock sets the ordinary writers' clock to at for the test.
func rsOrdinaryClock(t *testing.T, at time.Time) {
	t.Helper()
	original := ordinaryWriteClock
	t.Cleanup(func() { ordinaryWriteClock = original })
	ordinaryWriteClock = func() time.Time { return at }
}

// Ordinary writes to a day record prune its expired leases too (Opus m2,
// Neon m1), including another happening's, with its happening ID.
func TestOrdinaryWritesPruneExpiredLeases(t *testing.T) {
	ctx := context.Background()
	type fixture struct {
		f       *RecurringScheduleFacade
		db      dal.DB
		id      string
		userCtx facade.ContextWithUser
		request dto4calendarius.HappeningRequest
	}
	setup := func(t *testing.T) fixture {
		f, db := newRecurringScheduleTestFacade(t)
		id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
		other := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("other"))
		require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, other, "0", "2026-10-22", rsReservation(10, 0, 30, "o", "o1"), rsHold)))
		return fixture{f: f, db: db, id: id, userCtx: facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), rsUser),
			request: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id, HappeningType: dbo4calendarius.HappeningTypeRecurring,
			}}
	}
	expire := func(t *testing.T, x fixture) {
		rsOrdinaryClock(t, rsNow.Add(rsHold))
		rsAdvance(x.f, rsHold)
	}
	only := func(t *testing.T, x fixture) dbo4calendarius.CalendarDayEntry {
		t.Helper()
		day, exists := rsDay(t, x.db)
		require.True(t, exists)
		assert.Empty(t, day.Data.Reservations(), "the expired lease is pruned")
		assert.Equal(t, []string{x.id}, day.Data.HappeningIDs, "with its happening's ID")
		return day
	}
	moved := func(t *testing.T, x fixture) dto4calendarius.HappeningSlotWithID {
		happening := dbo4calendarius.NewHappeningEntry(rsSpace, x.id)
		require.NoError(t, x.db.Get(ctx, happening.Record))
		slot := *happening.Data.Slots["0"]
		slot.Start.Date, slot.Start.Time, slot.End.Time = "2026-10-22", "18:30", "19:30"
		return dto4calendarius.HappeningSlotWithID{ID: "0", HappeningSlot: slot}
	}

	t.Run("CancelOccurrence", func(t *testing.T) {
		x := setup(t)
		expire(t, x)
		require.NoError(t, x.f.CancelOccurrence(ctx, rsUser, rsSpace, x.id, "0", "2026-10-22", "", "cancel"))
		assert.NotNil(t, only(t, x).Data.HappeningAdjustments[x.id].Slots["0"].Cancellation)
	})
	t.Run("AdjustSlot", func(t *testing.T) {
		x := setup(t)
		expire(t, x)
		require.NoError(t, AdjustSlot(x.userCtx, dto4calendarius.HappeningSlotDateRequest{HappeningRequest: x.request, Date: "2026-10-22", Slot: moved(t, x)}))
		assert.NotNil(t, only(t, x).Data.HappeningAdjustments[x.id].Slots["0"].Adjustment)
	})
	t.Run("dated CancelHappening", func(t *testing.T) {
		x := setup(t)
		// The happening is already on the day (a confirmed hold of its own).
		mine := rsReservation(18, 0, 30, "a", "a1")
		require.NoError(t, rsErr(x.f.ReserveSlot(ctx, rsUser, rsSpace, x.id, "0", "2026-10-22", mine, rsHold)))
		require.NoError(t, rsErr(rsConfirm(x.f, x.id, mine)))
		expire(t, x)
		require.NoError(t, CancelHappening(x.userCtx, dto4calendarius.CancelHappeningRequest{HappeningRequest: x.request, Date: "2026-10-22", SlotID: "0"}))
		day, exists := rsDay(t, x.db)
		require.True(t, exists)
		assert.Equal(t, []string{x.id}, day.Data.HappeningIDs)
		assert.Len(t, day.Data.Reservations(), 1, "the confirmed hold stays")
		assert.NotNil(t, day.Data.HappeningAdjustments[x.id].Slots["0"].Cancellation)
	})
	t.Run("RevokeHappeningCancellation", func(t *testing.T) {
		x := setup(t)
		request := dto4calendarius.CancelHappeningRequest{HappeningRequest: x.request, Date: "2026-10-22", SlotID: "0"}
		require.NoError(t, CancelHappening(x.userCtx, request))
		expire(t, x)
		require.NoError(t, RevokeHappeningCancellation(x.userCtx, request))
		_, exists := rsDay(t, x.db)
		assert.False(t, exists, "nothing remains once the lease is pruned and the cancellation revoked")
	})
	t.Run("CancelSlotAdjustment with nothing to cancel", func(t *testing.T) {
		x := setup(t)
		expire(t, x)
		require.NoError(t, CancelSlotAdjustment(x.userCtx, dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: x.request, Date: "2026-10-22", SlotID: "0"}))
		_, exists := rsDay(t, x.db)
		assert.False(t, exists, "the pruned record is stored: here, deleted")
	})
	t.Run("CancelSlotAdjustment", func(t *testing.T) {
		x := setup(t)
		require.NoError(t, AdjustSlot(x.userCtx, dto4calendarius.HappeningSlotDateRequest{HappeningRequest: x.request, Date: "2026-10-22", Slot: moved(t, x)}))
		expire(t, x)
		require.NoError(t, CancelSlotAdjustment(x.userCtx, dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: x.request, Date: "2026-10-22", SlotID: "0"}))
		_, exists := rsDay(t, x.db)
		assert.False(t, exists)
	})
}

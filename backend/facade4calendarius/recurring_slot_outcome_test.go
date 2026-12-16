package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regressions for Astra's verification of the lease batch (B1, M1, M3, m2).

// An authorizer that denies a confirm with either final sentinel, direct or
// wrapped, is a denial: the error wraps neither sentinel (only a committed
// refusal may), the lease stays stored, and an allowed retry confirms it
// (Astra B1).
func TestConfirmSlotReservation_AuthorizerSentinelsAreDenials(t *testing.T) {
	for name, denial := range map[string]error{
		"expired":         contract4calendarius.ErrSlotReservationExpired,
		"voided":          contract4calendarius.ErrSlotReservationVoided,
		"wrapped expired": fmt.Errorf("policy: %w", contract4calendarius.ErrSlotReservationExpired),
		"wrapped voided":  fmt.Errorf("policy: %w", contract4calendarius.ErrSlotReservationVoided),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			_, db := newRecurringScheduleTestFacade(t)
			denied := false
			f, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, func(_ context.Context, _ dal.ReadwriteTransaction, r RecurringWriteRequest) error {
				if denied && r.Action == RecurringWriteConfirmReservation {
					return denial
				}
				return nil
			})
			require.NoError(t, err)
			f.now = func() time.Time { return rsNow }
			id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
			mine := rsReservation(18, 0, 30, "a", "a1")
			acquired, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)
			require.NoError(t, err)

			denied = true
			result, err := rsConfirm(f, id, mine)
			require.Error(t, err)
			assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
			assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
			assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningUnauthorized, "the unauthorized class is kept (Opus confirm m2)")
			assert.ErrorContains(t, err, ErrRecurringWriteUnauthorized.Error())
			assert.ErrorContains(t, err, denial.Error(), "the authorizer's message is kept")
			assert.Empty(t, result.Disposition)
			listed := rsListed(t, f, id)
			require.Len(t, listed, 1, "the lease is still stored")
			assert.False(t, listed[0].Reservation.Confirmed())

			denied = false
			result, err = rsConfirm(f, id, mine)
			require.NoError(t, err)
			assert.Equal(t, calendariusmodels.SlotReservationConfirmed, result.Disposition)
			assert.Equal(t, acquired.Reservation.LeaseID, result.Reservation.LeaseID)
		})
	}
}

// ackLostDB commits every transaction and then returns err, as a commit RPC
// whose response was lost after the server committed.
type ackLostDB struct {
	dal.DB
	err error
}

func (d ackLostDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	if err := d.DB.RunReadwriteTransaction(ctx, f, options...); err != nil {
		return err
	}
	return d.err
}

// A write whose acknowledgement is lost has committed: the error is
// ambiguous (never a final sentinel, from any method, even if the
// transport's error wraps one), and a retry of the same command tells the
// outcome: a reserve and a confirm answer replayed with the original lease
// ID, a committed confirm refusal Expired, a release absent (Astra M1 and
// m1, Neon m2).
func TestSlotReservations_LostAcknowledgementRetries(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	lost := func(err error) *RecurringScheduleFacade {
		g := rsFacade(ackLostDB{DB: db, err: err})
		g.now = f.now
		return g
	}
	// transport is a transport error that happens to wrap a final sentinel:
	// still not a committed refusal.
	transport := fmt.Errorf("commit: %w", contract4calendarius.ErrSlotReservationVoided)
	notFinal := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
		assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
		assert.ErrorContains(t, err, transport.Error())
	}
	deadline := errors.New("commit: deadline exceeded")
	mine := rsReservation(18, 0, 30, "a", "a1")

	_, err := lost(transport).ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)
	notFinal(t, err)
	leaseID := rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID)
	require.NotEqual(t, rsNoLease, leaseID, "the reserve committed")
	result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition)
	assert.Equal(t, leaseID, result.Reservation.LeaseID, "the retry returns the lease ID the lost answer carried")

	_, err = lost(transport).ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	notFinal(t, err)
	require.True(t, rsListed(t, f, id)[0].Reservation.Confirmed(), "the confirm committed")
	result, err = f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition)
	assert.Equal(t, leaseID, result.Reservation.LeaseID)

	_, err = lost(transport).ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	notFinal(t, err)
	released, err := f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReleaseAbsent, released.Disposition, "the release committed")

	// A committed refusal whose answer (Voided) was lost: the retry finds
	// the lease gone and answers Expired.
	other := rsReservation(19, 0, 30, "b", "b1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", other, rsHold)))
	otherLease := rsLeaseOn(f, rsSpace, "2026-10-22", other.Holder, other.RequestID)
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "closed", "cancel-1"))
	_, err = lost(deadline).ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", other.Holder, other.RequestID, otherLease)
	require.ErrorIs(t, err, deadline)
	assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationVoided)
	assert.Equal(t, rsNoLease, rsLeaseOn(f, rsSpace, "2026-10-22", other.Holder, other.RequestID), "the refusal committed")
	_, err = f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", other.Holder, other.RequestID, otherLease)
	assert.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
}

// sentinelListDB fails every read of several records with err.
type sentinelListDB struct {
	dal.DB
	err error
}

func (d sentinelListDB) GetMulti(context.Context, []dalrecord.Record) error { return d.err }

// A list that fails with an error wrapping a final sentinel does not return
// the sentinel (Astra m1).
func TestListSlotReservations_FailureIsNeverFinal(t *testing.T) {
	_, db := newRecurringScheduleTestFacade(t)
	transport := fmt.Errorf("read: %w", contract4calendarius.ErrSlotReservationExpired)
	_, err := rsFacade(sentinelListDB{DB: db, err: transport}).ListSlotReservations(context.Background(), rsSpace, calendariusmodels.SlotReservationQuery{
		From: time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.October, 23, 0, 0, 0, 0, time.UTC),
	})
	require.ErrorContains(t, err, transport.Error())
	assert.NotErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
}

// A facade built as a struct literal, without a clock, reads time.Now
// instead of panicking in ordinary occurrence writes (Astra m2).
func TestRecurringScheduleFacade_StructLiteralHasAClock(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("c"))
	literal := &RecurringScheduleFacade{RecurringFacade: NewRecurringFacade(db)}
	require.NoError(t, literal.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "closed", "cancel-1"))
	require.NoError(t, literal.RescheduleOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22",
		time.Date(2026, time.October, 22, 19, 0, 0, 0, time.UTC), "reschedule-1"))
}

// indexEntries follows Firestore's documented single-field rules: its
// example document /cities/SF has 13 automatic index entries. A map inside
// an array is counted in full, an upper bound.
func TestIndexEntries_FirestoreRules(t *testing.T) {
	count := func(raw string) (entries int) {
		var fields map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &fields))
		for _, value := range fields {
			entries += indexEntries(value)
		}
		return entries
	}
	assert.Equal(t, 13, count(`{"city_name":"San Francisco","temperatures":{"summer":67,"winter":55},"neighborhoods":["Mission","SoMa","Marina"]}`))
	assert.Equal(t, 2+(2+2)+1+(2+1), count(`{"list":[{"a":1},"x",["y"]]}`))
	assert.Equal(t, 2, count(`{"none":null}`))
}

// The figures the budget's comment states: a hold at the limits adds at
// most 41 entries, 200 of them take 7,404, and an occurrence adjustment with
// a cancellation, a time change and 20 request IDs takes 61 (illustrative:
// richer adjustments, e.g. a reschedule that keeps the duration and
// weekdays, take more).
func TestDayRecordMeasure_BudgetFigures(t *testing.T) {
	part := strings.Repeat("p", calendariusmodels.SlotReservationRefPartMaxBytes)
	ref := coretypes.ItemRef{ExtID: coretypes.ExtID(part), Collection: part, ItemID: part}
	day := &dbo4calendarius.CalendarDayDbo{HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{}}
	empty := dayIndexEntries(day)
	for i := range calendariusmodels.SlotReservationsPerDayMax {
		before := dayIndexEntries(day)
		happeningID := fmt.Sprintf("rs%020d", i)
		day.HappeningIDs = append(day.HappeningIDs, happeningID)
		day.HappeningAdjustments[happeningID] = &dbo4calendarius.HappeningAdjustment{Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {
			Reservations: []dbo4calendarius.SlotReservation{dbo4calendarius.NewSlotReservation(calendariusmodels.SlotReservation{
				StartsAt: rsNow.Truncate(time.Minute), Minutes: 1440, Resource: ref, Holder: ref,
				RequestID: fmt.Sprintf("%03d", i) + strings.Repeat("r", calendariusmodels.SlotReservationRequestIDMaxBytes-3),
				ExpiresAt: rsNow, LeaseID: strings.Repeat("l", calendariusmodels.SlotReservationLeaseIDMaxBytes),
			})},
		}}}
		assert.LessOrEqual(t, dayIndexEntries(day)-before, 41)
	}
	assert.Equal(t, 41, dayIndexEntries(dbo4calendariusDayOf(day, 1))-empty)
	assert.Equal(t, 7404, dayIndexEntries(day))
	assert.Less(t, dayRecordSize(day), reservationDayBytesMax)

	loaded := &dbo4calendarius.SlotAdjustment{
		Cancellation: &dbo4calendarius.Cancellation{At: rsNow, By: dbmodels.ByUser{UID: "u", Title: "t"}, Reason: "r"},
		Adjustment:   &dbo4calendarius.HappeningSlot{},
	}
	loaded.Adjustment.Start.Date, loaded.Adjustment.Start.Time, loaded.Adjustment.End.Time = "2026-10-22", "18:30", "19:30"
	loaded.Adjustment.TimeZone = "Europe/Dublin"
	for i := range calendariusmodels.RecurringRequestIDHistoryMin {
		loaded.RequestIDs = append(loaded.RequestIDs, fmt.Sprintf("r%02d", i))
	}
	assert.Equal(t, 61, dayIndexEntries(&dbo4calendarius.CalendarDayDbo{
		HappeningIDs:         []string{"h"},
		HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{"h": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": loaded}}},
	}))
}

// dbo4calendariusDayOf is a day record with the first n happenings of day.
func dbo4calendariusDayOf(day *dbo4calendarius.CalendarDayDbo, n int) *dbo4calendarius.CalendarDayDbo {
	first := &dbo4calendarius.CalendarDayDbo{HappeningAdjustments: map[string]*dbo4calendarius.HappeningAdjustment{}}
	for _, happeningID := range day.HappeningIDs[:n] {
		first.HappeningIDs = append(first.HappeningIDs, happeningID)
		first.HappeningAdjustments[happeningID] = day.HappeningAdjustments[happeningID]
	}
	return first
}

// rsAddSmallOccurrence adds to day an ordinary adjustment of its own
// happening with 20 short request IDs: many index entries, few bytes.
func rsAddSmallOccurrence(day dbo4calendarius.CalendarDayEntry, n int) {
	adjustment := &dbo4calendarius.SlotAdjustment{}
	for i := range calendariusmodels.RecurringRequestIDHistoryMin {
		adjustment.RequestIDs = append(adjustment.RequestIDs, fmt.Sprintf("r%02d", i))
	}
	busy := fmt.Sprintf("busy%04d", n)
	day.Data.HappeningIDs = append(day.Data.HappeningIDs, busy)
	day.Data.HappeningAdjustments[busy] = &dbo4calendarius.HappeningAdjustment{Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": adjustment}}
}

// A lease that expires on a day ordinary writes filled to the index budget
// meanwhile is refused as a new hold would be: Expired, with the capacity
// cause in the message, and removed (Neon confirm m1).
func TestConfirmSlotReservation_ExpiredLeaseOnAFullDay(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("busy"))
	mine := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine, rsHold)))
	leaseID := rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID)
	// Full even without the lease itself, which the re-check ignores (it
	// adds at most 41 entries).
	day, _ := rsDay(t, db)
	for n := 0; dayIndexEntries(day.Data) < reservationDayIndexEntriesMax+41; n++ {
		rsAddSmallOccurrence(day, n)
	}
	rsSaveDay(t, db, day)
	rsAdvance(f, rsHold)

	_, err := f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", mine.Holder, mine.RequestID, leaseID)
	require.ErrorIs(t, err, contract4calendarius.ErrSlotReservationExpired)
	assert.NotErrorIs(t, err, contract4calendarius.ErrDayReservationCapacity)
	assert.ErrorContains(t, err, contract4calendarius.ErrDayReservationCapacity.Error())
	assert.Equal(t, rsNoLease, rsLeaseOn(f, rsSpace, "2026-10-22", mine.Holder, mine.RequestID), "the refused lease was removed")
}

// A day record of many small ordinary adjustments reaches the index-entry
// budget long before the byte budget or the hold count: it takes no new
// hold on any happening, while an outstanding live lease still replays, is
// confirmed and released, and an ordinary cancellation still fits (Astra
// M3).
func TestReserveSlot_DayIndexBudget(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	id := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("busy"))
	other := rsCreate(t, f, facade4calendariustest.ConformanceRecurringRequest("busy-other"))
	outstanding := rsReservation(18, 0, 30, "a", "a1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding, rsHold)))

	addOccurrence := rsAddSmallOccurrence
	day, _ := rsDay(t, db)
	perOccurrence := dayIndexEntries(day.Data)
	addOccurrence(day, 0)
	perOccurrence = dayIndexEntries(day.Data) - perOccurrence
	n := 1
	for ; dayIndexEntries(day.Data)+perOccurrence+41 < reservationDayIndexEntriesMax; n++ {
		addOccurrence(day, n)
	}
	rsSaveDay(t, db, day)

	// Just under the budget a new hold is taken.
	held := rsReservation(19, 0, 30, "b", "b1")
	require.NoError(t, rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, other, "0", "2026-10-22", held, rsHold)))
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, other, "0", "2026-10-22", held.Holder, held.RequestID,
		rsLeaseOn(f, rsSpace, "2026-10-22", held.Holder, held.RequestID))))

	// At the budget, a new hold is refused on any happening of the day,
	// though the record is far under the byte budget and holds one hold.
	day, _ = rsDay(t, db)
	for ; dayIndexEntries(day.Data) < reservationDayIndexEntriesMax; n++ {
		addOccurrence(day, n)
	}
	rsSaveDay(t, db, day)
	require.GreaterOrEqual(t, dayIndexEntries(day.Data), reservationDayIndexEntriesMax)
	require.Less(t, dayIndexEntries(day.Data), 40_000)
	require.Less(t, dayRecordSize(day.Data), reservationDayBytesMax)
	require.Len(t, day.Data.Reservations(), 1)
	for _, happeningID := range []string{id, other} {
		_, err := f.ReserveSlot(ctx, rsUser, rsSpace, happeningID, "0", "2026-10-22", rsReservation(20, 0, 30, "c", "c1"), rsHold)
		assert.ErrorIs(t, err, contract4calendarius.ErrDayReservationCapacity)
	}
	result, err := f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding, rsHold)
	require.NoError(t, err)
	assert.Equal(t, calendariusmodels.SlotReservationReplayed, result.Disposition)
	before := dayIndexEntries(day.Data)
	require.NoError(t, rsErr(f.ConfirmSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding.Holder, outstanding.RequestID,
		rsLeaseOn(f, rsSpace, "2026-10-22", outstanding.Holder, outstanding.RequestID))))
	day, _ = rsDay(t, db)
	assert.Less(t, dayIndexEntries(day.Data), before, "a confirmation shrinks the record")
	require.NoError(t, rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", outstanding.Holder, outstanding.RequestID,
		rsLeaseOn(f, rsSpace, "2026-10-22", outstanding.Holder, outstanding.RequestID))))
	require.NoError(t, f.CancelOccurrence(facade.NewContextWithUserID(ctx, rsUser), rsUser, rsSpace, other, "0", "2026-10-22", "closed today", "cancel-1"))
	day, _ = rsDay(t, db)
	assert.Empty(t, day.Data.Reservations())
}

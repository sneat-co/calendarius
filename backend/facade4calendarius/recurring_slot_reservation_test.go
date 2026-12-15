package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rsReservation is a reservation on the Thursday 2026-10-22 occurrence of the
// conformance happening (18:00-19:00 Europe/Dublin, UTC+1 that day).
func rsReservation(hour, minute, minutes int, holder, requestID string) calendariusmodels.SlotReservation {
	dublin, _ := time.LoadLocation("Europe/Dublin")
	return calendariusmodels.SlotReservation{
		StartsAt: time.Date(2026, time.October, 22, hour, minute, 0, 0, dublin),
		Minutes:  minutes, Holder: holder, RequestID: requestID,
	}
}

func rsDay(t *testing.T, db dal.DB) (dbo4calendarius.CalendarDayEntry, bool) {
	t.Helper()
	day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
	err := db.Get(context.Background(), day.Record)
	if dalrecord.IsNotFound(err) {
		return day, false
	}
	require.NoError(t, err)
	return day, true
}

func rsSaveDay(t *testing.T, db dal.DB, day dbo4calendarius.CalendarDayEntry) {
	t.Helper()
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, day.Record)
	}))
}

func TestReserveSlot_StoresApprovedShapeAndReleaseCleansUp(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID

	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "cmSessions/ab12", "r1")))
	day, exists := rsDay(t, db)
	require.True(t, exists)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	raw, err := json.Marshal(adjustment)
	require.NoError(t, err)
	assert.JSONEq(t, `{"reservations":[{"startsAt":"2026-10-22T17:30:00Z","minutes":30,"holder":"cmSessions/ab12","requestID":"r1"}]}`, string(raw))
	assert.Equal(t, []string{id}, day.Data.HappeningIDs)
	assert.False(t, adjustment.IsEmpty())

	// The only reservation of the day: releasing it deletes the day record.
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "cmSessions/ab12", "r1"))
	_, exists = rsDay(t, db)
	assert.False(t, exists)

	// Released under the same request ID, it can be reserved again (the
	// occurrence's RequestIDs history is not used for reservations).
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 30, 30, "cmSessions/ab12", "r1")))
	day, _ = rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations, 1)

	// With a cancellation on the same occurrence the slot adjustment stays.
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel"))
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "cmSessions/ab12", "r1"))
	day, exists = rsDay(t, db)
	require.True(t, exists)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.NotNil(t, adjustment.Cancellation)
	assert.Empty(t, adjustment.Reservations)
	assert.Equal(t, []string{"cancel"}, adjustment.RequestIDs)
}

func TestReleaseSlotReservation_KeepsOtherHappeningsAndRequestIDs(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	held := dbo4calendarius.NewSlotReservation(rsReservation(18, 0, 30, "h", "r1"))
	day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
	day.Data.HappeningIDs = []string{"other", id}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		"other": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"x": {Reservations: []dbo4calendarius.SlotReservation{held}}}},
		id: {Slots: map[string]*dbo4calendarius.SlotAdjustment{
			"0": {Reservations: []dbo4calendarius.SlotReservation{held}},
			"1": {Reservations: []dbo4calendarius.SlotReservation{held}, RequestIDs: []string{"old"}},
		}},
	}
	rsSaveDay(t, db, day)

	// Slot "1" keeps its applied request IDs, so its entry stays.
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "1", "2026-10-22", "h", "r1"))
	day, _ = rsDay(t, db)
	require.NotNil(t, day.Data.HappeningAdjustments[id].Slots["1"])
	assert.Equal(t, []string{"old"}, day.Data.HappeningAdjustments[id].Slots["1"].RequestIDs)

	// A slot that was never adjusted on that day is a no-op.
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "7", "2026-10-22", "h", "r1"))

	// Slot "0" goes; the happening's adjustment stays for slot "1".
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h", "r1"))
	day, _ = rsDay(t, db)
	assert.Nil(t, day.Data.HappeningAdjustments[id].Slots["0"])

	// Without any adjustment left the happening leaves the day; another
	// happening's adjustment keeps the record.
	delete(day.Data.HappeningAdjustments[id].Slots, "1")
	day.Data.HappeningAdjustments[id].Slots["0"] = &dbo4calendarius.SlotAdjustment{Reservations: []dbo4calendarius.SlotReservation{held}}
	rsSaveDay(t, db, day)
	require.NoError(t, f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h", "r1"))
	day, exists := rsDay(t, db)
	require.True(t, exists)
	assert.Equal(t, []string{"other"}, day.Data.HappeningIDs)
	assert.NotContains(t, day.Data.HappeningAdjustments, id)
	assert.Len(t, day.Data.HappeningAdjustments["other"].Slots["x"].Reservations, 1)
}

func TestReserveSlot_InputValidation(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	ok := rsReservation(18, 0, 30, "h", "r1")
	invalid := ok
	invalid.Minutes = 0
	for name, err := range map[string]error{
		"reserve no slot":       f.ReserveSlot(ctx, rsUser, rsSpace, id, "", "2026-10-22", ok),
		"reserve bad date":      f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "", ok),
		"reserve bad interval":  f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", invalid),
		"release no slot":       f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "", "2026-10-22", "h", "r1"),
		"release spaced holder": f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h ", "r1"),
	} {
		assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest, name)
	}
}

// failDelete extends recurringFailTx for the release paths.
type recurringFailDeleteTx struct {
	recurringFailTx
}

func (recurringFailDeleteTx) Delete(context.Context, *dalrecord.Key) error {
	return errors.New("simulated delete error")
}

func TestReleaseSlotReservation_TransactionErrors(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	wrap := func(wrapper func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction) *RecurringScheduleFacade {
		return NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: wrapper})
	}
	release := func(f *RecurringScheduleFacade) error {
		return f.ReleaseSlotReservation(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "h", "r1")
	}

	byDays := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failGetCollection: dbo4calendarius.DaysCollection}
	})
	assert.ErrorContains(t, release(byDays), "simulated get error")

	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
	byDelete := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailDeleteTx{recurringFailTx{ReadwriteTransaction: inner}}
	})
	assert.ErrorContains(t, release(byDelete), "simulated delete error")

	// Another happening's adjustment keeps the day: saving it can fail, and a
	// corrupt other adjustment blocks the write.
	day, _ := rsDay(t, db)
	day.Data.HappeningIDs = append(day.Data.HappeningIDs, "other")
	day.Data.HappeningAdjustments["other"] = &dbo4calendarius.HappeningAdjustment{Slots: map[string]*dbo4calendarius.SlotAdjustment{"x": {Cancellation: &dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: "u"}}}}}
	rsSaveDay(t, db, day)
	bySet := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: inner, failSet: true}
	})
	assert.ErrorContains(t, release(bySet), "simulated set error")
	corrupt := wrap(func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return reservationCorruptDayTx{inner}
	})
	assert.ErrorContains(t, release(corrupt), "not valid")
}

// reservationCorruptDayTx makes another happening's adjustment invalid after
// the day record is read (a stored record cannot be invalid).
type reservationCorruptDayTx struct {
	dal.ReadwriteTransaction
}

func (tx reservationCorruptDayTx) Get(ctx context.Context, r dalrecord.Record) error {
	err := tx.ReadwriteTransaction.Get(ctx, r)
	if day, ok := r.Data().(*dbo4calendarius.CalendarDayDbo); ok && err == nil {
		day.HappeningAdjustments["other"].Slots["x"].Cancellation = &dbo4calendarius.Cancellation{}
	}
	return err
}

func TestReserveSlot_ConcurrentReservationsSerialise(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID

	const buyers = 8
	errs := make([]error, buyers)
	var wg sync.WaitGroup
	for i := range buyers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Every buyer wants an interval overlapping every other one.
			errs[i] = f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22",
				rsReservation(18, i, 30, fmt.Sprintf("buyer/%d", i), "r"))
		}()
	}
	wg.Wait()
	succeeded := 0
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, contract4calendarius.ErrSlotTaken), sneatcoretesting.IsTransactionConflict(err):
		default:
			t.Errorf("buyer %d: unexpected error %v", i, err)
		}
	}
	assert.Equal(t, 1, succeeded, "exactly one of the overlapping reservations commits: %v", errs)
	day, _ := rsDay(t, db)
	assert.Len(t, day.Data.HappeningAdjustments[id].Slots["0"].Reservations, 1)
}

func TestLegacyWritersKeepReservations(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	reserve := func() {
		t.Helper()
		require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
	}
	happeningRequest := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: rsSpace}, HappeningID: id}
	inTx := func(work func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error) error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
			if err := tx.Get(ctx, day.Record); err != nil {
				return err
			}
			return work(ctx, tx, day)
		})
	}
	reserve()

	// A legacy single-date cancel of a reservations-only slot adjustment
	// stores the same-slot copy the legacy expander needs.
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, id)
	require.NoError(t, db.Get(ctx, happening.Record))
	params := &dal4calendarius.HappeningWorkerParams{Happening: happening}
	cancellation := dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: rsUser}}
	cancelRequest := dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
	require.NoError(t, inTx(func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
		return addCancellationToCalendarDayAdjustments(ctx, tx, cancelRequest, params, cancellation, day)
	}))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	require.NotNil(t, adjustment.Adjustment)
	assert.Equal(t, "2026-10-22", adjustment.Adjustment.Start.Date)
	assert.NotNil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)

	// Cancelling the slot adjustment drops the change, keeps the reservation.
	adjustRequest := dto4calendarius.HappeningDateSlotIDRequest{HappeningRequest: happeningRequest, Date: "2026-10-22", SlotID: "0"}
	assert.ErrorContains(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return cancelAdjustment(ctx, recurringFailTx{ReadwriteTransaction: tx, failSet: true}, nil, adjustRequest)
	}), "simulated set error")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return cancelAdjustment(ctx, tx, nil, adjustRequest)
	}))
	day, _ = rsDay(t, db)
	adjustment = day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Adjustment)
	assert.Nil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)

	// A legacy cancel naming a slot the happening does not have is refused.
	day.Data.HappeningAdjustments[id].Slots["9"] = &dbo4calendarius.SlotAdjustment{Reservations: adjustment.Reservations}
	rsSaveDay(t, db, day)
	cancelRequest.SlotID = "9"
	assert.ErrorContains(t, inTx(func(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
		return addCancellationToCalendarDayAdjustments(ctx, tx, cancelRequest, params, cancellation, day)
	}), "slot not found")
}

func TestRemoveCancellationFromCalendarDay_SavesWhatRemains(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	id := created.HappeningID
	revoke := func(wrap func(dal.ReadwriteTransaction) dal.ReadwriteTransaction) error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
			if err := tx.Get(ctx, day.Record); err != nil {
				return err
			}
			return removeCancellationFromCalendarDay(ctx, wrap(tx), id, "0", day)
		})
	}
	same := func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction { return tx }

	// A cancelled occurrence holding a reservation: the cancellation goes,
	// the reservation stays and the day is saved.
	require.NoError(t, f.ReserveSlot(ctx, rsUser, rsSpace, id, "0", "2026-10-22", rsReservation(18, 0, 30, "h", "r1")))
	require.NoError(t, f.CancelOccurrence(ctx, rsUser, rsSpace, id, "0", "2026-10-22", "away", "cancel"))
	assert.ErrorContains(t, revoke(func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return recurringFailTx{ReadwriteTransaction: tx, failSet: true}
	}), "simulated set error")
	require.NoError(t, revoke(same))
	day, _ := rsDay(t, db)
	adjustment := day.Data.HappeningAdjustments[id].Slots["0"]
	assert.Nil(t, adjustment.Cancellation)
	assert.Len(t, adjustment.Reservations, 1)

	// A cancellation-only adjustment next to another happening's: the
	// happening leaves the day, the other adjustment is kept.
	cancellation := dbo4calendarius.Cancellation{At: time.Unix(1, 0).UTC(), By: dbmodels.ByUser{UID: rsUser}}
	day.Data.HappeningIDs = []string{id, "other"}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		id:      {Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Cancellation: &cancellation}}},
		"other": {Slots: map[string]*dbo4calendarius.SlotAdjustment{"x": {Cancellation: &cancellation}}},
	}
	rsSaveDay(t, db, day)
	require.NoError(t, revoke(same))
	day, _ = rsDay(t, db)
	assert.Equal(t, []string{"other"}, day.Data.HappeningIDs)
	assert.NotContains(t, day.Data.HappeningAdjustments, id)
}

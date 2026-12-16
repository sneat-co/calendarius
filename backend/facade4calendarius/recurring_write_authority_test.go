// Copyright 2026 Sneat Co.
package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestRecurringWriteAuthorityConstructor(t *testing.T) {
	_, db := newRecurringScheduleTestFacade(t)
	_, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, nil)
	require.ErrorIs(t, err, ErrRecurringWriteUnauthorized)
	_, err = NewRecurringScheduleFacadeWithWriteAuthorization(nil, func(context.Context, dal.ReadwriteTransaction, RecurringWriteRequest) error { return nil })
	require.ErrorIs(t, err, ErrRecurringWriteUnauthorized)
}
func TestRecurringWriteAuthorityAllOperationsAndReplays(t *testing.T) {
	for _, action := range []string{RecurringWriteCreate, RecurringWriteCancelOccurrence, RecurringWriteRescheduleOccurrence, RecurringWriteSetParticipants, RecurringWriteCancel, RecurringWriteSetExtension, RecurringWriteReserveSlot, RecurringWriteConfirmReservation, RecurringWriteReleaseReservation} {
		t.Run(action, func(t *testing.T) {
			_, db := newRecurringScheduleTestFacade(t)
			setCalendarTestGate(t, db, "example.product")
			ctx := facade.NewContextWithUserID(context.Background(), rsUser)
			denied := false
			calls := 0
			revoked := errors.New("current owning authority revoked")
			// Explicit read-authority DOUBLE; the real Calendar service performs all
			// writes. Actual Core native principal qualification belongs to host SDK.
			f, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, func(c context.Context, tx dal.ReadwriteTransaction, r RecurringWriteRequest) error {
				calls++
				require.Equal(t, rsSpace, r.SpaceID)
				require.Equal(t, rsUser, r.ActorUID)
				require.NotEmpty(t, r.HappeningID)
				space := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID(r.SpaceID))
				require.NoError(t, tx.Get(c, space.Record))
				if denied {
					require.Equal(t, action, r.Action)
					return revoked
				}
				return nil
			})
			require.NoError(t, err)
			request := facade4calendariustest.ConformanceRecurringRequest("guarded-create")
			created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, request)
			require.NoError(t, err)
			op := func() error {
				switch action {
				case RecurringWriteCreate:
					_, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, request)
					return err
				case RecurringWriteCancelOccurrence:
					return f.CancelOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", "reason", "guarded-op")
				case RecurringWriteRescheduleOccurrence:
					return f.RescheduleOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC), "guarded-op")
				case RecurringWriteSetParticipants:
					return f.SetParticipants(ctx, rsUser, rsSpace, created.HappeningID, []string{rsUser}, "guarded-op")
				case RecurringWriteCancel:
					return f.CancelHappening(ctx, rsUser, rsSpace, created.HappeningID, "reason", "guarded-op")
				case RecurringWriteReserveSlot:
					return rsErr(f.ReserveSlot(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", rsReservation(18, 0, 30, "guarded", "guarded-op"), rsHold))
				case RecurringWriteConfirmReservation:
					return rsErr(f.ConfirmSlotReservation(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", rsHolder("guarded"), "guarded-op", rsLeaseOn(f, rsSpace, "2026-10-22", rsHolder("guarded"), "guarded-op")))
				case RecurringWriteReleaseReservation:
					return rsReleaseErr(f.ReleaseSlotReservation(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", rsHolder("guarded"), "guarded-op", rsLeaseOn(f, rsSpace, "2026-10-22", rsHolder("guarded"), "guarded-op")))
				default:
					return f.SetExtensionData(ctx, rsSpace, created.HappeningID, "test", json.RawMessage(`{"v":1}`))
				}
			}
			holdAction := action == RecurringWriteReleaseReservation || action == RecurringWriteConfirmReservation
			if holdAction {
				// A real lease, so the denied write has something to change.
				result, err := f.ReserveSlot(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", rsReservation(18, 0, 30, "guarded", "guarded-op"), rsHold)
				require.NoError(t, err)
				require.Equal(t, calendariusmodels.SlotReservationAcquired, result.Disposition)
			} else {
				require.NoError(t, op())
			}
			// snapshot is the Happening, the occurrence's day record (its
			// reservations and request ID history) and the listed holds.
			snapshot := func() string {
				row := dbo4calendarius.NewHappeningEntry(coretypes.SpaceID(rsSpace), created.HappeningID)
				require.NoError(t, db.Get(ctx, row.Record))
				day, _ := rsDay(t, db)
				b, err := json.Marshal([]any{row.Data, day.Data, rsListed(t, f, created.HappeningID)})
				require.NoError(t, err)
				return string(b)
			}
			before := snapshot()
			denied = true
			beforeCalls := calls
			require.ErrorIs(t, op(), revoked)
			require.Equal(t, beforeCalls+1, calls)
			require.Equal(t, before, snapshot())
			if action == RecurringWriteReleaseReservation {
				require.Len(t, rsListed(t, f, created.HappeningID), 1, "the denied release kept the hold")
				denied = false
				require.NoError(t, op())
				require.Empty(t, rsListed(t, f, created.HappeningID), "an allowed release removes it")
			}
			if action == RecurringWriteConfirmReservation {
				listed := rsListed(t, f, created.HappeningID)
				require.Len(t, listed, 1)
				require.False(t, listed[0].Reservation.Confirmed(), "the denied confirmation kept the lease")
				denied = false
				require.NoError(t, op())
				require.True(t, rsListed(t, f, created.HappeningID)[0].Reservation.Confirmed(), "an allowed confirmation makes it permanent")
			}
		})
	}
}
func TestRecurringWriteAuthorityMissingActorAndClosedError(t *testing.T) {
	_, db := newRecurringScheduleTestFacade(t)
	ctx := facade.NewContextWithUserID(context.Background(), rsUser)
	denied := false
	f, err := NewRecurringScheduleFacadeWithWriteAuthorization(db, func(context.Context, dal.ReadwriteTransaction, RecurringWriteRequest) error {
		if denied {
			return contract.ErrRecurringHappeningClosed
		}
		return nil
	})
	require.NoError(t, err)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("actor"))
	require.NoError(t, err)
	require.ErrorIs(t, f.SetExtensionData(context.Background(), rsSpace, created.HappeningID, "test", json.RawMessage(`{}`)), ErrRecurringWriteUnauthorized)
	denied = true
	require.ErrorIs(t, f.CancelHappening(ctx, rsUser, rsSpace, created.HappeningID, "reason", "cancel"), contract.ErrRecurringHappeningClosed)
}

type recurringAuthRetryDB struct {
	dal.DB
	afterFirst func()
	attempts   int
}

func (db *recurringAuthRetryDB) RunReadwriteTransaction(ctx context.Context, w dal.RWTxWorker, opts ...dal.TransactionOption) error {
	abort := errors.New("controlled first-attempt abort")
	err := db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		db.attempts++
		if err := w(ctx, tx); err != nil {
			return err
		}
		return abort
	}, opts...)
	if !errors.Is(err, abort) {
		return err
	}
	db.afterFirst()
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { db.attempts++; return w(ctx, tx) }, opts...)
}
func TestRecurringWriteAuthorityRetryRollsBack(t *testing.T) {
	_, db := newRecurringScheduleTestFacade(t)
	active := true
	calls := 0
	revoked := errors.New("authority changed between attempts")
	wrapped := &recurringAuthRetryDB{DB: db, afterFirst: func() { active = false }}
	f, err := NewRecurringScheduleFacadeWithWriteAuthorization(wrapped, func(context.Context, dal.ReadwriteTransaction, RecurringWriteRequest) error {
		calls++
		if !active {
			return revoked
		}
		return nil
	})
	require.NoError(t, err)
	request := facade4calendariustest.ConformanceRecurringRequest("retry-guard")
	_, err = f.CreateRecurringHappening(context.Background(), rsUser, rsSpace, request)
	require.ErrorIs(t, err, revoked)
	require.Equal(t, 2, calls)
	require.Equal(t, 2, wrapped.attempts)
	var row dbo4calendarius.HappeningDbo
	err = db.Get(context.Background(), record.NewRecordWithData(recurringHappeningKey(rsSpace, recurringScheduleHappeningID(rsSpace, request.RequestID)), &row))
	require.True(t, record.IsNotFound(err))
}

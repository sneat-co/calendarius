// Copyright 2026 Sneat Co.
package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// RecurringWriteRequest describes the actual owning operation. Values are
// derived by Calendarius, never accepted as a caller's authority assertion.
// SetExtensionData has no request ID in its existing public contract.
//
// Occurrence operations also carry SlotID and LocalDate. Reservation
// operations carry Holder; ReserveSlot also carries the complete validated
// Reservation (StartsAt normalized to UTC, Minutes, Resource, Holder,
// RequestID; ExpiresAt is zero, the lease is set inside the write), so an
// authorizer can check the exact interval and contact it approved. Confirm
// and release have no Reservation: they are identified by holder and request
// ID.
type RecurringWriteRequest struct {
	SpaceID, ActorUID, HappeningID, RequestID, Action string
	SlotID, LocalDate                                 string
	Holder                                            coretypes.ItemRef
	Reservation                                       *calendariusmodels.SlotReservation
	// LeaseID is the lease a confirm or release quotes.
	LeaseID string
}

const (
	RecurringWriteCreate               = "create"
	RecurringWriteCancelOccurrence     = "cancel_occurrence"
	RecurringWriteRescheduleOccurrence = "reschedule_occurrence"
	RecurringWriteSetParticipants      = "set_participants"
	RecurringWriteCancel               = "cancel"
	RecurringWriteSetExtension         = "set_extension"
	RecurringWriteReserveSlot          = "reserve_slot"
	RecurringWriteConfirmReservation   = "confirm_slot_reservation"
	RecurringWriteReleaseReservation   = "release_slot_reservation"
)

// RecurringWriteAuthorizer is a trusted composition port. The owning service
// supplies its EXACT write transaction, before replay or any effects on every
// attempt. Implementations may read current owning proof in that transaction;
// they must not write, open another transaction or treat request data as proof.
// This capability belongs to composition, never delivery DTOs.
type RecurringWriteAuthorizer func(context.Context, dal.ReadwriteTransaction, RecurringWriteRequest) error

var ErrRecurringWriteUnauthorized = errors.New("recurring write authority unavailable")

type recurringWriteAuthorizationError struct{ cause error }

func (e *recurringWriteAuthorizationError) Error() string {
	return fmt.Sprintf("recurring write authorization: %v", e.cause)
}
func (e *recurringWriteAuthorizationError) Unwrap() error { return e.cause }

// NewRecurringScheduleFacadeWithWriteAuthorization creates a guarded owning
// facade. The default facade retains legacy behavior in ungated homes.
func NewRecurringScheduleFacadeWithWriteAuthorization(db dal.DB, authorize RecurringWriteAuthorizer) (*RecurringScheduleFacade, error) {
	if db == nil || authorize == nil {
		return nil, ErrRecurringWriteUnauthorized
	}
	f := NewRecurringScheduleFacade(db)
	f.writeAuthorize = authorize
	return f, nil
}
func (f *RecurringFacade) authorizeRecurringWrite(ctx context.Context, tx dal.ReadwriteTransaction, r RecurringWriteRequest) error {
	if f.writeAuthorize == nil {
		return dal4calendarius.AuthorizeOrdinaryCalendarWrite(ctx, tx, coretypes.SpaceID(r.SpaceID))
	}
	if tx == nil || r.ActorUID == "" {
		return &recurringWriteAuthorizationError{ErrRecurringWriteUnauthorized}
	}
	if r.Reservation != nil {
		// A fresh copy on every attempt: what the authorizer does to it on one
		// attempt is never seen by the next, nor stored.
		reservation := *r.Reservation
		r.Reservation = &reservation
	}
	if err := f.writeAuthorize(ctx, tx, r); err != nil {
		if isFinalConfirmRefusal(err) {
			// A denial, not a committed refusal: the lease stays stored, so
			// the consumer must not read it as final (contract: only a
			// committed confirm refusal wraps either sentinel). It keeps the
			// unauthorized class (facade.ErrUnauthorized, which the facade
			// maps to ErrEventHappeningUnauthorized) and the message.
			err = fmt.Errorf("%w: %w: %v", ErrRecurringWriteUnauthorized, facade.ErrUnauthorized, err)
		}
		return &recurringWriteAuthorizationError{err}
	}
	return nil
}

// withoutFinalRefusal returns err, or, when err wraps either final confirm
// sentinel (isFinalConfirmRefusal) though it is not a committed refusal, an
// error with op and err's message that wraps nothing: no reservation method
// returns those sentinels for a failure, whose outcome is unknown.
func withoutFinalRefusal(op string, err error) error {
	if isFinalConfirmRefusal(err) {
		return fmt.Errorf("%s: %v", op, err)
	}
	return err
}

// isFinalConfirmRefusal reports whether err wraps
// ErrSlotReservationExpired or ErrSlotReservationVoided, which only
// ConfirmSlotReservation's committed refusal may return.
func isFinalConfirmRefusal(err error) bool {
	return errors.Is(err, contract4calendarius.ErrSlotReservationExpired) || errors.Is(err, contract4calendarius.ErrSlotReservationVoided)
}
func recurringContextActor(ctx context.Context) string {
	// The generic Core getter panics when no user is bound. Only accept an
	// actual typed caller context here; unsupported contexts fail closed.
	caller, ok := ctx.(facade.ContextWithUser)
	if !ok || caller.User() == nil {
		return ""
	}
	return caller.User().GetUserID()
}

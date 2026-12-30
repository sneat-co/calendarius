package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// The show entry port lets another extension (QnAStage) keep a show's
// calendar entry, happenings/{showID}, in step with the show INSIDE its own
// transaction: the caller does its reads, calls one operation (which reads,
// then writes the entry), then does its own writes. One operation per
// transaction: each reads the entry, so a second would read after a write.
//
// QnAStage declares its own port interface; the host wiring adapts it to
// ShowEntries, as for its other calendar ports, so no contracts change is
// needed.

var (
	// ErrShowEntryNotFound: the entry does not exist; nothing was written.
	ErrShowEntryNotFound = errors.New("show calendar entry not found")
	// ErrShowEntryAlreadyExists: create found an entry with the show's ID;
	// nothing was written.
	ErrShowEntryAlreadyExists = errors.New("show calendar entry already exists")
	// ErrNotAShowEntry: an entry with this ID exists but does not carry this
	// extension's show marker, so the port refuses to touch it.
	ErrNotAShowEntry = errors.New("calendar entry is not a show entry of this extension")
	// ErrShowExtensionNotRegistered: create refused because the port's
	// extension is not registered as a managing extension; nothing was written.
	ErrShowExtensionNotRegistered = errors.New("show entries can be created only while their extension is registered as managing")
)

// ShowEntryRef names a show's entry: happenings/{ShowID} in the Space.
type ShowEntryRef struct {
	SpaceID coretypes.SpaceID
	ShowID  string
}

// ShowEntrySchedule is the entry's one "once" slot, with the event-kind rules:
// date, time, time zone and UTC offset together, and a length in minutes.
type ShowEntrySchedule struct {
	Date            string // YYYY-MM-DD
	Time            string // HH:MM
	TimeZone        string // IANA, e.g. Europe/Dublin
	UTCOffset       string // e.g. +00:00
	DurationMinutes int
}

// ShowEntryPort is the in-transaction port for a product's show entry.
// Person operations check the actor's Space membership as every calendar
// route does; CancelShowEntryBySystem has no person.
type ShowEntryPort interface {
	CreateShowEntry(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, title string, schedule ShowEntrySchedule) error
	UpdateShowEntrySchedule(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, schedule ShowEntrySchedule) error
	UpdateShowEntryTitle(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, title string) error
	DeleteShowEntry(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef) error
	CancelShowEntry(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, reason string) error
	CancelShowEntryBySystem(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, reason string) error
}

var _ ShowEntryPort = (*ShowEntries)(nil)

// ShowEntries implements ShowEntryPort for one managing extension.
type ShowEntries struct {
	ext       dal4calendarius.ManagingExtension
	authorize ShowWriteAuthorizer
}

// ShowWriteAuthorizer is a trusted composition port supplied by whoever
// constructs ShowEntries (the product adapter). It runs in the caller's exact
// transaction, before replay or effects on every attempt, and only when the
// show's home is product-gated; it may read the product's current authority
// but must not write. Returning nil allows the write. Calendarius holds no
// product knowledge: without a callback, show writes in gated homes are refused.
type ShowWriteAuthorizer func(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef) error

// WithWriteAuthorization returns the port with the explicit gated-home write
// authority installed. A nil callback leaves gated homes refused.
func (v *ShowEntries) WithWriteAuthorization(authorize ShowWriteAuthorizer) *ShowEntries {
	copied := *v
	copied.authorize = authorize
	return &copied
}

// NewShowEntries returns the port for ext. The host also registers ext with
// dal4calendarius.RegisterManagingExtension so the calendar's own routes
// refuse its entries.
func NewShowEntries(ext dal4calendarius.ManagingExtension) *ShowEntries {
	if ext.ID == "" || ext.Title == "" {
		panic("show entries require a managing extension ID and title")
	}
	return &ShowEntries{ext: ext}
}

func (v *ShowEntries) CreateShowEntry(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, title string, schedule ShowEntrySchedule) error {
	// A marked entry may come into existence only with the guard already on,
	// so the calendar's own routes never get a moment to add prices,
	// agreements or enrolment to it.
	if !dal4calendarius.IsRegisteredManagingExtension(v.ext.ID) {
		return ErrShowExtensionNotRegistered
	}
	if err := schedule.validate(); err != nil {
		return err
	}
	return v.run(ctx, tx, actorUserID, ref, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		if params.Happening.Record.Exists() {
			return ErrShowEntryAlreadyExists
		}
		entry := new(dbo4calendarius.HappeningDbo)
		_ = entry.ApplyEventHappeningPlan(calendariusmodels.EventHappeningTypeSingle, nil, schedule.eventSpec(title))
		entry.Ext = map[coretypes.ExtID]any{v.ext.ID: map[string]any{"kind": dal4calendarius.ManagedShowKind}}
		initNewHappening(entry, params.CalendariusSpaceWorkerParams)
		return insertHappeningTx(ctx, tx, ref.ShowID, params.Happening.Key, entry, params.CalendariusSpaceWorkerParams)
	})
}

func (v *ShowEntries) UpdateShowEntrySchedule(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, schedule ShowEntrySchedule) error {
	if err := schedule.validate(); err != nil {
		return err
	}
	request := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: showEntryRequest(ref),
		Slot:             dto4calendarius.HappeningSlotWithID{ID: dbo4calendarius.EventHappeningSingleSlotID, HappeningSlot: *schedule.onceSlot()},
	}
	return v.run(ctx, tx, actorUserID, ref, v.onShowEntry(func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		return updateHappeningSlotTxWorker(ctx, tx, params, UpdateSlot, request)
	}))
}

func (v *ShowEntries) UpdateShowEntryTitle(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, title string) error {
	request := dto4calendarius.UpdateHappeningRequest{HappeningRequest: showEntryRequest(ref), Title: &title}
	return v.run(ctx, tx, actorUserID, ref, v.onShowEntry(func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		return updateHappeningTextsTxWorker(ctx, tx, params, request)
	}))
}

func (v *ShowEntries) DeleteShowEntry(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef) error {
	return v.run(ctx, tx, actorUserID, ref, v.onShowEntry(func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		return deleteHappeningTx(ctx, tx, params, showEntryRequest(ref))
	}))
}

// CancelShowEntry cancels the entry on behalf of a person, as the calendar's
// cancel does. An entry already cancelled is left as it is.
func (v *ShowEntries) CancelShowEntry(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, reason string) error {
	request := dto4calendarius.CancelHappeningRequest{HappeningRequest: showEntryRequest(ref), Reason: reason}
	if err := request.Validate(); err != nil {
		return err
	}
	return v.run(ctx, tx, actorUserID, ref, v.onShowEntry(func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		return cancelSingleHappening(ctx, params, request)
	}))
}

// CancelShowEntryBySystem cancels the entry on behalf of the managing
// extension itself, without a membership check. It updates the calendar day
// and stores canceled.by = {uid: <extension ID>, title: <its title>}.
// It still bumps the event version. No HTTP route reaches it.
func (v *ShowEntries) CancelShowEntryBySystem(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, reason string) error {
	if tx == nil {
		return errors.New("transaction is required")
	}
	if err := showEntryRequest(ref).Validate(); err != nil {
		return err
	}
	cancellation := CreateSystemCancellation(v.ext, reason)
	if err := cancellation.Validate(); err != nil {
		return err
	}
	params := &dal4calendarius.HappeningWorkerParams{Happening: dbo4calendarius.NewHappeningEntry(ref.SpaceID, ref.ShowID)}
	if err := tx.Get(ctx, params.Happening.Record); err != nil && !dalrecord.IsNotFound(err) {
		return fmt.Errorf("failed to get show entry: %w", err)
	}
	if err := v.checkShowEntry(params); err != nil {
		return err
	}
	beforeCalendar := dbo4calendarius.ProjectSingleCalendar(ref.SpaceID, params.Happening.Data)
	if err := cancelSingleHappeningWith(ctx, params, func() dbo4calendarius.Cancellation { return cancellation }); err != nil {
		return err
	}
	if err := dal4calendarius.WriteSingleCalendarChange(ctx, tx, nil, ref.SpaceID, ref.ShowID,
		beforeCalendar, dbo4calendarius.ProjectSingleCalendar(ref.SpaceID, params.Happening.Data)); err != nil {
		return err
	}
	return dal4calendarius.SaveHappeningUpdates(ctx, tx, params)
}

// run executes worker in the caller's transaction as actorUserID, past the
// managed-entry guard that refuses the calendar's own routes.
func (v *ShowEntries) run(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, ref ShowEntryRef, worker dal4calendarius.HappeningWorker) error {
	if tx == nil || actorUserID == "" {
		return errors.New("transaction and actorUserID are required")
	}
	userCtx := facade.NewContextWithUser(ctx, facade.NewUserContext(actorUserID))
	if v.authorize == nil {
		return dal4calendarius.RunHappeningSpaceWorkerTx(userCtx, tx, showEntryRequest(ref), worker, dal4calendarius.AllowManagedEntry)
	}
	authorize := func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		// Ungated homes behave as before; only a gated home asks the product.
		err := dal4calendarius.AuthorizeOrdinaryCalendarWrite(ctx, tx, ref.SpaceID)
		if !errors.Is(err, facade.ErrUnauthorized) {
			return err
		}
		return v.authorize(ctx, tx, actorUserID, ref)
	}
	return dal4calendarius.RunHappeningSpaceWorkerTxWithWriteAuthorization(userCtx, tx, showEntryRequest(ref), authorize, worker, dal4calendarius.AllowManagedEntry)
}

// onShowEntry runs worker only on an existing entry that carries this
// extension's show marker.
func (v *ShowEntries) onShowEntry(worker dal4calendarius.HappeningWorker) dal4calendarius.HappeningWorker {
	return func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		if err := v.checkShowEntry(params); err != nil {
			return err
		}
		return worker(ctx, tx, params)
	}
}

func (v *ShowEntries) checkShowEntry(params *dal4calendarius.HappeningWorkerParams) error {
	if !params.Happening.Record.Exists() {
		return ErrShowEntryNotFound
	}
	if !dal4calendarius.HasShowMarker(params.Happening.Data, v.ext.ID) {
		return ErrNotAShowEntry
	}
	return nil
}

func showEntryRequest(ref ShowEntryRef) dto4calendarius.HappeningRequest {
	return dto4calendarius.HappeningRequest{
		SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: ref.SpaceID},
		HappeningID:   ref.ShowID,
		HappeningType: dbo4calendarius.HappeningTypeSingle,
	}
}

func (v ShowEntrySchedule) eventSpec(title string) calendariusmodels.EventHappeningSpec {
	return calendariusmodels.EventHappeningSpec{
		Title:           title,
		Date:            v.Date,
		Time:            v.Time,
		TimeZone:        v.TimeZone,
		UTCOffset:       v.UTCOffset,
		DurationMinutes: v.DurationMinutes,
	}
}

// validate requires a complete start; the event-kind rules for the values
// themselves run on the entry before it is written.
func (v ShowEntrySchedule) validate() error {
	if !v.eventSpec("").IsScheduled() {
		return fmt.Errorf("%w: a show entry needs a date, time, time zone and UTC offset", facade.ErrBadRequest)
	}
	return nil
}

// onceSlot is the event "once" slot for the schedule, built by the same step
// the Event facade uses.
func (v ShowEntrySchedule) onceSlot() *dbo4calendarius.HappeningSlot {
	var entry dbo4calendarius.HappeningDbo
	_ = entry.ApplyEventHappeningPlan(calendariusmodels.EventHappeningTypeSingle, nil, v.eventSpec(""))
	return entry.Slots[dbo4calendarius.EventHappeningSingleSlotID]
}

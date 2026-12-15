package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	dal4spaceus "github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/strongoapp/with"
	"github.com/strongo/validation"
)

// RecurringScheduleFacade implements the recurring-schedule contract
// (weekly schedules and availability windows with per-occurrence cancel and
// reschedule) over the canonical Calendarius Happening and day records.
type RecurringScheduleFacade struct {
	*RecurringFacade
}

var _ contract4calendarius.RecurringScheduleFacade = (*RecurringScheduleFacade)(nil)

// NewRecurringScheduleFacade constructs the recurring-schedule contract facade.
func NewRecurringScheduleFacade(db dal.DB) *RecurringScheduleFacade {
	return &RecurringScheduleFacade{RecurringFacade: NewRecurringFacade(db)}
}

// userContext is the acting user's context. A blank userID is refused as
// unauthorized: facade.NewContextWithUserID panics on one.
func (f *RecurringScheduleFacade) userContext(ctx context.Context, userID string) (facade.ContextWithUser, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: blank user ID", contract4calendarius.ErrEventHappeningUnauthorized)
	}
	return facade.NewContextWithUserID(facade.WithSneatDB(ctx, f.db), userID), nil
}

// recurringScheduleHappeningID derives the Happening ID from the idempotency
// scope so a retried create targets the same record.
func recurringScheduleHappeningID(spaceID, requestID string) string {
	sum := sha256.Sum256([]byte("recurring-schedule\x00" + spaceID + "\x00" + requestID))
	return "rs" + hex.EncodeToString(sum[:])[:20]
}

// addClockMinutes adds minutes to a validated HH:MM wall-clock time, wrapping
// past midnight.
func addClockMinutes(clock string, minutes int) string {
	parsed, _ := time.Parse("15:04", clock)
	return parsed.Add(time.Duration(minutes) * time.Minute).Format("15:04")
}

func recurringScheduleDbo(userID string, request calendariusmodels.CreateRecurringHappeningRequest) *dbo4calendarius.HappeningDbo {
	dbo := &dbo4calendarius.HappeningDbo{
		CreatedFields:            with.CreatedFields{CreatedByField: with.CreatedByField{CreatedBy: userID}},
		ParticipantIDs:           append([]string(nil), request.Participants...),
		CreateRequestFingerprint: request.Fingerprint(),
	}
	dbo.Type = dbo4calendarius.HappeningTypeRecurring
	dbo.Kind = request.Kind
	dbo.Title = request.Title
	dbo.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	dbo.Slots = make(map[string]*dbo4calendarius.HappeningSlot, len(request.Slots))
	for i, slot := range request.Slots {
		weekdays := make([]dbo4calendarius.WeekdayCode, len(slot.Weekdays))
		for j, weekday := range slot.Weekdays {
			weekdays[j] = string(weekday)
		}
		dbo.Slots[request.SlotID(i)] = &dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start:             dbo4calendarius.DateTime{Date: request.StartDate, Time: slot.Start},
					End:               dbo4calendarius.DateTime{Time: addClockMinutes(slot.Start, slot.DurationMinutes)},
					DurationInMinutes: slot.DurationMinutes,
					TimeZone:          request.TimeZone,
				},
				Repeats:  dbo4calendarius.RepeatPeriodWeekly,
				Weekdays: weekdays,
			},
		}
	}
	if len(request.Extensions) > 0 {
		dbo.Ext = make(map[coretypes.ExtID]any, len(request.Extensions))
		for extensionID, data := range request.Extensions {
			var decoded any
			_ = json.Unmarshal(data, &decoded) // validated as a JSON object
			dbo.Ext[coretypes.ExtID(extensionID)] = decoded
		}
	}
	return dbo
}

// validateRecurringSpaceID refuses, with ErrInvalidRecurringRequest, a space
// ID that the workers' key constructors would panic on.
func validateRecurringSpaceID(spaceID string) error {
	return calendariusmodels.ValidateRecurringSpaceID(spaceID)
}

// CreateRecurringHappening implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) CreateRecurringHappening(
	ctx context.Context,
	userID, spaceID string,
	request calendariusmodels.CreateRecurringHappeningRequest,
) (result calendariusmodels.RecurringHappeningMutation, err error) {
	userCtx, err := f.userContext(ctx, userID)
	if err != nil {
		return result, err
	}
	if err = validateRecurringSpaceID(spaceID); err != nil {
		return result, err
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	if err = dal4calendarius.RefuseManagedExtKeys(request.Extensions); err != nil {
		return result, err
	}
	happeningID := recurringScheduleHappeningID(spaceID, request.RequestID)
	result = calendariusmodels.RecurringHappeningMutation{HappeningID: happeningID, Disposition: calendariusmodels.RecurringHappeningCreated}
	for i := range request.Slots {
		result.SlotIDs = append(result.SlotIDs, request.SlotID(i))
	}
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(
		userCtx, space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
			if err := f.authorizeRecurringWrite(txCtx, tx, RecurringWriteRequest{SpaceID: spaceID, ActorUID: userID, HappeningID: happeningID, RequestID: request.RequestID, Action: RecurringWriteCreate}); err != nil {
				return err
			}
			existing := dbo4calendarius.NewHappeningEntry(space, happeningID)
			if getErr := tx.Get(txCtx, existing.Record); getErr == nil {
				if existing.Data.CreateRequestFingerprint != request.Fingerprint() {
					return contract4calendarius.ErrRequestIDConflict
				}
				result.Disposition = calendariusmodels.RecurringHappeningReused
				return nil
			} else if !dalrecord.IsNotFound(getErr) {
				return fmt.Errorf("load recurring happening: %w", getErr)
			}
			dbo := recurringScheduleDbo(userID, request)
			dbo.CreatedAt = params.Started.UTC()
			dbo.UserIDs = params.Space.Data.UserIDs
			dbo.Status = dbo4calendarius.HappeningStatusActive
			return insertHappeningTx(txCtx, tx, happeningID, existing.Key, dbo, params)
		},
	)
	if err != nil {
		return calendariusmodels.RecurringHappeningMutation{}, mapEventFacadeError(err)
	}
	return result, nil
}

// happeningMutation is the shared shape of the whole-Happening workers.
type happeningMutation = func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error

// recurringHappeningWorker loads the happening (authorizing userID), checks it
// is an active recurring happening, then runs mutate.
func (f *RecurringScheduleFacade) recurringHappeningWorker(
	ctx context.Context,
	userID, spaceID, happeningID, requestID, action string,
	mutate happeningMutation,
) error {
	return f.recurringHappeningWorkerFor(ctx, RecurringWriteRequest{
		SpaceID: spaceID, ActorUID: userID, HappeningID: happeningID, RequestID: requestID, Action: action,
	}, mutate)
}

// recurringHappeningWorkerFor is recurringHappeningWorker for a fully
// described write.
func (f *RecurringScheduleFacade) recurringHappeningWorkerFor(
	ctx context.Context,
	write RecurringWriteRequest,
	mutate happeningMutation,
) error {
	userCtx, err := f.validatedWrite(ctx, write)
	if err != nil {
		return err
	}
	request := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(write.SpaceID)},
		HappeningID:  write.HappeningID,
	}
	err = dal4calendarius.RunHappeningSpaceWorkerWithWriteAuthorization(userCtx, request,
		func(txCtx context.Context, tx dal.ReadwriteTransaction) error {
			return f.authorizeRecurringWrite(txCtx, tx, write)
		},
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			if err := checkActiveRecurringHappening(params); err != nil {
				return err
			}
			return mutate(txCtx, tx, params)
		})
	return mapEventFacadeError(err)
}

// checkActiveRecurringHappening refuses a Happening that is missing, not
// recurring (ErrRecurringHappeningNotFound) or not active
// (ErrRecurringHappeningClosed).
func checkActiveRecurringHappening(params *dal4calendarius.HappeningWorkerParams) error {
	happening := params.Happening.Data
	if !params.Happening.Record.Exists() || happening.Type != dbo4calendarius.HappeningTypeRecurring {
		return contract4calendarius.ErrRecurringHappeningNotFound
	}
	if happening.Status != dbo4calendarius.HappeningStatusActive {
		return contract4calendarius.ErrRecurringHappeningClosed
	}
	return nil
}

// validatedWrite resolves the acting user of write and validates its Space,
// Happening and request IDs.
func (f *RecurringScheduleFacade) validatedWrite(ctx context.Context, write RecurringWriteRequest) (facade.ContextWithUser, error) {
	userCtx, err := f.userContext(ctx, write.ActorUID)
	if err != nil {
		return nil, err
	}
	if err = validateRecurringSpaceID(write.SpaceID); err != nil {
		return nil, err
	}
	if err = calendariusmodels.ValidateRecurringHappeningID(write.HappeningID); err != nil {
		return nil, err
	}
	if err = calendariusmodels.ValidateRecurringRequestID(write.RequestID); err != nil {
		return nil, err
	}
	return userCtx, nil
}

// errHappeningRead wraps a failure to read the Happening, as opposed to a
// refusal of the Happening that was read.
var errHappeningRead = errors.New("failed to get happening")

// loadReservationHappening reads the Happening for a new hold and applies the
// guards every happening write gets (dal4calendarius' happening worker): a
// source-linked task or another extension's managed entry is refused, and so
// is a missing, non-recurring or closed Happening.
func loadReservationHappening(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams, happeningID string,
) (*dal4calendarius.HappeningWorkerParams, error) {
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: spaceParams,
		Happening:                    dbo4calendarius.NewHappeningEntry(spaceParams.Space.ID, happeningID),
	}
	if err := tx.Get(ctx, params.Happening.Record); err != nil && !dalrecord.IsNotFound(err) {
		return nil, fmt.Errorf("%w: %w", errHappeningRead, err)
	}
	if params.Happening.Data.SourceLinkedDateTask != nil {
		return nil, validation.NewBadRequestError(fmt.Errorf("source-linked date task must be changed through its source owner"))
	}
	if err := dal4calendarius.GuardManagedEntry(params.Happening.Data); err != nil {
		return nil, err
	}
	return params, checkActiveRecurringHappening(params)
}

// validateOccurrenceRef validates the (slotID, localDate) arguments of an
// occurrence operation.
func validateOccurrenceRef(slotID, localDate string) error {
	if slotID == "" {
		return fmt.Errorf("%w: slotID is required", calendariusmodels.ErrInvalidRecurringRequest)
	}
	if date, err := time.Parse(time.DateOnly, localDate); err != nil || date.Year() < 1 {
		// Day records exist for years 0001..9999 only (reservationDayDates).
		return fmt.Errorf("%w: localDate must be YYYY-MM-DD in years 0001..9999", calendariusmodels.ErrInvalidRecurringRequest)
	}
	return nil
}

// occurrenceDay is an original occurrence of a weekly slot with its loaded
// day record and the slot adjustment to edit (never nil).
type occurrenceDay struct {
	slot       *dbo4calendarius.HappeningSlot
	loc        *time.Location
	original   time.Time
	day        dbo4calendarius.CalendarDayEntry
	adjustment *dbo4calendarius.SlotAdjustment
}

// loadCalendarDay reads the day record; a missing record leaves it empty.
func loadCalendarDay(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, localDate string) (dbo4calendarius.CalendarDayEntry, error) {
	day := dbo4calendarius.NewCalendarDayEntry(spaceID, localDate)
	if err := tx.Get(ctx, day.Record); err != nil && !dalrecord.IsNotFound(err) {
		return day, fmt.Errorf("failed to get calendar day record: %w", err)
	}
	return day, nil
}

// occurrenceSlot checks that (slotID, localDate) is an original occurrence of
// the happening and returns its slot, zone and original start.
func occurrenceSlot(params *dal4calendarius.HappeningWorkerParams, slotID, localDate string) (o occurrenceDay, err error) {
	if o.slot = params.Happening.Data.GetSlot(slotID); o.slot == nil {
		return o, contract4calendarius.ErrRecurringHappeningNotFound
	}
	if o.loc, err = dbo4calendarius.SlotLocation(o.slot, nil); err != nil {
		return o, err
	}
	var ok bool
	if o.original, ok = dbo4calendarius.WeeklyOccurrenceStart(o.slot, localDate, o.loc); !ok {
		return o, contract4calendarius.ErrOccurrenceNotFound
	}
	return o, nil
}

// slotAdjustmentForWrite returns the slot adjustment of happeningID on day,
// creating it (and its parents) when missing.
func slotAdjustmentForWrite(day *dbo4calendarius.CalendarDayDbo, happeningID, slotID string) *dbo4calendarius.SlotAdjustment {
	if day.HappeningAdjustments == nil {
		day.HappeningAdjustments = make(map[string]*dbo4calendarius.HappeningAdjustment, 1)
	}
	happeningAdjustment := day.HappeningAdjustments[happeningID]
	if happeningAdjustment == nil {
		happeningAdjustment = &dbo4calendarius.HappeningAdjustment{}
		day.HappeningAdjustments[happeningID] = happeningAdjustment
	}
	if happeningAdjustment.Slots == nil {
		happeningAdjustment.Slots = make(map[string]*dbo4calendarius.SlotAdjustment, 1)
	}
	adjustment := happeningAdjustment.Slots[slotID]
	if adjustment == nil {
		adjustment = &dbo4calendarius.SlotAdjustment{}
		happeningAdjustment.Slots[slotID] = adjustment
	}
	return adjustment
}

// loadOccurrenceDay checks that (slotID, localDate) is an original occurrence
// of the happening and loads its day record.
func loadOccurrenceDay(txCtx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, slotID, localDate string) (o occurrenceDay, err error) {
	if o, err = occurrenceSlot(params, slotID, localDate); err != nil {
		return o, err
	}
	if o.day, err = loadCalendarDay(txCtx, tx, params.Space.ID, localDate); err != nil {
		return o, err
	}
	o.adjustment = slotAdjustmentForWrite(o.day.Data, params.Happening.ID, slotID)
	return o, nil
}

// reservationDayDates returns the dates localDate-2 .. localDate+2 (see
// contract4calendarius.RecurringScheduleFacade.ReserveSlot for why two days
// suffice), leaving out those outside years 1..9999, which have no day
// record. localDate must be a valid YYYY-MM-DD date.
func reservationDayDates(localDate string) []string {
	day, _ := time.Parse(time.DateOnly, localDate)
	dates := make([]string, 0, 5)
	for offset := -2; offset <= 2; offset++ {
		if d := day.AddDate(0, 0, offset); d.Year() >= 1 && d.Year() <= 9999 {
			dates = append(dates, d.Format(time.DateOnly))
		}
	}
	return dates
}

// reservationReads are what ReserveSlot reads for a new hold, after it has
// read localDate's record (target) alone: the neighbouring day records, in
// one GetMulti with the reserved contact.
type reservationReads struct {
	days    []dbo4calendarius.CalendarDayEntry // target among them
	target  dbo4calendarius.CalendarDayEntry
	contact dalrecord.Record
}

// loadReservationReads reads the day records of reservationDayDates other
// than target's and the Contactus contact record; missing records stay
// empty. contactID must be a valid contact ID (SlotReservation.Validate).
func loadReservationReads(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, target dbo4calendarius.CalendarDayEntry, contactID string) (r reservationReads, err error) {
	r.target = target
	dates := reservationDayDates(target.ID)
	records := make([]dalrecord.Record, 0, len(dates))
	for _, date := range dates {
		if date == target.ID {
			r.days = append(r.days, target)
			continue
		}
		day := dbo4calendarius.NewCalendarDayEntry(spaceID, date)
		r.days = append(r.days, day)
		records = append(records, day.Record)
	}
	r.contact = dal4contactus.NewContactRecord(spaceID, contactID)
	records = append(records, r.contact)
	if err = tx.GetMulti(ctx, records); err != nil {
		return r, fmt.Errorf("failed to get calendar day and contact records: %w", err)
	}
	return r, nil
}

// reservationConflict reports whether any reservation stored on days blocks
// reservation (another holder, same resource, overlapping interval).
func reservationConflict(days []dbo4calendarius.CalendarDayEntry, reservation calendariusmodels.SlotReservation) bool {
	for _, day := range days {
		for _, existing := range day.Data.Reservations() {
			if reservation.Conflicts(existing) {
				return true
			}
		}
	}
	return false
}

// reservationDayBytesMax is Calendarius' storage budget for new holds (the
// contract leaves it to the provider): a day record whose dayRecordSize is at
// or above it takes no new reservation (ErrDayReservationCapacity). Releases
// and ordinary calendar writes are not limited by it.
//
// Measure: the byte length of the day record's Go JSON encoding. It differs
// from the stored size: JSON escaping can make a string several times longer
// (e.g. "&" encodes as "\u0026"), which only makes a day full sooner.
//
// Budget, in Firestore's document size accounting (a string is its UTF-8
// length + 1, a field name too, a number or timestamp 8; a document is at
// most 1 MiB): a reservation at the limits is about 17 (startsAt) + 16
// (minutes) + 118 (resource) + 227 (holder) + 111 (requestID) = 489 bytes,
// so calendariusmodels.SlotReservationsPerDayMax of them take about 98 KB. A
// release record at the limits is about 305 bytes, and an occurrence keeps at
// most 20 of them (about 6.1 KB) besides 20 request IDs of up to 201 bytes
// (about 4 KB). Nothing bounds how many occurrences a day record carries, so
// release records alone could fill it: one active hold at a time, 20 releases
// on each of 175 occurrences are over 1 MiB. Counting active reservations is
// therefore not enough, and the whole record is budgeted: below 512 KiB
// (JSON) it may take a hold, which adds at most one reservation (about
// 0.5 KB). Quoting, field names and timestamps make the JSON form of this
// record longer than its stored form (only small integers encode shorter), so
// the stored document stays well under 1 MiB. Releasing an outstanding hold
// never grows the record (a release record is smaller than the reservation
// it replaces); a fence (a release when nothing is held) is stored only
// where a hold could be (takesNewHolds: a day below this budget, a current
// occurrence of an open Happening) and adds one release record, within the
// same 20 per occurrence, so it is bounded like a hold. So the
// other half of the document stays for the day's ordinary cancellations,
// changes, fences and their histories.
const reservationDayBytesMax = 512 << 10

// dayFull reports whether a day record takes no new hold: it holds
// SlotReservationsPerDayMax or its size reached reservationDayBytesMax.
func dayFull(day *dbo4calendarius.CalendarDayDbo) bool {
	return len(day.Reservations()) >= calendariusmodels.SlotReservationsPerDayMax ||
		dayRecordSize(day) >= reservationDayBytesMax
}

// dayRecordSize is the capacity measure of a day record
// (reservationDayBytesMax): the length of its Go JSON encoding. A record that
// cannot be encoded counts as full, so it takes no new hold.
func dayRecordSize(day *dbo4calendarius.CalendarDayDbo) int {
	raw, err := json.Marshal(day)
	if err != nil {
		return math.MaxInt
	}
	return len(raw)
}

// contactDeleted reports whether a read Contactus contact record has status
// deleted. The record is the contract's envelope (dal4contactus
// .NewContactRecord: the raw document), and the status field and value are
// the contract's (briefs4contactus.ContactBase.Status,
// briefs4contactus.ContactStatusDeleted).
func contactDeleted(contact dalrecord.Record) bool {
	status, _ := (*contact.Data().(*map[string]any))[contactStatusField].(string)
	return status == briefs4contactus.ContactStatusDeleted
}

// contactStatusField is the stored name of briefs4contactus.ContactBase.Status.
const contactStatusField = "status"

// saveCalendarDay lists happeningID on the day, validates and saves it.
func saveCalendarDay(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry, happeningID string) error {
	if !slices.Contains(day.Data.HappeningIDs, happeningID) {
		day.Data.HappeningIDs = append(day.Data.HappeningIDs, happeningID)
	}
	if err := day.Data.Validate(); err != nil {
		return fmt.Errorf("calendar day record is not valid: %w", err)
	}
	if err := tx.Set(ctx, day.Record); err != nil {
		return fmt.Errorf("failed to save calendar day record: %w", err)
	}
	return nil
}

// mutateOccurrence validates (slotID, localDate) as an original occurrence,
// loads its day record and, unless requestID was already applied to that
// occurrence, lets change edit the slot adjustment (never nil) before the day
// record is saved with requestID recorded.
func (f *RecurringScheduleFacade) mutateOccurrence(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate, requestID, action string,
	change func(slot *dbo4calendarius.HappeningSlot, loc *time.Location, original time.Time, adjustment *dbo4calendarius.SlotAdjustment, by string) error,
) error {
	if err := validateOccurrenceRef(slotID, localDate); err != nil {
		return err
	}
	write := RecurringWriteRequest{
		SpaceID: spaceID, ActorUID: userID, HappeningID: happeningID, RequestID: requestID, Action: action,
		SlotID: slotID, LocalDate: localDate,
	}
	return f.recurringHappeningWorkerFor(ctx, write,
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			o, err := loadOccurrenceDay(txCtx, tx, params, slotID, localDate)
			if err != nil {
				return err
			}
			if slices.Contains(o.adjustment.RequestIDs, requestID) {
				return nil // already applied to this occurrence: a late retry is a no-op
			}
			if err = change(o.slot, o.loc, o.original, o.adjustment, params.UserID()); err != nil {
				return err
			}
			o.adjustment.RequestIDs = calendariusmodels.AppendRequestID(o.adjustment.RequestIDs, requestID)
			return saveCalendarDay(txCtx, tx, o.day, happeningID)
		})
}

// CancelOccurrence implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) CancelOccurrence(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate, reason, requestID string,
) error {
	if len(reason) > calendariusmodels.RecurringReasonMaxBytes {
		return fmt.Errorf("%w: reason is too long", calendariusmodels.ErrInvalidRecurringRequest)
	}
	return f.mutateOccurrence(ctx, userID, spaceID, happeningID, slotID, localDate, requestID, RecurringWriteCancelOccurrence,
		func(_ *dbo4calendarius.HappeningSlot, _ *time.Location, _ time.Time, adjustment *dbo4calendarius.SlotAdjustment, by string) error {
			// Only the cancellation is stored, never a copy of the weekly slot:
			// a copy could not be told from a real time change later.
			if adjustment.Cancellation == nil {
				cancellation := CreateCancellation(by, reason)
				adjustment.Cancellation = &cancellation
			}
			return nil
		})
}

// RescheduleOccurrence implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) RescheduleOccurrence(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	newStart time.Time,
	requestID string,
) error {
	return f.mutateOccurrence(ctx, userID, spaceID, happeningID, slotID, localDate, requestID, RecurringWriteRescheduleOccurrence,
		func(slot *dbo4calendarius.HappeningSlot, loc *time.Location, original time.Time, adjustment *dbo4calendarius.SlotAdjustment, _ string) error {
			if shift := newStart.Sub(original).Abs(); shift > calendariusmodels.OccurrenceRescheduleMaxShift {
				return fmt.Errorf("%w: reschedule moves the occurrence by %v, max %v",
					calendariusmodels.ErrInvalidRecurringRequest, shift, calendariusmodels.OccurrenceRescheduleMaxShift)
			}
			if err := calendariusmodels.ValidateOccurrenceStart(newStart, loc); err != nil {
				return err
			}
			local := newStart.In(loc)
			moved := *slot
			moved.Start = dbo4calendarius.DateTime{Date: local.Format(time.DateOnly), Time: local.Format("15:04")}
			moved.End = dbo4calendarius.DateTime{Time: local.Add(dbo4calendarius.SlotDuration(slot)).Format("15:04")}
			moved.TimeZone = loc.String()
			adjustment.Adjustment = &moved
			adjustment.Cancellation = nil // rescheduling reinstates a cancelled occurrence
			return nil
		})
}

// SetParticipants implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) SetParticipants(
	ctx context.Context,
	userID, spaceID, happeningID string,
	participants []string,
	requestID string,
) error {
	if err := calendariusmodels.ValidateRecurringParticipants(participants); err != nil {
		return err
	}
	return f.recurringHappeningWorker(ctx, userID, spaceID, happeningID, requestID, RecurringWriteSetParticipants,
		func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			happening := params.Happening.Data
			if slices.Contains(happening.ParticipantsRequestIDs, requestID) {
				return nil // already applied: a late retry is a no-op
			}
			happening.ParticipantIDs = append([]string(nil), participants...)
			happening.ParticipantsRequestIDs = calendariusmodels.AppendRequestID(happening.ParticipantsRequestIDs, requestID)
			var value any = happening.ParticipantIDs
			if len(participants) == 0 {
				value = update.DeleteField
			}
			params.HappeningUpdates = append(params.HappeningUpdates,
				update.ByFieldName("participantIDs", value),
				update.ByFieldName("participantsRequestIDs", happening.ParticipantsRequestIDs))
			return nil
		})
}

// CancelHappening implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) CancelHappening(
	ctx context.Context,
	userID, spaceID, happeningID, reason, requestID string,
) error {
	if len(reason) > calendariusmodels.RecurringReasonMaxBytes {
		return fmt.Errorf("%w: reason is too long", calendariusmodels.ErrInvalidRecurringRequest)
	}
	err := f.recurringHappeningWorker(ctx, userID, spaceID, happeningID, requestID, RecurringWriteCancel,
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			request := dto4calendarius.CancelHappeningRequest{
				HappeningRequest: dto4calendarius.HappeningRequest{
					SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: params.Space.ID},
					HappeningID:  happeningID,
				},
				Reason: reason,
			}
			return cancelRecurringHappeningInstance(txCtx, tx, params, request)
		})
	var authorizationError *recurringWriteAuthorizationError
	if err != nil && !errors.As(err, &authorizationError) && errors.Is(err, contract4calendarius.ErrRecurringHappeningClosed) {
		return nil // replay: already cancelled
	}
	return err
}

var _ contract4calendarius.SlotReservationsFacade = (*RecurringScheduleFacade)(nil)

// ReserveSlot implements contract4calendarius.SlotReservationsFacade. It runs
// in a Space-level transaction. Idempotency is (Holder, RequestID): a stored
// pair is a replay, and a released pair (remembered in the occurrence's
// RequestIDs as dbo4calendarius.ReleasedReservationKey, for its last 20
// releases) holds nothing; both are answered from localDate's day record,
// read first and alone, before the Happening or any other record is read.
// Only a new hold reads the Happening (with the guards every happening write
// gets) and needs it active and recurring, with localDate a current
// occurrence; it is refused for a cancelled occurrence (decided from what is
// already read), a missing or deleted contact, a full day (by count or by
// reservationDayBytesMax) or a taken interval. For a new hold the day records
// of localDate-2 .. localDate+2 and the contact are read, every reservation on
// them is checked for another holder of the same resource, and the
// reservation is written to localDate's record, all in one transaction:
// concurrent reservations of one resource serialise on those records.
func (f *RecurringScheduleFacade) ReserveSlot(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	reservation calendariusmodels.SlotReservation,
) (result calendariusmodels.SlotReservationMutation, err error) {
	if err = validateOccurrenceRef(slotID, localDate); err != nil {
		return result, err
	}
	reservation.StartsAt = reservation.StartsAt.UTC() // validated and stored in UTC
	if err = reservation.Validate(); err != nil {
		return result, err
	}
	shown := reservation // authorizeRecurringWrite passes the authorizer a fresh copy of it per attempt
	write := RecurringWriteRequest{
		SpaceID: spaceID, ActorUID: userID, HappeningID: happeningID, RequestID: reservation.RequestID, Action: RecurringWriteReserveSlot,
		SlotID: slotID, LocalDate: localDate, Holder: reservation.Holder, Reservation: &shown,
	}
	userCtx, err := f.validatedWrite(ctx, write)
	if err != nil {
		return result, err
	}
	// A Space-level transaction: replay and released are answered from the
	// day record before the Happening is read at all, so a retry after it was
	// cancelled, deleted or became unreadable still learns what it holds;
	// reserveSlotTx reads and checks the Happening only for a new hold.
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)},
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) error {
			if err := f.authorizeRecurringWrite(txCtx, tx, write); err != nil {
				return err
			}
			disposition, err := reserveSlotTx(txCtx, tx, params, happeningID, slotID, localDate, reservation)
			result.Disposition = disposition
			return err
		})
	if err = mapEventFacadeError(err); err != nil {
		return calendariusmodels.SlotReservationMutation{}, err
	}
	return result, nil
}

// reserveSlotTx is ReserveSlot's transaction: it returns the disposition
// once the reservation is held (or known to be released), else an error.
func reserveSlotTx(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	happeningID, slotID, localDate string, reservation calendariusmodels.SlotReservation,
) (calendariusmodels.SlotReservationDisposition, error) {
	// Replay and released come from localDate's stored day record alone,
	// read first, before the Happening's state, the current schedule or any
	// other record is consulted: a hold made before the Happening was
	// cancelled or deleted, or the series changed weekday, time or zone, or
	// lost the slot, still answers its retries.
	target, err := loadCalendarDay(ctx, tx, spaceParams.Space.ID, localDate)
	if err != nil {
		return "", err
	}
	if _, stored := target.Data.GetAdjustment(happeningID, slotID); stored != nil {
		if i := stored.FindReservation(reservation.Holder, reservation.RequestID); i >= 0 {
			if stored.Reservations[i].Model().SameHold(reservation) {
				return calendariusmodels.SlotReservationReplayed, nil
			}
			return "", fmt.Errorf("%w: holder %v already reserved another interval or resource under request %q",
				contract4calendarius.ErrRequestIDConflict, reservation.Holder, reservation.RequestID)
		}
		if stored.WasReleased(reservation.Holder, reservation.RequestID) {
			return calendariusmodels.SlotReservationReleased, nil // a late retry holds nothing
		}
	}
	// Only new holds from here on, on an active Happening and against the
	// current schedule.
	params, err := loadReservationHappening(ctx, tx, spaceParams, happeningID)
	if err != nil {
		return "", err
	}
	o, err := occurrenceSlot(params, slotID, localDate)
	if err != nil {
		return "", err
	}
	if o.slot.TimeZone == "" {
		return "", fmt.Errorf("%w: slot %s has no stored time zone; reservations need one", calendariusmodels.ErrInvalidRecurringRequest, slotID)
	}
	if err = reservation.ValidateLocalDay(localDate, o.loc); err != nil {
		return "", err
	}
	if dbo4calendarius.OccurrenceCancelled(happeningID, slotID, localDate, &params.Happening.Data.Adjustments, target.Data) {
		return "", contract4calendarius.ErrOccurrenceCancelled
	}
	reads, err := loadReservationReads(ctx, tx, params.Space.ID, target, reservation.Resource.ItemID)
	if err != nil {
		return "", err
	}
	if !reads.contact.Exists() || contactDeleted(reads.contact) {
		return "", fmt.Errorf("%w: contact %q is not an active contact of space %s",
			calendariusmodels.ErrInvalidRecurringRequest, reservation.Resource.ItemID, params.Space.ID)
	}
	if dayFull(reads.target.Data) {
		return "", contract4calendarius.ErrDayReservationCapacity
	}
	if reservationConflict(reads.days, reservation) {
		return "", contract4calendarius.ErrSlotTaken
	}
	adjustment := slotAdjustmentForWrite(reads.target.Data, happeningID, slotID)
	adjustment.Reservations = append(adjustment.Reservations, dbo4calendarius.NewSlotReservation(reservation))
	slices.SortFunc(adjustment.Reservations, func(a, b dbo4calendarius.SlotReservation) int {
		return calendariusmodels.CompareSlotReservations(a.Model(), b.Model())
	})
	if err = saveCalendarDay(ctx, tx, reads.target, happeningID); err != nil {
		return "", err
	}
	return calendariusmodels.SlotReservationAcquired, nil
}

// ReleaseSlotReservation implements contract4calendarius.SlotReservationsFacade.
// It authorizes at Space level and reads the day record first, so it works on
// closed and deleted happenings and on a slot or date that is no longer an
// occurrence. The release is remembered in the occurrence's RequestIDs, so
// the slot adjustment and the day record stay. When nothing is held under
// (holder, requestID) the pair is remembered all the same (fenced), so a
// ReserveSlot of it still in flight conflicts with this transaction, retries
// and answers released. Only then is the Happening read: where ReserveSlot
// could not store a new hold now (takesNewHolds), no reserve in flight can
// store one either, so nothing is recorded (absent). Fences are therefore
// stored only on a current occurrence of an open Happening whose day record
// is below its budget, one release record each within the occurrence's 20.
func (f *RecurringScheduleFacade) ReleaseSlotReservation(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	holder coretypes.ItemRef,
	requestID string,
) (result calendariusmodels.SlotReleaseMutation, err error) {
	userCtx, err := f.userContext(ctx, userID)
	if err != nil {
		return result, err
	}
	if err = validateRecurringSpaceID(spaceID); err != nil {
		return result, err
	}
	if err = calendariusmodels.ValidateRecurringHappeningID(happeningID); err != nil {
		return result, err
	}
	if err = validateOccurrenceRef(slotID, localDate); err != nil {
		return result, err
	}
	if err = calendariusmodels.ValidateSlotReservationHolder(holder); err != nil {
		return result, err
	}
	if err = calendariusmodels.ValidateSlotReservationRequestID(requestID); err != nil {
		return result, err
	}
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(
		userCtx, space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
			if err := f.authorizeRecurringWrite(txCtx, tx, RecurringWriteRequest{
				SpaceID: spaceID, ActorUID: userID, HappeningID: happeningID, RequestID: requestID, Action: RecurringWriteReleaseReservation,
				SlotID: slotID, LocalDate: localDate, Holder: holder,
			}); err != nil {
				return err
			}
			disposition, err := releaseSlotTx(txCtx, tx, params, happeningID, slotID, localDate, holder, requestID)
			result.Disposition = disposition
			return err
		})
	if err = mapEventFacadeError(err); err != nil {
		return calendariusmodels.SlotReleaseMutation{}, err
	}
	return result, nil
}

// releaseSlotTx is ReleaseSlotReservation's transaction.
func releaseSlotTx(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	happeningID, slotID, localDate string, holder coretypes.ItemRef, requestID string,
) (calendariusmodels.SlotReleaseDisposition, error) {
	day, err := loadCalendarDay(ctx, tx, spaceParams.Space.ID, localDate)
	if err != nil {
		return "", err
	}
	disposition := calendariusmodels.SlotReleaseFenced
	_, adjustment := day.Data.GetAdjustment(happeningID, slotID)
	if adjustment != nil {
		if i := adjustment.FindReservation(holder, requestID); i >= 0 {
			adjustment.Reservations = slices.Delete(adjustment.Reservations, i, i+1)
			disposition = calendariusmodels.SlotReleaseRemoved
		} else if adjustment.WasReleased(holder, requestID) {
			return calendariusmodels.SlotReleaseFenced, nil // already remembered
		}
	}
	if disposition == calendariusmodels.SlotReleaseFenced {
		takes, err := takesNewHolds(ctx, tx, spaceParams, day, happeningID, slotID, localDate)
		if err != nil {
			return "", err
		}
		if !takes {
			return calendariusmodels.SlotReleaseAbsent, nil // no reserve in flight can hold anything
		}
		adjustment = slotAdjustmentForWrite(day.Data, happeningID, slotID)
	}
	adjustment.RequestIDs = calendariusmodels.AppendRequestID(adjustment.RequestIDs, dbo4calendarius.ReleasedReservationKey(holder, requestID))
	if err = saveCalendarDay(ctx, tx, day, happeningID); err != nil {
		return "", err
	}
	return disposition, nil
}

// takesNewHolds reports whether ReserveSlot could store a new hold on the
// occurrence (slotID, localDate) now, with day its loaded day record: the
// Happening passes loadReservationHappening's guards, the occurrence is
// current, has a stored zone and is not cancelled, and the day is not full.
// Only a failure to read the Happening is an error.
func takesNewHolds(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	day dbo4calendarius.CalendarDayEntry, happeningID, slotID, localDate string,
) (bool, error) {
	params, err := loadReservationHappening(ctx, tx, spaceParams, happeningID)
	if err != nil {
		if errors.Is(err, errHappeningRead) {
			return false, err
		}
		return false, nil
	}
	o, err := occurrenceSlot(params, slotID, localDate)
	if err != nil || o.slot.TimeZone == "" {
		return false, nil
	}
	return !dbo4calendarius.OccurrenceCancelled(happeningID, slotID, localDate, &params.Happening.Data.Adjustments, day.Data) &&
		!dayFull(day.Data), nil
}

// ListSlotReservations implements contract4calendarius.SlotReservationsFacade:
// it reads, by key, the day records of the UTC dates of [From, To) widened by
// one day each way and lists the matching reservations stored on them.
func (f *RecurringScheduleFacade) ListSlotReservations(
	ctx context.Context,
	spaceID string,
	query calendariusmodels.SlotReservationQuery,
) ([]calendariusmodels.OccurrenceSlotReservation, error) {
	if err := validateRecurringSpaceID(spaceID); err != nil {
		return nil, err
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	var days []dbo4calendarius.CalendarDayEntry
	var records []dalrecord.Record
	utcDay := func(t time.Time) time.Time {
		t = t.UTC()
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	last := utcDay(query.To.Add(-time.Nanosecond)).AddDate(0, 0, 1)
	for d := utcDay(query.From).AddDate(0, 0, -1); !d.After(last); d = d.AddDate(0, 0, 1) {
		if d.Year() >= 1 && d.Year() <= 9999 { // years with day records
			day := dbo4calendarius.NewCalendarDayEntry(coretypes.SpaceID(spaceID), d.Format(time.DateOnly))
			days = append(days, day)
			records = append(records, day.Record)
		}
	}
	if err := f.db.GetMulti(ctx, records); err != nil {
		return nil, fmt.Errorf("load calendar days: %w", err)
	}
	var result []calendariusmodels.OccurrenceSlotReservation
	for _, day := range days {
		day.Data.ForEachReservation(func(happeningID, slotID string, r calendariusmodels.SlotReservation) {
			if query.Matches(happeningID, r) {
				result = append(result, calendariusmodels.OccurrenceSlotReservation{
					HappeningID: happeningID, SlotID: slotID, LocalDate: day.ID, Reservation: r,
				})
			}
		})
	}
	slices.SortFunc(result, calendariusmodels.CompareOccurrenceSlotReservations)
	return result, nil
}

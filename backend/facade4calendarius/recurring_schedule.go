package facade4calendarius

import (
	"context"
	"crypto/rand"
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
	// now is the clock that reservation leases are set and judged by, read
	// once per transaction attempt through clock (time.Now when nil, as in a
	// facade built as a struct literal; tests replace it).
	now func() time.Time
}

// clock reads the facade's clock: now, or time.Now when it is unset.
func (f *RecurringScheduleFacade) clock() time.Time {
	if f.now == nil {
		return time.Now()
	}
	return f.now()
}

var _ contract4calendarius.RecurringScheduleFacade = (*RecurringScheduleFacade)(nil)

// NewRecurringScheduleFacade constructs the recurring-schedule contract facade.
func NewRecurringScheduleFacade(db dal.DB) *RecurringScheduleFacade {
	return &RecurringScheduleFacade{RecurringFacade: NewRecurringFacade(db), now: time.Now}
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
		return nil, fmt.Errorf("%w happening: %w", errReservationRead, err)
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
func loadOccurrenceDay(txCtx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams, slotID, localDate, requestID string) (o occurrenceDay, err error) {
	o, occurrenceErr := occurrenceSlot(params, slotID, localDate)
	if occurrenceErr != nil && !errors.Is(occurrenceErr, contract4calendarius.ErrOccurrenceNotFound) &&
		!errors.Is(occurrenceErr, contract4calendarius.ErrRecurringHappeningNotFound) {
		return o, occurrenceErr
	}
	if o.day, err = loadCalendarDay(txCtx, tx, params.Space.ID, localDate); err != nil {
		return o, err
	}
	_, stored := o.day.Data.GetAdjustment(params.Happening.ID, slotID)
	if occurrenceErr != nil {
		// A recorded replay still succeeds after the series drops this date or
		// slot. A live moved occurrence keeps its original identity.
		if stored != nil && slices.Contains(stored.RequestIDs, requestID) {
			o.adjustment = stored
			return o, nil
		}
		if o.slot == nil || o.slot.Repeats != dbo4calendarius.RepeatPeriodWeekly || !dbo4calendarius.HasMovedDestination(stored, localDate) {
			return o, occurrenceErr
		}
	}
	o.adjustment = slotAdjustmentForWrite(o.day.Data, params.Happening.ID, slotID)
	return o, nil
}

// reservationDayDates returns the dates localDate-2 .. localDate+2 (see
// contract4calendarius.SlotReservationsFacade.ReserveSlot for why two days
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
	contact dalrecord.Record
}

// loadReservationReads reads the day records of reservationDayDates other
// than target's and the Contactus contact record; missing records stay
// empty. contactID must be a valid contact ID (SlotReservation.Validate).
func loadReservationReads(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, target dbo4calendarius.CalendarDayEntry, contactID string) (r reservationReads, err error) {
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
		return r, fmt.Errorf("%w calendar day and contact records: %w", errReservationRead, err)
	}
	return r, nil
}

// reservationConflict reports whether any reservation stored on days and
// live at now blocks reservation (another holder, same resource, overlapping
// interval).
func reservationConflict(days []dbo4calendarius.CalendarDayEntry, reservation calendariusmodels.SlotReservation, now time.Time) bool {
	for _, day := range days {
		for _, existing := range day.Data.Reservations() {
			if existing.LiveAt(now) && reservation.Conflicts(existing) {
				return true
			}
		}
	}
	return false
}

// reservationDayBytesMax and reservationDayIndexEntriesMax are Calendarius'
// storage budgets for new holds (the contract leaves them to the provider):
// a day record whose dayRecordMeasure reaches either takes no new
// reservation (ErrDayReservationCapacity). Releases and confirmations of
// live leases are never refused for capacity, and neither grows the record
// (a confirmed hold drops its expiresAt); a confirm of an expired lease is
// checked as a new hold (checkNewHold), so a full day refuses it.
// Destination moves use these budgets as well. Other ordinary writes do not.
//
// They bound what holds add, not what ordinary writes add: the ordinary
// calendar data on the same record is not bounded per day (an occurrence
// keeps up to 20 applied request IDs of up to 201 bytes besides its
// cancellation and time change, and nothing bounds how many occurrences a
// day record carries), so it can fill a record by itself, with or without
// holds, as before reservations. Counting live reservations is therefore
// not enough, and the whole record is measured, after the day's expired
// leases are pruned: below both budgets it may take a hold, which adds at
// most one reservation.
//
// Size: the byte length of the day record's Go JSON encoding. It differs
// from the stored size: JSON escaping can make a string several times longer
// (e.g. "&" encodes as "\u0026"), and quoting, field names and timestamps
// make the JSON form longer than the stored one (only small integers encode
// shorter), which only makes a day full sooner. In Firestore's document size
// accounting (a string is its UTF-8 length + 1, a field name too, a number or
// timestamp 8; a document is at most 1 MiB) a reservation at the limits is
// about 17 (startsAt) + 16 (minutes) + 118 (resource) + 227 (holder) + 111
// (requestID) + 18 (expiresAt) + 73 (leaseID: an 8-byte name and up to 65) =
// 580 bytes, so calendariusmodels.SlotReservationsPerDayMax of them take
// about 116 KB. Below 512 KiB (JSON) a hold adds about 0.6 KB, so the stored
// document stays well under 1 MiB, and the other half stays for the day's
// ordinary writes.
//
// Index entries (Firestore: at most 40,000 per document; nothing is exempted
// from automatic indexing, and day records have no composite indexes). What
// this budgets is reservations and destination moves: other ordinary writes do not consult it
// and can still bring a record toward 40,000 by themselves; bounding them is
// https://github.com/sneat-co/calendarius/issues/228. The count is an upper
// bound by indexEntries, which follows Firestore's documented single-field
// rules and over-counts what Firestore does not index separately (the
// fields of a map that is an array element, repeated array values), so a
// day only fills sooner. A hold adds at most 41 by that count (its
// reservation, the maps and array that hold it, and its happeningIDs
// element), so a record that takes a hold stays below 30,041, and 200
// holds at the limits alone take 7,404. The 30,000 threshold leaves about
// 9,950 entries of headroom after the last accepted hold: about 160 more
// occurrence adjustments with a cancellation, a time change and 20 request
// IDs (61 each by the same count; richer adjustments, e.g. a reschedule
// that keeps the duration and weekdays, take more, so fewer fit), and more
// in fact since the count is an upper bound. The headroom is not a
// guarantee for ordinary writes (calendarius#228). Firestore's other per-document index limit, 8 MiB of
// index data (each entry carries its value, truncated at 1,500 bytes,
// besides the document and field names), is not measured.
const (
	reservationDayBytesMax        = 512 << 10
	reservationDayIndexEntriesMax = 30_000
)

// dayFull reports whether a day record, with its expired leases pruned,
// takes no new hold: it holds SlotReservationsPerDayMax, or its size or
// index entries reached reservationDayBytesMax or
// reservationDayIndexEntriesMax.
func dayFull(day *dbo4calendarius.CalendarDayDbo) bool {
	if len(day.Reservations()) >= calendariusmodels.SlotReservationsPerDayMax {
		return true
	}
	size, entries := dayRecordMeasure(day)
	return size >= reservationDayBytesMax || entries >= reservationDayIndexEntriesMax
}

// dayRecordMeasure is the capacity measure of a day record: the length of
// its Go JSON encoding and the index entries of that document
// (indexEntries of each top-level field). A record that cannot be encoded
// counts as full, so it takes no new hold.
func dayRecordMeasure(day *dbo4calendarius.CalendarDayDbo) (size, entries int) {
	raw, err := json.Marshal(day)
	var fields map[string]any
	if err == nil {
		err = json.Unmarshal(raw, &fields)
	}
	if err != nil {
		return math.MaxInt, math.MaxInt
	}
	for _, value := range fields {
		entries += indexEntries(value)
	}
	return len(raw), entries
}

// indexEntries is an upper bound of the single-field index entries a
// Firestore field with the decoded JSON value takes under automatic
// indexing: 2 for a value (ascending and descending), and a map or an array
// also its contents: a map each subfield's entries, an array 1 per scalar
// element (array-contains) and, for an element that is a map or an array,
// its full count as if it were a field.
func indexEntries(value any) int {
	entries := 2
	switch value := value.(type) {
	case map[string]any:
		for _, field := range value {
			entries += indexEntries(field)
		}
	case []any:
		for _, element := range value {
			switch element.(type) {
			case map[string]any, []any:
				entries += indexEntries(element)
			default:
				entries++
			}
		}
	}
	return entries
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

// checkContact refuses a read contact record that is missing or deleted.
func checkContact(contact dalrecord.Record, spaceID coretypes.SpaceID, contactID string) error {
	if !contact.Exists() || contactDeleted(contact) {
		return fmt.Errorf("%w: contact %q is not an active contact of space %s",
			calendariusmodels.ErrInvalidRecurringRequest, contactID, spaceID)
	}
	return nil
}

// storeCalendarDay saves a day record a reservation write changed (removing
// holds or leases), or deletes it when nothing remains on it.
func storeCalendarDay(ctx context.Context, tx dal.ReadwriteTransaction, day dbo4calendarius.CalendarDayEntry) error {
	if len(day.Data.HappeningAdjustments) == 0 && len(day.Data.HappeningIDs) == 0 && len(day.Data.MovedHere) == 0 {
		if err := tx.Delete(ctx, day.Key); err != nil {
			return fmt.Errorf("failed to delete calendar day record: %w", err)
		}
		return nil
	}
	if err := day.Data.Validate(); err != nil {
		return fmt.Errorf("calendar day record is not valid: %w", err)
	}
	if err := tx.Set(ctx, day.Record); err != nil {
		return fmt.Errorf("failed to save calendar day record: %w", err)
	}
	return nil
}

// storeCalendarDays stores each of days (storeCalendarDay).
func storeCalendarDays(ctx context.Context, tx dal.ReadwriteTransaction, days []dbo4calendarius.CalendarDayEntry) error {
	for _, day := range days {
		if err := storeCalendarDay(ctx, tx, day); err != nil {
			return err
		}
	}
	return nil
}

// ordinaryWriteClock is the clock by which the ordinary calendar writes that
// are not RecurringScheduleFacade methods (AdjustSlot, CancelSlotAdjustment,
// cancelling and revoking an occurrence's cancellation) prune a day record's
// expired leases; tests replace it. Pruning there keeps abandoned leases
// from lingering on quiet days, at a cost the contract accepts: a confirm
// after expiry fails sooner (it is best effort).
var ordinaryWriteClock = time.Now

// newLeaseID generates a lease ID: 128 random bits from crypto/rand, as 26
// base32 characters (rand.Text), which calendariusmodels
// .ValidateSlotReservationLeaseID accepts. Unguessable and, with 2^128
// values, unique in practice; a test may replace it.
var newLeaseID = rand.Text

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

// advanceRecurringVersion applies the version rules of a recurring mutation
// that is not a replay: a stored version other than options.ExpectedVersion, or
// one that cannot be incremented, refuses it with
// ErrEventHappeningVersionConflict; otherwise the version moves by one, stored
// with the mutation. Call it after the replay check (a replay neither checks
// nor moves the version) and return its error: that rolls everything back.
func advanceRecurringVersion(params *dal4calendarius.HappeningWorkerParams, options calendariusmodels.RecurringMutationOptions) error {
	if options.ExpectedVersion != nil && params.Happening.Data.Version != *options.ExpectedVersion || !params.IncrementVersion() {
		return contract4calendarius.ErrEventHappeningVersionConflict
	}
	return nil
}

// mutateOccurrence validates (slotID, localDate) as an original occurrence,
// loads its day record and, unless requestID was already applied to that
// occurrence, checks options, increments the Happening's version
// (advanceRecurringVersion) and lets change edit the slot adjustment (never
// nil) before the day record is saved with requestID recorded.
func (f *RecurringScheduleFacade) mutateOccurrence(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate, requestID, action string,
	options calendariusmodels.RecurringMutationOptions,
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
			o, err := loadOccurrenceDay(txCtx, tx, params, slotID, localDate, requestID)
			if err != nil {
				return err
			}
			if slices.Contains(o.adjustment.RequestIDs, requestID) {
				return nil // already applied to this occurrence: a late retry is a no-op
			}
			if err = advanceRecurringVersion(params, options); err != nil {
				return err
			}
			// An ordinary write prunes the day's expired leases too, before
			// the slot adjustment to edit is taken (pruning can drop it).
			if o.day.Data.PruneExpiredReservations(f.clock()) {
				o.adjustment = slotAdjustmentForWrite(o.day.Data, happeningID, slotID)
			}
			before := measureMoveDay(o.day.Data)
			oldDestination := moveDestination(o.adjustment, localDate)
			if o.slot.TimeZone == "" {
				if zone := moveFallback(agendaSpaceZone(params.Space.Data)); zone != nil {
					o.loc = zone
				}
			}
			if err = change(o.slot, o.loc, o.original, o.adjustment, params.UserID()); err != nil {
				return err
			}
			explicitMove := action == RecurringWriteRescheduleOccurrence
			newDestination := moveDestination(o.adjustment, localDate)
			if explicitMove {
				newDestination = requestedMoveDestination(o.adjustment, localDate)
				if oldDestination != "" && newDestination == "" {
					if _, scheduled := dbo4calendarius.WeeklyOccurrenceStart(o.slot, localDate, o.loc); !scheduled {
						return contract4calendarius.ErrOccurrenceNotFound
					}
				}
			}
			o.adjustment.RequestIDs = calendariusmodels.AppendRequestID(o.adjustment.RequestIDs, requestID)
			if oldDestination != "" || newDestination != "" {
				if err = syncMovedOccurrence(txCtx, tx, params.Space.ID, happeningID, slotID, localDate, oldDestination, o.slot, o.adjustment, o.loc, explicitMove); err != nil {
					return err
				}
				if !slices.Contains(o.day.Data.HappeningIDs, happeningID) {
					o.day.Data.HappeningIDs = append(o.day.Data.HappeningIDs, happeningID)
				}
				if err = checkGrowingMoveDay(before, o.day.Data); err != nil {
					return err
				}
			}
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
	return f.mutateOccurrence(ctx, userID, spaceID, happeningID, slotID, localDate, requestID, RecurringWriteCancelOccurrence, calendariusmodels.RecurringMutationOptions{},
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
	return f.RescheduleOccurrenceWithOptions(ctx, userID, spaceID, happeningID, slotID, localDate, newStart, requestID, calendariusmodels.RecurringMutationOptions{})
}

// RescheduleOccurrenceWithOptions implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) RescheduleOccurrenceWithOptions(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	newStart time.Time,
	requestID string,
	options calendariusmodels.RecurringMutationOptions,
) error {
	if err := options.Validate(); err != nil {
		return err
	}
	return f.mutateOccurrence(ctx, userID, spaceID, happeningID, slotID, localDate, requestID, RecurringWriteRescheduleOccurrence, options,
		func(slot *dbo4calendarius.HappeningSlot, loc *time.Location, _ time.Time, adjustment *dbo4calendarius.SlotAdjustment, _ string) error {
			local := newStart.In(loc)
			if local.Year() < 1 || local.Year() > 9999 {
				return fmt.Errorf("%w: moved start date is outside the calendar", calendariusmodels.ErrInvalidRecurringRequest)
			}
			if err := calendariusmodels.ValidateOccurrenceStart(newStart, loc); err != nil {
				return err
			}
			moved := *slot
			moved.UTCOffset, moved.EndUTCOffset = "", ""
			moved.Start = dbo4calendarius.DateTime{Date: local.Format(time.DateOnly), Time: local.Format("15:04")}
			duration := dbo4calendarius.SlotDuration(slot)
			end := local.Add(duration)
			if end.Year() < 1 || end.Year() > 9999 || end.Second() != 0 || end.Nanosecond() != 0 {
				return fmt.Errorf("%w: moved end must be a whole local minute in years 0001..9999", calendariusmodels.ErrInvalidRecurringRequest)
			}
			moved.DurationInMinutes = int(duration / time.Minute)
			moved.End = dbo4calendarius.DateTime{Date: end.Format(time.DateOnly), Time: end.Format("15:04")}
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
	return f.SetParticipantsWithOptions(ctx, userID, spaceID, happeningID, participants, requestID, calendariusmodels.RecurringMutationOptions{})
}

// SetParticipantsWithOptions implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) SetParticipantsWithOptions(
	ctx context.Context,
	userID, spaceID, happeningID string,
	participants []string,
	requestID string,
	options calendariusmodels.RecurringMutationOptions,
) error {
	if err := options.Validate(); err != nil {
		return err
	}
	if err := calendariusmodels.ValidateRecurringParticipants(participants); err != nil {
		return err
	}
	return f.recurringHappeningWorker(ctx, userID, spaceID, happeningID, requestID, RecurringWriteSetParticipants,
		func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			happening := params.Happening.Data
			if slices.Contains(happening.ParticipantsRequestIDs, requestID) {
				return nil // already applied: a late retry is a no-op
			}
			if err := advanceRecurringVersion(params, options); err != nil {
				return err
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
// in a Space-level transaction and stores a lease that expires hold after the
// facade's clock (now) read in that transaction attempt. Idempotency is
// (Holder, RequestID) while the hold lives: a stored live hold of the pair is
// a replay, answered from localDate's day record, read first and alone,
// before the Happening or any other record is read. Nothing is remembered
// after a hold ends, so a released or expired pair is a new request, which
// gets a new LeaseID (newLeaseID). Only a new hold reads the Happening
// (checkNewHold).
func (f *RecurringScheduleFacade) ReserveSlot(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	reservation calendariusmodels.SlotReservation,
	hold time.Duration,
) (result calendariusmodels.SlotReservationMutation, err error) {
	if err = validateOccurrenceRef(slotID, localDate); err != nil {
		return result, err
	}
	reservation.StartsAt = reservation.StartsAt.UTC() // validated and stored in UTC
	reservation.ExpiresAt = time.Time{}               // the provider sets it
	reservation.LeaseID = ""                          // the provider generates it
	if err = reservation.Validate(); err != nil {
		return result, err
	}
	if err = calendariusmodels.ValidateSlotReservationHold(hold); err != nil {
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
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)},
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) error {
			if err := f.authorizeRecurringWrite(txCtx, tx, write); err != nil {
				return err
			}
			now := f.clock()
			var err error
			result, err = reserveSlotTx(txCtx, tx, params, happeningID, slotID, localDate, reservation,
				calendariusmodels.SlotReservationExpiresAt(now, hold), now)
			return err
		})
	if err = withoutFinalRefusal("reserve slot", mapEventFacadeError(err)); err != nil {
		return calendariusmodels.SlotReservationMutation{}, err
	}
	return result, nil
}

// reserveSlotTx is ReserveSlot's transaction: reservation becomes a lease
// until expiresAt under a new LeaseID unless a live hold of its pair answers.
func reserveSlotTx(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	happeningID, slotID, localDate string, reservation calendariusmodels.SlotReservation, expiresAt, now time.Time,
) (result calendariusmodels.SlotReservationMutation, err error) {
	// A live hold of the pair comes from localDate's stored day record
	// alone, read first, before the Happening's state, the current schedule
	// or any other record is consulted: a hold made before the Happening was
	// cancelled or deleted, or the series changed weekday, time or zone, or
	// lost the slot, still answers its retries.
	target, err := loadCalendarDay(ctx, tx, spaceParams.Space.ID, localDate)
	if err != nil {
		return result, err
	}
	if stored, live := liveHold(target, happeningID, slotID, reservation.Holder, reservation.RequestID, now); live {
		if !stored.SameHold(reservation) {
			return result, fmt.Errorf("%w: holder %v already reserved another interval or resource under request %q",
				contract4calendarius.ErrRequestIDConflict, reservation.Holder, reservation.RequestID)
		}
		return calendariusmodels.SlotReservationMutation{Disposition: calendariusmodels.SlotReservationReplayed, Reservation: stored}, nil
	}
	reservation.ExpiresAt, reservation.LeaseID = expiresAt, newLeaseID()
	evicted, err := checkNewHold(ctx, tx, spaceParams, target, happeningID, slotID, localDate, reservation, now)
	if err != nil {
		return result, err
	}
	addReservation(target.Data, happeningID, slotID, reservation)
	if err = saveCalendarDay(ctx, tx, target, happeningID); err != nil {
		return result, err
	}
	if err = storeCalendarDays(ctx, tx, evicted); err != nil {
		return result, err
	}
	return calendariusmodels.SlotReservationMutation{Disposition: calendariusmodels.SlotReservationAcquired, Reservation: reservation}, nil
}

// liveHold returns the hold stored on day under (holder, requestID) for the
// occurrence and whether it is stored and live at now.
func liveHold(
	day dbo4calendarius.CalendarDayEntry, happeningID, slotID string, holder coretypes.ItemRef, requestID string, now time.Time,
) (calendariusmodels.SlotReservation, bool) {
	if _, adjustment := day.Data.GetAdjustment(happeningID, slotID); adjustment != nil {
		if i := adjustment.FindReservation(holder, requestID); i >= 0 {
			stored := adjustment.Reservations[i].Model()
			return stored, stored.LiveAt(now)
		}
	}
	return calendariusmodels.SlotReservation{}, false
}

// errReservationRead wraps a failure to read a record checkEligible or
// checkNewHold needs, as opposed to a refusal of what was read.
var errReservationRead = errors.New("failed to read")

// checkEligible checks that reservation may be held on the occurrence
// (slotID, localDate) as things are now, apart from its contact and
// availability: it reads the Happening (with the guards every happening
// write gets) and needs it active and recurring, with localDate a current
// occurrence of the slot, the slot's zone stored, the reservation on that
// local date, and the occurrence not cancelled (decided from what is already
// read, target included). Failures to read wrap errReservationRead.
func checkEligible(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	target dbo4calendarius.CalendarDayEntry, happeningID, slotID, localDate string, reservation calendariusmodels.SlotReservation,
) error {
	params, err := loadReservationHappening(ctx, tx, spaceParams, happeningID)
	if err != nil {
		return err
	}
	o, err := occurrenceSlot(params, slotID, localDate)
	if err != nil {
		return err
	}
	if o.slot.TimeZone == "" {
		return fmt.Errorf("%w: slot %s has no stored time zone; reservations need one", calendariusmodels.ErrInvalidRecurringRequest, slotID)
	}
	if err = reservation.ValidateLocalDay(localDate, o.loc); err != nil {
		return err
	}
	if dbo4calendarius.OccurrenceCancelled(happeningID, slotID, localDate, &params.Happening.Data.Adjustments, target.Data) {
		return contract4calendarius.ErrOccurrenceCancelled
	}
	return nil
}

// checkNewHold applies a new hold's checks to reservation, whose pair is not
// stored on target, in tx, and prunes target's expired leases (the caller
// then stores reservation on target). It checks eligibility (checkEligible),
// then reads the day records of localDate-2 .. localDate+2 and the contact,
// and refuses a missing or deleted contact, a full day (dayFull: by live
// count, size or index entries, after the expired leases are pruned from
// target)
// or an interval a live hold of another holder takes: concurrent
// reservations of one resource serialise on those records. When it passes,
// it also removes from the other records every expired lease that conflicts
// with reservation and returns those records, which the caller stores in the
// same transaction: so no two conflicting holds are ever stored at once, and
// a confirm in flight on a removed lease's record conflicts with this write,
// retries and finds its lease gone. Failures to read wrap errReservationRead.
func checkNewHold(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	target dbo4calendarius.CalendarDayEntry, happeningID, slotID, localDate string, reservation calendariusmodels.SlotReservation, now time.Time,
) (evicted []dbo4calendarius.CalendarDayEntry, err error) {
	if err = checkEligible(ctx, tx, spaceParams, target, happeningID, slotID, localDate, reservation); err != nil {
		return nil, err
	}
	reads, err := loadReservationReads(ctx, tx, spaceParams.Space.ID, target, reservation.Resource.ItemID)
	if err != nil {
		return nil, err
	}
	if err = checkContact(reads.contact, spaceParams.Space.ID, reservation.Resource.ItemID); err != nil {
		return nil, err
	}
	target.Data.PruneExpiredReservations(now)
	if dayFull(target.Data) {
		return nil, contract4calendarius.ErrDayReservationCapacity
	}
	if reservationConflict(reads.days, reservation, now) {
		return nil, contract4calendarius.ErrSlotTaken
	}
	for _, day := range reads.days {
		if day.ID != target.ID && day.Data.RemoveExpiredConflicts(reservation, now) {
			evicted = append(evicted, day)
		}
	}
	return evicted, nil
}

// addReservation stores reservation on day's slot adjustment, in order.
func addReservation(day *dbo4calendarius.CalendarDayDbo, happeningID, slotID string, reservation calendariusmodels.SlotReservation) {
	adjustment := slotAdjustmentForWrite(day, happeningID, slotID)
	adjustment.Reservations = append(adjustment.Reservations, dbo4calendarius.NewSlotReservation(reservation))
	slices.SortFunc(adjustment.Reservations, func(a, b dbo4calendarius.SlotReservation) int {
		return calendariusmodels.CompareSlotReservations(a.Model(), b.Model())
	})
}

// validateReservationPair validates the arguments that identify a stored
// hold: the occurrence, holder, request ID and lease ID.
func validateReservationPair(spaceID, happeningID, slotID, localDate string, holder coretypes.ItemRef, requestID, leaseID string) error {
	if err := validateRecurringSpaceID(spaceID); err != nil {
		return err
	}
	if err := calendariusmodels.ValidateRecurringHappeningID(happeningID); err != nil {
		return err
	}
	if err := validateOccurrenceRef(slotID, localDate); err != nil {
		return err
	}
	if err := calendariusmodels.ValidateSlotReservationHolder(holder); err != nil {
		return err
	}
	if err := calendariusmodels.ValidateSlotReservationRequestID(requestID); err != nil {
		return err
	}
	return calendariusmodels.ValidateSlotReservationLeaseID(leaseID)
}

// runReservationPairWrite authorizes action on the pair at Space level and
// runs worker in that transaction with the facade's clock read for the
// attempt.
func (f *RecurringScheduleFacade) runReservationPairWrite(
	ctx context.Context, action, userID, spaceID, happeningID, slotID, localDate string, holder coretypes.ItemRef, requestID, leaseID string,
	worker func(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams, now time.Time) error,
) error {
	userCtx, err := f.userContext(ctx, userID)
	if err != nil {
		return err
	}
	if err = validateReservationPair(spaceID, happeningID, slotID, localDate, holder, requestID, leaseID); err != nil {
		return err
	}
	return mapEventFacadeError(dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)},
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) error {
			if err := f.authorizeRecurringWrite(txCtx, tx, RecurringWriteRequest{
				SpaceID: spaceID, ActorUID: userID, HappeningID: happeningID, RequestID: requestID, Action: action,
				SlotID: slotID, LocalDate: localDate, Holder: holder, LeaseID: leaseID,
			}); err != nil {
				return err
			}
			return worker(txCtx, tx, params, f.clock())
		}))
}

// ConfirmSlotReservation implements
// contract4calendarius.SlotReservationsFacade. Nothing stored under the pair
// with leaseID is ErrSlotReservationExpired; a confirmed hold is a replay,
// from the day record alone; a live lease is checked for eligibility
// (checkEligible and its contact) and an expired lease still stored as a new
// hold (checkNewHold) without itself. A refusal of either removes the lease,
// commits that, and returns ErrSlotReservationVoided or
// ErrSlotReservationExpired with the cause in the message. No other error
// wraps either: a failure (authorization, storage) has an unknown outcome,
// and a retry of the same lease tells it.
func (f *RecurringScheduleFacade) ConfirmSlotReservation(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	holder coretypes.ItemRef,
	requestID, leaseID string,
) (result calendariusmodels.SlotReservationMutation, err error) {
	// refusal is a definitive refusal whose removal the transaction commits:
	// the worker returns nil for it, and it is reset on every attempt.
	var refusal error
	err = f.runReservationPairWrite(ctx, RecurringWriteConfirmReservation, userID, spaceID, happeningID, slotID, localDate, holder, requestID, leaseID,
		func(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams, now time.Time) error {
			var err error
			result, refusal, err = confirmSlotTx(ctx, tx, params, happeningID, slotID, localDate, holder, requestID, leaseID, now)
			return err
		})
	// Not the committed refusal (that is refusal, returned below): its
	// outcome is unknown.
	err = withoutFinalRefusal("confirm slot reservation", err)
	if err == nil {
		err = refusal
	}
	if err != nil {
		return calendariusmodels.SlotReservationMutation{}, err
	}
	return result, nil
}

// confirmSlotTx is ConfirmSlotReservation's transaction. It returns a
// definitive refusal (wrapping ErrSlotReservationExpired or
// ErrSlotReservationVoided) apart from err, a failure that rolls the
// transaction back: a refusal that removes the lease has stored that.
func confirmSlotTx(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	happeningID, slotID, localDate string, holder coretypes.ItemRef, requestID, leaseID string, now time.Time,
) (result calendariusmodels.SlotReservationMutation, refusal, err error) {
	day, err := loadCalendarDay(ctx, tx, spaceParams.Space.ID, localDate)
	if err != nil {
		return result, nil, err
	}
	_, adjustment := day.Data.GetAdjustment(happeningID, slotID)
	i := -1
	if adjustment != nil {
		i = adjustment.FindReservation(holder, requestID)
	}
	if i < 0 || adjustment.Reservations[i].LeaseID != leaseID {
		return result, fmt.Errorf("%w: nothing is held under holder %v, request %q and lease %q",
			contract4calendarius.ErrSlotReservationExpired, holder, requestID, leaseID), nil
	}
	stored := adjustment.Reservations[i].Model()
	if stored.Confirmed() {
		return calendariusmodels.SlotReservationMutation{Disposition: calendariusmodels.SlotReservationReplayed, Reservation: stored}, nil, nil
	}
	live := stored.LiveAt(now)
	day.Data.RemoveReservation(happeningID, slotID, i)
	day.Data.PruneExpiredReservations(now)
	stored.ExpiresAt = time.Time{}
	var evicted []dbo4calendarius.CalendarDayEntry
	sentinel := contract4calendarius.ErrSlotReservationVoided
	if live {
		err = checkEligible(ctx, tx, spaceParams, day, happeningID, slotID, localDate, stored)
		if err == nil {
			err = loadAndCheckContact(ctx, tx, spaceParams.Space.ID, stored.Resource.ItemID)
		}
	} else {
		sentinel = contract4calendarius.ErrSlotReservationExpired
		evicted, err = checkNewHold(ctx, tx, spaceParams, day, happeningID, slotID, localDate, stored, now)
	}
	if cause := err; cause != nil {
		if errors.Is(cause, errReservationRead) {
			return result, nil, cause
		}
		// Definitive: the lease goes, and that is committed.
		if err = storeCalendarDay(ctx, tx, day); err != nil {
			return result, nil, err
		}
		return result, fmt.Errorf("%w: %v", sentinel, cause), nil
	}
	addReservation(day.Data, happeningID, slotID, stored)
	if err = saveCalendarDay(ctx, tx, day, happeningID); err != nil {
		return result, nil, err
	}
	if err = storeCalendarDays(ctx, tx, evicted); err != nil {
		return result, nil, err
	}
	return calendariusmodels.SlotReservationMutation{Disposition: calendariusmodels.SlotReservationConfirmed, Reservation: stored}, nil, nil
}

// loadAndCheckContact reads the Contactus contact contactID and refuses it
// when missing or deleted (checkContact). A failure to read wraps
// errReservationRead.
func loadAndCheckContact(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, contactID string) error {
	contact := dal4contactus.NewContactRecord(spaceID, contactID)
	if err := tx.Get(ctx, contact); err != nil && !dalrecord.IsNotFound(err) {
		return fmt.Errorf("%w contact record: %w", errReservationRead, err)
	}
	return checkContact(contact, spaceID, contactID)
}

// ReleaseSlotReservation implements contract4calendarius.SlotReservationsFacade.
// It authorizes at Space level and reads only the day record, so it works on
// closed and deleted happenings and on a slot or date that is no longer an
// occurrence. It removes the pair's hold acquired under leaseID, confirmed
// or not (removed), and the day's expired leases; nothing stored under the
// pair with leaseID (another acquisition's hold stays) is absent and writes
// nothing. Nothing is remembered: an emptied slot adjustment, its
// happening adjustment and, when nothing else remains, the day record go.
func (f *RecurringScheduleFacade) ReleaseSlotReservation(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate string,
	holder coretypes.ItemRef,
	requestID, leaseID string,
) (result calendariusmodels.SlotReleaseMutation, err error) {
	err = f.runReservationPairWrite(ctx, RecurringWriteReleaseReservation, userID, spaceID, happeningID, slotID, localDate, holder, requestID, leaseID,
		func(ctx context.Context, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams, now time.Time) error {
			var err error
			result.Disposition, err = releaseSlotTx(ctx, tx, params, happeningID, slotID, localDate, holder, requestID, leaseID, now)
			return err
		})
	if err = withoutFinalRefusal("release slot reservation", err); err != nil {
		return calendariusmodels.SlotReleaseMutation{}, err
	}
	return result, nil
}

// releaseSlotTx is ReleaseSlotReservation's transaction.
func releaseSlotTx(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceParams *dal4calendarius.CalendariusSpaceWorkerParams,
	happeningID, slotID, localDate string, holder coretypes.ItemRef, requestID, leaseID string, now time.Time,
) (calendariusmodels.SlotReleaseDisposition, error) {
	day, err := loadCalendarDay(ctx, tx, spaceParams.Space.ID, localDate)
	if err != nil {
		return "", err
	}
	_, adjustment := day.Data.GetAdjustment(happeningID, slotID)
	i := -1
	if adjustment != nil {
		i = adjustment.FindReservation(holder, requestID)
	}
	if i < 0 || adjustment.Reservations[i].LeaseID != leaseID {
		return calendariusmodels.SlotReleaseAbsent, nil
	}
	day.Data.RemoveReservation(happeningID, slotID, i)
	day.Data.PruneExpiredReservations(now)
	if err = storeCalendarDay(ctx, tx, day); err != nil {
		return "", err
	}
	return calendariusmodels.SlotReleaseRemoved, nil
}

// ListSlotReservations implements contract4calendarius.SlotReservationsFacade:
// it reads, by key, the day records of the UTC dates of [From, To) widened by
// one day each way and lists the matching live reservations stored on them
// (expired leases are left out).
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
		return nil, withoutFinalRefusal("list slot reservations", fmt.Errorf("load calendar days: %w", err))
	}
	now := f.clock()
	var result []calendariusmodels.OccurrenceSlotReservation
	for _, day := range days {
		day.Data.ForEachReservation(func(happeningID, slotID string, r calendariusmodels.SlotReservation) {
			if r.LiveAt(now) && query.Matches(happeningID, r) {
				result = append(result, calendariusmodels.OccurrenceSlotReservation{
					HappeningID: happeningID, SlotID: slotID, LocalDate: day.ID, Reservation: r,
				})
			}
		})
	}
	slices.SortFunc(result, calendariusmodels.CompareOccurrenceSlotReservations)
	return result, nil
}

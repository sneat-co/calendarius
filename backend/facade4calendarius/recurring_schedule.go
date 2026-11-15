package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/strongoapp/with"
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

func (f *RecurringScheduleFacade) userContext(ctx context.Context, userID string) facade.ContextWithUser {
	return facade.NewContextWithUserID(facade.WithSneatDB(ctx, f.db), userID)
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

// CreateRecurringHappening implements contract4calendarius.RecurringScheduleFacade.
func (f *RecurringScheduleFacade) CreateRecurringHappening(
	ctx context.Context,
	userID, spaceID string,
	request calendariusmodels.CreateRecurringHappeningRequest,
) (result calendariusmodels.RecurringHappeningMutation, err error) {
	if err = request.Validate(); err != nil {
		return result, err
	}
	happeningID := recurringScheduleHappeningID(spaceID, request.RequestID)
	result = calendariusmodels.RecurringHappeningMutation{HappeningID: happeningID, Disposition: calendariusmodels.RecurringHappeningCreated}
	for i := range request.Slots {
		result.SlotIDs = append(result.SlotIDs, request.SlotID(i))
	}
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(
		f.userContext(ctx, userID), space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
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
	userID, spaceID, happeningID, requestID string,
	mutate happeningMutation,
) error {
	if err := calendariusmodels.ValidateRecurringRequestID(requestID); err != nil {
		return err
	}
	request := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)},
		HappeningID:  happeningID,
	}
	err := dal4calendarius.RunHappeningSpaceWorker(f.userContext(ctx, userID), request,
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			happening := params.Happening.Data
			if !params.Happening.Record.Exists() || happening.Type != dbo4calendarius.HappeningTypeRecurring {
				return contract4calendarius.ErrRecurringHappeningNotFound
			}
			if happening.Status != dbo4calendarius.HappeningStatusActive {
				return contract4calendarius.ErrRecurringHappeningClosed
			}
			return mutate(txCtx, tx, params)
		})
	return mapEventFacadeError(err)
}

// mutateOccurrence validates (slotID, localDate) as an original occurrence,
// loads its day record and, unless requestID was already applied to that
// occurrence, lets change edit the slot adjustment (never nil) before the day
// record is saved with requestID recorded.
func (f *RecurringScheduleFacade) mutateOccurrence(
	ctx context.Context,
	userID, spaceID, happeningID, slotID, localDate, requestID string,
	change func(slot *dbo4calendarius.HappeningSlot, loc *time.Location, original time.Time, adjustment *dbo4calendarius.SlotAdjustment, by string) error,
) error {
	if slotID == "" {
		return fmt.Errorf("%w: slotID is required", calendariusmodels.ErrInvalidRecurringRequest)
	}
	if _, err := time.Parse(time.DateOnly, localDate); err != nil {
		return fmt.Errorf("%w: localDate must be YYYY-MM-DD", calendariusmodels.ErrInvalidRecurringRequest)
	}
	return f.recurringHappeningWorker(ctx, userID, spaceID, happeningID, requestID,
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			slot := params.Happening.Data.GetSlot(slotID)
			if slot == nil {
				return contract4calendarius.ErrRecurringHappeningNotFound
			}
			loc, err := dbo4calendarius.SlotLocation(slot, nil)
			if err != nil {
				return err
			}
			original, ok := dbo4calendarius.WeeklyOccurrenceStart(slot, localDate, loc)
			if !ok {
				return contract4calendarius.ErrOccurrenceNotFound
			}
			day := dbo4calendarius.NewCalendarDayEntry(params.Space.ID, localDate)
			if err = tx.Get(txCtx, day.Record); err != nil && !dalrecord.IsNotFound(err) {
				return fmt.Errorf("failed to get calendar day record: %w", err)
			}
			if day.Data.HappeningAdjustments == nil {
				day.Data.HappeningAdjustments = make(map[string]*dbo4calendarius.HappeningAdjustment, 1)
			}
			happeningAdjustment := day.Data.HappeningAdjustments[happeningID]
			if happeningAdjustment == nil {
				happeningAdjustment = &dbo4calendarius.HappeningAdjustment{}
				day.Data.HappeningAdjustments[happeningID] = happeningAdjustment
			}
			if happeningAdjustment.Slots == nil {
				happeningAdjustment.Slots = make(map[string]*dbo4calendarius.SlotAdjustment, 1)
			}
			adjustment := happeningAdjustment.Slots[slotID]
			if adjustment == nil {
				adjustment = &dbo4calendarius.SlotAdjustment{}
				happeningAdjustment.Slots[slotID] = adjustment
			}
			if slices.Contains(adjustment.RequestIDs, requestID) {
				return nil // already applied to this occurrence: a late retry is a no-op
			}
			// Cancelling copies the slot into the day; rescheduling replaces the
			// day's adjustment with a moved copy of the slot. Either way the
			// occurrence's show roles may change (show_role_grants.go).
			// A replaced adjustment deletes the show-role keys stored on it, and
			// cancelling or reinstating the occurrence ends or restarts the show
			// for that date: both need the right to remove those roles.
			before := occurrenceRelated(slot, adjustment)
			previous, wasCancelled := adjustment.Adjustment, adjustment.Cancellation != nil
			beforeEnding := showEndingChanges(params.Happening.Data, slotID, localDate, &dbo4calendarius.SlotAdjustment{Adjustment: previous})
			if err = change(slot, loc, original, adjustment, params.UserID()); err != nil {
				return err
			}
			place := adjustmentPlace(slotID, localDate)
			changes := showRoleChangesBetween(place, before, occurrenceRelated(slot, adjustment))
			if previous != nil && adjustment.Adjustment != previous {
				changes = append(changes, droppedAdjustmentKeys(place, previous.Related, occurrenceRelated(slot, adjustment))...)
			}
			if wasCancelled != (adjustment.Cancellation != nil) {
				changes = append(changes, beforeEnding...)
			}
			if err = authorizeShowRoleChanges(txCtx, tx, params.Space, params.UserID(), params.Happening.Data, changes); err != nil {
				return err
			}
			adjustment.RequestIDs = calendariusmodels.AppendRequestID(adjustment.RequestIDs, requestID)
			if !slices.Contains(day.Data.HappeningIDs, happeningID) {
				day.Data.HappeningIDs = append(day.Data.HappeningIDs, happeningID)
			}
			if err = day.Data.Validate(); err != nil {
				return fmt.Errorf("calendar day record is not valid: %w", err)
			}
			if err = tx.Set(txCtx, day.Record); err != nil {
				return fmt.Errorf("failed to save calendar day record: %w", err)
			}
			return nil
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
	return f.mutateOccurrence(ctx, userID, spaceID, happeningID, slotID, localDate, requestID,
		func(slot *dbo4calendarius.HappeningSlot, _ *time.Location, _ time.Time, adjustment *dbo4calendarius.SlotAdjustment, by string) error {
			if adjustment.Adjustment == nil {
				// Same shape as the legacy cancel path: a same-slot copy carrying
				// the occurrence date, so existing readers keep working.
				copied := *slot
				copied.Start.Date = localDate
				adjustment.Adjustment = &copied
			}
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
	return f.mutateOccurrence(ctx, userID, spaceID, happeningID, slotID, localDate, requestID,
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
	return f.recurringHappeningWorker(ctx, userID, spaceID, happeningID, requestID,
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
	err := f.recurringHappeningWorker(ctx, userID, spaceID, happeningID, requestID,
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
	if err != nil && errors.Is(err, contract4calendarius.ErrRecurringHappeningClosed) {
		return nil // replay: already cancelled
	}
	return err
}

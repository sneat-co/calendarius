package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/strongo/validation"
)

var (
	ErrHappeningEditStale       = errors.New("this happening changed since you opened it")
	ErrHappeningEditUnavailable = errors.New("this happening cannot be edited here")
)

const (
	HappeningEditSingle = "single"
	HappeningEditSeries = "series"
)

// HappeningEditSchedule uses local Calendar dates and 24-hour times. The editor
// can change the range on an ordinary one-off in the Space time zone.
type HappeningEditSchedule struct {
	StartDate string `json:"startDate"`
	StartTime string `json:"startTime"`
	EndDate   string `json:"endDate"`
	EndTime   string `json:"endTime"`
}

type HappeningEditView struct {
	SpaceID          string                 `json:"spaceID"`
	HappeningID      string                 `json:"happeningID"`
	Title            string                 `json:"title"`
	Summary          string                 `json:"summary"`
	Description      string                 `json:"description"`
	Revision         string                 `json:"revision"`
	Scope            string                 `json:"scope"`
	CanEdit          bool                   `json:"canEdit"`
	CanReschedule    bool                   `json:"canReschedule"`
	Reason           string                 `json:"reason,omitempty"`
	RescheduleReason string                 `json:"rescheduleReason,omitempty"`
	Schedule         *HappeningEditSchedule `json:"schedule,omitempty"`
}

// HappeningEditRequest names only the fields to change. Scope must explicitly
// acknowledge that text changes on a recurring happening apply to its series.
type HappeningEditRequest struct {
	SpaceID     string                 `json:"spaceID"`
	HappeningID string                 `json:"happeningID"`
	Revision    string                 `json:"revision"`
	Scope       string                 `json:"scope"`
	Title       *string                `json:"title,omitempty"`
	Summary     *string                `json:"summary,omitempty"`
	Description *string                `json:"description,omitempty"`
	Schedule    *HappeningEditSchedule `json:"schedule,omitempty"`
}

func (request HappeningEditRequest) Validate() error {
	return validateHappeningEditTarget(request.SpaceID, request.HappeningID)
}

func GetHappeningEdit(ctx context.Context, userID, spaceID, happeningID string) (HappeningEditView, error) {
	return readHappeningEdit(ctx, userID, spaceID, happeningID, nil)
}

// PreviewHappeningEdit validates and projects the requested values on the same
// revision. It does not update the happening or create a review record.
func PreviewHappeningEdit(ctx context.Context, userID string, request HappeningEditRequest) (HappeningEditView, error) {
	return readHappeningEdit(ctx, userID, request.SpaceID, request.HappeningID, &request)
}

func readHappeningEdit(ctx context.Context, userID, spaceID, happeningID string, patch *HappeningEditRequest) (HappeningEditView, error) {
	var view HappeningEditView
	if err := validateHappeningEditTarget(spaceID, happeningID); err != nil {
		return view, err
	}
	err := readHappeningForEdit(ctx, userID, spaceID, happeningID,
		func(_ context.Context, _ dal.ReadTransaction, h *dbo4calendarius.HappeningDbo, space *dbo4spaceus.SpaceDbo) error {
			before, err := happeningEditView(spaceID, happeningID, h, space.InviteGate != "", moveFallback(agendaSpaceZone(space)))
			view = before
			if err != nil || patch == nil {
				return err
			}
			plan, err := planHappeningEdit(view, h, *patch)
			view = plan.preview
			return err
		})
	if err != nil {
		return HappeningEditView{}, err
	}
	return view, nil
}

func readHappeningForEdit(ctx context.Context, userID, spaceID, happeningID string,
	read func(context.Context, dal.ReadTransaction, *dbo4calendarius.HappeningDbo, *dbo4spaceus.SpaceDbo) error,
) error {
	if strings.TrimSpace(userID) == "" {
		return facade.ErrUnauthorized
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return err
	}
	space := coretypes.SpaceID(spaceID)
	return db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		worker := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(userID), space)
		if err := worker.RequireSpaceMember(ctx, tx); err != nil {
			return err
		}
		if worker.Space.Data.Status != dbmodels.StatusActive {
			return facade.ErrUnauthorized
		}
		entry := dbo4calendarius.NewHappeningEntry(space, happeningID)
		if err := tx.Get(ctx, entry.Record); err != nil {
			return err
		}
		return read(ctx, tx, entry.Data, worker.Space.Data)
	})
}

// SaveHappeningEdit rechecks the reviewed snapshot and uses the existing Calendar
// workers to update text and schedule in one transaction.
func SaveHappeningEdit(ctx context.Context, userID string, request HappeningEditRequest) (HappeningEditView, error) {
	var view HappeningEditView
	if err := request.Validate(); err != nil {
		return view, err
	}
	err := saveHappeningEditTx(ctx, userID, request.target(),
		func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			before, err := happeningEditView(request.SpaceID, request.HappeningID, params.Happening.Data, params.Space.Data.InviteGate != "", moveFallback(agendaSpaceZone(params.Space.Data)))
			if err != nil {
				return err
			}
			plan, err := planHappeningEdit(before, params.Happening.Data, request)
			if err != nil {
				return err
			}
			// Reuse the same updates as the existing Calendar routes on the
			// already loaded, authorized record.
			if plan.slot != nil {
				applyHappeningSlotUpdate(params, plan.slot.Slot.ID, &plan.slot.Slot.HappeningSlot)
				applySingleHappeningDateUpdates(params)
			}
			if request.Title != nil || request.Summary != nil || request.Description != nil {
				applyHappeningTextUpdates(params, plan.text)
			}
			view, err = happeningEditView(request.SpaceID, request.HappeningID, params.Happening.Data, params.Space.Data.InviteGate != "", moveFallback(agendaSpaceZone(params.Space.Data)))
			return err
		})
	if err != nil {
		return HappeningEditView{}, err
	}
	return view, nil
}

func saveHappeningEditTx(ctx context.Context, userID string, request dto4calendarius.HappeningRequest, save dal4calendarius.HappeningWorker) error {
	if strings.TrimSpace(userID) == "" {
		return facade.ErrUnauthorized
	}
	return dal4calendarius.RunHappeningSpaceWorker(facade.NewContextWithUserID(ctx, userID), request,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			if params.Space.Data.Status != dbmodels.StatusActive || !slices.Contains(params.Space.Data.UserIDs, userID) {
				return facade.ErrUnauthorized
			}
			if !params.Happening.Record.Exists() {
				return record.ErrRecordNotFound
			}
			return save(ctx, tx, params)
		})
}

func validateHappeningEditTarget(spaceID, happeningID string) error {
	if err := (entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(spaceID), IDs: []string{happeningID}}).Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}
	return nil
}

func (request HappeningEditRequest) target() dto4calendarius.HappeningRequest {
	return dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.SpaceID)},
		HappeningID:  request.HappeningID,
	}
}

func happeningEditView(spaceID, happeningID string, h *dbo4calendarius.HappeningDbo, gated bool, zone *time.Location) (HappeningEditView, error) {
	view := HappeningEditView{
		SpaceID: spaceID, HappeningID: happeningID,
		Title: h.Title, Summary: h.Summary, Description: h.Description,
		Scope: HappeningEditSingle,
	}
	if h.Type == dbo4calendarius.HappeningTypeRecurring {
		view.Scope = HappeningEditSeries
	}
	// Legacy workers do not all advance Version. Fingerprint the keyed snapshot
	// as read by both review and save so a concurrent legacy edit is detected.
	revision, err := happeningEditRevision(h)
	if err != nil {
		return HappeningEditView{}, err
	}
	view.Revision = revision
	switch {
	case gated:
		view.Reason = "Open the app that manages this Space to make changes."
	case h.Status != dbo4calendarius.HappeningStatusActive:
		view.Reason = "Only active happenings can be edited."
	case h.SourceLinkedDateTask != nil:
		view.Reason = "Open the source item to make changes."
	case h.Kind == dbo4calendarius.HappeningKindEvent || h.Kind == dbo4calendarius.HappeningKindBooking || h.Kind == dbo4calendarius.HappeningKindAvailability:
		view.Reason = "Open the app that manages this event or booking to make changes."
	case dal4calendarius.GuardManagedEntry(h) != nil:
		view.Reason = "Open the app that manages this happening to make changes."
	default:
		view.CanEdit = true
	}
	if view.Scope == HappeningEditSingle {
		_, slot := ordinaryEditSlot(h)
		view.Schedule, view.RescheduleReason = happeningEditSchedule(h, slot, zone)
		view.CanReschedule = view.CanEdit && view.RescheduleReason == ""
	}
	return view, nil
}

func happeningEditRevision(value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode happening revision: %w", err)
	}
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:]), nil
}

func happeningEditSchedule(h *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot, zone *time.Location) (*HappeningEditSchedule, string) {
	const incomplete = "A complete start and end are required to edit the schedule here."
	if slot == nil {
		if len(h.Slots) > 1 {
			return nil, "This happening has multiple time slots. Open a specific slot to edit its schedule."
		}
		return nil, incomplete
	}
	return oneOffEditSchedule(h, slot, false, zone)
}

const pricedTimingReason = "Schedule editing for priced happenings is unavailable here."
const zonedTimingReason = "This editor supports local start and end times in the Space time zone."
const invalidRangeReason = "Enter a complete date and time range with the end after the start."
const excessSpanReason = "This editor supports a single day or two consecutive dates."

func oneOffEditSchedule(h *dbo4calendarius.HappeningDbo, slot *dbo4calendarius.HappeningSlot, allowIncomplete bool, zone *time.Location) (*HappeningEditSchedule, string) {
	schedule := &HappeningEditSchedule{StartDate: slot.Start.Date, StartTime: slot.Start.Time, EndDate: slot.End.Date, EndTime: slot.End.Time}
	switch {
	case len(h.Prices) != 0 || slot.Pricing != nil:
		return schedule, pricedTimingReason
	case unsupportedEditorZone(slot, zone):
		return schedule, zonedTimingReason
	}
	if schedule.EndTime == "" && slot.DurationInMinutes > 0 {
		if slot.DurationInMinutes >= 2*24*60 {
			return schedule, excessSpanReason
		}
		if start, err := time.Parse(editScheduleDateTime, schedule.StartDate+"T"+schedule.StartTime); err == nil {
			end := start.Add(time.Duration(slot.DurationInMinutes) * time.Minute)
			schedule.EndDate, schedule.EndTime = end.Format(time.DateOnly), end.Format("15:04")
		}
	}
	if schedule.EndDate == "" {
		schedule.EndDate = schedule.StartDate
		start, startOK := dbo4calendarius.ClockMinutes(schedule.StartTime)
		end, endOK := dbo4calendarius.ClockMinutes(schedule.EndTime)
		if startOK && endOK && end < start && isAgendaDate(schedule.StartDate) {
			schedule.EndDate = addDays(schedule.StartDate, 1)
		}
	}
	if allowIncomplete {
		if isAgendaDate(schedule.StartDate) && isAgendaDate(schedule.EndDate) && schedule.EndDate > addDays(schedule.StartDate, 1) {
			return schedule, excessSpanReason
		}
		// The slot form can repair an invalid legacy range. The write still
		// requires valid dates, ordered times and an indexable span.
		return schedule, ""
	}
	if reason := schedule.restriction(); reason != invalidRangeReason {
		return schedule, reason
	}
	return schedule, "Open Change date or time for this slot to correct the time range."
}

func ordinaryEditSlot(h *dbo4calendarius.HappeningDbo) (string, *dbo4calendarius.HappeningSlot) {
	if h.Type == dbo4calendarius.HappeningTypeSingle && len(h.Slots) == 1 {
		for id, slot := range h.Slots {
			if slot != nil && slot.Repeats == dbo4calendarius.RepeatPeriodOnce {
				return id, slot
			}
		}
	}
	return "", nil
}

type happeningEditPlan struct {
	preview HappeningEditView
	text    dto4calendarius.UpdateHappeningRequest
	slot    *dto4calendarius.HappeningSlotRequest
}

func planHappeningEdit(before HappeningEditView, happening *dbo4calendarius.HappeningDbo, request HappeningEditRequest) (happeningEditPlan, error) {
	var plan happeningEditPlan
	if request.Revision == "" || request.Revision != before.Revision {
		return plan, ErrHappeningEditStale
	}
	if !before.CanEdit || (request.Schedule != nil && !before.CanReschedule) {
		return plan, ErrHappeningEditUnavailable
	}
	if request.Scope != before.Scope {
		return plan, validation.NewErrBadRequestFieldValue("scope", "choose one happening or explicitly choose the entire series")
	}
	if request.Title != nil && strings.TrimSpace(*request.Title) == "" {
		return plan, validation.NewErrBadRequestFieldValue("title", "must not be empty")
	}
	plan.text = dto4calendarius.UpdateHappeningRequest{HappeningRequest: request.target(), Title: request.Title, Summary: request.Summary, Description: request.Description}
	if err := plan.text.Validate(); err != nil {
		return plan, err
	}
	plan.preview = before
	if request.Title != nil {
		plan.preview.Title = *request.Title
	}
	if request.Summary != nil {
		plan.preview.Summary = *request.Summary
	}
	if request.Description != nil {
		plan.preview.Description = *request.Description
	}
	if request.Schedule != nil && *request.Schedule != *before.Schedule {
		id, slot := ordinaryEditSlot(happening)
		updated, err := request.Schedule.apply(*slot)
		if err != nil {
			return happeningEditPlan{}, err
		}
		plan.slot = &dto4calendarius.HappeningSlotRequest{
			HappeningRequest: request.target(),
			Slot:             dto4calendarius.HappeningSlotWithID{ID: id, HappeningSlot: updated},
		}
		if err = plan.slot.Validate(); err != nil {
			return happeningEditPlan{}, err
		}
		if err = refuseSlotShowRoles("slot "+id, updated.Related); err != nil {
			return happeningEditPlan{}, err
		}
		plan.preview.Schedule = request.Schedule
	}
	return plan, nil
}

const editScheduleDateTime = "2006-01-02T15:04"

func (s HappeningEditSchedule) restriction() string {
	_, reason := s.span()
	return reason
}

func (s HappeningEditSchedule) span() (int, string) {
	start, startErr := time.Parse(editScheduleDateTime, s.StartDate+"T"+s.StartTime)
	end, endErr := time.Parse(editScheduleDateTime, s.EndDate+"T"+s.EndTime)
	if startErr != nil || endErr != nil || !end.After(start) {
		return 0, invalidRangeReason
	}
	// The date index stores the start and end dates.
	if s.EndDate > start.AddDate(0, 0, 1).Format(time.DateOnly) {
		return 0, excessSpanReason
	}
	return int(end.Sub(start) / time.Minute), ""
}

func (s HappeningEditSchedule) apply(slot dbo4calendarius.HappeningSlot) (dbo4calendarius.HappeningSlot, error) {
	minutes, reason := s.span()
	if reason != "" {
		return slot, validation.NewErrBadRequestFieldValue("schedule", reason)
	}
	slot.Start = dbo4calendarius.DateTime{Date: s.StartDate, Time: s.StartTime}
	slot.End = dbo4calendarius.DateTime{Date: s.EndDate, Time: s.EndTime}
	if slot.TimeZone != "" {
		// Editing a zoned one-off must round trip both local clocks.
		// A wall-clock interval can disappear or shrink over a DST gap.
		zone := moveFallback(slot.TimeZone)
		if zone == nil {
			return slot, validation.NewErrBadRequestFieldValue("schedule", zonedTimingReason)
		}
		start, _ := agendaInstant(s.StartDate, s.StartTime, "", zone)
		end, _ := agendaInstant(s.EndDate, s.EndTime, "", zone)
		if start.In(zone).Format(editScheduleDateTime) != s.StartDate+"T"+s.StartTime ||
			end.In(zone).Format(editScheduleDateTime) != s.EndDate+"T"+s.EndTime || !end.After(start) {
			return slot, validation.NewErrBadRequestFieldValue("schedule", "choose valid times across the clock change")
		}
		minutes = int(end.Sub(start) / time.Minute)
	}
	if slot.DurationInMinutes > 0 {
		slot.DurationInMinutes = minutes
	}
	return slot, nil
}

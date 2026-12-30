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
// can change the range on an ordinary one-off without a timezone override.
type HappeningEditSchedule struct {
	StartDate string `json:"startDate"`
	StartTime string `json:"startTime"`
	EndDate   string `json:"endDate"`
	EndTime   string `json:"endTime"`
}

type HappeningEditView struct {
	SpaceID       string                 `json:"spaceID"`
	HappeningID   string                 `json:"happeningID"`
	Title         string                 `json:"title"`
	Summary       string                 `json:"summary"`
	Description   string                 `json:"description"`
	Revision      string                 `json:"revision"`
	Scope         string                 `json:"scope"`
	CanEdit       bool                   `json:"canEdit"`
	CanReschedule bool                   `json:"canReschedule"`
	Reason        string                 `json:"reason,omitempty"`
	Schedule      *HappeningEditSchedule `json:"schedule,omitempty"`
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
	if strings.TrimSpace(userID) == "" {
		return view, facade.ErrUnauthorized
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return view, err
	}
	space := coretypes.SpaceID(spaceID)
	err = db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		worker := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(userID), space)
		if e := worker.RequireSpaceMember(ctx, tx); e != nil {
			return e
		}
		if worker.Space.Data.Status != dbmodels.StatusActive {
			return facade.ErrUnauthorized
		}
		entry := dbo4calendarius.NewHappeningEntry(space, happeningID)
		if e := tx.Get(ctx, entry.Record); e != nil {
			return e
		}
		view, err = happeningEditView(spaceID, happeningID, entry.Data, worker.Space.Data.InviteGate != "")
		if err != nil || patch == nil {
			return err
		}
		plan, e := planHappeningEdit(view, entry.Data, *patch)
		view = plan.preview
		return e
	})
	if err != nil {
		return HappeningEditView{}, err
	}
	return view, nil
}

// SaveHappeningEdit rechecks the reviewed snapshot and uses the existing Calendar
// workers to update text and schedule in one transaction.
func SaveHappeningEdit(ctx context.Context, userID string, request HappeningEditRequest) (HappeningEditView, error) {
	var view HappeningEditView
	if err := request.Validate(); err != nil {
		return view, err
	}
	if strings.TrimSpace(userID) == "" {
		return view, facade.ErrUnauthorized
	}
	err := dal4calendarius.RunHappeningSpaceWorker(facade.NewContextWithUserID(ctx, userID), request.target(),
		func(_ facade.ContextWithUser, _ dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			if params.Space.Data.Status != dbmodels.StatusActive || !slices.Contains(params.Space.Data.UserIDs, userID) {
				return facade.ErrUnauthorized
			}
			if !params.Happening.Record.Exists() {
				return record.ErrRecordNotFound
			}
			before, err := happeningEditView(request.SpaceID, request.HappeningID, params.Happening.Data, false)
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
			view, err = happeningEditView(request.SpaceID, request.HappeningID, params.Happening.Data, false)
			return err
		})
	if err != nil {
		return HappeningEditView{}, err
	}
	return view, nil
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

func happeningEditView(spaceID, happeningID string, h *dbo4calendarius.HappeningDbo, gated bool) (HappeningEditView, error) {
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
	payload, err := json.Marshal(h)
	if err != nil {
		return HappeningEditView{}, fmt.Errorf("encode happening revision: %w", err)
	}
	hash := sha256.Sum256(payload)
	view.Revision = hex.EncodeToString(hash[:])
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
	_, slot := ordinaryEditSlot(h)
	if slot != nil {
		endDate := slot.End.Date
		if endDate == "" {
			endDate = slot.Start.Date
		}
		view.Schedule = &HappeningEditSchedule{StartDate: slot.Start.Date, StartTime: slot.Start.Time, EndDate: endDate, EndTime: slot.End.Time}
		view.CanReschedule = view.CanEdit && len(h.Prices) == 0 && slot.Pricing == nil && slot.TimeZone == "" && slot.UTCOffset == "" && slot.EndUTCOffset == "" && slot.DurationInMinutes == 0
	}
	return view, nil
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

func (s HappeningEditSchedule) apply(slot dbo4calendarius.HappeningSlot) (dbo4calendarius.HappeningSlot, error) {
	const dateTime = "2006-01-02T15:04"
	start, startErr := time.Parse(dateTime, s.StartDate+"T"+s.StartTime)
	end, endErr := time.Parse(dateTime, s.EndDate+"T"+s.EndTime)
	if startErr != nil || endErr != nil || !end.After(start) {
		return slot, validation.NewErrBadRequestFieldValue("schedule", "enter a valid date and time with the end after the start")
	}
	slot.Start = dbo4calendarius.DateTime{Date: s.StartDate, Time: s.StartTime}
	slot.End = dbo4calendarius.DateTime{Date: s.EndDate, Time: s.EndTime}
	return slot, nil
}

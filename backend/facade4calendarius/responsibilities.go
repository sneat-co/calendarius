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
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	dal4spaceus "github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/strongoapp/with"
)

const responsibilitySlotID = "weekly"

type ScheduledResponsibilitiesFacade struct{ db dal.DB }

func NewScheduledResponsibilitiesFacade(db dal.DB) *ScheduledResponsibilitiesFacade {
	if db == nil {
		panic("ScheduledResponsibilitiesFacade requires a database")
	}
	return &ScheduledResponsibilitiesFacade{db: db}
}

type contactusSpaceProjection struct {
	briefs4contactus.WithSingleSpaceContactsWithoutContactIDs[*briefs4contactus.ContactBrief]
}

func (v *ScheduledResponsibilitiesFacade) CreateScheduledResponsibility(ctx context.Context, userID, spaceID string, request calendariusmodels.CreateScheduledResponsibilityRequest) (result calendariusmodels.ScheduledResponsibilityMutation, err error) {
	if err = request.Validate(); err != nil {
		return result, fmt.Errorf("%w: %v", contract4calendarius.ErrResponsibilityInvalid, err)
	}
	if request.HappeningFields != nil {
		if err = dal4calendarius.RefuseManagedExtKeys(request.HappeningFields.Ext); err != nil {
			return result, fmt.Errorf("%w: %w", contract4calendarius.ErrResponsibilityInvalid, err)
		}
	}
	fingerprint := responsibilityFingerprint("create", request)
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(v.userContext(ctx, userID), space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
			return err
		}
		// The runner checks membership only before the transaction: check it again here.
		if err := params.GetRecords(txCtx, tx); err != nil {
			return err
		}
		receiptID := responsibilityReceiptID(userID, request.RequestID)
		receipt := new(dbo4calendarius.ResponsibilityReceiptDbo)
		receiptRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityReceiptKey(space, receiptID), receipt)
		if loadErr := tx.Get(txCtx, receiptRecord); loadErr == nil {
			if receipt.Operation != "create" || receipt.Fingerprint != fingerprint {
				return contract4calendarius.ErrResponsibilityRequestConflict
			}
			dbo, loadErr := loadResponsibility(txCtx, tx, space, receipt.HappeningID)
			if loadErr != nil {
				return loadErr
			}
			result = calendariusmodels.ScheduledResponsibilityMutation{Responsibility: projectResponsibility(receipt.HappeningID, dbo), Disposition: calendariusmodels.ResponsibilityReused}
			return nil
		} else if !dalrecord.IsNotFound(loadErr) {
			return loadErr
		}
		contacts, loadErr := loadActiveMemberContacts(txCtx, tx, space, params.Space.Data.UserIDs)
		if loadErr != nil {
			return loadErr
		}
		if err := validateRoster(request.Spec.Assignment.RosterContactIDs, contacts); err != nil {
			return err
		}
		ext, related, err := responsibilityHappeningFields(space, request.HappeningFields)
		if err != nil {
			return err
		}
		happeningID := responsibilityHappeningID(userID, spaceID, request.RequestID)
		duration := request.Spec.DurationMinutes
		if duration == 0 {
			duration = 60
		}
		startClock, _ := time.Parse("15:04", request.Spec.StartTime)
		endClock := startClock.Add(time.Duration(duration) * time.Minute)
		slot := &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: request.Spec.FirstDate, Time: request.Spec.StartTime}, End: dbo4calendarius.DateTime{Time: endClock.Format("15:04")}, DurationInMinutes: duration, TimeZone: request.Spec.TimeZone}, Repeats: dbo4calendarius.RepeatPeriodWeekly, Weekdays: []dbo4calendarius.WeekdayCode{request.Spec.Weekday}}}
		now := params.Started.UTC().Truncate(time.Microsecond)
		dbo := &dbo4calendarius.HappeningDbo{HappeningBase: dbo4calendarius.HappeningBase{Type: dbo4calendarius.HappeningTypeRecurring, Kind: dbo4calendarius.HappeningKindTask, Status: dbo4calendarius.HappeningStatusActive, Title: request.Spec.Title, Slots: map[string]*dbo4calendarius.HappeningSlot{responsibilitySlotID: slot}, Responsibility: &request.Spec, Ext: ext}, WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{WithRelated: dbo4linkage.WithRelated{Related: related}}, Description: request.Spec.Description, CreatedFields: with.CreatedFields{CreatedByField: with.CreatedByField{CreatedBy: userID}, CreatedAtField: with.CreatedAtField{CreatedAt: now}}}
		dbo.UserIDs = append([]string(nil), params.Space.Data.UserIDs...)
		_ = dbo4linkage.UpdateRelatedIDs(space, &dbo.WithRelated, &dbo.WithRelatedIDs)
		_ = dbo.Validate()
		if err := tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(space, happeningID), dbo)); err != nil {
			return err
		}
		if params.SpaceModuleEntry.Data.RecurringHappenings == nil {
			params.SpaceModuleEntry.Data.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{}
		}
		params.SpaceModuleEntry.Record.MarkAsChanged()
		brief := dbo4calendarius.NewCalendarHappeningBriefFromDbo(dbo)
		params.SpaceModuleEntry.Data.RecurringHappenings[happeningID] = brief
		params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, happeningID}, brief))
		result = calendariusmodels.ScheduledResponsibilityMutation{Responsibility: projectResponsibility(happeningID, dbo), Disposition: calendariusmodels.ResponsibilityCreated}
		receipt = &dbo4calendarius.ResponsibilityReceiptDbo{PrincipalID: userID, SpaceID: spaceID, RequestID: request.RequestID, Operation: "create", Fingerprint: fingerprint, HappeningID: happeningID, CreatedAt: now}
		return tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityReceiptKey(space, receiptID), receipt))
	})
	if err != nil {
		return calendariusmodels.ScheduledResponsibilityMutation{}, mapResponsibilityError(err)
	}
	return result, nil
}

func responsibilityHappeningFields(space coretypes.SpaceID, fields *calendariusmodels.ResponsibilityHappeningFields) (map[coretypes.ExtID]any, dbo4linkage.RelatedModules, error) {
	if fields == nil {
		return nil, nil, nil
	}
	ext := make(map[coretypes.ExtID]any, len(fields.Ext))
	for id, payload := range fields.Ext {
		var object map[string]any
		_ = json.Unmarshal(payload, &object)
		ext[coretypes.ExtID(id)] = object
	}
	var related dbo4linkage.RelatedModules
	if len(fields.Related) > 0 {
		_ = json.Unmarshal(fields.Related, &related)
		if err := facade4linkage.ValidateCallerSuppliedRelatedRefs(space, related); err != nil {
			return nil, nil, fmt.Errorf("%w: %v", contract4calendarius.ErrResponsibilityInvalid, err)
		}
		// A scheduled responsibility is no grant: it may not carry a show role.
		if err := refuseShowRolesInRelated(related); err != nil {
			return nil, nil, fmt.Errorf("%w: %v", contract4calendarius.ErrResponsibilityInvalid, err)
		}
	}
	return ext, related, nil
}

func (v *ScheduledResponsibilitiesFacade) ListResponsibilityOccurrences(ctx context.Context, userID, spaceID, happeningID string, from, to time.Time) (result []calendariusmodels.ResponsibilityOccurrence, err error) {
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return nil, fmt.Errorf("%w: occurrence window must be positive and at most 366 days", contract4calendarius.ErrResponsibilityInvalid)
	}
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunSpaceWorkerWithUserContext(v.userContext(ctx, userID), space, func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.SpaceWorkerParams) error {
		result = result[:0]
		// Refuse a non-member before reading anything but the Space record.
		if err := params.AuthorizeSpaceAccess(txCtx, tx); err != nil {
			return err
		}
		dbo, err := loadResponsibility(txCtx, tx, space, happeningID)
		if err != nil {
			return err
		}
		contacts, err := loadActiveMemberContacts(txCtx, tx, space, params.Space.Data.UserIDs)
		if err != nil {
			return err
		}
		location, _ := time.LoadLocation(dbo.Responsibility.TimeZone)
		expanded := dbo4calendarius.Occurrences(dbo.Slots, &dbo.Adjustments, from, to, location)
		for _, occ := range expanded {
			ref := occurrenceRef(happeningID, occ, location)
			assigned := assignedContact(*dbo.Responsibility, ref.Date)
			completion, err := loadCompletion(txCtx, tx, space, ref.Key())
			if err != nil {
				return err
			}
			_, active := contacts[assigned]
			result = append(result, calendariusmodels.ResponsibilityOccurrence{Ref: ref, AssignedContactID: assigned, NeedsReassignment: !active, Completion: completion})
		}
		return nil
	})
	if err != nil {
		return nil, mapResponsibilityError(err)
	}
	return result, nil
}

func (v *ScheduledResponsibilitiesFacade) CompleteResponsibilityOccurrence(ctx context.Context, userID, spaceID string, request calendariusmodels.CompleteResponsibilityOccurrenceRequest) (result calendariusmodels.ResponsibilityCompletionMutation, err error) {
	if err = request.Validate(); err != nil {
		return result, fmt.Errorf("%w: %v", contract4calendarius.ErrResponsibilityInvalid, err)
	}
	fingerprint := responsibilityFingerprint("complete", request)
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(v.userContext(ctx, userID), space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
			return err
		}
		// The runner checks membership only before the transaction: check it again here.
		if err := params.GetRecords(txCtx, tx); err != nil {
			return err
		}
		receiptID := responsibilityReceiptID(userID, request.RequestID)
		receipt := new(dbo4calendarius.ResponsibilityReceiptDbo)
		rr := dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityReceiptKey(space, receiptID), receipt)
		if loadErr := tx.Get(txCtx, rr); loadErr == nil {
			if receipt.Operation != "complete" || receipt.Fingerprint != fingerprint {
				return contract4calendarius.ErrResponsibilityRequestConflict
			}
			if receipt.Completion == nil {
				return fmt.Errorf("corrupt responsibility completion receipt %q", receiptID)
			}
			result = calendariusmodels.ResponsibilityCompletionMutation{Completion: *receipt.Completion, Disposition: calendariusmodels.ResponsibilityReused}
			return nil
		} else if !dalrecord.IsNotFound(loadErr) {
			return loadErr
		}
		dbo, loadErr := loadResponsibility(txCtx, tx, space, request.Ref.HappeningID)
		if loadErr != nil {
			return loadErr
		}
		canonical, loadErr := canonicalOccurrenceRef(request.Ref.HappeningID, dbo, request.Ref.Date)
		if loadErr != nil {
			return loadErr
		}
		if request.Ref.SlotID != canonical.SlotID || !request.Ref.Start.Equal(canonical.Start) || !request.Ref.End.Equal(canonical.End) {
			return fmt.Errorf("%w: occurrence reference does not match the canonical schedule", contract4calendarius.ErrResponsibilityInvalid)
		}
		assigned := assignedContact(*dbo.Responsibility, canonical.Date)
		contacts, loadErr := loadActiveMemberContacts(txCtx, tx, space, params.Space.Data.UserIDs)
		if loadErr != nil {
			return loadErr
		}
		if _, ok := contacts[assigned]; !ok {
			return fmt.Errorf("%w: assigned contact needs reassignment", contract4calendarius.ErrResponsibilityInvalid)
		}
		completion, loadErr := loadCompletion(txCtx, tx, space, canonical.Key())
		if loadErr != nil {
			return loadErr
		}
		if completion != nil {
			result = calendariusmodels.ResponsibilityCompletionMutation{Completion: *completion, Disposition: calendariusmodels.ResponsibilityUnchanged}
		} else {
			completion = &calendariusmodels.ResponsibilityCompletion{OccurrenceKey: canonical.Key(), HappeningID: canonical.HappeningID, SlotID: canonical.SlotID, Date: canonical.Date, AssignedContactID: assigned, CompletedBy: userID, CompletedAt: params.Started.UTC().Truncate(time.Microsecond)}
			if err := tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityCompletionKey(space, canonical.Key()), &dbo4calendarius.ResponsibilityCompletionDbo{ResponsibilityCompletion: *completion})); err != nil {
				return err
			}
			result = calendariusmodels.ResponsibilityCompletionMutation{Completion: *completion, Disposition: calendariusmodels.ResponsibilityCompleted}
		}
		receipt = &dbo4calendarius.ResponsibilityReceiptDbo{PrincipalID: userID, SpaceID: spaceID, RequestID: request.RequestID, Operation: "complete", Fingerprint: fingerprint, HappeningID: canonical.HappeningID, Completion: &result.Completion, CreatedAt: params.Started.UTC().Truncate(time.Microsecond)}
		return tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityReceiptKey(space, receiptID), receipt))
	})
	if err != nil {
		return calendariusmodels.ResponsibilityCompletionMutation{}, mapResponsibilityError(err)
	}
	return result, nil
}

func (v *ScheduledResponsibilitiesFacade) userContext(ctx context.Context, userID string) facade.ContextWithUser {
	return facade.NewContextWithUserID(facade.WithSneatDB(ctx, v.db), userID)
}
func projectResponsibility(id string, dbo *dbo4calendarius.HappeningDbo) calendariusmodels.ScheduledResponsibility {
	return calendariusmodels.ScheduledResponsibility{ID: id, Spec: *dbo.Responsibility}
}
func loadResponsibility(ctx context.Context, tx dal.ReadSession, space coretypes.SpaceID, id string) (*dbo4calendarius.HappeningDbo, error) {
	dbo := new(dbo4calendarius.HappeningDbo)
	r := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(space, id), dbo)
	if err := tx.Get(ctx, r); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, contract4calendarius.ErrResponsibilityNotFound
		}
		return nil, err
	}
	if dbo.Responsibility == nil || dbo.Kind != dbo4calendarius.HappeningKindTask || dbo.Status != dbo4calendarius.HappeningStatusActive {
		return nil, contract4calendarius.ErrResponsibilityNotFound
	}
	return dbo, nil
}
func loadActiveMemberContacts(ctx context.Context, tx dal.ReadSession, space coretypes.SpaceID, userIDs []string) (map[string]*briefs4contactus.ContactBrief, error) {
	data := new(contactusSpaceProjection)
	r := dalrecord.NewRecordWithData(coretypes.NewSpaceModuleKey(space, const4contactus.ExtensionID), data)
	if err := tx.Get(ctx, r); err != nil {
		return nil, fmt.Errorf("load active household contacts: %w", err)
	}
	result := map[string]*briefs4contactus.ContactBrief{}
	for id, b := range data.Contacts {
		if b != nil && b.HasRole(const4contactus.SpaceMemberRoleMember) && b.UserID != "" && slices.Contains(userIDs, b.UserID) {
			result[id] = b
		}
	}
	return result, nil
}
func validateRoster(ids []string, contacts map[string]*briefs4contactus.ContactBrief) error {
	for _, id := range ids {
		if _, ok := contacts[id]; !ok {
			return fmt.Errorf("%w: roster contact %q is not an active household member", contract4calendarius.ErrResponsibilityInvalid, id)
		}
	}
	return nil
}
func assignedContact(spec calendariusmodels.ScheduledResponsibilitySpec, date string) string {
	if spec.Assignment.Mode == calendariusmodels.ResponsibilityAssignmentFixed {
		return spec.Assignment.RosterContactIDs[0]
	}
	first, _ := time.Parse(time.DateOnly, spec.FirstDate)
	current, _ := time.Parse(time.DateOnly, date)
	ordinal := int(current.Sub(first).Hours() / 24 / 7)
	if ordinal < 0 {
		return ""
	}
	return spec.Assignment.RosterContactIDs[ordinal%len(spec.Assignment.RosterContactIDs)]
}
func canonicalOccurrenceRef(id string, dbo *dbo4calendarius.HappeningDbo, date string) (calendariusmodels.ResponsibilityOccurrenceRef, error) {
	first, _ := time.Parse(time.DateOnly, dbo.Responsibility.FirstDate)
	current, err := time.Parse(time.DateOnly, date)
	if err != nil || current.Before(first) {
		return calendariusmodels.ResponsibilityOccurrenceRef{}, fmt.Errorf("%w: date is not a scheduled occurrence", contract4calendarius.ErrResponsibilityInvalid)
	}
	loc, _ := time.LoadLocation(dbo.Responsibility.TimeZone)
	dayStart := time.Date(current.Year(), current.Month(), current.Day(), 0, 0, 0, 0, loc)
	for _, occurrence := range dbo4calendarius.Occurrences(dbo.Slots, &dbo.Adjustments, dayStart, dayStart.AddDate(0, 0, 1), loc) {
		if occurrence.SlotID == responsibilitySlotID {
			return occurrenceRef(id, occurrence, loc), nil
		}
	}
	return calendariusmodels.ResponsibilityOccurrenceRef{}, fmt.Errorf("%w: occurrence is absent or cancelled", contract4calendarius.ErrResponsibilityInvalid)
}
func occurrenceRef(id string, occ dbo4calendarius.OccurrenceInfo, loc *time.Location) calendariusmodels.ResponsibilityOccurrenceRef {
	return calendariusmodels.ResponsibilityOccurrenceRef{HappeningID: id, SlotID: occ.SlotID, Date: occ.Start.In(loc).Format(time.DateOnly), Start: occ.Start, End: occ.End}
}
func loadCompletion(ctx context.Context, tx dal.ReadSession, space coretypes.SpaceID, key string) (*calendariusmodels.ResponsibilityCompletion, error) {
	dbo := new(dbo4calendarius.ResponsibilityCompletionDbo)
	r := dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityCompletionKey(space, key), dbo)
	if err := tx.Get(ctx, r); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	v := dbo.ResponsibilityCompletion
	return &v, nil
}
func responsibilityFingerprint(operation string, value any) string {
	b, _ := json.Marshal(struct {
		Operation string `json:"operation"`
		Value     any    `json:"value"`
	}{operation, value})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func responsibilityReceiptID(userID, requestID string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + requestID))
	return hex.EncodeToString(sum[:])
}
func responsibilityHappeningID(userID, spaceID, requestID string) string {
	return "rsp_" + responsibilityReceiptID(userID, spaceID+"\x00"+requestID)[:24]
}
func mapResponsibilityError(err error) error {
	if errors.Is(err, facade.ErrUnauthorized) || errors.Is(err, facade.ErrUnauthenticated) {
		return fmt.Errorf("%w: %v", contract4calendarius.ErrResponsibilityUnauthorized, err)
	}
	return err
}

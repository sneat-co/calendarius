package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// EventHappeningsFacade implements the public ext-calendarius Event contract
// over the one canonical Calendarius Happening store.
type EventHappeningsFacade struct {
	db dal.DB
}

func NewEventHappeningsFacade(db dal.DB) *EventHappeningsFacade {
	if db == nil {
		panic("EventHappeningsFacade requires a DAL database")
	}
	return &EventHappeningsFacade{db: db}
}

func (v *EventHappeningsFacade) CreateEventHappening(
	ctx context.Context,
	userID, spaceID string,
	request calendariusmodels.CreateEventHappeningRequest,
) (result calendariusmodels.EventHappeningMutation, err error) {
	scope := calendariusmodels.EventHappeningRequestScope{PrincipalID: userID, SpaceID: spaceID, RequestID: request.RequestID}
	if err = scope.Validate(); err != nil {
		return result, invalidEventHappening(err)
	}
	if err = request.Validate(); err != nil {
		return result, invalidEventHappening(err)
	}
	fingerprint, _ := request.Fingerprint()
	space := coretypes.SpaceID(spaceID)
	userCtx := v.userContext(ctx, userID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(
		userCtx, space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
			if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
				return err
			}
			// The runner checks membership only before the transaction: check it again here.
			if err := params.GetRecords(txCtx, tx); err != nil {
				return err
			}
			receipt, err := loadEventMutationReceipt(txCtx, tx, scope)
			if err != nil {
				return err
			}
			if replay, replayErr := replayEventMutation(receipt, scope, calendariusmodels.EventHappeningOperationCreate, "", fingerprint); replay != nil || replayErr != nil {
				if replay != nil {
					result = *replay
				}
				return replayErr
			}

			happeningID := deterministicEventHappeningID(scope)
			if err = ensureEventHappeningAbsent(txCtx, tx, space, happeningID); err != nil {
				return err
			}
			now := params.Started.UTC().Truncate(time.Microsecond)
			auditID := eventScopeHash("audit", scope)
			if err = ensureEventAuditAbsent(txCtx, tx, space, auditID); err != nil {
				return err
			}
			audit := newEventAudit(scope, calendariusmodels.EventHappeningOperationCreate, happeningID, now)
			_ = audit.Validate()
			dbo := &dbo4calendarius.HappeningDbo{
				Version:        1,
				ParticipantIDs: append([]string(nil), request.Participants...),
			}
			dbo.Status = dbo4calendarius.HappeningStatusActive
			dbo.CreatedBy = userID
			dbo.CreatedAt = now
			dbo.UserIDs = append([]string(nil), params.Space.Data.UserIDs...)
			dbo.RelatedIDs = []string{dbo4linkage.NoRelatedID}
			dbo.WithHappeningPrices = eventPricesDbo(request.Prices)
			_ = dbo.ApplyEventHappeningPlan(request.EffectiveType(), request.Recurrence, request.Spec)

			overrides := eventHappeningOverride{happeningID: dbo}
			var hierarchyReplay *dbo4calendarius.HierarchyAttachmentReceiptDbo
			var parentID string
			if request.ParentHappeningID != "" {
				parentID = request.ParentHappeningID
				parent, loadErr := loadEventHappeningDbo(txCtx, tx, space, parentID)
				if loadErr != nil {
					return loadErr
				}
				// Attaching a child changes the parent's relationships and
				// version: a managed show is changed in its product only.
				if err = dal4calendarius.GuardManagedEntry(parent); err != nil {
					return err
				}
				if parent.Kind != dbo4calendarius.HappeningKindEvent ||
					(parent.Type != dbo4calendarius.HappeningTypeSingle && parent.Type != dbo4calendarius.HappeningTypeRecurring) {
					return contract4calendarius.ErrEventHappeningNotFound
				}
				if parent.Status != dbo4calendarius.HappeningStatusActive {
					return contract4calendarius.ErrEventHappeningClosed
				}
				if _, projectionErr := eventHappeningProjection(txCtx, tx, space, parentID, parent, nil); projectionErr != nil {
					return projectionErr
				}
				if parent.Version != request.ExpectedParentVersion {
					return contract4calendarius.ErrEventHappeningVersionConflict
				}
				dbo.Version = 0 // the hierarchy CAS creates the child at revision 1
				overrides[parentID] = parent
				hierarchyRequestID := eventScopeHash("hierarchy", scope)
				command, _ := eventHierarchyCommand(space, parentID, happeningID, hierarchyRequestID, request.ExpectedParentVersion)
				adapter := &eventHierarchyAdapter{
					spaceID: space, actorID: userID, directParent: parentID, dbos: overrides,
					updated: make(map[string]struct{}), auditID: auditID, audit: audit,
				}
				hierarchyFacade := facade4linkage.NewHierarchyAttachmentFacade(adapter)
				if _, err = hierarchyFacade.ApplyTx(txCtx, tx, command); err != nil {
					return mapHierarchyAttachmentError(err)
				}
				hierarchyReplay = adapter.replay
				if parent.Type == dbo4calendarius.HappeningTypeRecurring {
					syncRecurringEventBrief(params, parentID, parent)
				}
			}

			_ = dbo.Validate()
			if dbo.Type == dbo4calendarius.HappeningTypeRecurring {
				syncRecurringEventBrief(params, happeningID, dbo)
			}
			if err = params.SpaceModuleEntry.Data.Validate(); err != nil {
				return fmt.Errorf("invalid Calendarius Space projection: %w", err)
			}
			event, _ := eventHappeningProjection(txCtx, tx, space, happeningID, dbo, overrides)
			result = calendariusmodels.EventHappeningMutation{Event: event, Disposition: calendariusmodels.EventHappeningCreated}
			receipt = &dbo4calendarius.EventHappeningReceiptDbo{
				PrincipalID: userID, SpaceID: spaceID, RequestID: request.RequestID,
				Operation: calendariusmodels.EventHappeningOperationCreate, TargetHappeningID: happeningID,
				Fingerprint: fingerprint, OriginalMutation: result.WithoutParticipants(), AuditID: auditID, CreatedAt: now,
			}
			_ = receipt.Validate()

			if err = dal4calendarius.WriteSingleCalendarChange(txCtx, tx, params, space, happeningID,
				dbo4calendarius.SingleCalendarProjection{}, dbo4calendarius.ProjectSingleCalendar(space, dbo)); err != nil {
				return err
			}

			if parentID != "" {
				if err = tx.Set(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(space, parentID), overrides[parentID])); err != nil {
					return fmt.Errorf("persist hierarchy parent: %w", err)
				}
			}
			if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(space, happeningID), dbo)); err != nil {
				return fmt.Errorf("persist Event Happening: %w", err)
			}
			if hierarchyReplay != nil {
				if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(
					dbo4calendarius.NewHierarchyAttachmentReceiptKey(space, hierarchyReplay.RequestID), hierarchyReplay,
				)); err != nil {
					return fmt.Errorf("persist hierarchy replay: %w", err)
				}
			}
			if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewEventHappeningAuditKey(space, auditID), audit)); err != nil {
				return fmt.Errorf("persist Event audit: %w", err)
			}
			if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(
				dbo4calendarius.NewEventHappeningReceiptKey(space, eventScopeHash("receipt", scope)), receipt,
			)); err != nil {
				return fmt.Errorf("persist Event receipt: %w", err)
			}
			return nil
		},
	)
	if err != nil {
		return calendariusmodels.EventHappeningMutation{}, mapEventFacadeError(err)
	}
	return result, nil
}

func (v *EventHappeningsFacade) GetEventHappening(
	ctx context.Context,
	userID, spaceID, happeningID string,
) (result calendariusmodels.EventHappening, err error) {
	if err = (calendariusmodels.EventHappeningAccessScope{PrincipalID: userID, SpaceID: spaceID}).Validate(); err != nil {
		return result, invalidEventHappening(err)
	}
	if err = calendariusmodels.ValidateEventHappeningID(happeningID); err != nil {
		return result, invalidEventHappening(err)
	}
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunSpaceWorkerWithUserContext(v.userContext(ctx, userID), space,
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.SpaceWorkerParams) error {
			if err := params.GetRecords(txCtx, tx); err != nil {
				return err
			}
			dbo, loadErr := loadEventHappeningDbo(txCtx, tx, space, happeningID)
			if loadErr != nil {
				return loadErr
			}
			result, loadErr = eventHappeningProjection(txCtx, tx, space, happeningID, dbo, nil)
			return loadErr
		})
	if err != nil {
		return calendariusmodels.EventHappening{}, mapEventFacadeError(err)
	}
	return result, nil
}

func (v *EventHappeningsFacade) UpdateEventHappening(
	ctx context.Context,
	userID, spaceID, happeningID string,
	request calendariusmodels.UpdateEventHappeningRequest,
) (result calendariusmodels.EventHappeningMutation, err error) {
	scope := calendariusmodels.EventHappeningRequestScope{PrincipalID: userID, SpaceID: spaceID, RequestID: request.RequestID}
	if err = scope.Validate(); err != nil {
		return result, invalidEventHappening(err)
	}
	if err = calendariusmodels.ValidateEventHappeningID(happeningID); err != nil {
		return result, invalidEventHappening(err)
	}
	if err = request.Validate(); err != nil {
		return result, invalidEventHappening(err)
	}
	fingerprint, _ := request.Fingerprint(happeningID)
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunModuleSpaceWorkerWithUserCtx(
		v.userContext(ctx, userID), space, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
			if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
				return err
			}
			// The runner checks membership only before the transaction: check it again here.
			if err := params.GetRecords(txCtx, tx); err != nil {
				return err
			}
			receipt, err := loadEventMutationReceipt(txCtx, tx, scope)
			if err != nil {
				return err
			}
			if replay, replayErr := replayEventMutation(receipt, scope, calendariusmodels.EventHappeningOperationUpdate, happeningID, fingerprint); replay != nil || replayErr != nil {
				if replay != nil {
					result = *replay
				}
				return replayErr
			}
			dbo, loadErr := loadEventHappeningDbo(txCtx, tx, space, happeningID)
			if loadErr != nil {
				return loadErr
			}
			// A show entry another extension manages is changed there only.
			if err = dal4calendarius.GuardManagedEntry(dbo); err != nil {
				return err
			}
			if dbo.Kind != dbo4calendarius.HappeningKindEvent ||
				(dbo.Type != dbo4calendarius.HappeningTypeSingle && dbo.Type != dbo4calendarius.HappeningTypeRecurring) {
				return contract4calendarius.ErrEventHappeningNotFound
			}
			if dbo.Status != dbo4calendarius.HappeningStatusActive {
				return contract4calendarius.ErrEventHappeningClosed
			}
			current, projectionErr := eventHappeningProjection(txCtx, tx, space, happeningID, dbo, nil)
			if projectionErr != nil {
				return projectionErr
			}
			// Every applied update moves the version, even one that changes
			// nothing else, so a version that cannot move refuses it.
			if current.Version != request.ExpectedVersion || dbo.Version >= calendariusmodels.EventHappeningMaxSafeInteger {
				return contract4calendarius.ErrEventHappeningVersionConflict
			}
			now := params.Started.UTC().Truncate(time.Microsecond)
			auditID := eventScopeHash("audit", scope)
			if err = ensureEventAuditAbsent(txCtx, tx, space, auditID); err != nil {
				return err
			}
			beforeCalendar := dbo4calendarius.ProjectSingleCalendar(space, dbo)
			spec := current.Spec()
			applyEventHappeningPatch(&spec, request)
			planChanged := spec != current.Spec()
			if planChanged {
				_ = dbo.ApplyEventHappeningPlan(current.Type, current.Recurrence, spec)
			}
			participantsChanged := request.Participants != nil && !slices.Equal(*request.Participants, current.ParticipantIDs)
			if participantsChanged {
				dbo.ParticipantIDs = append([]string(nil), *request.Participants...)
			}
			dbo.Version++
			candidate, projectionErr := eventHappeningProjection(
				txCtx, tx, space, happeningID, dbo, eventHappeningOverride{happeningID: dbo},
			)
			if projectionErr != nil {
				return invalidEventHappening(projectionErr)
			}
			disposition := calendariusmodels.EventHappeningUnchanged
			if planChanged || participantsChanged {
				disposition = calendariusmodels.EventHappeningChanged
			}
			result = calendariusmodels.EventHappeningMutation{Event: candidate, Disposition: disposition}
			audit := newEventAudit(scope, calendariusmodels.EventHappeningOperationUpdate, happeningID, now)
			_ = audit.Validate()
			receipt = &dbo4calendarius.EventHappeningReceiptDbo{
				PrincipalID: userID, SpaceID: spaceID, RequestID: request.RequestID,
				Operation: calendariusmodels.EventHappeningOperationUpdate, TargetHappeningID: happeningID,
				Fingerprint: fingerprint, OriginalMutation: result.WithoutParticipants(), AuditID: auditID, CreatedAt: now,
			}
			_ = receipt.Validate()
			// The brief carries the plan, neither the version nor the participants.
			if planChanged && dbo.Type == dbo4calendarius.HappeningTypeRecurring {
				syncRecurringEventBrief(params, happeningID, dbo)
			}
			if err = params.SpaceModuleEntry.Data.Validate(); err != nil {
				return fmt.Errorf("invalid Calendarius Space projection: %w", err)
			}
			if err = dal4calendarius.WriteSingleCalendarChange(txCtx, tx, params, space, happeningID,
				beforeCalendar, dbo4calendarius.ProjectSingleCalendar(space, dbo)); err != nil {
				return err
			}
			if err = tx.Set(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(space, happeningID), dbo)); err != nil {
				return fmt.Errorf("persist Event Happening update: %w", err)
			}
			if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewEventHappeningAuditKey(space, auditID), audit)); err != nil {
				return fmt.Errorf("persist Event audit: %w", err)
			}
			if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(
				dbo4calendarius.NewEventHappeningReceiptKey(space, eventScopeHash("receipt", scope)), receipt,
			)); err != nil {
				return fmt.Errorf("persist Event receipt: %w", err)
			}
			return nil
		},
	)
	if err != nil {
		return calendariusmodels.EventHappeningMutation{}, mapEventFacadeError(err)
	}
	return result, nil
}

func (v *EventHappeningsFacade) ListEventHappenings(
	ctx context.Context,
	userID, spaceID string,
) (result []calendariusmodels.EventHappening, err error) {
	if err = (calendariusmodels.EventHappeningAccessScope{PrincipalID: userID, SpaceID: spaceID}).Validate(); err != nil {
		return nil, invalidEventHappening(err)
	}
	space := coretypes.SpaceID(spaceID)
	err = dal4spaceus.RunSpaceWorkerWithUserContext(v.userContext(ctx, userID), space,
		func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.SpaceWorkerParams) error {
			if err := params.GetRecords(txCtx, tx); err != nil {
				return err
			}
			dbos, queryErr := listActiveEventHappeningDbos(txCtx, tx, space)
			if queryErr != nil {
				return queryErr
			}
			result = make([]calendariusmodels.EventHappening, 0, len(dbos))
			for id, dbo := range dbos {
				event, projectionErr := eventHappeningProjection(txCtx, tx, space, id, dbo, dbos)
				if projectionErr != nil {
					return projectionErr
				}
				result = append(result, event)
			}
			sortEventHappenings(result)
			return nil
		})
	if err != nil {
		return nil, mapEventFacadeError(err)
	}
	return result, nil
}

func (v *EventHappeningsFacade) userContext(ctx context.Context, userID string) facade.ContextWithUser {
	return facade.NewContextWithUserID(facade.WithSneatDB(ctx, v.db), userID)
}

func loadEventMutationReceipt(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	scope calendariusmodels.EventHappeningRequestScope,
) (*dbo4calendarius.EventHappeningReceiptDbo, error) {
	dbo := new(dbo4calendarius.EventHappeningReceiptDbo)
	record := dalrecord.NewRecordWithData(
		dbo4calendarius.NewEventHappeningReceiptKey(coretypes.SpaceID(scope.SpaceID), eventScopeHash("receipt", scope)), dbo,
	)
	if err := tx.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if err := dbo.Validate(); err != nil || dbo.PrincipalID != scope.PrincipalID ||
		dbo.SpaceID != scope.SpaceID || dbo.RequestID != scope.RequestID {
		return nil, fmt.Errorf("%w: invalid durable Event request receipt", contract4calendarius.ErrEventHappeningCorrupt)
	}
	return dbo, nil
}

func replayEventMutation(
	receipt *dbo4calendarius.EventHappeningReceiptDbo,
	scope calendariusmodels.EventHappeningRequestScope,
	operation calendariusmodels.EventHappeningOperation,
	targetID, fingerprint string,
) (*calendariusmodels.EventHappeningMutation, error) {
	if receipt == nil {
		return nil, nil
	}
	if receipt.PrincipalID != scope.PrincipalID || receipt.SpaceID != scope.SpaceID || receipt.RequestID != scope.RequestID ||
		receipt.Operation != operation || receipt.Fingerprint != fingerprint ||
		(targetID != "" && receipt.TargetHappeningID != targetID) {
		return nil, contract4calendarius.ErrRequestIDConflict
	}
	replay := receipt.OriginalMutation.WithoutParticipants() // a replay never states them
	replay.Disposition = calendariusmodels.EventHappeningReused
	return &replay, nil
}

func ensureEventHappeningAbsent(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, happeningID string) error {
	dbo := new(dbo4calendarius.HappeningDbo)
	record := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), dbo)
	if err := tx.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil
		}
		return err
	}
	return fmt.Errorf("%w: deterministic Event target exists without its request receipt", contract4calendarius.ErrEventHappeningCorrupt)
}

func ensureEventAuditAbsent(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID, auditID string) error {
	dbo := new(dbo4calendarius.EventHappeningAuditDbo)
	record := dalrecord.NewRecordWithData(dbo4calendarius.NewEventHappeningAuditKey(spaceID, auditID), dbo)
	if err := tx.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil
		}
		return err
	}
	return fmt.Errorf("%w: Event audit exists without its request receipt", contract4calendarius.ErrEventHappeningCorrupt)
}

func newEventAudit(
	scope calendariusmodels.EventHappeningRequestScope,
	operation calendariusmodels.EventHappeningOperation,
	targetID string,
	at time.Time,
) *dbo4calendarius.EventHappeningAuditDbo {
	return &dbo4calendarius.EventHappeningAuditDbo{
		PrincipalID: scope.PrincipalID, SpaceID: scope.SpaceID, RequestID: scope.RequestID,
		Operation: operation, TargetHappeningID: targetID, At: at.UTC(),
	}
}

func deterministicEventHappeningID(scope calendariusmodels.EventHappeningRequestScope) string {
	return "evt-" + eventScopeHash("happening", scope)[:40]
}

func eventScopeHash(label string, scope calendariusmodels.EventHappeningRequestScope) string {
	payload := "calendarius/event-happening/" + label + "/v1\x00" + scope.PrincipalID + "\x00" + scope.SpaceID + "\x00" + scope.RequestID
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func applyEventHappeningPatch(spec *calendariusmodels.EventHappeningSpec, request calendariusmodels.UpdateEventHappeningRequest) {
	for target, value := range map[*string]*string{
		&spec.Title: request.Title, &spec.Date: request.Date, &spec.Time: request.Time,
		&spec.TimeZone: request.TimeZone, &spec.UTCOffset: request.UTCOffset,
		&spec.EndDate: request.EndDate, &spec.EndTime: request.EndTime, &spec.EndUTCOffset: request.EndUTCOffset,
		&spec.Location: request.Location, &spec.Description: request.Description,
	} {
		if value != nil {
			*target = *value
		}
	}
	if request.DurationMinutes != nil {
		spec.DurationMinutes = *request.DurationMinutes
	}
}

func syncRecurringEventBrief(
	params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo],
	happeningID string,
	dbo *dbo4calendarius.HappeningDbo,
) {
	if params.SpaceModuleEntry.Data.RecurringHappenings == nil {
		params.SpaceModuleEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
	}
	brief := dbo4calendarius.NewCalendarHappeningBriefFromDbo(dbo)
	params.SpaceModuleEntry.Data.RecurringHappenings[happeningID] = brief
	params.AddSpaceModuleUpdates(update.ByFieldPath(
		[]string{dbo4calendarius.RecurringHappeningsField, happeningID}, brief,
	))
}

func invalidEventHappening(err error) error {
	return fmt.Errorf("%w: %v", contract4calendarius.ErrInvalidEventHappening, err)
}

func mapHierarchyAttachmentError(err error) error {
	switch {
	case errors.Is(err, facade4linkage.ErrHierarchyVersionConflict):
		return contract4calendarius.ErrEventHappeningVersionConflict
	case errors.Is(err, facade4linkage.ErrHierarchyCorrupt):
		return contract4calendarius.ErrEventHappeningHierarchyCorrupt
	case errors.Is(err, facade4linkage.ErrHierarchyAlreadyAttached),
		errors.Is(err, facade4linkage.ErrHierarchyCycle),
		errors.Is(err, facade4linkage.ErrHierarchyReplayConflict):
		return contract4calendarius.ErrEventHappeningHierarchyConflict
	default:
		return err
	}
}

func mapEventFacadeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, facade.ErrUnauthorized) || errors.Is(err, facade.ErrUnauthenticated) {
		return fmt.Errorf("%w: %v", contract4calendarius.ErrEventHappeningUnauthorized, err)
	}
	return err
}

var _ contract4calendarius.EventHappeningsFacade = (*EventHappeningsFacade)(nil)

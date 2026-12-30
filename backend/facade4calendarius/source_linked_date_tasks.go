package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contractfacade "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/strongoapp/with"
)

var _ contractfacade.SourceLinkedDateTaskProvider = (*SourceLinkedDateTaskProvider)(nil)

type SourceLinkedDateTaskProvider struct{}

func NewSourceLinkedDateTaskProvider() *SourceLinkedDateTaskProvider {
	return new(SourceLinkedDateTaskProvider)
}

type preparedSourceLinkedDateTaskMutation struct {
	result  calendariusmodels.SourceLinkedDateTaskMutation
	tx      dal.ReadwriteTransaction
	apply   func(context.Context, dal.ReadwriteTransaction) error
	mu      sync.Mutex
	applied bool
}

func (v *preparedSourceLinkedDateTaskMutation) Result() calendariusmodels.SourceLinkedDateTaskMutation {
	return v.result
}
func (v *preparedSourceLinkedDateTaskMutation) Apply(ctx context.Context, tx dal.ReadwriteTransaction) error {
	if v == nil || v.apply == nil {
		return errors.New("source-linked date task plan is empty")
	}
	if !sameSourceTaskTransaction(v.tx, tx) {
		return errors.New("source-linked date task plan must be applied to the transaction that prepared it")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.applied {
		return errors.New("source-linked date task plan has already been applied")
	}
	v.applied = true
	return v.apply(ctx, tx)
}

func (*SourceLinkedDateTaskProvider) PlanSourceLinkedDateTask(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, request calendariusmodels.MutateSourceLinkedDateTaskRequest) (prepared contractfacade.PreparedSourceLinkedDateTaskMutation, err error) {
	if tx == nil || actorUserID == "" {
		return nil, errors.New("transaction and actorUserID are required")
	}
	if err = request.Validate(); err != nil {
		return nil, err
	}
	// A date task from another extension is no grant: it may not set a show role.
	if err = refuseShowRoleRefs(request.Related); err != nil {
		return nil, err
	}
	spaceID := coretypes.SpaceID(request.Source.OwnerSpaceID)
	userCtx := facade.NewContextWithUser(ctx, facade.NewUserContext(actorUserID))
	err = dal4spaceus.RunModuleSpaceWorkerTx(userCtx, tx, spaceID, const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
			return err
		}
		fingerprint, happeningID := sourceLinkedDateTaskFingerprint(request)
		happening := new(dbo4calendarius.HappeningDbo)
		happeningRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), happening)
		receipt := new(dbo4calendarius.SourceLinkedDateTaskReceiptDbo)
		receiptID := sourceLinkedDateTaskReceiptID(request.Source, actorUserID, request.OperationID)
		receiptRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(spaceID, receiptID), receipt)
		if getErr := params.GetRecords(txCtx, tx, happeningRecord, receiptRecord); getErr != nil && !dalrecord.IsNotFound(getErr) {
			return getErr
		}
		if receiptRecord.Exists() {
			if receipt.Fingerprint != fingerprint || receipt.Mutation.Task.Source != request.Source {
				return errors.New("source-linked date task operation conflict")
			}
			copy := receipt.Mutation
			copy.Disposition = "replayed"
			prepared = &preparedSourceLinkedDateTaskMutation{result: copy, tx: tx, apply: func(context.Context, dal.ReadwriteTransaction) error { return nil }}
			return nil
		}
		var before *calendariusmodels.SourceLinkedDateTask
		currentRevision := int64(0)
		if happeningRecord.Exists() {
			if happening.SourceLinkedDateTask == nil || happening.SourceLinkedDateTask.Source != request.Source {
				return errors.New("source-linked date task identity collision")
			}
			current := projectSourceLinkedDateTask(happeningID, happening)
			before = &current
			currentRevision = current.Revision
		}
		if request.ExpectedRevision != currentRevision {
			return fmt.Errorf("source-linked date task revision conflict: expected %d, current %d", request.ExpectedRevision, currentRevision)
		}
		now := params.Started.UTC()
		dueDate := request.DueDate
		if request.State == calendariusmodels.SourceLinkedDateTaskCompleted && dueDate == "" && before != nil {
			dueDate = before.DueDate
		}
		after := calendariusmodels.SourceLinkedDateTask{HappeningID: happeningID, Revision: currentRevision + 1, Source: request.Source, Title: request.Title, DueDate: dueDate, State: request.State, ActionID: request.ActionID, ActionDisposition: request.ActionDisposition}
		if err := after.Validate(); err != nil {
			return err
		}
		next, buildErr := buildSourceLinkedDateTaskDbo(params, actorUserID, now, after, request.Related, happening)
		if buildErr != nil {
			return buildErr
		}
		// A new revision replaces the entry's managed links: a show role it
		// would drop (one stored before show roles were refused here) needs
		// the right to remove it (show_role_grants.go).
		if happeningRecord.Exists() {
			if err := authorizeShowRoleChanges(txCtx, tx, params.Space, actorUserID, happening,
				showRoleChangesBetween(happening.Related, next.Related)); err != nil {
				return err
			}
		}
		calendar, err := dal4calendarius.PlanSingleCalendarChange(txCtx, tx, spaceID, happeningID,
			dbo4calendarius.ProjectSingleCalendar(spaceID, happening), dbo4calendarius.ProjectSingleCalendar(spaceID, next), params)
		if err != nil {
			return err
		}
		mutation := calendariusmodels.SourceLinkedDateTaskMutation{Task: after, Disposition: "changed"}
		receiptData := &dbo4calendarius.SourceLinkedDateTaskReceiptDbo{Fingerprint: fingerprint, Mutation: mutation, CreatedAt: now}
		revisionData := &dbo4calendarius.SourceLinkedDateTaskRevisionDbo{Before: before, After: after, OperationID: request.OperationID, ActorUserID: actorUserID, CreatedAt: now}
		prepared = &preparedSourceLinkedDateTaskMutation{result: mutation, tx: tx, apply: func(applyCtx context.Context, applyTx dal.ReadwriteTransaction) error {
			if err := calendar.Apply(applyCtx, applyTx); err != nil {
				return err
			}

			if happeningRecord.Exists() {
				if e := applyTx.Set(applyCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), next)); e != nil {
					return e
				}
			} else {
				if e := applyTx.Insert(applyCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), next)); e != nil {
					return e
				}
			}
			if e := applyTx.Insert(applyCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskRevisionKey(spaceID, happeningID, after.Revision), revisionData)); e != nil {
				return e
			}
			return applyTx.Insert(applyCtx, dalrecord.NewRecordWithData(dbo4calendarius.NewSourceLinkedDateTaskReceiptKey(spaceID, receiptID), receiptData))
		}}
		return nil
	})
	return prepared, err
}

func sourceLinkedDateTaskReceiptID(source calendariusmodels.SourceLinkedDateTaskRef, actorUserID, operationID string) string {
	b, _ := json.Marshal(struct {
		Source      calendariusmodels.SourceLinkedDateTaskRef `json:"source"`
		ActorUserID string                                    `json:"actorUserID"`
		OperationID string                                    `json:"operationID"`
	}{source, actorUserID, operationID})
	h := sha256.Sum256(b)
	return "dueop-" + hex.EncodeToString(h[:16])
}

func sameSourceTaskTransaction(left, right dal.ReadwriteTransaction) bool {
	if left == nil || right == nil {
		return false
	}
	leftValue, rightValue := reflect.ValueOf(left), reflect.ValueOf(right)
	if leftValue.Type() != rightValue.Type() || !leftValue.Comparable() || !rightValue.Comparable() {
		return false
	}
	return leftValue.Interface() == rightValue.Interface()
}

func sourceLinkedDateTaskFingerprint(request calendariusmodels.MutateSourceLinkedDateTaskRequest) (fingerprint, happeningID string) {
	identityBytes, _ := json.Marshal(request.Source)
	identityHash := sha256.Sum256(identityBytes)
	happeningID = "due-" + hex.EncodeToString(identityHash[:12])
	canonical := request
	canonical.Related = append([]calendariusmodels.SourceLinkedDateTaskRelatedRef(nil), request.Related...)
	sort.Slice(canonical.Related, func(i, j int) bool {
		left, right := canonical.Related[i], canonical.Related[j]
		if left.ItemRef.ID() != right.ItemRef.ID() {
			return left.ItemRef.ID() < right.ItemRef.ID()
		}
		return left.Role < right.Role
	})
	payload, _ := json.Marshal(canonical)
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:]), happeningID
}

func buildSourceLinkedDateTaskDbo(params *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo], actorUserID string, now time.Time, task calendariusmodels.SourceLinkedDateTask, related []calendariusmodels.SourceLinkedDateTaskRelatedRef, existing *dbo4calendarius.HappeningDbo) (*dbo4calendarius.HappeningDbo, error) {
	createdAt := now
	createdBy := actorUserID
	if existing != nil && !existing.CreatedAt.IsZero() {
		createdAt, createdBy = existing.CreatedAt, existing.CreatedBy
	}
	status := dbo4calendarius.HappeningStatusActive
	var slots map[string]*dbo4calendarius.HappeningSlot
	var dates []string
	if task.DueDate != "" {
		slots = map[string]*dbo4calendarius.HappeningSlot{dbo4calendarius.SourceLinkedDateTaskSlotID: {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: task.DueDate}}, Repeats: dbo4calendarius.RepeatPeriodOnce}}}
		dates = []string{task.DueDate}
	}
	if task.State != calendariusmodels.SourceLinkedDateTaskActive {
		status = dbo4calendarius.HappeningStatusArchived
	}
	next := new(dbo4calendarius.HappeningDbo)
	if existing != nil {
		encoded, _ := json.Marshal(existing)
		_ = json.Unmarshal(encoded, next)
	}
	oldManagedRelated := []calendariusmodels.SourceLinkedDateTaskRelatedRef(nil)
	if next.SourceLinkedDateTask != nil {
		oldManagedRelated = next.SourceLinkedDateTask.Related
	}
	next.Type, next.Kind, next.Status, next.Title = dbo4calendarius.HappeningTypeSingle, dbo4calendarius.HappeningKindTask, status, task.Title
	next.Slots = slots
	next.SourceLinkedDateTask = &dbo4calendarius.SourceLinkedDateTaskDbo{Source: task.Source, Revision: task.Revision, State: task.State, ActionID: task.ActionID, ActionDisposition: task.ActionDisposition, Related: append([]calendariusmodels.SourceLinkedDateTaskRelatedRef(nil), related...)}
	next.CreatedFields = with.CreatedFields{CreatedByField: with.CreatedByField{CreatedBy: createdBy}, CreatedAtField: with.CreatedAtField{CreatedAt: createdAt}}
	next.DatesFields = with.DatesFields{Dates: dates}
	next.UserIDs = params.Space.Data.UserIDs
	for _, ref := range oldManagedRelated {
		cmd := dbo4linkage.RelationshipItemRolesCommand{ItemRef: ref.ItemRef, Remove: &dbo4linkage.RolesCommand{RolesOfItem: []string{ref.Role}, RolesToItem: []string{"date-task"}}}
		if _, err := next.AddRelationshipAndID(now, actorUserID, coretypes.SpaceID(task.Source.OwnerSpaceID), cmd); err != nil {
			return nil, err
		}
	}
	for _, ref := range related {
		cmd := dbo4linkage.RelationshipItemRolesCommand{ItemRef: ref.ItemRef, Add: &dbo4linkage.RolesCommand{RolesOfItem: []string{ref.Role}, RolesToItem: []string{"date-task"}}}
		if _, err := next.AddRelationshipAndID(now, actorUserID, coretypes.SpaceID(task.Source.OwnerSpaceID), cmd); err != nil {
			return nil, err
		}
	}
	if err := next.Validate(); err != nil {
		return nil, err
	}
	return next, nil
}

func projectSourceLinkedDateTask(happeningID string, dbo *dbo4calendarius.HappeningDbo) calendariusmodels.SourceLinkedDateTask {
	v := dbo.SourceLinkedDateTask
	dueDate := ""
	if slot := dbo.Slots[dbo4calendarius.SourceLinkedDateTaskSlotID]; slot != nil {
		dueDate = slot.Start.Date
	}
	return calendariusmodels.SourceLinkedDateTask{HappeningID: happeningID, Revision: v.Revision, Source: v.Source, Title: dbo.Title, DueDate: dueDate, State: v.State, ActionID: v.ActionID, ActionDisposition: v.ActionDisposition}
}

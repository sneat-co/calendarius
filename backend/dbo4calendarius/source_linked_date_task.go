package dbo4calendarius

import (
	"fmt"
	"time"

	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

const SourceLinkedDateTaskSlotID = "due"

type SourceLinkedDateTaskDbo struct {
	Source            calendariusmodels.SourceLinkedDateTaskRef               `json:"source" firestore:"source"`
	Revision          int64                                                   `json:"revision" firestore:"revision"`
	State             calendariusmodels.SourceLinkedDateTaskState             `json:"state" firestore:"state"`
	ActionID          string                                                  `json:"actionID,omitempty" firestore:"actionID,omitempty"`
	ActionDisposition calendariusmodels.SourceLinkedDateTaskActionDisposition `json:"actionDisposition,omitempty" firestore:"actionDisposition,omitempty"`
	Related           []calendariusmodels.SourceLinkedDateTaskRelatedRef      `json:"related" firestore:"related"`
}

type SourceLinkedDateTaskReceiptDbo struct {
	Fingerprint string                                         `json:"fingerprint" firestore:"fingerprint"`
	Mutation    calendariusmodels.SourceLinkedDateTaskMutation `json:"mutation" firestore:"mutation"`
	CreatedAt   time.Time                                      `json:"createdAt" firestore:"createdAt"`
}

type SourceLinkedDateTaskRevisionDbo struct {
	Before      *calendariusmodels.SourceLinkedDateTask `json:"before,omitempty" firestore:"before,omitempty"`
	After       calendariusmodels.SourceLinkedDateTask  `json:"after" firestore:"after"`
	OperationID string                                  `json:"operationID" firestore:"operationID"`
	ActorUserID string                                  `json:"actorUserID" firestore:"actorUserID"`
	CreatedAt   time.Time                               `json:"createdAt" firestore:"createdAt"`
}

func NewSourceLinkedDateTaskReceiptKey(spaceID coretypes.SpaceID, operationID string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, "linkedDateTaskOperations", operationID)
}

func NewSourceLinkedDateTaskRevisionKey(spaceID coretypes.SpaceID, happeningID string, revision int64) *record.Key {
	return record.NewKeyWithParentAndID(NewHappeningKey(spaceID, happeningID), "linkedDateTaskRevisions", fmt.Sprintf("%020d", revision))
}

func (v *HappeningBase) validateSourceLinkedDateTask() error {
	if v.Type != HappeningTypeSingle || v.Kind != HappeningKindTask {
		return fmt.Errorf("source-linked date task requires single task happening")
	}
	if v.SourceLinkedDateTask.Revision < 1 {
		return fmt.Errorf("source-linked date task revision must be positive")
	}
	if err := v.SourceLinkedDateTask.Source.Validate(); err != nil {
		return err
	}
	if len(v.SourceLinkedDateTask.Related) < 1 || len(v.SourceLinkedDateTask.Related) > 4 {
		return fmt.Errorf("source-linked date task requires 1 to 4 managed related refs")
	}
	for i, ref := range v.SourceLinkedDateTask.Related {
		if err := ref.Validate(); err != nil {
			return fmt.Errorf("source-linked date task related[%d]: %w", i, err)
		}
	}
	if v.Status != HappeningStatusActive && len(v.Slots) == 0 {
		return nil
	}
	if len(v.Slots) != 1 {
		return fmt.Errorf("active source-linked date task requires one due slot")
	}
	slot := v.Slots[SourceLinkedDateTaskSlotID]
	if slot == nil {
		return fmt.Errorf("source-linked date task requires %q slot", SourceLinkedDateTaskSlotID)
	}
	if slot.Repeats != RepeatPeriodOnce || slot.Start.Date == "" || slot.Start.Time != "" || slot.End.Date != "" || slot.End.Time != "" || slot.DurationInMinutes != 0 || slot.TimeZone != "" || slot.UTCOffset != "" || slot.EndUTCOffset != "" {
		return fmt.Errorf("due slot must be date-only with no duration or timezone")
	}
	if err := slot.Start.Validate(); err != nil {
		return err
	}
	return nil
}

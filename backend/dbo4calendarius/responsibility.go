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

type ResponsibilityCompletionDbo struct {
	calendariusmodels.ResponsibilityCompletion
}

func (v *ResponsibilityCompletionDbo) Validate() error {
	if v.OccurrenceKey == "" || v.OccurrenceKey != (calendariusmodels.ResponsibilityOccurrenceRef{HappeningID: v.HappeningID, SlotID: v.SlotID, Date: v.Date}).Key() {
		return fmt.Errorf("invalid occurrence key")
	}
	if v.AssignedContactID == "" || v.CompletedBy == "" || v.CompletedAt.IsZero() || v.CompletedAt.Location() != time.UTC {
		return fmt.Errorf("incomplete responsibility completion")
	}
	return nil
}

type ResponsibilityReceiptDbo struct {
	PrincipalID string                                      `json:"principalID" firestore:"principalID"`
	SpaceID     string                                      `json:"spaceID" firestore:"spaceID"`
	RequestID   string                                      `json:"requestID" firestore:"requestID"`
	Operation   string                                      `json:"operation" firestore:"operation"`
	Fingerprint string                                      `json:"fingerprint" firestore:"fingerprint"`
	HappeningID string                                      `json:"happeningID" firestore:"happeningID"`
	Completion  *calendariusmodels.ResponsibilityCompletion `json:"completion,omitempty" firestore:"completion,omitempty"`
	CreatedAt   time.Time                                   `json:"createdAt" firestore:"createdAt"`
}

func NewResponsibilityCompletionKey(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.ResponsibilityCompletionCollection, id)
}
func NewResponsibilityReceiptKey(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.ResponsibilityReceiptCollection, id)
}

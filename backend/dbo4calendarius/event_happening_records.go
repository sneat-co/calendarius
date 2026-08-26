package dbo4calendarius

import (
	"encoding/hex"
	"fmt"
	"time"

	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// EventHappeningReceiptDbo is the durable request binding for the public Event
// facade. Its document ID is derived from principal+Space+request ID; operation,
// target and the canonical payload fingerprint remain data so cross-operation
// reuse conflicts instead of entering a second namespace. Any hierarchy IDs
// inside OriginalMutation are an immutable replay snapshot only; raw reciprocal
// Linkage on Happening rows remains the sole structural authority.
type EventHappeningReceiptDbo struct {
	PrincipalID       string                                    `json:"principalID" firestore:"principalID"`
	SpaceID           string                                    `json:"spaceID" firestore:"spaceID"`
	RequestID         string                                    `json:"requestID" firestore:"requestID"`
	Operation         calendariusmodels.EventHappeningOperation `json:"operation" firestore:"operation"`
	TargetHappeningID string                                    `json:"targetHappeningID" firestore:"targetHappeningID"`
	Fingerprint       string                                    `json:"fingerprint" firestore:"fingerprint"`
	OriginalMutation  calendariusmodels.EventHappeningMutation  `json:"originalMutation" firestore:"originalMutation"`
	AuditID           string                                    `json:"auditID" firestore:"auditID"`
	CreatedAt         time.Time                                 `json:"createdAt" firestore:"createdAt"`
}

func (v *EventHappeningReceiptDbo) Validate() error {
	if err := (calendariusmodels.EventHappeningRequestScope{
		PrincipalID: v.PrincipalID, SpaceID: v.SpaceID, RequestID: v.RequestID,
	}).Validate(); err != nil {
		return err
	}
	switch v.Operation {
	case calendariusmodels.EventHappeningOperationCreate:
		if v.OriginalMutation.Disposition != calendariusmodels.EventHappeningCreated {
			return fmt.Errorf("create receipt must record created disposition")
		}
	case calendariusmodels.EventHappeningOperationUpdate:
		if v.OriginalMutation.Disposition != calendariusmodels.EventHappeningChanged &&
			v.OriginalMutation.Disposition != calendariusmodels.EventHappeningUnchanged {
			return fmt.Errorf("update receipt must record changed or unchanged disposition")
		}
	default:
		return fmt.Errorf("unknown operation %q", v.Operation)
	}
	if err := calendariusmodels.ValidateEventHappeningID(v.TargetHappeningID); err != nil {
		return err
	}
	if err := validateSHA256Hex("fingerprint", v.Fingerprint); err != nil {
		return err
	}
	if err := v.OriginalMutation.Validate(); err != nil {
		return fmt.Errorf("original mutation: %w", err)
	}
	if v.OriginalMutation.Event.ID != v.TargetHappeningID ||
		v.OriginalMutation.Disposition == calendariusmodels.EventHappeningReused {
		return fmt.Errorf("original mutation does not match receipt target or is a replay")
	}
	if err := validateSHA256Hex("auditID", v.AuditID); err != nil {
		return err
	}
	if v.CreatedAt.IsZero() || v.CreatedAt.Location() != time.UTC {
		return fmt.Errorf("createdAt must be a non-zero UTC timestamp")
	}
	return nil
}

type EventHappeningAuditDbo struct {
	PrincipalID       string                                    `json:"principalID" firestore:"principalID"`
	SpaceID           string                                    `json:"spaceID" firestore:"spaceID"`
	RequestID         string                                    `json:"requestID" firestore:"requestID"`
	Operation         calendariusmodels.EventHappeningOperation `json:"operation" firestore:"operation"`
	TargetHappeningID string                                    `json:"targetHappeningID" firestore:"targetHappeningID"`
	At                time.Time                                 `json:"at" firestore:"at"`
}

func (v *EventHappeningAuditDbo) Validate() error {
	if err := (calendariusmodels.EventHappeningRequestScope{
		PrincipalID: v.PrincipalID, SpaceID: v.SpaceID, RequestID: v.RequestID,
	}).Validate(); err != nil {
		return err
	}
	switch v.Operation {
	case calendariusmodels.EventHappeningOperationCreate, calendariusmodels.EventHappeningOperationUpdate:
	default:
		return fmt.Errorf("unknown operation %q", v.Operation)
	}
	if err := calendariusmodels.ValidateEventHappeningID(v.TargetHappeningID); err != nil {
		return err
	}
	if v.At.IsZero() || v.At.Location() != time.UTC {
		return fmt.Errorf("at must be a non-zero UTC timestamp")
	}
	return nil
}

// HierarchyAttachmentReceiptDbo persists the sneat-core-modules Linkage
// facade replay result. It is separate from the Event mutation receipt because
// the generic hierarchy facade owns its own transactional replay contract.
type HierarchyAttachmentReceiptDbo struct {
	SpaceID     coretypes.SpaceID   `json:"spaceID" firestore:"spaceID"`
	Parent      dbo4linkage.ItemRef `json:"parent" firestore:"parent"`
	Child       dbo4linkage.ItemRef `json:"child" firestore:"child"`
	RequestID   string              `json:"requestID" firestore:"requestID"`
	Fingerprint string              `json:"fingerprint" firestore:"fingerprint"`
	AuditID     string              `json:"auditID" firestore:"auditID"`
}

func NewHierarchyAttachmentReceiptDbo(result contract4linkage.HierarchyAttachmentResult) *HierarchyAttachmentReceiptDbo {
	return &HierarchyAttachmentReceiptDbo{
		SpaceID: result.SpaceID, Parent: result.Parent, Child: result.Child,
		RequestID: result.RequestID, Fingerprint: result.Fingerprint, AuditID: result.AuditID,
	}
}

func (v *HierarchyAttachmentReceiptDbo) Result() contract4linkage.HierarchyAttachmentResult {
	return contract4linkage.HierarchyAttachmentResult{
		SpaceID: v.SpaceID, Parent: v.Parent, Child: v.Child, RequestID: v.RequestID,
		Fingerprint: v.Fingerprint, AuditID: v.AuditID,
	}
}

func (v *HierarchyAttachmentReceiptDbo) Validate() error {
	if err := (calendariusmodels.EventHappeningRequestScope{
		PrincipalID: "hierarchy-receipt",
		SpaceID:     string(v.SpaceID),
		RequestID:   v.RequestID,
	}).Validate(); err != nil {
		return err
	}
	if err := v.Parent.Validate(); err != nil {
		return fmt.Errorf("parent: %w", err)
	}
	if err := v.Child.Validate(); err != nil {
		return fmt.Errorf("child: %w", err)
	}
	if err := calendariusmodels.ValidateEventHappeningID(v.Parent.ItemID); err != nil {
		return fmt.Errorf("parent: %w", err)
	}
	if err := calendariusmodels.ValidateEventHappeningID(v.Child.ItemID); err != nil {
		return fmt.Errorf("child: %w", err)
	}
	if v.Parent.ExtID != const4calendarius.ExtensionID || v.Child.ExtID != const4calendarius.ExtensionID ||
		v.Parent.Collection != const4calendarius.HappeningsCollection || v.Child.Collection != const4calendarius.HappeningsCollection ||
		v.Parent.ItemID == v.Child.ItemID {
		return fmt.Errorf("parent and child must be distinct canonical Calendarius Happening references")
	}
	if err := validateSHA256Hex("fingerprint", v.Fingerprint); err != nil {
		return err
	}
	return validateSHA256Hex("auditID", v.AuditID)
}

func NewEventHappeningReceiptKey(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.EventHappeningReceiptsCollection, id)
}

func NewEventHappeningAuditKey(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.EventHappeningAuditsCollection, id)
}

func NewHierarchyAttachmentReceiptKey(spaceID coretypes.SpaceID, id string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, const4calendarius.HierarchyAttachmentReceiptsCollection, id)
}

func validateSHA256Hex(field, value string) error {
	if len(value) != 64 {
		return fmt.Errorf("%s must be a SHA-256 hex value", field)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return fmt.Errorf("%s must be a SHA-256 hex value: %w", field, err)
	}
	return nil
}

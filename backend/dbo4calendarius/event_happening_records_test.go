package dbo4calendarius

import (
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

const (
	testValidHex64_1 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testValidHex64_2 = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
)

func TestValidateSHA256Hex(t *testing.T) {
	if err := validateSHA256Hex("field", "short"); err == nil {
		t.Fatal("expected error for short hex")
	}
	if err := validateSHA256Hex("field", strings.Repeat("z", 64)); err == nil {
		t.Fatal("expected error for invalid hex chars")
	}
	if err := validateSHA256Hex("field", testValidHex64_1); err != nil {
		t.Fatalf("expected nil for valid hex, got %v", err)
	}
}

func TestEventHappeningKeys(t *testing.T) {
	spaceID := coretypes.SpaceID("space1")
	k1 := NewEventHappeningReceiptKey(spaceID, "id1")
	if k1 == nil || k1.ID != "id1" {
		t.Fatalf("receipt key: %v", k1)
	}
	k2 := NewEventHappeningAuditKey(spaceID, "id2")
	if k2 == nil || k2.ID != "id2" {
		t.Fatalf("audit key: %v", k2)
	}
	k3 := NewHierarchyAttachmentReceiptKey(spaceID, "id3")
	if k3 == nil || k3.ID != "id3" {
		t.Fatalf("hierarchy key: %v", k3)
	}
}

func TestHierarchyAttachmentReceiptDbo(t *testing.T) {
	res := contract4linkage.HierarchyAttachmentResult{
		SpaceID: "space1",
		Parent: dbo4linkage.ItemRef{
			ExtID:      const4calendarius.ExtensionID,
			Collection: const4calendarius.HappeningsCollection,
			ItemID:     "parent1",
		},
		Child: dbo4linkage.ItemRef{
			ExtID:      const4calendarius.ExtensionID,
			Collection: const4calendarius.HappeningsCollection,
			ItemID:     "child1",
		},
		RequestID:   "req1",
		Fingerprint: testValidHex64_1,
		AuditID:     testValidHex64_2,
	}
	dbo := NewHierarchyAttachmentReceiptDbo(res)
	if dbo.Result() != res {
		t.Fatalf("expected %v, got %v", res, dbo.Result())
	}
	if err := dbo.Validate(); err != nil {
		t.Fatalf("expected valid dbo, got %v", err)
	}

	// 1. Bad scope
	bad := *dbo
	bad.SpaceID = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for empty space")
	}

	// 2. Parent validate error
	bad = *dbo
	bad.Parent.ExtID = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for invalid parent")
	}

	// 3. Child validate error
	bad = *dbo
	bad.Child.ExtID = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for invalid child")
	}

	// 4. Bad parent item ID
	bad = *dbo
	bad.Parent.ItemID = "bad@id"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad parent item ID")
	}

	// 5. Bad child item ID
	bad = *dbo
	bad.Child.ItemID = "bad@id"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad child item ID")
	}

	// 6. ExtID mismatch
	bad = *dbo
	bad.Parent.ExtID = "other"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for parent wrong extID")
	}
	bad = *dbo
	bad.Child.ExtID = "other"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for child wrong extID")
	}

	// 7. Collection mismatch
	bad = *dbo
	bad.Parent.Collection = "other"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for parent wrong collection")
	}
	bad = *dbo
	bad.Child.Collection = "other"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for child wrong collection")
	}

	// 8. Same item ID
	bad = *dbo
	bad.Parent.ItemID = "same"
	bad.Child.ItemID = "same"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for same item ID")
	}

	// 9. Bad fingerprint
	bad = *dbo
	bad.Fingerprint = "bad"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad fingerprint")
	}

	// 10. Bad auditID
	bad = *dbo
	bad.AuditID = "bad"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad auditID")
	}
}

func TestEventHappeningAuditDbo(t *testing.T) {
	valid := &EventHappeningAuditDbo{
		PrincipalID:       "user1",
		SpaceID:           "space1",
		RequestID:         "req1",
		Operation:         calendariusmodels.EventHappeningOperationCreate,
		TargetHappeningID: "hap1",
		At:                time.Now().UTC(),
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid audit dbo, got %v", err)
	}

	validUpdate := *valid
	validUpdate.Operation = calendariusmodels.EventHappeningOperationUpdate
	if err := validUpdate.Validate(); err != nil {
		t.Fatalf("expected valid update audit dbo, got %v", err)
	}

	// Bad scope
	bad := *valid
	bad.PrincipalID = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for empty principalID")
	}

	// Unknown operation
	bad = *valid
	bad.Operation = "unknown"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for unknown operation")
	}

	// Bad happening ID
	bad = *valid
	bad.TargetHappeningID = "bad@hap"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad happening ID")
	}

	// Zero time
	bad = *valid
	bad.At = time.Time{}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for zero time")
	}

	// Non-UTC time
	bad = *valid
	bad.At = time.Now().In(time.FixedZone("EST", -5*3600))
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for non-UTC time")
	}
}

func TestEventHappeningReceiptDbo(t *testing.T) {
	now := time.Now().UTC()
	validCreate := &EventHappeningReceiptDbo{
		PrincipalID:       "user1",
		SpaceID:           "space1",
		RequestID:         "req1",
		Operation:         calendariusmodels.EventHappeningOperationCreate,
		TargetHappeningID: "hap1",
		Fingerprint:       testValidHex64_1,
		AuditID:           testValidHex64_2,
		CreatedAt:         now,
		OriginalMutation: calendariusmodels.EventHappeningMutation{
			Disposition: calendariusmodels.EventHappeningCreated,
			Event: calendariusmodels.EventHappening{
				ID:        "hap1",
				Title:     "Title",
				Type:      calendariusmodels.EventHappeningTypeSingle,
				Kind:      calendariusmodels.EventHappeningKindEvent,
				Status:    calendariusmodels.EventHappeningStatusActive,
				Version:   1,
				CreatedBy: "user1",
				CreatedAt: now,
			},
		},
	}
	if err := validCreate.Validate(); err != nil {
		t.Fatalf("expected valid create receipt, got %v", err)
	}

	// Valid update changed
	validUpdate := *validCreate
	validUpdate.Operation = calendariusmodels.EventHappeningOperationUpdate
	validUpdate.OriginalMutation.Disposition = calendariusmodels.EventHappeningChanged
	if err := validUpdate.Validate(); err != nil {
		t.Fatalf("expected valid update receipt, got %v", err)
	}

	// Valid update unchanged
	validUpdateUnchanged := *validCreate
	validUpdateUnchanged.Operation = calendariusmodels.EventHappeningOperationUpdate
	validUpdateUnchanged.OriginalMutation.Disposition = calendariusmodels.EventHappeningUnchanged
	if err := validUpdateUnchanged.Validate(); err != nil {
		t.Fatalf("expected valid update unchanged receipt, got %v", err)
	}

	// Bad scope
	bad := *validCreate
	bad.SpaceID = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad space")
	}

	// Create with wrong disposition
	bad = *validCreate
	bad.OriginalMutation.Disposition = calendariusmodels.EventHappeningChanged
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for create with changed disposition")
	}

	// Update with wrong disposition
	bad = *validCreate
	bad.Operation = calendariusmodels.EventHappeningOperationUpdate
	bad.OriginalMutation.Disposition = calendariusmodels.EventHappeningCreated
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for update with created disposition")
	}

	// Unknown operation
	bad = *validCreate
	bad.Operation = "delete"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for unknown operation")
	}

	// Bad target happening ID
	bad = *validCreate
	bad.TargetHappeningID = "bad@id"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad target happening ID")
	}

	// Bad fingerprint
	bad = *validCreate
	bad.Fingerprint = "bad"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad fingerprint")
	}

	// Bad mutation validation
	bad = *validCreate
	bad.OriginalMutation.Event.Title = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for invalid mutation")
	}

	// Mutation event ID mismatch
	bad = *validCreate
	bad.OriginalMutation.Event.ID = "other"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for mutation ID mismatch")
	}

	// Mutation disposition reused
	bad = *validCreate
	bad.OriginalMutation.Disposition = calendariusmodels.EventHappeningReused
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for reused disposition")
	}

	// Bad audit ID
	bad = *validCreate
	bad.AuditID = "bad"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for bad auditID")
	}

	// Zero CreatedAt
	bad = *validCreate
	bad.CreatedAt = time.Time{}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for zero CreatedAt")
	}

	// Non-UTC CreatedAt
	bad = *validCreate
	bad.CreatedAt = time.Now().In(time.FixedZone("EST", -5*3600))
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for non-UTC CreatedAt")
	}
}

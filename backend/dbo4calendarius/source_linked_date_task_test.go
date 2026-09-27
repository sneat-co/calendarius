package dbo4calendarius

import (
	"testing"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

func TestSourceLinkedDateTaskKeys(t *testing.T) {
	spaceID := coretypes.SpaceID("space1")
	k1 := NewSourceLinkedDateTaskReceiptKey(spaceID, "op1")
	if k1 == nil || k1.ID != "op1" {
		t.Fatalf("receipt key: %v", k1)
	}
	k2 := NewSourceLinkedDateTaskRevisionKey(spaceID, "hap1", 1)
	if k2 == nil || k2.ID != "00000000000000000001" {
		t.Fatalf("revision key: %v", k2)
	}
}

func TestValidateSourceLinkedDateTask(t *testing.T) {
	validTask := func() *HappeningBase {
		return &HappeningBase{
			Type:   HappeningTypeSingle,
			Kind:   HappeningKindTask,
			Title:  "Task",
			Status: HappeningStatusActive,
			SourceLinkedDateTask: &SourceLinkedDateTaskDbo{
				Revision: 1,
				Source: calendariusmodels.SourceLinkedDateTaskRef{
					Namespace:    "debtus",
					OwnerSpaceID: "space1",
					RecordID:     "bill1",
					LineID:       "guest-share",
				},
				Related: []calendariusmodels.SourceLinkedDateTaskRelatedRef{
					{
						ItemRef: coretypes.ItemRef{ExtID: "debtus", Collection: "sourceObligations", ItemID: "bill1"},
						Role:    "source",
					},
				},
			},
			Slots: map[string]*HappeningSlot{
				SourceLinkedDateTaskSlotID: {
					HappeningSlotTiming: HappeningSlotTiming{
						Timing:  Timing{Start: DateTime{Date: "2026-06-01"}},
						Repeats: RepeatPeriodOnce,
					},
				},
			},
		}
	}

	// Valid active task
	if err := validTask().validateSourceLinkedDateTask(); err != nil {
		t.Fatalf("expected valid task, got %v", err)
	}

	// Valid inactive task with no slots
	inactive := validTask()
	inactive.Status = HappeningStatusArchived
	inactive.Slots = nil
	if err := inactive.validateSourceLinkedDateTask(); err != nil {
		t.Fatalf("expected valid inactive task, got %v", err)
	}

	// 1. Type != HappeningTypeSingle or Kind != HappeningKindTask
	bad := validTask()
	bad.Type = HappeningTypeRecurring
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for non-single task")
	}
	bad = validTask()
	bad.Kind = HappeningKindEvent
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for non-task kind")
	}

	// 2. Revision < 1
	bad = validTask()
	bad.SourceLinkedDateTask.Revision = 0
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for revision < 1")
	}

	// 3. Source.Validate() error
	bad = validTask()
	bad.SourceLinkedDateTask.Source.Namespace = ""
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for invalid source")
	}

	// 4. len(Related) < 1 or > 4
	bad = validTask()
	bad.SourceLinkedDateTask.Related = nil
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for empty related")
	}
	bad = validTask()
	bad.SourceLinkedDateTask.Related = make([]calendariusmodels.SourceLinkedDateTaskRelatedRef, 5)
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for > 4 related")
	}

	// 5. Related ref invalid
	bad = validTask()
	bad.SourceLinkedDateTask.Related = []calendariusmodels.SourceLinkedDateTaskRelatedRef{{Role: ""}}
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for invalid related ref")
	}

	// 6. Slots count != 1 when active
	bad = validTask()
	bad.Slots = map[string]*HappeningSlot{
		"s1": {},
		"s2": {},
	}
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for 2 slots")
	}

	// 7. Missing "due" slot
	bad = validTask()
	bad.Slots = map[string]*HappeningSlot{
		"other": {},
	}
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for missing due slot")
	}

	// 8. Due slot has time / duration / repeats != once
	bad = validTask()
	bad.Slots[SourceLinkedDateTaskSlotID].Start.Time = "10:00"
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for due slot with time")
	}

	// 9. Due slot invalid start date
	bad = validTask()
	bad.Slots[SourceLinkedDateTaskSlotID].Start = DateTime{Date: "invalid-date"}
	if err := bad.validateSourceLinkedDateTask(); err == nil {
		t.Fatal("expected error for invalid start date")
	}
}

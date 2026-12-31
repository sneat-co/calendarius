package dbo4calendarius

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dal-go/record/update"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/strongo/validation"
)

type HappeningBase struct {
	Type         HappeningType             `json:"type" firestore:"type"`
	Kind         HappeningKind             `json:"kind,omitempty" firestore:"kind,omitempty"`
	Status       string                    `json:"status" firestore:"status"`
	Cancellation *Cancellation             `json:"canceled,omitempty" firestore:"canceled,omitempty"`
	Title        string                    `json:"title" firestore:"title"`
	Summary      string                    `json:"summary,omitempty" firestore:"summary,omitempty"`
	Levels       []string                  `json:"levels,omitempty" firestore:"levels,omitempty"`
	Slots        map[string]*HappeningSlot `json:"slots,omitempty" firestore:"slots,omitempty"`
	// Ext carries per-extension data embedded on the happening, keyed by
	// extension id (e.g. "eventus"). It lets a hosting module store its own
	// fields on the happening instead of in a separate overlay document, while
	// calendarius stays agnostic to the blob shapes.
	// Values are decoded JSON objects rather than json.RawMessage byte slices.
	// Firestore otherwise persists RawMessage as an array of integer codepoints,
	// which browser clients cannot consume as extension data.
	Ext map[coretypes.ExtID]any `json:"ext,omitempty" firestore:"ext,omitempty"`
	// Responsibility is a generic scheduled-assignment policy. Product verticals
	// may present it as chores, duties, or another user-facing concept.
	Responsibility       *calendariusmodels.ScheduledResponsibilitySpec `json:"responsibility,omitempty" firestore:"responsibility,omitempty"`
	SourceLinkedDateTask *SourceLinkedDateTaskDbo                       `json:"sourceLinkedDateTask,omitempty" firestore:"sourceLinkedDateTask,omitempty"`
	WithHappeningPrices
}

func (v *HappeningBase) MarkAsCanceled(cancellation Cancellation) (updates []update.Update) {
	if v.Status != HappeningStatusCanceled {
		v.Status = HappeningStatusCanceled
		updates = append(updates, update.ByFieldName("status", v.Status))
	}
	if v.Cancellation == nil {
		v.Cancellation = &cancellation
		updates = append(updates, update.ByFieldName("canceled", v.Cancellation))
	}
	return
}

func (v *HappeningBase) RemoveCancellation() (updates []update.Update) {
	if v.Status == HappeningStatusCanceled {
		v.Status = HappeningStatusActive
		updates = append(updates, update.ByFieldName("status", v.Status))
	}
	if v.Cancellation != nil {
		v.Cancellation = nil
		updates = append(updates, update.ByFieldName("canceled", update.DeleteField))
	}
	return updates
}

func (v *HappeningBase) GetSlot(id string) (slot *HappeningSlot) {
	return v.Slots[id]
}

func (v *HappeningBase) HasSlot(id string) bool {
	_, ok := v.Slots[id]
	return ok
}

// Validate returns error if not valid
func (v *HappeningBase) Validate() error {
	switch v.Type {
	case HappeningTypeSingle, HappeningTypeRecurring:
		break
	case "":
		return validation.NewErrRecordIsMissingRequiredField("type")
	default:
		return validation.NewErrBadRecordFieldValue("type", "unknown value: "+v.Type)
	}
	if v.Kind != "" && !IsKnownHappeningKind(v.Kind) {
		return validation.NewErrBadRecordFieldValue("kind", "unknown value: "+v.Kind)
	}
	if v.Title == "" {
		return validation.NewErrRecordIsMissingRequiredField("title")
	}
	if utf8.RuneCountInString(v.Title) > 100 {
		return validation.NewErrBadRequestFieldValue("title", "too long, max 100 characters")
	}
	if utf8.RuneCountInString(v.Summary) > 200 {
		return validation.NewErrBadRequestFieldValue("summary", "too long, max 200 characters")
	}
	if v.Status == "" {
		return validation.NewErrRecordIsMissingRequiredField("status")
	}
	if !IsKnownHappeningStatus(v.Status) {
		return validation.NewErrBadRecordFieldValue("status", fmt.Sprintf("unknown value: '%v'", v.Status))
	}
	if v.Status == HappeningStatusCanceled && v.Cancellation == nil {
		return validation.NewErrRecordIsMissingRequiredField("canceled")
	}
	if v.Cancellation != nil && v.Status != HappeningStatusCanceled && v.Status != HappeningStatusDeleted {
		return validation.NewErrBadRecordFieldValue("canceled", "can be populated only for canceled or deleted happenings, current status="+v.Status)
	}

	if err := dbmodels.ValidateTitle(v.Title); err != nil {
		return err
	}
	if len(v.Slots) == 0 && v.Kind != HappeningKindEvent && (v.SourceLinkedDateTask == nil || v.Type != HappeningTypeSingle || v.Kind != HappeningKindTask || v.Status == HappeningStatusActive) {
		return validation.NewErrRecordIsMissingRequiredField(SlotsField)
	}

	if v.Kind == HappeningKindEvent {
		if err := v.validateEventHappeningBase(); err != nil {
			return validation.NewErrBadRecordFieldValue(SlotsField, err.Error())
		}
	} else if v.SourceLinkedDateTask != nil {
		if err := v.validateSourceLinkedDateTask(); err != nil {
			return validation.NewErrBadRecordFieldValue(SlotsField, err.Error())
		}
	} else {
		for slotID, slot := range v.Slots {
			if strings.TrimSpace(slotID) == "" {
				return validation.NewErrBadRecordFieldValue(SlotsField, "has empty string key")
			}
			// The slot map is CALLER-SUPPLIED on create_happening/add_slot, so
			// `"slots": {"weekly": null}` is a body somebody will post — and
			// HappeningSlot.Validate has a pointer receiver that dereferences
			// immediately, so this was an authenticated remote panic. Found by
			// the role guard's own nil-slot test: nil-checking slots one frame
			// later would have been decorative while this line still panicked.
			// Fifth instance of the validate-before-deref class in this
			// programme.
			if slot == nil {
				return validation.NewErrBadRecordFieldValue(
					fmt.Sprintf("slots[%v]", slotID), "must not be null")
			}
			if err := slot.Validate(); err != nil {
				return validation.NewErrBadRecordFieldValue(fmt.Sprintf("slots[%v]", slotID), err.Error())
			}
		}
	}
	if err := v.WithHappeningPrices.Validate(); err != nil {
		return err // No need for field name as it reported by WithHappeningPrices.Validate()
	}
	if v.Responsibility != nil {
		if v.Kind != HappeningKindTask || v.Type != HappeningTypeRecurring {
			return validation.NewErrBadRecordFieldValue("responsibility", "requires a recurring task happening")
		}
		if err := v.Responsibility.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue("responsibility", err.Error())
		}
	}
	for i, price := range v.Prices {
		if price.ID == "" {
			return validation.NewErrBadRecordFieldValue(fmt.Sprintf("prices[%v].id", i), "empty string value")
		}
	}
	return nil
}

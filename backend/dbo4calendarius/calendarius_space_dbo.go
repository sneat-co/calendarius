package dbo4calendarius

import (
	"fmt"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/strongo/strongoapp/with"
	"github.com/strongo/validation"
)

type CalendarHappeningBrief struct {
	HappeningBase
	dbo4linkage.WithRelated
	// TagsField mirrors the happening record's tags into the denormalized brief
	// the client actually READS. Without it a tag would be stored on the
	// happening and be invisible in the calendar — and, worse, every brief
	// rewrite would drop it (the participant-wipe bug class fixed in v0.6.14:
	// a brief rebuilt from a struct literal loses every field the literal
	// forgets). TestRecurringBriefKeepsTagsWhenParticipantsChange and
	// TestDelayedUpdateHappeningBriefKeepsTags guard that.
	with.TagsField
}

func (v *CalendarHappeningBrief) Validate() error {
	if err := v.HappeningBase.Validate(); err != nil {
		return err
	}
	if err := v.WithRelated.Validate(); err != nil {
		return err
	}
	if err := ValidateHappeningTags(v.Tags); err != nil {
		return err
	}
	return nil
}

// NewCalendarHappeningBriefFromDbo projects a happening record into the
// denormalized brief kept on the calendarius space-module document.
//
// EVERY site that (re)builds a brief must go through this. Five call sites used
// to hand-write the same struct literal, and a struct literal is precisely how
// the participant-wipe defect (fixed in v0.6.14) happened: a literal that
// forgets a field silently ERASES that field on the next rewrite, and nothing
// fails — the data is simply gone. Adding a field to CalendarHappeningBrief is
// now one edit here instead of five edits nobody can be relied upon to make.
//
// A nil dbo yields an EMPTY brief rather than a nil pointer. Returning nil was
// worse than useless: no caller checked it and two dereferenced it immediately
// (delays4calendarius wrote *brief, happening_contact_add called a method on
// it), so the "guard" converted a nil input into a panic one frame further from
// its cause. A nil dbo is a programming error -- every call site passes
// HappeningEntry.Data, which NewHappeningEntry always allocates -- and the
// right answer to an unreachable programming error, in a week that shipped four
// validate-before-deref panic fixes, is not a fifth panic.
func NewCalendarHappeningBriefFromDbo(dbo *HappeningDbo) *CalendarHappeningBrief {
	if dbo == nil {
		return &CalendarHappeningBrief{}
	}
	return &CalendarHappeningBrief{
		HappeningBase: dbo.HappeningBase,
		WithRelated:   dbo.WithRelated,
		TagsField:     dbo.TagsField,
	}
}

const RecurringHappeningsField = "recurringHappenings"
const SlotsField = "slots"

type CalendariusSpaceDbo struct {
	SingleRefs          map[string]SingleCalendarRef       `json:"singleRefs,omitempty" firestore:"singleRefs,omitempty"`
	RecurringHappenings map[string]*CalendarHappeningBrief `json:"recurringHappenings,omitempty" firestore:"recurringHappenings,omitempty"`
}

func (v *CalendariusSpaceDbo) Validate() error {
	for i, rh := range v.RecurringHappenings {
		if err := rh.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue(RecurringHappeningsField, fmt.Errorf("invalid value at index %v: %w", i, err).Error())
		}
		if rh.Type != HappeningTypeRecurring {
			return validation.NewErrBadRecordFieldValue(fmt.Sprintf("recurringHappenings[%v].type", i),
				fmt.Errorf("expected to have value 'recurring' got '%v'", rh.Type).Error())
		}
	}
	return nil
}

func (v *CalendariusSpaceDbo) GetRecurringHappeningBrief(id string) *CalendarHappeningBrief {
	return v.RecurringHappenings[id]
}

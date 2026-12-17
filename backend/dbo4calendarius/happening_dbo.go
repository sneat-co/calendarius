package dbo4calendarius

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sharing/dbo4sharing"
	"github.com/strongo/strongoapp/with"
	"github.com/strongo/validation"
)

// HappeningDbo DTO
type HappeningDbo struct {
	HappeningBase
	PriceRevision int64 `json:"priceRevision,omitempty" firestore:"priceRevision,omitempty"`
	// Version is the canonical optimistic-concurrency revision. A kind=event
	// Happening always has one, moved by every write. Any other Happening has
	// none (0) until the first applied recurring occurrence or participant
	// mutation, and only those mutations move it.
	Version int64 `json:"version,omitempty" firestore:"version,omitempty"`
	with.CreatedFields
	with.TagsField
	dbmodels.WithUserIDs
	with.DatesFields
	dbo4linkage.WithRelatedAndIDs
	WithConfirmationMode

	// TODO: Implement sharing!
	SharedTo *dbo4sharing.To `json:"sharedTo,omitempty" firestore:"sharedTo,omitempty"`

	Description string `json:"description,omitempty" firestore:"description,omitempty"`

	Adjustments HappeningAdjustment `json:"adjustments,omitempty" firestore:"adjustments,omitempty"`

	// ParticipantIDs are opaque consumer principal IDs (contact or user IDs)
	// set through the recurring-schedule and Event Happening contracts. This
	// is the only place they are stored (never receipts or audits). They are
	// not contactus Linkage participants.
	ParticipantIDs []string `json:"participantIDs,omitempty" firestore:"participantIDs,omitempty"`
	// ParticipantsRequestIDs are the SetParticipants request IDs already
	// applied (most recent last, bounded); a repeat is a no-op.
	ParticipantsRequestIDs []string `json:"participantsRequestIDs,omitempty" firestore:"participantsRequestIDs,omitempty"`
	// CreateRequestFingerprint is the payload fingerprint of the idempotent
	// recurring-schedule create request that produced this Happening.
	CreateRequestFingerprint string `json:"createRequestFingerprint,omitempty" firestore:"createRequestFingerprint,omitempty"`
	//dbmodels.WithSpaceDates
	//briefs4contactus.WithMultiSpaceContacts[*briefs4contactus.ContactBrief]
}

// Validate returns error if not valid
func (v *HappeningDbo) Validate() error {
	if err := v.HappeningBase.Validate(); err != nil {
		return err
	}
	if err := v.WithUserIDs.Validate(); err != nil {
		return err
	}
	// ValidateHappeningTags DELEGATES to v.TagsField.Validate() and then adds
	// the calendarius bounds (count, length, case) that the fleet-wide helper
	// deliberately leaves to the owning module. Calling it here rather than
	// TagsField.Validate keeps the record and the brief on one rule.
	if err := ValidateHappeningTags(v.Tags); err != nil {
		return err
	}
	if err := v.DatesFields.Validate(); err != nil {
		return err
	}
	if err := v.Adjustments.Validate(); err != nil {
		return err
	}
	if err := v.WithConfirmationMode.Validate(); err != nil {
		return err
	}
	if v.SharedTo != nil {
		if err := v.SharedTo.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue("sharedTo", err.Error())
		}
	}
	//if err := v.WithSpaceDates.Validate(); err != nil {
	//	return err
	//}
	//if len(v.SpaceIDs) == 0 {
	//	return validation.NewErrRecordIsMissingRequiredField("spaceIDs")
	//}
	for i, level := range v.Levels {
		if l := strings.TrimSpace(level); l == "" {
			return validation.NewErrRecordIsMissingRequiredField(
				fmt.Sprintf("levels[%v]", i),
			)
		} else if l != level {
			return validation.NewErrBadRecordFieldValue(
				fmt.Sprintf("levels[%v]", i),
				fmt.Sprintf("whitespaces at beginning or end: [%v]", level),
			)
		}
	}
	switch v.Type {
	case HappeningTypeSingle:
		if count := len(v.Slots); count > 1 {
			return validation.NewErrBadRecordFieldValue(SlotsField, fmt.Sprintf("single time happening should have only single 'once' slot, got: %v", count))
		}
		if len(v.Dates) == 0 && v.Kind != HappeningKindEvent && (v.SourceLinkedDateTask == nil || v.Status == HappeningStatusActive) {
			return validation.NewErrRecordIsMissingRequiredField("dates")
		}
		//if len(v.TeamDates) == 0 {
		//	return validation.NewErrRecordIsMissingRequiredField("spaceDates")
		//}
	case HappeningTypeRecurring:
		if len(v.Dates) > 0 {
			return validation.NewErrBadRequestFieldValue("dates", "should be empty for 'recurring' happening")
		}
	}
	if v.Kind == HappeningKindEvent {
		if v.Version < 1 || v.Version > calendariusmodels.EventHappeningMaxSafeInteger {
			return validation.NewErrBadRecordFieldValue("version", fmt.Sprintf("must be between 1 and %d", calendariusmodels.EventHappeningMaxSafeInteger))
		}
		if err := (calendariusmodels.EventHappeningAccessScope{
			PrincipalID: v.CreatedBy,
			SpaceID:     "dbo-validation",
		}).Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue("createdBy", err.Error())
		}
		if v.CreatedAt.IsZero() {
			return validation.NewErrRecordIsMissingRequiredField("createdAt")
		}
		if v.CreatedAt.Location() != time.UTC {
			return validation.NewErrBadRecordFieldValue("createdAt", "must use UTC")
		}
		spec, _, _ := v.eventHappeningSpecAndRecurrence()
		if err := spec.Validate(); err != nil {
			return validation.NewErrBadRecordFieldValue("event", err.Error())
		}
		if err := v.eventHappeningPricesProjection().ValidateProjection(); err != nil {
			return validation.NewErrBadRecordFieldValue("prices", err.Error())
		}
		wantDates := eventHappeningDates(spec)
		gotDates := append([]string(nil), v.Dates...)
		slices.Sort(gotDates)
		if !slices.Equal(gotDates, wantDates) {
			return validation.NewErrBadRecordFieldValue("dates", fmt.Sprintf("must equal event schedule dates %v", wantDates))
		}
	}

	if err := v.WithRelatedIDs.Validate(); err != nil {
		return err
	}
	if err := dbo4linkage.ValidateRelatedAndRelatedIDs(v.WithRelated, v.RelatedIDs); err != nil {
		return err
	}

	//if err := v.WithMultiSpaceContacts.Validate(); err != nil {
	//	return err
	//}
	return nil
}

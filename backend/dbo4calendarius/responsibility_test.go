package dbo4calendarius

import (
	"testing"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/stretchr/testify/assert"
)

func TestResponsibilityCompletionDbo_Validate(t *testing.T) {
	ref := calendariusmodels.ResponsibilityOccurrenceRef{
		HappeningID: "h1",
		SlotID:      "s1",
		Date:        "2026-03-30",
	}
	valid := func() *ResponsibilityCompletionDbo {
		return &ResponsibilityCompletionDbo{
			ResponsibilityCompletion: calendariusmodels.ResponsibilityCompletion{
				HappeningID:       ref.HappeningID,
				SlotID:            ref.SlotID,
				Date:              ref.Date,
				OccurrenceKey:     ref.Key(),
				AssignedContactID: "c1",
				CompletedBy:       "u1",
				CompletedAt:       time.Date(2026, 3, 30, 10, 0, 0, 0, time.UTC),
			},
		}
	}

	t.Run("valid", func(t *testing.T) {
		assert.NoError(t, valid().Validate())
	})

	t.Run("empty_occurrence_key", func(t *testing.T) {
		v := valid()
		v.OccurrenceKey = ""
		assert.Error(t, v.Validate())
	})

	t.Run("mismatched_occurrence_key", func(t *testing.T) {
		v := valid()
		v.OccurrenceKey = "mismatched-key"
		assert.Error(t, v.Validate())
	})

	t.Run("missing_assigned_contact_id", func(t *testing.T) {
		v := valid()
		v.AssignedContactID = ""
		assert.Error(t, v.Validate())
	})

	t.Run("missing_completed_by", func(t *testing.T) {
		v := valid()
		v.CompletedBy = ""
		assert.Error(t, v.Validate())
	})

	t.Run("zero_completed_at", func(t *testing.T) {
		v := valid()
		v.CompletedAt = time.Time{}
		assert.Error(t, v.Validate())
	})

	t.Run("non_utc_completed_at", func(t *testing.T) {
		v := valid()
		loc := time.FixedZone("CEST", 2*3600)
		v.CompletedAt = time.Date(2026, 3, 30, 12, 0, 0, 0, loc)
		assert.Error(t, v.Validate())
	})
}

func TestNewResponsibilityCompletionKey(t *testing.T) {
	key := NewResponsibilityCompletionKey("space1", "comp1")
	assert.NotNil(t, key)
	assert.Equal(t, "comp1", key.ID)
}

func TestNewResponsibilityReceiptKey(t *testing.T) {
	key := NewResponsibilityReceiptKey("space1", "rec1")
	assert.NotNil(t, key)
	assert.Equal(t, "rec1", key.ID)
}

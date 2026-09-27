package dto4calendarius

import (
	"testing"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/stretchr/testify/assert"
)

func TestCreateScheduledResponsibilityRequest(t *testing.T) {
	spec := calendariusmodels.ScheduledResponsibilitySpec{
		Title:     "Bathroom cleaning",
		TimeZone:  "Europe/Dublin",
		FirstDate: "2026-09-07",
		Weekday:   "mo",
		StartTime: "18:00",
		Assignment: calendariusmodels.ResponsibilityAssignmentPolicy{
			Mode:             calendariusmodels.ResponsibilityAssignmentRotating,
			RosterContactIDs: []string{"a", "b", "c"},
		},
	}

	req := CreateScheduledResponsibilityRequest{
		SpaceID:   coretypes.SpaceID("space1"),
		RequestID: "req1",
		Spec:      spec,
	}

	assert.NoError(t, req.Validate())
	contract := req.Contract()
	assert.Equal(t, "req1", contract.RequestID)
	assert.Equal(t, spec, contract.Spec)

	// Missing SpaceID
	reqInvalid := req
	reqInvalid.SpaceID = ""
	assert.Error(t, reqInvalid.Validate())

	// Invalid spec (missing Title)
	reqInvalidSpec := req
	reqInvalidSpec.Spec.Title = ""
	assert.Error(t, reqInvalidSpec.Validate())
}

func TestCompleteResponsibilityOccurrenceRequest(t *testing.T) {
	ref := calendariusmodels.ResponsibilityOccurrenceRef{
		HappeningID: "h1",
		SlotID:      "s1",
		Date:        "2026-09-07",
		Start:       time.Date(2026, 9, 7, 18, 0, 0, 0, time.UTC),
		End:         time.Date(2026, 9, 7, 19, 0, 0, 0, time.UTC),
	}

	req := CompleteResponsibilityOccurrenceRequest{
		SpaceID:   coretypes.SpaceID("space1"),
		RequestID: "req1",
		Ref:       ref,
	}

	assert.NoError(t, req.Validate())
	contract := req.Contract()
	assert.Equal(t, "req1", contract.RequestID)
	assert.Equal(t, ref, contract.Ref)

	// Missing SpaceID
	reqInvalid := req
	reqInvalid.SpaceID = ""
	assert.Error(t, reqInvalid.Validate())

	// Invalid ref (missing HappeningID)
	reqInvalidRef := req
	reqInvalidRef.Ref.HappeningID = ""
	assert.Error(t, reqInvalidRef.Validate())
}

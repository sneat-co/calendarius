package dto4calendarius

import (
	"fmt"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

type CreateScheduledResponsibilityRequest struct {
	SpaceID         coretypes.SpaceID                                `json:"spaceID"`
	RequestID       string                                           `json:"requestID"`
	Spec            calendariusmodels.ScheduledResponsibilitySpec    `json:"spec"`
	HappeningFields *calendariusmodels.ResponsibilityHappeningFields `json:"happeningFields,omitempty"`
}

func (v CreateScheduledResponsibilityRequest) Validate() error {
	if v.SpaceID == "" {
		return fmt.Errorf("spaceID is required")
	}
	return v.Contract().Validate()
}

func (v CreateScheduledResponsibilityRequest) Contract() calendariusmodels.CreateScheduledResponsibilityRequest {
	return calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: v.RequestID, Spec: v.Spec, HappeningFields: v.HappeningFields}
}

type CompleteResponsibilityOccurrenceRequest struct {
	SpaceID   coretypes.SpaceID                             `json:"spaceID"`
	RequestID string                                        `json:"requestID"`
	Ref       calendariusmodels.ResponsibilityOccurrenceRef `json:"ref"`
}

func (v CompleteResponsibilityOccurrenceRequest) Validate() error {
	if v.SpaceID == "" {
		return fmt.Errorf("spaceID is required")
	}
	return v.Contract().Validate()
}

func (v CompleteResponsibilityOccurrenceRequest) Contract() calendariusmodels.CompleteResponsibilityOccurrenceRequest {
	return calendariusmodels.CompleteResponsibilityOccurrenceRequest{RequestID: v.RequestID, Ref: v.Ref}
}

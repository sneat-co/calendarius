package dto4calendarius

import (
	"strconv"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/strongo/validation"
)

// HappeningPricesRequest adds prices to happening
type HappeningPricesRequest struct {
	HappeningRequest
	dbo4calendarius.WithHappeningPrices
	Reason string `json:"reason,omitempty"`
}

// Validate returns error if not valid
func (v HappeningPricesRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	if len(v.Prices) == 0 {
		return validation.NewErrRequestIsMissingRequiredField("prices")
	}
	if err := v.WithHappeningPrices.Validate(); err != nil {
		return err
	}
	if len(v.Reason) > 500 {
		return validation.NewErrBadRequestFieldValue("reason", "maximum length is 500")
	}
	return nil
}

// DeleteHappeningPricesRequest adds prices to happening
type DeleteHappeningPricesRequest struct {
	HappeningRequest
	PriceIDs []string `json:"priceIDs"`
	Reason   string   `json:"reason,omitempty"`
}

func (v DeleteHappeningPricesRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	if len(v.PriceIDs) == 0 {
		return validation.NewErrRequestIsMissingRequiredField("priceIDs")
	}
	if len(v.Reason) > 500 {
		return validation.NewErrBadRequestFieldValue("reason", "maximum length is 500")
	}
	for i, id := range v.PriceIDs {
		if id == "" {
			return validation.NewErrBadRecordFieldValue("priceIDs["+strconv.Itoa(i)+"]", "empty value")
		}
		for j, id2 := range v.PriceIDs {
			if i != j && id == id2 {
				return validation.NewErrBadRecordFieldValue("priceIDs", "duplicate price ContactID: "+id)
			}
		}
	}
	return nil
}

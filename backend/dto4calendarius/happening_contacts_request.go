package dto4calendarius

import (
	"fmt"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/strongo/validation"
)

type HappeningContactsRequest struct {
	HappeningRequest
	Contacts []dbo4linkage.ShortSpaceModuleItemRef `json:"contacts"`
}

func (v HappeningContactsRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	// These are REQUEST fields, so a malformed one is a BAD REQUEST (400).
	// validation.NewErrBadRecordFieldValue wraps errBadRecord, which
	// IsBadRequestError does NOT match -- so it falls through to a 500. Using it
	// here meant a caller sending a malformed contact ref got a server error for
	// their own bad input, which is the same wrong answer the nil-To panic gave,
	// just by a tidier route.
	if len(v.Contacts) == 0 {
		return validation.NewErrBadRequestFieldValue("contacts", "must not be empty")
	}
	for i, contact := range v.Contacts {
		if err := contact.Validate(); err != nil {
			return validation.NewErrBadRequestFieldValue(fmt.Sprintf("contacts[%d]", i), err.Error())
		}
	}
	return nil
}

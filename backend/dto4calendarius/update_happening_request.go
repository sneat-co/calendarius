package dto4calendarius

import (
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/strongo/validation"
)

type UpdateHappeningRequest struct {
	HappeningRequest
	Title       string `json:"title"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`

	// Tags is a POINTER on purpose: this is a partial update, and the three
	// fields above are "always sent" while tags are not.
	//
	//	absent / null  -> nil        -> leave the stored tags exactly as they are
	//	[]             -> &[]        -> clear the tags
	//	["guitar"]     -> &["guitar"] -> replace the tags
	//
	// A plain []string would make every already-deployed client — which sends
	// only title/summary/description — silently WIPE the tags of any happening
	// it edited. That is the same shape of defect as the participant wipe, and
	// the pointer is what makes "did not mention it" distinguishable from
	// "asked for none".
	Tags *[]string `json:"tags,omitempty"`
}

func (v UpdateHappeningRequest) Validate() error {
	if err := v.HappeningRequest.Validate(); err != nil {
		return err
	}
	if v.Title == "" {
		return validation.NewErrRecordIsMissingRequiredField("title")
	}
	if len(v.Title) > 100 {
		return validation.NewErrBadRequestFieldValue("title", "too long")
	}
	if len(v.Summary) > 200 {
		return validation.NewErrBadRequestFieldValue("summary", "too long")
	}
	if len(v.Description) > 5000 {
		return validation.NewErrBadRequestFieldValue("description", "too long")
	}
	// Validate the NORMALIZED form, which is what will be stored: a caller
	// sending "Guitar " must not be refused for a difference a filter cannot
	// see. These are REQUEST fields, so a genuinely bad value is a 400 — see
	// the note in HappeningContactsRequest.Validate about
	// NewErrBadRecordFieldValue falling through to a 500.
	if v.Tags != nil {
		if err := dbo4calendarius.ValidateHappeningTags(v.NormalizedTags()); err != nil {
			return validation.NewErrBadRequestFieldValue(dbo4calendarius.TagsField, err.Error())
		}
	}
	return nil
}

// NormalizedTags returns the canonical tag list this request asks to store, or
// nil when the request does not mention tags at all. Note that a request
// explicitly clearing the tags also yields nil — callers must test v.Tags != nil
// to tell "clear them" from "leave them alone".
func (v UpdateHappeningRequest) NormalizedTags() []string {
	if v.Tags == nil {
		return nil
	}
	return dbo4calendarius.NormalizeHappeningTags(*v.Tags)
}

package dto4calendarius

import (
	"unicode/utf8"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/strongo/validation"
)

type UpdateHappeningRequest struct {
	HappeningRequest

	// Title is a POINTER for the same reason Summary and Description are, and
	// the reason is not symmetry: a tag-only save had to send a title, so the
	// UI read one off the loaded happening and posted it back. That is a
	// last-write-wins rename on every tag edit — add a tag from a stale page
	// and you silently undo somebody else's rename — and it made saving a tag
	// IMPOSSIBLE on a happening whose title the client had not loaded (the form
	// refused locally rather than send a request that would 400).
	//
	//	absent / null -> nil     -> leave the stored title exactly as it is
	//	""            -> &""     -> 400: a happening may not become untitled
	//	"text"        -> &"text" -> rename
	//
	// Every deployed client sends a title and keeps its exact behaviour. The
	// only reachable difference is that omitting the key is now a no-op instead
	// of a 400 — which is what makes `update_happening_texts` an honest partial
	// update rather than three fields pretending to be one form submit.
	//
	// Note the empty-title answer moved from NewErrRecordIsMissingRequiredField
	// to a 400: that constructor wraps errBadRecord, which IsBadRequestError
	// does NOT match, so an empty title used to answer a caller's own bad input
	// with a 500. Same defect the participant DTO documents, same fix.
	Title *string `json:"title,omitempty"`

	// Summary and Description are POINTERS for exactly the reason Tags is.
	//
	// They used to be plain strings, documented as "always sent" -- and they
	// were not. An absent key decoded to "" and the worker then wrote "" over
	// whatever was stored, so ANY caller that did not resend them ERASED them.
	// That was not hypothetical: this feature's own tag-save path sends
	// {spaceID, happeningID, title, tags}, and so does the happening-title
	// modal, so adding one tag or renaming a lesson silently destroyed a
	// school's "Bring your own guitar. Parents welcome." description. It is the
	// participant-wipe defect one layer up, reproduced by the very change that
	// cites it six times.
	//
	//	absent / null -> nil  -> leave the stored text exactly as it is
	//	""            -> &""  -> clear it
	//	"text"        -> &"text" -> replace it
	//
	// Strictly additive on the wire by the same argument as Tags: a client that
	// sends the fields keeps its exact behaviour, and a client that omits them
	// stops destroying data.
	Summary     *string `json:"summary,omitempty"`
	Description *string `json:"description,omitempty"`

	// Tags is a POINTER on purpose, and now every field of this request is one:
	// a request says only what it MEANS to change.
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
	if v.Title != nil {
		if *v.Title == "" {
			return validation.NewErrBadRequestFieldValue("title", "must not be empty")
		}
		if utf8.RuneCountInString(*v.Title) > 100 {
			return validation.NewErrBadRequestFieldValue("title", "too long")
		}
	}
	if v.Summary != nil && utf8.RuneCountInString(*v.Summary) > 200 {
		return validation.NewErrBadRequestFieldValue("summary", "too long")
	}
	if v.Description != nil && utf8.RuneCountInString(*v.Description) > 5000 {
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

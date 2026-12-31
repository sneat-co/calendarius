package dto4calendarius

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ptrTo is the &"literal" Go will not let you write. Summary and Description
// are pointers so that ABSENT can mean "leave the stored text alone" -- see the
// DTO's rationale.
func ptrTo[T any](v T) *T { return &v }

func TestUpdateHappeningRequest_Validate(t *testing.T) {
	tests := []struct {
		name    string
		req     UpdateHappeningRequest
		wantErr bool
	}{
		{"valid", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Title:            ptrTo("New title"),
		}, false},
		// Absent title is a NO-OP now, not a 400: a tag-only save mentions no
		// text field at all, and a partial update that forced callers to resend
		// a title made every tag edit a last-write-wins rename.
		{"absent_title_is_a_no_op", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Tags:             &[]string{"guitar"},
		}, false},
		{"empty_title_is_still_refused", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Title:            ptrTo(""),
		}, true},
		{"valid_with_summary_and_description", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Title:            ptrTo("New title"),
			Summary:          ptrTo("A summary"),
			Description:      ptrTo("A description"),
		}, false},
		{"invalid_happening_request", UpdateHappeningRequest{
			HappeningRequest: HappeningRequest{},
			Title:            ptrTo("New title"),
		}, true},
		{"title_too_long", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Title:            ptrTo(strings.Repeat("a", 101)),
		}, true},
		{"summary_too_long", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Title:            ptrTo("New title"),
			Summary:          ptrTo(strings.Repeat("a", 201)),
		}, true},
		{"description_too_long", UpdateHappeningRequest{
			HappeningRequest: validHappeningRequest(),
			Title:            ptrTo("New title"),
			Description:      ptrTo(strings.Repeat("a", 5001)),
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

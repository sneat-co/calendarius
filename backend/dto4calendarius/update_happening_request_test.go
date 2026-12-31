package dto4calendarius

import (
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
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

// The web counts characters, so the limits do too, also for Cyrillic text.
func TestUpdateHappeningRequest_LimitsCountCharacters(t *testing.T) {
	for name, tc := range map[string]struct {
		limit int
		set   func(*UpdateHappeningRequest, *string)
	}{
		"title":       {100, func(r *UpdateHappeningRequest, s *string) { r.Title = s }},
		"summary":     {200, func(r *UpdateHappeningRequest, s *string) { r.Summary = s }},
		"description": {5000, func(r *UpdateHappeningRequest, s *string) { r.Description = s }},
	} {
		t.Run(name, func(t *testing.T) {
			request := UpdateHappeningRequest{HappeningRequest: HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: "space1"}, HappeningID: "h1",
			}}
			longest := strings.Repeat("ж", tc.limit)
			tc.set(&request, &longest)
			if err := request.Validate(); err != nil {
				t.Fatalf("%d characters: %v", tc.limit, err)
			}
			longer := longest + "ж"
			tc.set(&request, &longer)
			if err := request.Validate(); err == nil {
				t.Fatalf("%d characters must be refused", tc.limit+1)
			}
		})
	}
}

package facade4calendarius

import (
	"context"
	"testing"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

// TestCreateHappeningRefusesMissingHappeningWithoutPanicking is R5.6.
//
// CreateHappening used to dereference request.Happening (to trim its Title)
// BEFORE request.Validate() ran three lines later -- and Validate() is the
// thing that nil-checks Happening. So a JSON body with no "happening" key (or
// an explicit "happening": null) reached a nil-pointer field write and
// panicked: an authenticated remote 500, no mutation (the panic precedes every
// write). Pre-existing since the repo was extracted from the monolith; not
// introduced by this fix.
//
// This is the fourth instance of one class in this security programme -- PR
// #187's NewSpaceKey, the nil-`To` invite panic, NewContactKey, and now this
// one. All four are caller-controlled input reaching a panicking
// deref/constructor ahead of the request validator.
func TestCreateHappeningRefusesMissingHappeningWithoutPanicking(t *testing.T) {
	ctxWithUser := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	request := dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		// Happening deliberately left nil -- the shape of a body with no
		// "happening" key at all.
	}

	var err error
	if !assertNotPanics(t, func() { _, err = CreateHappening(ctxWithUser, request) }) {
		return
	}
	if err == nil {
		t.Fatal("BUG (R5.6): create_happening accepted a request with no happening")
	}
	if !validation.IsBadRequestError(err) {
		t.Fatalf("a missing required field must be a bad-request refusal (400) satisfying"+
			" validation.IsBadRequestError, got: %v", err)
	}
}

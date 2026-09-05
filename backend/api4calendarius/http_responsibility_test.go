package api4calendarius

import (
	"errors"
	"testing"

	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func TestResponsibilityHTTPError(t *testing.T) {
	unauthorized := responsibilityHTTPError(contract4calendarius.ErrResponsibilityUnauthorized)
	if !errors.Is(unauthorized, facade.ErrForbidden) || !errors.Is(unauthorized, contract4calendarius.ErrResponsibilityUnauthorized) {
		t.Fatalf("unauthorized error lost its HTTP policy or domain identity: %v", unauthorized)
	}
	invalid := responsibilityHTTPError(contract4calendarius.ErrResponsibilityInvalid)
	if !validation.IsBadRequestError(invalid) {
		t.Fatalf("invalid error lost its HTTP policy: %v", invalid)
	}
	unexpected := errors.New("storage failure")
	if got := responsibilityHTTPError(unexpected); got != unexpected {
		t.Fatalf("unexpected error changed: %v", got)
	}
}

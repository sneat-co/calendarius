package api4calendarius

import (
	"errors"
	"net/http"
	"testing"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
)

func TestFinancialAgreementSaveHTTPErrorClassification(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{facade4calendarius.ErrFinancialAgreementConflict, http.StatusConflict, "conflict"},
		{facade4calendarius.ErrFinancialAgreementNotFound, http.StatusBadRequest, "invalid_request"},
		{facade4calendarius.ErrFinancialAgreementInvalidRequest, http.StatusBadRequest, "invalid_request"},
		{entityreferences.MissingError{IDs: []string{"missing"}}, http.StatusBadRequest, "invalid_request"},
		{facade.ErrUnauthorized, http.StatusForbidden, "forbidden"},
		{errors.New("storage unavailable"), http.StatusInternalServerError, "internal"},
	}
	for _, test := range tests {
		status, code, _ := financialAgreementSaveHTTPError(test.err)
		if status != test.status || code != test.code {
			t.Fatalf("err=%v status=%d code=%q", test.err, status, code)
		}
	}
}

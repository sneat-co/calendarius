package api4calendarius

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
)

func TestReadFinancialAgreementMalformedRequestReturnsHTTP400(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		readRequest := request.(*facade4calendarius.FinancialAgreementReadRequest)
		*readRequest = facade4calendarius.FinancialAgreementReadRequest{OwnerSpaceID: "bad/space", AgreementID: "agreement-1", HistoryLimit: 10}
		return facade.NewContextWithUserID(context.Background(), "user-1"), nil
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_read", strings.NewReader(`{}`))
	httpReadFinancialAgreement(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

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

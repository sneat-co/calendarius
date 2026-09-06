package api4calendarius

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
)

func TestFinancialAgreementChargesMalformedRequestReturnsHTTP400(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		query := request.(*calendariusmodels.FinancialAgreementChargeQuery)
		*query = calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: "bad/space", FromMonthISO: "2026-09", Months: 1, PageSize: 10}
		return facade.NewContextWithUserID(context.Background(), "user-1"), nil
	}
	w := httptest.NewRecorder()
	httpListFinancialAgreementCharges(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreement_charges", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

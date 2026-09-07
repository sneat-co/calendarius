package api4calendarius

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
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

func TestListFinancialAgreementsDecodesTargetedRequest(t *testing.T) {
	baseCtx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	space := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID("space1"))
	space.Data.Type, space.Data.Status, space.Data.Title = coretypes.SpaceTypeGroup, dbmodels.StatusActive, "Housemates"
	space.Data.UserIDs = []string{"user-1"}
	space.Data.CreatedAt, space.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	space.Data.CreatedBy, space.Data.UpdatedBy, space.Data.Version = "user-1", "user-1", 1
	if err := db.RunReadwriteTransaction(baseCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Insert(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	decoded := false
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		listRequest, ok := request.(*calendariusmodels.FinancialAgreementListRequest)
		if !ok {
			t.Fatalf("decoded request type %T", request)
		}
		decoded = true
		*listRequest = calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: "space1", HappeningID: "happening-1", PageSize: 10}
		return facade.NewContextWithUserID(facade.WithSneatDB(baseCtx, db), "user-1"), nil
	}
	w := httptest.NewRecorder()
	httpListFinancialAgreements(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_list", strings.NewReader(`{}`)))
	if !decoded || w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"agreements":[]`) {
		t.Fatalf("decoded=%v status=%d body=%s", decoded, w.Code, w.Body.String())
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

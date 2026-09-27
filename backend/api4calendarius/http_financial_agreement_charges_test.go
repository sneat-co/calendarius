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
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestFinancialAgreementChargesMalformedRequestReturnsHTTP400(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpListFinancialAgreementCharges(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreement_charges", strings.NewReader(`{}`)))

	// 2. Validate error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		query := request.(*calendariusmodels.FinancialAgreementChargeQuery)
		*query = calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: "bad/space", FromMonthISO: "2026-09", Months: 1, PageSize: 10}
		return facade.NewContextWithUserID(context.Background(), "user-1"), nil
	}
	w = httptest.NewRecorder()
	httpListFinancialAgreementCharges(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreement_charges", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestFinancialAgreementCharges_ErrorsAndSuccess(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	errorCases := []struct {
		err          error
		expectedCode int
	}{
		{calendariusmodels.ErrFinancialOccurrenceUnauthorized, http.StatusForbidden},
		{facade4calendarius.ErrFinancialAgreementChargeCursor, http.StatusBadRequest},
		{errors.New("db failure"), http.StatusInternalServerError},
	}

	for _, ec := range errorCases {
		ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
			return nil, ec.err
		})
		userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
			query := request.(*calendariusmodels.FinancialAgreementChargeQuery)
			*query = calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: "space1", FromMonthISO: "2026-09", Months: 1, PageSize: 10}
			return userCtxWithErr, nil
		}
		w := httptest.NewRecorder()
		httpListFinancialAgreementCharges(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreement_charges", strings.NewReader(`{}`)))
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d", ec.expectedCode, ec.err, w.Code)
		}
	}

	// Success with seeded space
	baseCtx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	space := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID("space1"))
	space.Data.Type, space.Data.Status, space.Data.Title = coretypes.SpaceTypeGroup, dbmodels.StatusActive, "Housemates"
	space.Data.UserIDs = []string{"user-1"}
	space.Data.CreatedAt, space.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	space.Data.CreatedBy, space.Data.UpdatedBy, space.Data.Version = "user-1", "user-1", 1
	if err := db.RunReadwriteTransaction(baseCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Insert(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}

	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(baseCtx, db), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		query := request.(*calendariusmodels.FinancialAgreementChargeQuery)
		*query = calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: "space1", FromMonthISO: "2026-09", Months: 1, PageSize: 10}
		return userCtx, nil
	}
	w := httptest.NewRecorder()
	httpListFinancialAgreementCharges(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreement_charges", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

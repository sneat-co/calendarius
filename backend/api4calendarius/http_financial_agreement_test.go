package api4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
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

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpReadFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_read", strings.NewReader(`{}`)))

	// 2. Validate error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		readRequest := request.(*facade4calendarius.FinancialAgreementReadRequest)
		*readRequest = facade4calendarius.FinancialAgreementReadRequest{OwnerSpaceID: "bad/space", AgreementID: "agreement-1", HistoryLimit: 10}
		return facade.NewContextWithUserID(context.Background(), "user-1"), nil
	}
	w = httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_read", strings.NewReader(`{}`))
	httpReadFinancialAgreement(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestReadFinancialAgreement_ErrorsAndSuccess(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	errorCases := []struct {
		err          error
		expectedCode int
	}{
		{facade4calendarius.ErrFinancialAgreementNotFound, http.StatusNotFound},
		{facade.ErrUnauthorized, http.StatusForbidden},
		{errors.New("db error"), http.StatusInternalServerError},
	}

	for _, ec := range errorCases {
		ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
			return nil, ec.err
		})
		userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
			readRequest := request.(*facade4calendarius.FinancialAgreementReadRequest)
			*readRequest = facade4calendarius.FinancialAgreementReadRequest{OwnerSpaceID: "space1", AgreementID: "agreement-1", HistoryLimit: 10}
			return userCtxWithErr, nil
		}
		w := httptest.NewRecorder()
		httpReadFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_read", strings.NewReader(`{}`)))
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d", ec.expectedCode, ec.err, w.Code)
		}
	}
}

func TestReadFinancialAgreementOffer(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpReadFinancialAgreementOffer(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_offer_read", strings.NewReader(`{}`)))

	// 2. Validate error
	userCtx := facade.NewContextWithUserID(context.Background(), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*facade4calendarius.FinancialAgreementOfferReadRequest)
		*req = facade4calendarius.FinancialAgreementOfferReadRequest{OwnerSpaceID: "bad/space"}
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpReadFinancialAgreementOffer(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_offer_read", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}

	// 3. Error cases
	errorCases := []struct {
		err          error
		expectedCode int
	}{
		{facade4calendarius.ErrFinancialAgreementNotFound, http.StatusInternalServerError},
		{facade.ErrUnauthorized, http.StatusUnauthorized},
		{errors.New("db error"), http.StatusInternalServerError},
	}
	for _, ec := range errorCases {
		ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
			return nil, ec.err
		})
		userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
			req := request.(*facade4calendarius.FinancialAgreementOfferReadRequest)
			*req = facade4calendarius.FinancialAgreementOfferReadRequest{OwnerSpaceID: "space1", AgreementID: "a1", PartySpaceID: "party1"}
			return userCtxWithErr, nil
		}
		w = httptest.NewRecorder()
		httpReadFinancialAgreementOffer(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_offer_read", strings.NewReader(`{}`)))
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d", ec.expectedCode, ec.err, w.Code)
		}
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

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpListFinancialAgreements(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_list", strings.NewReader(`{}`)))

	// 2. Validate error
	userCtx := facade.NewContextWithUserID(context.Background(), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.FinancialAgreementListRequest)
		*req = calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: "bad/space"}
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpListFinancialAgreements(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_list", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}

	// 3. Error with ErrFinancialAgreementListCursor
	ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
		return nil, facade4calendarius.ErrFinancialAgreementListCursor
	})
	userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.FinancialAgreementListRequest)
		*req = calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: "space1", HappeningID: "happening-1", PageSize: 10}
		return userCtxWithErr, nil
	}
	w = httptest.NewRecorder()
	httpListFinancialAgreements(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_list", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cursor error, got %d", w.Code)
	}

	// 4. Success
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
	w = httptest.NewRecorder()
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

func TestSaveFinancialAgreement(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpSaveFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_save", strings.NewReader(`{}`)))

	// 2. Validate error
	userCtx := facade.NewContextWithUserID(context.Background(), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.SaveFinancialAgreementRequest)
		*req = calendariusmodels.SaveFinancialAgreementRequest{OwnerSpaceID: "bad/space"}
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpSaveFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_save", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}

	// 3. Error case
	ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
		return nil, facade4calendarius.ErrFinancialAgreementConflict
	})
	userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.SaveFinancialAgreementRequest)
		*req = calendariusmodels.SaveFinancialAgreementRequest{
			OwnerSpaceID:        "space1",
			ReportingSpaceID:    "space1",
			AgreementID:         "agreement-1",
			EnrollmentID:        "enrollment-1",
			HappeningID:         "h1",
			PriceID:             "p1",
			Quantity:            1,
			OperationID:         "op1",
			State:               calendariusmodels.FinancialAgreementStateOffered,
			ReportingSpaceSide:  calendariusmodels.FinancialAgreementSidePayer,
			EffectiveFromISO:    "2026-09-01",
			Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"}, Shares: 1}},
			Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space2"}, Shares: 1}},
			ContactAttributions: []calendariusmodels.FinancialAttributionWeight{},
			AssetAttributions:   []calendariusmodels.FinancialAttributionWeight{},
		}
		return userCtxWithErr, nil
	}
	w = httptest.NewRecorder()
	httpSaveFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_save", strings.NewReader(`{}`)))
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", w.Code)
	}
}

func TestResolveFinancialEnrollment(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpResolveFinancialEnrollment(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_enrollments_resolve", strings.NewReader(`{}`)))

	// 2. Validate error
	userCtx := facade.NewContextWithUserID(context.Background(), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.ResolveFinancialEnrollmentRequest)
		*req = calendariusmodels.ResolveFinancialEnrollmentRequest{OwnerSpaceID: "bad/space"}
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpResolveFinancialEnrollment(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_enrollments_resolve", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}

	// 3. Error cases
	errorCases := []struct {
		err          error
		expectedCode int
	}{
		{facade4calendarius.ErrFinancialEnrollmentConflict, http.StatusConflict},
		{facade4calendarius.ErrFinancialAgreementNotFound, http.StatusBadRequest},
		{facade.ErrUnauthorized, http.StatusForbidden},
		{errors.New("db error"), http.StatusInternalServerError},
	}
	for _, ec := range errorCases {
		ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
			return nil, ec.err
		})
		userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
			req := request.(*calendariusmodels.ResolveFinancialEnrollmentRequest)
			*req = calendariusmodels.ResolveFinancialEnrollmentRequest{
				OwnerSpaceID: "space1",
				HappeningID:  "h1",
				OperationID:  "op1",
				Scope:        calendariusmodels.FinancialEnrollmentScope{Kind: calendariusmodels.FinancialEnrollmentScopeWholeHappening, Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{}},
			}
			return userCtxWithErr, nil
		}
		w = httptest.NewRecorder()
		httpResolveFinancialEnrollment(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_enrollments_resolve", strings.NewReader(`{}`)))
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d", ec.expectedCode, ec.err, w.Code)
		}
	}
}

func TestConfirmAndRevokeFinancialAgreement(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	httpConfirmFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_confirm", strings.NewReader(`{}`)))
	w = httptest.NewRecorder()
	httpRevokeFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_revoke", strings.NewReader(`{}`)))

	// 2. Validate error
	userCtx := facade.NewContextWithUserID(context.Background(), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		switch req := request.(type) {
		case *calendariusmodels.ConfirmFinancialAgreementRequest:
			*req = calendariusmodels.ConfirmFinancialAgreementRequest{OwnerSpaceID: "bad/space"}
		case *calendariusmodels.RevokeFinancialAgreementGrantRequest:
			*req = calendariusmodels.RevokeFinancialAgreementGrantRequest{OwnerSpaceID: "bad/space"}
		}
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpConfirmFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_confirm", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	w = httptest.NewRecorder()
	httpRevokeFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_revoke", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}

	// 3. Error case via writeFinancialAgreementCommandError
	errorCases := []struct {
		err          error
		expectedCode int
	}{
		{facade4calendarius.ErrFinancialAgreementConflict, http.StatusConflict},
		{facade4calendarius.ErrFinancialAgreementPartyConflict, http.StatusConflict},
		{facade4calendarius.ErrFinancialAgreementNotFound, http.StatusNotFound},
		{facade.ErrUnauthorized, http.StatusForbidden},
		{errors.New("db error"), http.StatusInternalServerError},
	}
	for _, ec := range errorCases {
		ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
			return nil, ec.err
		})
		userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
			switch req := request.(type) {
			case *calendariusmodels.ConfirmFinancialAgreementRequest:
				*req = calendariusmodels.ConfirmFinancialAgreementRequest{
					OwnerSpaceID: "space1", ReportingSpaceID: "space1", AgreementID: "a1", OperationID: "op1",
					ExpectedRevision: 1, TermsRevision: 1,
					Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"},
				}
			case *calendariusmodels.RevokeFinancialAgreementGrantRequest:
				*req = calendariusmodels.RevokeFinancialAgreementGrantRequest{
					OwnerSpaceID: "space1", ReportingSpaceID: "space1", AgreementID: "a1", OperationID: "op1",
					ExpectedRevision: 1, TermsRevision: 1,
					Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"},
				}
			}
			return userCtxWithErr, nil
		}
		w = httptest.NewRecorder()
		httpConfirmFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_confirm", strings.NewReader(`{}`)))
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d", ec.expectedCode, ec.err, w.Code)
		}
		w = httptest.NewRecorder()
		httpRevokeFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_revoke", strings.NewReader(`{}`)))
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d", ec.expectedCode, ec.err, w.Code)
		}
	}
}

func TestFinancialAgreement_FullHTTPFlow(t *testing.T) {
	baseCtx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(baseCtx, db), "user-1")

	seedSpace := func(spaceID coretypes.SpaceID) {
		space := dbo4spaceus.NewSpaceEntry(spaceID)
		space.Data.Type, space.Data.Status, space.Data.Title = coretypes.SpaceTypeFamily, dbmodels.StatusActive, "Family Space"
		space.Data.CountryID = "IE"
		space.Data.UserIDs = []string{"user-1"}
		space.Data.CreatedAt, space.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
		space.Data.CreatedBy, space.Data.UpdatedBy, space.Data.Version = "user-1", "user-1", 1
		if err := db.RunReadwriteTransaction(baseCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Set(ctx, space.Record)
		}); err != nil {
			t.Fatal(err)
		}
	}
	seedSpace("space1")
	seedSpace("space2")

	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Tennis"
	happening.UserIDs = []string{"user-1"}
	happening.Prices = []*dbo4calendarius.HappeningPrice{
		{
			ID:     "p1",
			Amount: money.NewAmount(money.CurrencyEUR, 5000),
			Term:   dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1},
		},
	}
	happening.PriceRevision = 1
	happening.RelatedIDs = []string{"-"}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		}},
	}
	happeningRec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey("space1", "hap1"), happening)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	brief := &dbo4calendarius.CalendarHappeningBrief{HappeningBase: happening.HappeningBase}
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
		"hap1": brief,
	}
	moduleRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey("space1", const4calendarius.ExtensionID), moduleDbo)

	if err := db.RunReadwriteTransaction(baseCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, happeningRec); err != nil {
			return err
		}
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatal(err)
	}

	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()

	// 1. Resolve Financial Enrollment
	enrollReq := calendariusmodels.ResolveFinancialEnrollmentRequest{
		OwnerSpaceID: "space1",
		HappeningID:  "hap1",
		OperationID:  "op-enroll-1",
		Scope: calendariusmodels.FinancialEnrollmentScope{
			Kind:     calendariusmodels.FinancialEnrollmentScopeWholeHappening,
			Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{},
		},
	}
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.ResolveFinancialEnrollmentRequest)
		*req = enrollReq
		return userCtx, nil
	}
	w := httptest.NewRecorder()
	httpResolveFinancialEnrollment(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_enrollments_resolve", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("resolve enrollment failed: %d, body: %s", w.Code, w.Body.String())
	}
	var enrollResp calendariusmodels.ResolveFinancialEnrollmentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &enrollResp); err != nil {
		t.Fatal(err)
	}
	enrollmentID := enrollResp.EnrollmentID

	// 2. Save Financial Agreement
	saveReq := calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID:          "space1",
		ReportingSpaceID:      "space2",
		AgreementID:           "agreement-1",
		EnrollmentID:          enrollmentID,
		HappeningID:           "hap1",
		PriceID:               "p1",
		ExpectedPriceRevision: 1,
		Quantity:              1,
		OperationID:           "op-save-1",
		ExpectedRevision:      0,
		State:                 calendariusmodels.FinancialAgreementStateOffered,
		ReportingSpaceSide:    calendariusmodels.FinancialAgreementSideReceiver,
		Payers:                []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"}, Shares: 1}},
		Receivers:             []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space2"}, Shares: 1}},
		ContactAttributions:   []calendariusmodels.FinancialAttributionWeight{},
		AssetAttributions:     []calendariusmodels.FinancialAttributionWeight{},
		EffectiveFromISO:      "2026-09-01",
	}
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.SaveFinancialAgreementRequest)
		*req = saveReq
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpSaveFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_save", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("save agreement failed: %d, body: %s", w.Code, w.Body.String())
	}

	// 3. Read Financial Agreement
	readReq := facade4calendarius.FinancialAgreementReadRequest{
		OwnerSpaceID: "space1",
		AgreementID:  "agreement-1",
		HistoryLimit: 10,
	}
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*facade4calendarius.FinancialAgreementReadRequest)
		*req = readReq
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpReadFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_read", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("read agreement failed: %d, body: %s", w.Code, w.Body.String())
	}

	// 4. Read Financial Agreement Offer
	offerReq := facade4calendarius.FinancialAgreementOfferReadRequest{
		OwnerSpaceID: "space1",
		AgreementID:  "agreement-1",
		PartySpaceID: "space2",
	}
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*facade4calendarius.FinancialAgreementOfferReadRequest)
		*req = offerReq
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpReadFinancialAgreementOffer(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_offer_read", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("read offer failed: %d, body: %s", w.Code, w.Body.String())
	}

	// 5. Confirm Financial Agreement
	confirmReq := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: "space2",
		OwnerSpaceID:     "space1",
		AgreementID:      "agreement-1",
		ExpectedRevision: 1,
		TermsRevision:    1,
		OperationID:      "op-confirm-1",
		Party:            calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space2"},
	}
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.ConfirmFinancialAgreementRequest)
		*req = confirmReq
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpConfirmFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_confirm", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("confirm agreement failed: %d, body: %s", w.Code, w.Body.String())
	}

	// 6. Revoke Financial Agreement
	revokeReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: "space2",
		OwnerSpaceID:     "space1",
		AgreementID:      "agreement-1",
		ExpectedRevision: 2,
		TermsRevision:    1,
		OperationID:      "op-revoke-1",
		Party:            calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space2"},
	}
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		req := request.(*calendariusmodels.RevokeFinancialAgreementGrantRequest)
		*req = revokeReq
		return userCtx, nil
	}
	w = httptest.NewRecorder()
	httpRevokeFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_revoke", strings.NewReader(`{}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("revoke agreement failed: %d, body: %s", w.Code, w.Body.String())
	}
}


package api4calendarius

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
)

// The financial routes map their errors themselves: the managed-entry
// refusal must reach the caller as 400 with its own message, not a 500.

func managedRefusal() error {
	// Wrapped as the space worker wraps a worker's error.
	return fmt.Errorf("failed in RunReadwriteTransactionWithDB(): %w",
		&dal4calendarius.ManagedEntryError{Extension: dal4calendarius.ManagingExtension{ID: "askstage", Title: "AskStage"}})
}

func assertManagedEntryResponse(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400; body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != managedEntryCode || body.Error.Message != "This show is managed in AskStage" {
		t.Fatalf("error=%+v", body.Error)
	}
}

func userCtxFailingWith(err error) facade.ContextWithUser {
	ctx := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) { return nil, err })
	return facade.NewContextWithUserID(ctx, "user-1")
}

func TestManagedEntryMessage(t *testing.T) {
	if got := managedEntryMessage(managedRefusal()); got != "This show is managed in AskStage" {
		t.Fatalf("got %q", got)
	}
	if got := managedEntryMessage(fmt.Errorf("other")); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestSaveFinancialAgreementReturnsTheManagedEntryRefusal(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		*request.(*calendariusmodels.SaveFinancialAgreementRequest) = calendariusmodels.SaveFinancialAgreementRequest{
			OwnerSpaceID: "space1", ReportingSpaceID: "space1", AgreementID: "agreement-1", EnrollmentID: "enrollment-1",
			HappeningID: "h1", PriceID: "p1", Quantity: 1, OperationID: "op1",
			State: calendariusmodels.FinancialAgreementStateOffered, ReportingSpaceSide: calendariusmodels.FinancialAgreementSidePayer,
			EffectiveFromISO:    "2026-09-01",
			Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"}, Shares: 1}},
			Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space2"}, Shares: 1}},
			ContactAttributions: []calendariusmodels.FinancialAttributionWeight{},
			AssetAttributions:   []calendariusmodels.FinancialAttributionWeight{},
		}
		return userCtxFailingWith(managedRefusal()), nil
	}
	w := httptest.NewRecorder()
	httpSaveFinancialAgreement(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_agreements_save", strings.NewReader(`{}`)))
	assertManagedEntryResponse(t, w)
}

func TestResolveFinancialEnrollmentReturnsTheManagedEntryRefusal(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, request facade.Request) (facade.ContextWithUser, error) {
		*request.(*calendariusmodels.ResolveFinancialEnrollmentRequest) = calendariusmodels.ResolveFinancialEnrollmentRequest{
			OwnerSpaceID: "space1", HappeningID: "h1", OperationID: "op1",
			Scope: calendariusmodels.FinancialEnrollmentScope{Kind: calendariusmodels.FinancialEnrollmentScopeWholeHappening, Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{}},
		}
		return userCtxFailingWith(managedRefusal()), nil
	}
	w := httptest.NewRecorder()
	httpResolveFinancialEnrollment(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_enrollments_resolve", strings.NewReader(`{}`)))
	assertManagedEntryResponse(t, w)
}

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

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestFinancialOccurrenceResponseAlwaysUsesArrayAndHonestCompletion(t *testing.T) {
	tests := []struct {
		name     string
		result   []calendariusmodels.FinancialOccurrenceCandidate
		hasMore  bool
		expected string
	}{
		{name: "complete empty space", result: nil, hasMore: false, expected: `{"hasMore":false,"occurrences":[]}`},
		{name: "source cap", result: nil, hasMore: true, expected: `{"hasMore":true,"incompleteReason":"query_limit","occurrences":[]}`},
		{
			name:     "with items",
			result:   []calendariusmodels.FinancialOccurrenceCandidate{{OccurrenceID: "occ-1"}},
			hasMore:  false,
			expected: `{"hasMore":false,"occurrences":[{"happeningID":"","occurrenceID":"occ-1","periodStartDate":"","periodEndDate":"","title":"","pricingAvailability":""}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := json.Marshal(financialOccurrenceResponse(tt.result, tt.hasMore))
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != tt.expected {
				t.Fatalf("response = %s", encoded)
			}
		})
	}
}

func TestHttpListFinancialOccurrences(t *testing.T) {
	origVerify := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = origVerify }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_occurrences", strings.NewReader(`{}`))
	httpListFinancialOccurrences(w, r)

	// 2. Validate error
	userCtxNoDB := facade.NewContextWithUserID(context.Background(), "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, req facade.Request) (facade.ContextWithUser, error) {
		q := req.(*calendariusmodels.FinancialOccurrenceQuery)
		*q = calendariusmodels.FinancialOccurrenceQuery{SpaceID: "bad/space"} // invalid space ID
		return userCtxNoDB, nil
	}
	w = httptest.NewRecorder()
	httpListFinancialOccurrences(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad query, got %d", w.Code)
	}

	// 3. Fallthrough errors via WithSneatDBProvider
	errorCases := []struct {
		err          error
		expectedCode int
	}{
		{calendariusmodels.ErrFinancialOccurrenceUnauthorized, http.StatusForbidden},
		{calendariusmodels.ErrFinancialOccurrenceNotFound, http.StatusBadRequest},
		{calendariusmodels.ErrFinancialOccurrenceQueryTooBroad, http.StatusBadRequest},
		{errors.New("other error"), http.StatusInternalServerError},
	}
	for _, ec := range errorCases {
		ctxWithErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
			return nil, ec.err
		})
		userCtxWithErr := facade.NewContextWithUserID(ctxWithErr, "user-1")
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, req facade.Request) (facade.ContextWithUser, error) {
			q := req.(*calendariusmodels.FinancialOccurrenceQuery)
			*q = calendariusmodels.FinancialOccurrenceQuery{
				SpaceID:  "space1",
				FromDate: "2026-09-01",
				ToDate:   "2026-09-30",
			}
			return userCtxWithErr, nil
		}
		w = httptest.NewRecorder()
		httpListFinancialOccurrences(w, r)
		if w.Code != ec.expectedCode {
			t.Fatalf("expected code %d for %v, got %d: %s", ec.expectedCode, ec.err, w.Code, w.Body.String())
		}
	}

	// 4. With DB in context and space seeded
	baseCtx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	space := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID("space1"))
	space.Data.Type, space.Data.Status, space.Data.Title = coretypes.SpaceTypeGroup, dbmodels.StatusActive, "Housemates"
	space.Data.UserIDs = []string{"user-1"}
	space.Data.CreatedAt, space.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	space.Data.CreatedBy, space.Data.UpdatedBy, space.Data.Version = "user-1", "user-1", 1
	if err := db.RunReadwriteTransaction(baseCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Insert(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}

	userCtxWithDB := facade.NewContextWithUserID(baseCtx, "user-1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, req facade.Request) (facade.ContextWithUser, error) {
		q := req.(*calendariusmodels.FinancialOccurrenceQuery)
		*q = calendariusmodels.FinancialOccurrenceQuery{
			SpaceID:  "space1",
			FromDate: "2026-09-01",
			ToDate:   "2026-09-30",
		}
		return userCtxWithDB, nil
	}
	w = httptest.NewRecorder()
	httpListFinancialOccurrences(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

type queryTooBroadDB struct {
	dal.DB
}

func (d *queryTooBroadDB) RunReadwriteTransaction(ctx context.Context, f func(ctx context.Context, tx dal.ReadwriteTransaction) error, options ...dal.TransactionOption) error {
	return calendariusmodels.ErrFinancialOccurrenceQueryTooBroad
}

func TestHttpListFinancialOccurrences_QueryTooBroad(t *testing.T) {
	origVerify := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = origVerify }()

	baseCtx, rawDb := sneatcoretesting.ContextWithMemoryDB(context.Background())
	space := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID("space1"))
	space.Data.Type, space.Data.Status, space.Data.Title = coretypes.SpaceTypeGroup, dbmodels.StatusActive, "Housemates"
	space.Data.UserIDs = []string{"user-1"}
	space.Data.CreatedAt, space.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	space.Data.CreatedBy, space.Data.UpdatedBy, space.Data.Version = "user-1", "user-1", 1
	if err := rawDb.RunReadwriteTransaction(baseCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Insert(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}

	wrapper := &queryTooBroadDB{DB: rawDb}
	ctxWithDB := facade.WithSneatDB(baseCtx, wrapper)
	userCtxWithDB := facade.NewContextWithUserID(ctxWithDB, "user-1")

	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, req facade.Request) (facade.ContextWithUser, error) {
		q := req.(*calendariusmodels.FinancialOccurrenceQuery)
		*q = calendariusmodels.FinancialOccurrenceQuery{
			SpaceID:     "space1",
			HappeningID: "h1",
			FromDate:    "2026-09-01",
			ToDate:      "2026-09-30",
		}
		return userCtxWithDB, nil
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v0/happenings/financial_occurrences", strings.NewReader(`{}`))
	httpListFinancialOccurrences(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

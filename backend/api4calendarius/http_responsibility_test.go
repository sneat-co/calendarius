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
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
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

func TestHttpCreateScheduledResponsibility(t *testing.T) {
	origVerify := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = origVerify }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v0/responsibilities/create", strings.NewReader(`{}`))
	httpCreateScheduledResponsibility(w, r)

	// 2. DB error in context
	ctxWithDBErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
		return nil, errors.New("db error")
	})
	userCtxWithDBErr := facade.NewContextWithUserID(ctxWithDBErr, "user1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return userCtxWithDBErr, nil
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/v0/responsibilities/create", strings.NewReader(`{}`))
	httpCreateScheduledResponsibility(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}

	// 3. With DB in context
	baseCtx, _ := sneatcoretesting.ContextWithMemoryDB(context.Background())
	userCtxWithDB := facade.NewContextWithUserID(baseCtx, "user1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return userCtxWithDB, nil
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/v0/responsibilities/create", strings.NewReader(`{}`))
	httpCreateScheduledResponsibility(w, r)
}

func TestHttpCompleteResponsibilityOccurrence(t *testing.T) {
	origVerify := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = origVerify }()

	// 1. Verify error
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v0/responsibilities/complete", strings.NewReader(`{}`))
	httpCompleteResponsibilityOccurrence(w, r)

	// 2. DB error in context
	ctxWithDBErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
		return nil, errors.New("db error")
	})
	userCtxWithDBErr := facade.NewContextWithUserID(ctxWithDBErr, "user1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return userCtxWithDBErr, nil
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/v0/responsibilities/complete", strings.NewReader(`{}`))
	httpCompleteResponsibilityOccurrence(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}

	// 3. With DB in context
	baseCtx, _ := sneatcoretesting.ContextWithMemoryDB(context.Background())
	userCtxWithDB := facade.NewContextWithUserID(baseCtx, "user1")
	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return userCtxWithDB, nil
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/v0/responsibilities/complete", strings.NewReader(`{}`))
	httpCompleteResponsibilityOccurrence(w, r)
}

func TestHttpListResponsibilityOccurrences(t *testing.T) {
	origVerify := apicore.VerifyRequestAndCreateUserContext
	defer func() { apicore.VerifyRequestAndCreateUserContext = origVerify }()

	// 1. Verify error
	apicore.VerifyRequestAndCreateUserContext = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/v0/responsibilities/occurrences", nil)
	httpListResponsibilityOccurrences(w, r)

	// 2. Invalid 'from' date
	baseCtx, _ := sneatcoretesting.ContextWithMemoryDB(context.Background())
	userCtxWithDB := facade.NewContextWithUserID(baseCtx, "user1")
	apicore.VerifyRequestAndCreateUserContext = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions) (facade.ContextWithUser, error) {
		return userCtxWithDB, nil
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/v0/responsibilities/occurrences?from=bad", nil)
	httpListResponsibilityOccurrences(w, r)
	if w.Code == http.StatusOK {
		t.Fatalf("expected error for bad from, got %d", w.Code)
	}

	// 3. Invalid 'to' date
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/v0/responsibilities/occurrences?from="+time.Now().UTC().Format(time.RFC3339)+"&to=bad", nil)
	httpListResponsibilityOccurrences(w, r)
	if w.Code == http.StatusOK {
		t.Fatalf("expected error for bad to, got %d", w.Code)
	}

	// 4. Missing DB in context
	ctxWithDBErr := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
		return nil, errors.New("db error")
	})
	userCtxWithDBErr := facade.NewContextWithUserID(ctxWithDBErr, "user1")
	apicore.VerifyRequestAndCreateUserContext = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions) (facade.ContextWithUser, error) {
		return userCtxWithDBErr, nil
	}
	fromStr := time.Now().UTC().Format(time.RFC3339)
	toStr := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/v0/responsibilities/occurrences?from="+fromStr+"&to="+toStr, nil)
	httpListResponsibilityOccurrences(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for missing DB, got %d", w.Code)
	}

	// 5. With DB in context
	baseCtx, _ = sneatcoretesting.ContextWithMemoryDB(context.Background())
	userCtxWithDB = facade.NewContextWithUserID(baseCtx, "user1")
	apicore.VerifyRequestAndCreateUserContext = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions) (facade.ContextWithUser, error) {
		return userCtxWithDB, nil
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/v0/responsibilities/occurrences?spaceID=s1&happeningID=h1&from="+fromStr+"&to="+toStr, nil)
	httpListResponsibilityOccurrences(w, r)
	// A non-member gets the same status as for any other refused responsibility call.
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for a non-member, got %d: %s", w.Code, w.Body)
	}
}

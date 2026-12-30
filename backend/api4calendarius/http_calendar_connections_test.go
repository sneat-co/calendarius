package api4calendarius

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestCalendarControlAndSubscription(t *testing.T) {
	mux := http.NewServeMux()
	RegisterCalendarRoutes(facade4calendarius.CalendarConnections{})(func(method, path string, h http.HandlerFunc) { mux.HandleFunc(method+" "+path, h) })
	const feed = "/v0/calendar/subscription.ics"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, feed+"?k=test", nil))
	require.Equal(t, 404, w.Code)
	require.Empty(t, w.Body.String())
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	for _, status := range []int{200, 401} {
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(w http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, r facade.Request) (facade.ContextWithUser, error) {
			if status == 401 {
				w.WriteHeader(status)
				return nil, errors.New("no user")
			}
			if cmd, ok := r.(*dto4calendarius.CalendarCommand); ok {
				cmd.SpaceID, cmd.Action = "family", "status"
			}
			return facade.NewContextWithUserID(context.Background(), "u1"), nil
		}
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v0/calendar/connections", nil))
		require.Equal(t, status, w.Code)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v0/calendar/google", nil))
		require.GreaterOrEqual(t, w.Code, 400)
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v0/calendar/link", nil))
		require.GreaterOrEqual(t, w.Code, 400)
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v0/calendar/external", nil))
		require.GreaterOrEqual(t, w.Code, 400)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v0/calendar/google/callback?code=private", nil))
	require.Equal(t, 404, w.Code)
	w = httptest.NewRecorder()
	googleCallback(w, "https://app.example")
	require.Contains(t, w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
	require.Contains(t, w.Body.String(), "https://app.example")
	require.Contains(t, w.Body.String(), "replaceState")
	response := facade4calendarius.CalendarSnapshot{Body: "private", ETag: "test"}
	for _, status := range []int{200, 304, 503} {
		var e error
		if status == 503 {
			e = errors.New("invalid")
		}
		validator := ""
		if status != 200 {
			validator = "test"
		}
		w = httptest.NewRecorder()
		serveSnapshot(w, validator, response, e)
		require.Equal(t, status, w.Code)
		if status == 200 {
			require.Contains(t, w.Header().Get("Content-Type"), "text/calendar")
		} else {
			require.Empty(t, w.Body.String())
		}
	}
}

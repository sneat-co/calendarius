package api4calendarius

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

func TestCalendarFileAuth(t *testing.T) {
	original := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = original }()
	for _, fail := range []bool{false, true} {
		apicore.VerifyAuthenticatedRequestAndDecodeBody = func(w http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
			if fail {
				w.WriteHeader(http.StatusUnauthorized)
				return nil, errors.New("no user")
			}
			return facade.NewContextWithUserID(context.Background(), "member1"), nil
		}
		w := httptest.NewRecorder()
		httpCalendarFile(w, httptest.NewRequest(http.MethodPost, "/v0/happenings/calendar_file", nil))
		require.Equal(t, map[bool]int{true: http.StatusUnauthorized, false: http.StatusBadRequest}[fail], w.Code)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	}
}

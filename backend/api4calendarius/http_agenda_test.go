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
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// What the route returns is tested in facade4calendarius/routes_agenda_test.go.
func TestHttpGetAgendaStatus(t *testing.T) {
	original := apicore.VerifyRequestAndCreateUserContext
	defer func() { apicore.VerifyRequestAndCreateUserContext = original }()

	ctx, _ := sneatcoretesting.ContextWithMemoryDB(context.Background())
	const query = "?spaceID=space1&from=2027-01-01&to=2027-01-31&timeZone=Europe%2FDublin"
	for _, tt := range []struct {
		name, query string
		verifyErr   error
		want        int
	}{
		{"not a member", query + "&limit=10", nil, http.StatusUnauthorized},
		{"limit is not a number", query + "&limit=ten", nil, http.StatusBadRequest},
		{"limit is 0", query + "&limit=0", nil, http.StatusBadRequest},
		{"already answered", query, errors.New("verify error"), http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			apicore.VerifyRequestAndCreateUserContext = func(http.ResponseWriter, *http.Request, verify.RequestOptions) (facade.ContextWithUser, error) {
				return facade.NewContextWithUserID(ctx, "user1"), tt.verifyErr
			}
			w := httptest.NewRecorder()
			httpGetAgenda(w, httptest.NewRequest(http.MethodGet, "/v0/happenings/agenda"+tt.query, nil))
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d: %s", w.Code, tt.want, w.Body)
			}
		})
	}
}

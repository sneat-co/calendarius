package api4calendarius

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestHttpGetHappeningEditVerification(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{"happening": httpGetHappeningEdit, "slot": httpGetSlotTiming} {
		t.Run(name, func(t *testing.T) { verifyHappeningEditRead(t, handler) })
	}
}

func verifyHappeningEditRead(t *testing.T, handler http.HandlerFunc) {
	original := apicore.VerifyRequestAndCreateUserContext
	t.Cleanup(func() { apicore.VerifyRequestAndCreateUserContext = original })
	ctx, _ := sneatcoretesting.ContextWithMemoryDB(context.Background())
	r := httptest.NewRequest(http.MethodGet, "/v0/happenings/edit_details?spaceID=space1&happeningID=fixture&slotID=s1", nil)
	apicore.VerifyRequestAndCreateUserContext = func(w http.ResponseWriter, _ *http.Request, _ verify.RequestOptions) (facade.ContextWithUser, error) {
		w.WriteHeader(http.StatusUnauthorized)
		return nil, errors.New("synthetic authentication failure")
	}
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", w.Code)
	}
	apicore.VerifyRequestAndCreateUserContext = func(http.ResponseWriter, *http.Request, verify.RequestOptions) (facade.ContextWithUser, error) {
		return facade.NewContextWithUserID(ctx, "outsider"), nil
	}
	w = httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("outsider status = %d", w.Code)
	}
}

func TestReturnHappeningEditStatus(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), "member")
	r := httptest.NewRequest(http.MethodPost, "/v0/happenings/save_edit", nil)
	for _, tc := range []struct {
		err  error
		want int
	}{
		{facade4calendarius.ErrHappeningEditStale, http.StatusConflict},
		{facade4calendarius.ErrHappeningEditUnavailable, http.StatusUnprocessableEntity},
		{facade4calendarius.ErrSlotMoveTimeZoneRequired, http.StatusUnprocessableEntity},
		{record.ErrRecordNotFound, http.StatusNotFound},
		{nil, http.StatusOK},
	} {
		w := httptest.NewRecorder()
		returnHappeningEdit(ctx, w, r, facade4calendarius.HappeningEditView{}, tc.err)
		if w.Code != tc.want {
			t.Fatalf("status for %v = %d; want %d", tc.err, w.Code, tc.want)
		}
	}
}

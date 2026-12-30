package api4calendarius

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestHappeningHandlers_VerifyError(t *testing.T) {
	origVerify := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = origVerify }()

	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return nil, errors.New("verify error")
	}

	handlers := []struct {
		name string
		h    http.HandlerFunc
	}{
		{"httpCancelHappening", httpCancelHappening},
		{"httpRevokeHappeningCancellation", httpRevokeHappeningCancellation},
		{"httpPostCreateHappening", httpPostCreateHappening},
		{"httpDeleteHappening", httpDeleteHappening},
		{"httpAddParticipantsToHappening", httpAddParticipantsToHappening},
		{"httpRemoveParticipantsFromHappening", httpRemoveParticipantsFromHappening},
		{"httpAdjustSlot", httpAdjustSlot},
		{"httpCancelAdjustment", httpCancelAdjustment},
		{"httpDeleteSlot", httpDeleteSlot},
		{"httpAddSlot", httpAddSlot},
		{"httpUpdateSlot", httpUpdateSlot},
		{"httpDeleteHappeningPrices", httpDeleteHappeningPrices},
		{"httpSetHappeningPrices", httpSetHappeningPrices},
		{"httpUpdateHappeningTexts", httpUpdateHappeningTexts},
		{"httpPreviewHappeningEdit", httpPreviewHappeningEdit},
		{"httpSaveHappeningEdit", httpSaveHappeningEdit},
		{"httpSaveSlotTiming", httpSaveSlotTiming},
	}

	for _, tc := range handlers {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/test?spaceID=s1&happeningID=h1&happeningType=single", strings.NewReader(`{}`))
			tc.h(w, r)
		})
	}
}

func TestHappeningHandlers_Execute(t *testing.T) {
	baseCtx, _ := sneatcoretesting.ContextWithMemoryDB(context.Background())
	userCtx := facade.NewContextWithUserID(baseCtx, "user1")

	origVerify := apicore.VerifyAuthenticatedRequestAndDecodeBody
	defer func() { apicore.VerifyAuthenticatedRequestAndDecodeBody = origVerify }()

	apicore.VerifyAuthenticatedRequestAndDecodeBody = func(_ http.ResponseWriter, _ *http.Request, _ verify.RequestOptions, _ facade.Request) (facade.ContextWithUser, error) {
		return userCtx, nil
	}

	handlers := []struct {
		name string
		h    http.HandlerFunc
	}{
		{"httpCancelHappening", httpCancelHappening},
		{"httpRevokeHappeningCancellation", httpRevokeHappeningCancellation},
		{"httpPostCreateHappening", httpPostCreateHappening},
		{"httpDeleteHappening", httpDeleteHappening},
		{"httpAddParticipantsToHappening", httpAddParticipantsToHappening},
		{"httpRemoveParticipantsFromHappening", httpRemoveParticipantsFromHappening},
		{"httpAdjustSlot", httpAdjustSlot},
		{"httpCancelAdjustment", httpCancelAdjustment},
		{"httpDeleteSlot", httpDeleteSlot},
		{"httpAddSlot", httpAddSlot},
		{"httpUpdateSlot", httpUpdateSlot},
		{"httpDeleteHappeningPrices", httpDeleteHappeningPrices},
		{"httpSetHappeningPrices", httpSetHappeningPrices},
		{"httpUpdateHappeningTexts", httpUpdateHappeningTexts},
		{"httpPreviewHappeningEdit", httpPreviewHappeningEdit},
		{"httpSaveHappeningEdit", httpSaveHappeningEdit},
		{"httpSaveSlotTiming", httpSaveSlotTiming},
	}

	for _, tc := range handlers {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/test?spaceID=s1&happeningID=h1&happeningType=single", strings.NewReader(`{}`))
			tc.h(w, r)
		})
	}
}

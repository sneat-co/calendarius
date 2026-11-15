package api4calendarius

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func httpResolveFinancialEnrollment(w http.ResponseWriter, r *http.Request) {
	var request calendariusmodels.ResolveFinancialEnrollmentRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	if err = request.Validate(); err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusBadRequest, validation.NewBadRequestError(err), nil)
		return
	}
	db, err := facade.GetSneatDB(ctx)
	var result calendariusmodels.ResolveFinancialEnrollmentResponse
	if err == nil {
		result, err = facade4calendarius.NewFinancialAgreementService(db).ResolveEnrollment(ctx, ctx.User().GetUserID(), request)
	}
	if err != nil {
		status, code, message := http.StatusInternalServerError, "internal", "Calendarius could not resolve this financial enrollment"
		switch {
		case managedEntryMessage(err) != "":
			status, code, message = http.StatusBadRequest, managedEntryCode, managedEntryMessage(err)
		case errors.Is(err, facade4calendarius.ErrFinancialEnrollmentConflict):
			status, code, message = http.StatusConflict, "conflict", err.Error()
		case errors.Is(err, facade4calendarius.ErrFinancialAgreementNotFound), errors.Is(err, facade4calendarius.ErrFinancialAgreementInvalidRequest), errors.Is(err, entityreferences.ErrReferenceNotFound):
			status, code, message = http.StatusBadRequest, "invalid_request", err.Error()
		case errors.Is(err, facade.ErrUnauthorized), errors.Is(err, facade.ErrUnauthenticated):
			status, code, message = http.StatusForbidden, "forbidden", "You do not have permission to resolve this financial enrollment"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
		return
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, result)
}

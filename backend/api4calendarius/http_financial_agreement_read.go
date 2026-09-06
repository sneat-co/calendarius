package api4calendarius

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func httpReadFinancialAgreement(w http.ResponseWriter, r *http.Request) {
	var request facade4calendarius.FinancialAgreementReadRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	if err = request.Validate(); err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusBadRequest, validation.NewBadRequestError(err), nil)
		return
	}
	db, err := facade.GetSneatDB(ctx)
	var result facade4calendarius.FinancialAgreementReadResponse
	if err == nil {
		result, err = facade4calendarius.NewFinancialAgreementService(db).Read(ctx, ctx.User().GetUserID(), request)
	}
	if err != nil {
		status, code, message := http.StatusInternalServerError, "internal", "Calendarius could not read this financial agreement"
		switch {
		case errors.Is(err, facade4calendarius.ErrFinancialAgreementNotFound):
			status, code, message = http.StatusNotFound, "not_found", err.Error()
		case errors.Is(err, facade.ErrUnauthorized), errors.Is(err, facade.ErrUnauthenticated):
			status, code, message = http.StatusForbidden, "forbidden", "You do not have permission to read this financial agreement"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
		return
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, result)
}

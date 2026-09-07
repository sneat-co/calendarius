// Copyright (c) 2026 Sneat.co

package api4calendarius

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func httpListFinancialOccurrences(w http.ResponseWriter, r *http.Request) {
	var request calendariusmodels.FinancialOccurrenceQuery
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	if err = request.Validate(); err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusOK, validation.NewBadRequestError(err), nil)
		return
	}
	db, err := facade.GetSneatDB(ctx)
	if err == nil {
		result, queryErr := facade4calendarius.NewFinancialOccurrenceProvider(db).ListFinancialOccurrences(ctx, ctx.User().GetUserID(), request)
		err = queryErr
		if err == nil {
			apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, financialOccurrenceResponse(result, false))
			return
		}
		if errors.Is(err, calendariusmodels.ErrFinancialOccurrenceQueryTooBroad) {
			apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, financialOccurrenceResponse(result, true))
			return
		}
	}
	switch {
	case errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized):
		err = fmt.Errorf("%w: %w", facade.ErrForbidden, err)
	case errors.Is(err, calendariusmodels.ErrFinancialOccurrenceNotFound):
		err = validation.NewBadRequestError(err)
	case errors.Is(err, calendariusmodels.ErrFinancialOccurrenceQueryTooBroad):
		err = validation.NewBadRequestError(err)
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, nil)
}

func financialOccurrenceResponse(result []calendariusmodels.FinancialOccurrenceCandidate, hasMore bool) map[string]any {
	if result == nil {
		result = make([]calendariusmodels.FinancialOccurrenceCandidate, 0)
	}
	response := map[string]any{"occurrences": result, "hasMore": hasMore}
	if hasMore {
		response["incompleteReason"] = "query_limit"
	}
	return response
}

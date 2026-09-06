package api4calendarius

import (
	"errors"
	"net/http"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func httpListFinancialAgreements(w http.ResponseWriter, r *http.Request) {
	var request calendariusmodels.FinancialAgreementListRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	if err = request.Validate(); err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusBadRequest, validation.NewBadRequestError(err), nil)
		return
	}
	db, err := facade.GetSneatDB(ctx)
	if err == nil {
		var result calendariusmodels.FinancialAgreementResult
		result, err = facade4calendarius.NewFinancialAgreementService(db).List(ctx, ctx.User().GetUserID(), request)
		if err == nil {
			apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, result)
			return
		}
	}
	if errors.Is(err, facade4calendarius.ErrFinancialAgreementListCursor) {
		err = validation.NewBadRequestError(err)
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, nil)
}

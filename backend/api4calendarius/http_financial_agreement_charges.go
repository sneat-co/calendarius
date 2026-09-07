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

func httpListFinancialAgreementCharges(w http.ResponseWriter, r *http.Request) {
	var request calendariusmodels.FinancialAgreementChargeQuery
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
		var result calendariusmodels.FinancialAgreementChargePage
		result, err = facade4calendarius.NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, ctx.User().GetUserID(), request)
		if err == nil {
			apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, result)
			return
		}
	}
	switch {
	case errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized):
		err = fmt.Errorf("%w: %w", facade.ErrForbidden, err)
	case errors.Is(err, facade4calendarius.ErrFinancialAgreementChargeCursor):
		err = validation.NewBadRequestError(err)
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, nil)
}

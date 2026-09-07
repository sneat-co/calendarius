package api4calendarius

import (
	"errors"
	"net/http"

	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func httpReadFinancialAgreementOffer(w http.ResponseWriter, r *http.Request) {
	var request facade4calendarius.FinancialAgreementOfferReadRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	if err = request.Validate(); err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusBadRequest, validation.NewBadRequestError(err), nil)
		return
	}
	db, err := facade.GetSneatDB(ctx)
	var result facade4calendarius.FinancialAgreementOfferView
	if err == nil {
		result, err = facade4calendarius.NewFinancialAgreementService(db).ReadOffer(ctx, ctx.User().GetUserID(), request)
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, facade4calendarius.ErrFinancialAgreementNotFound) {
			status = http.StatusNotFound
		}
		if errors.Is(err, facade.ErrUnauthorized) || errors.Is(err, facade.ErrUnauthenticated) {
			status = http.StatusForbidden
		}
		apicore.ReturnJSON(ctx, w, r, status, err, nil)
		return
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, result)
}

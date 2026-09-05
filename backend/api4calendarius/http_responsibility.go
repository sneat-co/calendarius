package api4calendarius

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

func responsibilityHTTPError(err error) error {
	switch {
	case errors.Is(err, contract4calendarius.ErrResponsibilityUnauthorized):
		return fmt.Errorf("%w: %w", facade.ErrForbidden, err)
	case errors.Is(err, contract4calendarius.ErrResponsibilityInvalid):
		return validation.NewBadRequestError(err)
	default:
		return err
	}
}

func responsibilityFacade(ctx facade.ContextWithUser) (*facade4calendarius.ScheduledResponsibilitiesFacade, error) {
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return nil, err
	}
	return facade4calendarius.NewScheduledResponsibilitiesFacade(db), nil
}

func httpCreateScheduledResponsibility(w http.ResponseWriter, r *http.Request) {
	var request dto4calendarius.CreateScheduledResponsibilityRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	f, err := responsibilityFacade(ctx)
	if err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusInternalServerError, err, nil)
		return
	}
	result, err := f.CreateScheduledResponsibility(ctx, ctx.User().GetUserID(), string(request.SpaceID), request.Contract())
	apicore.ReturnJSON(ctx, w, r, http.StatusCreated, responsibilityHTTPError(err), &result)
}

func httpCompleteResponsibilityOccurrence(w http.ResponseWriter, r *http.Request) {
	var request dto4calendarius.CompleteResponsibilityOccurrenceRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	f, err := responsibilityFacade(ctx)
	if err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusInternalServerError, err, nil)
		return
	}
	result, err := f.CompleteResponsibilityOccurrence(ctx, ctx.User().GetUserID(), string(request.SpaceID), request.Contract())
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, responsibilityHTTPError(err), &result)
}

func httpListResponsibilityOccurrences(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	q := r.URL.Query()
	from, err := time.Parse(time.RFC3339, q.Get("from"))
	if err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusBadRequest, err, nil)
		return
	}
	to, err := time.Parse(time.RFC3339, q.Get("to"))
	if err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusBadRequest, err, nil)
		return
	}
	f, err := responsibilityFacade(ctx)
	if err != nil {
		apicore.ReturnJSON(ctx, w, r, http.StatusInternalServerError, err, nil)
		return
	}
	result, err := f.ListResponsibilityOccurrences(ctx, ctx.User().GetUserID(), q.Get("spaceID"), q.Get("happeningID"), from, to)
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, responsibilityHTTPError(err), &result)
}

package api4calendarius

import (
	"net/http"
	"strconv"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/strongo/validation"
)

// httpGetAgenda returns what is on in a Space from one date to another
func httpGetAgenda(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	var response dto4calendarius.AgendaResponse
	request, err := getAgendaRequestFromURL(r)
	if err == nil {
		response, err = facade4calendarius.GetAgenda(ctx, request)
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, &response)
}

func getAgendaRequestFromURL(r *http.Request) (request dto4calendarius.AgendaRequest, err error) {
	query := r.URL.Query()
	request.SpaceID = coretypes.SpaceID(query.Get("spaceID"))
	request.From = query.Get("from")
	request.To = query.Get("to")
	request.TimeZone = query.Get("timeZone")
	request.Cursor = query.Get("cursor")
	if limit := query.Get("limit"); limit != "" {
		if request.Limit, err = strconv.Atoi(limit); err != nil || request.Limit == 0 {
			err = validation.NewErrBadRequestFieldValue("limit", "must be from 1 to 100")
		}
	}
	return request, err
}

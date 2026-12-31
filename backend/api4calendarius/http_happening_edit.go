package api4calendarius

import (
	"errors"
	"net/http"

	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/facade"
)

func httpGetHappeningEdit(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	q := r.URL.Query()
	view, err := facade4calendarius.GetHappeningEdit(ctx, ctx.User().GetUserID(), q.Get("spaceID"), q.Get("happeningID"))
	returnHappeningEdit(ctx, w, r, view, err)
}

func httpPreviewHappeningEdit(w http.ResponseWriter, r *http.Request) {
	var request facade4calendarius.HappeningEditRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	view, err := facade4calendarius.PreviewHappeningEdit(ctx, ctx.User().GetUserID(), request)
	returnHappeningEdit(ctx, w, r, view, err)
}

func httpSaveHappeningEdit(w http.ResponseWriter, r *http.Request) {
	var request facade4calendarius.HappeningEditRequest
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	view, err := facade4calendarius.SaveHappeningEdit(ctx, ctx.User().GetUserID(), request)
	returnHappeningEdit(ctx, w, r, view, err)
}

func returnHappeningEdit(ctx facade.ContextWithUser, w http.ResponseWriter, r *http.Request, view any, err error) {
	switch {
	case errors.Is(err, facade4calendarius.ErrHappeningEditStale):
		http.Error(w, facade4calendarius.ErrHappeningEditStale.Error(), http.StatusConflict)
	case errors.Is(err, facade4calendarius.ErrHappeningEditUnavailable):
		http.Error(w, facade4calendarius.ErrHappeningEditUnavailable.Error(), http.StatusUnprocessableEntity)
	case errors.Is(err, facade4calendarius.ErrSlotMoveTimeZoneRequired):
		http.Error(w, facade4calendarius.ErrSlotMoveTimeZoneRequired.Error(), http.StatusPreconditionFailed)
	case record.IsNotFound(err):
		http.Error(w, "happening not found", http.StatusNotFound)
	default:
		apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, view)
	}
}

func httpGetSlotTiming(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	q := r.URL.Query()
	target := facade4calendarius.SlotTimingTarget{
		SpaceID: q.Get("spaceID"), HappeningID: q.Get("happeningID"), SlotID: q.Get("slotID"), Date: q.Get("date"),
	}
	view, err := facade4calendarius.GetSlotTiming(ctx, ctx.User().GetUserID(), target)
	returnHappeningEdit(ctx, w, r, view, err)
}

func httpSaveSlotTiming(w http.ResponseWriter, r *http.Request) {
	var request facade4calendarius.SlotTimingChange
	ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	err = facade4calendarius.SaveSlotTiming(ctx, ctx.User().GetUserID(), request)
	returnHappeningEdit(ctx, w, r, struct{}{}, err)
}

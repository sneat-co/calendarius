package api4calendarius

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/extension"
)

// This page has no app shell, assets, analytics or user-controlled markup.
// Only the exact configured opener receives the result. The authenticated
// command independently checks the user, callback, state, expiry and PKCE.
func googleCallback(w http.ResponseWriter, appOrigin string) {
	protectCalendar(w)
	if appOrigin == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	origin, _ := json.Marshal(appOrigin)
	nonce := rand.Text()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; frame-ancestors 'none'; base-uri 'none'")
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><title>Calendar connection</title><p>Return to your calendar. You can close this window.</p><script nonce="%s">
const result=new URLSearchParams(location.search);
history.replaceState(null,"",location.pathname);
if(window.opener)window.opener.postMessage({type:"sneat-calendar",state:result.get("state"),code:result.get("code")},%s);
</script></html>`, nonce, origin)
}
func registerGoogle(handle extension.HTTPHandleFunc, c facade4calendarius.CalendarConnections) {
	handle(http.MethodGet, "/v0/calendar/google/callback", func(w http.ResponseWriter, _ *http.Request) { googleCallback(w, c.GoogleOrigin()) })
	handle(http.MethodPost, "/v0/calendar/link", func(w http.ResponseWriter, r *http.Request) {
		protectCalendar(w)
		var cmd dto4calendarius.CalendarLinkCommand
		ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &cmd)
		if err != nil {
			return
		}
		result, err := c.Link(ctx, cmd)
		apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, &result)
	})
	handle(http.MethodPost, "/v0/calendar/external", func(w http.ResponseWriter, r *http.Request) {
		protectCalendar(w)
		var cmd dto4calendarius.ExternalCalendarCommand
		ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &cmd)
		if err != nil {
			return
		}
		result, err := c.External(ctx, cmd)
		apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, &result)
	})
	handle(http.MethodPost, "/v0/calendar/google", func(w http.ResponseWriter, r *http.Request) {
		protectCalendar(w)
		var cmd dto4calendarius.GoogleCalendarCommand
		ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &cmd)
		if err != nil {
			return
		}
		result, err := c.GoogleCommand(ctx, cmd)
		apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, &result)
	})
}

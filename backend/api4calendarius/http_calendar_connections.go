package api4calendarius

import (
	"errors"
	"net/http"
	"time"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/extension"
)

// RegisterCalendarRoutes binds the authenticated control plane separately
// from the read-only capability URL consumed by calendar clients.
func RegisterCalendarRoutes(c facade4calendarius.CalendarConnections) func(extension.HTTPHandleFunc) {
	return func(handle extension.HTTPHandleFunc) {
		registerGoogle(handle, c)
		handle(http.MethodPost, "/v0/calendar/connections", func(w http.ResponseWriter, r *http.Request) {
			protectCalendar(w)
			var cmd dto4calendarius.CalendarCommand
			ctx, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &cmd)
			if err != nil {
				return
			}
			result, err := c.Command(ctx, cmd)
			apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, &result)
		})
		handle(http.MethodGet, "/v0/calendar/subscription.ics", func(w http.ResponseWriter, r *http.Request) {
			protectCalendar(w)
			snapshot, err := c.Subscription(r.Context(), r.URL.Query().Get("k"), time.Now())
			serveSnapshot(w, r.Header.Get("If-None-Match"), snapshot, err)
		})
	}
}

func protectCalendar(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func serveSnapshot(w http.ResponseWriter, validator string, snapshot facade4calendarius.CalendarSnapshot, err error) {
	switch {
	case errors.Is(err, facade4calendarius.ErrSubscriptionGone):
		w.WriteHeader(http.StatusNotFound)
	case err != nil:
		w.Header().Set("Retry-After", "900")
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("ETag", snapshot.ETag)
		if validator == snapshot.ETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Disposition", "inline; filename=calendar.ics")
		_, _ = w.Write([]byte(snapshot.Body))
	}
}

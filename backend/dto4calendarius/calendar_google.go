package dto4calendarius

import (
	"strings"

	"github.com/strongo/validation"
)

// GoogleCalendarCommand shares the calendar selector. The authenticated
// callback supplies only the opaque state and provider code, never tokens.
type GoogleCalendarCommand struct {
	CalendarCommand
	Code       string `json:"code,omitempty"`
	State      string `json:"state,omitempty"`
	CalendarID string `json:"calendarID,omitempty"`
}

func (r GoogleCalendarCommand) Validate() error {
	if err := r.SpaceRequest.Validate(); err != nil {
		return err
	}
	if len(r.ConnectionID) > 100 || len(r.State) > 100 || len(r.Code) > 4096 || len(r.CalendarID) > 512 || strings.ContainsAny(r.CalendarID, "/\\?#\x00") {
		return validation.NewErrBadRequestFieldValue("connectionID", "invalid calendar request")
	}
	switch r.Action {
	case "forget", "begin_publish", "begin_read", "stop_publish", "stop_read", "retry", "disconnect", "revoke_now":
		return nil
	case "finish":
		if r.Code != "" && r.State != "" {
			return nil
		}
	case "recover":
		if strings.Contains(r.CalendarID, "@") {
			return nil
		}
	case "publish":
		request := r.CalendarCommand
		request.Action = "apple_create"
		return request.Validate()
	}
	return validation.NewErrBadRequestFieldValue("action", "invalid calendar operation")
}

type GoogleCalendarStatus struct {
	ID           string   `json:"id"`
	Email        string   `json:"email,omitempty"`
	Pending      bool     `json:"pending,omitempty"`
	Publishing   bool     `json:"publishing,omitempty"`
	ShowTitle    bool     `json:"showTitle,omitempty"`
	HappeningIDs []string `json:"happeningIDs,omitempty"`
	Connected    bool     `json:"connected,omitempty"`
	Reading      bool     `json:"reading,omitempty"`
	Cleaning     bool     `json:"cleaning,omitempty"`
	LastSuccess  string   `json:"lastSuccess,omitempty"`
	OtherSpaces  int      `json:"otherSpaces,omitempty"`
	Problem      string   `json:"problem,omitempty"`
}

type GoogleCalendarResult struct {
	Status           GoogleCalendarStatus `json:"status"`
	AuthorizationURL string               `json:"authorizationURL,omitempty"`
	RedirectOrigin   string               `json:"redirectOrigin,omitempty"`
}

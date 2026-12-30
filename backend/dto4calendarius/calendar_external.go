package dto4calendarius

import (
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/strongo/validation"
	"time"
)

type ExternalCalendarCommand struct {
	dto4spaceus.SpaceRequest
	Cursor       string           `json:"cursor,omitempty"`
	Action       string           `json:"action"`
	ConnectionID string           `json:"connectionID"`
	Date         string           `json:"date,omitempty"`
	Days         int              `json:"days,omitempty"`
	Selection    []ExternalChoice `json:"selection,omitempty"`
}
type ExternalChoice struct {
	Key    string `json:"key"`
	Titles bool   `json:"titles,omitempty"`
}
type ExternalCalendar struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}
type ExternalEvent struct {
	Scope        string `json:"scope,omitempty"`
	LinkedTarget string `json:"linkedTarget,omitempty"`
	Repeated     bool   `json:"repeated,omitempty"`
	Recognized   bool   `json:"recognized,omitempty"`
	Title        string `json:"title"`
	Start        string `json:"start"`
	End          string `json:"end"`
	Reference    string `json:"reference,omitempty"`
}
type ExternalView struct {
	Problem        string             `json:"problem,omitempty"`
	Next           string             `json:"next,omitempty"`
	EmptySelection bool               `json:"emptySelection,omitempty"`
	ConnectionID   string             `json:"connectionID"`
	Calendars      []ExternalCalendar `json:"calendars,omitempty"`
	Selection      []ExternalChoice   `json:"selection,omitempty"`
	Events         []ExternalEvent    `json:"events,omitempty"`
	Zone           string             `json:"zone,omitempty"`
	Date           string             `json:"date,omitempty"`
	Missing        int                `json:"missing,omitempty"`
}

func (r ExternalCalendarCommand) Validate() error {
	if err := r.SpaceRequest.Validate(); err != nil {
		return err
	}
	bad := validation.NewErrBadRequestFieldValue("selection", "invalid private calendar selection")
	if r.ConnectionID == "" || len(r.ConnectionID) > 100 || len(r.Selection) > 50 || len(r.Cursor) > 16384 {
		return bad
	}
	switch r.Action {
	case "catalog":
	case "select":
		seen := map[string]bool{}
		for _, v := range r.Selection {
			if len(v.Key) != 64 || seen[v.Key] {
				return bad
			}
			seen[v.Key] = true
		}
	case "events":
		if _, err := time.Parse(time.DateOnly, r.Date); r.Date != "" && err != nil || r.Days != 1 && r.Days != 7 {
			return bad
		}
	default:
		return bad
	}
	return nil
}

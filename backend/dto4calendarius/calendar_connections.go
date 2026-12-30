package dto4calendarius

import (
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/strongo/validation"
	"strings"
)

type CalendarCommand struct {
	dto4spaceus.SpaceRequest
	Action          string `json:"action"`
	ConnectionID    string `json:"connectionID,omitempty"`
	OtherID         string `json:"otherID,omitempty"`
	AllowOverlap    bool   `json:"allowOverlap,omitempty"`
	Offset          int    `json:"offset,omitempty"`
	GoogleSelection bool   `json:"googleSelection,omitempty"`
	Preview         bool   `json:"preview,omitempty"`
	Discover        bool   `json:"discover,omitempty"`
	EntireSpace     bool   `json:"entireSpace,omitempty"`
	// The default is Busy. Details requires an explicit confirmation.
	ShowTitle    bool     `json:"showTitle,omitempty"`
	HappeningIDs []string `json:"happeningIDs,omitempty"`
}

func (r CalendarCommand) Validate() error {
	if err := r.SpaceRequest.Validate(); err != nil {
		return err
	}
	if r.Offset < 0 || r.Offset > 20000 || len(r.HappeningIDs) > 50 || len(r.ConnectionID) > 100 {
		return validation.NewErrBadRequestFieldValue("connectionID", "invalid selection")
	}
	if (r.Preview || r.Action == "apple_create" || r.Action == "apple_rotate") && r.EntireSpace == (len(r.HappeningIDs) > 0) {
		return validation.NewErrBadRequestFieldValue("entireSpace", "choose the Space or specific happenings")
	}
	for _, id := range r.HappeningIDs {
		if len(id) > 256 || strings.TrimSpace(id) == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\x00") {
			return validation.NewErrBadRequestFieldValue("happeningIDs", "invalid happening")
		}
	}
	switch r.Action {
	case "availability", "status", "apple_create", "apple_rotate", "apple_remove":
		return nil
	default:
		return validation.NewErrBadRequestFieldValue("action", "unknown calendar action")
	}
}

// CalendarConnections contains no provider grants or reusable subscription
// links. A fresh Apple URL is disclosed once on issue or rotation.
type CalendarConnections struct {
	GoogleAvailable bool                  `json:"googleAvailable,omitempty"`
	ExcludedCopies  int                   `json:"excludedCopies,omitempty"`
	PausedGoogleID  string                `json:"pausedGoogleID,omitempty"`
	Google          *GoogleCalendarStatus `json:"google,omitempty"`
	Offset          int                   `json:"offset,omitempty"`
	More            bool                  `json:"more,omitempty"`
	Limited         bool                  `json:"limited,omitempty"`
	OtherLinks      []OtherLink           `json:"otherLinks,omitempty"`
	Paused          string                `json:"paused,omitempty"`
	Zone            string                `json:"zone,omitempty"`
	From            string                `json:"from,omitempty"`
	To              string                `json:"to,omitempty"`
	Choices         []CalendarChoice      `json:"choices,omitempty"`
	Warnings        []string              `json:"warnings,omitempty"`
	AppleAvailable  bool                  `json:"appleAvailable"`
	Apple           *Subscription         `json:"apple,omitempty"`
	IssuedURL       string                `json:"issuedURL,omitempty"`
	Problem         string                `json:"problem,omitempty"`
}

type OtherLink struct {
	ID      string `json:"id"`
	SpaceID string `json:"spaceID"`
}

type CalendarChoice struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Start string `json:"start"`
	End   string `json:"end"`
}

type Subscription struct {
	ID           string   `json:"id"`
	ShowTitle    bool     `json:"showTitle"`
	HappeningIDs []string `json:"happeningIDs,omitempty"`
	LastFetch    string   `json:"lastFetch,omitempty"`
}

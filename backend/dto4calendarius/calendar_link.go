package dto4calendarius

import (
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	core "github.com/sneat-co/sneat-go-core"
	"github.com/strongo/validation"
)

type CalendarLinkCommand struct {
	dto4spaceus.SpaceRequest
	Action       string `json:"action"`
	Management   bool   `json:"management,omitempty"`
	ConnectionID string `json:"connectionID"`
	Reference    string `json:"reference"`
	Scope        string `json:"scope"`
	Target       string `json:"target,omitempty"`
	Preview      string `json:"preview,omitempty"`
	Title        string `json:"title,omitempty"`
	Time         string `json:"time,omitempty"`
	Cancellation string `json:"cancellation,omitempty"`
}

func (r CalendarLinkCommand) Validate() error {
	if err := r.SpaceRequest.Validate(); err != nil {
		return err
	}
	bad := validation.NewErrBadRequestFieldValue("reference", "invalid calendar selection")
	if r.ConnectionID == "" && r.Reference != "" || len(r.ConnectionID) > 100 || r.Reference == "" && r.Target == "" || len(r.Reference) > 8192 || len(r.Target) > 100 || r.Target != "" && !core.IsAlphanumericOrUnderscore(r.Target) {
		return bad
	}
	if r.Scope != "one" && r.Scope != "series" && r.Scope != "future" {
		return bad
	}
	if (r.Action == "manage" || r.Management) && (r.Reference != "" || r.Target == "" || r.Action != "manage" && r.Action != "publish" && r.Action != "suppress" && r.Action != "unlink") {
		return bad
	}
	switch r.Action {
	case "preview", "manage":
		return nil
	case "import", "link", "apply", "unlink", "suppress", "publish", "match":
		if len(r.Preview) != 64 {
			return bad
		}
	default:
		return bad
	}
	return nil
}

type LinkFields struct {
	Title     string `json:"title"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Through   string `json:"through,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}
type CalendarComparison struct {
	OwnerCopy     bool        `json:"ownerCopy,omitempty"`
	Management    bool        `json:"management,omitempty"`
	Problem       string      `json:"problem,omitempty"`
	Preview       string      `json:"preview,omitempty"`
	Target        string      `json:"target,omitempty"`
	State         string      `json:"state,omitempty"`
	Zone          string      `json:"zone,omitempty"`
	Source        *LinkFields `json:"source,omitempty"`
	Native        *LinkFields `json:"native,omitempty"`
	SourceChanges []string    `json:"sourceChanges,omitempty"`
	NativeChanges []string    `json:"nativeChanges,omitempty"`
	Suppressed    bool        `json:"suppressed,omitempty"`
	Saved         bool        `json:"saved,omitempty"`
}

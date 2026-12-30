package dto4calendarius

import (
	"time"

	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/strongo/validation"
)

const (
	// AgendaMaxDays is how far apart from and to of an agenda may be.
	AgendaMaxDays = 62
	// AgendaMaxLimit is the largest page of an agenda, and the default.
	AgendaMaxLimit = 100
	// Years outside these bounds are a mistake, and some of them have no
	// YYYY-MM-DD form.
	agendaMinDate, agendaMaxDate = "1900-01-01", "2199-12-31"
)

// AgendaRequest asks what is on in a Space from one date to another.
type AgendaRequest struct {
	dto4spaceus.SpaceRequest
	// From and To are YYYY-MM-DD dates in TimeZone, both included.
	From string
	To   string
	// TimeZone is an IANA name; if empty, the time zone of the Space applies.
	TimeZone string
	// Limit is the size of a page; 0 means AgendaMaxLimit.
	Limit int
	// Cursor is the NextCursor of the page before, or empty.
	Cursor string
}

// Validate returns error if not valid
func (v AgendaRequest) Validate() error {
	if err := v.SpaceRequest.Validate(); err != nil {
		return err
	}
	from, err := validateAgendaDate("from", v.From)
	if err != nil {
		return err
	}
	to, err := validateAgendaDate("to", v.To)
	if err != nil {
		return err
	}
	if to.Before(from) {
		return validation.NewErrBadRequestFieldValue("to", "must not be before from")
	}
	if to.After(from.AddDate(0, 0, AgendaMaxDays)) {
		return validation.NewErrBadRequestFieldValue("to", "must be at most 62 days after from")
	}
	if v.TimeZone != "" {
		if _, err = calendariusmodels.LoadRecurringTimeZone(v.TimeZone); err != nil {
			return validation.NewErrBadRequestFieldValue("timeZone", "must be an IANA time zone name like Europe/Dublin")
		}
	}
	if v.Limit < 0 || v.Limit > AgendaMaxLimit {
		return validation.NewErrBadRequestFieldValue("limit", "must be from 1 to 100")
	}
	return nil
}

func validateAgendaDate(field, value string) (date time.Time, err error) {
	if value == "" {
		return date, validation.NewErrRequestIsMissingRequiredField(field)
	}
	if date, err = time.Parse(time.DateOnly, value); err != nil || value < agendaMinDate || value > agendaMaxDate {
		return date, validation.NewErrBadRequestFieldValue(field, "must be a date like 2027-01-31")
	}
	return date, nil
}

const (
	AgendaStatusActive    = "active"
	AgendaStatusCancelled = "cancelled"
)

// AgendaEvent is one occurrence of a happening.
type AgendaEvent struct {
	EventID string `json:"eventID"`
	SlotID  string `json:"slotID"`
	// LocalDate identifies the original recurring occurrence even after a move.
	LocalDate string `json:"localDate,omitempty"`
	Title     string `json:"title"`
	// Start and End are times with the UTC offset of the agenda's time zone.
	// If AllDay, they are dates, and End is the last day, included.
	Start   string `json:"start"`
	End     string `json:"end"`
	AllDay  bool   `json:"allDay"`
	Repeats bool   `json:"repeats"`
	// Status is AgendaStatusActive or AgendaStatusCancelled.
	Status string `json:"status"`
}

// AgendaUnreadable names a stored happening that cannot be placed.
type AgendaUnreadable struct {
	EventID string `json:"eventID"`
	Title   string `json:"title"`
	// When has the stored days, dates and times as they are, if there are any.
	When   string `json:"when,omitempty"`
	Reason string `json:"reason"`
}

// AgendaResponse is one page of an agenda.
type AgendaResponse struct {
	TimeZone string `json:"timeZone"`
	// Events are ordered by start.
	Events []AgendaEvent `json:"events"`
	// Unreadable is on the first page only.
	Unreadable []AgendaUnreadable `json:"unreadable,omitempty"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

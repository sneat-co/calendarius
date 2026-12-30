package dto4calendarius

import (
	"time"

	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
)

// SavedEventKey is the exact Family Space and event addressed by the card.
type SavedEventKey struct {
	dto4spaceus.SpaceRequest
	EventID string `json:"eventID"`
}

// SavedEventCreateProof contains claims for the host to seal after the original
// create succeeds. Keep both the claims and the resulting token app-private.
type SavedEventCreateProof struct {
	Key                 SavedEventKey `json:"key"`
	CreatorID           string        `json:"creatorID"`
	CreateRequestID     string        `json:"createRequestID"`
	CreatedAt           time.Time     `json:"createdAt"`
	ScheduleFingerprint string        `json:"scheduleFingerprint"`
}

// SavedEventSetupRequest opens the optional card with the original create proof.
type SavedEventSetupRequest struct {
	SavedEventKey
	CreateToken         string `json:"createToken"`
	IncludeParticipants bool   `json:"includeParticipants"`
}

// SavedEventMember is the complete app-private member-picker entry.
type SavedEventMember struct {
	ContactID            string `json:"contactID"`
	DisplayName          string `json:"displayName"`
	AlreadyParticipating bool   `json:"alreadyParticipating"`
}

// SavedEventReview identifies exactly the event state shown on the card.
type SavedEventReview struct {
	Version          int64     `json:"version"`
	PriceRevision    int64     `json:"priceRevision"`
	StateFingerprint string    `json:"stateFingerprint"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

// SavedEventSetup contains only details needed by the authenticated app card.
type SavedEventSetup struct {
	Title              string             `json:"title"`
	LocalStartDate     string             `json:"localStartDate"`
	CanAddExpectedCost bool               `json:"canAddExpectedCost"`
	Participants       []SavedEventMember `json:"participants,omitempty"`
	Review             SavedEventReview   `json:"review"`
}

// SavedEventExpectedCost is the total estimate for one occurrence.
type SavedEventExpectedCost struct {
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

// SaveSavedEventSetupRequest contains the complete reviewed change. For retry,
// the same request ID and reviewed payload accompanied by proof must be sent.
type SaveSavedEventSetupRequest struct {
	SavedEventKey
	receipts4spaceus.WithRequestID
	CreateToken  string                  `json:"createToken"`
	Review       SavedEventReview        `json:"review"`
	ContactIDs   []string                `json:"contactIDs,omitempty"`
	ExpectedCost *SavedEventExpectedCost `json:"expectedCost,omitempty"`
}

// SaveSavedEventSetupResult confirms an applied operation, without presenting
// the current event or membership state.
type SaveSavedEventSetupResult struct {
	EventID        string `json:"eventID"`
	AlreadyApplied bool   `json:"alreadyApplied"`
}

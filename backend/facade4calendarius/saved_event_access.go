package facade4calendarius

import (
	"context"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
)

// SavedEventAuthority states which current grants the host must verify.
// Preview requires Calendar read. Edit requires Calendar edit and general
// write. ContactsRead is also required for participant-bearing retries.
type SavedEventAuthority struct {
	Edit         bool
	ContactsRead bool
}

// SavedEventAccess is the trusted host boundary. Directory and authorization
// callbacks always use the supplied transaction and exact Space snapshot.
// OpenSavedEventCreateProof opens only an authenticated, original create proof.
// VerifySavedEventConfirmation authenticates the exact reviewed input, including
// its expiry, without rejecting solely on age. The Calendarius transaction
// checks expiry on a receipt miss so an authorized retry can check its result.
type SavedEventAccess interface {
	AuthorizeSavedEvent(ctx facade.ContextWithUser, tx dal.ReadTransaction, space dbo4spaceus.SpaceEntry, key dto4calendarius.SavedEventKey, authority SavedEventAuthority) error
	OpenSavedEventCreateProof(ctx context.Context, token string) (dto4calendarius.SavedEventCreateProof, error)
	VerifySavedEventConfirmation(ctx facade.ContextWithUser, request dto4calendarius.SaveSavedEventSetupRequest) error
	ListSavedEventMembers(ctx facade.ContextWithUser, tx dal.ReadTransaction, space dbo4spaceus.SpaceEntry) ([]dto4calendarius.SavedEventMember, error)
	ValidateSavedEventMembers(ctx facade.ContextWithUser, tx dal.ReadTransaction, space dbo4spaceus.SpaceEntry, contactIDs []string) error
}

package facade4calendarius

import (
	"context"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/userus/dbo4userus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	core "github.com/sneat-co/sneat-go-core"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"slices"
)

// Continuity is established from native lifecycle generations, never a
// display name, mutable role list or user ID alone. Missing legacy evidence
// requires enrollment by the authority that owns it, never on a feed fetch.
type calendarMembership struct{ Space, Contact, Membership, Binding string }

func publicationMembership(ctx context.Context, tx dal.ReadTransaction, p *dal4spaceus.SpaceWorkerParams) (calendarMembership, error) {
	var zero calendarMembership
	if err := p.RequireSpaceMember(ctx, tx); err != nil {
		return zero, err
	}
	if p.Space.Data.Status != dbmodels.StatusActive || !dbo4spaceus.IsValidSpaceLifecycleEpoch(p.Space.Data.LifecycleEpoch) {
		return zero, dal4spaceus.ErrNotSpaceMember
	}
	u := dbo4userus.NewUserEntry(p.UserID())
	if err := tx.Get(ctx, u.Record); err != nil {
		return zero, calendarAuthorityError(err)
	}
	sid := string(p.Space.ID)
	brief := u.Data.Spaces[sid]
	if u.Data.Status != dbmodels.StatusActive || u.Data.MergedIntoUserID != "" || !slices.Contains(u.Data.SpaceIDs, sid) || brief == nil || !core.IsAlphanumericOrUnderscore(brief.UserContactID) {
		return zero, dal4spaceus.ErrNotSpaceMember
	}
	contact := new(briefs4contactus.ContactBase)
	if err := tx.Get(ctx, record.NewRecordWithData(dal4contactus.NewContactKey(p.Space.ID, brief.UserContactID), contact)); err != nil {
		return zero, calendarAuthorityError(err)
	}
	if contact.UserID != u.ID || contact.Status != dbmodels.StatusActive || !contact.IsSpaceMember() || !dbo4spaceus.IsValidSpaceLifecycleEpoch(contact.MembershipGeneration) || !dbo4spaceus.IsValidSpaceLifecycleEpoch(contact.BindingGeneration) {
		return zero, dal4spaceus.ErrNotSpaceMember
	}
	return calendarMembership{p.Space.Data.LifecycleEpoch, brief.UserContactID, contact.MembershipGeneration, contact.BindingGeneration}, nil
}

func calendarAuthorityError(err error) error {
	if record.IsNotFound(err) {
		return dal4spaceus.ErrNotSpaceMember
	}
	return errPrivateCalendar
}

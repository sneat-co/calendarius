package facade4calendarius

import (
	"context"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
)

// The show entry readers answer the two read questions a managing extension
// (AskStage) asks about a show's entry, happenings/{showID}: which show roles
// a user holds on it, and its brief. They write nothing. getter is any read
// session: the database itself (AskStage reads outside its transactions) or
// a transaction.
//
// Only an entry that carries this extension's show marker counts. A missing
// entry, a deleted one, or one without the marker (no marker, or another
// extension's) is answered as no entry: no roles, and a nil brief. A
// cancelled entry is still the show's entry: its roles count as they stand
// (a cancel removes none) and its brief says Canceled.

// ShowEntryRoles returns the show roles (host, moderator, caller, speaker;
// sorted) that userID holds on the show's entry, read as the show-role rules
// read them (show_role_grants.go): the user is resolved to the one contact
// bound to them by the identity rule there, and that contact's keys on the
// whole entry are the answer. A user the rule resolves to no contact (not a
// member of the Space, no or several bound member contacts, an inactive
// contact) holds none. With no show role on the entry it reads nothing more
// than the entry.
func (v *ShowEntries) ShowEntryRoles(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef, userID string) ([]string, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: userID is required", facade.ErrBadRequest)
	}
	entry, err := v.readMarkedShowEntry(ctx, getter, ref)
	if err != nil || entry == nil {
		return nil, err
	}
	held := dbo4calendarius.ShowRolesInRelated(entry.Related)
	if len(held) == 0 {
		return nil, nil
	}
	space := dbo4spaceus.NewSpaceEntry(ref.SpaceID)
	if err = getter.Get(ctx, space.Record); err != nil {
		return nil, fmt.Errorf("failed to read the Space to resolve show roles: %w", err)
	}
	authority := &showRoleAuthority{ctx: ctx, tx: getter, spaceID: ref.SpaceID, spaceUserIDs: space.Data.UserIDs}
	actor, err := authority.identity(userID)
	if err != nil || actor == nil {
		return nil, err
	}
	return held[actor.contactID], nil
}

// ShowEntryBrief returns the show entry's brief: its ID, title, start (UTC),
// length in minutes and whether it is cancelled. The entry is read through
// the Event projection (event_happening_projection.go), which validates it,
// so its start is the instant its stored date, time and UTC offset name,
// already checked against its time zone. An entry with no complete start has
// a zero Start. It returns nil, nil when there is no show entry (see above).
func (v *ShowEntries) ShowEntryBrief(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef) (*calendariusmodels.HappeningBrief, error) {
	entry, err := v.readMarkedShowEntry(ctx, getter, ref)
	if err != nil || entry == nil {
		return nil, err
	}
	event, err := eventHappeningProjection(ctx, getter, ref.SpaceID, ref.ShowID, entry, nil)
	if err != nil {
		return nil, err
	}
	// An unscheduled event has no start instant: the zero time, which the
	// port's reader takes as "no date".
	start, _ := eventStartInstant(event)
	return &calendariusmodels.HappeningBrief{
		ID:              ref.ShowID,
		Title:           event.Title,
		Start:           start.UTC(),
		Location:        event.Location,
		DurationMinutes: event.DurationMinutes,
		Canceled:        event.Status == calendariusmodels.EventHappeningStatusCanceled,
	}, nil
}

// readMarkedShowEntry reads the entry, or returns nil when there is no show
// entry of this extension.
func (v *ShowEntries) readMarkedShowEntry(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef) (*dbo4calendarius.HappeningDbo, error) {
	if err := showEntryRequest(ref).Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", facade.ErrBadRequest, err)
	}
	entry := dbo4calendarius.NewHappeningEntry(ref.SpaceID, ref.ShowID)
	if err := getter.Get(ctx, entry.Record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read show entry: %w", err)
	}
	if entry.Data.Status == dbo4calendarius.HappeningStatusDeleted || !dal4calendarius.HasShowMarker(entry.Data, v.ext.ID) {
		return nil, nil
	}
	return entry.Data, nil
}

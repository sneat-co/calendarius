package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
)

// The show entry readers answer the two read questions a managing extension
// (AMAStage) asks about a show's entry, happenings/{showID}: which show roles
// a user holds on it, and its brief. They write nothing. getter is any read
// session: the database itself (AMAStage reads outside its transactions) or
// a transaction.
//
// Only a single event that carries this extension's show marker counts. A
// missing entry, a deleted one, one of another kind or type, or one without
// the marker (no marker, or another extension's) is answered as no entry: no
// roles, and a nil brief. A marked entry cannot become deleted through the
// calendar's routes while its extension is registered (the managed-entry
// guard refuses delete_slot), so the port's writers need no deleted case. A
// cancelled entry is still the show's entry: its roles count as they stand
// (a cancel removes none) and its brief says Canceled.

// ShowEntryRoles returns the sorted show roles that userID holds on the show's entry, read as the show-role rules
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
// length in minutes and whether it is cancelled. It is one read of the entry.
// Only what the brief uses is validated: the happening's own fields (type,
// kind, title, status, cancellation) and its slot, by the event rules, which
// check the date, time and UTC offset against the time zone. The entry's
// Linkage data (related, relatedIDs, the hierarchy) is neither read nor
// checked: the generic linkage routes now refuse changes to a show entry,
// but data stored before that guard, or by any path that skips it, must not
// take the show's brief down. An entry with no complete
// start has a zero Start. It returns nil, nil when there is no show entry
// (see above).
func (v *ShowEntries) ShowEntryBrief(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef) (*calendariusmodels.HappeningBrief, error) {
	entry, err := v.readMarkedShowEntry(ctx, getter, ref)
	if err != nil || entry == nil {
		return nil, err
	}
	return showBrief(ref, entry)
}

func showBrief(ref ShowEntryRef, entry *dbo4calendarius.HappeningDbo) (*calendariusmodels.HappeningBrief, error) {
	if err := entry.HappeningBase.Validate(); err != nil {
		return nil, fmt.Errorf("%w: show entry %q: %v", contract4calendarius.ErrEventHappeningCorrupt, ref.ShowID, err)
	}
	// The event rules in Validate have projected the plan, so this cannot fail.
	spec, _, _ := entry.EventHappeningSpecAndRecurrence()
	// An unscheduled event has no start instant: the zero time, which the
	// port's reader takes as "no date".
	start, _ := eventStartInstant(spec)
	return &calendariusmodels.HappeningBrief{
		ID:              ref.ShowID,
		Title:           spec.Title,
		Start:           start.UTC(),
		Location:        spec.Location,
		DurationMinutes: spec.DurationMinutes,
		Canceled:        entry.Status == dbo4calendarius.HappeningStatusCanceled,
	}, nil
}

// ShowEntryForPayment reads the original event in the caller's transaction.
// Only an absent document or a valid tombstone belonging to this extension
// proves deletion. An unrelated event or unusable record cannot authorize a refund.
func (v *ShowEntries) ShowEntryForPayment(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef) (*calendariusmodels.HappeningBrief, error) {
	data, err := fetchShowEntry(ctx, getter, ref)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, ErrShowEntryNotFound
	}
	if !v.ownsShowEntry(data) {
		return nil, fmt.Errorf("%w: original show marker or event type differs", contract4calendarius.ErrEventHappeningCorrupt)
	}
	for id := range data.Ext {
		if id != v.ext.ID && dal4calendarius.HasShowMarker(data, id) {
			return nil, fmt.Errorf("%w: competing show markers", contract4calendarius.ErrEventHappeningCorrupt)
		}
	}
	brief, err := showBrief(ref, data)
	if err != nil {
		return nil, err
	}
	if data.Status == dbo4calendarius.HappeningStatusDeleted {
		return nil, ErrShowEntryNotFound
	}
	return brief, nil
}

func (v *ShowEntries) ownsShowEntry(entry *dbo4calendarius.HappeningDbo) bool {
	return entry.Kind == dbo4calendarius.HappeningKindEvent && entry.Type == dbo4calendarius.HappeningTypeSingle && dal4calendarius.HasShowMarker(entry, v.ext.ID)
}

// readMarkedShowEntry reads the entry, or returns nil when there is no show
// entry of this extension: only a single event, the one shape the port
// writes, carrying the marker and not deleted, is one.
func (v *ShowEntries) readMarkedShowEntry(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef) (*dbo4calendarius.HappeningDbo, error) {
	data, err := fetchShowEntry(ctx, getter, ref)
	if err != nil || data == nil {
		return nil, err
	}
	if data.Status == dbo4calendarius.HappeningStatusDeleted || !v.ownsShowEntry(data) {
		return nil, nil
	}
	return data, nil
}

func fetchShowEntry(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef) (*dbo4calendarius.HappeningDbo, error) {
	if getter == nil {
		return nil, errors.New("read session is required")
	}
	if err := showEntryRequest(ref).Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", facade.ErrBadRequest, err)
	}
	if err := calendariusmodels.ValidateEventHappeningID(ref.ShowID); err != nil {
		return nil, fmt.Errorf("%w: %w", facade.ErrBadRequest, err)
	}
	entry := dbo4calendarius.NewHappeningEntry(ref.SpaceID, ref.ShowID)
	if err := getter.Get(ctx, entry.Record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read show entry: %w", err)
	}
	return entry.Data, nil
}

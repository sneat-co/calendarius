// Package convoservice4calendarius adapts Calendarius application facades to
// the persistence-free conversational client contract.
//
// It is the Calendarius sibling of botservice4contactus. Until it existed no
// host could bind a convo4calendarius.Service, so the conversational catalog
// registered UNCONFIGURED and every calendar action failed closed at execution
// with "calendarius conversational service is not configured" — advertised to
// the model, then unable to run.
package convoservice4calendarius

import (
	"context"
	"fmt"
	"strings"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/contactus/backend/dal4contactus"
	"github.com/sneat-co/ext-calendarius/backend/convo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

// defaultDurationMinutes matches the facade's own default for a one-time slot
// with no explicit end, so a conversational "meet at 3pm" behaves the same as
// any other client that omits a duration.
const defaultDurationMinutes = 60

// Service implements the Calendarius conversational client contract using the
// existing membership-gated application facades.
type Service struct{}

// New returns the default Calendarius conversational service implementation.
func New() convo4calendarius.Service { return Service{} }

// contextWithUser mirrors botservice4contactus: the facades are
// membership-gated, so a request without a user context is refused here rather
// than reaching persistence.
func contextWithUser(ctx context.Context) (facade.ContextWithUser, error) {
	userCtx, ok := ctx.(facade.ContextWithUser)
	if !ok {
		return nil, fmt.Errorf("calendarius conversational service requires a user context")
	}
	return userCtx, nil
}

// ResolveContacts maps participant NAMES to space contacts.
//
// Only unambiguous matches are returned: a name matching several contacts is
// omitted, which the runtime turns into a clarification. Guessing one of them
// would silently invite the wrong person to a meeting — a mistake nobody would
// notice until the event.
func (Service) ResolveContacts(ctx context.Context, spaceID string, names []string) ([]convo4calendarius.Contact, error) {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return nil, err
	}
	db, err := facade.GetSneatDB(userCtx)
	if err != nil {
		return nil, err
	}
	entry := dal4contactus.NewContactusSpaceEntry(coretypes.SpaceID(spaceID))
	if err = db.Get(userCtx, entry.Record); err != nil {
		return nil, fmt.Errorf("failed to get contactus space %s: %w", spaceID, err)
	}
	resolved := make([]convo4calendarius.Contact, 0, len(names))
	for _, name := range names {
		var matches []convo4calendarius.Contact
		for contactID, brief := range entry.Data.Contacts {
			if brief == nil {
				continue
			}
			title := brief.GetTitle()
			if title == "" || !strings.Contains(strings.ToLower(title), strings.ToLower(name)) {
				continue
			}
			matches = append(matches, convo4calendarius.Contact{ID: contactID, DisplayName: title})
		}
		if len(matches) == 1 {
			resolved = append(resolved, matches[0])
		}
	}
	return resolved, nil
}

// CreateEvent creates a one-time happening through the application facade.
func (Service) CreateEvent(ctx context.Context, request convo4calendarius.CreateEventRequest) (convo4calendarius.Event, error) {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return convo4calendarius.Event{}, err
	}
	duration := request.DurationMinutes
	if duration <= 0 {
		duration = defaultDurationMinutes
	}
	slot := &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start:             dbo4calendarius.DateTime{Date: request.Date, Time: request.Time},
				DurationInMinutes: duration,
			},
			// A conversational event is always a one-off; recurring creation is
			// deliberately not exposed to this surface yet.
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
	}
	happening := &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Status: string(dbmodels.StatusActive),
			Title:  strings.TrimSpace(request.Title),
			Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": slot},
		},
	}
	response, err := facade4calendarius.CreateHappening(userCtx, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.SpaceID)},
		Happening:    happening,
	})
	if err != nil {
		return convo4calendarius.Event{}, err
	}
	if len(request.ParticipantIDs) > 0 {
		if err = facade4calendarius.AddParticipantsToHappening(userCtx, dto4calendarius.HappeningContactsRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.SpaceID)},
				HappeningID:  response.ID,
			},
			Contacts: contactRefs(request.SpaceID, request.ParticipantIDs),
		}); err != nil {
			// The event exists; say so rather than implying nothing happened.
			return convo4calendarius.Event{}, fmt.Errorf(
				"event %q was created but participants were not added: %w", happening.Title, err)
		}
	}
	return convo4calendarius.Event{
		ID:            response.ID,
		Title:         happening.Title,
		HappeningType: string(dbo4calendarius.HappeningTypeSingle),
		When:          formatWhen(request.Date, request.Time),
	}, nil
}

// ListEvents returns active one-time happenings plus recurring briefs.
func (Service) ListEvents(ctx context.Context, spaceID string) ([]convo4calendarius.Event, error) {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return nil, err
	}
	spaceRequest := dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)}

	singles, err := facade4calendarius.GetActiveSingleHappenings(userCtx, spaceRequest)
	if err != nil {
		return nil, err
	}
	events := make([]convo4calendarius.Event, 0, len(singles))
	for _, entry := range singles {
		if entry.Data == nil {
			continue
		}
		id, _ := entry.Key.ID.(string)
		events = append(events, convo4calendarius.Event{
			ID:            id,
			Title:         entry.Data.Title,
			HappeningType: string(dbo4calendarius.HappeningTypeSingle),
			When:          whenFromSlots(entry.Data.Slots),
		})
	}

	recurring, err := facade4calendarius.GetRecurringHappeningBriefs(userCtx, spaceRequest)
	if err != nil {
		return nil, err
	}
	for id, brief := range recurring {
		if brief == nil {
			continue
		}
		events = append(events, convo4calendarius.Event{
			ID:            id,
			Title:         brief.Title,
			HappeningType: string(dbo4calendarius.HappeningTypeRecurring),
			When:          whenFromSlots(brief.Slots),
		})
	}
	return events, nil
}

// DeleteEvent deletes a happening through the application facade.
func (Service) DeleteEvent(ctx context.Context, spaceID, happeningID, _ string) error {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return err
	}
	return facade4calendarius.DeleteHappening(userCtx, dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)},
		HappeningID:  happeningID,
	})
}

// contactRefs maps resolved contact IDs to the space-scoped refs the
// participants facade expects.
func contactRefs(spaceID string, contactIDs []string) []dbo4linkage.ShortSpaceModuleItemRef {
	refs := make([]dbo4linkage.ShortSpaceModuleItemRef, 0, len(contactIDs))
	for _, id := range contactIDs {
		refs = append(refs, dbo4linkage.ShortSpaceModuleItemRef{ID: id, SpaceID: coretypes.SpaceID(spaceID)})
	}
	return refs
}

// formatWhen renders a date and optional time for display. The contract says
// When is already formatted by the application service, so a client never does
// date presentation itself.
func formatWhen(date, timeOfDay string) string {
	if timeOfDay == "" {
		return date
	}
	return date + " " + timeOfDay
}

// whenFromSlots renders the first slot's start, which is what a conversational
// listing needs; a happening with no slots renders empty rather than inventing
// a time.
func whenFromSlots(slots map[string]*dbo4calendarius.HappeningSlot) string {
	for _, slot := range slots {
		if slot == nil {
			continue
		}
		return formatWhen(slot.Start.Date, slot.Start.Time)
	}
	return ""
}

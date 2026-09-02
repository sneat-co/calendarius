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
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contract4contactus"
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
//
// Contacts are reached through an INJECTED contract, never by reading Contactus
// storage: Calendarius may depend on extension contracts but not on another
// extension's implementation, which its own CI boundary check enforces. The
// host binds the Contactus-backed implementation, exactly as it already does
// for the conversational catalog itself.
type Service struct {
	contacts contract4contactus.ConvoService
}

// New returns the Calendarius conversational service.
//
// contacts may be nil: participant resolution then resolves nothing, which the
// runtime turns into a clarification. That is deliberate — a host that has not
// wired contacts should ask the user rather than silently create events with
// no participants.
func New(contacts contract4contactus.ConvoService) convo4calendarius.Service {
	return Service{contacts: contacts}
}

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
func (s Service) ResolveContacts(ctx context.Context, spaceID string, names []string) ([]convo4calendarius.Contact, error) {
	if _, err := contextWithUser(ctx); err != nil {
		return nil, err
	}
	if s.contacts == nil {
		return nil, nil
	}
	all, err := s.contacts.ListContacts(ctx, spaceID)
	if err != nil {
		return nil, fmt.Errorf("failed to list contacts of space %s: %w", spaceID, err)
	}
	resolved := make([]convo4calendarius.Contact, 0, len(names))
	for _, name := range names {
		var matches []convo4calendarius.Contact
		for _, contact := range all {
			if contact.Name == "" || !strings.Contains(strings.ToLower(contact.Name), strings.ToLower(name)) {
				continue
			}
			matches = append(matches, convo4calendarius.Contact{ID: contact.ID, DisplayName: contact.Name})
		}
		if len(matches) == 1 {
			resolved = append(resolved, matches[0])
		}
	}
	return resolved, nil
}

// CreateEvent creates a one-time happening through the application facade.
func (s Service) CreateEvent(ctx context.Context, request convo4calendarius.CreateEventRequest) (convo4calendarius.Event, error) {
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
func (s Service) ListEvents(ctx context.Context, spaceID string) ([]convo4calendarius.Event, error) {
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
func (s Service) DeleteEvent(ctx context.Context, spaceID, happeningID, _ string) error {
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
// contactRefs builds participant refs for the conversational flow. It leaves
// Role empty, which resolves to "participant" — the conversation has no way to
// ask for a role yet, and must keep producing exactly what it produced before.
func contactRefs(spaceID string, contactIDs []string) []dto4calendarius.HappeningContactRef {
	refs := make([]dto4calendarius.HappeningContactRef, 0, len(contactIDs))
	for _, id := range contactIDs {
		refs = append(refs, dto4calendarius.HappeningContactRef{
			ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: id, SpaceID: coretypes.SpaceID(spaceID)},
		})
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

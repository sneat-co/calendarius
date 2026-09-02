// Package botservice4calendarius adapts Calendarius application facades to the
// persistence-free conversational client contract.
package botservice4calendarius

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// ContactResolver resolves names to Contacts without coupling Calendarius to
// the Contactus implementation. A host composes it from the Contactus port.
type ContactResolver interface {
	ResolveContacts(ctx context.Context, spaceID string, names []string) ([]convo4calendarius.Contact, error)
}

// Service implements the Calendarius conversational application port.
type Service struct {
	contacts ContactResolver
}

// New returns a service configured with a Contactus-independent resolver.
func New(contacts ContactResolver) convo4calendarius.Service {
	return Service{contacts: contacts}
}

func contextWithUser(ctx context.Context) (facade.ContextWithUser, error) {
	userCtx, ok := ctx.(facade.ContextWithUser)
	if !ok {
		return nil, fmt.Errorf("calendarius conversational service requires a user context")
	}
	return userCtx, nil
}

// ResolveContacts resolves participants through the injected Contactus port.
func (s Service) ResolveContacts(ctx context.Context, spaceID string, names []string) ([]convo4calendarius.Contact, error) {
	if s.contacts == nil {
		return nil, fmt.Errorf("calendarius conversational contact resolver is not configured")
	}
	return s.contacts.ResolveContacts(ctx, spaceID, names)
}

// CreateEvent creates a one-time happening and links its resolved contacts.
func (Service) CreateEvent(ctx context.Context, request convo4calendarius.CreateEventRequest) (convo4calendarius.Event, error) {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return convo4calendarius.Event{}, err
	}
	spaceID := coretypes.SpaceID(request.SpaceID)
	response, err := facade4calendarius.CreateHappening(userCtx, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID},
		Happening: &dbo4calendarius.HappeningBrief{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type:   dbo4calendarius.HappeningTypeSingle,
				Kind:   dbo4calendarius.HappeningKindAppointment,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  request.Title,
				Slots: map[string]*dbo4calendarius.HappeningSlot{
					"slot1": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start:             dbo4calendarius.DateTime{Date: request.Date, Time: request.Time},
							DurationInMinutes: request.DurationMinutes,
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					}},
				},
			},
		},
	})
	if err != nil {
		return convo4calendarius.Event{}, err
	}
	if len(request.ParticipantIDs) > 0 {
		// Role left empty, which resolves to "participant": the bot flow has no
		// way to ask for a role and must keep producing exactly what it did.
		contacts := make([]dto4calendarius.HappeningContactRef, 0, len(request.ParticipantIDs))
		for _, contactID := range request.ParticipantIDs {
			contacts = append(contacts, dto4calendarius.HappeningContactRef{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: contactID, SpaceID: spaceID},
			})
		}
		if err = facade4calendarius.AddParticipantsToHappening(userCtx, dto4calendarius.HappeningContactsRequest{
			HappeningRequest: dto4calendarius.HappeningRequest{
				SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: spaceID},
				HappeningID:   response.ID,
				HappeningType: dbo4calendarius.HappeningTypeSingle,
			},
			Contacts: contacts,
		}); err != nil {
			return convo4calendarius.Event{}, fmt.Errorf("event created but failed to link participants: %w", err)
		}
	}
	return convo4calendarius.Event{
		ID:            response.ID,
		Title:         request.Title,
		HappeningType: dbo4calendarius.HappeningTypeSingle,
		When:          strings.TrimSpace(request.Date + " " + request.Time),
	}, nil
}

// ListEvents returns active single and recurring happenings as compact views.
func (Service) ListEvents(ctx context.Context, spaceID string) ([]convo4calendarius.Event, error) {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return nil, err
	}
	request := dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)}
	singles, err := facade4calendarius.GetActiveSingleHappenings(userCtx, request)
	if err != nil {
		return nil, err
	}
	events := make([]convo4calendarius.Event, 0, len(singles))
	for _, entry := range singles {
		if entry.Data == nil {
			continue
		}
		event := convo4calendarius.Event{ID: entry.ID, Title: entry.Data.Title, HappeningType: dbo4calendarius.HappeningTypeSingle}
		for _, slot := range entry.Data.Slots {
			event.When = strings.TrimSpace(slot.Start.Date + " " + slot.Start.Time)
			break
		}
		events = append(events, event)
	}
	recurring, err := facade4calendarius.GetRecurringHappeningBriefs(userCtx, request)
	if err != nil {
		return nil, err
	}
	for id, brief := range recurring {
		if brief == nil {
			continue
		}
		event := convo4calendarius.Event{ID: id, Title: brief.Title, HappeningType: dbo4calendarius.HappeningTypeRecurring}
		for _, slot := range brief.Slots {
			event.When = strings.TrimSpace(string(slot.Repeats) + " " + slot.Start.Time)
			break
		}
		events = append(events, event)
	}
	sort.Slice(events, func(i, j int) bool { return events[i].When < events[j].When })
	return events, nil
}

// DeleteEvent removes a happening through the membership-gated facade.
func (Service) DeleteEvent(ctx context.Context, spaceID, happeningID, happeningType string) error {
	userCtx, err := contextWithUser(ctx)
	if err != nil {
		return err
	}
	return facade4calendarius.DeleteHappening(userCtx, dto4calendarius.HappeningRequest{
		SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(spaceID)},
		HappeningID:   happeningID,
		HappeningType: happeningType,
	})
}

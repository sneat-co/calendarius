package convoservice4calendarius

import (
	"context"
	"testing"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendariustest"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contract4contactus"
)

// contextBoundService binds a fixed, user-scoped context to every call,
// ignoring whatever ctx the conformance suite passes. This service's facades
// are membership-gated and require a user context (see
// TestServiceRequiresUserContext below), but that requirement is plumbing,
// not part of the ResolveContacts contract itself, so the shared suite
// deliberately stays agnostic about it — binding the context here is this
// implementation's own responsibility.
type contextBoundService struct {
	ctx     context.Context
	service convo4calendarius.Service
}

func (s contextBoundService) ResolveContacts(_ context.Context, spaceID string, names []string) ([]convo4calendarius.Contact, error) {
	return s.service.ResolveContacts(s.ctx, spaceID, names)
}

func (s contextBoundService) CreateEvent(_ context.Context, request convo4calendarius.CreateEventRequest) (convo4calendarius.Event, error) {
	return s.service.CreateEvent(s.ctx, request)
}

func (s contextBoundService) ListEvents(_ context.Context, spaceID string) ([]convo4calendarius.Event, error) {
	return s.service.ListEvents(s.ctx, spaceID)
}

func (s contextBoundService) DeleteEvent(_ context.Context, spaceID, happeningID, happeningType string) error {
	return s.service.DeleteEvent(s.ctx, spaceID, happeningID, happeningType)
}

// TestServiceConformsToContract runs the shared convo4calendarius conformance
// suite against the REAL implementation. A test fake that behaves BETTER than
// this real service is exactly how sneat-bots' memoryService once hid a bug:
// it returned a ClarificationError itself, while this service returned a bare
// fmt.Errorf on the same path, and every test still passed. Running the
// identical suite here and against the fake in sneat-bots is what would have
// caught that drift immediately instead of reactively (sneat-bots#53, #55).
func TestServiceConformsToContract(t *testing.T) {
	convo4calendariustest.RunServiceConformance(t, func(t *testing.T, contacts []convo4calendarius.Contact) convo4calendarius.Service {
		t.Helper()
		contactusContacts := make([]contract4contactus.Contact, len(contacts))
		for i, c := range contacts {
			contactusContacts[i] = contract4contactus.Contact{ID: c.ID, Name: c.DisplayName}
		}
		return contextBoundService{
			ctx:     newTestContext(t),
			service: New(fakeContacts{contacts: contactusContacts}),
		}
	})
}

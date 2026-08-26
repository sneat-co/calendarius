package botservice4calendarius

import (
	"context"
	"testing"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
)

type resolverStub struct {
	contacts []convo4calendarius.Contact
}

func (s resolverStub) ResolveContacts(_ context.Context, _ string, _ []string) ([]convo4calendarius.Contact, error) {
	return s.contacts, nil
}

func TestServiceResolveContactsUsesInjectedResolver(t *testing.T) {
	service := New(resolverStub{contacts: []convo4calendarius.Contact{{ID: "sarah", DisplayName: "Sarah Connor"}}})
	contacts, err := service.ResolveContacts(facade.NewContextWithUserID(context.Background(), "user1"), "space1", []string{"Sarah"})
	if err != nil {
		t.Fatal(err)
	}
	if len(contacts) != 1 || contacts[0].ID != "sarah" {
		t.Fatalf("contacts = %#v", contacts)
	}
}

func TestServiceResolveContactsFailsWithoutResolver(t *testing.T) {
	_, err := New(nil).ResolveContacts(facade.NewContextWithUserID(context.Background(), "user1"), "space1", []string{"Sarah"})
	if err == nil {
		t.Fatal("expected missing resolver error")
	}
}

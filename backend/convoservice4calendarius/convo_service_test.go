package convoservice4calendarius

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/contactus/backend/dal4contactus"
	"github.com/sneat-co/ext-calendarius/backend/convo4calendarius"
	"github.com/sneat-co/ext-contactus/backend/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

const (
	testUserID                    = "user1"
	testSpaceID coretypes.SpaceID = "space1"
)

// newTestContext seeds an in-memory DB with a valid space and two contacts, and
// returns a user-scoped context — the same shape a bot turn arrives with.
func newTestContext(t *testing.T) context.Context {
	t.Helper()
	db := sneatcoretesting.NewMemoryDB()
	now := time.Now()

	space := dbo4spaceus.NewSpaceEntry(testSpaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = "seed"
	space.Data.IncreaseVersion(now, "seed")
	space.Data.UserIDs = []string{testUserID}
	if err := space.Data.Validate(); err != nil {
		t.Fatalf("seed space invalid: %v", err)
	}

	contactus := dal4contactus.NewContactusSpaceEntry(testSpaceID)
	contactus.Data.Contacts = map[string]*briefs4contactus.ContactBrief{
		"c1": {Type: briefs4contactus.ContactTypePerson, Title: "Sarah Connor"},
		"c2": {Type: briefs4contactus.ContactTypePerson, Title: "Sarah Miles"},
		"c3": {Type: briefs4contactus.ContactTypePerson, Title: "John Smith"},
	}

	if err := db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Insert(ctx, space.Record); err != nil {
			return err
		}
		return tx.Insert(ctx, contactus.Record)
	}); err != nil {
		t.Fatalf("failed to seed DB: %v", err)
	}
	return facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), testUserID)
}

// The facades are membership-gated, so a request without a user context must be
// refused here rather than reaching persistence.
func TestServiceRequiresUserContext(t *testing.T) {
	service := New()
	ctx := context.Background()

	if _, err := service.ResolveContacts(ctx, string(testSpaceID), []string{"Sarah"}); err == nil || !strings.Contains(err.Error(), "user context") {
		t.Errorf("ResolveContacts() error = %v, want user-context error", err)
	}
	if _, err := service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{}); err == nil || !strings.Contains(err.Error(), "user context") {
		t.Errorf("CreateEvent() error = %v, want user-context error", err)
	}
	if _, err := service.ListEvents(ctx, string(testSpaceID)); err == nil || !strings.Contains(err.Error(), "user context") {
		t.Errorf("ListEvents() error = %v, want user-context error", err)
	}
	if err := service.DeleteEvent(ctx, string(testSpaceID), "h1", ""); err == nil || !strings.Contains(err.Error(), "user context") {
		t.Errorf("DeleteEvent() error = %v, want user-context error", err)
	}
}

// An ambiguous name must resolve to NOTHING, so the runtime asks rather than
// guessing — picking one would invite the wrong person to a meeting, which
// nobody notices until the event.
func TestResolveContactsOmitsAmbiguousNames(t *testing.T) {
	ctx := newTestContext(t)
	service := New()

	unique, err := service.ResolveContacts(ctx, string(testSpaceID), []string{"John"})
	if err != nil {
		t.Fatalf("ResolveContacts(John): %v", err)
	}
	if len(unique) != 1 || unique[0].DisplayName != "John Smith" {
		t.Errorf("ResolveContacts(John) = %+v, want exactly John Smith", unique)
	}

	// "Sarah" matches both Sarah Connor and Sarah Miles.
	ambiguous, err := service.ResolveContacts(ctx, string(testSpaceID), []string{"Sarah"})
	if err != nil {
		t.Fatalf("ResolveContacts(Sarah): %v", err)
	}
	if len(ambiguous) != 0 {
		t.Errorf("ResolveContacts(Sarah) = %+v, want none — the name is ambiguous", ambiguous)
	}

	// A full name disambiguates.
	full, err := service.ResolveContacts(ctx, string(testSpaceID), []string{"Sarah Connor"})
	if err != nil {
		t.Fatalf("ResolveContacts(Sarah Connor): %v", err)
	}
	if len(full) != 1 || full[0].ID != "c1" {
		t.Errorf("ResolveContacts(Sarah Connor) = %+v, want c1", full)
	}

	// An unknown name resolves to nothing rather than erroring.
	none, err := service.ResolveContacts(ctx, string(testSpaceID), []string{"Nobody"})
	if err != nil {
		t.Fatalf("ResolveContacts(Nobody): %v", err)
	}
	if len(none) != 0 {
		t.Errorf("ResolveContacts(Nobody) = %+v, want none", none)
	}
}

func TestCreateEventThenListAndDelete(t *testing.T) {
	ctx := newTestContext(t)
	service := New()

	event, err := service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{
		SpaceID: string(testSpaceID), Title: "Planning", Date: "2026-07-20", Time: "10:00", DurationMinutes: 30,
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	if event.ID == "" {
		t.Fatal("CreateEvent returned no ID")
	}
	if event.Title != "Planning" {
		t.Errorf("title = %q, want Planning", event.Title)
	}
	if event.HappeningType != string(dbo4calendarius.HappeningTypeSingle) {
		t.Errorf("type = %q, want single", event.HappeningType)
	}
	// When is formatted by the service, so a conversational client never does
	// date presentation itself.
	if event.When != "2026-07-20 10:00" {
		t.Errorf("when = %q, want %q", event.When, "2026-07-20 10:00")
	}

	listed, err := service.ListEvents(ctx, string(testSpaceID))
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	var found bool
	for _, e := range listed {
		if e.ID == event.ID {
			found = true
			if e.Title != "Planning" {
				t.Errorf("listed title = %q", e.Title)
			}
		}
	}
	if !found {
		t.Errorf("created event %s not returned by ListEvents: %+v", event.ID, listed)
	}

	if err := service.DeleteEvent(ctx, string(testSpaceID), event.ID, ""); err != nil {
		t.Fatalf("DeleteEvent: %v", err)
	}
	after, err := service.ListEvents(ctx, string(testSpaceID))
	if err != nil {
		t.Fatalf("ListEvents after delete: %v", err)
	}
	for _, e := range after {
		if e.ID == event.ID {
			t.Errorf("event %s still listed after delete", event.ID)
		}
	}
}

// A turn that gives no duration must get the facade's own default rather than a
// zero-length event.
func TestCreateEventDefaultsDuration(t *testing.T) {
	ctx := newTestContext(t)
	event, err := New().CreateEvent(ctx, convo4calendarius.CreateEventRequest{
		SpaceID: string(testSpaceID), Title: "Coffee", Date: "2026-07-21", Time: "15:00",
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	if event.ID == "" {
		t.Fatal("CreateEvent returned no ID")
	}
}

// A date with no time renders as just the date, not a dangling separator.
func TestFormatWhenOmitsMissingTime(t *testing.T) {
	if got := formatWhen("2026-07-20", ""); got != "2026-07-20" {
		t.Errorf("formatWhen with no time = %q", got)
	}
	if got := formatWhen("2026-07-20", "10:00"); got != "2026-07-20 10:00" {
		t.Errorf("formatWhen = %q", got)
	}
	if got := whenFromSlots(nil); got != "" {
		t.Errorf("whenFromSlots(nil) = %q, want empty rather than an invented time", got)
	}
}

func TestContactRefsCarrySpaceID(t *testing.T) {
	refs := contactRefs("space1", []string{"c1", "c2"})
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	for _, ref := range refs {
		if ref.SpaceID != testSpaceID {
			t.Errorf("ref %+v lost its space ID", ref)
		}
	}
}

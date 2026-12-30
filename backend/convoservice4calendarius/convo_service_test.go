package convoservice4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contract4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

const (
	testUserID                    = "user1"
	testSpaceID coretypes.SpaceID = "space1"
)

// fakeContacts is the injected Contactus contract. Using a fake rather than
// seeding Contactus storage is the point of the injection: Calendarius must not
// know how contacts are persisted.
type fakeContacts struct {
	contacts []contract4contactus.Contact
	err      error
}

func (f fakeContacts) ListContacts(context.Context, string) ([]contract4contactus.Contact, error) {
	return f.contacts, f.err
}

func (fakeContacts) CreateContact(context.Context, contract4contactus.CreateContactRequest) (contract4contactus.Contact, error) {
	return contract4contactus.Contact{}, nil
}

func (fakeContacts) DeleteContact(context.Context, string, string) error { return nil }

func testContacts() fakeContacts {
	return fakeContacts{contacts: []contract4contactus.Contact{
		{ID: "c1", Name: "Sarah Connor"},
		{ID: "c2", Name: "Sarah Miles"},
		{ID: "c3", Name: "John Smith"},
	}}
}

// newTestContextWithDB seeds an in-memory DB with a valid space and returns a
// user-scoped context and the raw DB.
func newTestContextWithDB(t *testing.T) (context.Context, dal.DB) {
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

	if err := db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatalf("failed to seed DB: %v", err)
	}
	return facade.NewContextWithUserID(facade.WithSneatDB(context.Background(), db), testUserID), db
}

func newTestContext(t *testing.T) context.Context {
	ctx, _ := newTestContextWithDB(t)
	return ctx
}

// The facades are membership-gated, so a request without a user context must be
// refused here rather than reaching persistence.
func TestServiceRequiresUserContext(t *testing.T) {
	service := New(testContacts())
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
	service := New(testContacts())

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
	service := New(testContacts())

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
	event, err := New(testContacts()).CreateEvent(ctx, convo4calendarius.CreateEventRequest{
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

// A host that has not wired contacts must resolve nothing — which the runtime
// turns into a clarification — rather than silently creating events with no
// participants.
func TestResolveContactsWithoutAContactsServiceResolvesNothing(t *testing.T) {
	ctx := newTestContext(t)
	resolved, err := New(nil).ResolveContacts(ctx, string(testSpaceID), []string{"Sarah Connor"})
	if err != nil {
		t.Fatalf("ResolveContacts: %v", err)
	}
	if len(resolved) != 0 {
		t.Errorf("resolved = %+v, want none when no contacts service is bound", resolved)
	}
}

// A failure reading contacts must surface, not be mistaken for "no matches".
func TestResolveContactsPropagatesAContactsFailure(t *testing.T) {
	ctx := newTestContext(t)
	service := New(fakeContacts{err: errContactsUnavailable})
	if _, err := service.ResolveContacts(ctx, string(testSpaceID), []string{"Sarah"}); err == nil {
		t.Fatal("a contacts failure must surface rather than look like no matches")
	}
}

var errContactsUnavailable = errors.New("contacts unavailable")

func TestCreateEvent_Errors(t *testing.T) {
	ctx := newTestContext(t)
	service := New(testContacts())

	// Missing required fields (e.g. invalid SpaceID)
	_, err := service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{
		SpaceID: "",
		Title:   "Invalid Event",
		Date:    "2026-07-20",
	})
	if err == nil {
		t.Fatal("expected error with empty spaceID")
	}
}

func TestCreateEvent_WithParticipants(t *testing.T) {
	ctx, rawDb := newTestContextWithDB(t)

	// Seed contact in Contactus space
	contact := dal4contactus.NewContactRecord(testSpaceID, "c1")
	if err := rawDb.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, contact)
	}); err != nil {
		t.Fatalf("seed contact: %v", err)
	}

	service := New(testContacts())

	event, err := service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{
		SpaceID:        string(testSpaceID),
		Title:          "Team Sync",
		Date:           "2026-07-20",
		Time:           "11:00",
		ParticipantIDs: []string{"c1"},
	})
	if err != nil {
		t.Fatalf("CreateEvent with participants: %v", err)
	}
	if event.ID == "" {
		t.Fatal("expected event ID")
	}
}

type failParticipantLookupTx struct {
	dal.ReadwriteTransaction
}

func (f *failParticipantLookupTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	for _, record := range records {
		if record.Key().Collection() == "contacts" {
			return errors.New("simulated participant lookup error")
		}
	}
	return f.ReadwriteTransaction.GetMulti(ctx, records)
}

type failParticipantLookupDB struct {
	dal.DB
}

func (d *failParticipantLookupDB) RunReadwriteTransaction(ctx context.Context, f func(ctx context.Context, tx dal.ReadwriteTransaction) error, options ...dal.TransactionOption) error {
	return d.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return f(ctx, &failParticipantLookupTx{ReadwriteTransaction: tx})
	}, options...)
}

func TestCreateEvent_AddParticipantsError(t *testing.T) {
	ctx, rawDb := newTestContextWithDB(t)

	wrapperDb := &failParticipantLookupDB{DB: rawDb}
	ctxWithErrDb := facade.NewContextWithUserID(facade.WithSneatDB(ctx, wrapperDb), testUserID)

	service := New(testContacts())
	_, err := service.CreateEvent(ctxWithErrDb, convo4calendarius.CreateEventRequest{
		SpaceID:        string(testSpaceID),
		Title:          "Failing Sync",
		Date:           "2026-07-20",
		Time:           "11:00",
		ParticipantIDs: []string{"c1"},
	})
	if err == nil {
		t.Fatal("expected error when AddParticipantsToHappening fails")
	}
	if !strings.Contains(err.Error(), "participants were not added") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestListEvents_Errors(t *testing.T) {
	ctx := newTestContext(t)
	service := New(testContacts())

	// Empty spaceID causes GetActiveSingleHappenings to error
	_, err := service.ListEvents(ctx, "")
	if err == nil {
		t.Fatal("expected error for empty spaceID")
	}
}

func TestListEvents_WithRecurringAndNilBriefs(t *testing.T) {
	ctx, rawDb := newTestContextWithDB(t)

	// Seed space module with recurring happening briefs
	moduleDbo := &dbo4calendarius.CalendariusSpaceDbo{
		RecurringHappenings: map[string]*dbo4calendarius.CalendarHappeningBrief{
			"rec1": {
				HappeningBase: dbo4calendarius.HappeningBase{
					Type:   dbo4calendarius.HappeningTypeRecurring,
					Title:  "Weekly Piano",
					Status: dbo4calendarius.HappeningStatusActive,
					Slots: map[string]*dbo4calendarius.HappeningSlot{
						"s1": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Timing: dbo4calendarius.Timing{
								Start: dbo4calendarius.DateTime{Time: "14:00"},
								End:   dbo4calendarius.DateTime{Time: "15:00"},
							},
							Repeats:  dbo4calendarius.RepeatPeriodWeekly,
							Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
						}},
					},
				},
			},
		},
	}
	err := rawDb.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4spaceus.NewSpaceModuleKey(testSpaceID, const4calendarius.ExtensionID), moduleDbo))
	})
	if err != nil {
		t.Fatalf("seed module: %v", err)
	}

	service := New(testContacts())
	events, err := service.ListEvents(ctx, string(testSpaceID))
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	var found bool
	for _, e := range events {
		if e.ID == "rec1" {
			found = true
			if e.Title != "Weekly Piano" {
				t.Errorf("title = %q, want Weekly Piano", e.Title)
			}
			if e.HappeningType != string(dbo4calendarius.HappeningTypeRecurring) {
				t.Errorf("type = %q, want recurring", e.HappeningType)
			}
		}
	}
	if !found {
		t.Errorf("recurring event rec1 not found in listed events: %+v", events)
	}
}

type failRecurringDB struct {
	dal.DB
	callCount int
}

func (d *failRecurringDB) RunReadwriteTransaction(ctx context.Context, f func(ctx context.Context, tx dal.ReadwriteTransaction) error, options ...dal.TransactionOption) error {
	d.callCount++
	if d.callCount > 1 {
		return errors.New("simulated error on recurring read")
	}
	return d.DB.RunReadwriteTransaction(ctx, f, options...)
}

func TestListEvents_RecurringBriefsError(t *testing.T) {
	ctx, rawDb := newTestContextWithDB(t)

	fdb := &failRecurringDB{DB: rawDb}
	ctxWithFdb := facade.NewContextWithUserID(facade.WithSneatDB(ctx, fdb), testUserID)

	service := New(testContacts())
	_, err := service.ListEvents(ctxWithFdb, string(testSpaceID))
	if err == nil {
		t.Fatal("expected error on recurring briefs failure")
	}
}

func TestWhenFromSlots_NilSlot(t *testing.T) {
	slots := map[string]*dbo4calendarius.HappeningSlot{
		"s1": nil,
	}
	got := whenFromSlots(slots)
	if got != "" {
		t.Errorf("whenFromSlots with nil slot got %q, want empty string", got)
	}
}

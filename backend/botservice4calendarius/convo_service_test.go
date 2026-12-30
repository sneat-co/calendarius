package botservice4calendarius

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

func TestServiceRequiresUserContext(t *testing.T) {
	service := New(resolverStub{})
	ctx := context.Background()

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

func TestCreateEventThenListAndDelete(t *testing.T) {
	ctx := newTestContext(t)
	service := New(resolverStub{})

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
	if event.HappeningType != dbo4calendarius.HappeningTypeSingle {
		t.Errorf("type = %q, want single", event.HappeningType)
	}
	if event.When != "2026-07-20 10:00" {
		t.Errorf("when = %q, want 2026-07-20 10:00", event.When)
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

	if err := service.DeleteEvent(ctx, string(testSpaceID), event.ID, dbo4calendarius.HappeningTypeSingle); err != nil {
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

func TestCreateEvent_Errors(t *testing.T) {
	ctx := newTestContext(t)
	service := New(resolverStub{})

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

	contact := dal4contactus.NewContactRecord(testSpaceID, "c1")
	if err := rawDb.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, contact)
	}); err != nil {
		t.Fatalf("seed contact: %v", err)
	}

	service := New(resolverStub{})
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

	service := New(resolverStub{})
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
	if !strings.Contains(err.Error(), "event created but failed to link participants") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestListEvents_Errors(t *testing.T) {
	ctx := newTestContext(t)
	service := New(resolverStub{})

	_, err := service.ListEvents(ctx, "")
	if err == nil {
		t.Fatal("expected error for empty spaceID")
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

	service := New(resolverStub{})
	_, err := service.ListEvents(ctxWithFdb, string(testSpaceID))
	if err == nil {
		t.Fatal("expected error on recurring briefs failure")
	}
}

func TestListEvents_MultipleEventsSorting(t *testing.T) {
	ctx, rawDb := newTestContextWithDB(t)

	service := New(resolverStub{})

	// Create two single events in reverse chronological order
	_, err := service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{
		SpaceID: string(testSpaceID), Title: "Later Event", Date: "2026-07-25", Time: "10:00", DurationMinutes: 30,
	})
	if err != nil {
		t.Fatalf("CreateEvent 1: %v", err)
	}

	_, err = service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{
		SpaceID: string(testSpaceID), Title: "Earlier Event", Date: "2026-07-20", Time: "10:00", DurationMinutes: 30,
	})
	if err != nil {
		t.Fatalf("CreateEvent 2: %v", err)
	}

	// Seed recurring happening brief
	moduleDbo := &dbo4calendarius.CalendariusSpaceDbo{
		RecurringHappenings: map[string]*dbo4calendarius.CalendarHappeningBrief{
			"rec1": {
				HappeningBase: dbo4calendarius.HappeningBase{
					Type:   dbo4calendarius.HappeningTypeRecurring,
					Title:  "Weekly Piano",
					Status: dbo4calendarius.HappeningStatusActive,
					Slots: map[string]*dbo4calendarius.HappeningSlot{
						"s1": {
							HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
								Timing: dbo4calendarius.Timing{
									Start: dbo4calendarius.DateTime{Date: "2020-01-01", Time: "14:00"},
									End:   dbo4calendarius.DateTime{Time: "15:00"},
								},
								Repeats:  dbo4calendarius.RepeatPeriodWeekly,
								Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
							},
						},
					},
				},
			},
		},
	}

	err = rawDb.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4spaceus.NewSpaceModuleKey(testSpaceID, const4calendarius.ExtensionID), moduleDbo))
	})
	if err != nil {
		t.Fatalf("seed module: %v", err)
	}

	events, err := service.ListEvents(ctx, string(testSpaceID))
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d: %+v", len(events), events)
	}
	// Verify sorted order
	if events[0].Title != "Earlier Event" || events[1].Title != "Later Event" {
		t.Errorf("events not sorted properly: %+v", events)
	}
}

func TestDeleteEvent_Errors(t *testing.T) {
	ctx := newTestContext(t)
	service := New(resolverStub{})

	if err := service.DeleteEvent(ctx, "", "h1", ""); err == nil {
		t.Fatal("expected error with empty spaceID")
	}
}

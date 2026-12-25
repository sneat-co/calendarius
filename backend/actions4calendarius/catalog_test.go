package actions4calendarius

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-go-core/convo/convoruntime"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

type memoryService struct {
	contacts  []convo4calendarius.Contact
	events    []convo4calendarius.Event
	err       error
	createErr error
	listErr   error
	deleteErr error
	// resolveCalls counts ResolveContacts invocations so a test can pin the read
	// cost of a turn, not just its outcome.
	resolveCalls int
	// failResolveAfter, when > 0, fails the Nth and later ResolveContacts calls.
	failResolveAfter int
}

// ResolveContacts mirrors the REAL service (convoservice4calendarius): only
// unambiguous matches come back, with no error — deciding what to do about a
// name that matched none or several is the CALLER's job.
//
// This fake used to return a ClarificationError itself, which made the catalog
// look correct while it actually returned a bare fmt.Errorf on that path. A fake
// that is kinder than the real thing hides exactly the bug it should catch.
func (s *memoryService) ResolveContacts(_ context.Context, _ string, names []string) ([]convo4calendarius.Contact, error) {
	s.resolveCalls++
	if s.err != nil {
		return nil, s.err
	}
	if s.failResolveAfter > 0 && s.resolveCalls >= s.failResolveAfter {
		return nil, errors.New("contacts backend unavailable")
	}
	resolved := make([]convo4calendarius.Contact, 0, len(names))
	for _, name := range names {
		var matches []convo4calendarius.Contact
		for _, contact := range s.contacts {
			if strings.Contains(strings.ToLower(contact.DisplayName), strings.ToLower(name)) {
				matches = append(matches, contact)
			}
		}
		if len(matches) == 1 {
			resolved = append(resolved, matches[0])
		}
	}
	return resolved, nil
}

func (s *memoryService) CreateEvent(_ context.Context, request convo4calendarius.CreateEventRequest) (convo4calendarius.Event, error) {
	if s.createErr != nil {
		return convo4calendarius.Event{}, s.createErr
	}
	event := convo4calendarius.Event{ID: fmt.Sprintf("event-%d", len(s.events)+1), Title: request.Title, HappeningType: "single", When: request.Date + " " + request.Time}
	s.events = append(s.events, event)
	return event, nil
}

func (s *memoryService) ListEvents(context.Context, string) ([]convo4calendarius.Event, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.events, nil
}

func (s *memoryService) DeleteEvent(_ context.Context, _ string, eventID, _ string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	for index, event := range s.events {
		if event.ID == eventID {
			s.events = append(s.events[:index], s.events[index+1:]...)
			return nil
		}
	}
	return fmt.Errorf("event %q not found", eventID)
}

func TestCalendarActionsUseInjectedService(t *testing.T) {
	service := &memoryService{contacts: []convo4calendarius.Contact{{ID: "sarah", DisplayName: "Sarah Connor"}}}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	spaceID := coretypes.SpaceID("space1")
	args := map[string]any{"title": "Meet Sarah", "date": "2026-07-10", "time": "15:00", "participants": []string{"Sarah"}}

	resolved, prompt, err := resolveCreateEvent(service, ctx, spaceID, args)
	if err != nil {
		t.Fatal(err)
	}
	if prompt == "" || resolved["participantIDs"].([]string)[0] != "sarah" {
		t.Fatalf("resolution = %#v, %q", resolved, prompt)
	}
	created, err := executeCreateEvent(service, ctx, spaceID, resolved)
	if err != nil || created.Data.(map[string]any)["happeningID"] != "event-1" {
		t.Fatalf("create = %#v, %v", created, err)
	}
	listed, err := executeListEvents(service, ctx, spaceID, nil)
	if err != nil || listed.Summary == "" {
		t.Fatalf("list = %#v, %v", listed, err)
	}
	deleteArgs, prompt, err := resolveDeleteEvent(service, ctx, spaceID, map[string]any{"title": "Sarah"})
	if err != nil || prompt == "" {
		t.Fatalf("delete resolution = %#v, %q, %v", deleteArgs, prompt, err)
	}
	if _, err = executeDeleteEvent(service, ctx, spaceID, deleteArgs); err != nil {
		t.Fatal(err)
	}
}

func TestCalendarCatalogFailsClosedWithoutService(t *testing.T) {
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	if _, err := executeListEvents(unconfiguredService{}, ctx, "space1", nil); err != errServiceNotConfigured {
		t.Fatalf("unconfigured service error = %v", err)
	}
}

// A name matching NO contact must ask who was meant, naming the name so the
// user can act on it — not surface an internal error. This path was live and
// untested: every unresolved participant produced "calendarius contact resolver
// returned 0 contacts for 1 participants".
func TestCreateEventAsksWhenAParticipantIsUnknown(t *testing.T) {
	service := &memoryService{contacts: []convo4calendarius.Contact{{ID: "sarah", DisplayName: "Sarah Connor"}}}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Lunch", "date": "2026-07-10", "time": "12:00", "participants": []string{"Bob"}}

	_, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	var clarification convoruntime.ClarificationError
	if !errors.As(err, &clarification) {
		t.Fatalf("err = %v (%T), want a ClarificationError so the runtime asks rather than showing a failure", err, err)
	}
	if !strings.Contains(clarification.Question, "Bob") {
		t.Errorf("question = %q, must name the participant it could not resolve", clarification.Question)
	}
}

// An AMBIGUOUS name must ask too, rather than silently picking one — inviting
// the wrong person to a meeting is not noticed until the meeting.
func TestCreateEventAsksWhenAParticipantIsAmbiguous(t *testing.T) {
	service := &memoryService{contacts: []convo4calendarius.Contact{
		{ID: "c1", DisplayName: "Sarah Connor"},
		{ID: "c2", DisplayName: "Sarah Miles"},
	}}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Sync", "date": "2026-07-10", "time": "12:00", "participants": []string{"Sarah"}}

	_, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	var clarification convoruntime.ClarificationError
	if !errors.As(err, &clarification) {
		t.Fatalf("err = %v (%T), want a ClarificationError rather than a guess", err, err)
	}
	if !strings.Contains(clarification.Question, "Sarah") {
		t.Errorf("question = %q, must name the ambiguous participant", clarification.Question)
	}
}

// Several unresolved names are reported TOGETHER, so the user fixes them in one
// reply instead of being asked again after each correction.
func TestCreateEventReportsEveryUnresolvedParticipant(t *testing.T) {
	service := &memoryService{contacts: []convo4calendarius.Contact{{ID: "sarah", DisplayName: "Sarah Connor"}}}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Standup", "date": "2026-07-10", "time": "09:00",
		"participants": []string{"Bob", "Sarah Connor", "Alice"}}

	_, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	var clarification convoruntime.ClarificationError
	if !errors.As(err, &clarification) {
		t.Fatalf("err = %v (%T), want a ClarificationError", err, err)
	}
	for _, name := range []string{"Bob", "Alice"} {
		if !strings.Contains(clarification.Question, name) {
			t.Errorf("question = %q, must name unresolved participant %q", clarification.Question, name)
		}
	}
	if strings.Contains(clarification.Question, "Sarah Connor") {
		t.Errorf("question = %q, must not ask about the participant that DID resolve", clarification.Question)
	}
}

// A genuine failure reading contacts must still surface as an error — asking
// "who did you mean?" would misreport an outage as a naming problem.
func TestCreateEventPropagatesAContactsFailure(t *testing.T) {
	service := &memoryService{err: errors.New("contacts backend unavailable")}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Lunch", "date": "2026-07-10", "time": "12:00", "participants": []string{"Bob"}}

	_, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	var clarification convoruntime.ClarificationError
	if err == nil || errors.As(err, &clarification) {
		t.Fatalf("err = %v, want a real error rather than a clarification", err)
	}
}

// The happy path must cost exactly ONE ResolveContacts call however many people
// are named: the service lists the space's contacts once per call and matches
// in memory, so resolving name-by-name would multiply reads on every turn.
func TestCreateEventResolvesAllParticipantsInOneCall(t *testing.T) {
	service := &memoryService{contacts: []convo4calendarius.Contact{
		{ID: "c1", DisplayName: "Sarah Connor"},
		{ID: "c2", DisplayName: "Bob Marley"},
		{ID: "c3", DisplayName: "Alice Cooper"},
	}}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Standup", "date": "2026-07-10", "time": "09:00",
		"participants": []string{"Sarah Connor", "Bob Marley", "Alice Cooper"}}

	resolved, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	if err != nil {
		t.Fatalf("resolveCreateEvent: %v", err)
	}
	if got := len(resolved["participantIDs"].([]string)); got != 3 {
		t.Fatalf("resolved %d participants, want 3", got)
	}
	if service.resolveCalls != 1 {
		t.Errorf("ResolveContacts called %d times for 3 participants, want exactly 1 — "+
			"per-name resolution multiplies contact reads on every turn", service.resolveCalls)
	}
}

// An unusually long participant list must not turn into one read per name, even
// on the failure path where names are attributed individually.
func TestCreateEventDoesNotAttributeAnAbsurdParticipantList(t *testing.T) {
	participants := make([]string, maxAttributedParticipants+1)
	for i := range participants {
		participants[i] = fmt.Sprintf("Nobody%d", i)
	}
	service := &memoryService{contacts: []convo4calendarius.Contact{{ID: "c1", DisplayName: "Sarah Connor"}}}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Party", "date": "2026-07-10", "time": "18:00", "participants": participants}

	_, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	var clarification convoruntime.ClarificationError
	if !errors.As(err, &clarification) {
		t.Fatalf("err = %v (%T), want a ClarificationError", err, err)
	}
	if service.resolveCalls != 1 {
		t.Errorf("ResolveContacts called %d times for %d participants, want 1 — "+
			"attribution must stay bounded", service.resolveCalls, len(participants))
	}
	if clarification.Question == "" {
		t.Error("an unattributable list must still ask a question rather than name nobody silently")
	}
}

// A read failure DURING attribution must not leak partially-resolved state into
// args, and must still ask rather than surface a half-finished result.
func TestCreateEventSurvivesAFailureDuringAttribution(t *testing.T) {
	service := &memoryService{
		contacts: []convo4calendarius.Contact{{ID: "c1", DisplayName: "Sarah Connor"}},
		// Call 1 is the batched resolve (succeeds, Bob unresolved), call 2 attributes
		// "Sarah Connor" (succeeds), call 3 attributes "Bob" and fails — so the
		// failure genuinely lands mid-loop, after attribution already succeeded once.
		failResolveAfter: 3,
	}
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	args := map[string]any{"title": "Sync", "date": "2026-07-10", "time": "10:00",
		"participants": []string{"Sarah Connor", "Bob"}}

	_, _, err := resolveCreateEvent(service, ctx, coretypes.SpaceID("space1"), args)
	var clarification convoruntime.ClarificationError
	if !errors.As(err, &clarification) {
		t.Fatalf("err = %v (%T), want a ClarificationError", err, err)
	}
	if _, present := args["participantIDs"]; present {
		t.Error("args must carry no participantIDs when resolution did not complete")
	}
}

func TestUnresolvedParticipantsQuestionReadsNaturally(t *testing.T) {
	for _, tt := range []struct {
		names []string
		want  string
	}{
		{nil, "Who should be at this event?"},
		{[]string{"Bob"}, `Who is "Bob"?`},
		{[]string{"Bob", "Alice"}, `Who are "Bob" and "Alice"?`},
		{[]string{"Bob", "Alice", "Carl"}, `Who are "Bob", "Alice" and "Carl"?`},
	} {
		if got := unresolvedParticipantsQuestion(tt.names); !strings.HasPrefix(got, tt.want) {
			t.Errorf("unresolvedParticipantsQuestion(%v) = %q, want it to start %q", tt.names, got, tt.want)
		}
	}
}

func TestCatalog_AllBoundActionsAndEdgeCases(t *testing.T) {
	ctx := convoruntime.NewContextWithUserID(context.Background(), "user1")
	spaceID := coretypes.SpaceID("space1")

	// 1. Unconfigured service error branches
	unconfiguredCat := Catalog()
	if _, _, err := unconfiguredCat.Actions[0].Resolve(ctx, spaceID, map[string]any{"participants": []string{"Sarah"}}); !errors.Is(err, errServiceNotConfigured) {
		t.Fatalf("expected errServiceNotConfigured, got %v", err)
	}
	if _, err := unconfiguredCat.Actions[0].Execute(ctx, spaceID, map[string]any{}); !errors.Is(err, errServiceNotConfigured) {
		t.Fatalf("expected errServiceNotConfigured, got %v", err)
	}
	if _, err := unconfiguredCat.Actions[1].Execute(ctx, spaceID, map[string]any{}); !errors.Is(err, errServiceNotConfigured) {
		t.Fatalf("expected errServiceNotConfigured, got %v", err)
	}
	if _, err := unconfiguredCat.Actions[2].Execute(ctx, spaceID, map[string]any{"happeningID": "event-1"}); !errors.Is(err, errServiceNotConfigured) {
		t.Fatalf("expected errServiceNotConfigured, got %v", err)
	}

	// 2. Bound action execution through Catalog(service)
	service := &memoryService{
		contacts: []convo4calendarius.Contact{{ID: "c1", DisplayName: "Alice"}},
		events:   []convo4calendarius.Event{{ID: "event-1", Title: "Standup", When: "2026-07-10 09:00"}},
	}
	cat := Catalog(service)

	// create_event without timeOfDay (defaults to 09:00) and no participants
	args, prompt, err := cat.Actions[0].Resolve(ctx, spaceID, map[string]any{
		"title": "Breakfast",
		"date":  "2026-07-10",
	})
	if err != nil || args["time"] != "09:00" || !strings.Contains(prompt, "Breakfast") {
		t.Fatalf("resolve create_event default time = %v, prompt = %q, args = %#v", err, prompt, args)
	}

	// execute create_event without timeOfDay (defaults to 09:00), re-resolving participants
	res, err := cat.Actions[0].Execute(ctx, spaceID, map[string]any{
		"title":        "Standup with Alice",
		"date":         "2026-07-10",
		"participants": []string{"Alice"},
	})
	if err != nil || !strings.Contains(res.Summary, "Scheduled") {
		t.Fatalf("execute create_event = %v, res = %#v", err, res)
	}

	// execute create_event re-resolving participants error
	_, err = cat.Actions[0].Execute(ctx, spaceID, map[string]any{
		"title":        "Meeting with Unknown",
		"date":         "2026-07-10",
		"participants": []string{"UnknownPerson"},
	})
	if err == nil {
		t.Fatal("expected resolveParticipants error on execute create_event")
	}

	// execute create_event with service error
	service.createErr = errors.New("cannot create event")
	_, err = cat.Actions[0].Execute(ctx, spaceID, map[string]any{
		"title": "Failed Event",
		"date":  "2026-07-10",
		"time":  "10:00",
	})
	if !errors.Is(err, service.createErr) {
		t.Fatalf("expected createErr, got %v", err)
	}
	service.createErr = nil

	// list_events with empty calendar
	emptyService := &memoryService{}
	emptyCat := Catalog(emptyService)
	res, err = emptyCat.Actions[1].Execute(ctx, spaceID, nil)
	if err != nil || res.Summary != "Your calendar is empty." {
		t.Fatalf("list_events empty = %v, summary = %q", err, res.Summary)
	}

	// delete_event resolve with happeningID already set
	args, prompt, err = cat.Actions[2].Resolve(ctx, spaceID, map[string]any{"happeningID": "event-1"})
	if err != nil || prompt != "Delete this event?" || args["happeningID"] != "event-1" {
		t.Fatalf("delete_event with happeningID = %v, prompt = %q, args = %v", err, prompt, args)
	}

	// delete_event resolve with empty title
	_, _, err = cat.Actions[2].Resolve(ctx, spaceID, map[string]any{})
	var clar convoruntime.ClarificationError
	if !errors.As(err, &clar) || clar.Question != "Which event should I delete?" {
		t.Fatalf("delete_event empty title = %v", err)
	}

	// delete_event resolve with ListEvents service error
	service.listErr = errors.New("list failed")
	_, _, err = cat.Actions[2].Resolve(ctx, spaceID, map[string]any{"title": "Standup"})
	if !errors.Is(err, service.listErr) {
		t.Fatalf("expected listErr, got %v", err)
	}
	service.listErr = nil

	// delete_event resolve with 0 matches
	_, _, err = cat.Actions[2].Resolve(ctx, spaceID, map[string]any{"title": "NonExistent"})
	if !errors.As(err, &clar) || !strings.Contains(clar.Question, "could not find") {
		t.Fatalf("delete_event 0 matches = %v", err)
	}

	// delete_event resolve with multiple matches
	service.events = append(service.events, convo4calendarius.Event{ID: "event-2", Title: "Standup 2"})
	_, _, err = cat.Actions[2].Resolve(ctx, spaceID, map[string]any{"title": "Standup"})
	if !errors.As(err, &clar) || !strings.Contains(clar.Question, "Multiple events match") {
		t.Fatalf("delete_event multiple matches = %v", err)
	}

	// delete_event execute without happeningID
	_, err = cat.Actions[2].Execute(ctx, spaceID, map[string]any{})
	if !errors.As(err, &clar) || clar.Question != "Which event should I delete?" {
		t.Fatalf("delete_event execute empty ID = %v", err)
	}

	// delete_event execute with service error
	service.deleteErr = errors.New("delete failed")
	_, err = cat.Actions[2].Execute(ctx, spaceID, map[string]any{"happeningID": "event-1"})
	if !errors.Is(err, service.deleteErr) {
		t.Fatalf("expected deleteErr, got %v", err)
	}
	service.deleteErr = nil

	// delete_event execute without title (defaults to happeningID)
	res, err = cat.Actions[2].Execute(ctx, spaceID, map[string]any{"happeningID": "event-1"})
	if err != nil || !strings.Contains(res.Summary, "Deleted event \"event-1\"") {
		t.Fatalf("delete_event execute without title = %v, summary = %q", err, res.Summary)
	}

	// joinWithAnd with 0 values
	if got := joinWithAnd(nil); got != "" {
		t.Fatalf("joinWithAnd(nil) = %q, want empty", got)
	}
}

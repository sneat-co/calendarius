// Package actions4calendarius contributes the calendarius (calendar)
// conversational action catalog. Handlers call an injected application port.
package actions4calendarius

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/convo4calendarius"
	"github.com/sneat-co/sneat-go-core/convo/convomodel"
	"github.com/sneat-co/sneat-go-core/convo/convoruntime"
	"github.com/sneat-co/sneat-go-core/convospec"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// CatalogID identifies this catalog.
const CatalogID = "calendarius"

// Catalog returns the Calendarius conversational capabilities. A service must
// be supplied by the host; an omitted service fails closed rather than giving
// bot handlers an implicit route to persistence.
func Catalog(services ...convo4calendarius.Service) convoruntime.Catalog {
	service := convo4calendarius.Service(unconfiguredService{})
	if len(services) > 0 && services[0] != nil {
		service = services[0]
	}
	catalog := convoruntime.Catalog{
		ID:    CatalogID,
		Title: "Calendar (one-time and recurring events/happenings)",
		PromptHints: []string{
			`"meet Sarah tomorrow at 3pm" means calendar.create_event with title "Meet Sarah", participants ["Sarah"], the resolved date and time "15:00".`,
			`Always pass people mentioned as attendees in "participants" so they get linked as contacts.`,
			`Dates are ISO YYYY-MM-DD; times are 24h HH:MM.`,
		},
		Actions: []convoruntime.BoundAction{
			{Def: createEventDef,
				Resolve: func(ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (map[string]any, string, error) {
					return resolveCreateEvent(service, ctx, spaceID, args)
				},
				Execute: func(ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (convomodel.ActionResult, error) {
					return executeCreateEvent(service, ctx, spaceID, args)
				},
			},
			{Def: listEventsDef, Execute: func(ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (convomodel.ActionResult, error) {
				return executeListEvents(service, ctx, spaceID, args)
			}},
			{Def: deleteEventDef,
				Resolve: func(ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (map[string]any, string, error) {
					return resolveDeleteEvent(service, ctx, spaceID, args)
				},
				Execute: func(ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (convomodel.ActionResult, error) {
					return executeDeleteEvent(service, ctx, spaceID, args)
				},
			},
		},
	}
	return catalog.MustWithRules(Rules, RuleFuncs)
}

var errServiceNotConfigured = errors.New("calendarius conversational service is not configured")

type unconfiguredService struct{}

func (unconfiguredService) ResolveContacts(context.Context, string, []string) ([]convo4calendarius.Contact, error) {
	return nil, errServiceNotConfigured
}

func (unconfiguredService) CreateEvent(context.Context, convo4calendarius.CreateEventRequest) (convo4calendarius.Event, error) {
	return convo4calendarius.Event{}, errServiceNotConfigured
}

func (unconfiguredService) ListEvents(context.Context, string) ([]convo4calendarius.Event, error) {
	return nil, errServiceNotConfigured
}

func (unconfiguredService) DeleteEvent(context.Context, string, string, string) error {
	return errServiceNotConfigured
}

var createEventDef = convospec.ActionDef{
	ID:        "calendar.create_event",
	Extension: CatalogID,
	Summary:   "Create a one-time calendar event",
	Description: "Creates a one-time event. The event is shown to the user as a draft " +
		"card to review (and tweak, e.g. duration) before it is created.",
	// Preview-first UX: the event is staged so transports can render a draft
	// card with Create/Cancel and tweak buttons before anything is written.
	Confirm: true,
	Args: []convospec.ArgDef{
		{Name: "title", Type: convospec.ArgTypeString, Required: true, Description: "Event title"},
		{Name: "date", Type: convospec.ArgTypeString, Required: true, Description: "Event date, ISO YYYY-MM-DD"},
		{Name: "time", Type: convospec.ArgTypeString, Description: "Start time, 24h HH:MM"},
		{Name: "durationMinutes", Type: convospec.ArgTypeInt, Description: "Duration in minutes, default 60"},
		{Name: "participants", Type: convospec.ArgTypeStringSlice,
			Description: `Names of people attending, e.g. ["Sarah"] for "meet Sarah" — they will be linked as contacts`},
		// Filled in by resolution (participant names matched to contact IDs):
		{Name: "participantIDs", Type: convospec.ArgTypeStringSlice, Description: "Resolved contact IDs of the participants"},
		{Name: "participantNames", Type: convospec.ArgTypeStringSlice, Description: "Resolved display names of the participants"},
	},
	Examples: []convospec.Example{
		{UserText: "meet Sarah tomorrow at 3pm", Args: map[string]any{"title": "Meet Sarah", "date": "<tomorrow>", "time": "15:00", "participants": []string{"Sarah"}}},
	},
	Result: "created happening ID and title, with participant contacts linked",
}

var listEventsDef = convospec.ActionDef{
	ID:          "calendar.list_events",
	Extension:   CatalogID,
	Summary:     "List calendar events",
	Description: "Lists active one-time events and recurring happenings of the space.",
	Examples: []convospec.Example{
		{UserText: "what's on my calendar?", Args: map[string]any{}},
	},
	Result: "event titles with dates/times",
}

var deleteEventDef = convospec.ActionDef{
	ID:        "calendar.delete_event",
	Extension: CatalogID,
	Summary:   "Delete a calendar event",
	Confirm:   true,
	Args: []convospec.ArgDef{
		{Name: "title", Type: convospec.ArgTypeString, Description: "Event title to delete (will be resolved to an ID)"},
		{Name: "happeningID", Type: convospec.ArgTypeString, Description: "Exact happening ID, if known"},
		{Name: "happeningType", Type: convospec.ArgTypeString, Enum: []string{"single", "recurring"}, Description: "Type of the happening"},
	},
	Examples: []convospec.Example{
		{UserText: "cancel meeting Meet Sarah", Args: map[string]any{"title": "Meet Sarah"}},
	},
	Result: "confirmation of deletion",
}

// resolveCreateEvent normalizes defaults and describes the draft event for
// the confirmation card shown before creation.
func resolveCreateEvent(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (map[string]any, string, error) {
	title, _ := args["title"].(string)
	date, _ := args["date"].(string)
	timeOfDay, _ := args["time"].(string)
	if timeOfDay == "" {
		timeOfDay = "09:00"
		args["time"] = timeOfDay
	}
	if _, ok := args["durationMinutes"].(int); !ok {
		args["durationMinutes"] = 60
	}
	if err := resolveParticipants(service, ctx, spaceID, args); err != nil {
		return nil, "", err
	}
	describe := fmt.Sprintf("Create event %q on %s at %s (%d min)", title, date, timeOfDay, args["durationMinutes"])
	if names, _ := args["participantNames"].([]string); len(names) > 0 {
		describe += " with " + strings.Join(names, ", ")
	}
	return args, describe + "?", nil
}

// resolveParticipants matches participant names to space contacts BEFORE the
// draft is confirmed, so the confirmation card names real people. Zero or
// multiple matches become a clarification: the user picks from the list (by
// using the full name) or creates a new contact first — we never guess.
func resolveParticipants(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) error {
	participants, _ := args["participants"].([]string)
	if len(participants) == 0 {
		return nil
	}
	// One batched call resolves the whole turn: the service lists the space's
	// contacts once and matches every name against that list in memory, so the
	// common case costs exactly one read regardless of how many people are named.
	contacts, err := service.ResolveContacts(ctx, string(spaceID), participants)
	if err != nil {
		return err
	}
	if len(contacts) != len(participants) {
		// Something did not resolve, and the batched result says how many but not
		// WHICH — "2 of 3 participants" is not something a user can act on. Only
		// now, on a turn that is already going to ask a question, re-resolve name
		// by name to attribute the failures.
		return convoruntime.ClarificationError{
			Question: unresolvedParticipantsQuestion(attributeUnresolved(service, ctx, spaceID, participants)),
		}
	}
	ids := make([]string, 0, len(contacts))
	names := make([]string, 0, len(contacts))
	for _, contact := range contacts {
		ids = append(ids, contact.ID)
		names = append(names, contact.DisplayName)
	}
	args["participantIDs"] = ids
	args["participantNames"] = names
	return nil
}

// maxAttributedParticipants bounds the per-name re-resolution above. The names
// come from a model's reading of one sentence, so a list longer than this is
// malformed rather than genuine; without the bound a bad extraction would turn
// into that many reads.
const maxAttributedParticipants = 12

// attributeUnresolved reports which names did not resolve to exactly one
// contact. It returns nil when it cannot attribute (too many names, or a read
// failed part-way) — the caller then asks without naming anyone, which is
// vaguer but still a question rather than an error.
func attributeUnresolved(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, participants []string) []string {
	if len(participants) > maxAttributedParticipants {
		return nil
	}
	var unresolved []string
	for _, participant := range participants {
		contacts, err := service.ResolveContacts(ctx, string(spaceID), []string{participant})
		if err != nil {
			return nil
		}
		if len(contacts) != 1 {
			unresolved = append(unresolved, participant)
		}
	}
	return unresolved
}

func executeCreateEvent(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (result convomodel.ActionResult, err error) {
	title, _ := args["title"].(string)
	date, _ := args["date"].(string)
	timeOfDay, _ := args["time"].(string)
	duration := 60
	if v, ok := args["durationMinutes"].(int); ok && v > 0 {
		duration = v
	}
	if timeOfDay == "" {
		timeOfDay = "09:00"
	}
	// Re-resolve participant names when an action is replayed without its draft.
	participantIDs, _ := args["participantIDs"].([]string)
	participantNames, _ := args["participantNames"].([]string)
	if len(participantIDs) == 0 {
		if err = resolveParticipants(service, ctx, spaceID, args); err != nil {
			return result, err
		}
		participantIDs, _ = args["participantIDs"].([]string)
		participantNames, _ = args["participantNames"].([]string)
	}
	response, err := service.CreateEvent(ctx, convo4calendarius.CreateEventRequest{SpaceID: string(spaceID), Title: title, Date: date, Time: timeOfDay, DurationMinutes: duration, ParticipantIDs: participantIDs})
	if err != nil {
		return result, err
	}
	summary := fmt.Sprintf("Scheduled %q on %s at %s", title, date, timeOfDay)
	if len(participantIDs) > 0 {
		summary += " with " + strings.Join(participantNames, ", ")
	}
	result.Summary = summary + "."
	result.Data = map[string]any{"happeningID": response.ID, "participantIDs": participantIDs}
	return result, nil
}

func executeListEvents(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, _ map[string]any) (result convomodel.ActionResult, err error) {
	events, err := service.ListEvents(ctx, string(spaceID))
	if err != nil {
		return result, err
	}
	if len(events) == 0 {
		result.Summary = "Your calendar is empty."
		return result, nil
	}
	var b strings.Builder
	b.WriteString("Your calendar:")
	for _, event := range events {
		fmt.Fprintf(&b, "\n• %s", event.Title)
		if event.When != "" {
			fmt.Fprintf(&b, " — %s", event.When)
		}
	}
	result.Summary = b.String()
	result.Data = events
	return result, nil
}

func resolveDeleteEvent(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (map[string]any, string, error) {
	if happeningID, _ := args["happeningID"].(string); happeningID != "" {
		return args, "Delete this event?", nil
	}
	title, _ := args["title"].(string)
	if title == "" {
		return nil, "", convoruntime.ClarificationError{Question: "Which event should I delete?"}
	}
	events, err := service.ListEvents(ctx, string(spaceID))
	if err != nil {
		return nil, "", err
	}
	var matches []convo4calendarius.Event
	needle := strings.ToLower(title)
	for _, event := range events {
		if strings.Contains(strings.ToLower(event.Title), needle) {
			matches = append(matches, event)
		}
	}
	switch len(matches) {
	case 0:
		return nil, "", convoruntime.ClarificationError{Question: fmt.Sprintf("I could not find an event matching %q.", title)}
	case 1:
		resolved := map[string]any{
			"happeningID":   matches[0].ID,
			"happeningType": matches[0].HappeningType,
			"title":         matches[0].Title,
		}
		return resolved, fmt.Sprintf("Delete event %q?", matches[0].Title), nil
	default:
		titles := make([]string, 0, len(matches))
		for _, m := range matches {
			titles = append(titles, m.Title)
		}
		return nil, "", convoruntime.ClarificationError{
			Question: fmt.Sprintf("Multiple events match %q: %s. Which one?", title, strings.Join(titles, ", ")),
		}
	}
}

func executeDeleteEvent(service convo4calendarius.Service, ctx convoruntime.ContextWithUser, spaceID coretypes.SpaceID, args map[string]any) (result convomodel.ActionResult, err error) {
	happeningID, _ := args["happeningID"].(string)
	if happeningID == "" {
		return result, convoruntime.ClarificationError{Question: "Which event should I delete?"}
	}
	happeningType, _ := args["happeningType"].(string)
	if err = service.DeleteEvent(ctx, string(spaceID), happeningID, happeningType); err != nil {
		return result, err
	}
	title, _ := args["title"].(string)
	if title == "" {
		title = happeningID
	}
	result.Summary = fmt.Sprintf("Deleted event %q.", title)
	return result, nil
}

// unresolvedParticipantsQuestion asks who was meant, naming the participants
// that matched no contact or matched several. Both cases get the same question
// because the remedy is the same: use the full name, or add the contact first.
func unresolvedParticipantsQuestion(unresolved []string) string {
	if len(unresolved) == 0 {
		return "Who should be at this event? I could not match every name to exactly " +
			"one contact — use full names, or add them as contacts first."
	}
	if len(unresolved) == 1 {
		return fmt.Sprintf("Who is %q? I could not find exactly one contact with that name — "+
			"use their full name, or add them as a contact first.", unresolved[0])
	}
	return fmt.Sprintf("Who are %s? I could not find exactly one contact for each — "+
		"use their full names, or add them as contacts first.", joinWithAnd(quoteAll(unresolved)))
}

// joinWithAnd renders a list the way a person would write it, so three
// unresolved names read as `"Bob", "Alice" and "Carl"` rather than repeating
// "and" between each.
func joinWithAnd(values []string) string {
	switch len(values) {
	case 0:
		return ""
	case 1:
		return values[0]
	}
	return strings.Join(values[:len(values)-1], ", ") + " and " + values[len(values)-1]
}

func quoteAll(values []string) []string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, fmt.Sprintf("%q", value))
	}
	return quoted
}

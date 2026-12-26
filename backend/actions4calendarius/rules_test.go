package actions4calendarius

// Pure tests of the deterministic interpretation grammar (rules.go): a
// phrasing must resolve to the right typed action call with no runtime, no
// database and no service. Calendarius's rules used to be exercised only
// indirectly through sneat-go-core/convo/convollm/llmmock's shared grammar; now
// that this package owns them, they need their own direct coverage.

import (
	"testing"
	"time"

	"github.com/sneat-co/sneat-go-core/convospec"
)

var rulesTestNow = time.Date(2026, time.July, 25, 12, 0, 0, 0, time.UTC)

// matchDeclarativeRule mirrors the mock engine's declarative pass: it tries
// each Rule against the already-normalized text and returns the first match.
func matchDeclarativeRule(t *testing.T, text string) (string, map[string]any) {
	t.Helper()
	defs := map[string]convospec.ActionDef{listEventsDef.ID: listEventsDef, deleteEventDef.ID: deleteEventDef}
	normalized := convospec.NormalizeText(text)
	for _, rule := range Rules {
		def, ok := defs[rule.ActionID]
		if !ok {
			t.Fatalf("rule names undeclared action %s", rule.ActionID)
		}
		if args, matched := rule.Match(normalized, def); matched {
			return rule.ActionID, args
		}
	}
	return "", nil
}

func TestDeclarativeRulesMatchListAndDelete(t *testing.T) {
	for _, tt := range []struct {
		text       string
		wantAction string
		wantArgs   map[string]any
	}{
		{"what's on my calendar?", listEventsDef.ID, map[string]any{}},
		{"show my events", listEventsDef.ID, map[string]any{}},
		{"list my schedule", listEventsDef.ID, map[string]any{}},
		{"delete event team sync", deleteEventDef.ID, map[string]any{"title": "team sync"}},
		{"cancel meeting team sync", deleteEventDef.ID, map[string]any{"title": "team sync"}},
		{"cancel appointment dentist", deleteEventDef.ID, map[string]any{"title": "dentist"}},
	} {
		t.Run(tt.text, func(t *testing.T) {
			actionID, args := matchDeclarativeRule(t, tt.text)
			if actionID != tt.wantAction {
				t.Fatalf("%q -> %s, want %s", tt.text, actionID, tt.wantAction)
			}
			for k, want := range tt.wantArgs {
				if got := args[k]; got != want {
					t.Errorf("%q arg %s = %#v, want %#v", tt.text, k, got, want)
				}
			}
		})
	}
}

func TestDeclarativeRulesDoNotClaimUnrelatedText(t *testing.T) {
	for _, text := range []string{"meet sarah tomorrow at 3pm", "hello there"} {
		if actionID, _ := matchDeclarativeRule(t, text); actionID != "" {
			t.Errorf("%q unexpectedly matched a declarative rule (%s)", text, actionID)
		}
	}
}

// The headline case ruleCreateEvent exists for: relative-date arithmetic
// against a clock, which a declarative Rule cannot express at all.
func TestRuleCreateEventResolvesRelativeDateAndTime(t *testing.T) {
	calls, matched := ruleCreateEvent(convospec.NormalizeText("meet sarah tomorrow at 3pm"), rulesTestNow)
	if !matched || len(calls) != 1 {
		t.Fatalf(`"meet sarah tomorrow at 3pm" matched=%v calls=%#v`, matched, calls)
	}
	call := calls[0]
	if call.ActionID != "calendar.create_event" {
		t.Fatalf("actionID = %s, want calendar.create_event", call.ActionID)
	}
	if call.Args["title"] != "Meet Sarah" {
		t.Errorf("title = %#v, want %q", call.Args["title"], "Meet Sarah")
	}
	participants, _ := call.Args["participants"].([]string)
	if len(participants) != 1 || participants[0] != "Sarah" {
		t.Errorf("participants = %#v, want [Sarah]", call.Args["participants"])
	}
	if call.Args["date"] != "2026-07-26" {
		t.Errorf("date = %#v, want 2026-07-26", call.Args["date"])
	}
	if call.Args["time"] != "15:00" {
		t.Errorf("time = %#v, want 15:00", call.Args["time"])
	}
}

func TestRuleCreateEventAcceptsMeetingWithAndAppointmentWithPhrasings(t *testing.T) {
	for _, text := range []string{
		"meeting with john tomorrow at 9am",
		"appointment with john tomorrow at 9am",
	} {
		calls, matched := ruleCreateEvent(convospec.NormalizeText(text), rulesTestNow)
		if !matched || calls[0].Args["title"] != "Meet John" {
			t.Fatalf("%q matched=%v calls=%#v", text, matched, calls)
		}
	}
}

// reMeet's alternation is `meet|meeting with|meet with|appointment with`, and
// Go's RE2 alternation takes the FIRST branch that lets the overall match
// succeed, not the longest. For "meet with john ...", the bare "meet"
// alternative already matches (it is immediately followed by the pattern's
// required space), so "meet with" never gets a chance and "with john" is
// captured as the name instead of "john". This pins that actual, if
// surprising, shipped behaviour rather than the behaviour a reader might
// assume from the alternative's presence in the pattern.
// "meet with X" must title the event after X, not after "with X". Go's regexp is
// leftmost-first, so a bare "meet" listed ahead of "meet with" used to win the
// match and capture "with john" — producing "Meet With John". Longest
// alternative first fixes it; this pins every phrasing so the ordering cannot
// silently regress.
func TestRuleCreateEventMeetPhrasings(t *testing.T) {
	for _, tt := range []struct{ text, wantTitle string }{
		{"meet john tomorrow at 9am", "Meet John"},
		{"meet with john tomorrow at 9am", "Meet John"},
		{"meeting with john tomorrow at 9am", "Meet John"},
		{"appointment with john tomorrow at 9am", "Meet John"},
	} {
		calls, matched := ruleCreateEvent(convospec.NormalizeText(tt.text), rulesTestNow)
		if !matched || len(calls) != 1 {
			t.Fatalf("%q matched=%v calls=%#v", tt.text, matched, calls)
		}
		if got := calls[0].Args["title"]; got != tt.wantTitle {
			t.Errorf("%q -> title %#v, want %q", tt.text, got, tt.wantTitle)
		}
	}
}

// A conditional "clarify" target the pattern's own capture cannot express:
// "meet" with a date but no name left over.
func TestRuleCreateEventClarifiesMissingParticipant(t *testing.T) {
	calls, matched := ruleCreateEvent(convospec.NormalizeText("meet tomorrow at 3pm"), rulesTestNow)
	if !matched || len(calls) != 1 {
		t.Fatalf(`"meet tomorrow at 3pm" matched=%v calls=%#v`, matched, calls)
	}
	if calls[0].ActionID != "clarify" || calls[0].Args["question"] != "Who is the meeting with?" {
		t.Errorf("calls = %#v, want a clarify asking who", calls)
	}
}

// The other conditional "clarify" target: a name but no date.
func TestRuleCreateEventClarifiesMissingDate(t *testing.T) {
	calls, matched := ruleCreateEvent(convospec.NormalizeText("meet sarah"), rulesTestNow)
	if !matched || len(calls) != 1 {
		t.Fatalf(`"meet sarah" matched=%v calls=%#v`, matched, calls)
	}
	if calls[0].ActionID != "clarify" || calls[0].Args["question"] != "When should I schedule the meeting with Sarah?" {
		t.Errorf("calls = %#v, want a clarify asking when", calls)
	}
}

func TestRuleCreateEventDoesNotMatchUnrelatedText(t *testing.T) {
	for _, text := range []string{"what's on my calendar?", "delete event team sync", "hello there", ""} {
		if _, matched := ruleCreateEvent(convospec.NormalizeText(text), rulesTestNow); matched {
			t.Errorf("%q must not match ruleCreateEvent", text)
		}
	}
}

func TestTitleCapitalizesEachWord(t *testing.T) {
	if got := title("john smith"); got != "John Smith" {
		t.Errorf("title() = %q, want %q", got, "John Smith")
	}
}

// "meet John and Sarah" names TWO people. Captured whole it became one
// participant called "John And Sarah", which resolves to nobody — so the turn
// asked "who is John And Sarah?", a question with no possible answer.
func TestRuleSplitsMultipleParticipants(t *testing.T) {
	now := time.Date(2026, 7, 20, 9, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		text      string
		want      []string
		wantTitle string
	}{
		{"meet john and sarah tomorrow at 10am", []string{"John", "Sarah"}, "Meet John and Sarah"},
		{"meet john, sarah and bob tomorrow at 10am", []string{"John", "Sarah", "Bob"}, "Meet John, Sarah and Bob"},
		{"meet john & sarah tomorrow at 10am", []string{"John", "Sarah"}, "Meet John and Sarah"},
		{"meet sarah connor tomorrow at 10am", []string{"Sarah Connor"}, "Meet Sarah Connor"},
		// "and" inside a name must survive — splitting on the substring would
		// turn Anders into "Ers".
		{"meet anders tomorrow at 10am", []string{"Anders"}, "Meet Anders"},
	} {
		// Normalized first, as the runtime does before any rule runs: it inserts
		// spaces around commas, so an unnormalized test would exercise an input
		// shape production never produces.
		calls, ok := ruleCreateEvent(convospec.NormalizeText(tt.text), now)
		if !ok || len(calls) != 1 {
			t.Fatalf("%q: rule did not fire: %#v", tt.text, calls)
		}
		got, _ := calls[0].Args["participants"].([]string)
		if len(got) != len(tt.want) {
			t.Errorf("%q: participants = %#v, want %#v", tt.text, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("%q: participants = %#v, want %#v", tt.text, got, tt.want)
				break
			}
		}
		// The title is what the confirmation card shows, so it must read as a
		// person would write it — not carry normalization artifacts.
		if title, _ := calls[0].Args["title"].(string); title != tt.wantTitle {
			t.Errorf("%q: title = %q, want %q", tt.text, title, tt.wantTitle)
		}
	}
}

// A "who" that is nothing but separators leaves no one to meet. Creating an
// event with zero participants would silently drop the people the user named.
func TestRuleAsksWhenWhoIsOnlySeparators(t *testing.T) {
	now := time.Date(2026, 7, 20, 9, 0, 0, 0, time.UTC)
	for _, text := range []string{"meet and tomorrow at 10am", "meet & tomorrow at 10am"} {
		calls, ok := ruleCreateEvent(convospec.NormalizeText(text), now)
		if !ok || len(calls) != 1 {
			t.Fatalf("%q: rule did not fire: %#v", text, calls)
		}
		if calls[0].ActionID != "clarify" {
			t.Errorf("%q: action = %q, want clarify rather than an event with no participants",
				text, calls[0].ActionID)
		}
	}
}

// The missing-date question names everyone the user mentioned. Built from the
// raw capture it read "the meeting with John , Sarah And Bob?".
func TestRuleClarifiesMissingDateForMultipleParticipants(t *testing.T) {
	now := time.Date(2026, 7, 20, 9, 0, 0, 0, time.UTC)
	calls, ok := ruleCreateEvent(convospec.NormalizeText("meet john, sarah and bob"), now)
	if !ok || len(calls) != 1 || calls[0].ActionID != "clarify" {
		t.Fatalf("rule did not clarify: %#v", calls)
	}
	question, _ := calls[0].Args["question"].(string)
	if question != "When should I schedule the meeting with John, Sarah and Bob?" {
		t.Errorf("question = %q", question)
	}
}

func TestTitleOfNonLatinWords(t *testing.T) {
	if got, want := title("élodie šimkus"), "Élodie Šimkus"; got != want {
		t.Errorf("title() = %q, want %q", got, want)
	}
}

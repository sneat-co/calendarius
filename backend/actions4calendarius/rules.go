package actions4calendarius

// Deterministic interpretation rules for the mock LLM
// (sneat-go-core/convo/convollm/llmmock), migrated from that package's
// package-private grammar so Calendarius is the only place that knows its
// own conversational vocabulary. Attached to the catalog via
// Catalog().MustWithRules.

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sneat-co/sneat-go-core/convo/convodates"
	"github.com/sneat-co/sneat-go-core/convospec"
)

var (
	reDelEvent   = regexp.MustCompile(`^(?:delete|cancel) (?:event|meeting|appointment) (.+)$`)
	reListEvents = regexp.MustCompile(`^(?:show|list|what'?s on) (?:my )?(?:calendar|events|schedule)\??$`)
	// LONGEST ALTERNATIVE FIRST. Go's regexp is leftmost-first, not
	// leftmost-longest, so a bare "meet" listed ahead of "meet with" won the
	// match and captured "with john" as the participant — producing an event
	// titled "Meet With John" instead of "Meet John".
	reMeet = regexp.MustCompile(`^(?:meeting with|appointment with|meet with|meet) (.+)$`)
)

// Rules are the declarative rules for this catalog: single-pattern matches
// with no conditional target or relative-date arithmetic, so a plain Rule
// expresses them exactly. Order does not matter between them (patterns are
// prefix-disjoint), so both keep the default Priority.
var Rules = []convospec.Rule{
	{Pattern: reDelEvent, ActionID: "calendar.delete_event", Args: map[string]any{"title": "$1"}},
	{Pattern: reListEvents, ActionID: "calendar.list_events", Args: map[string]any{}},
}

// RuleFuncs holds ruleCreateEvent: it needs relative-date arithmetic against
// a clock (convodates.ExtractDateTime resolving "tomorrow"/weekday names),
// title-cases the resolved participant name, and has two independent
// conditional "clarify" targets (missing participant, missing date) — none
// of which a declarative Rule (one pattern, one action, $n substitution
// only) can express.
var RuleFuncs = []convospec.RuleFunc{ruleCreateEvent}

func ruleCreateEvent(text string, now time.Time) ([]convospec.ActionCall, bool) {
	m := reMeet.FindStringSubmatch(text)
	if m == nil {
		return nil, false
	}
	rest, date, timeOfDay := convodates.ExtractDateTime(m[1], now)
	who := strings.Trim(strings.Join(strings.Fields(rest), " "), " ,")
	if who == "" {
		return []convospec.ActionCall{{
			ActionID: "clarify",
			Args:     map[string]any{"question": "Who is the meeting with?"},
		}}, true
	}
	people := splitPeople(who)
	if len(people) == 0 {
		// "who" was nothing but separators (e.g. "meet and tomorrow"), so there is
		// no one to meet — ask, rather than create an event with no participants.
		return []convospec.ActionCall{{
			ActionID: "clarify",
			Args:     map[string]any{"question": "Who is the meeting with?"},
		}}, true
	}
	// Title built from the SPLIT names, not the raw capture: normalization turns
	// "john, sarah" into "john , sarah", which rendered literally as
	// "Meet John , Sarah" on the confirmation card.
	args := map[string]any{"title": "Meet " + joinWithAnd(people), "participants": people}
	if date == "" {
		return []convospec.ActionCall{{
			ActionID: "clarify",
			Args:     map[string]any{"question": "When should I schedule the meeting with " + joinWithAnd(people) + "?"},
		}}, true
	}
	args["date"] = date
	if timeOfDay != "" {
		args["time"] = timeOfDay
	}
	return []convospec.ActionCall{{ActionID: "calendar.create_event", Args: args}}, true
}

// title capitalises the first letter of each word (input is already
// lower-cased by the mock's normalization before rules run).
func title(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		first, size := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(first)) + w[size:]
	}
	return strings.Join(words, " ")
}

// splitPeople breaks a captured "who" into individual names, so "meet John and
// Sarah" asks the calendar for two participants rather than one person called
// "John And Sarah" — which resolves to nobody and makes the turn ask a question
// the user cannot answer.
//
// Only the separators people actually type between names are split on; a name
// is otherwise left intact, since "and" inside one ("Anders") must survive.
func splitPeople(who string) []string {
	fields := strings.FieldsFunc(who, func(r rune) bool { return r == ',' || r == '&' })
	people := make([]string, 0, len(fields))
	for _, field := range fields {
		for _, part := range splitOnWord(field, "and") {
			if part = strings.TrimSpace(part); part != "" {
				people = append(people, title(part))
			}
		}
	}
	return people
}

// splitOnWord splits on a whole word only, so "Anders" is not cut in half by
// the word "and".
func splitOnWord(s, word string) []string {
	var parts []string
	current := make([]string, 0, len(strings.Fields(s)))
	for _, field := range strings.Fields(s) {
		if field == word {
			parts = append(parts, strings.Join(current, " "))
			current = current[:0]
			continue
		}
		current = append(current, field)
	}
	return append(parts, strings.Join(current, " "))
}

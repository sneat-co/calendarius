package facade4calendarius_test

import (
	"encoding/json"
	"maps"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A responsibility that ends past midnight can be completed: the reference that
// the occurrences route gives is accepted by the completion route.
func TestCompleteAResponsibilityThatEndsPastMidnight(t *testing.T) {
	spec := maps.Clone(responsibilityBody["spec"].(map[string]any))
	spec["startTime"], spec["durationMinutes"] = "23:00", 120

	for name, tt := range map[string]struct{ editedEnd, wantEnd string }{
		"as it was created":        {"", "2026-09-08T01:00:00+01:00"},
		"edited to 00:00":          {"00:00", "2026-09-08T00:00:00+01:00"},
		"edited by an older app":   {"24:00", "2026-09-08T00:00:00+01:00"},
		"past midnight without it": {"25:15", "2026-09-08T01:15:00+01:00"},
		"minutes without a carry":  {"23:60", "2026-09-08T00:00:00+01:00"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAPIEnv(t)
			env.setContacts()
			body := maps.Clone(responsibilityBody)
			body["spec"] = spec
			var created struct{ Responsibility struct{ ID string } }
			require.NoError(t, json.Unmarshal(env.mustCall(envMember, "POST /v0/responsibilities/create", body).Body.Bytes(), &created))
			id := created.Responsibility.ID
			if tt.editedEnd != "" {
				env.mustCall(envMember, "POST /v0/happenings/update_slot", map[string]any{
					"spaceID": envSpace, "happeningID": id, "happeningType": "recurring",
					"slot": map[string]any{
						"id": "weekly", "repeats": "weekly", "weekdays": []any{"mo"},
						"start": map[string]any{"date": "2026-09-07", "time": "23:00"}, "end": map[string]any{"time": tt.editedEnd},
					},
				})
			}

			var occurrences []struct{ Ref map[string]any }
			require.NoError(t, json.Unmarshal(env.mustCall(envMember, "GET /v0/responsibilities/occurrences", url.Values{
				"spaceID": {string(envSpace)}, "happeningID": {id}, "from": {"2026-09-07T00:00:00Z"}, "to": {"2026-09-09T00:00:00Z"},
			}).Body.Bytes(), &occurrences))
			require.Len(t, occurrences, 1)
			assert.Equal(t, tt.wantEnd, occurrences[0].Ref["end"])
			env.mustCall(envMember, "POST /v0/responsibilities/complete", map[string]any{
				"spaceID": envSpace, "requestID": "complete1", "ref": occurrences[0].Ref,
			})
		})
	}
}

package facade4calendarius_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// accessCase is one registered route with a request that a member may make.
type accessCase struct {
	// prepare is what a member has to do first. It returns an ID for body.
	prepare func(env *apiEnv) string
	body    func(id string) any
	// refused is the status for someone who may not do it: 401 if not set.
	refused int
}

func accessBody(body any) func(string) any { return func(string) any { return body } }

// onTennis is a request about the recurring happening with more fields.
func onTennis(more map[string]any) map[string]any {
	body := map[string]any{"spaceID": envSpace, "happeningID": "tennis", "happeningType": "recurring"}
	maps.Copy(body, more)
	return body
}

func slotJSON(id string) map[string]any {
	return map[string]any{
		"id": id, "start": map[string]any{"time": "20:00"}, "end": map[string]any{"time": "21:00"},
		"repeats": "weekly", "weekdays": []any{"fr"},
	}
}

func prepareCall(route string, body map[string]any) func(env *apiEnv) string {
	return func(env *apiEnv) string {
		env.mustCall(envMember, route, body)
		return ""
	}
}

var enrollmentBody = map[string]any{
	"ownerSpaceID": envSpace, "happeningID": "tennis", "operationID": "enroll1",
	"scope": map[string]any{"kind": "whole_happening", "subjects": []any{}},
}

func prepareEnrollment(env *apiEnv) string {
	response := env.mustCall(envMember, "POST /v0/happenings/financial_enrollments_resolve", enrollmentBody)
	var enrollment struct {
		EnrollmentID string `json:"enrollmentID"`
	}
	require.NoError(env.t, json.Unmarshal(response.Body.Bytes(), &enrollment))
	return enrollment.EnrollmentID
}

func saveAgreementBody(enrollmentID string) any {
	party := func(space any) []any {
		return []any{map[string]any{"party": map[string]any{"kind": "space", "spaceID": space}, "shares": 1}}
	}
	return map[string]any{
		"ownerSpaceID": envSpace, "reportingSpaceID": envOtherSpace, "agreementID": "agreement1", "enrollmentID": enrollmentID,
		"happeningID": "tennis", "priceID": "p1", "expectedPriceRevision": 1, "quantity": 1, "operationID": "save1",
		"state": "offered", "reportingSpaceSide": "receiver", "effectiveFromISO": "2026-09-01",
		"payers": party(envSpace), "receivers": party(envOtherSpace),
		"contactAttributions": []any{}, "assetAttributions": []any{},
	}
}

func prepareAgreement(env *apiEnv) string {
	env.mustCall(envMember, "POST /v0/happenings/financial_agreements_save", saveAgreementBody(prepareEnrollment(env)))
	return ""
}

func agreementCommandBody(operationID string, revision int) map[string]any {
	return map[string]any{
		"reportingSpaceID": envOtherSpace, "ownerSpaceID": envSpace, "agreementID": "agreement1",
		"expectedRevision": revision, "termsRevision": 1, "operationID": operationID,
		"party": map[string]any{"kind": "space", "spaceID": envOtherSpace},
	}
}

var responsibilityBody = map[string]any{
	"spaceID": envSpace, "requestID": "create1",
	"spec": map[string]any{
		"title": "Secret cleaning", "timeZone": "Europe/Dublin", "firstDate": "2026-09-07", "weekday": "mo", "startTime": "18:00",
		// Not the member, so that removing them leaves the roster valid.
		"assignment": map[string]any{"mode": "fixed", "rosterContactIDs": []any{"ck"}},
	},
}

func prepareResponsibility(env *apiEnv) string {
	response := env.mustCall(envMember, "POST /v0/responsibilities/create", responsibilityBody)
	var created struct {
		Responsibility struct{ ID string }
	}
	require.NoError(env.t, json.Unmarshal(response.Body.Bytes(), &created))
	require.NotEmpty(env.t, created.Responsibility.ID, "%s", response.Body)
	return created.Responsibility.ID
}

var editQuery = url.Values{"spaceID": {string(envSpace)}, "happeningID": {"tennis"}}

func prepareEdit(env *apiEnv) string {
	response := env.mustCall(envMember, "GET /v0/happenings/edit_details", editQuery)
	var reviewed struct{ Revision string }
	require.NoError(env.t, json.Unmarshal(response.Body.Bytes(), &reviewed))
	require.NotEmpty(env.t, reviewed.Revision)
	return reviewed.Revision
}

func editBody(revision string) any {
	return onTennis(map[string]any{"title": "Reviewed edit", "scope": "series", "revision": revision})
}

var slotTimingQuery = url.Values{"spaceID": {string(envSpace)}, "happeningID": {"swim"}, "slotID": {"s1"}}

func prepareSlotTiming(env *apiEnv) string {
	response := env.mustCall(envMember, "GET /v0/happenings/slot_timing", slotTimingQuery)
	var view struct{ Revision, Reason string }
	require.NoError(env.t, json.Unmarshal(response.Body.Bytes(), &view))
	require.NotEmpty(env.t, view.Revision)
	require.Empty(env.t, view.Reason)
	return view.Revision
}

func slotTimingBody(revision string) any {
	return map[string]any{"spaceID": envSpace, "happeningID": "swim", "slotID": "s1", "revision": revision,
		"schedule": map[string]string{"startDate": "2026-09-08", "endDate": "2026-09-08", "startTime": "17:00", "endTime": "18:00"},
	}
}

var contactBody = map[string]any{"contacts": []any{map[string]any{"id": "ck"}}}

// accessCases has every registered route.
var accessCases = map[string]accessCase{
	exportRoute: {body: accessBody(onTennis(nil))},
	"GET /v0/happenings/agenda": {
		body: accessBody(url.Values{"spaceID": {string(envSpace)}, "from": {"2026-09-07"}, "to": {"2026-09-13"}, "timeZone": {"Europe/Dublin"}}),
	},
	"POST /v0/happenings/create_happening": {
		body: accessBody(map[string]any{"spaceID": envSpace, "happening": map[string]any{
			"type": "recurring", "status": "active", "title": "Secret chess", "slots": map[string]any{"s1": slotJSON("s1")},
		}}),
	},
	"GET /v0/happenings/edit_details":            {body: accessBody(editQuery)},
	"POST /v0/happenings/review_edit":            {prepare: prepareEdit, body: editBody},
	"POST /v0/happenings/save_edit":              {prepare: prepareEdit, body: editBody},
	"GET /v0/happenings/slot_timing":             {body: accessBody(slotTimingQuery)},
	"POST /v0/happenings/slot_timing":            {prepare: prepareSlotTiming, body: slotTimingBody},
	"POST /v0/happenings/update_happening_texts": {body: accessBody(onTennis(map[string]any{"title": "Secret squash"}))},
	"DELETE /v0/happenings/delete_happening":     {body: accessBody(onTennis(nil))},
	"DELETE /v0/happenings/delete_slot":          {body: accessBody(onTennis(map[string]any{"slotID": "s1"}))},
	"POST /v0/happenings/cancel_happening":       {body: accessBody(onTennis(nil))},
	"POST /v0/happenings/revoke_happening_cancellation": {
		prepare: prepareCall("POST /v0/happenings/cancel_happening", onTennis(nil)), body: accessBody(onTennis(nil)),
	},
	"POST /v0/happenings/add_participants": {body: accessBody(onTennis(contactBody))},
	"POST /v0/happenings/remove_participants": {
		prepare: prepareCall("POST /v0/happenings/add_participants", onTennis(contactBody)), body: accessBody(onTennis(contactBody)),
	},
	"POST /v0/happenings/add_slot":    {body: accessBody(onTennis(map[string]any{"slot": slotJSON("s2")}))},
	"POST /v0/happenings/update_slot": {body: accessBody(onTennis(map[string]any{"slot": slotJSON("s1")}))},
	"POST /v0/happenings/adjust_slot": {body: accessBody(onTennis(map[string]any{"date": "2026-09-08", "slot": slotJSON("s1")}))},
	"POST /v0/happenings/cancel_adjustment": {
		prepare: prepareCall("POST /v0/happenings/adjust_slot", onTennis(map[string]any{"date": "2026-09-08", "slot": slotJSON("s1")})),
		body:    accessBody(onTennis(map[string]any{"date": "2026-09-08", "slotID": "s1"})),
	},
	"POST /v0/happenings/set_prices": {
		body: accessBody(onTennis(map[string]any{"prices": []any{map[string]any{
			"id": "p1", "term": map[string]any{"unit": "month", "length": 1}, "amount": map[string]any{"currency": "EUR", "value": 70},
		}}})),
	},
	"POST /v0/happenings/delete_prices": {
		body: accessBody(onTennis(map[string]any{"priceIDs": []any{"p1"}})),
	},
	"POST /v0/happenings/financial_occurrences": {
		body:    accessBody(map[string]any{"spaceID": envSpace, "happeningID": "tennis", "fromDate": "2026-09-01", "toDate": "2026-09-30"}),
		refused: http.StatusForbidden,
	},
	"POST /v0/happenings/financial_enrollments_resolve": {
		body: accessBody(enrollmentBody), refused: http.StatusForbidden,
	},
	"POST /v0/happenings/financial_agreements_save": {
		prepare: prepareEnrollment, body: saveAgreementBody, refused: http.StatusForbidden,
	},
	"POST /v0/happenings/financial_agreements_offer_read": {
		prepare: prepareAgreement,
		body:    accessBody(map[string]any{"ownerSpaceID": envSpace, "agreementID": "agreement1", "partySpaceID": envOtherSpace}),
	},
	"POST /v0/happenings/financial_agreements_confirm": {
		prepare: prepareAgreement, body: accessBody(agreementCommandBody("confirm1", 1)), refused: http.StatusForbidden,
	},
	"POST /v0/happenings/financial_agreements_revoke": {
		prepare: func(env *apiEnv) string {
			prepareAgreement(env)
			env.mustCall(envMember, "POST /v0/happenings/financial_agreements_confirm", agreementCommandBody("confirm1", 1))
			return ""
		},
		body: accessBody(agreementCommandBody("revoke1", 2)), refused: http.StatusForbidden,
	},
	"POST /v0/happenings/financial_agreements_read": {
		prepare: prepareAgreement,
		body:    accessBody(map[string]any{"ownerSpaceID": envSpace, "agreementID": "agreement1", "historyLimit": 10}),
		refused: http.StatusForbidden,
	},
	"POST /v0/happenings/financial_agreements_list": {
		prepare: prepareAgreement, body: accessBody(map[string]any{"ownerSpaceID": envSpace, "happeningID": "tennis", "pageSize": 10}),
	},
	"POST /v0/happenings/financial_agreement_charges": {
		prepare: prepareAgreement,
		body:    accessBody(map[string]any{"reportingSpaceID": envOtherSpace, "fromMonthISO": "2026-09", "months": 1, "pageSize": 10}),
		refused: http.StatusForbidden,
	},
	"POST /v0/responsibilities/create": {
		body: accessBody(responsibilityBody), refused: http.StatusForbidden,
	},
	"GET /v0/responsibilities/occurrences": {
		prepare: prepareResponsibility,
		body: func(id string) any {
			return url.Values{"spaceID": {string(envSpace)}, "happeningID": {id}, "from": {"2026-09-07T00:00:00Z"}, "to": {"2026-09-14T00:00:00Z"}}
		},
		refused: http.StatusForbidden,
	},
	"POST /v0/responsibilities/complete": {
		prepare: prepareResponsibility,
		body: func(id string) any {
			return map[string]any{"spaceID": envSpace, "requestID": "complete1", "ref": map[string]any{
				"happeningID": id, "slotID": "weekly", "date": "2026-09-07", "start": "2026-09-07T17:00:00Z", "end": "2026-09-07T18:00:00Z",
			}}
		},
		refused: http.StatusForbidden,
	},
}

func TestEveryRouteHasAnAccessCase(t *testing.T) {
	assert.ElementsMatch(t, slices.Collect(maps.Keys(registeredRoutes())), slices.Collect(maps.Keys(accessCases)),
		"every registered route needs a case in accessCases")
}

func TestRouteAccess(t *testing.T) {
	for route, c := range accessCases {
		t.Run(route, func(t *testing.T) {
			setUp := func(t *testing.T) (env *apiEnv, body any) {
				env = newAPIEnv(t)
				env.setTennis()
				var id string
				if c.prepare != nil {
					id = c.prepare(env)
				}
				env.db.writes = 0
				return env, c.body(id)
			}
			assertRefused := func(t *testing.T, env *apiEnv, user string, body any, status int) {
				t.Helper()
				response := env.call(user, route, body)
				assert.Equal(t, status, response.Code, "%s", response.Body)
				assert.Zero(t, env.db.writes, "a refused call must write nothing")
				for _, secret := range []string{"Secret", "tennis", envKeeper, `"events"`} {
					assert.NotContains(t, response.Body.String(), secret, "a refused call must show nothing")
				}
			}
			refused := c.refused
			if refused == 0 {
				refused = http.StatusUnauthorized
			}

			t.Run("member", func(t *testing.T) {
				env, body := setUp(t)
				env.mustCall(envMember, route, body)
			})
			t.Run("removed member", func(t *testing.T) {
				env, body := setUp(t)
				env.removeMember(envMember)
				assertRefused(t, env, envMember, body, refused)
			})
			t.Run("member removed just before the transaction", func(t *testing.T) {
				env, body := setUp(t)
				env.db.beforeTx = func() { env.removeMember(envMember) }
				assertRefused(t, env, envMember, body, refused)
				assert.Nil(t, env.db.beforeTx, "no transaction was asked for, so this tested nothing")
			})
			t.Run("outsider", func(t *testing.T) {
				env, body := setUp(t)
				assertRefused(t, env, envOutsider, body, refused)
			})
			t.Run("signed out", func(t *testing.T) {
				env, body := setUp(t)
				assertRefused(t, env, envNobody, body, http.StatusUnauthorized)
			})
		})
	}
}

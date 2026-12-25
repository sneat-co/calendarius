package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	createRoute = "POST /v0/happenings/create_happening"
	requestID   = "123e4567-e89b-12d3-a456-426614174abc"

	// yoga has a show role, which gets the time of the attempt.
	yoga = `{"type":"recurring","status":"active","title":"Yoga","tags":["sport"],
		"related":{"contactus":{"contacts":{"ck":{"rolesOfItem":{"host":{}}}}}},
		"slots":{"s1":{"repeats":"weekly","weekdays":["tu"],"start":{"time":"07:00"},"end":{"time":"08:00"}}}}`
	party = `{"type":"single","status":"active","title":"Party",
		"slots":{"s1":{"repeats":"once","start":{"date":"2027-01-11","time":"20:00"},"end":{"time":"21:00"}}}}`
)

func createBody(requestID, happening string) string {
	if requestID == "" {
		return `{"spaceID":"space1","happening":` + happening + `}`
	}
	return `{"spaceID":"space1","requestID":"` + requestID + `","happening":` + happening + `}`
}

func newCreateEnv(t *testing.T) *apiEnv {
	env := newAPIEnv(t)
	env.setContacts()
	return env
}

func (env *apiEnv) create(body string) (response dto4calendarius.CreateHappeningResponse) {
	env.t.Helper()
	recorder := env.mustCall(envKeeper, createRoute, body)
	require.Equal(env.t, http.StatusCreated, recorder.Code)
	require.NoError(env.t, json.Unmarshal(recorder.Body.Bytes(), &response))
	return response
}

// storedIDs are the IDs of the records of a Calendarius collection.
func (env *apiEnv) storedIDs(collection string) (ids []string) {
	env.t.Helper()
	parent := dbo4spaceus.NewSpaceModuleKey(envSpace, const4calendarius.ExtensionID)
	query := dal.NewQueryBuilder(dal.From(dal.NewCollectionRef(collection, "", parent))).
		SelectIntoRecord(func() dalrecord.Record {
			return dalrecord.NewRecordWithIncompleteKey(collection, reflect.String, &map[string]any{})
		})
	records, err := dal.ExecuteQueryAndReadAllToRecords(context.Background(), query, env.db.DB)
	require.NoError(env.t, err)
	for _, record := range records {
		ids = append(ids, record.Key().ID.(string))
	}
	return ids
}

func (env *apiEnv) briefIDs() (ids []string) {
	env.t.Helper()
	calendar := dal4calendarius.NewCalendariusSpaceEntry(envSpace)
	if err := env.db.Get(context.Background(), calendar.Record); !dalrecord.IsNotFound(err) {
		require.NoError(env.t, err)
	}
	for id := range calendar.Data.RecurringHappenings {
		ids = append(ids, id)
	}
	return ids
}

func TestCreateHappeningTwiceWithARequestID(t *testing.T) {
	for name, happening := range map[string]string{"recurring": yoga, "single": party} {
		t.Run(name, func(t *testing.T) {
			env := newCreateEnv(t)
			first := env.create(createBody(requestID, happening))
			assert.Nil(t, first.AlreadyApplied)

			// The same UUID in other letters is the same request.
			for _, id := range []string{requestID, strings.ToUpper(requestID)} {
				env.db.writes = 0
				repeated := env.create(createBody(id, happening))
				require.NotNil(t, repeated.AlreadyApplied)
				assert.Equal(t, []string{first.ID}, repeated.AlreadyApplied.ResultIDs)
				assert.False(t, repeated.AlreadyApplied.AppliedAt.IsZero())
				assert.Equal(t, first.ID, repeated.ID)
				assert.Equal(t, first.Dbo.Title, repeated.Dbo.Title)
				assert.Equal(t, first.Dbo.Slots, repeated.Dbo.Slots)
				assert.Zero(t, env.db.writes)
			}
			assert.Equal(t, []string{first.ID}, env.storedIDs(const4calendarius.HappeningsCollection))
			assert.Len(t, env.storedIDs(receipts4spaceus.Collection), 1)
		})
	}
}

func TestCreateHappeningRepeatedAfterItWasChangedOrDeleted(t *testing.T) {
	env := newCreateEnv(t)
	created := env.create(createBody(requestID, yoga))
	happening := `{"spaceID":"space1","happeningType":"recurring","happeningID":"` + created.ID + `"`

	env.mustCall(envKeeper, "POST /v0/happenings/update_happening_texts", happening+`,"title":"Pilates"}`)
	assert.Equal(t, "Pilates", env.create(createBody(requestID, yoga)).Dbo.Title, "the current state")

	env.mustCall(envKeeper, "DELETE /v0/happenings/delete_happening", happening+`}`)
	var answer map[string]any
	require.NoError(t, json.Unmarshal(env.mustCall(envKeeper, createRoute, createBody(requestID, yoga)).Body.Bytes(), &answer))
	require.Contains(t, answer, "alreadyApplied")
	assert.Equal(t, []any{created.ID}, answer["alreadyApplied"].(map[string]any)["resultIDs"])
	assert.Len(t, answer, 1, "a deleted happening is left out")
	assert.Empty(t, env.storedIDs(const4calendarius.HappeningsCollection), "it stays deleted")
	assert.Empty(t, env.briefIDs())
}

// A repeated request gets its first answer whatever has become of the Space.
func TestCreateHappeningChecksTheRequestIDBeforeStoredData(t *testing.T) {
	env := newCreateEnv(t)
	created := env.create(createBody(requestID, party))
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.InviteGate = "cm" })
	assert.Equal(t, created.ID, env.create(createBody(requestID, party)).ID)
	assert.Equal(t, http.StatusUnauthorized, env.call(envKeeper, createRoute, createBody("", party)).Code)
}

func TestCreateHappeningRefusesARequestIDUsedForSomethingElse(t *testing.T) {
	env := newCreateEnv(t)
	env.create(createBody(requestID, yoga))
	response := env.call(envKeeper, createRoute, createBody(requestID, strings.Replace(yoga, "07:00", "06:00", 1)))
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.NotContains(t, response.Body.String(), "Yoga")
	assert.Len(t, env.storedIDs(const4calendarius.HappeningsCollection), 1)

	assert.Equal(t, http.StatusBadRequest, env.call(envKeeper, createRoute, createBody("not-a-uuid", yoga)).Code)
}

// Another member may by chance use the same ID.
func TestCreateHappeningReceiptIsPersonal(t *testing.T) {
	env := newCreateEnv(t)
	first := env.create(createBody(requestID, party))
	response := env.mustCall(envMember, createRoute, createBody(requestID, party))
	assert.NotContains(t, response.Body.String(), "alreadyApplied")
	assert.NotContains(t, response.Body.String(), first.ID)
}

// A transaction runs again if it conflicts with another one.
func TestCreateHappeningInARetriedTransaction(t *testing.T) {
	env := newCreateEnv(t)
	env.db.attempts = 2
	created := env.create(createBody(requestID, yoga))
	assert.Equal(t, []string{created.ID}, env.storedIDs(const4calendarius.HappeningsCollection))
	assert.Equal(t, []string{created.ID}, env.briefIDs(), "nothing is left of the first attempt")

	repeated := env.create(createBody(requestID, yoga))
	require.NotNil(t, repeated.AlreadyApplied, "the receipt has the content as it was sent")
	assert.Equal(t, []string{created.ID}, repeated.AlreadyApplied.ResultIDs)
}

// A person who is removed after the first check of membership must not create.
func TestCreateHappeningByAMemberWhoIsBeingRemoved(t *testing.T) {
	for name, id := range map[string]string{"with a requestID": requestID, "without a requestID": ""} {
		t.Run(name, func(t *testing.T) {
			env := newCreateEnv(t)
			env.db.beforeTx = func() { env.removeMember(envKeeper) }
			assert.Equal(t, http.StatusUnauthorized, env.call(envKeeper, createRoute, createBody(id, party)).Code)
			assert.Zero(t, env.db.writes)
		})
	}
	t.Run("a repeated request", func(t *testing.T) {
		env := newCreateEnv(t)
		env.create(createBody(requestID, party))
		env.db.beforeTx = func() { env.removeMember(envKeeper) }
		response := env.call(envKeeper, createRoute, createBody(requestID, party))
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.NotContains(t, response.Body.String(), "Party")
	})
}

// An app that sends no requestID gets the same answer as before, and nothing
// more is stored.
func TestCreateHappeningWithoutARequestID(t *testing.T) {
	env := newCreateEnv(t)
	var ids []string
	for range 2 {
		var answer map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(env.mustCall(envKeeper, createRoute, createBody("", party)).Body.Bytes(), &answer))
		assert.Len(t, answer, 2)
		assert.Contains(t, answer, "dbo")
		ids = append(ids, strings.Trim(string(answer["id"]), `"`))
	}
	assert.ElementsMatch(t, ids, env.storedIDs(const4calendarius.HappeningsCollection))
	assert.Empty(t, env.storedIDs(receipts4spaceus.Collection))
}

func TestCreateHappeningFailsIfItCannotReadTheFirstResult(t *testing.T) {
	env := newCreateEnv(t)
	env.create(createBody(requestID, party))
	env.db.failRead = func(collection string) error {
		if collection == const4calendarius.HappeningsCollection {
			return errors.New("unavailable")
		}
		return nil
	}
	assert.Equal(t, http.StatusInternalServerError, env.call(envKeeper, createRoute, createBody(requestID, party)).Code)
}

func TestCreateHappeningThatCannotBeEncoded(t *testing.T) {
	happening := &dbo4calendarius.HappeningBrief{}
	happening.Ext = map[coretypes.ExtID]any{"x": make(chan int)}
	request := dto4calendarius.CreateHappeningRequest{Happening: happening}
	request.SpaceID, request.RequestID = envSpace, requestID
	_, err := facade4calendarius.CreateHappening(facade.NewContextWithUserID(context.Background(), envMember), request)
	assert.ErrorIs(t, err, facade.ErrBadRequest)
}

// A single happening needs a date, which its request may lack.
func TestCreateHappeningThatCannotBeStored(t *testing.T) {
	env := newCreateEnv(t)
	undated := strings.Replace(strings.Replace(yoga, "recurring", "single", 1), "host", "participant", 1)
	assert.GreaterOrEqual(t, env.call(envKeeper, createRoute, createBody(requestID, undated)).Code, 400)
	assert.Empty(t, env.storedIDs(const4calendarius.HappeningsCollection))
	assert.Empty(t, env.storedIDs(receipts4spaceus.Collection), "a failed change leaves no receipt")
}

package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/api4calendarius"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatauth"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
)

const (
	envSpace      = coretypes.SpaceID("space1")
	envOtherSpace = coretypes.SpaceID("space2")

	// envMember and envKeeper are members of both Spaces.
	envMember   = "member1"
	envKeeper   = "keeper1"
	envOutsider = "outsider1"
	envNobody   = "" // signed out

	envUserHeader = "X-Test-User"
)

// apiEnv serves the registered routes from an in-memory database.
//
// The tests of routes are here and not in api4calendarius, because CI measures
// the coverage of each package by its own tests.
type apiEnv struct {
	t      *testing.T
	db     *envDB
	routes map[string]http.HandlerFunc
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	original := apicore.GetAuthTokenFromHttpRequest
	t.Cleanup(func() { apicore.GetAuthTokenFromHttpRequest = original })
	apicore.GetAuthTokenFromHttpRequest = func(r *http.Request, authRequired bool) (*sneatauth.Token, error) {
		if uid := r.Header.Get(envUserHeader); uid != "" {
			return &sneatauth.Token{UID: uid}, nil
		}
		if authRequired {
			return nil, errors.New("no token")
		}
		return nil, nil
	}
	env := &apiEnv{t: t, db: &envDB{DB: sneatcoretesting.NewMemoryDB()}, routes: registeredRoutes()}
	env.setSpace(envSpace, nil)
	env.setSpace(envOtherSpace, nil)
	return env
}

func registeredRoutes() map[string]http.HandlerFunc {
	routes := make(map[string]http.HandlerFunc)
	api4calendarius.RegisterHttpRoutes(func(method, path string, handler http.HandlerFunc) {
		routes[method+" "+path] = handler
	})
	return routes
}

// call sends a request as user. For a GET, body is a url.Values; otherwise it
// is JSON, given as text or as a value to encode.
func (env *apiEnv) call(user, route string, body any) *httptest.ResponseRecorder {
	env.t.Helper()
	method, target, _ := strings.Cut(route, " ")
	var payload string
	switch body := body.(type) {
	case url.Values:
		target += "?" + body.Encode()
	case string:
		payload = body
	default:
		encoded, err := json.Marshal(body)
		require.NoError(env.t, err)
		payload = string(encoded)
	}
	request := httptest.NewRequest(method, target, strings.NewReader(payload))
	if user != "" {
		request.Header.Set(envUserHeader, user)
	}
	handler := env.routes[route]
	require.NotNil(env.t, handler, "no such route: %s", route)
	response := httptest.NewRecorder()
	handler(response, request.WithContext(facade.WithSneatDB(request.Context(), env.db)))
	return response
}

// mustCall is call for a request that must succeed.
func (env *apiEnv) mustCall(user, route string, body any) *httptest.ResponseRecorder {
	env.t.Helper()
	response := env.call(user, route, body)
	require.Less(env.t, response.Code, 300, "%s: %s", route, response.Body)
	return response
}

// set stores data as it is, valid or not: a plain map is not validated.
func (env *apiEnv) set(key *dalrecord.Key, data any) {
	env.t.Helper()
	encoded, err := json.Marshal(data)
	require.NoError(env.t, err)
	stored := make(map[string]any)
	require.NoError(env.t, json.Unmarshal(encoded, &stored))
	require.NoError(env.t, env.db.DB.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(key, &stored))
	}))
}

func (env *apiEnv) setSpace(id coretypes.SpaceID, change func(space *dbo4spaceus.SpaceDbo)) {
	env.t.Helper()
	at := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	space := dbo4spaceus.NewSpaceEntry(id).Data
	space.Type, space.Status, space.Title, space.CountryID = coretypes.SpaceTypeFamily, dbmodels.StatusActive, "Secret family", "IE"
	space.UserIDs = []string{envMember, envKeeper}
	space.CreatedAt, space.CreatedBy = at, envKeeper
	space.IncreaseVersion(at, envKeeper)
	if change != nil {
		change(space)
	}
	env.set(dbo4spaceus.NewSpaceKey(id), space)
}

// removeMember takes user out of both Spaces and leaves everything else as it
// is, such as the userIDs of happenings.
func (env *apiEnv) removeMember(user string) {
	env.t.Helper()
	for _, id := range []coretypes.SpaceID{envSpace, envOtherSpace} {
		env.setSpace(id, func(space *dbo4spaceus.SpaceDbo) {
			space.UserIDs = slices.DeleteFunc(space.UserIDs, func(id string) bool { return id == user })
		})
	}
}

// setHappenings stores synthetic authoritative records and their calendar projections.
func (env *apiEnv) setHappenings(happenings map[string]*dbo4calendarius.HappeningDbo) {
	env.t.Helper()
	calendar := &dbo4calendarius.CalendariusSpaceDbo{
		RecurringHappenings: make(map[string]*dbo4calendarius.CalendarHappeningBrief),
		SingleRefs:          make(map[string]dbo4calendarius.SingleCalendarRef),
	}
	days := make(map[string]dbo4calendarius.CalendarDayEntry)
	for id, happening := range happenings {
		env.set(dbo4calendarius.NewHappeningKey(envSpace, id), happening)
		if happening.Type == dbo4calendarius.HappeningTypeRecurring {
			calendar.RecurringHappenings[id] = dbo4calendarius.NewCalendarHappeningBriefFromDbo(happening)
		}
		index := dbo4calendarius.ProjectSingleCalendar(envSpace, happening)
		if index.Ref != nil {
			calendar.SingleRefs[id] = *index.Ref
		}
		dates := slices.Clone(happening.Dates)
		for date := range index.Days {
			dates = append(dates, date)
		}
		for _, date := range dates {
			if _, exists := days[date]; !exists {
				days[date] = env.loadDay(date)
				if days[date].Data.Singles == nil {
					days[date].Data.Singles = make(map[string]*dbo4calendarius.SingleCalendarBrief)
				}
			}
			delete(days[date].Data.Singles, id)
			if brief := index.Days[date]; brief != nil {
				days[date].Data.Singles[id] = brief
			}
		}
	}
	env.set(dbo4spaceus.NewSpaceModuleKey(envSpace, const4calendarius.ExtensionID), calendar)
	for _, day := range days {
		env.set(day.Key, day.Data)
	}
}

func (env *apiEnv) loadDay(date string) dbo4calendarius.CalendarDayEntry {
	env.t.Helper()
	day := dbo4calendarius.NewCalendarDayEntry(envSpace, date)
	if err := env.db.Get(context.Background(), day.Record); !dalrecord.IsNotFound(err) {
		require.NoError(env.t, err)
	}
	return day
}

// setTennis stores "tennis", every Tuesday at 18:00, with a price, "swim",
// once on 2026-09-08, and the contacts of both members.
func (env *apiEnv) setTennis() {
	env.t.Helper()
	tennis := weekly("Secret tennis", "18:00", "19:00", dbo4calendarius.Tuesday2)
	tennis.Kind = dbo4calendarius.HappeningKindActivity
	tennis.UserIDs = []string{envMember, envKeeper}
	tennis.RelatedIDs = []string{"-"}
	tennis.Prices = []*dbo4calendarius.HappeningPrice{{
		ID: "p1", Amount: money.NewAmount(money.CurrencyEUR, 5000),
		Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1},
	}}
	tennis.PriceRevision = 1
	swim := once("Secret swim", "2026-09-08", "10:00", "2026-09-08", "11:00")
	swim.UserIDs = tennis.UserIDs
	swim.RelatedIDs = []string{"-"}
	env.setHappenings(map[string]*dbo4calendarius.HappeningDbo{"tennis": tennis, "swim": swim})
	env.setContacts()
}

// setContacts stores the contacts of both members. The keeper owns the Space.
func (env *apiEnv) setContacts() {
	env.t.Helper()
	contacts := new(briefs4contactus.WithSingleSpaceContactsWithoutContactIDs[*briefs4contactus.ContactBrief])
	contacts.Contacts = make(map[string]*briefs4contactus.ContactBrief)
	for id, user := range map[string]string{"cm": envMember, "ck": envKeeper} {
		brief := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: "Secret " + id}
		brief.UserID, brief.Roles = user, []string{const4contactus.SpaceMemberRoleMember}
		if user == envKeeper {
			brief.Roles = append(brief.Roles, const4contactus.SpaceMemberRoleOwner)
		}
		contacts.Contacts[id] = brief
		env.set(dal4contactus.NewContactKey(envSpace, id), map[string]any{
			"type": brief.Type, "title": brief.Title, "status": "active", "userID": user, "roles": brief.Roles,
		})
	}
	env.set(coretypes.NewSpaceModuleKey(envSpace, const4contactus.ExtensionID), contacts)
}

func slotFor(startDate, startTime, endDate, endTime string) *dbo4calendarius.HappeningSlot {
	slot := new(dbo4calendarius.HappeningSlot)
	slot.Start = dbo4calendarius.DateTime{Date: startDate, Time: startTime}
	slot.End = dbo4calendarius.DateTime{Date: endDate, Time: endTime}
	return slot
}

func weekly(title, start, end string, weekdays ...dbo4calendarius.WeekdayCode) *dbo4calendarius.HappeningDbo {
	slot := slotFor("", start, "", end)
	slot.Repeats, slot.Weekdays = dbo4calendarius.RepeatPeriodWeekly, weekdays
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type, happening.Status, happening.Title = dbo4calendarius.HappeningTypeRecurring, dbo4calendarius.HappeningStatusActive, title
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{"s1": slot}
	return happening
}

// once is a one-off happening with the dates that create_happening records:
// only the first day.
func once(title, startDate, startTime, endDate, endTime string) *dbo4calendarius.HappeningDbo {
	slot := slotFor(startDate, startTime, endDate, endTime)
	slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type, happening.Status, happening.Title = dbo4calendarius.HappeningTypeSingle, dbo4calendarius.HappeningStatusActive, title
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{"s1": slot}
	if startDate != "" {
		happening.AddDate(startDate)
	}
	return happening
}

// envDB is the database of a test with hooks.
type envDB struct {
	dal.DB
	// beforeTx, if set, runs once, before the next transaction starts.
	beforeTx func()
	// attempts is how many times a read-write transaction runs its worker. All
	// but the last attempt are rolled back, as when Firestore finds a conflict.
	attempts int
	// failRead, if set, is asked before every read in a transaction, with the
	// collection, or "query".
	failRead             func(collection string) error
	observeRead          func(dalrecord.Record)
	forbidReadAfterWrite bool
	// writes counts the writes of the transactions that committed.
	writes int
}

func (db *envDB) runBeforeTx() {
	if f := db.beforeTx; f != nil {
		db.beforeTx = nil
		f()
	}
}

func (db *envDB) RunReadonlyTransaction(ctx context.Context, f dal.ROTxWorker, options ...dal.TransactionOption) error {
	db.runBeforeTx()
	return db.DB.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return f(ctx, envReadTx{ReadTransaction: tx, db: db})
	}, options...)
}

var errEnvRetry = errors.New("conflict")

func (db *envDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	db.runBeforeTx()
	for attempt := 1; attempt < db.attempts; attempt++ {
		var workerErr error
		if err := db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			workerErr = f(ctx, tx)
			return errEnvRetry
		}, options...); !errors.Is(err, errEnvRetry) {
			return err
		}
		if workerErr != nil {
			return workerErr
		}
	}
	tx := &envTx{db: db}
	err := db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, inner dal.ReadwriteTransaction) error {
		tx.ReadwriteTransaction, tx.writes = inner, 0
		return f(ctx, tx)
	}, options...)
	if err == nil {
		db.writes += tx.writes
	}
	return err
}

func (db *envDB) checkRead(records ...dalrecord.Record) error {
	for _, r := range records {
		if db.observeRead != nil {
			db.observeRead(r)
		}
		if db.failRead != nil {
			if err := db.failRead(r.Key().Collection()); err != nil {
				return err
			}
		}
	}
	return nil
}

type envReadTx struct {
	dal.ReadTransaction
	db *envDB
}

func (tx envReadTx) Get(ctx context.Context, r dalrecord.Record) error {
	if err := tx.db.checkRead(r); err != nil {
		return err
	}
	return tx.ReadTransaction.Get(ctx, r)
}

func (tx envReadTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if err := tx.db.checkRead(records...); err != nil {
		return err
	}
	return tx.ReadTransaction.GetMulti(ctx, records)
}

func (tx envReadTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	if tx.db.failRead != nil {
		if err := tx.db.failRead("query"); err != nil {
			return nil, err
		}
	}
	return tx.ReadTransaction.ExecuteQueryToRecordsReader(ctx, query)
}

type envTx struct {
	dal.ReadwriteTransaction
	db     *envDB
	writes int
}

func (tx *envTx) Get(ctx context.Context, r dalrecord.Record) error {
	if tx.db.forbidReadAfterWrite && tx.writes != 0 {
		return errors.New("Firestore rejects reads after writes")
	}
	if err := tx.db.checkRead(r); err != nil {
		return err
	}
	return tx.ReadwriteTransaction.Get(ctx, r)
}

func (tx *envTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if tx.db.forbidReadAfterWrite && tx.writes != 0 {
		return errors.New("Firestore rejects reads after writes")
	}
	if err := tx.db.checkRead(records...); err != nil {
		return err
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

func (tx *envTx) Set(ctx context.Context, r dalrecord.Record) error {
	tx.writes++
	return tx.ReadwriteTransaction.Set(ctx, r)
}

func (tx *envTx) SetMulti(ctx context.Context, records []dalrecord.Record) error {
	tx.writes++
	return tx.ReadwriteTransaction.SetMulti(ctx, records)
}

func (tx *envTx) Insert(ctx context.Context, r dalrecord.Record, opts ...dal.InsertOption) error {
	tx.writes++
	return tx.ReadwriteTransaction.Insert(ctx, r, opts...)
}

func (tx *envTx) InsertMulti(ctx context.Context, records []dalrecord.Record, opts ...dal.InsertOption) error {
	tx.writes++
	return tx.ReadwriteTransaction.InsertMulti(ctx, records, opts...)
}

func (tx *envTx) Update(ctx context.Context, key *dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.writes++
	return tx.ReadwriteTransaction.Update(ctx, key, updates, preconditions...)
}

func (tx *envTx) UpdateRecord(ctx context.Context, r dalrecord.Record, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.writes++
	return tx.ReadwriteTransaction.UpdateRecord(ctx, r, updates, preconditions...)
}

func (tx *envTx) UpdateMulti(ctx context.Context, keys []*dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.writes++
	return tx.ReadwriteTransaction.UpdateMulti(ctx, keys, updates, preconditions...)
}

func (tx *envTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	tx.writes++
	return tx.ReadwriteTransaction.Delete(ctx, key)
}

func (tx *envTx) DeleteMulti(ctx context.Context, keys []*dalrecord.Key) error {
	tx.writes++
	return tx.ReadwriteTransaction.DeleteMulti(ctx, keys)
}

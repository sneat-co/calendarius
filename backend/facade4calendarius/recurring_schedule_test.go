package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newRecurringScheduleTestFacade(t *testing.T) (*RecurringScheduleFacade, dal.DB) {
	t.Helper()
	db := sneatcoretesting.NewMemoryDB()
	for _, spaceID := range []string{facade4calendariustest.RecurringScheduleConformanceSpaceID, facade4calendariustest.ConformanceSecondSpaceID} {
		seedRecurringScheduleTestSpace(t, db, coretypes.SpaceID(spaceID))
	}
	return rsFacade(db), db
}

// rsNow is the test facades' clock, with digits below Firestore's
// microseconds; rsHold is the lease they take.
var rsNow = time.Date(2026, time.October, 1, 9, 0, 0, 123456789, time.UTC)

// The package's ordinary writers prune expired leases by rsNow in tests.
func init() {
	ordinaryWriteClock = func() time.Time { return rsNow }
}

const rsHold = facade4calendariustest.ConformanceReservationHold

// rsFacade is a recurring-schedule facade on db whose clock stands at rsNow.
func rsFacade(db dal.DB) *RecurringScheduleFacade {
	f := NewRecurringScheduleFacade(db)
	f.now = func() time.Time { return rsNow }
	return f
}

// rsAdvance moves f's clock on by d.
func rsAdvance(f *RecurringScheduleFacade, d time.Duration) {
	at := f.now().Add(d)
	f.now = func() time.Time { return at }
}

// seedRecurringScheduleTestSpace stores a Space with the conformance user as
// member and the conformance contacts (active ones and the deleted one).
func seedRecurringScheduleTestSpace(t *testing.T, db dal.DB, spaceID coretypes.SpaceID) {
	t.Helper()
	now := time.Unix(1, 0).UTC()
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Recurring schedule conformance"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = "seed"
	space.Data.UserIDs = []string{facade4calendariustest.RecurringScheduleConformanceUserID}
	space.Data.IncreaseVersion(now, "seed")
	require.NoError(t, space.Data.Validate())
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}))
	require.NoError(t, db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		statuses := map[string]string{facade4calendariustest.ConformanceDeletedContactID: briefs4contactus.ContactStatusDeleted}
		for _, contactID := range facade4calendariustest.ConformanceReservationContactIDs {
			statuses[contactID] = briefs4contactus.ContactStatusActive
		}
		for contactID, status := range statuses {
			data := map[string]any{"title": contactID, "status": status}
			if err := tx.Set(ctx, dalrecord.NewRecordWithData(dal4contactus.NewContactKey(space.ID, contactID), &data)); err != nil {
				return err
			}
		}
		return nil
	}))
}

func TestRecurringScheduleFacadeConformance(t *testing.T) {
	facade4calendariustest.RunRecurringScheduleFacadeConformance(t, func(t *testing.T) contract4calendarius.RecurringScheduleFacade {
		f, _ := newRecurringScheduleTestFacade(t)
		return f
	})
}

// conformanceReservations adds the suite's test hooks to the facade:
// AdvanceClock moves the facade's clock, and DeleteHappeningRecord deletes the
// Happening record directly, as an out-of-band delete would, leaving the day
// records.
type conformanceReservations struct {
	*RecurringScheduleFacade
	db dal.DB
}

func (c conformanceReservations) AdvanceClock(d time.Duration) {
	rsAdvance(c.RecurringScheduleFacade, d)
}

// SecondClock is another facade on the same database (a copy sharing the
// RecurringFacade) whose clock starts at c's and moves on its own.
func (c conformanceReservations) SecondClock() facade4calendariustest.SlotReservationsConformanceFacade {
	second := *c.RecurringScheduleFacade
	return conformanceReservations{RecurringScheduleFacade: &second, db: c.db}
}

func (c conformanceReservations) DeleteHappeningRecord(ctx context.Context, spaceID, happeningID string) error {
	return c.db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dbo4calendarius.NewHappeningKey(coretypes.SpaceID(spaceID), happeningID))
	})
}

// SetContactDeleted rewrites the seeded contact record with status deleted
// or active, as Contactus would.
func (c conformanceReservations) SetContactDeleted(ctx context.Context, spaceID, contactID string, deleted bool) error {
	status := briefs4contactus.ContactStatusActive
	if deleted {
		status = briefs4contactus.ContactStatusDeleted
	}
	data := map[string]any{"title": contactID, "status": status}
	return c.db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dal4contactus.NewContactKey(coretypes.SpaceID(spaceID), contactID), &data))
	})
}

func TestSlotReservationsFacadeConformance(t *testing.T) {
	facade4calendariustest.RunSlotReservationsFacadeConformance(t, func(t *testing.T) facade4calendariustest.SlotReservationsConformanceFacade {
		f, db := newRecurringScheduleTestFacade(t)
		return conformanceReservations{RecurringScheduleFacade: f, db: db}
	})
}

const (
	rsUser  = facade4calendariustest.RecurringScheduleConformanceUserID
	rsSpace = facade4calendariustest.RecurringScheduleConformanceSpaceID
)

func TestRecurringSchedule_CreateStoresCanonicalHappening(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	request := facade4calendariustest.ConformanceRecurringRequest("create")
	request.Slots[0].Start = "23:30" // end wraps past midnight
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, request)
	require.NoError(t, err)

	happening := dbo4calendarius.NewHappeningEntry(rsSpace, created.HappeningID)
	require.NoError(t, db.Get(ctx, happening.Record))
	slot := happening.Data.Slots["0"]
	require.NotNil(t, slot)
	assert.Equal(t, dbo4calendarius.HappeningKindAvailability, happening.Data.Kind)
	assert.Equal(t, "Europe/Dublin", slot.TimeZone)
	assert.Equal(t, "2026-10-01", slot.Start.Date)
	assert.Equal(t, "00:30", slot.End.Time)
	assert.Equal(t, 60, slot.DurationInMinutes)
	assert.Equal(t, []string{"mentor1"}, happening.Data.ParticipantIDs)
	assert.Equal(t, map[string]any{"purpose": "availability"}, happening.Data.Ext["commitius"])

	// The recurring brief is listed in the Calendarius Space record.
	moduleEntry := dbo4spaceus.NewSpaceModuleEntry(rsSpace, "calendarius", new(dbo4calendarius.CalendariusSpaceDbo))
	require.NoError(t, db.Get(ctx, moduleEntry.Record))
	assert.NotNil(t, moduleEntry.Data.RecurringHappenings[created.HappeningID])

	// The cross-Space listing finds it with its Space.
	listed, err := f.ListActiveRecurring(ctx, calendariusmodels.RecurringKindAvailability)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, rsSpace, listed[0].SpaceID)
	assert.Equal(t, created.HappeningID, listed[0].ID)
}

func TestRecurringSchedule_InputValidation(t *testing.T) {
	ctx := context.Background()
	f, _ := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	long := strings.Repeat("x", calendariusmodels.RecurringReasonMaxBytes+1)
	assert.ErrorIs(t, f.CancelOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", long, "r"), calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, f.CancelHappening(ctx, rsUser, rsSpace, created.HappeningID, long, "r"), calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, f.CancelOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "", "2026-10-22", "", "r"), calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, f.CancelOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "", "", "r"), calendariusmodels.ErrInvalidRecurringRequest)
	assert.ErrorIs(t, f.RescheduleOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "", "", time.Now(), "r"), calendariusmodels.ErrInvalidRecurringRequest)
	_, err = f.CreateRecurringHappening(ctx, rsUser, rsSpace, calendariusmodels.CreateRecurringHappeningRequest{})
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)

	// Clearing participants deletes the field; an unchanged list is a no-op.
	require.NoError(t, f.SetParticipants(ctx, rsUser, rsSpace, created.HappeningID, nil, "p1"))
	require.NoError(t, f.SetParticipants(ctx, rsUser, rsSpace, created.HappeningID, nil, "p2"))
	got, err := f.GetRecurring(ctx, rsSpace, created.HappeningID)
	require.NoError(t, err)
	assert.Empty(t, got.Participants)
}

func TestRecurringSchedule_SingleHappeningIsNotRecurring(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	dbo := &dbo4calendarius.HappeningDbo{}
	dbo.Type = dbo4calendarius.HappeningTypeSingle
	dbo.Title = "One-off"
	dbo.Dates = []string{"2026-10-22"}
	dbo.Status = dbo4calendarius.HappeningStatusActive
	dbo.UserIDs = []string{rsUser}
	dbo.RelatedIDs = []string{"-"}
	dbo.Slots = map[string]*dbo4calendarius.HappeningSlot{"0": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2026-10-22", Time: "10:00"}, End: dbo4calendarius.DateTime{Time: "11:00"}},
		Repeats: dbo4calendarius.RepeatPeriodOnce,
	}}}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(rsSpace, "single"), dbo))
	}))
	err := f.CancelOccurrence(ctx, rsUser, rsSpace, "single", "0", "2026-10-22", "", "r")
	assert.ErrorIs(t, err, contract4calendarius.ErrRecurringHappeningNotFound)
}

func TestRecurringSchedule_CorruptStoredZone(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	happening := dbo4calendarius.NewHappeningEntry(rsSpace, created.HappeningID)
	require.NoError(t, db.Get(ctx, happening.Record))
	happening.Data.Slots["0"].TimeZone = "Mars/Olympus"
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, happening.Record)
	}))
	err = f.CancelOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", "", "r")
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	_, err = f.ExpandOccurrences(ctx, rsSpace, created.HappeningID, "", time.Now(), time.Now().Add(time.Hour))
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
}

func TestRecurringSchedule_CorruptDayRecord(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	day := dbo4calendarius.NewCalendarDayEntry(rsSpace, "2026-10-22")
	day.Data.HappeningIDs = []string{created.HappeningID}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{created.HappeningID: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"0": {Adjustment: &dbo4calendarius.HappeningSlot{
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "9"}}},
		}}},
	}}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, day.Record)
	}))
	from := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	_, err = f.ExpandOccurrences(ctx, rsSpace, created.HappeningID, "", from, from.AddDate(0, 0, 7))
	assert.Error(t, err)
}

type recurringDaysFailDB struct {
	dal.DB
}

func (recurringDaysFailDB) GetMulti(context.Context, []dalrecord.Record) error {
	return errors.New("simulated get multi error")
}

func TestRecurringFacade_ExpandOccurrences_DayLoadError(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	from := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	_, err = NewRecurringFacade(recurringDaysFailDB{DB: db}).ExpandOccurrences(ctx, rsSpace, created.HappeningID, "", from, from.AddDate(0, 0, 7))
	assert.ErrorContains(t, err, "simulated get multi error")
}

func TestCalendariusHappeningLocation(t *testing.T) {
	for name, key := range map[string]*dalrecord.Key{
		"nil":          nil,
		"root":         dalrecord.NewKeyWithID(dbo4calendarius.DaysCollection, "x"),
		"other module": dbo4spaceus.NewSpaceModuleItemKey("s", "eventus", "happenings", "h"),
	} {
		if _, _, ok := calendariusHappeningLocation(key); ok {
			t.Errorf("%s: must be rejected", name)
		}
	}
	space, id, ok := calendariusHappeningLocation(dalrecord.NewKeyWithID("happenings", "spaces/s1/ext/calendarius/happenings/h1"))
	if !ok || space != "s1" || id != "h1" {
		t.Fatalf("full-path key = %q %q %v", space, id, ok)
	}
}

func TestRecurringScheduleDbo_ExtensionsDecoded(t *testing.T) {
	request := facade4calendariustest.ConformanceRecurringRequest("x")
	request.Extensions = map[string]json.RawMessage{"a": json.RawMessage(`{"n":1}`)}
	dbo := recurringScheduleDbo("u", request)
	assert.Equal(t, map[string]any{"n": float64(1)}, dbo.Ext["a"])
	request.Extensions = nil
	assert.Nil(t, recurringScheduleDbo("u", request).Ext)
}

// recurringFailTx fails Get for keys of one collection and/or every Set.
type recurringFailTx struct {
	dal.ReadwriteTransaction
	failGetCollection string
	failSet           bool
	failDelete        bool
	corruptDay        bool
	// failSetID and failDeleteID fail only the writes of the record with
	// that ID (e.g. one day record's date).
	failSetID, failDeleteID string
}

func (tx recurringFailTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	if tx.failDelete || (tx.failDeleteID != "" && fmt.Sprint(key.ID) == tx.failDeleteID) {
		return errors.New("simulated delete error")
	}
	return tx.ReadwriteTransaction.Delete(ctx, key)
}

func (tx recurringFailTx) Get(ctx context.Context, r dalrecord.Record) error {
	if r.Key().Collection() == tx.failGetCollection {
		return errors.New("simulated get error")
	}
	err := tx.ReadwriteTransaction.Get(ctx, r)
	if day, ok := r.Data().(*dbo4calendarius.CalendarDayDbo); ok && tx.corruptDay {
		day.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{"other": nil}
	}
	return err
}

func (tx recurringFailTx) Set(ctx context.Context, r dalrecord.Record) error {
	if tx.failSet || (tx.failSetID != "" && fmt.Sprint(r.Key().ID) == tx.failSetID) {
		return errors.New("simulated set error")
	}
	return tx.ReadwriteTransaction.Set(ctx, r)
}

func TestRecurringSchedule_TransactionErrors(t *testing.T) {
	ctx := context.Background()
	f, db := newRecurringScheduleTestFacade(t)
	created, err := f.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("c"))
	require.NoError(t, err)
	failing := func(tx recurringFailTx) *RecurringScheduleFacade {
		return NewRecurringScheduleFacade(financialOccurrenceMockTxDB{DB: db, txWrapper: func(inner dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			tx.ReadwriteTransaction = inner
			return tx
		}})
	}
	moved := time.Date(2026, time.October, 22, 10, 0, 0, 0, time.UTC)

	byHappenings := failing(recurringFailTx{failGetCollection: "happenings"})
	_, err = byHappenings.CreateRecurringHappening(ctx, rsUser, rsSpace, facade4calendariustest.ConformanceRecurringRequest("other"))
	assert.ErrorContains(t, err, "simulated get error")

	byDays := failing(recurringFailTx{failGetCollection: dbo4calendarius.DaysCollection})
	assert.ErrorContains(t, byDays.CancelOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", "", "r"), "simulated get error")
	assert.ErrorContains(t, byDays.RescheduleOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", moved, "r"), "simulated get error")

	bySet := failing(recurringFailTx{failSet: true})
	assert.ErrorContains(t, bySet.RescheduleOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", moved, "r"), "simulated set error")

	// A corrupt adjustment of another happening on that day blocks the write.
	corrupt := failing(recurringFailTx{corruptDay: true})
	assert.ErrorContains(t, corrupt.RescheduleOccurrence(ctx, rsUser, rsSpace, created.HappeningID, "0", "2026-10-22", moved, "r"), "not valid")
}

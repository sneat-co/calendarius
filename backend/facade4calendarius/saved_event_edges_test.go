package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/require"
)

var errSavedEventTestStorage = errors.New("synthetic storage failure")

type savedEventAuditDB struct {
	dal.DB
	gets             []string
	readwrites       int
	failGet          string
	failInsert       string
	invalidCreatedAt time.Time
}

type savedEventAuditRead struct {
	dal.ReadTransaction
	audit *savedEventAuditDB
}

func (tx savedEventAuditRead) Get(ctx context.Context, item record.Record) error {
	collection := item.Key().Collection()
	tx.audit.gets = append(tx.audit.gets, collection)
	if collection == tx.audit.failGet {
		return errSavedEventTestStorage
	}
	return tx.audit.getWithInvalidCreatedAt(ctx, tx.ReadTransaction, item)
}

func (tx savedEventAuditRead) GetMulti(ctx context.Context, items []record.Record) error {
	for _, item := range items {
		tx.audit.gets = append(tx.audit.gets, item.Key().Collection())
	}
	return tx.ReadTransaction.GetMulti(ctx, items)
}

func (tx savedEventAuditRead) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return nil, errors.New("setup and preview must use keyed reads")
}

func (db *savedEventAuditDB) RunReadonlyTransaction(ctx context.Context, worker dal.ROTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return worker(ctx, savedEventAuditRead{ReadTransaction: tx, audit: db})
	}, options...)
}

type savedEventAuditWrite struct {
	dal.ReadwriteTransaction
	audit *savedEventAuditDB
}

func (tx savedEventAuditWrite) Get(ctx context.Context, item record.Record) error {
	return tx.audit.getWithInvalidCreatedAt(ctx, tx.ReadwriteTransaction, item)
}

func (db *savedEventAuditDB) getWithInvalidCreatedAt(ctx context.Context, getter dal.Getter, item record.Record) error {
	if err := getter.Get(ctx, item); err != nil {
		return err
	}
	if event, ok := item.Data().(*dbo4calendarius.HappeningDbo); ok && !db.invalidCreatedAt.IsZero() {
		event.CreatedAt = db.invalidCreatedAt
	}
	return nil
}

func (tx savedEventAuditWrite) Insert(ctx context.Context, item record.Record, options ...dal.InsertOption) error {
	if item.Key().Collection() == tx.audit.failInsert {
		return errSavedEventTestStorage
	}
	return tx.ReadwriteTransaction.Insert(ctx, item, options...)
}

func (db *savedEventAuditDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	db.readwrites++
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, savedEventAuditWrite{ReadwriteTransaction: tx, audit: db})
	}, options...)
}

func TestSavedEventSetupDisplayUsesOnlyKeyedReads(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	audit := &savedEventAuditDB{DB: f.db}
	f.ctx = facade.NewContextWithUserID(facade.WithSneatDB(f.ctx, audit), pricesTestUserID)
	_, err = f.open(true)
	require.NoError(t, err)
	require.Equal(t, []string{"spaces", const4calendarius.HappeningsCollection, dbo4calendarius.DaysCollection}, audit.gets)
	require.Zero(t, audit.readwrites)
	audit.gets = nil
	_, err = GetSavedEventCommitment(f.ctx, f.key, f.access)
	require.NoError(t, err)
	require.Equal(t, []string{"spaces", const4calendarius.HappeningsCollection, dbo4calendarius.DaysCollection}, audit.gets)
	require.Zero(t, audit.readwrites)

	for _, collection := range []string{const4calendarius.HappeningsCollection, dbo4calendarius.DaysCollection} {
		audit.failGet = collection
		_, err = f.open(false)
		require.ErrorIs(t, err, errSavedEventTestStorage)
	}
}

func TestSavedEventSetupRollsBackWhenFinalReceiptFails(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	audit := &savedEventAuditDB{DB: f.db, failInsert: receipts4spaceus.Collection}
	f.ctx = facade.NewContextWithUserID(facade.WithSneatDB(f.ctx, audit), pricesTestUserID)
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, errSavedEventTestStorage)
	stored := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, stored.Record))
	require.Empty(t, stored.Data.Prices)
	require.Zero(t, stored.Data.PriceRevision)
	require.False(t, savedEventHasParticipant(stored.Data, pricesTestContactID))
	require.True(t, record.IsNotFound(f.db.Get(f.ctx, dbo4calendarius.NewHappeningPriceRevisionRecord(f.key.SpaceID, f.key.EventID, 1, nil))))
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)

	audit.failInsert = ""
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
}

func TestSavedEventSetupRetriesExpiredReceiptWithCurrentRights(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	request.Review.ExpiresAt = time.Now().Add(-time.Minute).UTC()
	seedSavedEventTestReceipt(t, f, request, f.key.EventID)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Status = dbo4calendarius.HappeningStatusArchived })
	result, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	require.True(t, result.AlreadyApplied)
	require.Zero(t, f.access.memberValidationCalls)
	f.access.contactsDenied = true
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	f.access.contactsDenied = false
	request.RequestID = savedEventTestOtherID
	seedSavedEventTestReceipt(t, f, request, "different-event-id")
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
}

func seedSavedEventTestReceipt(t *testing.T, f savedEventFixture, request dto4calendarius.SaveSavedEventSetupRequest, resultID string) {
	t.Helper()
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		space := dal4spaceus.NewSpaceWorkerParams(f.ctx.User(), f.key.SpaceID)
		pending, _, err := receipts4spaceus.Begin(ctx, tx, space, receipts4spaceus.Change{
			ExtID: const4calendarius.ExtensionID, Tool: savedEventSetupTool, RequestID: request.RequestID, Content: request,
		})
		if err != nil {
			return err
		}
		return pending.Save(ctx, tx, resultID)
	}))
}

func TestSavedEventSetupRejectsBadSaveRequests(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	for _, edit := range []func(*dto4calendarius.SaveSavedEventSetupRequest){
		func(r *dto4calendarius.SaveSavedEventSetupRequest) { r.EventID = "other/event" },
		func(r *dto4calendarius.SaveSavedEventSetupRequest) { r.RequestID = "" },
		func(r *dto4calendarius.SaveSavedEventSetupRequest) { r.ExpectedCost, r.ContactIDs = nil, nil },
		func(r *dto4calendarius.SaveSavedEventSetupRequest) { r.ContactIDs = []string{"dup", "dup"} },
		func(r *dto4calendarius.SaveSavedEventSetupRequest) { r.ExpectedCost.Currency = "JPY" },
	} {
		request := f.request(t)
		edit(&request)
		_, err := SaveSavedEventSetup(f.ctx, request, f.access)
		require.ErrorIs(t, err, facade.ErrBadRequest)
	}
	_, err := SaveSavedEventSetup(f.ctx, f.request(t), nil)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
}

func TestSavedEventSetupEnforcesSpaceAndCreator(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	outsider := facade.NewContextWithUserID(f.ctx, "outside")
	_, err := SaveSavedEventSetup(outsider, request, f.access)
	require.Error(t, err)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.CreatedBy = "different-owner" })
	_, err = f.open(false)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)

	space := dbo4spaceus.NewSpaceEntry(f.key.SpaceID)
	require.NoError(t, f.db.Get(f.ctx, space.Record))
	space.Data.Status = dbmodels.StatusArchived
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }))
	_, err = f.open(false)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	space.Data.Status = dbmodels.StatusActive
	space.Data.InviteGate = "gated"
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }))
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
}

func TestSavedEventSetupFailsClosedWhenSelectedContactDisappears(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	contact := dal4contactus.NewContactRecord(f.key.SpaceID, pricesTestContactID)
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Delete(ctx, contact.Key()) }))
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.Error(t, err)
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
}

func TestSavedEventSetupRejectsUnencodableStoredSnapshot(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	invalidCreatedAt := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	audit := &savedEventAuditDB{DB: f.db, invalidCreatedAt: invalidCreatedAt}
	f.ctx = facade.NewContextWithUserID(facade.WithSneatDB(f.ctx, audit), pricesTestUserID)
	f.access.proof.CreatedAt = invalidCreatedAt
	_, err := f.open(false)
	require.ErrorContains(t, err, "encode saved event snapshot")
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorContains(t, err, "encode saved event snapshot")
}

func TestSavedEventSetupRequiresOriginalProofAndReadAccess(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	request.CreateToken = "invalid token"
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = GetSavedEventCommitment(f.ctx, f.key, nil)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	invalid := f.key
	invalid.SpaceID = ""
	_, err = GetSavedEventCommitment(f.ctx, invalid, f.access)
	require.Error(t, err)
	errDB := errors.New("synthetic database unavailable")
	broken := facade.NewContextWithUserID(facade.WithSneatDBProvider(f.ctx, func(context.Context) (dal.DB, error) {
		return nil, errDB
	}), pricesTestUserID)
	_, err = GetSavedEventCommitment(broken, f.key, f.access)
	require.ErrorIs(t, err, errDB)

	stored := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, stored.Record))
	created := dto4calendarius.CreateHappeningResponse{ID: f.key.EventID, Dbo: *stored.Data}
	_, err = NewSavedEventCreateProof(f.key.SpaceID, "", created)
	require.ErrorIs(t, err, facade.ErrBadRequest)
	created.ID = "."
	_, err = NewSavedEventCreateProof(f.key.SpaceID, savedEventTestCreateID, created)
	require.ErrorIs(t, err, facade.ErrBadRequest)
}

func TestSavedEventSetupSupportsPeopleOnlyAndRejectsChangedPriceShape(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	request.ExpectedCost = nil
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	_, err = GetSavedEventCommitment(f.ctx, f.key, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)

	request = f.request(t)
	request.RequestID = savedEventTestOtherID
	request.ContactIDs = nil
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Prices[0].ExpenseQuantity = 2 })
	_, err = GetSavedEventCommitment(f.ctx, f.key, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
}

func TestSavedEventSetupScheduleValidation(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	stored := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, stored.Record))
	event := *stored.Data
	event.Slots = nil
	_, err := savedEventScheduleOf(&event)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
	event.Slots = map[string]*dbo4calendarius.HappeningSlot{"s1": nil}
	_, err = savedEventScheduleOf(&event)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)

	for _, edit := range []func(*dbo4calendarius.HappeningSlotTiming){
		func(timing *dbo4calendarius.HappeningSlotTiming) { timing.TimeZone = "Local" },
		func(timing *dbo4calendarius.HappeningSlotTiming) { timing.TimeZone = "Unknown/Time_Zone" },
		func(timing *dbo4calendarius.HappeningSlotTiming) { timing.Start.Date = "1899-12-29" },
		func(timing *dbo4calendarius.HappeningSlotTiming) { timing.End.Time = timing.Start.Time },
	} {
		timing := savedEventTestTiming()
		edit(&timing)
		require.False(t, validSavedEventScheduleTiming(timing))
	}
	timing := savedEventTestTiming()
	timing.Start.Time, timing.End.Time = "22:00", "01:00"
	require.True(t, validSavedEventScheduleTiming(timing))
}

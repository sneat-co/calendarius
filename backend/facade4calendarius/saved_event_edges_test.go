package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/dalgo/recordset"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
	"github.com/strongo/decimal"
)

var errSavedEventTestStorage = errors.New("synthetic storage failure")

type savedEventAuditDB struct {
	dal.DB
	gets             []string
	writes           []string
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
	wrote bool
}

func (tx *savedEventAuditWrite) Get(ctx context.Context, item record.Record) error {
	if tx.wrote {
		return sneatcoretesting.ErrReadAfterWriteInTransaction
	}
	tx.audit.gets = append(tx.audit.gets, item.Key().Collection())
	if item.Key().Collection() == tx.audit.failGet {
		return errSavedEventTestStorage
	}
	return tx.audit.getWithInvalidCreatedAt(ctx, tx.ReadwriteTransaction, item)
}

func (tx *savedEventAuditWrite) GetMulti(ctx context.Context, items []record.Record) error {
	if tx.wrote {
		return sneatcoretesting.ErrReadAfterWriteInTransaction
	}
	for _, item := range items {
		tx.audit.gets = append(tx.audit.gets, item.Key().Collection())
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, items)
}

func (tx *savedEventAuditWrite) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return nil, errors.New("saved-event operations must use keyed reads")
}

func (tx *savedEventAuditWrite) ExecuteQueryToRecordsetReader(context.Context, dal.Query, ...recordset.Option) (dal.RecordsetReader, error) {
	return nil, errors.New("saved-event operations must use keyed reads")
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

func (tx *savedEventAuditWrite) Insert(ctx context.Context, item record.Record, options ...dal.InsertOption) error {
	tx.markWrite(item.Key())
	if item.Key().Collection() == tx.audit.failInsert {
		return errSavedEventTestStorage
	}
	return tx.ReadwriteTransaction.Insert(ctx, item, options...)
}

func (tx *savedEventAuditWrite) Update(ctx context.Context, key *record.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.markWrite(key)
	return tx.ReadwriteTransaction.Update(ctx, key, updates, preconditions...)
}

func (tx *savedEventAuditWrite) Set(ctx context.Context, item record.Record) error {
	tx.markWrite(item.Key())
	return tx.ReadwriteTransaction.Set(ctx, item)
}

func (tx *savedEventAuditWrite) markWrite(key *record.Key) {
	tx.wrote = true
	tx.audit.writes = append(tx.audit.writes, key.Collection())
}

func (db *savedEventAuditDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, &savedEventAuditWrite{ReadwriteTransaction: tx, audit: db})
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
	require.Empty(t, audit.writes)
	audit.gets = nil
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.NoError(t, err)
	require.Equal(t, []string{"spaces", receipts4spaceus.Collection, const4calendarius.HappeningsCollection, dbo4calendarius.DaysCollection}, audit.gets)
	require.Empty(t, audit.writes)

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

func TestSavedEventSetupAcrossDSTFold(t *testing.T) {
	timing := dbo4calendarius.HappeningSlotTiming{
		Repeats: dbo4calendarius.RepeatPeriodOnce,
		Timing: dbo4calendarius.Timing{
			Start:    dbo4calendarius.DateTime{Date: "2026-10-25", Time: "01:30"},
			End:      dbo4calendarius.DateTime{Time: "01:30"},
			TimeZone: "Europe/Dublin", UTCOffset: "+01:00", EndUTCOffset: "+00:00",
		},
	}
	f := newSavedEventFixture(t, timing, dbo4calendarius.HappeningTypeSingle)
	setup, err := f.open(true)
	require.NoError(t, err)
	require.Equal(t, "2026-10-25", setup.LocalStartDate)
	require.True(t, setup.CanAddExpectedCost)
	require.Len(t, setup.Participants, 1)
	result, err := SaveSavedEventSetup(f.ctx, f.request(t), f.access)
	require.NoError(t, err)
	require.Equal(t, f.key.EventID, result.EventID)
}

func TestValidSavedEventScheduleTiming(t *testing.T) {
	for _, test := range []struct {
		name, date, start, startOffset, endDate, end, endOffset string
		valid                                                   bool
	}{
		{name: "legacy overnight", date: "2026-10-24", start: "23:00", end: "02:00", valid: true},
		{name: "explicit overnight", date: "2026-10-24", start: "23:00", startOffset: "+01:00", endDate: "2026-10-25", end: "02:00", endOffset: "+00:00", valid: true},
		{name: "explicit end stays on the start date", date: "2026-10-24", start: "23:00", startOffset: "+01:00", end: "02:00", endOffset: "+01:00"},
		{name: "wall clock runs backward during the fold", date: "2026-10-25", start: "01:45", startOffset: "+01:00", end: "01:15", endOffset: "+00:00", valid: true},
		{name: "the later fold instant cannot start before the earlier instant", date: "2026-10-25", start: "01:30", startOffset: "+00:00", end: "01:30", endOffset: "+01:00"},
		{name: "legacy fold chooses the earlier instant", date: "2026-10-25", start: "01:30", end: "01:30", endOffset: "+00:00", valid: true},
		{name: "legacy start in spring gap", date: "2026-03-29", start: "01:15", end: "03:00"},
		{name: "explicit end in spring gap", date: "2026-03-29", start: "00:30", startOffset: "+00:00", end: "01:15", endOffset: "+01:00"},
		{name: "well-formed offset disagrees with zone", date: "2026-10-24", start: "11:00", startOffset: "+00:00", end: "12:00", endOffset: "+01:00"},
		{name: "malformed offset", date: "2026-10-24", start: "11:00", startOffset: "+00:60", end: "12:00", endOffset: "+01:00"},
		{name: "unparseable offset", date: "2026-10-24", start: "11:00", startOffset: "summer", end: "12:00", endOffset: "+01:00"},
		{name: "invalid date", date: "2026-02-29", start: "11:00", end: "12:00"},
		{name: "negative zero offset", date: "2026-10-25", start: "02:00", startOffset: "-00:00", end: "03:00", endOffset: "+00:00", valid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			timing := dbo4calendarius.HappeningSlotTiming{
				Repeats: dbo4calendarius.RepeatPeriodOnce,
				Timing: dbo4calendarius.Timing{
					Start:    dbo4calendarius.DateTime{Date: test.date, Time: test.start},
					End:      dbo4calendarius.DateTime{Date: test.endDate, Time: test.end},
					TimeZone: "Europe/Dublin", UTCOffset: test.startOffset, EndUTCOffset: test.endOffset,
				},
			}
			require.Equal(t, test.valid, validSavedEventScheduleTiming(timing))
		})
	}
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
		func(r *dto4calendarius.SaveSavedEventSetupRequest) { r.ContactIDs = []string{"invalid-contact"} },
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
	_, err = GetSavedEventSetup(f.ctx, dto4calendarius.SavedEventSetupRequest{SavedEventKey: f.key}, nil)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	invalid := f.key
	invalid.SpaceID = ""
	_, err = GetSavedEventSetup(f.ctx, dto4calendarius.SavedEventSetupRequest{SavedEventKey: invalid}, f.access)
	require.Error(t, err)
	errDB := errors.New("synthetic database unavailable")
	broken := facade.NewContextWithUserID(facade.WithSneatDBProvider(f.ctx, func(context.Context) (dal.DB, error) {
		return nil, errDB
	}), pricesTestUserID)
	_, err = GetSavedEventSetup(broken, dto4calendarius.SavedEventSetupRequest{SavedEventKey: f.key}, f.access)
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
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)

	request = f.request(t)
	request.RequestID = savedEventTestOtherID
	request.ContactIDs = nil
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Prices[0].ExpenseQuantity = 2 })
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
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

func TestSavedEventSetupReadsBeforeAllWritesAndNormalizesSelection(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	const secondContactID = "another_contact"
	f.access.members = append(f.access.members, dto4calendarius.SavedEventMember{ContactID: secondContactID, DisplayName: "Second contact"})
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dal4contactus.NewContactRecord(f.key.SpaceID, secondContactID))
	}))
	request := f.request(t)
	request.ContactIDs = []string{pricesTestContactID, secondContactID}
	audit := &savedEventAuditDB{DB: f.db}
	f.ctx = facade.NewContextWithUserID(facade.WithSneatDB(f.ctx, audit), pricesTestUserID)
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	require.Equal(t, []string{secondContactID, pricesTestContactID}, f.access.verifiedContacts)
	require.Equal(t, []string{dbo4calendarius.PriceRevisionsCollection, const4calendarius.HappeningsCollection, receipts4spaceus.Collection}, audit.writes)
	stored := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, stored.Record))
	require.True(t, savedEventHasParticipant(stored.Data, pricesTestContactID))
	require.True(t, savedEventHasParticipant(stored.Data, secondContactID))
	require.True(t, savedEventHasParticipant(stored.Data, savedEventHiddenMember))
}

func TestSavedEventSetupRechecksExpiryAfterMemberReads(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	currentTime := request.Review.ExpiresAt.Add(-time.Millisecond)
	f.access.onMemberValidation = func() { currentTime = request.Review.ExpiresAt }
	audit := &savedEventAuditDB{DB: f.db}
	f.ctx = facade.NewContextWithUserID(facade.WithSneatDB(f.ctx, audit), pricesTestUserID)
	_, err := executeSavedEventSetup(f.ctx, request, f.access, true, func() time.Time { return currentTime })
	require.ErrorIs(t, err, facade.ErrConflict)
	require.Equal(t, 1, f.access.memberValidationCalls)
	require.Empty(t, audit.writes)
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
}

func TestSavedEventSetupLosesAccessOnTransactionRetry(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	before := f.access.authorizationCalls
	f.access.onMemberValidation = func() {
		// Use the original context to commit independently after this attempt
		// has read the event. The strict memory store retries the conflict.
		f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Title = "Concurrent change" })
		f.access.contactsDenied = true
	}
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	require.Equal(t, before+2, f.access.authorizationCalls)
	require.Equal(t, 1, f.access.memberValidationCalls)
	stored := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, stored.Record))
	require.Equal(t, "Concurrent change", stored.Data.Title)
	require.Empty(t, stored.Data.Prices)
	require.False(t, savedEventHasParticipant(stored.Data, pricesTestContactID))
	f.access.contactsDenied = false
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
}

func TestSavedEventPreviewRequiresMatchingEstimateReceipt(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	// The ordinary editor can produce the same single1 price. Its history
	// cannot establish that the assistant's optional estimate was saved.
	require.NoError(t, SetHappeningPrices(f.ctx, dto4calendarius.HappeningPricesRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{SpaceRequest: f.key.SpaceRequest, HappeningID: f.key.EventID, HappeningType: dbo4calendarius.HappeningTypeSingle},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{Prices: []*dbo4calendarius.HappeningPrice{{
			Term:   dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1},
			Amount: money.NewAmount(money.CurrencyCode(request.ExpectedCost.Currency), decimal.Decimal64p2(request.ExpectedCost.AmountMinor)), ExpenseQuantity: 1,
		}}},
	}))
	_, err := GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
}

func TestSavedEventPreviewWithholdsChangedSchedulePriceAndUnauthorizedReader(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	const otherUser = "another-family-user"
	space := dbo4spaceus.NewSpaceEntry(f.key.SpaceID)
	require.NoError(t, f.db.Get(f.ctx, space.Record))
	space.Data.UserIDs = append(space.Data.UserIDs, otherUser)
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}))
	_, err = GetSavedEventCommitment(facade.NewContextWithUserID(f.ctx, otherUser), request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
	f.access.contactsDenied = true
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	f.access.contactsDenied = false

	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.PriceRevision++ })
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) {
		event.PriceRevision = 1
		event.Slots["s1"].Start.Date = "2027-01-13"
	})
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Status = dbo4calendarius.HappeningStatusArchived })
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
}

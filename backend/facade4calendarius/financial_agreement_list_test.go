package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
)

func TestListFinancialAgreementsTargetsHappeningAndPaginatesAllCoverage(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest(12000)); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	request := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	if _, err := newTestFinancialAgreementService(db).Save(ctx, pricesTestUserID, request); err != nil {
		t.Fatal(err)
	}
	var base dbo4calendarius.FinancialAgreementDbo
	if err := db.Get(ctx, record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, request.AgreementID), &base)); err != nil {
		t.Fatal(err)
	}
	ended, future, other := base, base, base
	ended.EffectiveFromISO, ended.EffectiveToISO = "2020-01-01", "2020-12-31"
	future.EffectiveFromISO, future.EffectiveToISO = "2035-01-01", ""
	other.HappeningID = "other-happening"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for id, value := range map[string]*dbo4calendarius.FinancialAgreementDbo{"agreement-ended": &ended, "agreement-future": &future, "agreement-other": &other} {
			if err := tx.Insert(ctx, record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, id), value)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	service := NewFinancialAgreementService(db)
	query := calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, PageSize: 2}
	first, err := service.List(ctx, pricesTestUserID, query)
	if err != nil || len(first.Agreements) != 2 || !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first page=%+v err=%v", first, err)
	}
	query.Cursor = first.NextCursor
	second, err := service.List(ctx, pricesTestUserID, query)
	if err != nil || len(second.Agreements) != 1 || second.HasMore {
		t.Fatalf("second page=%+v err=%v", second, err)
	}
	all := append(append([]calendariusmodels.FinancialAgreementFact{}, first.Agreements...), second.Agreements...)
	if len(all) != 3 {
		t.Fatalf("targeted agreements=%+v", all)
	}
	for _, agreement := range all {
		if agreement.HappeningID != pricesTestHappeningID {
			t.Fatalf("other happening leaked: %+v", agreement)
		}
	}
	if _, err = service.List(ctx, "removed-user", calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, PageSize: 10}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember error=%v", err)
	}
	otherSpace := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID("otherspace"))
	otherSpace.Data.Type, otherSpace.Data.Status, otherSpace.Data.Title = coretypes.SpaceTypeGroup, dbmodels.StatusActive, "Other"
	otherSpace.Data.UserIDs = []string{"other-user"}
	otherSpace.Data.CreatedAt, otherSpace.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	otherSpace.Data.CreatedBy, otherSpace.Data.UpdatedBy, otherSpace.Data.Version = "other-user", "other-user", 1
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Insert(ctx, otherSpace.Record) }); err != nil {
		t.Fatal(err)
	}
	if _, err = service.List(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: "otherspace", HappeningID: pricesTestHappeningID, PageSize: 10}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("other Space error=%v", err)
	}
}

func TestFinancialAgreementService_List_Validation(t *testing.T) {
	service := NewFinancialAgreementService(sneatcoretesting.NewMemoryDB())

	// Unauthorized
	_, err := service.List(context.Background(), "", calendariusmodels.FinancialAgreementListRequest{})
	assert.True(t, errors.Is(err, facade.ErrUnauthorized))

	// Invalid request
	_, err = service.List(context.Background(), "user1", calendariusmodels.FinancialAgreementListRequest{})
	assert.Error(t, err)
}

type customQueryDB struct {
	dal.DB
	records []record.Record
	err     error
}

func (db customQueryDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, customQueryTx{ReadwriteTransaction: tx, records: db.records, err: db.err})
	}, options...)
}

type customQueryTx struct {
	dal.ReadwriteTransaction
	records []record.Record
	err     error
}

func (tx customQueryTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	if tx.err != nil {
		return nil, tx.err
	}
	if tx.records != nil {
		return dal.NewRecordsReader(tx.records), nil
	}
	return tx.ReadwriteTransaction.ExecuteQueryToRecordsReader(ctx, query)
}

func TestFinancialAgreementService_List_QueryFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	queryErr := errors.New("simulated query failure")
	service := NewFinancialAgreementService(customQueryDB{DB: db, err: queryErr})
	req := calendariusmodels.FinancialAgreementListRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		HappeningID:  pricesTestHappeningID,
		PageSize:     10,
	}
	_, err := service.List(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "list financial agreements")
}

func TestFinancialAgreementService_List_ExceedsMaxTargeted(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	records := make([]record.Record, maxTargetedFinancialAgreements+1)
	for i := range records {
		records[i] = record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, "agr"), &dbo4calendarius.FinancialAgreementDbo{})
	}
	service := NewFinancialAgreementService(customQueryDB{DB: db, records: records})
	req := calendariusmodels.FinancialAgreementListRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		HappeningID:  pricesTestHappeningID,
		PageSize:     10,
	}
	res, err := service.List(ctx, pricesTestUserID, req)
	assert.NoError(t, err)
	assert.False(t, res.SnapshotConsistent)
	assert.Equal(t, "query_limit", res.IncompleteReason)
}

func TestFinancialAgreementService_List_InvalidRecordID(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	// Record with integer ID instead of string ID
	rec := record.NewRecordWithData(record.NewKeyWithID(dbo4calendarius.FinancialAgreementsCollection, 123), &dbo4calendarius.FinancialAgreementDbo{})
	service := NewFinancialAgreementService(customQueryDB{DB: db, records: []record.Record{rec}})
	req := calendariusmodels.FinancialAgreementListRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		HappeningID:  pricesTestHappeningID,
		PageSize:     10,
	}
	_, err := service.List(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "financial agreement has invalid ID")
}

func TestFinancialAgreementService_List_EscapedQueryScope(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	// Record has mismatched happening ID
	escaped := &dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: string(pricesTestSpaceID),
			HappeningID:  "different-happening-id",
		},
	}
	rec := record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, "agr1"), escaped)
	service := NewFinancialAgreementService(customQueryDB{DB: db, records: []record.Record{rec}})
	req := calendariusmodels.FinancialAgreementListRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		HappeningID:  pricesTestHappeningID,
		PageSize:     10,
	}
	_, err := service.List(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "financial agreement escaped targeted query scope")
}

func TestFinancialAgreementService_List_InvalidPersistedFact(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	// Record has invalid State
	invalidFact := &dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: string(pricesTestSpaceID),
			HappeningID:  pricesTestHappeningID,
			State:        "invalid_state",
		},
	}
	rec := record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, "agr1"), invalidFact)
	service := NewFinancialAgreementService(customQueryDB{DB: db, records: []record.Record{rec}})
	req := calendariusmodels.FinancialAgreementListRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		HappeningID:  pricesTestHappeningID,
		PageSize:     10,
	}
	_, err := service.List(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid persisted financial agreement")
}

func TestFinancialAgreementService_List_CursorErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest(12000)); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	saveReq := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	service := newTestFinancialAgreementService(db)
	if _, err := service.Save(ctx, pricesTestUserID, saveReq); err != nil {
		t.Fatal(err)
	}

	baseReq := calendariusmodels.FinancialAgreementListRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		HappeningID:  pricesTestHappeningID,
		PageSize:     10,
	}

	// 1. Invalid base64 cursor
	req := baseReq
	req.Cursor = "not-base64-!!!"
	_, err := service.List(ctx, pricesTestUserID, req)
	assert.True(t, errors.Is(err, ErrFinancialAgreementListCursor))

	// 2. Cursor with offset < 1 (e.g. offset 0)
	req = baseReq
	req.Cursor = encodeFinancialAgreementListCursor(baseReq, 0, "dummy-digest")
	_, err = service.List(ctx, pricesTestUserID, req)
	assert.True(t, errors.Is(err, ErrFinancialAgreementListCursor))

	// 3. Cursor with mismatch digest
	req = baseReq
	req.Cursor = encodeFinancialAgreementListCursor(baseReq, 1, "wrong-digest")
	_, err = service.List(ctx, pricesTestUserID, req)
	assert.True(t, errors.Is(err, ErrFinancialAgreementListCursor))

	// 4. Cursor with offset > len(all)
	first, err := service.List(ctx, pricesTestUserID, baseReq)
	assert.NoError(t, err)
	assert.Len(t, first.Agreements, 1)

	payload, _ := json.Marshal(first.Agreements)
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	req = baseReq
	req.Cursor = encodeFinancialAgreementListCursor(baseReq, 999, digest)
	_, err = service.List(ctx, pricesTestUserID, req)
	assert.True(t, errors.Is(err, ErrFinancialAgreementListCursor))
}

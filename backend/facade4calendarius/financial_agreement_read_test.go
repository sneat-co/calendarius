package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
)

func TestFinancialAgreementReadRequest_Validate(t *testing.T) {
	t.Run("empty_space_id", func(t *testing.T) {
		req := FinancialAgreementReadRequest{
			OwnerSpaceID: "",
			AgreementID:  "agr1",
			HistoryLimit: 10,
		}
		assert.Error(t, req.Validate())
	})

	t.Run("history_limit_zero", func(t *testing.T) {
		req := FinancialAgreementReadRequest{
			OwnerSpaceID: string(pricesTestSpaceID),
			AgreementID:  "agr1",
			HistoryLimit: 0,
		}
		assert.Error(t, req.Validate())
	})

	t.Run("history_limit_too_large", func(t *testing.T) {
		req := FinancialAgreementReadRequest{
			OwnerSpaceID: string(pricesTestSpaceID),
			AgreementID:  "agr1",
			HistoryLimit: MaxFinancialAgreementHistory + 1,
		}
		assert.Error(t, req.Validate())
	})

	t.Run("before_revision_negative", func(t *testing.T) {
		req := FinancialAgreementReadRequest{
			OwnerSpaceID:   string(pricesTestSpaceID),
			AgreementID:    "agr1",
			HistoryLimit:   10,
			BeforeRevision: -1,
		}
		assert.Error(t, req.Validate())
	})

	t.Run("before_revision_too_large", func(t *testing.T) {
		req := FinancialAgreementReadRequest{
			OwnerSpaceID:   string(pricesTestSpaceID),
			AgreementID:    "agr1",
			HistoryLimit:   10,
			BeforeRevision: calendariusmodels.MaxJavaScriptSafeInteger + 1,
		}
		assert.Error(t, req.Validate())
	})

	t.Run("valid", func(t *testing.T) {
		req := FinancialAgreementReadRequest{
			OwnerSpaceID:   string(pricesTestSpaceID),
			AgreementID:    "agr1",
			HistoryLimit:   10,
			BeforeRevision: 5,
		}
		assert.NoError(t, req.Validate())
	})
}

func TestFinancialAgreementService_Read_Unauthorized(t *testing.T) {
	service := NewFinancialAgreementService(sneatcoretesting.NewMemoryDB())
	_, err := service.Read(context.Background(), "", FinancialAgreementReadRequest{})
	assert.True(t, errors.Is(err, facade.ErrUnauthorized))
}

func TestFinancialAgreementService_Read_InvalidRequest(t *testing.T) {
	service := NewFinancialAgreementService(sneatcoretesting.NewMemoryDB())
	_, err := service.Read(context.Background(), "user1", FinancialAgreementReadRequest{})
	assert.Error(t, err)
}

func TestFinancialAgreementService_Read_NotFound(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	service := NewFinancialAgreementService(db)
	req := FinancialAgreementReadRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		AgreementID:  "nonexistent",
		HistoryLimit: 10,
	}
	_, err := service.Read(ctx, pricesTestUserID, req)
	assert.True(t, errors.Is(err, ErrFinancialAgreementNotFound))
}

type failAgreementGetDB struct {
	dal.DB
	err error
}

func (db failAgreementGetDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, failAgreementGetTx{ReadwriteTransaction: tx, err: db.err})
	}, options...)
}

type failAgreementGetTx struct {
	dal.ReadwriteTransaction
	err error
}

func (tx failAgreementGetTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	for _, r := range records {
		if r.Key() != nil && r.Key().Collection() == dbo4calendarius.FinancialAgreementsCollection {
			return tx.err
		}
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

func TestFinancialAgreementService_Read_GetRecordsFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	service := NewFinancialAgreementService(failAgreementGetDB{DB: db, err: errors.New("simulated agreement get failure")})
	req := FinancialAgreementReadRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		AgreementID:  "agr1",
		HistoryLimit: 10,
	}
	_, err := service.Read(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "simulated agreement get failure")
}

func setupSavedAgreement(t *testing.T, ctx context.Context, db dal.DB) (service *FinancialAgreementService, agreementID string) {
	t.Helper()
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceReq := priceRequest(4000)
	priceReq.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceReq); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	priceID := happening.Data.Prices[0].ID
	request := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	service = newTestFinancialAgreementService(db)
	created, err := service.Save(ctx, pricesTestUserID, request)
	if err != nil || created.Revision != 1 {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	// Create revision 2
	request.OperationID, request.ExpectedRevision, request.Quantity = "operation-update", 1, 2
	updated, err := service.Save(ctx, pricesTestUserID, request)
	if err != nil || updated.Revision != 2 {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	return service, request.AgreementID
}

func TestFinancialAgreementService_Read_InvalidPersistedAgreement(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service, agreementID := setupSavedAgreement(t, ctx, db)

	// Invalidate agreement State
	current := &dbo4calendarius.FinancialAgreementDbo{}
	currentRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, agreementID), current)
	if err := db.Get(ctx, currentRecord); err != nil {
		t.Fatal(err)
	}
	current.State = "invalid_state"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, currentRecord)
	}); err != nil {
		t.Fatal(err)
	}

	req := FinancialAgreementReadRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		AgreementID:  agreementID,
		HistoryLimit: 10,
	}
	_, err := service.Read(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid persisted financial agreement")
}

func TestFinancialAgreementService_Read_QueryFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	_, agreementID := setupSavedAgreement(t, ctx, db)
	queryErr := errors.New("simulated query failure")
	service := NewFinancialAgreementService(failExecuteQueryDB{DB: db, err: queryErr})

	req := FinancialAgreementReadRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		AgreementID:  agreementID,
		HistoryLimit: 10,
	}
	_, err := service.Read(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.True(t, errors.Is(err, queryErr))
}

func TestFinancialAgreementService_Read_InvalidRevisionBefore(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service, agreementID := setupSavedAgreement(t, ctx, db)

	// Revision 2 has Before snapshot from revision 1. Invalidate its State.
	rev2 := &dbo4calendarius.FinancialAgreementRevisionDbo{}
	rev2Rec := dbo4calendarius.NewFinancialAgreementRevisionRecord(pricesTestSpaceID, agreementID, 2, rev2)
	if err := db.Get(ctx, rev2Rec); err != nil {
		t.Fatal(err)
	}
	rev2.Before.State = "invalid_state"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rev2Rec)
	}); err != nil {
		t.Fatal(err)
	}

	req := FinancialAgreementReadRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		AgreementID:  agreementID,
		HistoryLimit: 10,
	}
	_, err := service.Read(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid financial agreement history before snapshot")
}

func TestFinancialAgreementService_Read_InvalidRevisionAfter(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service, agreementID := setupSavedAgreement(t, ctx, db)

	// Revision 1 has After snapshot. Invalidate its State.
	rev1 := &dbo4calendarius.FinancialAgreementRevisionDbo{}
	rev1Rec := dbo4calendarius.NewFinancialAgreementRevisionRecord(pricesTestSpaceID, agreementID, 1, rev1)
	if err := db.Get(ctx, rev1Rec); err != nil {
		t.Fatal(err)
	}
	rev1.After.State = "invalid_state"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rev1Rec)
	}); err != nil {
		t.Fatal(err)
	}

	req := FinancialAgreementReadRequest{
		OwnerSpaceID: string(pricesTestSpaceID),
		AgreementID:  agreementID,
		HistoryLimit: 10,
	}
	_, err := service.Read(ctx, pricesTestUserID, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid financial agreement history after snapshot")
}

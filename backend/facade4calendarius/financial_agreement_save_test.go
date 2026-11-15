package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestSaveFinancialAgreementIsAuditedCASAndReplaySafe(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	priceID := happening.Data.Prices[0].ID
	request := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	service := newTestFinancialAgreementService(db)
	created, err := service.Save(ctx, pricesTestUserID, request)
	if err != nil || created.Revision != 1 {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	replayed, err := service.Save(ctx, pricesTestUserID, request)
	if err != nil || replayed != created {
		t.Fatalf("replayed=%+v err=%v", replayed, err)
	}
	changed := request
	changed.Quantity = 2
	if _, err = service.Save(ctx, pricesTestUserID, changed); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("changed replay err=%v", err)
	}
	stale := request
	stale.OperationID = "operation-stale"
	stale.ExpectedRevision = 0
	if _, err = service.Save(ctx, pricesTestUserID, stale); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("stale err=%v", err)
	}

	current := &dbo4calendarius.FinancialAgreementDbo{}
	currentRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, request.AgreementID), current)
	revision := &dbo4calendarius.FinancialAgreementRevisionDbo{}
	revisionRecord := dbo4calendarius.NewFinancialAgreementRevisionRecord(pricesTestSpaceID, request.AgreementID, 1, revision)
	operation := &dbo4calendarius.FinancialAgreementOperationDbo{}
	operationRecord := dbo4calendarius.NewFinancialAgreementOperationRecord(pricesTestSpaceID, request.AgreementID, request.OperationID, operation)
	if err = db.GetMulti(ctx, []dalrecord.Record{currentRecord, revisionRecord, operationRecord}); err != nil {
		t.Fatal(err)
	}
	if current.AcceptedPrice.PriceID != priceID || current.ReportingAmountMinor != 4000 || revision.Before != nil || revision.After == nil || operation.Fingerprint == "" {
		t.Fatalf("current=%+v revision=%+v operation=%+v", current, revision, operation)
	}

	request.OperationID, request.ExpectedRevision, request.Quantity = "operation-update", 1, 2
	updated, err := service.Save(ctx, pricesTestUserID, request)
	if err != nil || updated.Revision != 2 {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	revision2 := &dbo4calendarius.FinancialAgreementRevisionDbo{}
	if err = db.Get(ctx, dbo4calendarius.NewFinancialAgreementRevisionRecord(pricesTestSpaceID, request.AgreementID, 2, revision2)); err != nil {
		t.Fatal(err)
	}
	if revision2.Before == nil || revision2.Before.ReportingAmountMinor != 4000 || revision2.After.ReportingAmountMinor != 8000 {
		t.Fatalf("revision2=%+v", revision2)
	}
	read, err := service.Read(ctx, pricesTestUserID, FinancialAgreementReadRequest{OwnerSpaceID: string(pricesTestSpaceID), AgreementID: request.AgreementID, HistoryLimit: 10})
	if err != nil || !read.HistoryComplete || len(read.Revisions) != 2 || read.Revisions[0].Revision != 2 || read.Revisions[0].Before.ReportingAmountMinor != 4000 || read.Agreement.ReportingAmountMinor != 8000 {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	limited, err := service.Read(ctx, pricesTestUserID, FinancialAgreementReadRequest{OwnerSpaceID: string(pricesTestSpaceID), AgreementID: request.AgreementID, HistoryLimit: 1})
	if err != nil || limited.HistoryComplete || len(limited.Revisions) != 1 || limited.Revisions[0].Revision != 2 || limited.NextBeforeRevision != 2 {
		t.Fatalf("limited=%+v err=%v", limited, err)
	}
	older, err := service.Read(ctx, pricesTestUserID, FinancialAgreementReadRequest{OwnerSpaceID: string(pricesTestSpaceID), AgreementID: request.AgreementID, HistoryLimit: 1, BeforeRevision: limited.NextBeforeRevision})
	if err != nil || !older.HistoryComplete || len(older.Revisions) != 1 || older.Revisions[0].Revision != 1 || older.NextBeforeRevision != 0 {
		t.Fatalf("older=%+v err=%v", older, err)
	}
	overlap := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	overlap.AgreementID, overlap.OperationID = "agreement-2", "operation-overlap"
	if _, err = service.Save(ctx, pricesTestUserID, overlap); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("overlap err=%v", err)
	}
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	if err = db.Get(ctx, space.Record); err != nil {
		t.Fatal(err)
	}
	space.Data.UserIDs = []string{}
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Save(ctx, pricesTestUserID, request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("replay after removal err=%v", err)
	}
	if _, err = service.Read(ctx, pricesTestUserID, FinancialAgreementReadRequest{OwnerSpaceID: string(pricesTestSpaceID), AgreementID: request.AgreementID, HistoryLimit: 10}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("read after removal err=%v", err)
	}
}

func TestConcurrentFinancialAgreementSelectionAllowsOneOverlappingWinner(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	base := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	requests := []calendariusmodels.SaveFinancialAgreementRequest{base, base}
	requests[0].AgreementID, requests[0].OperationID = "agreement-a", "operation-a"
	requests[1].AgreementID, requests[1].OperationID = "agreement-b", "operation-b"
	start, results := make(chan struct{}), make(chan error, 2)
	var wait sync.WaitGroup
	for _, request := range requests {
		wait.Add(1)
		go func(request calendariusmodels.SaveFinancialAgreementRequest) {
			defer wait.Done()
			<-start
			_, err := newTestFinancialAgreementService(db).Save(ctx, pricesTestUserID, request)
			results <- err
		}(request)
	}
	close(start)
	wait.Wait()
	close(results)
	succeeded, conflicted := 0, 0
	for err := range results {
		if err == nil {
			succeeded++
		} else if errors.Is(err, ErrFinancialAgreementConflict) {
			conflicted++
		} else {
			t.Fatalf("unexpected err=%v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("succeeded=%d conflicted=%d", succeeded, conflicted)
	}
}

func TestFinancialAgreementEnrollmentCannotSpanHappenings(t *testing.T) {
	index := &dbo4calendarius.FinancialAgreementEnrollmentDbo{HappeningID: "happening-1"}
	request := validAgreementSaveRequest("monthly", 1)
	request.HappeningID = "happening-2"
	if err := reserveAgreementInterval(index, request); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("err=%v", err)
	}
	if index.HappeningID != "happening-1" || len(index.Selections) != 0 {
		t.Fatalf("enrollment mutated after conflict: %+v", index)
	}
}

func TestSaveFinancialAgreementRejectsForeignSpaceAndForgedConfirmation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service := newTestFinancialAgreementService(db)
	request := validAgreementSaveRequest("monthly", 1)
	request.ReportingSpaceID = "foreign"
	request.Payers[0].Party.SpaceID = "foreign"
	if _, err := service.Save(ctx, pricesTestUserID, request); !errors.Is(err, ErrFinancialAgreementInvalidRequest) {
		t.Fatalf("foreign reporting Space err=%v", err)
	}
	request = validAgreementSaveRequest("monthly", 1)
	if _, err := service.Save(ctx, "", request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("anonymous err=%v", err)
	}
	request.State = calendariusmodels.FinancialAgreementStateConfirmed
	if _, err := service.Save(ctx, pricesTestUserID, request); !errors.Is(err, ErrFinancialAgreementInvalidRequest) {
		t.Fatalf("client-forged confirmed state err=%v", err)
	}
	request.State = calendariusmodels.FinancialAgreementStateRecordedExternal
	seedSpaceForPrices(t, ctx, db)
	if _, err := service.Save(ctx, "removed-user", request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember err=%v", err)
	}
}

func TestSaveFinancialAgreementRequiresOwnerReferenceProof(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	request := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	service := NewFinancialAgreementService(db)
	if _, err := service.Save(ctx, pricesTestUserID, request); err == nil {
		t.Fatal("save accepted without owner validator")
	}
	service.ContactReferences = rejectEntityReferences{err: entityreferences.MissingError{IDs: []string{pricesTestContactID}}}
	if _, err := service.Save(ctx, pricesTestUserID, request); !errors.Is(err, entityreferences.ErrReferenceNotFound) {
		t.Fatalf("missing err=%v", err)
	}
}

func TestSaveFinancialAgreementRejectsUnissuedEnrollmentAlias(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	request := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	request.EnrollmentID = "caller-invented-alias"
	if _, err := newTestFinancialAgreementService(db).Save(ctx, pricesTestUserID, request); !errors.Is(err, ErrFinancialAgreementInvalidRequest) {
		t.Fatalf("err=%v", err)
	}
}

func validAgreementSaveRequest(priceID string, priceRevision int64) calendariusmodels.SaveFinancialAgreementRequest {
	_, enrollmentID, err := financialEnrollmentFingerprints(validFinancialEnrollmentRequest("enrollment-operation"))
	if err != nil {
		panic(err)
	}
	return calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID: string(pricesTestSpaceID), ReportingSpaceID: string(pricesTestSpaceID), AgreementID: "agreement-1", EnrollmentID: enrollmentID, HappeningID: pricesTestHappeningID,
		PriceID: priceID, ExpectedPriceRevision: priceRevision, Quantity: 1, OperationID: "operation-create", ExpectedRevision: 0,
		State: calendariusmodels.FinancialAgreementStateRecordedExternal, ReportingSpaceSide: calendariusmodels.FinancialAgreementSidePayer,
		Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, Shares: 1}},
		Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(pricesTestSpaceID), ContactID: pricesTestContactID}, Shares: 1}},
		ContactAttributions: []calendariusmodels.FinancialAttributionWeight{{ID: pricesTestContactID, Shares: 1}}, AssetAttributions: []calendariusmodels.FinancialAttributionWeight{}, EffectiveFromISO: "2026-09-01",
	}
}

func validFinancialEnrollmentRequest(operationID string) calendariusmodels.ResolveFinancialEnrollmentRequest {
	return calendariusmodels.ResolveFinancialEnrollmentRequest{OwnerSpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, OperationID: operationID, Scope: calendariusmodels.FinancialEnrollmentScope{Kind: calendariusmodels.FinancialEnrollmentScopeWholeHappening, Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{}}}
}

func resolveTestFinancialEnrollment(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	if _, err := newTestFinancialAgreementService(db).ResolveEnrollment(ctx, pricesTestUserID, validFinancialEnrollmentRequest("enrollment-operation")); err != nil {
		t.Fatal(err)
	}
}

type allowEntityReferences struct{}
type rejectEntityReferences struct{ err error }

func (v rejectEntityReferences) ValidateExisting(context.Context, dal.ReadSession, entityreferences.ValidationRequest) error {
	return v.err
}

func (allowEntityReferences) ValidateExisting(_ context.Context, _ dal.ReadSession, request entityreferences.ValidationRequest) error {
	return request.Validate()
}

func newTestFinancialAgreementService(db dal.DB) *FinancialAgreementService {
	service := NewFinancialAgreementService(db)
	service.ContactReferences = allowEntityReferences{}
	service.AssetReferences = allowEntityReferences{}
	return service
}

type mockSaveTx struct {
	dal.ReadwriteTransaction
	getMultiCount       int
	failGetMultiAfter   int
	failInsertAgreement bool
	failSetAgreement    bool
	failInsertRevision  bool
	failInsertOperation bool
	failSetEnrollment   bool
}

func (m *mockSaveTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	m.getMultiCount++
	if m.failGetMultiAfter > 0 && m.getMultiCount >= m.failGetMultiAfter {
		return errors.New("simulated get multi error")
	}
	return m.ReadwriteTransaction.GetMulti(ctx, records)
}

func (m *mockSaveTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	switch record.Data().(type) {
	case *dbo4calendarius.FinancialAgreementDbo:
		if m.failInsertAgreement {
			return errors.New("simulated insert agreement error")
		}
	case *dbo4calendarius.FinancialAgreementRevisionDbo:
		if m.failInsertRevision {
			return errors.New("simulated insert revision error")
		}
	case *dbo4calendarius.FinancialAgreementOperationDbo:
		if m.failInsertOperation {
			return errors.New("simulated insert operation error")
		}
	}
	return m.ReadwriteTransaction.Insert(ctx, record, opts...)
}

func (m *mockSaveTx) Set(ctx context.Context, record dalrecord.Record) error {
	switch record.Data().(type) {
	case *dbo4calendarius.FinancialAgreementDbo:
		if m.failSetAgreement {
			return errors.New("simulated set agreement error")
		}
	case *dbo4calendarius.FinancialAgreementEnrollmentDbo:
		if m.failSetEnrollment {
			return errors.New("simulated set enrollment error")
		}
	}
	return m.ReadwriteTransaction.Set(ctx, record)
}

type mockSaveDB struct {
	dal.DB
	wrapTx func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
}

func (m *mockSaveDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if m.wrapTx != nil {
			tx = m.wrapTx(tx)
		}
		return f(ctx, tx)
	}, options...)
}

func TestFinancialAgreementService_InitializationAndConfiguration(t *testing.T) {
	origContacts, origAssets := defaultFinancialAgreementContactReferences, defaultFinancialAgreementAssetReferences
	t.Cleanup(func() {
		ConfigureFinancialAgreementReferenceValidators(origContacts, origAssets)
	})
	ConfigureFinancialAgreementReferenceValidators(allowEntityReferences{}, allowEntityReferences{})

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic on nil db in NewFinancialAgreementService")
		}
	}()
	_ = NewFinancialAgreementService(nil)
}

func TestFinancialAgreementService_CrossSpaceOffersAndValidation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)

	service := newTestFinancialAgreementService(db)
	req := validAgreementSaveRequest("monthly", 1)
	req.State = calendariusmodels.FinancialAgreementStateOffered
	req.OwnerSpaceID = string(pricesTestSpaceID)
	req.ReportingSpaceID = "foreign-space"
	req.ReportingSpaceSide = calendariusmodels.FinancialAgreementSidePayer
	req.Payers = []calendariusmodels.FinancialPartyWeight{
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "foreign-space"}, Shares: 1},
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(pricesTestSpaceID), ContactID: pricesTestContactID}, Shares: 1},
	}
	req.Receivers = []calendariusmodels.FinancialPartyWeight{
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, Shares: 1},
	}
	req.ContactAttributions = nil
	req.AssetAttributions = nil
	if _, err := service.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "cross-Space offers support Space parties only") {
		t.Fatalf("expected cross-Space offers Space parties only error, got: %v", err)
	}
}

func TestFinancialAgreementService_HappeningAndPriceErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	priceID := happening.Data.Prices[0].ID
	service := newTestFinancialAgreementService(db)

	// Happening does not exist
	badHapReq := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	badHapReq.HappeningID = "non-existent-happening"
	if _, err := service.Save(ctx, pricesTestUserID, badHapReq); !errors.Is(err, ErrFinancialAgreementNotFound) {
		t.Fatalf("expected ErrFinancialAgreementNotFound, got: %v", err)
	}

	// Price does not exist
	badPriceReq := validAgreementSaveRequest("unknown-price", happening.Data.PriceRevision)
	if _, err := service.Save(ctx, pricesTestUserID, badPriceReq); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("expected ErrFinancialAgreementConflict for unknown price, got: %v", err)
	}

	// Unsafe quantity
	unsafeReq := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	unsafeReq.Quantity = calendariusmodels.MaxJavaScriptSafeInteger
	if _, err := service.Save(ctx, pricesTestUserID, unsafeReq); err == nil || !errors.Is(err, ErrFinancialAgreementInvalidRequest) {
		t.Fatalf("expected unsafe agreement price error, got: %v", err)
	}
}

func TestFinancialAgreementService_MismatchedExistingAgreement(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	priceID := happening.Data.Prices[0].ID
	service := newTestFinancialAgreementService(db)

	req := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	if _, err := service.Save(ctx, pricesTestUserID, req); err != nil {
		t.Fatal(err)
	}

	// Update with different EnrollmentID
	diffReq := req
	diffReq.OperationID = "op-diff"
	diffReq.ExpectedRevision = 1
	diffReq.EnrollmentID = "diff-enrollment"
	if _, err := service.Save(ctx, pricesTestUserID, diffReq); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("expected conflict for mismatched enrollmentID, got: %v", err)
	}
}

func TestFinancialAgreementService_AllocationErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)

	// Set price to 1 minor unit (0.01)
	pr := priceRequest(1)
	pr.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), pr); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	priceID := happening.Data.Prices[0].ID
	service := newTestFinancialAgreementService(db)

	// 1. Payers allocation fails (total=1, 2 payers)
	req := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	req.Payers = []calendariusmodels.FinancialPartyWeight{
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, Shares: 1},
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "other-space"}, Shares: 1},
	}
	req.Receivers = []calendariusmodels.FinancialPartyWeight{
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(pricesTestSpaceID), ContactID: pricesTestContactID}, Shares: 1},
	}
	req.ContactAttributions = nil
	req.AssetAttributions = nil
	if _, err := service.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "zero share") {
		t.Fatalf("expected allocation error for payers, got: %v", err)
	}

	// 2. Receivers allocation fails (total=1, 2 receivers)
	req = validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	req.Payers = []calendariusmodels.FinancialPartyWeight{
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, Shares: 1},
	}
	req.Receivers = []calendariusmodels.FinancialPartyWeight{
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(pricesTestSpaceID), ContactID: pricesTestContactID}, Shares: 1},
		{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(pricesTestSpaceID), ContactID: "contact-2"}, Shares: 1},
	}
	req.ContactAttributions = nil
	req.AssetAttributions = nil
	if _, err := service.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "zero share") {
		t.Fatalf("expected allocation error for receivers, got: %v", err)
	}

	// 3. ContactAttributions allocation fails when reportingShare is 1 and 2 contact attributions
	req = validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	req.ContactAttributions = []calendariusmodels.FinancialAttributionWeight{
		{ID: pricesTestContactID, Shares: 1},
		{ID: "contact-2", Shares: 1},
	}
	req.AssetAttributions = nil
	if _, err := service.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "zero share") {
		t.Fatalf("expected allocation error for contact attributions, got: %v", err)
	}

	// 4. AssetAttributions allocation fails when reportingShare is 1 and 2 asset attributions
	req = validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	req.ContactAttributions = nil
	req.AssetAttributions = []calendariusmodels.FinancialAttributionWeight{
		{ID: "asset-1", Shares: 1},
		{ID: "asset-2", Shares: 1},
	}
	if _, err := service.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "zero share") {
		t.Fatalf("expected allocation error for asset attributions, got: %v", err)
	}
}

func TestFinancialAgreementService_FactValidationAndTxErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	priceRequest := priceRequest(4000)
	priceRequest.Prices[0].ID = ""
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	priceID := happening.Data.Prices[0].ID

	// 1. Fact validation failure when ExpectedRevision == MaxJavaScriptSafeInteger
	maxRevReq := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	maxRevReq.ExpectedRevision = calendariusmodels.MaxJavaScriptSafeInteger
	// Seed existing agreement with revision = MaxJavaScriptSafeInteger
	curAg := &dbo4calendarius.FinancialAgreementDbo{
		Revision: calendariusmodels.MaxJavaScriptSafeInteger,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: string(pricesTestSpaceID),
			EnrollmentID: maxRevReq.EnrollmentID,
			HappeningID:  pricesTestHappeningID,
		},
	}
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, maxRevReq.AgreementID), curAg))
	})
	s := newTestFinancialAgreementService(db)
	if _, err := s.Save(ctx, pricesTestUserID, maxRevReq); err == nil {
		t.Fatal("expected fact validation error for revision exceeding max js safe integer")
	}

	// 2. Tx GetMulti error
	mdb := &mockSaveDB{DB: db, wrapTx: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &mockSaveTx{ReadwriteTransaction: tx, failGetMultiAfter: 2}
	}}
	sMock := newTestFinancialAgreementService(mdb)
	req := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	req.AgreementID = "ag-tx"
	if _, err := sMock.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "simulated get multi error") {
		t.Fatalf("expected get multi error, got: %v", err)
	}

	// 3. Tx Insert agreement error
	mdb.wrapTx = func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &mockSaveTx{ReadwriteTransaction: tx, failInsertAgreement: true}
	}
	if _, err := sMock.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "simulated insert agreement error") {
		t.Fatalf("expected insert agreement error, got: %v", err)
	}

	// 4. Tx Insert revision error
	mdb.wrapTx = func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &mockSaveTx{ReadwriteTransaction: tx, failInsertRevision: true}
	}
	if _, err := sMock.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "simulated insert revision error") {
		t.Fatalf("expected insert revision error, got: %v", err)
	}

	// 5. Tx Insert operation error
	mdb.wrapTx = func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &mockSaveTx{ReadwriteTransaction: tx, failInsertOperation: true}
	}
	if _, err := sMock.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "simulated insert operation error") {
		t.Fatalf("expected insert operation error, got: %v", err)
	}

	// 6. Tx Set enrollment error
	mdb.wrapTx = func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &mockSaveTx{ReadwriteTransaction: tx, failSetEnrollment: true}
	}
	if _, err := sMock.Save(ctx, pricesTestUserID, req); err == nil || !strings.Contains(err.Error(), "simulated set enrollment error") {
		t.Fatalf("expected set enrollment error, got: %v", err)
	}

	// 7. Save successfully, then test Tx Set agreement error on update
	mdb.wrapTx = nil
	if _, err := sMock.Save(ctx, pricesTestUserID, req); err != nil {
		t.Fatal(err)
	}
	reqUpdate := req
	reqUpdate.OperationID = "op-up"
	reqUpdate.ExpectedRevision = 1
	mdb.wrapTx = func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &mockSaveTx{ReadwriteTransaction: tx, failSetAgreement: true}
	}
	if _, err := sMock.Save(ctx, pricesTestUserID, reqUpdate); err == nil || !strings.Contains(err.Error(), "simulated set agreement error") {
		t.Fatalf("expected set agreement error, got: %v", err)
	}
}

func TestFinancialAgreementService_DirectHelpers(t *testing.T) {
	// 1. reserveAgreementInterval continue on same AgreementID and limit 64
	idx := &dbo4calendarius.FinancialAgreementEnrollmentDbo{
		HappeningID: "hap-1",
		Selections: []dbo4calendarius.FinancialAgreementEnrollmentSelectionDbo{
			{AgreementID: "ag-1", EffectiveFromISO: "2026-09-01", EffectiveToISO: "2026-09-10"},
		},
	}
	req := calendariusmodels.SaveFinancialAgreementRequest{
		AgreementID:      "ag-1",
		HappeningID:      "hap-1",
		EffectiveFromISO: "2026-09-01",
		EffectiveToISO:   "2026-09-15",
	}
	if err := reserveAgreementInterval(idx, req); err != nil {
		t.Fatal(err)
	}

	// Limit 64 selections
	idx64 := &dbo4calendarius.FinancialAgreementEnrollmentDbo{HappeningID: "hap-1"}
	for i := 0; i < 64; i++ {
		idx64.Selections = append(idx64.Selections, dbo4calendarius.FinancialAgreementEnrollmentSelectionDbo{
			AgreementID:      fmt.Sprintf("ag-%d", i),
			EffectiveFromISO: fmt.Sprintf("2020-%02d-01", (i%12)+1),
			EffectiveToISO:   fmt.Sprintf("2020-%02d-02", (i%12)+1),
		})
	}
	reqNew := calendariusmodels.SaveFinancialAgreementRequest{
		AgreementID:      "ag-new",
		HappeningID:      "hap-1",
		EffectiveFromISO: "2026-01-01",
		EffectiveToISO:   "2026-01-02",
	}
	if err := reserveAgreementInterval(idx64, reqNew); err == nil || err.Error() != "enrollment agreement selection limit reached" {
		t.Fatalf("expected limit reached error, got: %v", err)
	}

	// 2. validateAgreementReferences contact outside owner Space and asset validator errors
	s := &FinancialAgreementService{}
	ctx := context.Background()
	refReq := calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID: "owner-space",
		Payers: []calendariusmodels.FinancialPartyWeight{
			{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "foreign-space", ContactID: "c1"}},
		},
	}
	if err := s.validateAgreementReferences(ctx, nil, refReq); err == nil || err.Error() != "financial party contact is outside owner Space" {
		t.Fatalf("expected contact outside space error, got: %v", err)
	}

	refReq2 := calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID:      string(pricesTestSpaceID),
		AssetAttributions: []calendariusmodels.FinancialAttributionWeight{{ID: "asset-1", Shares: 1}},
	}
	if err := s.validateAgreementReferences(ctx, nil, refReq2); err == nil || err.Error() != "assetus reference validator is unavailable" {
		t.Fatalf("expected assetus validator unavailable error, got: %v", err)
	}

	s.AssetReferences = rejectEntityReferences{err: errors.New("asset validation failed")}
	if err := s.validateAgreementReferences(ctx, nil, refReq2); err == nil || err.Error() != "asset validation failed" {
		t.Fatalf("expected asset validation failed error, got: %v", err)
	}

	s.AssetReferences = allowEntityReferences{}
	if err := s.validateAgreementReferences(ctx, nil, refReq2); err != nil {
		t.Fatalf("unexpected asset reference error: %v", err)
	}

	// 3. reportingShare returns 0
	if share := reportingShare("not-found", calendariusmodels.FinancialAgreementSidePayer, nil, nil); share != 0 {
		t.Fatalf("expected reportingShare 0, got: %d", share)
	}
}

package facade4calendarius

import (
	"context"
	"errors"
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

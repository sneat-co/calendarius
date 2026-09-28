package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestResolveFinancialEnrollmentCanonicalReplayAndConflict(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	service := newTestFinancialAgreementService(db)
	request := validFinancialEnrollmentRequest("operation-1")
	first, err := service.ResolveEnrollment(ctx, pricesTestUserID, request)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.ResolveEnrollment(ctx, pricesTestUserID, request)
	if err != nil || replay.EnrollmentID != first.EnrollmentID || replay.CreatedAt != first.CreatedAt {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	request.OperationID = "operation-2"
	second, err := service.ResolveEnrollment(ctx, pricesTestUserID, request)
	if err != nil || second.EnrollmentID != first.EnrollmentID {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	changed := validFinancialEnrollmentRequest("operation-1")
	changed.Scope.Kind = "subjects"
	changed.Scope.Subjects = []calendariusmodels.FinancialEnrollmentSubjectRef{{ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: pricesTestContactID}}
	if _, err = service.ResolveEnrollment(ctx, pricesTestUserID, changed); !errors.Is(err, ErrFinancialEnrollmentConflict) {
		t.Fatalf("changed replay err=%v", err)
	}
	if _, err = service.ResolveEnrollment(ctx, "removed-user", request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember replay err=%v", err)
	}
}

func TestConcurrentEquivalentFinancialEnrollmentResolvesSameID(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	requests := []calendariusmodels.ResolveFinancialEnrollmentRequest{validFinancialEnrollmentRequest("operation-a"), validFinancialEnrollmentRequest("operation-b")}
	var wg sync.WaitGroup
	ids := make(chan string, 2)
	errs := make(chan error, 2)
	for _, request := range requests {
		wg.Add(1)
		go func(request calendariusmodels.ResolveFinancialEnrollmentRequest) {
			defer wg.Done()
			result, err := newTestFinancialAgreementService(db).ResolveEnrollment(ctx, pricesTestUserID, request)
			if err != nil {
				errs <- err
				return
			}
			ids <- result.EnrollmentID
		}(request)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var first string
	count := 0
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatalf("ids differ: %q %q", first, id)
		}
		count++
	}
	if count != 2 {
		t.Fatalf("count=%d", count)
	}
}

func TestResolveFinancialEnrollmentNormalizesSubjectOrdering(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	service := newTestFinancialAgreementService(db)
	firstRequest := validFinancialEnrollmentRequest("subjects-a")
	firstRequest.Scope = calendariusmodels.FinancialEnrollmentScope{Kind: calendariusmodels.FinancialEnrollmentScopeSubjects, Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{{ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: "child-b"}, {ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: "child-a"}}}
	first, err := service.ResolveEnrollment(ctx, pricesTestUserID, firstRequest)
	if err != nil {
		t.Fatal(err)
	}
	secondRequest := firstRequest
	secondRequest.OperationID = "subjects-b"
	secondRequest.Scope.Subjects = []calendariusmodels.FinancialEnrollmentSubjectRef{{ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: "child-a"}, {ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: "child-b"}}
	second, err := service.ResolveEnrollment(ctx, pricesTestUserID, secondRequest)
	if err != nil {
		t.Fatal(err)
	}
	if first.EnrollmentID != second.EnrollmentID || second.Scope.Subjects[0].EntityID != "child-a" {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	thirdRequest := firstRequest
	thirdRequest.OperationID = "subjects-c"
	thirdRequest.Scope.Subjects = []calendariusmodels.FinancialEnrollmentSubjectRef{{ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: "child-b"}}
	third, err := service.ResolveEnrollment(ctx, pricesTestUserID, thirdRequest)
	if err != nil {
		t.Fatal(err)
	}
	if third.EnrollmentID == first.EnrollmentID {
		t.Fatalf("different subject scopes collapsed to %q", third.EnrollmentID)
	}
}

func TestResolveFinancialEnrollment_UnauthorizedAndValidation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service := newTestFinancialAgreementService(db)
	req := validFinancialEnrollmentRequest("op-1")

	// Missing userID
	_, err := service.ResolveEnrollment(ctx, "", req)
	if !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// Invalid request (missing operationID)
	badReq := req
	badReq.OperationID = ""
	_, err = service.ResolveEnrollment(ctx, pricesTestUserID, badReq)
	if !errors.Is(err, ErrFinancialAgreementInvalidRequest) {
		t.Fatalf("expected ErrFinancialAgreementInvalidRequest, got %v", err)
	}
}

func TestResolveFinancialEnrollment_HappeningNotFound(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	req := validFinancialEnrollmentRequest("op-h-missing")
	req.HappeningID = "non-existent-happening"

	_, err := service.ResolveEnrollment(ctx, pricesTestUserID, req)
	if !errors.Is(err, ErrFinancialAgreementNotFound) {
		t.Fatalf("expected ErrFinancialAgreementNotFound, got %v", err)
	}
}

func TestResolveFinancialEnrollment_InconsistentReceipt(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	req := validFinancialEnrollmentRequest("op-inconsistent")
	fingerprint, enrollmentID, _ := financialEnrollmentFingerprints(req)

	// Pre-seed receipt with different enrollmentID
	receipt := &dbo4calendarius.FinancialEnrollmentOperationDbo{
		CommandVersion: financialEnrollmentCommandVersion,
		Fingerprint:    fingerprint,
		EnrollmentID:   "mismatched-enrollment-id",
	}
	receiptRecord := dbo4calendarius.NewFinancialEnrollmentOperationRecord(pricesTestSpaceID, req.OperationID, receipt)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, receiptRecord)
	}); err != nil {
		t.Fatal(err)
	}

	_, err := service.ResolveEnrollment(ctx, pricesTestUserID, req)
	if err == nil || !strings.Contains(err.Error(), "financial enrollment receipt is inconsistent") {
		t.Fatalf("expected 'financial enrollment receipt is inconsistent', got %v", err)
	}
	_ = enrollmentID
}

func TestResolveFinancialEnrollment_SubjectValidation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	// Asset subject with AssetReferences valid
	service := newTestFinancialAgreementService(db)
	reqAsset := validFinancialEnrollmentRequest("op-asset")
	reqAsset.Scope = calendariusmodels.FinancialEnrollmentScope{
		Kind: calendariusmodels.FinancialEnrollmentScopeSubjects,
		Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{
			{ExtensionID: calendariusmodels.FinancialEnrollmentSubjectAssetus, EntityID: "asset-1"},
		},
	}
	res, err := service.ResolveEnrollment(ctx, pricesTestUserID, reqAsset)
	if err != nil {
		t.Fatalf("expected success with asset subject, got %v", err)
	}
	if res.EnrollmentID == "" {
		t.Fatal("expected non-empty enrollment ID")
	}

	// Asset subject with AssetReferences nil
	serviceNoAsset := newTestFinancialAgreementService(db)
	serviceNoAsset.AssetReferences = nil
	reqAsset2 := validFinancialEnrollmentRequest("op-asset-2")
	reqAsset2.Scope = reqAsset.Scope
	_, err = serviceNoAsset.ResolveEnrollment(ctx, pricesTestUserID, reqAsset2)
	if err == nil || !strings.Contains(err.Error(), "assetus reference validator is unavailable") {
		t.Fatalf("expected 'assetus reference validator is unavailable', got %v", err)
	}

	// Contact subject with ContactReferences nil
	serviceNoContact := newTestFinancialAgreementService(db)
	serviceNoContact.ContactReferences = nil
	reqContact := validFinancialEnrollmentRequest("op-contact-nil")
	reqContact.Scope = calendariusmodels.FinancialEnrollmentScope{
		Kind: calendariusmodels.FinancialEnrollmentScopeSubjects,
		Subjects: []calendariusmodels.FinancialEnrollmentSubjectRef{
			{ExtensionID: calendariusmodels.FinancialEnrollmentSubjectContactus, EntityID: pricesTestContactID},
		},
	}
	_, err = serviceNoContact.ResolveEnrollment(ctx, pricesTestUserID, reqContact)
	if err == nil || !strings.Contains(err.Error(), "contactus reference validator is unavailable") {
		t.Fatalf("expected 'contactus reference validator is unavailable', got %v", err)
	}

	// Contact subject fails validation
	serviceRejectContact := newTestFinancialAgreementService(db)
	serviceRejectContact.ContactReferences = rejectEntityReferences{err: errors.New("contact rejected")}
	reqContactReject := validFinancialEnrollmentRequest("op-contact-reject")
	reqContactReject.Scope = reqContact.Scope
	_, err = serviceRejectContact.ResolveEnrollment(ctx, pricesTestUserID, reqContactReject)
	if err == nil || !strings.Contains(err.Error(), "contact rejected") {
		t.Fatalf("expected 'contact rejected', got %v", err)
	}
}

func TestFinancialEnrollmentMatches(t *testing.T) {
	req := validFinancialEnrollmentRequest("op-matches")
	req.Scope.Subjects = []calendariusmodels.FinancialEnrollmentSubjectRef{
		{ExtensionID: "contactus", EntityID: "c1"},
	}

	enrollment := &dbo4calendarius.FinancialAgreementEnrollmentDbo{
		HappeningID:    req.HappeningID,
		ScopeKind:      req.Scope.Kind,
		IdentityStatus: financialEnrollmentIdentityVerified,
		SubjectRefs: []dbo4calendarius.FinancialEnrollmentSubjectRefDbo{
			{ExtensionID: "contactus", EntityID: "c1"},
		},
	}

	// Exact match
	if !financialEnrollmentMatches(enrollment, req) {
		t.Fatal("expected match")
	}

	// Different happening
	mismatch := *enrollment
	mismatch.HappeningID = "other-h"
	if financialEnrollmentMatches(&mismatch, req) {
		t.Fatal("expected mismatch on happeningID")
	}

	// Different scope kind
	mismatch = *enrollment
	mismatch.ScopeKind = "other-kind"
	if financialEnrollmentMatches(&mismatch, req) {
		t.Fatal("expected mismatch on scopeKind")
	}

	// Different identity status
	mismatch = *enrollment
	mismatch.IdentityStatus = "pending"
	if financialEnrollmentMatches(&mismatch, req) {
		t.Fatal("expected mismatch on identityStatus")
	}

	// Different subjects count
	mismatch = *enrollment
	mismatch.SubjectRefs = nil
	if financialEnrollmentMatches(&mismatch, req) {
		t.Fatal("expected mismatch on len(subjects)")
	}

	// Different subject extension ID
	mismatch = *enrollment
	mismatch.SubjectRefs = []dbo4calendarius.FinancialEnrollmentSubjectRefDbo{
		{ExtensionID: "assetus", EntityID: "c1"},
	}
	if financialEnrollmentMatches(&mismatch, req) {
		t.Fatal("expected mismatch on subject extensionID")
	}

	// Different subject entity ID
	mismatch = *enrollment
	mismatch.SubjectRefs = []dbo4calendarius.FinancialEnrollmentSubjectRefDbo{
		{ExtensionID: "contactus", EntityID: "c2"},
	}
	if financialEnrollmentMatches(&mismatch, req) {
		t.Fatal("expected mismatch on subject entityID")
	}
}

func TestResolveFinancialEnrollment_InsertFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	failDB := &failingInsertDB{
		DB:  db,
		err: errors.New("insert enrollment failed"),
	}
	service := newTestFinancialAgreementService(failDB)

	req := validFinancialEnrollmentRequest("op-insert-fail")
	_, err := service.ResolveEnrollment(ctx, pricesTestUserID, req)
	if err == nil || !strings.Contains(err.Error(), "insert enrollment failed") {
		t.Fatalf("expected 'insert enrollment failed', got %v", err)
	}
}

func TestResolveFinancialEnrollment_EnrollmentRecordConflict(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	req := validFinancialEnrollmentRequest("op-enrollment-conflict")
	_, enrollmentID, _ := financialEnrollmentFingerprints(req)

	// Pre-seed enrollment record with different ScopeKind to trigger conflict inside ResolveEnrollment
	corruptEnrollment := &dbo4calendarius.FinancialAgreementEnrollmentDbo{
		HappeningID:    req.HappeningID,
		ScopeKind:      "mismatched-scope",
		IdentityStatus: financialEnrollmentIdentityVerified,
	}
	enrollmentRecord := dbo4calendarius.NewFinancialAgreementEnrollmentRecord(pricesTestSpaceID, enrollmentID, corruptEnrollment)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, enrollmentRecord)
	}); err != nil {
		t.Fatal(err)
	}

	_, err := service.ResolveEnrollment(ctx, pricesTestUserID, req)
	if !errors.Is(err, ErrFinancialEnrollmentConflict) {
		t.Fatalf("expected ErrFinancialEnrollmentConflict, got %v", err)
	}
}

func TestResolveFinancialEnrollment_GetRecordsFails(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	failDB := &failingGetMultiDB{
		DB:  db,
		err: errors.New("get records network error"),
	}
	service := newTestFinancialAgreementService(failDB)

	req := validFinancialEnrollmentRequest("op-getrecords-fail")
	_, err := service.ResolveEnrollment(ctx, pricesTestUserID, req)
	if err == nil || !strings.Contains(err.Error(), "get records network error") {
		t.Fatalf("expected 'get records network error', got %v", err)
	}
}




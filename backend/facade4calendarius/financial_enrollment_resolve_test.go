package facade4calendarius

import (
	"context"
	"errors"
	"sync"
	"testing"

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

package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestSaveFinancialAgreementIsAuditedCASAndReplaySafe(t *testing.T) {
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
	priceID := happening.Data.Prices[0].ID
	request := validAgreementSaveRequest(priceID, happening.Data.PriceRevision)
	service := NewFinancialAgreementService(db)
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
}

func TestSaveFinancialAgreementRejectsForeignSpaceAndForgedConfirmation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service := NewFinancialAgreementService(db)
	request := validAgreementSaveRequest("monthly", 1)
	request.ReportingSpaceID = "foreign"
	request.Payers[0].Party.SpaceID = "foreign"
	if _, err := service.Save(ctx, pricesTestUserID, request); err == nil {
		t.Fatal("foreign reporting Space accepted")
	}
	request = validAgreementSaveRequest("monthly", 1)
	if _, err := service.Save(ctx, "", request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("anonymous err=%v", err)
	}
	request.State = calendariusmodels.FinancialAgreementStateConfirmed
	if _, err := service.Save(ctx, pricesTestUserID, request); err == nil {
		t.Fatal("client-forged confirmed state accepted")
	}
	request.State = calendariusmodels.FinancialAgreementStateRecordedExternal
	seedSpaceForPrices(t, ctx, db)
	if _, err := service.Save(ctx, "removed-user", request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember err=%v", err)
	}
}

func validAgreementSaveRequest(priceID string, priceRevision int64) calendariusmodels.SaveFinancialAgreementRequest {
	return calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID: string(pricesTestSpaceID), ReportingSpaceID: string(pricesTestSpaceID), AgreementID: "agreement-1", EnrollmentID: "child-enrolment", HappeningID: pricesTestHappeningID,
		PriceID: priceID, ExpectedPriceRevision: priceRevision, Quantity: 1, OperationID: "operation-create", ExpectedRevision: 0,
		State: calendariusmodels.FinancialAgreementStateRecordedExternal, ReportingSpaceSide: calendariusmodels.FinancialAgreementSidePayer,
		Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(pricesTestSpaceID)}, Shares: 1}},
		Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(pricesTestSpaceID), ContactID: pricesTestContactID}, Shares: 1}},
		ContactAttributions: []calendariusmodels.FinancialAttributionWeight{{ID: pricesTestContactID, Shares: 1}}, AssetAttributions: []calendariusmodels.FinancialAttributionWeight{}, EffectiveFromISO: "2026-09-01",
	}
}

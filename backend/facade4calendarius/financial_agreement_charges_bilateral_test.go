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
)

// chargeOfferRequest builds a cross-Space offer where space1 is the OWNER
// providing the happening/service (Receiver of payment) and space2 is the
// counterpart client Space that owes money (Payer). This is the natural
// direction of a "space1 runs the class, space2's member attends and pays"
// scenario, and is what Task B's brief describes: space2 sees Direction
// expense, space1 sees Direction income.
func chargeOfferRequest(t *testing.T, ctx context.Context, db dal.DB) calendariusmodels.SaveFinancialAgreementRequest {
	t.Helper()
	priceReq := priceRequest(5000)
	priceReq.Prices[0].ID = ""
	priceReq.Prices[0].Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, bilateralOwnerUserID), priceReq); err != nil {
		t.Fatalf("set happening prices: %v", err)
	}
	happening := dbo4calendarius.NewHappeningEntry(bilateralOwnerSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	_, enrollmentID, err := financialEnrollmentFingerprints(validFinancialEnrollmentRequest("enrollment-operation"))
	if err != nil {
		t.Fatal(err)
	}
	return calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID: string(bilateralOwnerSpaceID), ReportingSpaceID: string(bilateralPartySpaceID),
		AgreementID: "agreement-charge", EnrollmentID: enrollmentID, HappeningID: pricesTestHappeningID,
		PriceID: happening.Data.Prices[0].ID, ExpectedPriceRevision: happening.Data.PriceRevision, Quantity: 1,
		OperationID: "operation-charge-offer", ExpectedRevision: 0,
		State: calendariusmodels.FinancialAgreementStateOffered, ReportingSpaceSide: calendariusmodels.FinancialAgreementSidePayer,
		Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, Shares: 1}},
		Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, Shares: 1}},
		ContactAttributions: []calendariusmodels.FinancialAttributionWeight{}, AssetAttributions: []calendariusmodels.FinancialAttributionWeight{},
		EffectiveFromISO: "2026-09-01",
	}
}

// seedConfirmedBilateralCharge seeds both Spaces, saves the offer, and drives
// both confirmations to completion (writing grants into both Spaces). It
// returns the save request and the final confirmation revision.
func seedConfirmedBilateralCharge(t *testing.T, ctx context.Context, db dal.DB) (calendariusmodels.SaveFinancialAgreementRequest, int64) {
	t.Helper()
	seedSpaceForPrices(t, ctx, db)
	seedSecondSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	request := chargeOfferRequest(t, ctx, db)
	service := newTestFinancialAgreementService(db)
	if _, err := service.Save(ctx, bilateralOwnerUserID, request); err != nil {
		t.Fatalf("save offer: %v", err)
	}
	partyResp, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(request, bilateralPartySpaceID, "operation-charge-confirm-party", 1))
	if err != nil {
		t.Fatalf("party confirm: %v", err)
	}
	ownerResp, err := service.Confirm(ctx, bilateralOwnerUserID, confirmRequest(request, bilateralOwnerSpaceID, "operation-charge-confirm-owner", partyResp.Revision))
	if err != nil {
		t.Fatalf("owner confirm: %v", err)
	}
	return request, ownerResp.Revision
}

func TestListFinancialAgreementChargesResolvesCounterpartGrant(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request, _ := seedConfirmedBilateralCharge(t, ctx, db)

	partyPage, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, bilateralPartyUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(bilateralPartySpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("space2 list: %v", err)
	}
	if len(partyPage.Charges) != 1 || len(partyPage.Coverages) != 1 {
		t.Fatalf("partyPage=%+v", partyPage)
	}
	partyCharge := partyPage.Charges[0]
	if partyCharge.OwnerSpaceID != string(bilateralOwnerSpaceID) || partyCharge.ReportingSpaceID != string(bilateralPartySpaceID) ||
		partyCharge.Direction != calendariusmodels.FinancialChargeDirectionExpense || partyCharge.AmountMinor == nil || *partyCharge.AmountMinor != 5000 ||
		partyCharge.Title != "Tuesday chess club" || len(partyCharge.ContactAttributions) != 0 || len(partyCharge.AssetAttributions) != 0 {
		t.Fatalf("partyCharge=%+v", partyCharge)
	}
	if partyPage.Coverages[0].AgreementID != request.AgreementID || partyPage.Coverages[0].ReportingSpaceID != string(bilateralPartySpaceID) || !partyPage.Coverages[0].Verified {
		t.Fatalf("partyCoverage=%+v", partyPage.Coverages[0])
	}

	ownerPage, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, bilateralOwnerUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(bilateralOwnerSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("space1 list: %v", err)
	}
	if len(ownerPage.Charges) != 1 {
		t.Fatalf("ownerPage=%+v", ownerPage)
	}
	ownerCharge := ownerPage.Charges[0]
	if ownerCharge.ChargeID != partyCharge.ChargeID {
		t.Fatalf("chargeIDs differ across Spaces: owner=%s party=%s", ownerCharge.ChargeID, partyCharge.ChargeID)
	}
	if ownerCharge.OwnerSpaceID != string(bilateralOwnerSpaceID) || ownerCharge.ReportingSpaceID != string(bilateralOwnerSpaceID) ||
		ownerCharge.Direction != calendariusmodels.FinancialChargeDirectionIncome || ownerCharge.AmountMinor == nil || *ownerCharge.AmountMinor != 5000 {
		t.Fatalf("ownerCharge=%+v", ownerCharge)
	}

	// Non-member of space2 is unauthorized.
	if _, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, "not-a-member", calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(bilateralPartySpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	}); !errors.Is(err, calendariusmodels.ErrFinancialOccurrenceUnauthorized) {
		t.Fatalf("nonmember err=%v", err)
	}
}

func TestResolveFinancialAgreementChargeFindsGrantResolvedCharge(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedConfirmedBilateralCharge(t, ctx, db)

	query := calendariusmodels.FinancialAgreementChargeQuery{ReportingSpaceID: string(bilateralPartySpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10}
	page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, bilateralPartyUserID, query)
	if err != nil || len(page.Charges) != 1 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	var resolved calendariusmodels.FinancialAgreementChargeFact
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		var resolveErr error
		resolved, resolveErr = NewFinancialOccurrenceProvider(db).ResolveFinancialAgreementCharge(ctx, tx, bilateralPartyUserID, query, pricesTestHappeningID, page.Charges[0].OccurrenceID, page.Charges[0].ChargeID)
		return resolveErr
	})
	if err != nil || resolved.ChargeID != page.Charges[0].ChargeID || resolved.OwnerSpaceID != string(bilateralOwnerSpaceID) {
		t.Fatalf("resolved=%+v err=%v", resolved, err)
	}
}

func TestBilateralChargeDisappearsAfterRevoke(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request, revision := seedConfirmedBilateralCharge(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	revokeReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: request.ReportingSpaceID, OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: revision, TermsRevision: 1, OperationID: "operation-charge-revoke",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)},
	}
	if _, err := service.Revoke(ctx, bilateralPartyUserID, revokeReq); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, bilateralPartyUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(bilateralPartySpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	})
	if err != nil || len(page.Charges) != 0 || len(page.Coverages) != 0 {
		t.Fatalf("page after revoke=%+v err=%v", page, err)
	}
}

// TestBilateralChargeSkipsStaleTermsRevisionGrant simulates a grant whose
// TermsRevision no longer matches its (re-saved) owner agreement -- this can
// happen only transiently in production (a grant is rewritten on every
// confirmation), but a corrupted/lagging grant record must never leak a
// charge computed against the WRONG terms. resolveFinancialAgreementGrantSources
// must skip it silently rather than error.
func TestBilateralChargeSkipsStaleTermsRevisionGrant(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedConfirmedBilateralCharge(t, ctx, db)

	grant := new(dbo4calendarius.FinancialAgreementGrantDbo)
	grantRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementGrantKey(bilateralPartySpaceID, string(bilateralOwnerSpaceID), "agreement-charge"), grant)
	if err := db.Get(ctx, grantRecord); err != nil {
		t.Fatalf("read grant: %v", err)
	}
	grant.TermsRevision = 999
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, grantRecord)
	}); err != nil {
		t.Fatalf("corrupt grant: %v", err)
	}

	page, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, bilateralPartyUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(bilateralPartySpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	})
	if err != nil || len(page.Charges) != 0 || len(page.Coverages) != 0 {
		t.Fatalf("page with stale grant=%+v err=%v", page, err)
	}
}

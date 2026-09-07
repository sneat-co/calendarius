package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

const (
	bilateralOwnerSpaceID   = pricesTestSpaceID
	bilateralOwnerUserID    = pricesTestUserID
	bilateralPartySpaceID   = coretypes.SpaceID("space2")
	bilateralPartyUserID    = "user2"
	bilateralAgreementID    = "agreement-bilateral"
	bilateralOperationID    = "operation-bilateral"
	bilateralConfirmOwnerOp = "operation-confirm-owner"
	bilateralConfirmPartyOp = "operation-confirm-party"
	bilateralRevokeOp       = "operation-revoke"
)

// seedSecondSpaceForPrices seeds a second Space ("space2") with member user2,
// mirroring seedSpaceForPrices for the counterpart party of a bilateral offer.
func seedSecondSpaceForPrices(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	space := dbo4spaceus.NewSpaceEntry(bilateralPartySpaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = bilateralPartyUserID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{bilateralPartyUserID}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed second space: %v", err)
	}
}

// bilateralOfferRequest builds a cross-Space offer: space1 (owner, payer) buys
// from space2 (counterpart, receiver). ReportingSpaceID is the counterpart
// (space2), matching how the Save handler resolves the reporting share.
func bilateralOfferRequest(t *testing.T, ctx context.Context, db dal.DB) calendariusmodels.SaveFinancialAgreementRequest {
	t.Helper()
	priceRequest := priceRequest(5000)
	priceRequest.Prices[0].ID = ""
	priceRequest.Prices[0].Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, bilateralOwnerUserID), priceRequest); err != nil {
		t.Fatalf("set happening prices: %v", err)
	}
	happening := dbo4calendarius.NewHappeningEntry(bilateralOwnerSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	priceID := happening.Data.Prices[0].ID
	_, enrollmentID, err := financialEnrollmentFingerprints(validFinancialEnrollmentRequest("enrollment-operation"))
	if err != nil {
		t.Fatal(err)
	}
	return calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID: string(bilateralOwnerSpaceID), ReportingSpaceID: string(bilateralPartySpaceID),
		AgreementID: bilateralAgreementID, EnrollmentID: enrollmentID, HappeningID: pricesTestHappeningID,
		PriceID: priceID, ExpectedPriceRevision: happening.Data.PriceRevision, Quantity: 1,
		OperationID: bilateralOperationID, ExpectedRevision: 0,
		State: calendariusmodels.FinancialAgreementStateOffered, ReportingSpaceSide: calendariusmodels.FinancialAgreementSideReceiver,
		Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, Shares: 1}},
		Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, Shares: 1}},
		ContactAttributions: []calendariusmodels.FinancialAttributionWeight{}, AssetAttributions: []calendariusmodels.FinancialAttributionWeight{},
		EffectiveFromISO: "2026-09-01",
	}
}

// seedBilateralOffer sets up both Spaces, the happening, the enrollment, and
// saves the initial cross-Space offer. It returns the request used.
func seedBilateralOffer(t *testing.T, ctx context.Context, db dal.DB) calendariusmodels.SaveFinancialAgreementRequest {
	t.Helper()
	seedSpaceForPrices(t, ctx, db)
	seedSecondSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	request := bilateralOfferRequest(t, ctx, db)
	service := newTestFinancialAgreementService(db)
	if _, err := service.Save(ctx, bilateralOwnerUserID, request); err != nil {
		t.Fatalf("save offer: %v", err)
	}
	return request
}

func getFinancialAgreement(t *testing.T, ctx context.Context, db dal.DB, spaceID coretypes.SpaceID, agreementID string) *dbo4calendarius.FinancialAgreementDbo {
	t.Helper()
	agreement := new(dbo4calendarius.FinancialAgreementDbo)
	if err := db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(spaceID, agreementID), agreement)); err != nil {
		t.Fatalf("read agreement %s/%s: %v", spaceID, agreementID, err)
	}
	return agreement
}

func getFinancialAgreementGrant(ctx context.Context, db dal.DB, reportingSpaceID coretypes.SpaceID, ownerSpaceID, agreementID string) (*dbo4calendarius.FinancialAgreementGrantDbo, bool) {
	grant := new(dbo4calendarius.FinancialAgreementGrantDbo)
	record := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementGrantKey(reportingSpaceID, ownerSpaceID, agreementID), grant)
	if err := db.Get(ctx, record); err != nil || !record.Exists() {
		return nil, false
	}
	return grant, true
}

// TestSaveBilateralOfferCreatesAgreementWithoutGrants covers item 1 of Task A:
// the owner saves a cross-Space offer and no grant exists anywhere yet.
func TestSaveBilateralOfferCreatesAgreementWithoutGrants(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)

	agreement := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, request.AgreementID)
	if agreement.State != calendariusmodels.FinancialAgreementStateOffered || len(agreement.Confirmations) != 0 || agreement.TermsRevision != 1 {
		t.Fatalf("agreement=%+v", agreement)
	}
	if _, exists := getFinancialAgreementGrant(ctx, db, bilateralOwnerSpaceID, string(bilateralOwnerSpaceID), request.AgreementID); exists {
		t.Fatalf("unexpected owner-side grant before confirmation")
	}
	if _, exists := getFinancialAgreementGrant(ctx, db, bilateralPartySpaceID, string(bilateralOwnerSpaceID), request.AgreementID); exists {
		t.Fatalf("unexpected counterpart-side grant before confirmation")
	}
}

// confirmRequest builds a Space-party confirm request for partySpaceID. A
// Space party's reporting Space IS its own party Space (mutateConfirmation
// enforces this), so ReportingSpaceID here is partySpaceID -- NOT the
// agreement's own (owner-declared) ReportingSpaceID field, which names only
// the counterpart party and is wrong when the OWNER itself is confirming.
func confirmRequest(request calendariusmodels.SaveFinancialAgreementRequest, partySpaceID coretypes.SpaceID, operationID string, expectedRevision int64) calendariusmodels.ConfirmFinancialAgreementRequest {
	return calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(partySpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: expectedRevision, TermsRevision: 1, OperationID: operationID,
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(partySpaceID)},
	}
}

// TestConfirmBilateralAgreementAuthorization covers item 2 of Task A.
//
// mutateConfirmation authorizes the caller against request.Party.SpaceID (the
// Space the caller claims to act for) via the standard space-membership
// worker. That means impersonating the OTHER party's SpaceID fails as plain
// unauthorized (the caller is not a member of that Space) rather than as a
// party conflict; the party-conflict path is reached only once the caller IS
// a legitimate member of the claimed Space but that Space is not actually one
// of this agreement's parties (or the party kind/shape is wrong).
func TestConfirmBilateralAgreementAuthorization(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	// A non-member of space2 cannot act as the space2 party.
	req := confirmRequest(request, bilateralPartySpaceID, "operation-nonmember", 1)
	if _, err := service.Confirm(ctx, "not-a-member", req); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember confirm err=%v", err)
	}
	if _, err := service.ReadOffer(ctx, "not-a-member", FinancialAgreementOfferReadRequest{OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, PartySpaceID: string(bilateralPartySpaceID)}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember ReadOffer err=%v", err)
	}

	// user2 impersonating the owner's SpaceID fails authorization: user2 is not
	// a member of space1, so the worker rejects it before any party check runs.
	// ReportingSpaceID must match the claimed Party.SpaceID here (space1) --
	// mutateConfirmation authorizes against ReportingSpaceID -- so this
	// actually exercises the space1-membership rejection rather than the
	// unrelated ReportingSpaceID/Party.SpaceID shape check.
	wrongParty := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(bilateralOwnerSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-wrong-party",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)},
	}
	if _, err := service.Confirm(ctx, bilateralPartyUserID, wrongParty); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("user2 impersonating space1 err=%v", err)
	}

	// A real member of a Space that is genuinely not a party on this agreement
	// is authorized by the worker (they ARE a member of their own Space) but
	// rejected as a party conflict once the agreement is checked.
	seedSecondSpaceForPrices(t, ctx, db) // idempotent; space2 already seeded
	thirdSpace := coretypes.SpaceID("space3")
	thirdUser := "user3"
	seedNamedSpace(t, ctx, db, thirdSpace, thirdUser)
	notAParty := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(thirdSpace), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-not-a-party",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(thirdSpace)},
	}
	if _, err := service.Confirm(ctx, thirdUser, notAParty); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("non-party space member confirm err=%v", err)
	}

	// A contact-kind party is rejected even when the caller legitimately holds
	// the claimed Space (this agreement's parties are Space parties only).
	contactParty := confirmRequest(request, bilateralPartySpaceID, "operation-contact-party", 1)
	contactParty.Party = calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-x"}
	if _, err := service.Confirm(ctx, bilateralPartyUserID, contactParty); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("contact-kind party err=%v", err)
	}

	// ReadOffer from space2 returns the narrow view with correct TermsRevision.
	view, err := service.ReadOffer(ctx, bilateralPartyUserID, FinancialAgreementOfferReadRequest{OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, PartySpaceID: string(bilateralPartySpaceID)})
	if err != nil {
		t.Fatalf("ReadOffer: %v", err)
	}
	if view.TermsRevision != 1 || view.State != calendariusmodels.FinancialAgreementStateOffered || view.OwnerSpaceID != request.OwnerSpaceID || view.ReportingSpaceID != request.ReportingSpaceID {
		t.Fatalf("view=%+v", view)
	}
}

func seedNamedSpace(t *testing.T, ctx context.Context, db dal.DB, spaceID coretypes.SpaceID, userID string) {
	t.Helper()
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = userID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{userID}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed named space %s: %v", spaceID, err)
	}
}

// TestBilateralAgreementTwoPartyConfirmationWritesGrants covers item 3.
func TestBilateralAgreementTwoPartyConfirmationWritesGrants(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	partyReq := confirmRequest(request, bilateralPartySpaceID, bilateralConfirmPartyOp, 1)
	partyResp, err := service.Confirm(ctx, bilateralPartyUserID, partyReq)
	if err != nil {
		t.Fatalf("party confirm: %v", err)
	}
	if partyResp.State != calendariusmodels.FinancialAgreementStateOffered {
		t.Fatalf("state after one confirmation=%+v", partyResp)
	}
	if _, exists := getFinancialAgreementGrant(ctx, db, bilateralOwnerSpaceID, string(bilateralOwnerSpaceID), request.AgreementID); exists {
		t.Fatalf("premature owner grant after single confirmation")
	}

	ownerReq := confirmRequest(request, bilateralOwnerSpaceID, bilateralConfirmOwnerOp, partyResp.Revision)
	ownerResp, err := service.Confirm(ctx, bilateralOwnerUserID, ownerReq)
	if err != nil {
		t.Fatalf("owner confirm: %v", err)
	}
	if ownerResp.State != calendariusmodels.FinancialAgreementStateConfirmed {
		t.Fatalf("state after two confirmations=%+v", ownerResp)
	}
	if ownerResp.Revision != partyResp.Revision+1 {
		t.Fatalf("revision did not advance twice: party=%d owner=%d", partyResp.Revision, ownerResp.Revision)
	}
	for _, revision := range []int64{partyResp.Revision, ownerResp.Revision} {
		history := new(dbo4calendarius.FinancialAgreementRevisionDbo)
		if err := db.Get(ctx, dbo4calendarius.NewFinancialAgreementRevisionRecord(bilateralOwnerSpaceID, request.AgreementID, revision, history)); err != nil {
			t.Fatalf("read revision history %d: %v", revision, err)
		}
	}
	ownerGrant, ok := getFinancialAgreementGrant(ctx, db, bilateralOwnerSpaceID, string(bilateralOwnerSpaceID), request.AgreementID)
	if !ok || ownerGrant.TermsRevision != 1 || ownerGrant.RevokedAt != nil {
		t.Fatalf("owner grant=%+v ok=%v", ownerGrant, ok)
	}
	partyGrant, ok := getFinancialAgreementGrant(ctx, db, bilateralPartySpaceID, string(bilateralOwnerSpaceID), request.AgreementID)
	if !ok || partyGrant.TermsRevision != 1 || partyGrant.RevokedAt != nil {
		t.Fatalf("party grant=%+v ok=%v", partyGrant, ok)
	}
}

// TestBilateralAgreementConfirmCASAndReplay covers item 4.
func TestBilateralAgreementConfirmCASAndReplay(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	partyReq := confirmRequest(request, bilateralPartySpaceID, bilateralConfirmPartyOp, 1)
	first, err := service.Confirm(ctx, bilateralPartyUserID, partyReq)
	if err != nil {
		t.Fatalf("first confirm: %v", err)
	}

	// Replay: same OperationID, same payload -> same response, no new confirmation/revision.
	replay, err := service.Confirm(ctx, bilateralPartyUserID, partyReq)
	if err != nil || replay != first {
		t.Fatalf("replay=%+v err=%v want=%+v", replay, err, first)
	}
	agreement := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, request.AgreementID)
	if len(agreement.Confirmations) != 1 {
		t.Fatalf("replay added a confirmation: %+v", agreement.Confirmations)
	}

	// Same OperationID, different payload -> conflict.
	mutated := partyReq
	mutated.TermsRevision = 1
	mutated.ExpectedRevision = 2
	if _, err := service.Confirm(ctx, bilateralPartyUserID, mutated); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("mutated replay err=%v", err)
	}

	// Stale ExpectedRevision.
	stale := confirmRequest(request, bilateralOwnerSpaceID, "operation-stale", 999)
	if _, err := service.Confirm(ctx, bilateralOwnerUserID, stale); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("stale expected revision err=%v", err)
	}

	// Wrong TermsRevision.
	wrongTerms := confirmRequest(request, bilateralOwnerSpaceID, "operation-wrong-terms", first.Revision)
	wrongTerms.TermsRevision = 2
	if _, err := service.Confirm(ctx, bilateralOwnerUserID, wrongTerms); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("wrong terms revision err=%v", err)
	}

	// Confirming an already-confirmed party again with a new OperationID -> party conflict.
	again := confirmRequest(request, bilateralPartySpaceID, "operation-reconfirm", first.Revision)
	if _, err := service.Confirm(ctx, bilateralPartyUserID, again); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("reconfirm same party err=%v", err)
	}
}

// TestSaveConflictsOnConfirmedBilateralAgreement covers item 5.
func TestSaveConflictsOnConfirmedBilateralAgreement(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	partyResp, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(request, bilateralPartySpaceID, bilateralConfirmPartyOp, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Confirm(ctx, bilateralOwnerUserID, confirmRequest(request, bilateralOwnerSpaceID, bilateralConfirmOwnerOp, partyResp.Revision)); err != nil {
		t.Fatal(err)
	}

	agreement := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, request.AgreementID)
	changed := request
	changed.ExpectedRevision = agreement.Revision
	changed.OperationID = "operation-save-on-confirmed"
	changed.Quantity = 2
	if _, err := service.Save(ctx, bilateralOwnerUserID, changed); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("save on confirmed agreement err=%v", err)
	}
}

// TestBilateralAgreementRevokeAndReSave covers items 6 and 7.
func TestBilateralAgreementRevokeAndReSave(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	partyResp, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(request, bilateralPartySpaceID, bilateralConfirmPartyOp, 1))
	if err != nil {
		t.Fatal(err)
	}
	confirmedResp, err := service.Confirm(ctx, bilateralOwnerUserID, confirmRequest(request, bilateralOwnerSpaceID, bilateralConfirmOwnerOp, partyResp.Revision))
	if err != nil {
		t.Fatal(err)
	}

	revokeReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: request.ReportingSpaceID, OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: confirmedResp.Revision, TermsRevision: 1, OperationID: bilateralRevokeOp,
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)},
	}
	revokeResp, err := service.Revoke(ctx, bilateralPartyUserID, revokeReq)
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if revokeResp.State != calendariusmodels.FinancialAgreementStateOffered {
		t.Fatalf("state after revoke=%+v", revokeResp)
	}
	agreement := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, request.AgreementID)
	var partyConfirmation *dbo4calendarius.FinancialConfirmationDbo
	for i := range agreement.Confirmations {
		if agreement.Confirmations[i].Party.SpaceID == string(bilateralPartySpaceID) {
			partyConfirmation = &agreement.Confirmations[i]
		}
	}
	if partyConfirmation == nil || partyConfirmation.RevokedAt == nil {
		t.Fatalf("party confirmation not marked revoked: %+v", agreement.Confirmations)
	}
	ownerGrant, ok := getFinancialAgreementGrant(ctx, db, bilateralOwnerSpaceID, string(bilateralOwnerSpaceID), request.AgreementID)
	if !ok || ownerGrant.RevokedAt == nil {
		t.Fatalf("owner grant not revoked: %+v ok=%v", ownerGrant, ok)
	}
	partyGrant, ok := getFinancialAgreementGrant(ctx, db, bilateralPartySpaceID, string(bilateralOwnerSpaceID), request.AgreementID)
	if !ok || partyGrant.RevokedAt == nil {
		t.Fatalf("party grant not revoked: %+v ok=%v", partyGrant, ok)
	}

	// Revoke replay is idempotent.
	replay, err := service.Revoke(ctx, bilateralPartyUserID, revokeReq)
	if err != nil || replay != revokeResp {
		t.Fatalf("revoke replay=%+v err=%v want=%+v", replay, err, revokeResp)
	}

	// Revoking a party WITHOUT an unrevoked confirmation (space2's confirmation
	// is already revoked above) with a fresh OperationID -> party conflict.
	// Note: this differs from the earlier "revoke replay is idempotent" check,
	// which reused the SAME OperationID and short-circuited on the fingerprint
	// match before ever reaching the party-confirmation check.
	revokePartyAgain := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: request.ReportingSpaceID, OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: revokeResp.Revision, TermsRevision: 1, OperationID: "operation-revoke-party-again",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)},
	}
	if _, err := service.Revoke(ctx, bilateralPartyUserID, revokePartyAgain); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("revoking already-revoked party err=%v", err)
	}

	// The owner's confirmation is still active (only space2 revoked) -- the
	// owner CAN revoke it, which independently exercises the grant-revoke path
	// for a party that still had live evidence.
	revokeOwnerReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(bilateralOwnerSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: revokeResp.Revision, TermsRevision: 1, OperationID: "operation-revoke-owner",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)},
	}
	if _, err := service.Revoke(ctx, bilateralOwnerUserID, revokeOwnerReq); err != nil {
		t.Fatalf("revoking owner's still-active confirmation: %v", err)
	}
	// Now revoking the owner again (already revoked) -> party conflict.
	revokeOwnerAgain := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(bilateralOwnerSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: revokeResp.Revision + 1, TermsRevision: 1, OperationID: "operation-revoke-owner-again",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)},
	}
	if _, err := service.Revoke(ctx, bilateralOwnerUserID, revokeOwnerAgain); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("revoking owner (already revoked) err=%v", err)
	}

	// After revoke, owner Saves changed terms -> TermsRevision bumps, Confirmations cleared.
	changed := request
	changed.ExpectedRevision = revokeResp.Revision + 1 // + the owner's own revoke above
	changed.OperationID = "operation-resave-after-revoke"
	changed.Quantity = 2
	saved, err := service.Save(ctx, bilateralOwnerUserID, changed)
	if err != nil {
		t.Fatalf("save changed terms after revoke: %v", err)
	}
	// A fresh Save always sets TermsRevision equal to the new Revision (Save's
	// snapshot formula is TermsRevision = ExpectedRevision+1, the same formula
	// it uses for Revision) -- it is not a small monotonic "terms edit counter"
	// independent of Revision. The confirm/revoke steps above never touch
	// TermsRevision, so it stayed pinned at 1 until this re-save.
	resavedAgreement := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, request.AgreementID)
	newTermsRevision := saved.Revision
	if resavedAgreement.TermsRevision != newTermsRevision || newTermsRevision == 1 || len(resavedAgreement.Confirmations) != 0 {
		t.Fatalf("resaved agreement=%+v newTermsRevision=%d", resavedAgreement, newTermsRevision)
	}

	// A confirm attempt using the stale TermsRevision (1) must now conflict:
	// the re-saved agreement carries the new TermsRevision.
	staleTermsConfirm := confirmRequest(request, bilateralPartySpaceID, "operation-reconfirm-stale-terms", saved.Revision)
	if _, err := service.Confirm(ctx, bilateralPartyUserID, staleTermsConfirm); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("reconfirm with stale terms revision err=%v", err)
	}

	// Re-confirmation by both parties (with the correct new TermsRevision)
	// writes fresh grants with the new TermsRevision.
	partyRecOp := confirmRequest(request, bilateralPartySpaceID, "operation-reconfirm-party", saved.Revision)
	partyRecOp.TermsRevision = newTermsRevision
	partyResp2, err := service.Confirm(ctx, bilateralPartyUserID, partyRecOp)
	if err != nil {
		t.Fatalf("re-confirm party: %v", err)
	}
	ownerRecOp := confirmRequest(request, bilateralOwnerSpaceID, "operation-reconfirm-owner", partyResp2.Revision)
	ownerRecOp.TermsRevision = newTermsRevision
	ownerResp2, err := service.Confirm(ctx, bilateralOwnerUserID, ownerRecOp)
	if err != nil {
		t.Fatalf("re-confirm owner: %v", err)
	}
	if ownerResp2.State != calendariusmodels.FinancialAgreementStateConfirmed {
		t.Fatalf("state after re-confirmation=%+v", ownerResp2)
	}

	freshOwnerGrant, ok := getFinancialAgreementGrant(ctx, db, bilateralOwnerSpaceID, string(bilateralOwnerSpaceID), request.AgreementID)
	if !ok || freshOwnerGrant.RevokedAt != nil || freshOwnerGrant.TermsRevision != newTermsRevision {
		t.Fatalf("fresh owner grant=%+v ok=%v want termsRevision=%d", freshOwnerGrant, ok, newTermsRevision)
	}
	freshPartyGrant, ok := getFinancialAgreementGrant(ctx, db, bilateralPartySpaceID, string(bilateralOwnerSpaceID), request.AgreementID)
	if !ok || freshPartyGrant.RevokedAt != nil || freshPartyGrant.TermsRevision != newTermsRevision {
		t.Fatalf("fresh party grant=%+v ok=%v want termsRevision=%d", freshPartyGrant, ok, newTermsRevision)
	}
}

// TestReadOfferReturnsConfirmedAgreementForAuthorizedParty is the primary
// agent's assumption beyond the brief's literal text: the counterpart UI
// needs to read a CONFIRMED agreement (not just an offered one) so it can
// offer a Revoke action. ReadOffer originally 404'd once the agreement left
// the offered state; this test pins the extended behaviour.
func TestReadOfferReturnsConfirmedAgreementForAuthorizedParty(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	partyResp, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(request, bilateralPartySpaceID, bilateralConfirmPartyOp, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Confirm(ctx, bilateralOwnerUserID, confirmRequest(request, bilateralOwnerSpaceID, bilateralConfirmOwnerOp, partyResp.Revision)); err != nil {
		t.Fatal(err)
	}

	view, err := service.ReadOffer(ctx, bilateralPartyUserID, FinancialAgreementOfferReadRequest{OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, PartySpaceID: string(bilateralPartySpaceID)})
	if err != nil {
		t.Fatalf("ReadOffer on confirmed agreement: %v", err)
	}
	if view.State != calendariusmodels.FinancialAgreementStateConfirmed {
		t.Fatalf("view=%+v", view)
	}

	// Ended/cancelled (or any other) states remain not-found via ReadOffer;
	// only offered and confirmed are exposed here.
	ownerView, err := service.ReadOffer(ctx, bilateralOwnerUserID, FinancialAgreementOfferReadRequest{OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, PartySpaceID: string(bilateralOwnerSpaceID)})
	if err != nil || ownerView.State != calendariusmodels.FinancialAgreementStateConfirmed {
		t.Fatalf("ownerView=%+v err=%v", ownerView, err)
	}
}

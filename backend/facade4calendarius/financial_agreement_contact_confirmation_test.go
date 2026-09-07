package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// fakeContactUserResolver is a fake facade4calendarius.FinancialAgreementContactUserResolver,
// standing in for facade4contactus.ContactUserResolver -- the real
// implementation lives in contactus and resolves the standard Contactus/
// Invitus userID link. links maps "spaceID\x00contactID" to a userID; an
// absent entry means unclaimed/unknown, matching the real resolver's
// contract of returning "" rather than an error.
type fakeContactUserResolver struct {
	links map[string]string
}

func (f fakeContactUserResolver) ResolveContactUserID(_ context.Context, _ dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (string, error) {
	return f.links[string(spaceID)+"\x00"+contactID], nil
}

const (
	contactPartyOwnerSpaceID = bilateralOwnerSpaceID
	contactPartyOwnerUserID  = bilateralOwnerUserID
	contactPartyContactID    = "contact-c"
	contactPartyLinkedUserID = "userU"
	contactPartyAgreementID  = "agreement-contact"
)

// seedContactPartySpace seeds Space B, owned by the person the contact
// resolves to -- the standard "person has their own family/personal Space"
// shape from the Contactus/Invitus userID link journey.
func seedContactPartySpace(t *testing.T, ctx context.Context, db dal.DB, spaceID coretypes.SpaceID, userID string) {
	t.Helper()
	seedNamedSpace(t, ctx, db, spaceID, userID)
}

// contactOfferRequest builds an offer entirely within the owner's own Space
// (OwnerSpaceID == ReportingSpaceID): the owner's Space receives, and a
// Contact party (not yet known to have any Space of their own) pays. This is
// the "Offer for confirmation" shape from the happening-prices UI, as
// opposed to a hand-typed cross-Space Space-party offer.
func contactOfferRequest(t *testing.T, ctx context.Context, db dal.DB) calendariusmodels.SaveFinancialAgreementRequest {
	t.Helper()
	priceReq := priceRequest(4000)
	priceReq.Prices[0].ID = ""
	priceReq.Prices[0].Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, contactPartyOwnerUserID), priceReq); err != nil {
		t.Fatalf("set happening prices: %v", err)
	}
	happening := dbo4calendarius.NewHappeningEntry(contactPartyOwnerSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	priceID := happening.Data.Prices[0].ID
	_, enrollmentID, err := financialEnrollmentFingerprints(validFinancialEnrollmentRequest("enrollment-operation"))
	if err != nil {
		t.Fatal(err)
	}
	return calendariusmodels.SaveFinancialAgreementRequest{
		OwnerSpaceID: string(contactPartyOwnerSpaceID), ReportingSpaceID: string(contactPartyOwnerSpaceID),
		AgreementID: contactPartyAgreementID, EnrollmentID: enrollmentID, HappeningID: pricesTestHappeningID,
		PriceID: priceID, ExpectedPriceRevision: happening.Data.PriceRevision, Quantity: 1,
		OperationID: "operation-contact-offer", ExpectedRevision: 0,
		State: calendariusmodels.FinancialAgreementStateOffered, ReportingSpaceSide: calendariusmodels.FinancialAgreementSideReceiver,
		Payers:              []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(contactPartyOwnerSpaceID), ContactID: contactPartyContactID}, Shares: 1}},
		Receivers:           []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(contactPartyOwnerSpaceID)}, Shares: 1}},
		ContactAttributions: []calendariusmodels.FinancialAttributionWeight{}, AssetAttributions: []calendariusmodels.FinancialAttributionWeight{},
		EffectiveFromISO: "2026-09-01",
	}
}

func seedContactPartyOffer(t *testing.T, ctx context.Context, db dal.DB, service *FinancialAgreementService) calendariusmodels.SaveFinancialAgreementRequest {
	t.Helper()
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	request := contactOfferRequest(t, ctx, db)
	if _, err := service.Save(ctx, contactPartyOwnerUserID, request); err != nil {
		t.Fatalf("save contact-party offer: %v", err)
	}
	return request
}

func newTestFinancialAgreementServiceWithResolver(db dal.DB, resolver FinancialAgreementContactUserResolver) *FinancialAgreementService {
	service := newTestFinancialAgreementService(db)
	service.ContactUserResolver = resolver
	return service
}

// TestContactPartyConfirmGrantsAndCharges walks the full journey: owner
// offers to a claimed contact, the linked user confirms from THEIR OWN Space
// (never a hand-typed Space ID), both sides get grants recording the exact
// party they stand for, and each side's charge view resolves correctly.
func TestContactPartyConfirmGrantsAndCharges(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	resolver := fakeContactUserResolver{links: map[string]string{string(contactPartyOwnerSpaceID) + "\x00" + contactPartyContactID: contactPartyLinkedUserID}}
	service := newTestFinancialAgreementServiceWithResolver(db, resolver)
	request := seedContactPartyOffer(t, ctx, db, service)

	linkedUserSpaceID := coretypes.SpaceID("spacelinkeduser")
	seedContactPartySpace(t, ctx, db, linkedUserSpaceID, contactPartyLinkedUserID)

	// The linked user reads the offer from THEIR OWN Space via the
	// space-agnostic offer link (owner+agreement only) -- never a hand-typed
	// Space ID -- and gets back which exact party they may act on.
	view, err := service.ReadOffer(ctx, contactPartyLinkedUserID, FinancialAgreementOfferReadRequest{OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, PartySpaceID: string(linkedUserSpaceID)})
	if err != nil {
		t.Fatalf("ReadOffer: %v", err)
	}
	wantParty := calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(contactPartyOwnerSpaceID), ContactID: contactPartyContactID}
	if view.YourParty != wantParty {
		t.Fatalf("YourParty=%+v want=%+v", view.YourParty, wantParty)
	}

	// Owner confirms its own Space-party side first.
	ownerReq := confirmRequest(request, contactPartyOwnerSpaceID, "operation-contact-owner-confirm", 1)
	ownerResp, err := service.Confirm(ctx, contactPartyOwnerUserID, ownerReq)
	if err != nil {
		t.Fatalf("owner confirm: %v", err)
	}
	if ownerResp.State != calendariusmodels.FinancialAgreementStateOffered {
		t.Fatalf("state after owner-only confirmation=%+v", ownerResp)
	}

	// The linked user confirms the Contact party from their own Space --
	// authorization comes from the resolver's userID link, not a Space claim.
	contactConfirm := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(linkedUserSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: ownerResp.Revision, TermsRevision: 1, OperationID: "operation-contact-confirm",
		Party: wantParty,
	}
	contactResp, err := service.Confirm(ctx, contactPartyLinkedUserID, contactConfirm)
	if err != nil {
		t.Fatalf("contact confirm: %v", err)
	}
	if contactResp.State != calendariusmodels.FinancialAgreementStateConfirmed {
		t.Fatalf("state after both confirmations=%+v", contactResp)
	}

	ownerGrant, ok := getFinancialAgreementGrant(ctx, db, contactPartyOwnerSpaceID, string(contactPartyOwnerSpaceID), request.AgreementID)
	if !ok || ownerGrant.RevokedAt != nil || ownerGrant.Party.Kind != calendariusmodels.FinancialPartyKindSpace {
		t.Fatalf("owner grant=%+v ok=%v", ownerGrant, ok)
	}
	linkedGrant, ok := getFinancialAgreementGrant(ctx, db, linkedUserSpaceID, string(contactPartyOwnerSpaceID), request.AgreementID)
	if !ok || linkedGrant.RevokedAt != nil || linkedGrant.Party.Kind != calendariusmodels.FinancialPartyKindContact || linkedGrant.Party.ContactID != contactPartyContactID {
		t.Fatalf("linked-user grant=%+v ok=%v", linkedGrant, ok)
	}

	// The linked user's Space sees an expense charge -- resolved through the
	// grant even though its own SpaceID never appears in the stored Payers
	// entry (that entry's SpaceID is the owner's, storage addressing only).
	partyPage, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, contactPartyLinkedUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(linkedUserSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("linked-user list charges: %v", err)
	}
	if len(partyPage.Charges) != 1 || partyPage.Charges[0].Direction != calendariusmodels.FinancialChargeDirectionExpense || partyPage.Charges[0].AmountMinor == nil || *partyPage.Charges[0].AmountMinor != 4000 {
		t.Fatalf("linked-user charges=%+v", partyPage.Charges)
	}

	ownerPage, err := NewFinancialOccurrenceProvider(db).ListFinancialAgreementCharges(ctx, contactPartyOwnerUserID, calendariusmodels.FinancialAgreementChargeQuery{
		ReportingSpaceID: string(contactPartyOwnerSpaceID), FromMonthISO: "2026-09", Months: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("owner list charges: %v", err)
	}
	if len(ownerPage.Charges) != 1 || ownerPage.Charges[0].Direction != calendariusmodels.FinancialChargeDirectionIncome || ownerPage.Charges[0].AmountMinor == nil || *ownerPage.Charges[0].AmountMinor != 4000 {
		t.Fatalf("owner charges=%+v", ownerPage.Charges)
	}
	if ownerPage.Charges[0].ChargeID != partyPage.Charges[0].ChargeID {
		t.Fatalf("chargeID mismatch owner=%s party=%s", ownerPage.Charges[0].ChargeID, partyPage.Charges[0].ChargeID)
	}

	// Revoke by the linked user from THEIR Space returns to offered and
	// revokes both grants.
	revokeReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(linkedUserSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: contactResp.Revision, TermsRevision: 1, OperationID: "operation-contact-revoke",
		Party: wantParty,
	}
	revokeResp, err := service.Revoke(ctx, contactPartyLinkedUserID, revokeReq)
	if err != nil {
		t.Fatalf("contact revoke: %v", err)
	}
	if revokeResp.State != calendariusmodels.FinancialAgreementStateOffered {
		t.Fatalf("state after revoke=%+v", revokeResp)
	}
	if ownerGrant, ok = getFinancialAgreementGrant(ctx, db, contactPartyOwnerSpaceID, string(contactPartyOwnerSpaceID), request.AgreementID); !ok || ownerGrant.RevokedAt == nil {
		t.Fatalf("owner grant not revoked: %+v ok=%v", ownerGrant, ok)
	}
	if linkedGrant, ok = getFinancialAgreementGrant(ctx, db, linkedUserSpaceID, string(contactPartyOwnerSpaceID), request.AgreementID); !ok || linkedGrant.RevokedAt == nil {
		t.Fatalf("linked-user grant not revoked: %+v ok=%v", linkedGrant, ok)
	}
}

// TestContactPartyConfirmRejectsUnclaimedContact covers the "contact has not
// claimed an invite yet" case: the resolver returns "" and confirmation is
// refused as a party conflict, never silently authorized.
func TestContactPartyConfirmRejectsUnclaimedContact(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	resolver := fakeContactUserResolver{links: map[string]string{}}
	service := newTestFinancialAgreementServiceWithResolver(db, resolver)
	request := seedContactPartyOffer(t, ctx, db, service)

	someSpace := coretypes.SpaceID("spacesomeone")
	seedContactPartySpace(t, ctx, db, someSpace, "someone")

	confirm := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(someSpace), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-unclaimed",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(contactPartyOwnerSpaceID), ContactID: contactPartyContactID},
	}
	if _, err := service.Confirm(ctx, "someone", confirm); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("unclaimed contact confirm err=%v", err)
	}
	if _, err := service.ReadOffer(ctx, "someone", FinancialAgreementOfferReadRequest{OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, PartySpaceID: string(someSpace)}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("unclaimed contact ReadOffer err=%v", err)
	}
}

// TestContactPartyConfirmRejectsWrongUser covers the case where the resolver
// links the contact to a DIFFERENT userID than the caller -- the caller must
// be the exact linked person, not merely a member of some Space.
func TestContactPartyConfirmRejectsWrongUser(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	resolver := fakeContactUserResolver{links: map[string]string{string(contactPartyOwnerSpaceID) + "\x00" + contactPartyContactID: contactPartyLinkedUserID}}
	service := newTestFinancialAgreementServiceWithResolver(db, resolver)
	request := seedContactPartyOffer(t, ctx, db, service)

	impostorSpace := coretypes.SpaceID("spaceimpostor")
	seedContactPartySpace(t, ctx, db, impostorSpace, "impostor")

	confirm := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(impostorSpace), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-wrong-user",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(contactPartyOwnerSpaceID), ContactID: contactPartyContactID},
	}
	if _, err := service.Confirm(ctx, "impostor", confirm); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("wrong-user confirm err=%v", err)
	}
}

// TestContactPartyConfirmRejectsNonMember covers a caller who is not even a
// member of the Space they claim to confirm from -- rejected before any
// party/resolver logic runs, same as the Space-party case.
func TestContactPartyConfirmRejectsNonMember(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	resolver := fakeContactUserResolver{links: map[string]string{string(contactPartyOwnerSpaceID) + "\x00" + contactPartyContactID: contactPartyLinkedUserID}}
	service := newTestFinancialAgreementServiceWithResolver(db, resolver)
	request := seedContactPartyOffer(t, ctx, db, service)

	linkedUserSpaceID := coretypes.SpaceID("spacelinkeduser")
	seedContactPartySpace(t, ctx, db, linkedUserSpaceID, contactPartyLinkedUserID)

	confirm := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(linkedUserSpaceID), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-non-member",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(contactPartyOwnerSpaceID), ContactID: contactPartyContactID},
	}
	if _, err := service.Confirm(ctx, "not-a-member-of-linked-space", confirm); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("non-member confirm err=%v", err)
	}
}

// TestContactPartyConfirmRejectsWhenResolverUnavailable covers the
// composition-time guard: a nil resolver (never configured) must never be
// treated as an authorization bypass.
func TestContactPartyConfirmRejectsWhenResolverUnavailable(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service := newTestFinancialAgreementService(db) // ContactUserResolver left nil
	request := seedContactPartyOffer(t, ctx, db, service)

	someSpace := coretypes.SpaceID("spacesomeoneelse")
	seedContactPartySpace(t, ctx, db, someSpace, "someone-else")

	confirm := calendariusmodels.ConfirmFinancialAgreementRequest{
		ReportingSpaceID: string(someSpace), OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID,
		ExpectedRevision: 1, TermsRevision: 1, OperationID: "operation-no-resolver",
		Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(contactPartyOwnerSpaceID), ContactID: contactPartyContactID},
	}
	if _, err := service.Confirm(ctx, "someone-else", confirm); !errors.Is(err, errFinancialAgreementContactResolverUnavailable) {
		t.Fatalf("no-resolver confirm err=%v", err)
	}
}

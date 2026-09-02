package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// TestAddParticipantsRefusesForeignSpaceContactRef is bypass B', path 2.
//
// happening_contact_add builds an ItemRef straight from the caller-supplied
// ShortSpaceModuleItemRef. A SpaceID equal to the request's own is normalised
// away to a same-space ref; a DIFFERENT one produces a full cross-space ref that
// was persisted unchecked. So a caller could attach a contact from an
// organisation it holds no authority in to its own happening -- a phantom roster
// entry today, and a self-service grant once a Window is derived from such a
// link.
func TestAddParticipantsRefusesForeignSpaceContactRef(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "contact1")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: "contact1"},
			{ID: "victimcontact", SpaceID: coretypes.SpaceID("otherschool")},
		},
	}

	// Pre-fix this reaches getHappeningContactRecords, which loads the contact
	// from the CALLER-SUPPLIED spaceID -- so the failure is "contact not found",
	// proving the cross-space READ happened. Post-fix the guard runs first and
	// the read never occurs, which is what closes the existence oracle as well as
	// the forged ref.
	err := AddParticipantsToHappening(ctxWithUser, request)
	if err == nil {
		t.Fatal("BUG (B'): a caller attached a contact from a foreign Space to its own happening")
	}
	if strings.Contains(err.Error(), "contact not found") {
		t.Fatalf("BUG (B'): the foreign-Space contact was FETCHED before any refusal --"+
			" that read is an existence oracle over another organisation's contacts: %v", err)
	}
	if !errors.Is(err, facade.ErrForbidden) {
		t.Fatalf("a policy refusal must wrap ErrForbidden (403), got: %v", err)
	}
	if !strings.Contains(err.Error(), "victimcontact") {
		t.Fatalf("the refusal must name the offending ref, got: %v", err)
	}
}

// TestRemoveParticipantsRefusesForeignSpaceContactRef covers the sibling path,
// which builds the same cross-space ref from the same caller-supplied field.
func TestRemoveParticipantsRefusesForeignSpaceContactRef(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "contact1")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: "victimcontact", SpaceID: coretypes.SpaceID("otherschool")},
		},
	}

	err := RemoveParticipantsFromHappening(ctxWithUser, request)
	if err == nil {
		t.Fatal("BUG (B'): the remove path also accepted a foreign-Space contact ref")
	}
	if !errors.Is(err, facade.ErrForbidden) {
		t.Fatalf("a policy refusal must wrap ErrForbidden (403), got: %v", err)
	}
}

// TestAddParticipantsAllowsExplicitOwnSpaceRef is the compatibility contract.
// A client that spells out its OWN spaceID must keep working -- that shape is
// normalised to a same-space ref and is not the attack.
func TestAddParticipantsAllowsExplicitOwnSpaceRef(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "contact1")

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: "contact1", SpaceID: pricesTestSpaceID},
		},
	}
	if err := AddParticipantsToHappening(ctxWithUser, request); err != nil {
		t.Fatalf("an explicit own-space ref must still be accepted: %v", err)
	}
}

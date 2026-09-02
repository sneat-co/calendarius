package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/validation"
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

// TestAddParticipantsRefusesSpaceSuffixSmuggledInTheID is B'-GAP-2 on the
// calendarius side.
//
// The space guard skipped any ref whose SpaceID was empty, treating it as
// "same-space". But the forged space can ride in the ID field instead:
// {ID: "victim@otherschool", SpaceID: ""} took the same-space branch, so the
// guard never ran -- and the "@" then reached the record-key constructor and
// panicked, a remote 500.
//
// Two independent fixes now cover it: ShortSpaceModuleItemRef.Validate refuses a
// space suffix in a bare ID (core-modules v0.69.2), and this guard no longer
// short-circuits on an empty SpaceID -- every ref goes through the shared space
// rule, which parses the suffix out of the ItemID.
func TestAddParticipantsRefusesSpaceSuffixSmuggledInTheID(t *testing.T) {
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
			{ID: "victim@otherschool"}, // NB SpaceID deliberately EMPTY
		},
	}

	var err error
	if !assertNotPanics(t, func() { err = AddParticipantsToHappening(ctxWithUser, request) }) {
		return
	}
	if err == nil {
		t.Fatal("BUG (B'-GAP-2): a space suffix smuggled in the ID was accepted")
	}
	if !isBadRequestOrForbidden(err) {
		t.Fatalf("the 500 must become a clean 4xx, got: %v", err)
	}
}

func assertNotPanics(t *testing.T, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("BUG (B'-GAP-2): a space suffix in the bare ID panicked -- remote 500: %v", r)
			ok = false
		}
	}()
	f()
	return true
}

func isBadRequestOrForbidden(err error) bool {
	return errors.Is(err, facade.ErrForbidden) || validation.IsBadRequestError(err)
}

// TestCreateHappeningRefusesCallerSuppliedForeignRelatedRefs is B'-GAP-1.
//
// PR #62 gated the participant add/remove paths, but create_happening copies
// request.Happening.WithRelated VERBATIM into the new record. So the same forged
// cross-space ref that add/remove now refuse could simply be supplied at
// creation time instead -- the map passes WithRelated.Validate, which checks
// shape and not authority.
func TestCreateHappeningRefusesCallerSuppliedForeignRelatedRefs(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db) // also seeds the calendarius module record

	brief := &dbo4calendarius.HappeningBrief{}
	brief.Type = dbo4calendarius.HappeningTypeRecurring
	brief.Kind = dbo4calendarius.HappeningKindActivity
	brief.Status = dbo4calendarius.HappeningStatusActive
	brief.Title = "Forged"
	brief.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		}},
	}
	brief.Related = dbo4linkage.RelatedModules{
		"contactus": {"contacts": {"victimcontact@otherschool": &dbo4linkage.RelatedItem{}}},
	}

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	_, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	})

	if err == nil {
		t.Fatal("BUG (B'-GAP-1): create_happening persisted a caller-supplied cross-space related ref")
	}
	if !isBadRequestOrForbidden(err) {
		t.Fatalf("the refusal must be a clean 4xx, got: %v", err)
	}
	if !strings.Contains(err.Error(), "victimcontact@otherschool") {
		t.Fatalf("the refusal must name the offending key, got: %v", err)
	}
}

// TestCreateHappeningAllowsSameSpaceRelatedRefs is the compatibility contract.
func TestCreateHappeningAllowsSameSpaceRelatedRefs(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db) // also seeds the calendarius module record
	seedContacts(t, ctx, db, "contact1")

	brief := &dbo4calendarius.HappeningBrief{}
	brief.Type = dbo4calendarius.HappeningTypeRecurring
	brief.Kind = dbo4calendarius.HappeningKindActivity
	brief.Status = dbo4calendarius.HappeningStatusActive
	brief.Title = "Legit"
	brief.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		}},
	}
	brief.Related = dbo4linkage.RelatedModules{
		"contactus": {"contacts": {"contact1": &dbo4linkage.RelatedItem{}}},
	}

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	if _, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    brief,
	}); err != nil {
		t.Fatalf("a same-space related ref must still be accepted: %v", err)
	}
}

package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// The grant matrix: every show role and every existing role, on every route
// that writes a participant role, for every kind of actor.

const (
	actorOwner     = "owner"
	actorAdmin     = "admin"
	actorMember    = "member"
	actorHost      = "host-contact"
	actorModerator = "moderator-contact"
	actorOutsider  = "non-member"

	grantsTarget  = "ctarget" // a contact the request gives a role to
	grantsHeld    = "cheld"   // a contact that already holds the role the request takes away
	grantsDate    = "2020-01-02"
	grantsSlotID  = "weekly"
	grantsNewSlot = "extra"
)

var grantsActors = []string{actorOwner, actorAdmin, actorMember, actorHost, actorModerator, actorOutsider}

// grantsUser is the user ID of an actor, and grantsContactOf its contact.
func grantsUser(actor string) string { return "u" + strings.ReplaceAll(actor, "-", "") }

var grantsContactOf = map[string]string{
	actorOwner:     "cowner",
	actorAdmin:     "cadmin",
	actorMember:    "cmember",
	actorHost:      "chost",
	actorModerator: "cmoderator",
}

// expectedMayChange is the owner's rule (2026-11-15), written out once more
// independently of the code under test. onNewEntry: the entry is being
// created, so nobody holds a role on it yet.
func expectedMayChange(actor, role string, onNewEntry bool) bool {
	if actor == actorOutsider {
		return false // not a member of the Space: refused before any role check
	}
	if !dbo4calendarius.IsHappeningShowRole(role) {
		return true // existing roles: any member, as before
	}
	if actor == actorOwner || actor == actorAdmin {
		return true
	}
	if onNewEntry {
		return false
	}
	switch role {
	case dbo4calendarius.HappeningParticipantRoleModerator:
		return actor == actorHost
	case dbo4calendarius.HappeningParticipantRoleCaller, dbo4calendarius.HappeningParticipantRoleSpeaker:
		return actor == actorHost || actor == actorModerator
	default:
		return false
	}
}

func grantsRelated(contactRoles map[string][]string) dbo4linkage.RelatedModules {
	items := make(dbo4linkage.RelatedItems, len(contactRoles))
	for contactID, roles := range contactRoles {
		rolesOfItem := make(dbo4linkage.RelationshipRoles, len(roles))
		for _, role := range roles {
			rolesOfItem[role] = &dbo4linkage.RelationshipRole{}
		}
		items[contactID] = &dbo4linkage.RelatedItem{RolesOfItem: rolesOfItem}
	}
	return dbo4linkage.RelatedModules{
		dbo4calendarius.ParticipantRolesModuleID: {dbo4calendarius.ParticipantRolesCollectionID: items},
	}
}

func grantsWeeklySlot(rel dbo4linkage.RelatedModules) *dbo4calendarius.HappeningSlot {
	return &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		},
		WithRelated: dbo4linkage.WithRelated{Related: rel},
	}
}

func grantsOnceSlot(rel dbo4linkage.RelatedModules) dbo4calendarius.HappeningSlot {
	return dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Date: grantsDate, Time: "17:00"},
				End:   dbo4calendarius.DateTime{Time: "18:00"},
			},
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
		WithRelated: dbo4linkage.WithRelated{Related: rel},
	}
}

// grantsWorld seeds a Space with one contact per actor (owner and admin by
// their Space roles), a recurring show whose entry has c-host as host and
// c-moderator as moderator, and c-held holding heldRole on the entry, on the
// weekly slot and on the day adjustment of grantsDate.
func grantsWorld(t *testing.T, heldRole string, withContacts bool) (context.Context, dal.DB) {
	t.Helper()
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())

	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = grantsUser(actorOwner)
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	for _, actor := range grantsActors {
		if actor != actorOutsider {
			space.Data.UserIDs = append(space.Data.UserIDs, grantsUser(actor))
		}
	}

	contacts := new(contactusSpaceProjection)
	contacts.Contacts = map[string]*briefs4contactus.ContactBrief{}
	for actor, contactID := range grantsContactOf {
		brief := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: contactID}
		brief.UserID = grantsUser(actor)
		brief.Roles = []string{const4contactus.SpaceMemberRoleMember}
		switch actor {
		case actorOwner:
			brief.Roles = append(brief.Roles, const4contactus.SpaceMemberRoleOwner)
		case actorAdmin:
			brief.Roles = append(brief.Roles, const4contactus.SpaceMemberRoleAdmin)
		}
		contacts.Contacts[contactID] = brief
	}

	entry := grantsRelated(map[string][]string{
		"chost":      {dbo4calendarius.HappeningParticipantRoleHost},
		"cmoderator": {dbo4calendarius.HappeningParticipantRoleModerator},
		grantsHeld:   {heldRole},
	})
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Thursday show"
	happening.UserIDs = space.Data.UserIDs
	happening.Related = entry
	happening.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		grantsSlotID: grantsWeeklySlot(grantsRelated(map[string][]string{grantsHeld: {heldRole}})),
	}
	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	brief := &dbo4calendarius.CalendarHappeningBrief{HappeningBase: happening.HappeningBase}
	brief.Related = grantsRelated(map[string][]string{
		"chost":      {dbo4calendarius.HappeningParticipantRoleHost},
		"cmoderator": {dbo4calendarius.HappeningParticipantRoleModerator},
		grantsHeld:   {heldRole},
	})
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{pricesTestHappeningID: brief}

	day := new(dbo4calendarius.CalendarDayDbo)
	adjustment := grantsOnceSlot(grantsRelated(map[string][]string{grantsHeld: {heldRole}}))
	day.HappeningIDs = []string{pricesTestHappeningID}
	day.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{
		pricesTestHappeningID: {Slots: map[string]*dbo4calendarius.SlotAdjustment{grantsSlotID: {Adjustment: &adjustment}}},
	}

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		records := []dalrecord.Record{
			space.Record,
			dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening),
			dalrecord.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo),
			dalrecord.NewRecordWithData(dbo4calendarius.NewCalendarDayKey(pricesTestSpaceID, grantsDate), day),
		}
		if withContacts {
			records = append(records, dalrecord.NewRecordWithData(
				coretypes.NewSpaceModuleKey(pricesTestSpaceID, const4contactus.ExtensionID), contacts))
		}
		for _, r := range records {
			if err := tx.Set(ctx, r); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedContacts(t, ctx, db, grantsTarget, grantsHeld, "chost", "cmoderator")
	return ctx, db
}

func happeningRequest() dto4calendarius.HappeningRequest {
	return dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  pricesTestHappeningID,
	}
}

func readHappening(t *testing.T, ctx context.Context, db dal.DB) *dbo4calendarius.HappeningDbo {
	t.Helper()
	happening := new(dbo4calendarius.HappeningDbo)
	if err := db.Get(ctx, dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	return happening
}

func readAdjustment(t *testing.T, ctx context.Context, db dal.DB) *dbo4calendarius.HappeningSlot {
	t.Helper()
	day := new(dbo4calendarius.CalendarDayDbo)
	if err := db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewCalendarDayKey(pricesTestSpaceID, grantsDate), day)); err != nil {
		t.Fatalf("read day: %v", err)
	}
	_, slot := day.GetAdjustment(pricesTestHappeningID, grantsSlotID)
	return slot.Adjustment
}

func holds(rel dbo4linkage.RelatedModules, contactID, role string) bool {
	item := rel[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
	return item != nil && item.RolesOfItem[role] != nil
}

// grantsRoute runs one route as the actor and reports whether the change it
// asked for is in storage afterwards.
type grantsRoute struct {
	name       string
	onNewEntry bool
	run        func(ctx facade.ContextWithUser, role string) error
	applied    func(t *testing.T, ctx context.Context, db dal.DB, role string) bool
}

var grantsRoutes = []grantsRoute{
	{
		name: "create_happening", onNewEntry: true,
		run: func(ctx facade.ContextWithUser, role string) error {
			_, err := createHappeningWithRelated(ctx, grantsRelated(map[string][]string{grantsTarget: {role}}))
			return err
		},
	},
	{
		name: "create_happening slot", onNewEntry: true,
		run: func(ctx facade.ContextWithUser, role string) error {
			brief := recurringHappeningBriefWithTags()
			brief.Slots["weekly"].Related = grantsRelated(map[string][]string{grantsTarget: {role}})
			_, err := CreateHappening(ctx, dto4calendarius.CreateHappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID}, Happening: brief,
			})
			return err
		},
	},
	{
		name: "add_participants",
		run: func(ctx facade.ContextWithUser, role string) error {
			return AddParticipantsToHappening(ctx, addParticipantsRequest(contactRefWithRole(grantsTarget, role)))
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return holds(readHappening(t, ctx, db).Related, grantsTarget, role)
		},
	},
	{
		name: "remove_participants",
		run: func(ctx facade.ContextWithUser, role string) error {
			return RemoveParticipantsFromHappening(ctx, removeParticipantsRequest(
				dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld}))
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return !holds(readHappening(t, ctx, db).Related, grantsHeld, role)
		},
	},
	{
		name: "add_slot",
		run: func(ctx facade.ContextWithUser, role string) error {
			return UpdateHappeningSlot(ctx, AddSlot, dto4calendarius.HappeningSlotRequest{
				HappeningRequest: happeningRequest(),
				Slot: dto4calendarius.HappeningSlotWithID{
					ID: grantsNewSlot, HappeningSlot: *grantsWeeklySlot(grantsRelated(map[string][]string{grantsTarget: {role}})),
				},
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			slot := readHappening(t, ctx, db).Slots[grantsNewSlot]
			return slot != nil && holds(slot.Related, grantsTarget, role)
		},
	},
	{
		name: "update_slot grant",
		run: func(ctx facade.ContextWithUser, role string) error {
			return UpdateHappeningSlot(ctx, UpdateSlot, dto4calendarius.HappeningSlotRequest{
				HappeningRequest: happeningRequest(),
				Slot: dto4calendarius.HappeningSlotWithID{ID: grantsSlotID, HappeningSlot: *grantsWeeklySlot(
					grantsRelated(map[string][]string{grantsHeld: {role}, grantsTarget: {role}}))},
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return holds(readHappening(t, ctx, db).Slots[grantsSlotID].Related, grantsTarget, role)
		},
	},
	{
		name: "update_slot revoke",
		run: func(ctx facade.ContextWithUser, role string) error {
			return UpdateHappeningSlot(ctx, UpdateSlot, dto4calendarius.HappeningSlotRequest{
				HappeningRequest: happeningRequest(),
				Slot:             dto4calendarius.HappeningSlotWithID{ID: grantsSlotID, HappeningSlot: *grantsWeeklySlot(nil)},
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return !holds(readHappening(t, ctx, db).Slots[grantsSlotID].Related, grantsHeld, role)
		},
	},
	{
		name: "adjust_slot grant",
		run: func(ctx facade.ContextWithUser, role string) error {
			return AdjustSlot(ctx, dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: happeningRequest(), Date: grantsDate,
				Slot: dto4calendarius.HappeningSlotWithID{ID: grantsSlotID,
					HappeningSlot: grantsOnceSlot(grantsRelated(map[string][]string{grantsHeld: {role}, grantsTarget: {role}}))},
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return holds(readAdjustment(t, ctx, db).Related, grantsTarget, role)
		},
	},
	{
		name: "adjust_slot revoke",
		run: func(ctx facade.ContextWithUser, role string) error {
			return AdjustSlot(ctx, dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: happeningRequest(), Date: grantsDate,
				Slot: dto4calendarius.HappeningSlotWithID{ID: grantsSlotID, HappeningSlot: grantsOnceSlot(nil)},
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return !holds(readAdjustment(t, ctx, db).Related, grantsHeld, role)
		},
	},
}

// TestShowRoleGrantMatrix runs every role on every route for every actor.
func TestShowRoleGrantMatrix(t *testing.T) {
	for _, role := range dbo4calendarius.HappeningParticipantWellKnownRoles {
		for _, route := range grantsRoutes {
			for _, actor := range grantsActors {
				t.Run(fmt.Sprintf("%s/%s/%s", role, route.name, actor), func(t *testing.T) {
					ctx, db := grantsWorld(t, role, true)
					err := route.run(facade.NewContextWithUserID(ctx, grantsUser(actor)), role)
					want := expectedMayChange(actor, role, route.onNewEntry)
					if want {
						if err != nil {
							t.Fatalf("refused, want allowed: %v", err)
						}
					} else if !errors.Is(err, facade.ErrUnauthorized) {
						t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
					}
					if route.applied != nil && route.applied(t, ctx, db, role) != want {
						t.Errorf("stored change = %v, want %v", !want, want)
					}
				})
			}
		}
	}
}

// TestExistingRolesNeedNoContactList: the four existing roles keep the
// any-member rule exactly, including in a Space with no contactus record, so
// they read nothing new.
func TestExistingRolesNeedNoContactList(t *testing.T) {
	for _, role := range []string{
		dbo4calendarius.HappeningParticipantRoleParticipant, dbo4calendarius.HappeningParticipantRoleTeacher,
		dbo4calendarius.HappeningParticipantRoleOrganizer, dbo4calendarius.HappeningParticipantRoleAssistant,
	} {
		for _, route := range grantsRoutes {
			t.Run(role+"/"+route.name, func(t *testing.T) {
				ctx, db := grantsWorld(t, role, false)
				if err := route.run(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), role); err != nil {
					t.Fatalf("a member was refused %q on %s: %v", role, route.name, err)
				}
				if route.applied != nil && !route.applied(t, ctx, db, role) {
					t.Errorf("%q on %s was not stored", role, route.name)
				}
			})
		}
	}
}

// TestShowRolesRefusedWithoutContactList: with no contactus record nobody is
// an owner, admin, host or moderator, so every show-role change is refused.
func TestShowRolesRefusedWithoutContactList(t *testing.T) {
	ctx, _ := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, false)
	err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)),
		addParticipantsRequest(contactRefWithRole(grantsTarget, dbo4calendarius.HappeningParticipantRoleCaller)))
	if !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
	}
}

// TestShowRoleSelfGrant: a request can never raise its own author. A host may
// not make themself host; a member may not make themself caller; a moderator
// may not make themself moderator or host. Where the rule itself allows the
// change (a moderator naming themself speaker), self is no exception.
func TestShowRoleSelfGrant(t *testing.T) {
	for _, tt := range []struct {
		actor, role string
		allowed     bool
	}{
		{actorHost, dbo4calendarius.HappeningParticipantRoleHost, false},
		{actorMember, dbo4calendarius.HappeningParticipantRoleCaller, false},
		{actorMember, dbo4calendarius.HappeningParticipantRoleHost, false},
		{actorModerator, dbo4calendarius.HappeningParticipantRoleModerator, false},
		{actorModerator, dbo4calendarius.HappeningParticipantRoleHost, false},
		{actorModerator, dbo4calendarius.HappeningParticipantRoleSpeaker, true},
		{actorHost, dbo4calendarius.HappeningParticipantRoleModerator, true},
		{actorAdmin, dbo4calendarius.HappeningParticipantRoleHost, true},
	} {
		t.Run(tt.actor+"/"+tt.role, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, true)
			self := grantsContactOf[tt.actor]
			seedContacts(t, ctx, db, self)
			heldBefore := holds(readHappening(t, ctx, db).Related, self, tt.role)
			err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(tt.actor)),
				addParticipantsRequest(contactRefWithRole(self, tt.role)))
			if tt.allowed != (err == nil) {
				t.Fatalf("err = %v, want allowed = %v", err, tt.allowed)
			}
			if got := holds(readHappening(t, ctx, db).Related, self, tt.role); got != (heldBefore || tt.allowed) {
				t.Errorf("stored = %v, want %v", got, heldBefore || tt.allowed)
			}
		})
	}
}

// TestRemoveParticipantsSaysItRemovesEveryRole: refusing a plain member who
// removes a host names the role, who may remove it, and why a removal counts.
func TestRemoveParticipantsSaysItRemovesEveryRole(t *testing.T) {
	ctx, _ := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleHost, true)
	err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(actorMember)),
		removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld}))
	for _, want := range []string{`"host"`, "owner or admins", "remove", "removes every role of a contact"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v does not say %s", err, want)
		}
	}
}

// TestUpdateSlotKeepingAShowRoleNeedsNoAuthority: rewriting a slot that keeps
// its show roles as they are is no change to them.
func TestUpdateSlotKeepingAShowRoleNeedsNoAuthority(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleHost, true)
	err := UpdateHappeningSlot(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), UpdateSlot,
		dto4calendarius.HappeningSlotRequest{
			HappeningRequest: happeningRequest(),
			Slot: dto4calendarius.HappeningSlotWithID{ID: grantsSlotID, HappeningSlot: *grantsWeeklySlot(
				grantsRelated(map[string][]string{grantsHeld: {dbo4calendarius.HappeningParticipantRoleHost}}))},
		})
	if err != nil {
		t.Fatal(err)
	}
	if !holds(readHappening(t, ctx, db).Slots[grantsSlotID].Related, grantsHeld, dbo4calendarius.HappeningParticipantRoleHost) {
		t.Error("the host on the slot was lost")
	}
}

func TestActorContactTakesTheLeastAuthorityDuplicate(t *testing.T) {
	brief := func(userID string, roles ...string) *briefs4contactus.ContactBrief {
		b := &briefs4contactus.ContactBrief{}
		b.UserID = userID
		b.Roles = roles
		return b
	}
	contacts := map[string]*briefs4contactus.ContactBrief{
		"a-admin":  brief("u1", const4contactus.SpaceMemberRoleAdmin),
		"z-member": brief("u1", const4contactus.SpaceMemberRoleMember),
		"b-member": brief("u1", const4contactus.SpaceMemberRoleMember),
		"nil":      nil,
		"unbound":  brief(""),
	}
	if id, _ := actorContact(contacts, "u1"); id != "b-member" {
		t.Errorf("actorContact = %q, want b-member", id)
	}
	if id, b := actorContact(contacts, ""); id != "" || b != nil {
		t.Errorf("no user must map to no contact, got %q", id)
	}
	if id, _ := actorContact(map[string]*briefs4contactus.ContactBrief{
		"x-owner": brief("u2", const4contactus.SpaceMemberRoleOwner),
		"y-admin": brief("u2", const4contactus.SpaceMemberRoleAdmin),
	}, "u2"); id != "x-owner" {
		t.Errorf("with only elevated duplicates the order is by ID, got %q", id)
	}
}

// failingGetTx fails every read.
type failingGetTx struct {
	dal.ReadSession
	err error
}

func (v failingGetTx) Get(context.Context, dalrecord.Record) error { return v.err }

func TestAuthorizeShowRoleChangesReportsAReadFailure(t *testing.T) {
	outage := errors.New("outage")
	err := authorizeShowRoleChanges(context.Background(), failingGetTx{err: outage}, pricesTestSpaceID, "u1", nil,
		[]showRoleChange{{contactID: "c1", role: dbo4calendarius.HappeningParticipantRoleCaller}})
	if !errors.Is(err, outage) {
		t.Fatalf("err = %v, want the outage", err)
	}
	if err := authorizeShowRoleChanges(context.Background(), failingGetTx{err: outage}, pricesTestSpaceID, "u1", nil, nil); err != nil {
		t.Fatalf("no change must read nothing, got %v", err)
	}
}

func TestShowRoleChangesBetween(t *testing.T) {
	host, caller := dbo4calendarius.HappeningParticipantRoleHost, dbo4calendarius.HappeningParticipantRoleCaller
	got := showRoleChangesBetween(
		grantsRelated(map[string][]string{"a": {host, "teacher"}, "b": {caller}}),
		grantsRelated(map[string][]string{"a": {"teacher"}, "b": {caller, host}, "c": {caller}}),
	)
	want := []showRoleChange{
		{contactID: "a", role: host, removed: true},
		{contactID: "b", role: host},
		{contactID: "c", role: caller},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestRefuseShowRolesInRelated(t *testing.T) {
	if err := refuseShowRolesInRelated(grantsRelated(map[string][]string{"a": {"teacher"}})); err != nil {
		t.Fatal(err)
	}
	err := refuseShowRolesInRelated(grantsRelated(map[string][]string{"b": {"speaker"}, "a": {"host", "teacher"}}))
	if err == nil || !strings.Contains(err.Error(), `related.contactus.contacts.a.rolesOfItem: the show role "host"`) {
		t.Errorf("err = %v", err)
	}
}

// TestAMemberWithoutAContactGetsNoAuthority: a Space member the contact list
// does not bind to any contact is neither admin nor staff.
func TestAMemberWithoutAContactGetsNoAuthority(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, true)
	err := db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return authorizeShowRoleChanges(ctx, tx, pricesTestSpaceID, "unbounduser", nil,
			[]showRoleChange{{contactID: grantsTarget, role: dbo4calendarius.HappeningParticipantRoleSpeaker}})
	})
	if !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
	}
}

func TestShowRoleChangesBetweenOrdersRolesOfOneContact(t *testing.T) {
	got := showRoleChangesBetween(nil, grantsRelated(map[string][]string{"a": {"speaker", "caller", "host"}}))
	want := []showRoleChange{{contactID: "a", role: "caller"}, {contactID: "a", role: "host"}, {contactID: "a", role: "speaker"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// TestScheduledResponsibilityRefusesShowRoles: /v0/responsibilities/create
// stored any role key; it may not carry a show role, and keeps every other.
func TestScheduledResponsibilityRefusesShowRoles(t *testing.T) {
	for _, role := range dbo4calendarius.HappeningParticipantWellKnownRoles {
		t.Run(role, func(t *testing.T) {
			ctx, _, f := newResponsibilityFacade(t)
			_, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace),
				calendariusmodels.CreateScheduledResponsibilityRequest{
					RequestID: "with-" + role,
					Spec:      responsibilitySpec(),
					HappeningFields: &calendariusmodels.ResponsibilityHappeningFields{
						Related: json.RawMessage(`{"contactus":{"contacts":{"a":{"rolesOfItem":{"` + role + `":{}}}}}}`),
					},
				})
			if dbo4calendarius.IsHappeningShowRole(role) {
				if !errors.Is(err, contract4calendarius.ErrResponsibilityInvalid) || !strings.Contains(err.Error(), role) {
					t.Fatalf("err = %v, want ErrResponsibilityInvalid naming %q", err, role)
				}
			} else if err != nil {
				t.Fatalf("an existing role was refused: %v", err)
			}
		})
	}
}

// TestSourceLinkedDateTaskRefusesShowRoles: the source-linked date-task
// provider stored any role on a ref; it may not set a show role on a contact,
// and other refs and roles behave as before.
func TestSourceLinkedDateTaskRefusesShowRoles(t *testing.T) {
	for _, tt := range []struct {
		ref     coretypes.ItemRef
		role    string
		refused bool
	}{
		{coretypes.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "c1"}, "host", true},
		{coretypes.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "c1"}, "speaker", true},
		{coretypes.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "c1"}, "teacher", false},
		{coretypes.ItemRef{ExtID: "contactus", Collection: "groups", ItemID: "g1"}, "host", false},
		{coretypes.ItemRef{ExtID: "debtus", Collection: "contacts", ItemID: "c1"}, "host", false},
	} {
		t.Run(fmt.Sprintf("%s/%s/%s", tt.ref.ExtID, tt.ref.Collection, tt.role), func(t *testing.T) {
			ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
			seedSpaceForPrices(t, ctx, db)
			request := linkedDateTaskRequest("due-"+tt.role, "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
			request.Related = append(request.Related, calendariusmodels.SourceLinkedDateTaskRelatedRef{ItemRef: tt.ref, Role: tt.role})
			err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				_, err := NewSourceLinkedDateTaskProvider().PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
				return err
			})
			if tt.refused {
				if err == nil || !strings.Contains(err.Error(), `related[1].role: the show role "`+tt.role+`"`) {
					t.Fatalf("err = %v, want the show-role refusal", err)
				}
			} else if err != nil && strings.Contains(err.Error(), "show role") {
				t.Fatalf("refused as a show role: %v", err)
			}
		})
	}
}

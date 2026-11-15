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
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/strongoapp/with"
)

// The grant matrix: every show role and every existing role, on every route
// that writes or drops a participant role, for every kind of actor.

const (
	actorOwner     = "owner"
	actorAdmin     = "admin"
	actorMember    = "member"
	actorHost      = "host-contact"
	actorModerator = "moderator-contact"
	actorOutsider  = "non-member"

	grantsTarget    = "ctarget" // a member's contact the request gives a role to
	grantsTargetUID = "utarget"
	grantsHeld      = "cheld" // a contact that already holds the role the request takes away
	grantsAdjOnly   = "cadj"  // holds the role on the day's adjustment only
	grantsDate      = "2020-01-14"
	grantsCancelDay = "2020-01-07" // a Tuesday with no adjustment
	grantsSlotID    = "weekly"
	grantsOtherSlot = "other"
	grantsNewSlot   = "extra"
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

func byRule(actor, role string) bool      { return expectedMayChange(actor, role, false) }
func byRuleOnNew(actor, role string) bool { return expectedMayChange(actor, role, true) }
func adminsOnly(actor, _ string) bool     { return actor == actorOwner || actor == actorAdmin }

// endingShow: the world's entry holds host, moderator and heldRole, so ending
// it needs the right to remove a host: owner or admins. Without show roles
// (TestExistingRolesNeedNoContactList) any member may.
func endingShow(actor, _ string) bool { return adminsOnly(actor, "") }

// anyMember: a route show roles do not reach.
func anyMember(actor, _ string) bool { return actor != actorOutsider }
func grantedRole(by string) *dbo4linkage.RelationshipRole {
	return &dbo4linkage.RelationshipRole{CreatedField: with.CreatedField{Created: with.Created{By: by, At: "2020-01-01T00:00:00Z"}}}
}

// grantsRelatedBy builds a participant related map whose every role key was
// created by the given user.
func grantsRelatedBy(by string, contactRoles map[string][]string) dbo4linkage.RelatedModules {
	items := make(dbo4linkage.RelatedItems, len(contactRoles))
	for contactID, roles := range contactRoles {
		rolesOfItem := make(dbo4linkage.RelationshipRoles, len(roles))
		for _, role := range roles {
			rolesOfItem[role] = grantedRole(by)
		}
		items[contactID] = &dbo4linkage.RelatedItem{RolesOfItem: rolesOfItem}
	}
	return dbo4linkage.RelatedModules{
		dbo4calendarius.ParticipantRolesModuleID: {dbo4calendarius.ParticipantRolesCollectionID: items},
	}
}

func grantsRelated(contactRoles map[string][]string) dbo4linkage.RelatedModules {
	return grantsRelatedBy(grantsUser(actorOwner), contactRoles)
}

func grantsWeeklySlot(rel dbo4linkage.RelatedModules) *dbo4calendarius.HappeningSlot {
	return &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2, dbo4calendarius.Thursday2},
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

type grantsOptions struct {
	noStaff        bool // no host or moderator on the entry
	noContacts     bool // no contactus Space record
	singleSlot     bool // the weekly slot is the entry's only slot
	cancelledDay   bool // grantsCancelDay is cancelled (by the owner)
	cancelledEntry bool // the whole entry is cancelled (by the owner)
}

func seedContactDoc(ctx context.Context, tx dal.ReadwriteTransaction, contactID, userID, status string, roles ...string) error {
	data := map[string]any{"title": contactID, "status": status}
	if userID != "" {
		data["userID"] = userID
	}
	if len(roles) > 0 {
		data["roles"] = roles
	}
	return tx.Set(ctx, dalrecord.NewRecordWithData(dal4contactus.NewContactKey(pricesTestSpaceID, contactID), &data))
}

func actorRoles(actor string) []string {
	roles := []string{const4contactus.SpaceMemberRoleMember}
	switch actor {
	case actorOwner:
		roles = append(roles, const4contactus.SpaceMemberRoleOwner)
	case actorAdmin:
		roles = append(roles, const4contactus.SpaceMemberRoleAdmin)
	}
	return roles
}

// grantsWorld seeds a Space with one bound contact per actor (brief and
// document agreeing), a recurring show whose entry has chost as host and
// cmoderator as moderator (both granted by the owner), cheld holding heldRole
// on the entry and on the weekly slot, and a day adjustment of grantsDate
// where both cheld and cadj hold heldRole. Slots and adjustments refuse show
// roles now; a show-role key there stands for data written before, which
// gives no authority and is not protected.
func grantsWorld(t *testing.T, heldRole string, opts grantsOptions) (context.Context, dal.DB) {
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
	space.Data.UserIDs = append(space.Data.UserIDs, grantsTargetUID) // hosts and moderators must be members

	contacts := new(contactusSpaceProjection)
	contacts.Contacts = map[string]*briefs4contactus.ContactBrief{}
	for actor, contactID := range grantsContactOf {
		brief := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: contactID}
		brief.UserID = grantsUser(actor)
		brief.Roles = actorRoles(actor)
		contacts.Contacts[contactID] = brief
	}
	target := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: grantsTarget}
	target.UserID, target.Roles = grantsTargetUID, []string{const4contactus.SpaceMemberRoleMember}
	contacts.Contacts[grantsTarget] = target

	entryRoles := map[string][]string{grantsHeld: {heldRole}}
	if !opts.noStaff {
		entryRoles["chost"] = []string{dbo4calendarius.HappeningParticipantRoleHost}
		entryRoles["cmoderator"] = []string{dbo4calendarius.HappeningParticipantRoleModerator}
	}
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Tuesday show"
	happening.UserIDs = space.Data.UserIDs
	happening.Related = grantsRelated(entryRoles)
	happening.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		grantsSlotID: grantsWeeklySlot(grantsRelated(map[string][]string{grantsHeld: {heldRole}})),
	}
	if !opts.singleSlot {
		happening.Slots[grantsOtherSlot] = grantsWeeklySlot(nil)
	}
	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	brief := &dbo4calendarius.CalendarHappeningBrief{HappeningBase: happening.HappeningBase}
	brief.Related = grantsRelated(entryRoles)
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{pricesTestHappeningID: brief}

	day := new(dbo4calendarius.CalendarDayDbo)
	adjustment := grantsOnceSlot(grantsRelated(map[string][]string{grantsHeld: {heldRole}, grantsAdjOnly: {heldRole}}))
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
		if !opts.noContacts {
			records = append(records, dalrecord.NewRecordWithData(
				coretypes.NewSpaceModuleKey(pricesTestSpaceID, const4contactus.ExtensionID), contacts))
		}
		for _, r := range records {
			if err := tx.Set(ctx, r); err != nil {
				return err
			}
		}
		for actor, contactID := range grantsContactOf {
			if err := seedContactDoc(ctx, tx, contactID, grantsUser(actor), "active", actorRoles(actor)...); err != nil {
				return err
			}
		}
		if err := seedContactDoc(ctx, tx, grantsTarget, grantsTargetUID, "active", const4contactus.SpaceMemberRoleMember); err != nil {
			return err
		}
		for _, contactID := range []string{grantsHeld, grantsAdjOnly} {
			if err := seedContactDoc(ctx, tx, contactID, "", "active"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if opts.cancelledDay {
		if err := CancelHappening(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)), dto4calendarius.CancelHappeningRequest{
			HappeningRequest: happeningRequest(), Date: grantsCancelDay, SlotID: grantsSlotID, Reason: "ill",
		}); err != nil {
			t.Fatalf("seed cancellation: %v", err)
		}
	}
	if opts.cancelledEntry {
		if err := CancelHappening(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)), dto4calendarius.CancelHappeningRequest{
			HappeningRequest: happeningRequest(), Reason: "off",
		}); err != nil {
			t.Fatalf("seed cancellation: %v", err)
		}
	}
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
	r := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, r); err != nil && !dalrecord.IsNotFound(err) {
		t.Fatalf("read happening: %v", err)
	}
	if !r.Exists() {
		return nil
	}
	return happening
}

func readModule(t *testing.T, ctx context.Context, db dal.DB) *dbo4calendarius.CalendariusSpaceDbo {
	t.Helper()
	module := new(dbo4calendarius.CalendariusSpaceDbo)
	if err := db.Get(ctx, dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), module)); err != nil {
		t.Fatalf("read module: %v", err)
	}
	return module
}

func readSlotAdjustment(t *testing.T, ctx context.Context, db dal.DB, date string) *dbo4calendarius.SlotAdjustment {
	t.Helper()
	day := new(dbo4calendarius.CalendarDayDbo)
	r := dalrecord.NewRecordWithData(dbo4calendarius.NewCalendarDayKey(pricesTestSpaceID, date), day)
	if err := db.Get(ctx, r); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil
		}
		t.Fatalf("read day: %v", err)
	}
	_, slot := day.GetAdjustment(pricesTestHappeningID, grantsSlotID)
	return slot
}

func holds(rel dbo4linkage.RelatedModules, contactID, role string) bool {
	item := rel[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
	return item != nil && item.RolesOfItem[role] != nil
}

// grantsRoute runs one route as the actor; applied reports whether the change
// it asked for is in storage afterwards; allowed is who may make it.
type grantsRoute struct {
	name    string
	opts    grantsOptions
	allowed func(actor, role string) bool
	run     func(ctx facade.ContextWithUser, db dal.DB, role string) error
	applied func(t *testing.T, ctx context.Context, db dal.DB, role string) bool
}

// isRefusal: the calendarius routes answer facade.ErrUnauthorized; the
// recurring-schedule and Event contracts map it to their own error.
func isRefusal(err error) bool {
	return errors.Is(err, facade.ErrUnauthorized) || errors.Is(err, contract4calendarius.ErrEventHappeningUnauthorized)
}

func recurringFacadeOf(db dal.DB) *RecurringScheduleFacade { return NewRecurringScheduleFacade(db) }

// createdWithTargetRole reports whether a happening other than the seeded one
// was created with ctarget holding role.
func createdWithTargetRole(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
	for id, brief := range readModule(t, ctx, db).RecurringHappenings {
		if id == pricesTestHappeningID {
			continue
		}
		if holds(brief.Related, grantsTarget, role) {
			return true
		}
	}
	return false
}

func deleteWeeklySlot(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
	return DeleteSlot(ctx, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: happeningRequest(), SlotID: grantsSlotID},
	})
}

func adjustmentStartsAt(t *testing.T, ctx context.Context, db dal.DB, date, clock string) bool {
	adjustment := readSlotAdjustment(t, ctx, db, date)
	return adjustment != nil && adjustment.Adjustment != nil && adjustment.Adjustment.Start.Time == clock
}

func dateCancelled(t *testing.T, ctx context.Context, db dal.DB, date string) bool {
	adjustment := readSlotAdjustment(t, ctx, db, date)
	return adjustment != nil && adjustment.Cancellation != nil
}

// grantsRoutes: every route that grants, removes or drops a show role on the
// entry, or ends, restarts or moves the show or one date of it.
var grantsRoutes = []grantsRoute{
	{
		name: "create_happening", allowed: byRuleOnNew,
		run: func(ctx facade.ContextWithUser, _ dal.DB, role string) error {
			_, err := createHappeningWithRelated(ctx, grantsRelated(map[string][]string{grantsTarget: {role}}))
			return err
		},
		applied: createdWithTargetRole,
	},
	{
		name: "add_participants", allowed: byRule,
		run: func(ctx facade.ContextWithUser, _ dal.DB, role string) error {
			return AddParticipantsToHappening(ctx, addParticipantsRequest(contactRefWithRole(grantsTarget, role)))
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return holds(readHappening(t, ctx, db).Related, grantsTarget, role)
		},
	},
	{
		name: "remove_participants", allowed: byRule,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			return RemoveParticipantsFromHappening(ctx, removeParticipantsRequest(
				dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld}))
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return !holds(readHappening(t, ctx, db).Related, grantsHeld, role)
		},
	},
	{
		// The last slot: the entry is deleted with it, every role on it too.
		name: "delete_slot last", opts: grantsOptions{singleSlot: true}, allowed: adminsOnly,
		run: deleteWeeklySlot,
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return readHappening(t, ctx, db).Status == dbo4calendarius.HappeningStatusDeleted
		},
	},
	{
		name: "delete_happening", allowed: adminsOnly,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			return DeleteHappening(ctx, happeningRequest())
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return readHappening(t, ctx, db) == nil
		},
	},
	{
		name: "cancel_happening", allowed: endingShow,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			return CancelHappening(ctx, dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest(), Reason: "off"})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return readHappening(t, ctx, db).Status == dbo4calendarius.HappeningStatusCanceled
		},
	},
	{
		name: "cancel_happening dated", allowed: endingShow,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			return CancelHappening(ctx, dto4calendarius.CancelHappeningRequest{
				HappeningRequest: happeningRequest(), Date: grantsCancelDay, SlotID: grantsSlotID, Reason: "ill",
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return dateCancelled(t, ctx, db, grantsCancelDay)
		},
	},
	{
		// Revoking restarts a cancelled show (the world cancels it first, as the owner).
		name: "revoke_happening_cancellation", opts: grantsOptions{cancelledEntry: true}, allowed: endingShow,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			return RevokeHappeningCancellation(ctx, dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest()})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return readHappening(t, ctx, db).Status == dbo4calendarius.HappeningStatusActive
		},
	},
	{
		name: "cancel_occurrence", allowed: endingShow,
		run: func(ctx facade.ContextWithUser, db dal.DB, _ string) error {
			return recurringFacadeOf(db).CancelOccurrence(ctx, ctx.User().GetUserID(), string(pricesTestSpaceID),
				pricesTestHappeningID, grantsSlotID, grantsCancelDay, "ill", "cancel-1")
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return dateCancelled(t, ctx, db, grantsCancelDay)
		},
	},
	{
		name: "reschedule_occurrence", allowed: endingShow,
		run: func(ctx facade.ContextWithUser, db dal.DB, _ string) error {
			return recurringFacadeOf(db).RescheduleOccurrence(ctx, ctx.User().GetUserID(), string(pricesTestSpaceID),
				pricesTestHappeningID, grantsSlotID, grantsDate, time.Date(2020, 1, 14, 19, 0, 0, 0, time.UTC), "move-1")
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return adjustmentStartsAt(t, ctx, db, grantsDate, "19:00")
		},
	},
	{
		name: "adjust_slot", allowed: endingShow,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			slot := grantsOnceSlot(nil)
			slot.Start.Time, slot.End.Time = "16:00", "17:00"
			return AdjustSlot(ctx, dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: happeningRequest(), Date: grantsDate,
				Slot: dto4calendarius.HappeningSlotWithID{ID: grantsSlotID, HappeningSlot: slot},
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return adjustmentStartsAt(t, ctx, db, grantsDate, "16:00")
		},
	},
	{
		name: "cancel_adjustment", allowed: endingShow,
		run: func(ctx facade.ContextWithUser, _ dal.DB, _ string) error {
			return CancelSlotAdjustment(ctx, dto4calendarius.HappeningDateSlotIDRequest{
				HappeningRequest: happeningRequest(), Date: grantsDate, SlotID: grantsSlotID,
			})
		},
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return readSlotAdjustment(t, ctx, db, grantsDate) == nil
		},
	},
	{
		// Not the last slot: slots carry no show roles, so this is not guarded.
		name: "delete_slot", allowed: anyMember,
		run: deleteWeeklySlot,
		applied: func(t *testing.T, ctx context.Context, db dal.DB, _ string) bool {
			return readHappening(t, ctx, db).Slots[grantsSlotID] == nil
		},
	},
}

// TestShowRoleGrantMatrix runs every role on every route for every actor.
func TestShowRoleGrantMatrix(t *testing.T) {
	for _, role := range dbo4calendarius.HappeningParticipantWellKnownRoles {
		for _, route := range grantsRoutes {
			for _, actor := range grantsActors {
				t.Run(fmt.Sprintf("%s/%s/%s", role, route.name, actor), func(t *testing.T) {
					ctx, db := grantsWorld(t, role, route.opts)
					err := route.run(facade.NewContextWithUserID(ctx, grantsUser(actor)), db, role)
					want := route.allowed(actor, role)
					if want {
						if err != nil {
							t.Fatalf("refused, want allowed: %v", err)
						}
					} else if !isRefusal(err) {
						t.Fatalf("err = %v, want an authorization refusal", err)
					}
					if got := route.applied(t, ctx, db, role); got != want {
						t.Errorf("stored change = %v, want %v", got, want)
					}
				})
			}
		}
	}
}

// TestExistingRolesNeedNoContactList: on an entry without show staff, the
// four existing roles keep the any-member rule exactly, including in a Space
// with no contactus record, so they read nothing new.
func TestExistingRolesNeedNoContactList(t *testing.T) {
	for _, role := range []string{
		dbo4calendarius.HappeningParticipantRoleParticipant, dbo4calendarius.HappeningParticipantRoleTeacher,
		dbo4calendarius.HappeningParticipantRoleOrganizer, dbo4calendarius.HappeningParticipantRoleAssistant,
	} {
		for _, route := range grantsRoutes {
			t.Run(role+"/"+route.name, func(t *testing.T) {
				opts := route.opts
				opts.noStaff, opts.noContacts = true, true
				ctx, db := grantsWorld(t, role, opts)
				if err := route.run(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), db, role); err != nil {
					t.Fatalf("a member was refused %q on %s: %v", role, route.name, err)
				}
				if !route.applied(t, ctx, db, role) {
					t.Errorf("%q on %s was not stored", role, route.name)
				}
			})
		}
	}
}

// TestWholeCancelKeepsRoles: cancelling the whole entry ends the show for
// its readers (coordinator ruling 2026-11-15), so a member is refused with a
// message that says so, while an admin may; the roles stay where they were,
// and revoking the cancellation needs the same right.
func TestWholeCancelKeepsRoles(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleHost, grantsOptions{})
	cancel := dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest(), Reason: "off"}
	err := CancelHappening(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), cancel)
	if !errors.Is(err, facade.ErrUnauthorized) || !strings.Contains(err.Error(), "ends or restarts it") {
		t.Fatalf("member cancelling: err = %v", err)
	}
	if err = CancelHappening(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)), cancel); err != nil {
		t.Fatal(err)
	}
	stored := readHappening(t, ctx, db)
	if stored.Status != dbo4calendarius.HappeningStatusCanceled || !holds(stored.Related, "chost", dbo4calendarius.HappeningParticipantRoleHost) {
		t.Errorf("status %q, roles %+v", stored.Status, stored.Related)
	}
	if err = RevokeHappeningCancellation(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), cancel); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("member revoking: err = %v", err)
	}
	if err = RevokeHappeningCancellation(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)), cancel); err != nil {
		t.Fatal(err)
	}
	if got := readHappening(t, ctx, db).Status; got != dbo4calendarius.HappeningStatusActive {
		t.Errorf("status after revoke = %q", got)
	}
}

// TestEndingAShowWithoutShowRolesIsUnchanged: an entry without show roles
// keeps the any-member rule for cancel, revoke, and rescheduling a cancelled
// date.
func TestEndingAShowWithoutShowRolesIsUnchanged(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{noStaff: true, cancelledDay: true})
	member := facade.NewContextWithUserID(ctx, grantsUser(actorMember))
	if err := recurringFacadeOf(db).RescheduleOccurrence(member, grantsUser(actorMember), string(pricesTestSpaceID),
		pricesTestHappeningID, grantsSlotID, grantsCancelDay, time.Date(2020, 1, 7, 19, 0, 0, 0, time.UTC), "move-1"); err != nil {
		t.Fatalf("reschedule: %v", err)
	}
	if err := CancelHappening(member, dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest(), Reason: "off"}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := RevokeHappeningCancellation(member, dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest()}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
}

// TestEndingAShowWithoutAHostIsUnchanged: the ending rule looks only at a
// host on the entry. An entry whose show roles are a moderator and a caller
// is cancelled, rescheduled and restarted by any member, as before.
func TestEndingAShowWithoutAHostIsUnchanged(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{noStaff: true})
	setEntryRole(t, ctx, db, "cmoderator", dbo4calendarius.HappeningParticipantRoleModerator, grantedRole(grantsUser(actorOwner)))
	member := facade.NewContextWithUserID(ctx, grantsUser(actorMember))
	if err := recurringFacadeOf(db).CancelOccurrence(member, grantsUser(actorMember), string(pricesTestSpaceID),
		pricesTestHappeningID, grantsSlotID, grantsCancelDay, "ill", "cancel-1"); err != nil {
		t.Fatalf("cancel occurrence: %v", err)
	}
	if err := CancelHappening(member, dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest(), Reason: "off"}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := RevokeHappeningCancellation(member, dto4calendarius.CancelHappeningRequest{HappeningRequest: happeningRequest()}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
}

// TestDeleteSlotWeekdayChangesNoRole: removing one weekday of the only slot
// keeps the slot and the entry, so it is not a deletion of the entry.
func TestDeleteSlotWeekdayChangesNoRole(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleHost, grantsOptions{singleSlot: true})
	if err := DeleteSlot(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: happeningRequest(), SlotID: grantsSlotID, Weekday: dbo4calendarius.Tuesday2},
	}); err != nil {
		t.Fatal(err)
	}
	if stored := readHappening(t, ctx, db); stored.Slots[grantsSlotID] == nil || !holds(stored.Related, "chost", dbo4calendarius.HappeningParticipantRoleHost) {
		t.Error("the slot or the entry's host is gone")
	}
}

// TestReinstatingACancelledDateNeedsTheRight: rescheduling a cancelled
// occurrence reinstates it, and deleting its adjustment does too; on a show
// with a host, both need the owner or admins.
func TestReinstatingACancelledDateNeedsTheRight(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(ctx facade.ContextWithUser, db dal.DB) error
	}{
		{"reschedule", func(ctx facade.ContextWithUser, db dal.DB) error {
			return recurringFacadeOf(db).RescheduleOccurrence(ctx, ctx.User().GetUserID(), string(pricesTestSpaceID),
				pricesTestHappeningID, grantsSlotID, grantsCancelDay, time.Date(2020, 1, 7, 19, 0, 0, 0, time.UTC), "move-1")
		}},
		{"cancel_adjustment", func(ctx facade.ContextWithUser, _ dal.DB) error {
			return CancelSlotAdjustment(ctx, dto4calendarius.HappeningDateSlotIDRequest{
				HappeningRequest: happeningRequest(), Date: grantsCancelDay, SlotID: grantsSlotID,
			})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{cancelledDay: true})
			if err := tt.run(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), db); !isRefusal(err) {
				t.Fatalf("member: err = %v, want a refusal", err)
			}
			if adjustment := readSlotAdjustment(t, ctx, db, grantsCancelDay); adjustment == nil || adjustment.Cancellation == nil {
				t.Fatal("the refused request reinstated the date")
			}
			if err := tt.run(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)), db); err != nil {
				t.Fatalf("admin: %v", err)
			}
		})
	}
}

// TestShowRoleRecipientsMustBeMembers: host and moderator go only to a
// contact bound to a member (owner decision 2026-11-15), on every granting
// route; caller and speaker do not need that; and removing a host whose user
// left the Space still works.
func TestShowRoleRecipientsMustBeMembers(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	moderator := dbo4calendarius.HappeningParticipantRoleModerator
	speaker := dbo4calendarius.HappeningParticipantRoleSpeaker
	grantRoutes := map[string]func(ctx facade.ContextWithUser, contactID, role string) error{
		"add_participants": func(ctx facade.ContextWithUser, contactID, role string) error {
			return AddParticipantsToHappening(ctx, addParticipantsRequest(contactRefWithRole(contactID, role)))
		},
		"create_happening": func(ctx facade.ContextWithUser, contactID, role string) error {
			_, err := createHappeningWithRelated(ctx, grantsRelated(map[string][]string{contactID: {role}}))
			return err
		},
	}
	for name, grant := range grantRoutes {
		for _, role := range []string{host, moderator} {
			t.Run(name+"/"+role, func(t *testing.T) {
				ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
				err := grant(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)), grantsHeld, role)
				if !errors.Is(err, facade.ErrBadRequest) || !strings.Contains(err.Error(), "can only be given to a member of the Space") {
					t.Fatalf("err = %v, want the members-only refusal", err)
				}
				if holds(readHappening(t, ctx, db).Related, grantsHeld, role) || createdWithRole(t, ctx, db, grantsHeld, role) {
					t.Error("the refused grant was stored")
				}
			})
		}
		t.Run(name+"/speaker to a non-member", func(t *testing.T) {
			ctx, _ := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			if err := grant(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)), grantsHeld, speaker); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("a non-member contact carrying a member's user ID", func(t *testing.T) {
		ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
		rewriteContacts(t, ctx, db, func(c map[string]*briefs4contactus.ContactBrief) {
			c["cforged"] = &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: "forged"}
			c["cforged"].UserID = grantsTargetUID
		}, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return seedContactDoc(ctx, tx, "cforged", grantsTargetUID, "active")
		})
		err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)),
			addParticipantsRequest(contactRefWithRole("cforged", host)))
		if !errors.Is(err, facade.ErrBadRequest) {
			t.Fatalf("err = %v, want the members-only refusal", err)
		}
	})
	t.Run("a host who left the Space can still be removed", func(t *testing.T) {
		ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
		leaveSpace(t, ctx, db, grantsUser(actorHost))
		if err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)),
			removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: "chost"})); err != nil {
			t.Fatal(err)
		}
		if holds(readHappening(t, ctx, db).Related, "chost", host) {
			t.Error("host not removed")
		}
	})
	t.Run("a host who left the Space has no authority", func(t *testing.T) {
		ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
		leaveSpace(t, ctx, db, grantsUser(actorHost))
		if err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorHost)),
			addParticipantsRequest(contactRefWithRole(grantsTarget, speaker))); err == nil {
			t.Fatal("a former member's host key still granted speaker")
		}
	})
}

// leaveSpace removes a user from the Space's members list.
func leaveSpace(t *testing.T, ctx context.Context, db dal.DB, userID string) {
	t.Helper()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, space.Record); err != nil {
			return err
		}
		space.Data.UserIDs = slices.DeleteFunc(space.Data.UserIDs, func(id string) bool { return id == userID })
		return tx.Set(ctx, space.Record)
	}); err != nil {
		t.Fatalf("leave space: %v", err)
	}
}

// createdWithRole reports whether a happening other than the seeded one was
// created with contactID holding role.
func createdWithRole(t *testing.T, ctx context.Context, db dal.DB, contactID, role string) bool {
	for id, brief := range readModule(t, ctx, db).RecurringHappenings {
		if id != pricesTestHappeningID && holds(brief.Related, contactID, role) {
			return true
		}
	}
	return false
}

// TestSourceLinkedArchiveEndsTheShow: a source-linked revision that archives
// an entry carrying a host (not a managed link, so the revision keeps it)
// ends the show, so it needs the right to remove the host.
func TestSourceLinkedArchiveEndsTheShow(t *testing.T) {
	for _, tt := range []struct {
		actor   string
		allowed bool
	}{{actorMember, false}, {actorOwner, true}} {
		t.Run(tt.actor, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			provider := NewSourceLinkedDateTaskProvider()
			run := func(request calendariusmodels.MutateSourceLinkedDateTaskRequest, user string) error {
				return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					prepared, err := provider.PlanSourceLinkedDateTask(ctx, tx, user, request)
					if err != nil {
						return err
					}
					return prepared.Apply(ctx, tx)
				})
			}
			first := linkedDateTaskRequest("due-1", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
			if err := run(first, grantsUser(actorOwner)); err != nil {
				t.Fatal(err)
			}
			_, happeningID := sourceLinkedDateTaskFingerprint(first)
			if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				happening := new(dbo4calendarius.HappeningDbo)
				r := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), happening)
				if err := tx.Get(ctx, r); err != nil {
					return err
				}
				happening.Related[dbo4calendarius.ParticipantRolesModuleID] = grantsRelated(map[string][]string{"chost": {"host"}})[dbo4calendarius.ParticipantRolesModuleID]
				return tx.Set(ctx, r)
			}); err != nil {
				t.Fatal(err)
			}
			done := linkedDateTaskRequest("due-2", "2026-09-30", 1, calendariusmodels.SourceLinkedDateTaskCompleted)
			err := run(done, grantsUser(tt.actor))
			if tt.allowed != (err == nil) {
				t.Fatalf("err = %v, want allowed = %v", err, tt.allowed)
			}
			if !tt.allowed && !errors.Is(err, facade.ErrUnauthorized) {
				t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
			}
		})
	}
}

// TestDeleteRefusalsSayWhatTheyRemove names the role and the route's reach.
func TestDeleteRefusalsSayWhatTheyRemove(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts grantsOptions
		run  func(ctx facade.ContextWithUser) error
		want string
	}{
		{"delete_happening", grantsOptions{}, func(ctx facade.ContextWithUser) error { return DeleteHappening(ctx, happeningRequest()) },
			"delete_happening removes every role on the entry"},
		{"delete_slot", grantsOptions{singleSlot: true}, func(ctx facade.ContextWithUser) error {
			return DeleteSlot(ctx, dto4calendarius.DeleteHappeningSlotRequest{
				HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: happeningRequest(), SlotID: grantsSlotID},
			})
		}, "deleting the last slot deletes the entry with every role on it"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, tt.opts)
			err := tt.run(facade.NewContextWithUserID(ctx, grantsUser(actorMember)))
			for _, want := range []string{tt.want, `remove the "host" role`, "owner or admins"} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("error %v does not say %s", err, want)
				}
			}
		})
	}
}

// TestDeleteBriefOnlyHappeningChecksTheBrief: an old recurring happening kept
// only as a brief has its roles on the brief.
func TestDeleteBriefOnlyHappeningChecksTheBrief(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID))
	}); err != nil {
		t.Fatal(err)
	}
	request := happeningRequest()
	request.HappeningType = dbo4calendarius.HappeningTypeRecurring
	if err := DeleteHappening(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), request); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("member deleting a brief with a host: err = %v", err)
	}
	removeHost := removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: "chost"})
	removeHost.HappeningType = dbo4calendarius.HappeningTypeRecurring
	if err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(actorMember)), removeHost); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("member removing the host from a brief: err = %v", err)
	}
	if err := DeleteHappening(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)), request); err != nil {
		t.Fatalf("admin: %v", err)
	}
	if readModule(t, ctx, db).RecurringHappenings[pricesTestHappeningID] != nil {
		t.Error("the brief was not deleted")
	}
}

// TestShowRolesRefusedWithoutContactList: with no contact list, nobody is an
// owner, admin, host or moderator, so every show-role change is refused.
func TestShowRolesRefusedWithoutContactList(t *testing.T) {
	ctx, _ := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{noContacts: true})
	err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)),
		addParticipantsRequest(contactRefWithRole(grantsTarget, dbo4calendarius.HappeningParticipantRoleCaller)))
	if !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
	}
}

// TestShowRoleSelfGrant: a request can never raise its own author. Where the
// rule itself allows the change (a moderator naming themself speaker), self
// is no exception.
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
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			self := grantsContactOf[tt.actor]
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
	ctx, _ := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleHost, grantsOptions{})
	err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(actorMember)),
		removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld}))
	for _, want := range []string{`"host"`, "owner or admins", "remove", "removes every role of a contact", "on the entry"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v does not say %s", err, want)
		}
	}
}

// ─── identity: exactly which records say who the acting user is ───

// rewriteContacts changes the contactus Space record and contact documents of
// a grantsWorld before a test acts in it.
func rewriteContacts(t *testing.T, ctx context.Context, db dal.DB, briefs func(map[string]*briefs4contactus.ContactBrief), docs func(ctx context.Context, tx dal.ReadwriteTransaction) error) {
	t.Helper()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if briefs != nil {
			data := new(contactusSpaceProjection)
			r := dalrecord.NewRecordWithData(coretypes.NewSpaceModuleKey(pricesTestSpaceID, const4contactus.ExtensionID), data)
			if err := tx.Get(ctx, r); err != nil {
				return err
			}
			briefs(data.Contacts)
			if err := tx.Set(ctx, r); err != nil {
				return err
			}
		}
		if docs != nil {
			return docs(ctx, tx)
		}
		return nil
	}); err != nil {
		t.Fatalf("rewrite contacts: %v", err)
	}
}

func TestShowRoleIdentity(t *testing.T) {
	speaker := dbo4calendarius.HappeningParticipantRoleSpeaker
	host := dbo4calendarius.HappeningParticipantRoleHost
	for _, tt := range []struct {
		name    string
		actor   string
		role    string
		briefs  func(map[string]*briefs4contactus.ContactBrief)
		docs    func(ctx context.Context, tx dal.ReadwriteTransaction) error
		allowed bool
	}{
		{name: "baseline host grants speaker", actor: actorHost, role: speaker, allowed: true},
		{name: "baseline admin grants host", actor: actorAdmin, role: host, allowed: true},
		{
			// Astra's counterexample: a stale contact holding host and a current
			// plain one, both bound to the user. Ambiguous binding = nothing.
			name: "duplicate binding to a stale host contact", actor: actorMember, role: speaker,
			briefs: func(c map[string]*briefs4contactus.ContactBrief) {
				c["chost"].UserID = grantsUser(actorMember)
			},
		},
		{
			// Two fully valid admin contacts of one user: still ambiguous.
			name: "duplicate binding of an admin", actor: actorAdmin, role: host,
			briefs: func(c map[string]*briefs4contactus.ContactBrief) {
				dup := *c["cadmin"]
				c["cdup"] = &dup
			},
			docs: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return seedContactDoc(ctx, tx, "cdup", grantsUser(actorAdmin), "active", "member", "admin")
			},
		},
		{
			// Astra, second review: a member creates a contact carrying the
			// admin's user ID. Without `member` on it, it does not compete.
			name: "non-member contact bound to the admin's user", actor: actorAdmin, role: host, allowed: true,
			briefs: func(c map[string]*briefs4contactus.ContactBrief) {
				c["cforged"] = &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: "forged"}
				c["cforged"].UserID = grantsUser(actorAdmin)
			},
		},
		{
			name: "brief says admin, document does not", actor: actorMember, role: host,
			briefs: func(c map[string]*briefs4contactus.ContactBrief) {
				c["cmember"].Roles = append(c["cmember"].Roles, const4contactus.SpaceMemberRoleAdmin)
			},
		},
		{
			name: "document says admin, brief does not", actor: actorMember, role: host,
			docs: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return seedContactDoc(ctx, tx, "cmember", grantsUser(actorMember), "active", "member", "admin")
			},
		},
		{
			name: "admin whose document is archived", actor: actorAdmin, role: host,
			docs: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return seedContactDoc(ctx, tx, "cadmin", grantsUser(actorAdmin), "archived", "member", "admin")
			},
		},
		{
			name: "admin whose document is bound to another user", actor: actorAdmin, role: host,
			docs: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return seedContactDoc(ctx, tx, "cadmin", "uother", "active", "member", "admin")
			},
		},
		{
			name: "admin whose document is gone", actor: actorAdmin, role: host,
			docs: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Delete(ctx, dal4contactus.NewContactKey(pricesTestSpaceID, "cadmin"))
			},
		},
		{
			name: "excluded admin", actor: actorAdmin, role: host,
			briefs: func(c map[string]*briefs4contactus.ContactBrief) {
				c["cadmin"].Roles = append(c["cadmin"].Roles, const4contactus.SpaceMemberRoleExcluded)
			},
		},
		{
			name: "ex-member host on the document", actor: actorHost, role: speaker,
			docs: func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return seedContactDoc(ctx, tx, "chost", grantsUser(actorHost), "active", "member", "ex-member")
			},
		},
		{
			name: "admin brief without member", actor: actorAdmin, role: host,
			briefs: func(c map[string]*briefs4contactus.ContactBrief) { c["cadmin"].Roles = []string{"admin"} },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			rewriteContacts(t, ctx, db, tt.briefs, tt.docs)
			err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(tt.actor)),
				addParticipantsRequest(contactRefWithRole(grantsTarget, tt.role)))
			if tt.allowed != (err == nil) {
				t.Fatalf("err = %v, want allowed = %v", err, tt.allowed)
			}
			if !tt.allowed && !errors.Is(err, facade.ErrUnauthorized) {
				t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
			}
		})
	}
}

// TestShowRoleMembershipIsTheTransactionSnapshot: the Space record the worker
// read in the transaction decides membership, whatever the contact list says.
func TestShowRoleMembershipIsTheTransactionSnapshot(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	changes := []showRoleChange{{contactID: grantsTarget, role: dbo4calendarius.HappeningParticipantRoleHost}}
	if err := db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		if err := tx.Get(ctx, space.Record); err != nil {
			return err
		}
		if err := authorizeShowRoleChanges(ctx, tx, space, grantsUser(actorAdmin), nil, changes); err != nil {
			return fmt.Errorf("member admin refused: %w", err)
		}
		// The same admin, revoked from the Space after the worker's early check.
		space.Data.UserIDs = slices.DeleteFunc(slices.Clone(space.Data.UserIDs), func(id string) bool { return id == grantsUser(actorAdmin) })
		if err := authorizeShowRoleChanges(ctx, tx, space, grantsUser(actorAdmin), nil, changes); !errors.Is(err, facade.ErrUnauthorized) {
			return fmt.Errorf("revoked admin: err = %v", err)
		}
		noSnapshot := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
		noSnapshot.Data = nil
		if err := authorizeShowRoleChanges(ctx, tx, noSnapshot, grantsUser(actorAdmin), nil, changes); !errors.Is(err, facade.ErrUnauthorized) {
			return fmt.Errorf("no snapshot: err = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// ─── provenance: what a stored key is worth ───

// setEntryRole rewrites who created one role key on the seeded entry.
func setEntryRole(t *testing.T, ctx context.Context, db dal.DB, contactID, role string, value *dbo4linkage.RelationshipRole) {
	t.Helper()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		happening := new(dbo4calendarius.HappeningDbo)
		r := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
		if err := tx.Get(ctx, r); err != nil {
			return err
		}
		item := happening.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
		if item == nil {
			item = &dbo4linkage.RelatedItem{RolesOfItem: dbo4linkage.RelationshipRoles{}}
			happening.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID] = item
		}
		item.RolesOfItem[role] = value
		return tx.Set(ctx, r)
	}); err != nil {
		t.Fatalf("set entry role: %v", err)
	}
}

// TestStoredShowRolesCountAsTheyStand (owner, 2026-11-15: "No grantedAs - do
// not overcomplicate. Role always can be removed manually"): a host or
// moderator key on the entry gives its holder authority whoever wrote it and
// whatever its created says, while the holder is a member of the Space.
func TestStoredShowRolesCountAsTheyStand(t *testing.T) {
	host, moderator, speaker := dbo4calendarius.HappeningParticipantRoleHost, dbo4calendarius.HappeningParticipantRoleModerator, dbo4calendarius.HappeningParticipantRoleSpeaker
	demoteAdmin := func(t *testing.T, ctx context.Context, db dal.DB) {
		rewriteContacts(t, ctx, db, func(c map[string]*briefs4contactus.ContactBrief) {
			c["cadmin"].Roles = []string{const4contactus.SpaceMemberRoleMember}
		}, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return seedContactDoc(ctx, tx, "cadmin", grantsUser(actorAdmin), "active", const4contactus.SpaceMemberRoleMember)
		})
	}
	for _, tt := range []struct {
		name    string
		actor   string
		setup   func(t *testing.T, ctx context.Context, db dal.DB)
		allowed bool
	}{
		{
			name: "host whose appointing admin left the Space", actor: actorHost, allowed: true,
			setup: func(t *testing.T, ctx context.Context, db dal.DB) {
				setEntryRole(t, ctx, db, "chost", host, grantedRole(grantsUser(actorAdmin)))
				leaveSpace(t, ctx, db, grantsUser(actorAdmin))
			},
		},
		{
			name: "host whose appointing admin was demoted", actor: actorHost, allowed: true,
			setup: func(t *testing.T, ctx context.Context, db dal.DB) {
				setEntryRole(t, ctx, db, "chost", host, grantedRole(grantsUser(actorAdmin)))
				demoteAdmin(t, ctx, db)
			},
		},
		{
			name: "moderator whose appointing host left the Space", actor: actorModerator, allowed: true,
			setup: func(t *testing.T, ctx context.Context, db dal.DB) {
				setEntryRole(t, ctx, db, "cmoderator", moderator, grantedRole(grantsUser(actorHost)))
				leaveSpace(t, ctx, db, grantsUser(actorHost))
			},
		},
		{
			// The accepted consequence: a key from outside the guards counts.
			name: "host key without created", actor: actorHost, allowed: true,
			setup: func(t *testing.T, ctx context.Context, db dal.DB) {
				setEntryRole(t, ctx, db, "chost", host, &dbo4linkage.RelationshipRole{})
			},
		},
		{
			name: "host who left the Space", actor: actorHost,
			setup: func(t *testing.T, ctx context.Context, db dal.DB) {
				leaveSpace(t, ctx, db, grantsUser(actorHost))
			},
		},
		{
			name: "moderator who left the Space", actor: actorModerator,
			setup: func(t *testing.T, ctx context.Context, db dal.DB) {
				leaveSpace(t, ctx, db, grantsUser(actorModerator))
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			tt.setup(t, ctx, db)
			err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(tt.actor)),
				addParticipantsRequest(contactRefWithRole(grantsTarget, speaker)))
			if tt.allowed != (err == nil) {
				t.Fatalf("err = %v, want allowed = %v", err, tt.allowed)
			}
			if !tt.allowed && !errors.Is(err, facade.ErrUnauthorized) {
				t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
			}
		})
	}
}

// TestAdminsCanAlwaysRemoveAShowRole: whatever a stored key's created says
// (missing, forged, a stranger's), the owner and admins can remove it from
// the entry.
func TestAdminsCanAlwaysRemoveAShowRole(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	forged := grantedRole("uforged")
	forged.Created.At = "2099-01-01T00:00:00Z"
	for name, key := range map[string]*dbo4linkage.RelationshipRole{"missing created": {}, "forged created": forged} {
		for _, actor := range []string{actorOwner, actorAdmin} {
			t.Run(name+"/"+actor, func(t *testing.T) {
				ctx, db := grantsWorld(t, host, grantsOptions{noStaff: true})
				setEntryRole(t, ctx, db, grantsHeld, host, key)
				if err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(actor)),
					removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld})); err != nil {
					t.Fatal(err)
				}
				if holds(readHappening(t, ctx, db).Related, grantsHeld, host) {
					t.Error("the host was left behind")
				}
			})
		}
	}
}

func deleteContactDoc(t *testing.T, ctx context.Context, db dal.DB, contactID string) {
	t.Helper()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dal4contactus.NewContactKey(pricesTestSpaceID, contactID))
	}); err != nil {
		t.Fatal(err)
	}
}

// TestRemovingAnOrphanedShowRole (Astra, third review): an entry show-role key
// whose contact document is gone is checked against the stored entry, so the
// owner and admins can remove it and a plain member is refused. A missing
// contact without a show role is still "contact not found", as before.
func TestRemovingAnOrphanedShowRole(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	for _, tt := range []struct {
		actor   string
		allowed bool
	}{{actorOwner, true}, {actorAdmin, true}, {actorMember, false}} {
		t.Run(tt.actor, func(t *testing.T) {
			ctx, db := grantsWorld(t, host, grantsOptions{})
			deleteContactDoc(t, ctx, db, grantsHeld)
			err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(tt.actor)),
				removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld}))
			if tt.allowed != (err == nil) || (!tt.allowed && !errors.Is(err, facade.ErrUnauthorized)) {
				t.Fatalf("err = %v, want allowed = %v", err, tt.allowed)
			}
			if holds(readHappening(t, ctx, db).Related, grantsHeld, host) == tt.allowed {
				t.Errorf("record host stored = %v", !tt.allowed)
			}
			if holds(readModule(t, ctx, db).RecurringHappenings[pricesTestHappeningID].Related, grantsHeld, host) == tt.allowed {
				t.Errorf("brief host stored = %v", !tt.allowed)
			}
		})
	}
	t.Run("a missing contact without a show role", func(t *testing.T) {
		ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleTeacher, grantsOptions{})
		deleteContactDoc(t, ctx, db, grantsHeld)
		err := RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, grantsUser(actorOwner)),
			removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: grantsHeld}))
		if err == nil || !strings.Contains(err.Error(), "contact not found") {
			t.Fatalf("err = %v, want contact not found (unchanged behaviour)", err)
		}
	})
}

// slotWriter is one route that writes a slot's or a day adjustment's related.
type slotWriter struct {
	run    func(ctx facade.ContextWithUser, rel dbo4linkage.RelatedModules) error
	stored func(t *testing.T, ctx context.Context, db dal.DB, role string) bool
}

var slotWriters = map[string]slotWriter{
	"create_happening slot": {
		run: func(ctx facade.ContextWithUser, rel dbo4linkage.RelatedModules) error {
			brief := recurringHappeningBriefWithTags()
			brief.Slots["weekly"].Related = rel
			_, err := CreateHappening(ctx, dto4calendarius.CreateHappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID}, Happening: brief,
			})
			return err
		},
		stored: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			for id, brief := range readModule(t, ctx, db).RecurringHappenings {
				if id != pricesTestHappeningID && brief.Slots["weekly"] != nil && holds(brief.Slots["weekly"].Related, grantsTarget, role) {
					return true
				}
			}
			return false
		},
	},
	"add_slot": {
		run: func(ctx facade.ContextWithUser, rel dbo4linkage.RelatedModules) error {
			return UpdateHappeningSlot(ctx, AddSlot, dto4calendarius.HappeningSlotRequest{
				HappeningRequest: happeningRequest(),
				Slot:             dto4calendarius.HappeningSlotWithID{ID: grantsNewSlot, HappeningSlot: *grantsWeeklySlot(rel)},
			})
		},
		stored: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			slot := readHappening(t, ctx, db).Slots[grantsNewSlot]
			return slot != nil && holds(slot.Related, grantsTarget, role)
		},
	},
	"update_slot": {
		run: func(ctx facade.ContextWithUser, rel dbo4linkage.RelatedModules) error {
			return UpdateHappeningSlot(ctx, UpdateSlot, dto4calendarius.HappeningSlotRequest{
				HappeningRequest: happeningRequest(),
				Slot:             dto4calendarius.HappeningSlotWithID{ID: grantsOtherSlot, HappeningSlot: *grantsWeeklySlot(rel)},
			})
		},
		stored: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			return holds(readHappening(t, ctx, db).Slots[grantsOtherSlot].Related, grantsTarget, role)
		},
	},
	"adjust_slot": {
		run: func(ctx facade.ContextWithUser, rel dbo4linkage.RelatedModules) error {
			return AdjustSlot(ctx, dto4calendarius.HappeningSlotDateRequest{
				HappeningRequest: happeningRequest(), Date: grantsDate,
				Slot: dto4calendarius.HappeningSlotWithID{ID: grantsSlotID, HappeningSlot: grantsOnceSlot(rel)},
			})
		},
		stored: func(t *testing.T, ctx context.Context, db dal.DB, role string) bool {
			adjustment := readSlotAdjustment(t, ctx, db, grantsDate)
			return adjustment != nil && adjustment.Adjustment != nil && holds(adjustment.Adjustment.Related, grantsTarget, role)
		},
	},
}

// TestSlotsAndAdjustmentsRefuseShowRoles: show roles go on the whole entry
// only (owner, 2026-11-15: "A. Whole entry only"). Every route that writes a
// slot's or a day adjustment's related map answers 400 to a show-role key,
// whoever asks (owner and admins included), and stores nothing; the other
// four roles are stored there for any member, as before.
func TestSlotsAndAdjustmentsRefuseShowRoles(t *testing.T) {
	for name, route := range slotWriters {
		for _, role := range dbo4calendarius.HappeningParticipantWellKnownRoles {
			show := dbo4calendarius.IsHappeningShowRole(role)
			actors := []string{actorMember}
			if show {
				actors = []string{actorOwner, actorAdmin, actorHost, actorModerator, actorMember}
			}
			for _, actor := range actors {
				t.Run(name+"/"+role+"/"+actor, func(t *testing.T) {
					// No host on the entry: adjust_slot is then open to any member.
					ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{noStaff: true})
					err := route.run(facade.NewContextWithUserID(ctx, grantsUser(actor)), grantsRelated(map[string][]string{grantsTarget: {role}}))
					if !show {
						if err != nil {
							t.Fatalf("%q on %s: %v", role, name, err)
						}
					} else if !errors.Is(err, facade.ErrBadRequest) || !strings.Contains(err.Error(), "go on the whole entry only") {
						t.Fatalf("err = %v, want the whole-entry-only 400", err)
					}
					if got := route.stored(t, ctx, db, role); got != !show {
						t.Errorf("stored = %v, want %v", got, !show)
					}
				})
			}
		}
	}
}

// TestSlotShowKeysGiveNoAuthorityAndNoProtection: a show-role key that a slot
// or adjustment already carries (grantsWorld seeds one, as data written
// before the refusal) is not protected, and is not authority: a plain member
// may delete that adjustment and that slot, and a slot "host" grants nothing.
func TestSlotShowKeysGiveNoAuthorityAndNoProtection(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	ctx, db := grantsWorld(t, host, grantsOptions{noStaff: true})
	// Leave the host key on the slot and adjustment only.
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		happening := new(dbo4calendarius.HappeningDbo)
		r := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
		if err := tx.Get(ctx, r); err != nil {
			return err
		}
		forgetRole(happening.Related, grantsHeld, host)
		happening.Slots[grantsSlotID].Related = grantsRelated(map[string][]string{"chost": {host}})
		return tx.Set(ctx, r)
	}); err != nil {
		t.Fatal(err)
	}
	if err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorHost)),
		addParticipantsRequest(contactRefWithRole(grantsTarget, dbo4calendarius.HappeningParticipantRoleSpeaker))); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("a slot host granted speaker: err = %v", err)
	}
	member := facade.NewContextWithUserID(ctx, grantsUser(actorMember))
	if err := CancelSlotAdjustment(member, dto4calendarius.HappeningDateSlotIDRequest{
		HappeningRequest: happeningRequest(), Date: grantsDate, SlotID: grantsSlotID,
	}); err != nil {
		t.Fatalf("cancel_adjustment: %v", err)
	}
	if err := DeleteSlot(member, dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: happeningRequest(), SlotID: grantsSlotID},
	}); err != nil {
		t.Fatalf("delete_slot: %v", err)
	}
	if readHappening(t, ctx, db).Slots[grantsSlotID] != nil || readSlotAdjustment(t, ctx, db, grantsDate) != nil {
		t.Error("slot or adjustment kept")
	}
}

// TestRegrantRestampsTheKey: an admin adding host again to a contact that
// holds it writes it anew, with the admin as created.by (a record of the
// grant), on the record and on the brief.
func TestRegrantRestampsTheKey(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	setEntryRole(t, ctx, db, "chost", host, grantedRole(grantsUser(actorHost)))
	// With a second, new contact in the same request the brief gets its own
	// updates, so it is not rebuilt from the record: it must be re-stamped too.
	if err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)),
		addParticipantsRequest(contactRefWithRole("chost", host), contactRefWithRole(grantsTarget, "participant"))); err != nil {
		t.Fatal(err)
	}
	by := func(related dbo4linkage.RelatedModules) string {
		return related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID]["chost"].RolesOfItem[host].Created.By
	}
	if got := by(readHappening(t, ctx, db).Related); got != grantsUser(actorAdmin) {
		t.Errorf("record created.by = %q", got)
	}
	if got := by(readModule(t, ctx, db).RecurringHappenings[pricesTestHappeningID].Related); got != grantsUser(actorAdmin) {
		t.Errorf("brief created.by = %q", got)
	}
}

// TestCreateStampsShowRoleProvenance: a caller-supplied created.by on a show
// role is replaced by the acting user's.
func TestCreateStampsShowRoleProvenance(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	response, err := createHappeningWithRelated(facade.NewContextWithUserID(ctx, grantsUser(actorAdmin)),
		grantsRelatedBy(grantsUser(actorOwner), map[string][]string{grantsTarget: {dbo4calendarius.HappeningParticipantRoleHost, "teacher"}}))
	if err != nil {
		t.Fatal(err)
	}
	stored := new(dbo4calendarius.HappeningDbo)
	if err = db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, response.ID), stored)); err != nil {
		t.Fatal(err)
	}
	roles := stored.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][grantsTarget].RolesOfItem
	if roles["host"].Created.By != grantsUser(actorAdmin) || roles["host"].Created.At == "" {
		t.Errorf("host created = %+v, want the admin", roles["host"].Created)
	}
	if roles["teacher"].Created.By != grantsUser(actorOwner) {
		t.Errorf("teacher created = %+v, existing roles are stored as sent", roles["teacher"].Created)
	}
}

// ─── provider replacements ───

// TestEventSlotsCannotHoldRoles: an Event Happening with related on its slot
// does not validate, so it cannot be stored, and the Event provider's slot
// rebuild (ApplyEventHappeningPlan) never has slot roles to drop.
func TestEventSlotsCannotHoldRoles(t *testing.T) {
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeSingle
	happening.Kind = dbo4calendarius.HappeningKindEvent
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Launch show"
	happening.Version = 1
	happening.UserIDs = []string{grantsUser(actorOwner)}
	happening.Dates = []string{"2020-03-03"}
	happening.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	happening.CreatedBy = grantsUser(actorOwner)
	happening.CreatedAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{dbo4calendarius.EventHappeningSingleSlotID: {
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2020-03-03"}},
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
		WithRelated: dbo4linkage.WithRelated{Related: grantsRelated(map[string][]string{grantsHeld: {"host"}})},
	}}
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, "evt1"), happening))
	})
	if err == nil || !strings.Contains(err.Error(), "slot-level related items cannot be projected") {
		t.Fatalf("err = %v, want the Event validation refusal", err)
	}
}

// TestSourceLinkedRevisionChecksDroppedShowRoles: a managed link stored with a
// show role before such links were refused is dropped by the next revision
// only by someone who may remove that role.
func TestSourceLinkedRevisionChecksDroppedShowRoles(t *testing.T) {
	for _, tt := range []struct {
		actor   string
		allowed bool
	}{{actorMember, false}, {actorOwner, true}} {
		t.Run(tt.actor, func(t *testing.T) {
			ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
			provider := NewSourceLinkedDateTaskProvider()
			run := func(request calendariusmodels.MutateSourceLinkedDateTaskRequest, user string) error {
				return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					prepared, err := provider.PlanSourceLinkedDateTask(ctx, tx, user, request)
					if err != nil {
						return err
					}
					return prepared.Apply(ctx, tx)
				})
			}
			first := linkedDateTaskRequest("due-1", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
			if err := run(first, grantsUser(actorOwner)); err != nil {
				t.Fatal(err)
			}
			// What an older release could store: a managed contact link as host.
			happeningID := ""
			if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				_, happeningID = sourceLinkedDateTaskFingerprint(first)
				happening := new(dbo4calendarius.HappeningDbo)
				r := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), happening)
				if err := tx.Get(ctx, r); err != nil {
					return err
				}
				ref := calendariusmodels.SourceLinkedDateTaskRelatedRef{
					ItemRef: coretypes.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: grantsHeld}, Role: "host"}
				happening.SourceLinkedDateTask.Related = append(happening.SourceLinkedDateTask.Related, ref)
				happening.Related[dbo4calendarius.ParticipantRolesModuleID] = grantsRelated(map[string][]string{grantsHeld: {"host"}})[dbo4calendarius.ParticipantRolesModuleID]
				return tx.Set(ctx, r)
			}); err != nil {
				t.Fatal(err)
			}
			second := linkedDateTaskRequest("due-2", "2026-10-01", 1, calendariusmodels.SourceLinkedDateTaskActive)
			err := run(second, grantsUser(tt.actor))
			if tt.allowed != (err == nil) {
				t.Fatalf("err = %v, want allowed = %v", err, tt.allowed)
			}
			if !tt.allowed && !errors.Is(err, facade.ErrUnauthorized) {
				t.Fatalf("err = %v, want facade.ErrUnauthorized", err)
			}
		})
	}
}

// ─── unit checks ───

// failingGetTx fails every read; failSecondGetTx only the second.
type failingGetTx struct {
	dal.ReadSession
	err error
}

func (v failingGetTx) Get(context.Context, dalrecord.Record) error { return v.err }

type failNthGetTx struct {
	dal.ReadSession
	err    error
	failAt int
	calls  *int
}

func (v failNthGetTx) Get(ctx context.Context, r dalrecord.Record) error {
	if *v.calls++; *v.calls == v.failAt {
		return v.err
	}
	return v.ReadSession.Get(ctx, r)
}

func TestAuthorizeShowRoleChangesReportsReadFailures(t *testing.T) {
	outage := errors.New("outage")
	changes := []showRoleChange{{contactID: "c1", role: dbo4calendarius.HappeningParticipantRoleCaller}}
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	space.Data.UserIDs = []string{grantsUser(actorAdmin)}
	if err := authorizeShowRoleChanges(context.Background(), failingGetTx{err: outage}, space, grantsUser(actorAdmin), nil, changes); !errors.Is(err, outage) {
		t.Fatalf("contact list read: err = %v, want the outage", err)
	}
	if err := authorizeShowRoleChanges(context.Background(), failingGetTx{err: outage}, space, grantsUser(actorAdmin), nil, nil); err != nil {
		t.Fatalf("no change must read nothing, got %v", err)
	}
	ctx, db := grantsWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	if err := db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		calls := 0 // 1: contact list, 2: the actor's document
		return authorizeShowRoleChanges(ctx, failNthGetTx{ReadSession: tx, err: outage, failAt: 2, calls: &calls}, space, grantsUser(actorAdmin), nil, changes)
	}); !errors.Is(err, outage) {
		t.Fatalf("contact document read: err = %v, want the outage", err)
	}
	entry := readHappening(t, ctx, db)
	space.Data.UserIDs = []string{grantsUser(actorAdmin), grantsTargetUID}
	if err := db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		calls := 0 // 1: contact list, 2: the actor's document, 3: the recipient's
		return authorizeShowRoleGrants(ctx, failNthGetTx{ReadSession: tx, err: outage, failAt: 3, calls: &calls}, space, grantsUser(actorAdmin), entry,
			[]showRoleChange{{contactID: grantsTarget, role: dbo4calendarius.HappeningParticipantRoleHost}})
	}); !errors.Is(err, outage) {
		t.Fatalf("recipient read: err = %v, want the outage", err)
	}
}

// TestCancellingASingleShowNeedsTheRight: a single happening with a host is
// cancelled, or has its last slot deleted, by the owner or admins only.
func TestCancellingASingleShowNeedsTheRight(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID, "showcontact")
	seedSingleHappeningWithParticipant(t, ctx, db)
	seedSpaceOwnerContact(t, ctx, db, "showcontact", "cmem")
	if err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, pricesTestUserID),
		addParticipantsRequest(contactRefWithRole("showcontact", dbo4calendarius.HappeningParticipantRoleHost))); err != nil {
		t.Fatal(err)
	}
	cancel := dto4calendarius.CancelHappeningRequest{HappeningRequest: addParticipantsRequest().HappeningRequest, Reason: "off"}
	deleteLast := dto4calendarius.DeleteHappeningSlotRequest{HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{
		HappeningRequest: cancel.HappeningRequest, SlotID: "once"}}
	if err := DeleteSlot(facade.NewContextWithUserID(ctx, "ucmem"), deleteLast); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("member deleting the last slot: err = %v, want a refusal", err)
	}
	if err := CancelHappening(facade.NewContextWithUserID(ctx, "ucmem"), cancel); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("member: err = %v, want a refusal", err)
	}
	if err := CancelHappening(facade.NewContextWithUserID(ctx, pricesTestUserID), cancel); err != nil {
		t.Fatalf("owner: %v", err)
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

func TestShowRoleChangesBetweenOrdersRolesOfOneContact(t *testing.T) {
	got := showRoleChangesBetween(nil, grantsRelated(map[string][]string{"a": {"speaker", "caller", "host"}}))
	want := []showRoleChange{{contactID: "a", role: "caller"}, {contactID: "a", role: "host"}, {contactID: "a", role: "speaker"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestForgetRole(t *testing.T) {
	kept := grantsRelated(map[string][]string{"a": {"teacher", "host"}})
	forgetRole(nil, "a", "host") // nothing to forget is no error
	forgetRole(kept, "a", "host")
	if holds(kept, "a", "host") || !holds(kept, "a", "teacher") {
		t.Error("forgetRole left the key, or took another")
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

// TestScheduledResponsibilityRefusesShowRoles: /v0/responsibilities/create
// stored any role key; it may not carry a show role, and keeps every other.
func TestScheduledResponsibilityRefusesShowRoles(t *testing.T) {
	for _, role := range dbo4calendarius.HappeningParticipantWellKnownRoles {
		t.Run(role, func(t *testing.T) {
			ctx, db, f := newResponsibilityFacade(t)
			created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace),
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
				receipt := dalrecord.NewRecordWithData(dbo4calendarius.NewResponsibilityReceiptKey(responsibilityTestSpace,
					responsibilityReceiptID("alice", "with-"+role)), new(map[string]any))
				if err = db.Get(ctx, receipt); !dalrecord.IsNotFound(err) {
					t.Fatalf("the refused request left a receipt (err = %v)", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("an existing role was refused: %v", err)
			}
			stored := new(dbo4calendarius.HappeningDbo)
			if err = db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(responsibilityTestSpace, created.Responsibility.ID), stored)); err != nil {
				t.Fatal(err)
			}
			if !holds(stored.Related, "a", role) {
				t.Errorf("%q was not stored", role)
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
				prepared, err := NewSourceLinkedDateTaskProvider().PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
				if err != nil {
					return err
				}
				return prepared.Apply(ctx, tx)
			})
			if tt.refused {
				if err == nil || !strings.Contains(err.Error(), `related[1].role: the show role "`+tt.role+`"`) {
					t.Fatalf("err = %v, want the show-role refusal", err)
				}
				_, happeningID := sourceLinkedDateTaskFingerprint(request)
				if readErr := db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID),
					new(map[string]any))); !dalrecord.IsNotFound(readErr) {
					t.Fatalf("the refused request stored the happening (err = %v)", readErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
		})
	}
}

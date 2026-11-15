package facade4calendarius

import (
	"context"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/validation"
)

// Findings of the security review of the generic linkage policy, each driven
// through the real linkage facades.

func toEntry(contactID string, add, remove *dbo4linkage.RolesCommand) dbo4linkage.RelationshipItemRolesCommand {
	return dbo4linkage.RelationshipItemRolesCommand{ItemRef: contactRef(contactID), Add: add, Remove: remove}
}

func rolesOf(roles ...string) *dbo4linkage.RolesCommand {
	return &dbo4linkage.RolesCommand{RolesOfItem: roles}
}
func rolesTo(roles ...string) *dbo4linkage.RolesCommand {
	return &dbo4linkage.RolesCommand{RolesToItem: roles}
}

func linkOnEntry(t *testing.T, ctx context.Context, db dal.DB, contactID string) *dbo4linkage.RelatedItem {
	t.Helper()
	return readHappening(t, ctx, db).Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
}

func rewriteEntry(t *testing.T, ctx context.Context, db dal.DB, updates ...update.Update) {
	t.Helper()
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Update(ctx, dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), updates)
	}))
}

// Finding 1: a user who is not a member of the entry's Space changes nothing
// on it, also for an ordinary role, and learns nothing about a managed show:
// the refusal is the same as for an ordinary entry.
func TestReviewNonMemberChangesNoEntry(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
				participant := dbo4calendarius.HappeningParticipantRoleParticipant
				source, command := direction.request(pricesTestHappeningID, grantsTarget, participant, false)
				ordinaryErr := route.run(linkageAs(t, ctx, actorOutsider), source, command)
				assert.ErrorIs(t, ordinaryErr, facade.ErrUnauthorized)
				assert.False(t, entryHolds(t, ctx, db, grantsTarget, participant), "a non-member's link was stored")

				dal4calendarius.RegisterManagingExtension(testShowExt)
				require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return NewShowEntries(testShowExt).CreateShowEntry(ctx, tx, grantsUser(actorOwner),
						ShowEntryRef{SpaceID: pricesTestSpaceID, ShowID: "show1"}, testShowTitle, testShowSched)
				}))
				source, command = direction.request("show1", grantsTarget, participant, false)
				managedErr := route.run(linkageAs(t, ctx, actorOutsider), source, command)
				var managed *dal4calendarius.ManagedEntryError
				assert.NotErrorAs(t, managedErr, &managed, "a non-member learns the entry is a managed show")
				assert.ErrorIs(t, managedErr, facade.ErrUnauthorized)
			})
		}
	}
}

// Finding 2: show roles are judged in both directions, and keys that only
// look like a show role are refused.
func TestReviewShowRoleInEitherDirection(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	own := grantsContactOf[actorMember]
	for _, route := range linkageRoutes {
		t.Run(route.name+"/rolesToItem on the entry", func(t *testing.T) {
			ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
			for _, actor := range []string{actorMember, actorOwner} {
				err := route.run(linkageAs(t, ctx, actor), entryRef(pricesTestHappeningID), toEntry(own, rolesTo(host), nil))
				assert.True(t, validation.IsBadRequestError(err), "%s: err = %v", actor, err)
			}
			assert.Nil(t, linkOnEntry(t, ctx, db, own), "stored")
		})
		t.Run(route.name+"/rolesOfItem on the contact", func(t *testing.T) {
			ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
			err := route.run(linkageAs(t, ctx, actorMember), contactRef(own),
				dbo4linkage.RelationshipItemRolesCommand{ItemRef: entryRef(pricesTestHappeningID), Add: rolesOf(host)})
			assert.True(t, validation.IsBadRequestError(err), "err = %v", err)
			assert.Nil(t, linkOnEntry(t, ctx, db, own), "stored")
		})
		for _, key := range []string{"Host", "HOST", "host\u200b", "\uff48\uff4f\uff53\uff54", "Moderator", "SPEAKER", "ca\u00adller"} {
			t.Run(route.name+"/look-alike "+key, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
				for _, actor := range []string{actorMember, actorOwner} {
					err := route.run(linkageAs(t, ctx, actor), entryRef(pricesTestHappeningID), toEntry(own, rolesOf(key), nil))
					assert.True(t, validation.IsBadRequestError(err), "%s: err = %v", actor, err)
				}
				assert.Nil(t, linkOnEntry(t, ctx, db, own), "stored")
			})
		}
	}
	t.Run("an owner may still remove a misplaced show role, a member may not", func(t *testing.T) {
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		rewriteEntry(t, ctx, db, update.ByFieldPath([]string{"related", "contactus", "contacts", own, "rolesToItem", host},
			map[string]any{"created": map[string]any{"by": grantsUser(actorMember), "at": "2020-01-01T00:00:00Z"}}))
		err := linkageRoutes[0].run(linkageAs(t, ctx, actorMember), entryRef(pricesTestHappeningID), toEntry(own, nil, rolesTo(host)))
		assert.ErrorIs(t, err, facade.ErrUnauthorized)
		require.NoError(t, linkageRoutes[0].run(linkageAs(t, ctx, actorOwner), entryRef(pricesTestHappeningID), toEntry(own, nil, rolesTo(host))))
		assert.Nil(t, linkOnEntry(t, ctx, db, own))
	})
}

// Finding 3: a recurring entry's brief in the Space record is not updated by
// the generic routes, and it gives no authority: once the owner removes the
// host on the record, that contact may not grant moderator any more.
func TestReviewStaleRecurringBriefGivesNoAuthority(t *testing.T) {
	ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
	require.NoError(t, linkageRoutes[0].run(linkageAs(t, ctx, actorOwner), entryRef(pricesTestHappeningID),
		toEntry("chost", nil, rolesOf(dbo4calendarius.HappeningParticipantRoleHost))))
	assert.False(t, entryHolds(t, ctx, db, "chost", dbo4calendarius.HappeningParticipantRoleHost))
	brief := readModule(t, ctx, db).RecurringHappenings[pricesTestHappeningID]
	require.True(t, holds(brief.Related, "chost", dbo4calendarius.HappeningParticipantRoleHost), "the brief is expected to be stale")
	err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, grantsUser(actorHost)),
		addParticipantsRequest(contactRefWithRole(grantsTarget, dbo4calendarius.HappeningParticipantRoleModerator)))
	assert.ErrorIs(t, err, facade.ErrUnauthorized)
}

// Finding 4: an Event's structure (parent/child) and a source-linked date
// task are not changed through the generic routes.
func TestReviewEventStructureAndSourceLinkedTask(t *testing.T) {
	for _, role := range []string{dbo4linkage.RelationshipRoleParent, dbo4linkage.RelationshipRoleChild} {
		for _, route := range linkageRoutes {
			t.Run(route.name+"/event "+role, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
				rewriteEntry(t, ctx, db, update.ByFieldName("kind", dbo4calendarius.HappeningKindEvent))
				err := route.run(linkageAs(t, ctx, actorOwner), entryRef(pricesTestHappeningID), toEntry(grantsTarget, rolesOf(role), nil))
				assert.True(t, validation.IsBadRequestError(err), "err = %v", err)
				assert.Nil(t, linkOnEntry(t, ctx, db, grantsTarget), "stored")
			})
		}
	}
	t.Run("a parent role on an activity keeps working", func(t *testing.T) {
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		require.NoError(t, linkageRoutes[0].run(linkageAs(t, ctx, actorMember), entryRef(pricesTestHappeningID),
			toEntry(grantsTarget, rolesOf(dbo4linkage.RelationshipRoleParent), nil)))
		assert.NotNil(t, linkOnEntry(t, ctx, db, grantsTarget))
	})
	for _, route := range linkageRoutes {
		t.Run(route.name+"/source-linked date task", func(t *testing.T) {
			ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
			rewriteEntry(t, ctx, db, update.ByFieldName("sourceLinkedDateTask", map[string]any{"revision": 1}))
			err := route.run(linkageAs(t, ctx, actorOwner), entryRef(pricesTestHappeningID),
				toEntry(grantsTarget, rolesOf(dbo4calendarius.HappeningParticipantRoleParticipant), nil))
			assert.True(t, validation.IsBadRequestError(err), "err = %v", err)
			assert.Nil(t, linkOnEntry(t, ctx, db, grantsTarget), "stored")
		})
	}
}

// Finding 5: removing and adding the same show role in one request is a
// re-grant: it needs the right to grant the role.
func TestReviewRemoveThenAddIsARegrant(t *testing.T) {
	host := dbo4calendarius.HappeningParticipantRoleHost
	for _, route := range linkageRoutes {
		t.Run(route.name, func(t *testing.T) {
			ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
			before := linkOnEntry(t, ctx, db, "chost").RolesOfItem[host]
			err := route.run(linkageAs(t, ctx, actorMember), entryRef(pricesTestHappeningID),
				toEntry("chost", nil, rolesOf(host)), toEntry("chost", rolesOf(host), nil))
			assert.ErrorIs(t, err, facade.ErrUnauthorized)
			assert.Equal(t, before, linkOnEntry(t, ctx, db, "chost").RolesOfItem[host], "provenance rewritten")
		})
	}
}

// TestReviewKeyRulesOnTheProposedMap: the rules that the routes reach only
// together (core adds the opposite of parent and child), one at a time.
func TestReviewKeyRulesOnTheProposedMap(t *testing.T) {
	ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
	before := readHappening(t, ctx, db).Related
	with := func(module, collection, item string, of, to []string) dbo4linkage.RelatedModules {
		proposed := grantsRelated(map[string][]string{
			"chost": {dbo4calendarius.HappeningParticipantRoleHost}, "cmoderator": {dbo4calendarius.HappeningParticipantRoleModerator},
			grantsHeld: {dbo4calendarius.HappeningParticipantRoleCaller},
		})
		link := &dbo4linkage.RelatedItem{RolesOfItem: dbo4linkage.RelationshipRoles{}, RolesToItem: dbo4linkage.RelationshipRoles{}}
		for _, role := range of {
			link.RolesOfItem[role] = grantedRole(grantsUser(actorOwner))
		}
		for _, role := range to {
			link.RolesToItem[role] = grantedRole(grantsUser(actorOwner))
		}
		if proposed[module] == nil {
			proposed[module] = dbo4linkage.RelatedCollections{}
		}
		if proposed[module][collection] == nil {
			proposed[module][collection] = dbo4linkage.RelatedItems{}
		}
		proposed[module][collection][item] = link
		return proposed
	}
	authorize := func(proposed dbo4linkage.RelatedModules) error {
		return authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{ActorUserID: grantsUser(actorOwner),
			Entities: []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, before, proposed)}})
	}
	host := []string{dbo4calendarius.HappeningParticipantRoleHost}
	for name, proposed := range map[string]dbo4linkage.RelatedModules{
		"host on another module's link":  with("assetus", "assets", "a1", host, nil),
		"host on another contactus list": with("contactus", "groups", "g1", host, nil),
		"host toward a contact":          with("contactus", "contacts", grantsTarget, nil, host),
	} {
		err := authorize(proposed)
		assert.True(t, validation.IsBadRequestError(err), "%s: err = %v", name, err)
	}
	// Keys are judged in sorted order, so a refusal names the same key each time.
	for range 20 {
		err := authorize(with("contactus", "contacts", grantsTarget, []string{"Host", "HOST", "hOST"}, nil))
		require.ErrorContains(t, err, `"HOST" looks like a show role`)
	}
	rewriteEntry(t, ctx, db, update.ByFieldName("kind", dbo4calendarius.HappeningKindEvent))
	for _, role := range []string{dbo4linkage.RelationshipRoleParent, dbo4linkage.RelationshipRoleChild} {
		for name, proposed := range map[string]dbo4linkage.RelatedModules{
			"of": with("calendarius", "happenings", "h2", []string{role}, nil),
			"to": with("calendarius", "happenings", "h2", nil, []string{role}),
		} {
			err := authorize(proposed)
			assert.True(t, validation.IsBadRequestError(err), "event %s %s: err = %v", role, name, err)
		}
	}
	require.NoError(t, authorize(with("calendarius", "happenings", "h2", []string{"follows"}, nil)), "a non-structural link on an Event")
}

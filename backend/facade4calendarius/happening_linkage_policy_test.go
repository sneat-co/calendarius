package facade4calendarius

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dto4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/validation"
)

// The generic linkage routes of sneat-core-modules, driven through their real
// facades against the in-memory database, on the grants world of
// show_role_grants_test.go.

// linkageTestDbo is the other endpoint's record on /v0/space/update_related
// (a contact, or a Space module record): only its related graph matters.
type linkageTestDbo struct {
	dbo4linkage.WithRelatedAndIDs
}

func (v *linkageTestDbo) Validate() error                               { return nil }
func (v *linkageTestDbo) RelatedAndIDs() *dbo4linkage.WithRelatedAndIDs { return &v.WithRelatedAndIDs }

var registerLinkageFactories sync.Once

// linkagePolicies declares calendar entries protected and returns the
// registry a host builds from HappeningRelationshipPolicyBinding. The DBO
// factory of happenings is the one calendariusext registers (same shape; that
// package imports this one, so it cannot be imported here).
func linkagePolicies(t *testing.T) *facade4linkage.RelationshipMutationPolicies {
	t.Helper()
	registerLinkageFactories.Do(func() {
		facade4linkage.RegisterDboFactory(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, facade4linkage.NewDboFactory(
			func() facade4linkage.SpaceItemDboWithRelatedAndIDs { return new(dbo4calendarius.HappeningDbo) },
			func() dal4spaceus.SpaceModuleDbo { return new(dbo4calendarius.CalendariusSpaceDbo) },
		))
		facade4linkage.RegisterDboFactory(dbo4calendarius.ParticipantRolesModuleID, dbo4calendarius.ParticipantRolesCollectionID, facade4linkage.NewDboFactory(
			func() facade4linkage.SpaceItemDboWithRelatedAndIDs { return new(linkageTestDbo) },
			func() dal4spaceus.SpaceModuleDbo { return new(linkageTestDbo) },
		))
	})
	require.NoError(t, RegisterProtectedHappenings())
	policies, err := facade4linkage.NewRelationshipMutationPolicies([]contract4linkage.RelationshipPolicyBinding{HappeningRelationshipPolicyBinding()})
	require.NoError(t, err)
	return policies
}

func linkageAs(t *testing.T, ctx context.Context, actor string) facade.ContextWithUser {
	return facade.NewContextWithUserID(linkagePolicies(t).Bind(ctx), grantsUser(actor))
}

func entryRef(happeningID string) dbo4linkage.ItemRef {
	return dbo4linkage.ItemRef{ExtID: const4calendarius.ExtensionID, Collection: const4calendarius.HappeningsCollection, ItemID: happeningID}
}

func contactRef(contactID string) dbo4linkage.ItemRef {
	return dbo4linkage.ItemRef{ExtID: dbo4calendarius.ParticipantRolesModuleID, Collection: dbo4calendarius.ParticipantRolesCollectionID, ItemID: contactID}
}

// linkageRoute is one generic route; it changes the relationship of source
// to command.ItemRef.
type linkageRoute struct {
	name string
	run  func(ctx facade.ContextWithUser, source dbo4linkage.ItemRef, commands ...dbo4linkage.RelationshipItemRolesCommand) error
}

var linkageRoutes = []linkageRoute{
	{"update_item_relationships", func(ctx facade.ContextWithUser, source dbo4linkage.ItemRef, commands ...dbo4linkage.RelationshipItemRolesCommand) error {
		_, err := facade4linkage.UpdateItemRelationships(ctx, dto4linkage.UpdateItemRequest{
			SpaceRequest:              dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			ItemRef:                   source,
			UpdateRelatedFieldRequest: dto4linkage.UpdateRelatedFieldRequest{Related: commands},
		})
		return err
	}},
	{"update_related", func(ctx facade.ContextWithUser, source dbo4linkage.ItemRef, commands ...dbo4linkage.RelationshipItemRolesCommand) error {
		return facade4linkage.UpdateRelatedAndIDsOfSpaceItem(ctx, dto4linkage.UpdateRelatedRequest{
			SpaceItemRequest:          dto4spaceus.SpaceItemRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID}, ID: source.ItemID},
			ModuleCollectionRef:       coretypes.ModuleCollectionRef{ModuleID: source.ExtID, Collection: source.Collection},
			UpdateRelatedFieldRequest: dto4linkage.UpdateRelatedFieldRequest{Related: commands},
		})
	}},
}

// linkageDirection addresses the change either to the entry (the contact is
// the other side) or to the contact (the entry is the other side: the
// reciprocal write).
type linkageDirection struct {
	name    string
	request func(happeningID, contactID, role string, remove bool) (dbo4linkage.ItemRef, dbo4linkage.RelationshipItemRolesCommand)
}

var linkageDirections = []linkageDirection{
	{"to the entry", func(happeningID, contactID, role string, remove bool) (dbo4linkage.ItemRef, dbo4linkage.RelationshipItemRolesCommand) {
		roles := &dbo4linkage.RolesCommand{RolesOfItem: []string{role}}
		command := dbo4linkage.RelationshipItemRolesCommand{ItemRef: contactRef(contactID), Add: roles}
		if remove {
			command.Add, command.Remove = nil, roles
		}
		return entryRef(happeningID), command
	}},
	{"to the contact", func(happeningID, contactID, role string, remove bool) (dbo4linkage.ItemRef, dbo4linkage.RelationshipItemRolesCommand) {
		roles := &dbo4linkage.RolesCommand{RolesToItem: []string{role}}
		command := dbo4linkage.RelationshipItemRolesCommand{ItemRef: entryRef(happeningID), Add: roles}
		if remove {
			command.Add, command.Remove = nil, roles
		}
		return contactRef(contactID), command
	}},
}

// linkageWorld is grantsWorld with the contact documents carrying relatedIDs,
// as stored contacts do (core validates the other endpoint it reads).
func linkageWorld(t *testing.T, heldRole string, opts grantsOptions) (context.Context, dal.DB) {
	t.Helper()
	ctx, db := grantsWorld(t, heldRole, opts)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for _, contactID := range []string{"cowner", "cadmin", "cmember", "chost", "cmoderator", grantsTarget, grantsHeld, grantsAdjOnly} {
			if err := tx.Update(ctx, dal4contactus.NewContactKey(pricesTestSpaceID, contactID),
				[]update.Update{update.ByFieldName("relatedIDs", []string{dbo4linkage.NoRelatedID})}); err != nil {
				return err
			}
		}
		return nil
	}))
	return ctx, db
}

func entryHolds(t *testing.T, ctx context.Context, db dal.DB, contactID, role string) bool {
	t.Helper()
	return holds(readHappening(t, ctx, db).Related, contactID, role)
}

// TestGenericLinkageShowRoleMatrix: adding a show role to a member's contact,
// and removing one a contact holds, through both generic routes and in both
// directions, is allowed exactly as the show-role rule allows it; a refusal
// writes nothing.
func TestGenericLinkageShowRoleMatrix(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			for _, role := range dbo4calendarius.HappeningShowRoles {
				for _, remove := range []bool{false, true} {
					verb := "add"
					if remove {
						verb = "remove"
					}
					for _, actor := range grantsActors {
						t.Run(route.name+"/"+direction.name+"/"+verb+"/"+role+"/"+actor, func(t *testing.T) {
							ctx, db := linkageWorld(t, role, grantsOptions{})
							contactID := grantsTarget
							if remove {
								contactID = grantsHeld
							}
							source, command := direction.request(pricesTestHappeningID, contactID, role, remove)
							err := route.run(linkageAs(t, ctx, actor), source, command)
							allowed := byRule(actor, role)
							if allowed {
								require.NoError(t, err)
							} else {
								require.Error(t, err)
								if actor != actorOutsider {
									assert.ErrorIs(t, err, facade.ErrUnauthorized)
								}
							}
							changed := entryHolds(t, ctx, db, contactID, role) == !remove
							assert.Equal(t, allowed, changed, "stored change")
						})
					}
				}
			}
		}
	}
}

// TestGenericLinkageMemberStoresHostOnOwnContact is the first reviewer attack:
// a plain member puts host on their own contact. Refused, not stored.
func TestGenericLinkageMemberStoresHostOnOwnContact(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
				own := grantsContactOf[actorMember]
				source, command := direction.request(pricesTestHappeningID, own, dbo4calendarius.HappeningParticipantRoleHost, false)
				err := route.run(linkageAs(t, ctx, actorMember), source, command)
				assert.ErrorIs(t, err, facade.ErrUnauthorized)
				assert.False(t, entryHolds(t, ctx, db, own, dbo4calendarius.HappeningParticipantRoleHost), "host stored")
			})
		}
	}
}

// TestGenericLinkageMemberRemovesAnothersShowRole is the second attack: a
// plain member removes the host. Refused, the host stays.
func TestGenericLinkageMemberRemovesAnothersShowRole(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
				source, command := direction.request(pricesTestHappeningID, "chost", dbo4calendarius.HappeningParticipantRoleHost, true)
				err := route.run(linkageAs(t, ctx, actorMember), source, command)
				assert.ErrorIs(t, err, facade.ErrUnauthorized)
				assert.True(t, entryHolds(t, ctx, db, "chost", dbo4calendarius.HappeningParticipantRoleHost), "host removed")
			})
		}
	}
}

// TestGenericLinkageEmptyRoleKey is the third attack: an empty role key, which
// core's RolesCommand.Validate lets through and the stored record then fails
// validation with. Refused for everyone, also the owner, in both directions.
func TestGenericLinkageEmptyRoleKey(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			for _, actor := range []string{actorMember, actorOwner} {
				t.Run(route.name+"/"+direction.name+"/"+actor, func(t *testing.T) {
					ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
					source, command := direction.request(pricesTestHappeningID, grantsTarget, "", false)
					err := route.run(linkageAs(t, ctx, actor), source, command)
					assert.True(t, validation.IsBadRequestError(err), "err = %v, want a bad request", err)
					happening := readHappening(t, ctx, db)
					assert.Nil(t, happening.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][grantsTarget], "empty key stored")
					assert.NoError(t, happening.Validate())
				})
			}
		}
	}
}

// TestGenericLinkageOrdinaryRolesKeepWorking: on an ordinary entry a plain
// member still adds and removes a participant through both routes, both
// directions.
func TestGenericLinkageOrdinaryRolesKeepWorking(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
				participant := dbo4calendarius.HappeningParticipantRoleParticipant
				ctxMember := linkageAs(t, ctx, actorMember)
				source, command := direction.request(pricesTestHappeningID, grantsTarget, participant, false)
				require.NoError(t, route.run(ctxMember, source, command))
				assert.True(t, entryHolds(t, ctx, db, grantsTarget, participant), "participant not stored")
				source, command = direction.request(pricesTestHappeningID, grantsTarget, participant, true)
				require.NoError(t, route.run(ctxMember, source, command))
				assert.False(t, entryHolds(t, ctx, db, grantsTarget, participant), "participant not removed")
			})
		}
	}
}

// TestGenericLinkageManagedShowEntry: an entry created through the show entry
// port of a registered extension takes no relationship change through the
// generic routes, from anyone, in either direction: the calendar's own
// managed-entry refusal.
func TestGenericLinkageManagedShowEntry(t *testing.T) {
	const showID = "show1"
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			for _, role := range []string{dbo4calendarius.HappeningParticipantRoleParticipant, dbo4calendarius.HappeningParticipantRoleHost} {
				t.Run(route.name+"/"+direction.name+"/"+role, func(t *testing.T) {
					ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
					dal4calendarius.RegisterManagingExtension(testShowExt)
					require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
						return NewShowEntries(testShowExt).CreateShowEntry(ctx, tx, grantsUser(actorOwner),
							ShowEntryRef{SpaceID: pricesTestSpaceID, ShowID: showID}, testShowTitle, testShowSched)
					}))
					source, command := direction.request(showID, grantsTarget, role, false)
					err := route.run(linkageAs(t, ctx, actorOwner), source, command)
					var managed *dal4calendarius.ManagedEntryError
					require.ErrorAs(t, err, &managed)
					assert.Equal(t, "This show is managed in QnAStage", managed.Error())
					entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, showID)
					require.NoError(t, db.Get(ctx, entry.Record))
					assert.False(t, holds(entry.Data.Related, grantsTarget, role), "stored on a managed entry")
				})
			}
		}
	}
}

// TestGenericLinkageFailsClosedWithoutPolicy: with calendar entries declared
// protected, a request with no registry, or a registry without the calendar's
// binding, is refused even for an ordinary role, and nothing is written.
func TestGenericLinkageFailsClosedWithoutPolicy(t *testing.T) {
	linkagePolicies(t) // declares the collection protected
	empty, err := facade4linkage.NewRelationshipMutationPolicies(nil)
	require.NoError(t, err)
	for name, bind := range map[string]func(context.Context) context.Context{
		"no registry":         func(ctx context.Context) context.Context { return ctx },
		"registry without it": empty.Bind,
	} {
		for _, route := range linkageRoutes {
			for _, direction := range linkageDirections {
				t.Run(name+"/"+route.name+"/"+direction.name, func(t *testing.T) {
					ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
					source, command := direction.request(pricesTestHappeningID, grantsTarget, dbo4calendarius.HappeningParticipantRoleParticipant, false)
					err := route.run(facade.NewContextWithUserID(bind(ctx), grantsUser(actorOwner)), source, command)
					assert.ErrorIs(t, err, facade.ErrUnauthorized)
					assert.False(t, entryHolds(t, ctx, db, grantsTarget, dbo4calendarius.HappeningParticipantRoleParticipant))
				})
			}
		}
	}
}

// TestMustProtect: a failed declaration stops the process at load time.
func TestMustProtect(t *testing.T) {
	assert.NotPanics(t, func() { mustProtect(nil) })
	assert.PanicsWithError(t, "boom", func() { mustProtect(errors.New("boom")) })
}

// TestRegisterProtectedHappeningsIsIdempotent: the host may call it again.
func TestRegisterProtectedHappeningsIsIdempotent(t *testing.T) {
	require.NoError(t, RegisterProtectedHappenings())
	require.NoError(t, RegisterProtectedHappenings())
	binding := HappeningRelationshipPolicyBinding()
	assert.Equal(t, coretypes.ModuleCollectionRef{ModuleID: "calendarius", Collection: "happenings"}, binding.Collection)
	assert.NotNil(t, binding.Policy)
}

// authorizeBatch runs the policy directly in a read-only transaction.
func authorizeBatch(ctx context.Context, db dal.DB, batch contract4linkage.RelationshipMutationBatch) error {
	return db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		return happeningRelationshipPolicy{}.AuthorizeRelationshipMutation(ctx, tx, batch)
	})
}

func entryMutation(spaceID coretypes.SpaceID, happeningID string, before, proposed dbo4linkage.RelatedModules) contract4linkage.RelationshipEntityMutation {
	return contract4linkage.RelationshipEntityMutation{
		Ref:      contract4linkage.RelationshipEntityRef{SpaceID: spaceID, ItemRef: coretypes.ItemRef{ExtID: "calendarius", Collection: "happenings", ItemID: happeningID}},
		Before:   dbo4linkage.WithRelatedAndIDs{WithRelated: dbo4linkage.WithRelated{Related: before}},
		Proposed: dbo4linkage.WithRelatedAndIDs{WithRelated: dbo4linkage.WithRelated{Related: proposed}},
	}
}

// TestHappeningRelationshipPolicyEdges: the cases the routes cannot reach.
func TestHappeningRelationshipPolicyEdges(t *testing.T) {
	hostOf := func(contactID string) dbo4linkage.RelatedModules {
		return grantsRelated(map[string][]string{contactID: {dbo4calendarius.HappeningParticipantRoleHost}})
	}
	t.Run("an entry with no Space is refused", func(t *testing.T) {
		ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
		err := authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
			Entities: []contract4linkage.RelationshipEntityMutation{entryMutation("", "h1", nil, nil)},
		})
		assert.ErrorIs(t, err, facade.ErrUnauthorized)
	})
	t.Run("a role key with surrounding spaces is refused", func(t *testing.T) {
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		bad := &dbo4linkage.RelatedItem{RolesToItem: dbo4linkage.RelationshipRoles{" ": nil}}
		// Many nil items beside the bad one: map order is random, so a nil
		// item that ended the walk would be met first nearly every time.
		withNils := dbo4linkage.RelatedItems{"bad": bad}
		for _, id := range []string{"n1", "n2", "n3", "n4", "n5", "n6", "n7", "n8"} {
			withNils[id] = nil
		}
		for name, related := range map[string]dbo4linkage.RelatedModules{
			"rolesOfItem": grantsRelated(map[string][]string{grantsTarget: {"host "}}),
			"rolesToItem": {"assetus": {"assets": {"a2": bad}}},
			"after nils":  {"assetus": {"assets": withNils}},
		} {
			for range 20 {
				err := authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
					ActorUserID: grantsUser(actorOwner),
					Entities:    []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, nil, related)},
				})
				require.True(t, validation.IsBadRequestError(err), "%s: err = %v", name, err)
			}
		}
	})
	t.Run("a member's entry that cannot be read is refused", func(t *testing.T) {
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		err := authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
			ActorUserID: grantsUser(actorMember),
			Entities:    []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, "missing", nil, nil)},
		})
		assert.True(t, dalrecord.IsNotFound(err), "err = %v", err)
	})
	t.Run("no Space record, no actor, or not a member: the same refusal, even for an ordinary role", func(t *testing.T) {
		participant := grantsRelated(map[string][]string{grantsTarget: {dbo4calendarius.HappeningParticipantRoleParticipant}})
		emptyCtx, emptyDB := sneatcoretesting.ContextWithMemoryDB(context.Background())
		require.NoError(t, emptyDB.RunReadwriteTransaction(emptyCtx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID),
				&map[string]any{"title": "no Space"}))
		}))
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		for name, run := range map[string]func(related dbo4linkage.RelatedModules) error{
			"no Space record": func(related dbo4linkage.RelatedModules) error {
				return authorizeBatch(emptyCtx, emptyDB, contract4linkage.RelationshipMutationBatch{ActorUserID: grantsUser(actorOwner),
					Entities: []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, nil, related)}})
			},
			"no actor": func(related dbo4linkage.RelatedModules) error {
				return authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
					Entities: []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, nil, related)}})
			},
			"not a member": func(related dbo4linkage.RelatedModules) error {
				return authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{ActorUserID: grantsUser(actorOutsider),
					Entities: []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, "missing", nil, related)}})
			},
		} {
			for _, related := range []dbo4linkage.RelatedModules{hostOf(grantsTarget), participant} {
				assert.Equal(t, errEntryUnavailable, run(related), name)
			}
		}
	})
	t.Run("only calendar entries are checked", func(t *testing.T) {
		ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
		other := entryMutation("", "c1", nil, grantsRelated(map[string][]string{"x": {""}}))
		for _, ref := range []coretypes.ItemRef{
			{ExtID: "contactus", Collection: "happenings", ItemID: "c1"},
			{ExtID: "calendarius", Collection: "contacts", ItemID: "c1"},
		} {
			other.Ref.ItemRef = ref
			assert.NoError(t, authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
				Entities: []contract4linkage.RelationshipEntityMutation{other},
			}), "%v", ref)
		}
	})
	t.Run("the host of the entry may add a moderator, the policy reads current authority", func(t *testing.T) {
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		before := readHappening(t, ctx, db).Related
		proposed := grantsRelated(map[string][]string{
			"chost": {dbo4calendarius.HappeningParticipantRoleHost}, "cmoderator": {dbo4calendarius.HappeningParticipantRoleModerator},
			grantsHeld: {dbo4calendarius.HappeningParticipantRoleCaller}, grantsTarget: {dbo4calendarius.HappeningParticipantRoleModerator},
		})
		batch := contract4linkage.RelationshipMutationBatch{
			ActorUserID: grantsUser(actorHost), ObservedAt: time.Now(),
			Entities: []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, before, proposed)},
		}
		assert.NoError(t, authorizeBatch(ctx, db, batch))
		batch.ActorUserID = grantsUser(actorModerator)
		assert.ErrorIs(t, authorizeBatch(ctx, db, batch), facade.ErrUnauthorized)
	})
	t.Run("a host or moderator given here must be a member", func(t *testing.T) {
		ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
		before := readHappening(t, ctx, db).Related
		proposed := grantsRelated(map[string][]string{
			"chost": {dbo4calendarius.HappeningParticipantRoleHost}, "cmoderator": {dbo4calendarius.HappeningParticipantRoleModerator},
			grantsHeld: {dbo4calendarius.HappeningParticipantRoleCaller, dbo4calendarius.HappeningParticipantRoleHost},
		})
		err := authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
			ActorUserID: grantsUser(actorOwner),
			Entities:    []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, before, proposed)},
		})
		assert.ErrorIs(t, err, facade.ErrBadRequest)
		assert.False(t, errors.Is(err, facade.ErrUnauthorized))
	})
}

// TestGenericLinkageHostGrantNeedsAMember: through the route, the owner may
// not make a contact that is not bound to a member the host.
func TestGenericLinkageHostGrantNeedsAMember(t *testing.T) {
	ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleCaller, grantsOptions{})
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := seedContactDoc(ctx, tx, "cguest", "", "active"); err != nil {
			return err
		}
		return tx.Update(ctx, dal4contactus.NewContactKey(pricesTestSpaceID, "cguest"),
			[]update.Update{update.ByFieldName("relatedIDs", []string{dbo4linkage.NoRelatedID})})
	}))
	source, command := linkageDirections[0].request(pricesTestHappeningID, "cguest", dbo4calendarius.HappeningParticipantRoleHost, false)
	err := linkageRoutes[0].run(linkageAs(t, ctx, actorOwner), source, command)
	assert.ErrorIs(t, err, facade.ErrBadRequest)
	assert.False(t, entryHolds(t, ctx, db, "cguest", dbo4calendarius.HappeningParticipantRoleHost))
	// A guest may be a caller.
	source, command = linkageDirections[0].request(pricesTestHappeningID, "cguest", dbo4calendarius.HappeningParticipantRoleCaller, false)
	require.NoError(t, linkageRoutes[0].run(linkageAs(t, ctx, actorOwner), source, command))
	assert.True(t, entryHolds(t, ctx, db, "cguest", dbo4calendarius.HappeningParticipantRoleCaller))
	// ... and a viewer.
	source, command = linkageDirections[0].request(pricesTestHappeningID, "cguest", dbo4calendarius.HappeningParticipantRoleViewer, false)
	require.NoError(t, linkageRoutes[0].run(linkageAs(t, ctx, actorOwner), source, command))
	assert.True(t, entryHolds(t, ctx, db, "cguest", dbo4calendarius.HappeningParticipantRoleViewer))
}

func TestGenericLinkageRoutesShortSingleContactChangesThroughCalendarius(t *testing.T) {
	const date = "2027-01-11"
	const participant = dbo4calendarius.HappeningParticipantRoleParticipant
	const helper = "family-helper"
	const rejection = "change calendar contacts through the happening's participant operations"
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, participant, grantsOptions{})
				member := linkageAs(t, ctx, actorMember)
				request := createProjectedSingleFixture(t, member, date)
				load := func(wantIDs []string) {
					t.Helper()
					day := dbo4calendarius.NewCalendarDayEntry(pricesTestSpaceID, date)
					require.NoError(t, db.Get(ctx, day.Record))
					require.NotNil(t, day.Data.Singles[request.HappeningID])
					require.Equal(t, wantIDs, *day.Data.Singles[request.HappeningID].ContactIDs)
					happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, request.HappeningID)
					require.NoError(t, db.Get(ctx, happening.Record))
					require.Equal(t, wantIDs, dbo4calendarius.SingleCalendarContactIDs(pricesTestSpaceID, happening.Data.Related))
				}
				source, add := direction.request(request.HappeningID, grantsTarget, participant, false)
				err := route.run(member, source, add)
				require.ErrorContains(t, err, rejection)
				require.True(t, validation.IsBadRequestError(err))
				load([]string{})

				participants := addParticipantsRequest(contactRefWithRole(grantsTarget, participant))
				participants.HappeningRequest = request
				require.NoError(t, AddParticipantsToHappening(member, participants))
				load([]string{grantsTarget})
				// A generic role grant or removal can still run when the contact
				// already has an independent document role on the happening.
				source, add = direction.request(request.HappeningID, grantsTarget, helper, false)
				require.NoError(t, route.run(member, source, add))
				source, remove := direction.request(request.HappeningID, grantsTarget, helper, true)
				require.NoError(t, route.run(member, source, remove))
				source, remove = direction.request(request.HappeningID, grantsTarget, participant, true)
				require.ErrorContains(t, route.run(member, source, remove), rejection)
				load([]string{grantsTarget})
			})
		}
	}
}

func TestGenericLinkageStillAllowsAShortSingleNonContactChange(t *testing.T) {
	ctx, db := linkageWorld(t, dbo4calendarius.HappeningParticipantRoleParticipant, grantsOptions{})
	member := linkageAs(t, ctx, actorMember)
	request := createProjectedSingleFixture(t, member, "2027-01-11")
	assets := dbo4linkage.RelatedModules{
		"assetus": {"assets": {"marked": {Associated: true}}},
	}
	err := authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
		ActorUserID: grantsUser(actorMember),
		Entities:    []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, request.HappeningID, nil, assets)},
	})
	require.NoError(t, err)
}

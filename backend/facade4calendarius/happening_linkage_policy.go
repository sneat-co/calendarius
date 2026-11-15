package facade4calendarius

import (
	"context"
	"fmt"
	"strings"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

// Calendar entries on the generic linkage routes of sneat-core-modules
// (/linkage/update_item_relationships, and /v0/space/update_related through
// the happenings DBO factory). Both reach facade4linkage.UpdateRelatedFields,
// which hands the whole planned batch, reciprocal endpoints included, to the
// policy bound to a protected collection, and refuses the request when the
// collection is protected and no policy is bound.
//
// For every calendar entry in the batch (whether the request names the entry
// or the entry is the other side of it):
//
//   - a role key that is empty or has surrounding spaces is refused (400);
//   - an entry managed by a registered extension (its show marker) takes no
//     relationship change here at all: the ManagedEntryError of the calendar's
//     own routes ("This show is managed in ..."). People and roles on such an
//     entry go through the calendar's add/remove participant routes;
//   - a show role (host, moderator, caller, speaker) added or removed must be
//     allowed by the show-role rule in show_role_grants.go for the acting
//     user, exactly as add_participants applies it, including "a host or
//     moderator must be a member of the Space" (403, or 400 for that one);
//   - anything else (ordinary roles on ordinary entries) passes as before.

var protectedHappenings = coretypes.ModuleCollectionRef{
	ModuleID:   const4calendarius.ExtensionID,
	Collection: const4calendarius.HappeningsCollection,
}

// RegisterProtectedHappenings declares calendarius/happenings protected on
// the generic linkage routes: from then on core refuses every generic
// relationship change that touches a calendar entry unless the request
// carries a registry with HappeningRelationshipPolicyBinding. Idempotent and
// process-wide; calendariusext.Extension calls it.
func RegisterProtectedHappenings() error {
	return facade4linkage.RegisterProtectedRelationshipCollection(protectedHappenings)
}

// HappeningRelationshipPolicyBinding is the policy the host passes, with its
// other bindings, to facade4linkage.NewRelationshipMutationPolicies.
// RegisterProtectedHappenings must have run first (it does once the
// Calendarius extension is configured).
func HappeningRelationshipPolicyBinding() contract4linkage.RelationshipPolicyBinding {
	return contract4linkage.RelationshipPolicyBinding{Collection: protectedHappenings, Policy: happeningRelationshipPolicy{}}
}

type happeningRelationshipPolicy struct{}

func (happeningRelationshipPolicy) AuthorizeRelationshipMutation(
	ctx context.Context, tx dal.ReadTransaction, batch contract4linkage.RelationshipMutationBatch,
) error {
	for _, entity := range batch.Entities {
		if entity.Ref.ItemRef.ExtID != protectedHappenings.ModuleID ||
			entity.Ref.ItemRef.Collection != protectedHappenings.Collection {
			continue
		}
		if err := authorizeHappeningRelationshipMutation(ctx, tx, batch.ActorUserID, entity); err != nil {
			return err
		}
	}
	return nil
}

func authorizeHappeningRelationshipMutation(
	ctx context.Context, tx dal.ReadTransaction, actorUserID string,
	entity contract4linkage.RelationshipEntityMutation,
) error {
	if entity.Ref.SpaceID == "" {
		return fmt.Errorf("%w: a calendar entry belongs to a Space", facade.ErrUnauthorized)
	}
	if err := refuseBlankRoleKeys(entity.Proposed.Related); err != nil {
		return err
	}
	happening := dbo4calendarius.NewHappeningEntry(entity.Ref.SpaceID, entity.Ref.ItemRef.ItemID)
	if err := tx.Get(ctx, happening.Record); err != nil {
		return fmt.Errorf("failed to read the calendar entry to check its relationships: %w", err)
	}
	if err := dal4calendarius.GuardManagedEntry(happening.Data); err != nil {
		return err
	}
	changes := showRoleChangesBetween(entity.Before.Related, entity.Proposed.Related)
	if len(changes) == 0 {
		return nil
	}
	space := dbo4spaceus.NewSpaceEntry(entity.Ref.SpaceID)
	if err := tx.Get(ctx, space.Record); err != nil {
		return fmt.Errorf("failed to read the Space to check show roles: %w", err)
	}
	return authorizeShowRoleGrants(ctx, tx, space, actorUserID, happening.Data, changes)
}

// refuseBlankRoleKeys refuses a related map that would store a role key that
// is empty or has surrounding spaces, in either direction.
func refuseBlankRoleKeys(related dbo4linkage.RelatedModules) error {
	for moduleID, collections := range related {
		for collection, items := range collections {
			for itemID, item := range items {
				if item == nil {
					continue
				}
				for direction, roles := range map[string]dbo4linkage.RelationshipRoles{
					"rolesOfItem": item.RolesOfItem, "rolesToItem": item.RolesToItem,
				} {
					for role := range roles {
						if role == "" || strings.TrimSpace(role) != role {
							return validation.NewErrBadRequestFieldValue(
								fmt.Sprintf("related.%s.%s.%s.%s", moduleID, collection, itemID, direction),
								fmt.Sprintf("a relationship role must not be empty or have surrounding spaces: %q", role))
						}
					}
				}
			}
		}
	}
	return nil
}

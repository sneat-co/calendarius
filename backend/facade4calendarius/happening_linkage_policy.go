package facade4calendarius

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"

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
	"golang.org/x/text/unicode/norm"
)

// Calendar entries on the generic linkage routes of sneat-core-modules
// (/linkage/update_item_relationships, and /v0/space/update_related through
// the happenings DBO factory). Both reach facade4linkage.UpdateRelatedFields,
// which hands the whole planned batch, reciprocal endpoints included, to the
// policy bound to a protected collection, and refuses the request when the
// collection is protected and no policy is bound.
//
// For every calendar entry in the batch (whether the request names the entry
// or the entry is the other side of it), the policy compares the entry's
// related map before and as proposed, every link and both directions
// (rolesOfItem and rolesToItem), so it judges the result, not the commands:
//
//   - the acting user must be a member of the entry's Space. Otherwise the
//     refusal is the same whatever the entry is (403, errEntryUnavailable);
//   - a product-gated home (Space InviteGate set) refuses every change, read in
//     the same transaction (403), exactly as the calendar's ordinary writes do;
//   - an entry managed by a registered extension (its show marker) takes no
//     change here (the calendar's ManagedEntryError, 400). Nor does a
//     source-linked date task (400, as the calendar's own worker refuses it).
//     People and roles on a managed show go through the calendar's own
//     add/remove participant routes;
//   - a role key added or rewritten must not be empty or have surrounding
//     spaces, and must not look like a show role without being one exactly
//     (case, compatibility forms, invisible characters) (400);
//   - a show role goes only in rolesOfItem
//     of a contact link; added anywhere else it is refused (400);
//   - a show role added, removed or rewritten (a remove and add in one
//     request is a re-grant) must be allowed by the show-role rule in
//     show_role_grants.go for the acting user, as add_participants applies it,
//     including "a host or moderator must be a member of the Space";
//   - on an Event, parent and child keys are its structure and change only
//     through the calendar's Event hierarchy (400);
//   - a change to the contact IDs projected on a short one-off must go
//     through Calendarius's participant operations, which update the day
//     documents with the entry. A role-only change that keeps the same IDs
//     may still use the generic linkage routes;
//   - anything else (ordinary roles on ordinary entries) passes as before.
//
// A recurring entry's brief in the Space record is not updated by these
// routes (core does not write it). It gives no authority while the entry's
// record exists: the calendar's routes read show roles from the record, and
// only an entry with no record falls back to the brief, which these routes
// cannot reach (core reads the record first).

var protectedHappenings = coretypes.ModuleCollectionRef{
	ModuleID:   const4calendarius.ExtensionID,
	Collection: const4calendarius.HappeningsCollection,
}

// The protection is declared when this package is loaded, so any binary that
// links the calendar protects its entries before it serves a request.
func init() {
	mustProtect(RegisterProtectedHappenings())
}

func mustProtect(err error) {
	if err != nil {
		panic(err)
	}
}

// RegisterProtectedHappenings declares calendarius/happenings protected on
// the generic linkage routes: core then refuses every generic relationship
// change that touches a calendar entry unless the request carries a registry
// with HappeningRelationshipPolicyBinding. Idempotent and process-wide; it
// runs when this package is loaded.
func RegisterProtectedHappenings() error {
	return facade4linkage.RegisterProtectedRelationshipCollection(protectedHappenings)
}

// HappeningRelationshipPolicyBinding is the policy the host passes, with its
// other bindings, to facade4linkage.NewRelationshipMutationPolicies.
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

// errEntryUnavailable is the one refusal for a user who is not a member of
// the entry's Space: it says nothing of whether the entry exists or what it is.
var errEntryUnavailable = fmt.Errorf("%w: the calendar entry is not available to this user", facade.ErrUnauthorized)

func authorizeHappeningRelationshipMutation(
	ctx context.Context, tx dal.ReadTransaction, actorUserID string,
	entity contract4linkage.RelationshipEntityMutation,
) error {
	if entity.Ref.SpaceID == "" { // no actor is no member: refused below
		return errEntryUnavailable
	}
	space := dbo4spaceus.NewSpaceEntry(entity.Ref.SpaceID)
	if err := tx.Get(ctx, space.Record); err != nil || !slices.Contains(space.Data.UserIDs, actorUserID) {
		return errEntryUnavailable
	}
	// A generic relationship change is an ordinary Calendar write: a product-
	// gated home refuses it on the Space loaded in this very transaction (so a
	// retry sees the current gate), after membership so non-members learn nothing.
	if err := dal4calendarius.CheckUngatedSpaceWrite(space.Data); err != nil {
		return err
	}
	happening := dbo4calendarius.NewHappeningEntry(entity.Ref.SpaceID, entity.Ref.ItemRef.ItemID)
	if err := tx.Get(ctx, happening.Record); err != nil {
		return fmt.Errorf("failed to read the calendar entry to check its relationships: %w", err)
	}
	if err := dal4calendarius.GuardManagedEntry(happening.Data); err != nil {
		return err
	}
	if happening.Data.SourceLinkedDateTask != nil {
		return validation.NewBadRequestError(errors.New("source-linked date task must be changed through its source owner"))
	}
	changes, err := roleKeyChanges(happening.Data, entity.Before.Related, entity.Proposed.Related)
	if err != nil {
		return err
	}
	if err := authorizeShowRoleGrants(ctx, tx, space, actorUserID, happening.Data, changes); err != nil {
		return err
	}
	// The generic policy is read-only. Refuse changes that would leave a short
	// one-off's projected contact IDs stale, regardless of which endpoint was
	// the source. Full-detail and non-contact changes need no day write.
	if !slices.Equal(
		dbo4calendarius.SingleCalendarContactIDs(entity.Ref.SpaceID, entity.Before.Related),
		dbo4calendarius.SingleCalendarContactIDs(entity.Ref.SpaceID, entity.Proposed.Related),
	) && len(dbo4calendarius.ProjectSingleCalendar(entity.Ref.SpaceID, happening.Data).Days) != 0 {
		return validation.NewErrBadRequestFieldValue("related", "change calendar contacts through the happening's participant operations")
	}
	return nil
}

// roleKeyChanges compares every role key of every link, in both directions,
// refuses a key the generic routes may not write, and returns the show-role
// changes the show-role rule must allow.
func roleKeyChanges(entry *dbo4calendarius.HappeningDbo, before, after dbo4linkage.RelatedModules) (changes []showRoleChange, err error) {
	for _, link := range relatedLinks(before, after) {
		beforeItem, afterItem := relatedItem(before, link), relatedItem(after, link)
		for _, direction := range []string{"rolesOfItem", "rolesToItem"} {
			beforeRoles, afterRoles := directionRoles(beforeItem, direction), directionRoles(afterItem, direction)
			for _, role := range roleKeys(beforeRoles, afterRoles) {
				beforeRole, held := beforeRoles[role]
				afterRole, kept := afterRoles[role]
				if held && kept && reflect.DeepEqual(beforeRole, afterRole) {
					continue
				}
				field := fmt.Sprintf("related.%s.%s.%s.%s", link[0], link[1], link[2], direction)
				if err = refuseRoleKey(entry, link, direction, role, kept); err != nil {
					return nil, validation.NewErrBadRequestFieldValue(field, err.Error())
				}
				if dbo4calendarius.IsHappeningShowRole(role) {
					changes = append(changes, showRoleChange{contactID: link[2], role: role, removed: !kept})
				}
			}
		}
	}
	return changes, nil // links and keys are walked sorted, so the order is stable
}

// refuseRoleKey: the key changed on link in direction; kept says it is in the
// proposed map (added or rewritten) rather than removed.
func refuseRoleKey(entry *dbo4calendarius.HappeningDbo, link [3]string, direction, role string, kept bool) error {
	if entry.Kind == dbo4calendarius.HappeningKindEvent &&
		(role == dbo4linkage.RelationshipRoleParent || role == dbo4linkage.RelationshipRoleChild) {
		return fmt.Errorf("the %q role is the Event's structure and changes only through the Event hierarchy", role)
	}
	if !kept {
		return nil
	}
	if role == "" || strings.TrimSpace(role) != role {
		return fmt.Errorf("a relationship role must not be empty or have surrounding spaces: %q", role)
	}
	if dbo4calendarius.IsHappeningShowRole(role) {
		if link[0] != dbo4calendarius.ParticipantRolesModuleID || link[1] != dbo4calendarius.ParticipantRolesCollectionID || direction != "rolesOfItem" {
			return fmt.Errorf("the show role %q goes only in rolesOfItem of a contact", role)
		}
		return nil
	}
	if looksLikeShowRole(role) {
		return fmt.Errorf("%q looks like a show role but does not match an allowed name: %s", role, strings.Join(dbo4calendarius.HappeningShowRoles, ", "))
	}
	return nil
}

// looksLikeShowRole reports whether role, which is not exactly a show role,
// becomes one once compatibility forms (NFKC), invisible (format) characters
// and letter case are set aside. Surrounding spaces are refused before this.
func looksLikeShowRole(role string) bool {
	folded := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, norm.NFKC.String(role))
	return slices.ContainsFunc(dbo4calendarius.HappeningShowRoles, func(showRole string) bool {
		return strings.EqualFold(folded, showRole)
	})
}

// relatedLinks lists every (module, collection, item) of either map, sorted.
func relatedLinks(relatedMaps ...dbo4linkage.RelatedModules) [][3]string {
	links := make(map[[3]string]bool)
	for _, related := range relatedMaps {
		for moduleID, collections := range related {
			for collection, items := range collections {
				for itemID := range items {
					links[[3]string{moduleID, collection, itemID}] = true
				}
			}
		}
	}
	return slices.SortedFunc(maps.Keys(links), func(a, b [3]string) int {
		return cmp.Or(strings.Compare(a[0], b[0]), strings.Compare(a[1], b[1]), strings.Compare(a[2], b[2]))
	})
}

func relatedItem(related dbo4linkage.RelatedModules, link [3]string) *dbo4linkage.RelatedItem {
	return related[link[0]][link[1]][link[2]]
}

func directionRoles(item *dbo4linkage.RelatedItem, direction string) dbo4linkage.RelationshipRoles {
	switch {
	case item == nil:
		return nil
	case direction == "rolesOfItem":
		return item.RolesOfItem
	default:
		return item.RolesToItem
	}
}

// roleKeys lists the keys of both role maps, sorted.
func roleKeys(roleMaps ...dbo4linkage.RelationshipRoles) []string {
	keys := make(map[string]bool)
	for _, roles := range roleMaps {
		for role := range roles {
			keys[role] = true
		}
	}
	return slices.Sorted(maps.Keys(keys))
}

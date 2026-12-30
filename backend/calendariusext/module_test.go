package calendariusext

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dto4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/extension"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configuredExtension: Extension registers the DBO factory, which panics on a
// second registration, so the tests configure it once.
var configuredExtension = sync.OnceValue(Extension)

func TestModule(t *testing.T) {
	opts := new(facade4calendarius.GoogleOptions)
	bindCalendarQueue(facade4calendarius.CalendarConnections{Google: opts})
	require.NotNil(t, opts.Enqueue)
	m := configuredExtension()
	extension.AssertExtension(t, m, extension.Expected{
		ExtID:         const4calendarius.ExtensionID,
		HandlersCount: 33,
		DelayersCount: 2,
	})

	if item := happeningDboFactory.NewItemDbo(); item == nil {
		t.Fatal("expected non-nil item dbo")
	}
	if mod := happeningDboFactory.NewSpaceModuleDbo(); mod == nil {
		t.Fatal("expected non-nil space module dbo")
	}
}

// TestExtensionProtectsHappeningsOnGenericLinkage: with the extension
// configured, a host that bound no policy gets a refusal on both generic
// routes (update_related through the DBO factory the extension registers),
// and a host that binds the calendar's policy gets the show-role rule while
// an ordinary link keeps working.
func TestExtensionProtectsHappeningsOnGenericLinkage(t *testing.T) {
	configuredExtension()
	policies, err := facade4linkage.NewRelationshipMutationPolicies([]contract4linkage.RelationshipPolicyBinding{
		facade4calendarius.HappeningRelationshipPolicyBinding(),
	})
	require.NoError(t, err)

	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	const spaceID, userID, happeningID = coretypes.SpaceID("s1"), "u1", "h1"
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt, space.Data.CreatedBy = time.Now(), userID
	space.Data.IncreaseVersion(space.Data.CreatedAt, userID)
	space.Data.Type, space.Data.CountryID, space.Data.Status = coretypes.SpaceTypeFamily, "IE", dbmodels.StatusActive
	space.Data.UserIDs = []string{userID}
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type, happening.Kind, happening.Status = dbo4calendarius.HappeningTypeRecurring, dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningStatusActive
	happening.Title, happening.UserIDs, happening.RelatedIDs = "Weekly", []string{userID}, []string{dbo4linkage.NoRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "18:00"}, End: dbo4calendarius.DateTime{Time: "19:00"}},
		Repeats: dbo4calendarius.RepeatPeriodWeekly, Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
	}}}
	contact := map[string]any{"title": "c1", "status": "active", "relatedIDs": []string{dbo4linkage.NoRelatedID}}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for _, r := range []record.Record{
			space.Record,
			record.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), new(dbo4calendarius.CalendariusSpaceDbo)),
			record.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), happening),
			record.NewRecordWithData(dal4contactus.NewContactKey(spaceID, "c1"), &contact),
		} {
			if err := tx.Set(ctx, r); err != nil {
				return err
			}
		}
		return nil
	}))
	add := func(role string) []dbo4linkage.RelationshipItemRolesCommand {
		return []dbo4linkage.RelationshipItemRolesCommand{{
			ItemRef: dbo4linkage.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "c1"},
			Add:     &dbo4linkage.RolesCommand{RolesOfItem: []string{role}},
		}}
	}
	updateRelated := func(ctx context.Context, role string) error {
		return facade4linkage.UpdateRelatedAndIDsOfSpaceItem(facade.NewContextWithUserID(ctx, userID), dto4linkage.UpdateRelatedRequest{
			SpaceItemRequest:          dto4spaceus.SpaceItemRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, ID: happeningID},
			ModuleCollectionRef:       coretypes.ModuleCollectionRef{ModuleID: const4calendarius.ExtensionID, Collection: const4calendarius.HappeningsCollection},
			UpdateRelatedFieldRequest: dto4linkage.UpdateRelatedFieldRequest{Related: add(role)},
		})
	}
	updateItem := func(ctx context.Context, role string) error {
		_, err := facade4linkage.UpdateItemRelationships(facade.NewContextWithUserID(ctx, userID), dto4linkage.UpdateItemRequest{
			SpaceRequest:              dto4spaceus.SpaceRequest{SpaceID: spaceID},
			ItemRef:                   dbo4linkage.ItemRef{ExtID: const4calendarius.ExtensionID, Collection: const4calendarius.HappeningsCollection, ItemID: happeningID},
			UpdateRelatedFieldRequest: dto4linkage.UpdateRelatedFieldRequest{Related: add(role)},
		})
		return err
	}
	for name, route := range map[string]func(context.Context, string) error{"update_related": updateRelated, "update_item_relationships": updateItem} {
		err = route(ctx, "participant")
		assert.ErrorIs(t, err, facade.ErrUnauthorized, name)
		assert.ErrorContains(t, err, "protected relationship mutation policy is unavailable", name)
		// u1 is a member with no contact of its own: no show-role authority.
		assert.ErrorIs(t, route(policies.Bind(ctx), "host"), facade.ErrUnauthorized, name)
		assert.NoError(t, route(policies.Bind(ctx), "participant"), name)
	}
	stored := new(dbo4calendarius.HappeningDbo)
	require.NoError(t, db.Get(ctx, record.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), stored)))
	assert.Equal(t, []string{"participant"}, slices.Sorted(maps.Keys(stored.Related["contactus"]["contacts"]["c1"].RolesOfItem)))
}

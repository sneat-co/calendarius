package calendariusext

import (
	"context"
	"errors"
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
	m := configuredExtension()
	extension.AssertExtension(t, m, extension.Expected{
		ExtID:         const4calendarius.ExtensionID,
		HandlersCount: 26,
		DelayersCount: 1,
	})

	if item := happeningDboFactory.NewItemDbo(); item == nil {
		t.Fatal("expected non-nil item dbo")
	}
	if mod := happeningDboFactory.NewSpaceModuleDbo(); mod == nil {
		t.Fatal("expected non-nil space module dbo")
	}
}

// TestExtensionProtectsHappeningsOnGenericLinkage: once the extension is
// configured, the generic update_related route (through the DBO factory it
// registers) refuses a calendar entry's relationship change when the host
// bound no policy, and the policy binding composes into a registry.
func TestExtensionProtectsHappeningsOnGenericLinkage(t *testing.T) {
	configuredExtension()
	_, err := facade4linkage.NewRelationshipMutationPolicies([]contract4linkage.RelationshipPolicyBinding{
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
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for _, r := range []record.Record{
			space.Record,
			record.NewRecordWithData(dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), new(dbo4calendarius.CalendariusSpaceDbo)),
			record.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), happening),
		} {
			if err := tx.Set(ctx, r); err != nil {
				return err
			}
		}
		return nil
	}))
	err = facade4linkage.UpdateRelatedAndIDsOfSpaceItem(facade.NewContextWithUserID(ctx, userID), dto4linkage.UpdateRelatedRequest{
		SpaceItemRequest:    dto4spaceus.SpaceItemRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, ID: happeningID},
		ModuleCollectionRef: coretypes.ModuleCollectionRef{ModuleID: const4calendarius.ExtensionID, Collection: const4calendarius.HappeningsCollection},
		UpdateRelatedFieldRequest: dto4linkage.UpdateRelatedFieldRequest{Related: []dbo4linkage.RelationshipItemRolesCommand{{
			ItemRef: dbo4linkage.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "c1"},
			Add:     &dbo4linkage.RolesCommand{RolesOfItem: []string{"host"}},
		}}},
	})
	assert.ErrorIs(t, err, facade.ErrUnauthorized)
	assert.ErrorContains(t, err, "protected relationship mutation policy is unavailable")
}

func TestMustRegister(t *testing.T) {
	assert.NotPanics(t, func() { mustRegister(nil) })
	assert.PanicsWithError(t, "boom", func() { mustRegister(errors.New("boom")) })
}

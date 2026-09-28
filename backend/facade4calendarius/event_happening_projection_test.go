package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/strongoapp/with"
)

func newTestEventDbo(title string) *dbo4calendarius.HappeningDbo {
	return &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindEvent,
			Type:   dbo4calendarius.HappeningTypeSingle,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  title,
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"once": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start:        dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
							End:          dbo4calendarius.DateTime{Time: "11:00"},
							TimeZone:     "UTC",
							UTCOffset:    "+00:00",
							EndUTCOffset: "+00:00",
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				},
			},
		},
		Version: 1,
		CreatedFields: with.CreatedFields{
			CreatedAtField: with.CreatedAtField{CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)},
			CreatedByField: with.CreatedByField{CreatedBy: "user1"},
		},
		DatesFields: with.DatesFields{Dates: []string{"2026-09-01"}},
		WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{"user1"}},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
		},
	}
}

func newRelatedChild() *dbo4linkage.RelatedItem {
	return &dbo4linkage.RelatedItem{
		RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
		RolesToItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleParent: &dbo4linkage.RelationshipRole{}},
	}
}

func newRelatedParent() *dbo4linkage.RelatedItem {
	return &dbo4linkage.RelatedItem{
		RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleParent: &dbo4linkage.RelationshipRole{}},
		RolesToItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
	}
}

func linkParentAndChild(parentDbo, childDbo *dbo4calendarius.HappeningDbo, parentID, childID string) {
	if parentDbo.Related == nil {
		parentDbo.Related = make(dbo4linkage.RelatedModules)
	}
	if parentDbo.Related[string(moduleID)] == nil {
		parentDbo.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	}
	if parentDbo.Related[string(moduleID)][happeningsCollection] == nil {
		parentDbo.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	}
	parentDbo.Related[string(moduleID)][happeningsCollection][childID] = newRelatedChild()

	if childDbo.Related == nil {
		childDbo.Related = make(dbo4linkage.RelatedModules)
	}
	if childDbo.Related[string(moduleID)] == nil {
		childDbo.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	}
	if childDbo.Related[string(moduleID)][happeningsCollection] == nil {
		childDbo.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	}
	childDbo.Related[string(moduleID)][happeningsCollection][parentID] = newRelatedParent()
}

func TestLoadEventHappeningDbo(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	spaceID := coretypes.SpaceID("space1")

	// 1. Not found
	_, err := loadEventHappeningDbo(ctx, db, spaceID, "nonexistent")
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)

	// 2. Generic DB error
	failGetter := failingGetDB{err: errors.New("simulated load error")}
	_, err = loadEventHappeningDbo(ctx, failGetter, spaceID, "h1")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "load Event Happening")

	// 3. Success
	dbo := newTestEventDbo("Event 1")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, "h1"), dbo))
	}))
	loaded, err := loadEventHappeningDbo(ctx, db, spaceID, "h1")
	require.NoError(t, err)
	assert.Equal(t, "Event 1", loaded.Title)
}

func TestEventHappeningProjection_ValidationAndErrors(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	spaceID := coretypes.SpaceID("space1")

	// 1. nil dbo
	_, err := eventHappeningProjection(ctx, db, spaceID, "h1", nil, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)

	// 2. Kind != Event
	nonEventDbo := newTestEventDbo("Booking")
	nonEventDbo.Kind = dbo4calendarius.HappeningKindBooking
	_, err = eventHappeningProjection(ctx, db, spaceID, "h1", nonEventDbo, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)

	// 3. Type != Single && Type != Recurring
	badTypeDbo := newTestEventDbo("Bad Type")
	badTypeDbo.Type = "custom"
	_, err = eventHappeningProjection(ctx, db, spaceID, "h1", badTypeDbo, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)

	// 4. dbo.Validate() fails (e.g. empty title)
	corruptDbo := newTestEventDbo("Corrupt")
	corruptDbo.Title = ""
	_, err = eventHappeningProjection(ctx, db, spaceID, "h1", corruptDbo, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)

	// 5. event.Validate() fails: invalid happeningID
	validDboForBadID := newTestEventDbo("Valid DBO")
	_, err = eventHappeningProjection(ctx, db, spaceID, "bad@id", validDboForBadID, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)
	assert.Contains(t, err.Error(), "id must be a same-Space bare Happening ID")

	// 6. Success
	validDbo := newTestEventDbo("Valid Event")
	proj, err := eventHappeningProjection(ctx, db, spaceID, "h1", validDbo, nil)
	require.NoError(t, err)
	assert.Equal(t, "Valid Event", proj.Title)
	assert.Equal(t, int64(1), proj.Version)
}

func TestEventPricesProjectionAndDbo_NilEntries(t *testing.T) {
	// eventPricesProjection with nil element
	pricesDbo := []*dbo4calendarius.HappeningPrice{
		nil,
		{ID: "p1", Amount: money.NewAmount(money.CurrencyEUR, 100)},
	}
	projPrices := eventPricesProjection(pricesDbo)
	assert.Len(t, projPrices.Prices, 2)
	assert.Nil(t, projPrices.Prices[0])
	assert.Equal(t, "p1", projPrices.Prices[1].ID)

	// eventPricesDbo with nil element
	modelPrices := []*calendariusmodels.HappeningPrice{
		nil,
		{ID: "p2", Amount: money.NewAmount(money.CurrencyEUR, 200)},
	}
	dboPrices := eventPricesDbo(modelPrices)
	assert.Len(t, dboPrices.Prices, 2)
	assert.Nil(t, dboPrices.Prices[0])
	assert.Equal(t, "p2", dboPrices.Prices[1].ID)
}

func TestValidateAndProjectEventHierarchy_Errors(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	spaceID := coretypes.SpaceID("space1")

	// 1. hierarchy.Validate(happeningID) fails: too many children (> EventHappeningChildrenMax = 500)
	parentDbo := newTestEventDbo("Parent Many Children")
	parentDbo.Related = make(dbo4linkage.RelatedModules)
	parentDbo.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	parentDbo.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	for i := 0; i < calendariusmodels.EventHappeningChildrenMax+1; i++ {
		cid := fmt.Sprintf("child-%04d", i)
		parentDbo.Related[string(moduleID)][happeningsCollection][cid] = newRelatedChild()
	}
	_, err := validateAndProjectEventHierarchy(ctx, db, spaceID, "parent", parentDbo, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "childHappeningIDs exceeds maximum item count")

	// 2. Parent cannot be loaded (not found)
	childWithMissingParent := newTestEventDbo("Child Missing Parent")
	childWithMissingParent.Related = make(dbo4linkage.RelatedModules)
	childWithMissingParent.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	childWithMissingParent.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	childWithMissingParent.Related[string(moduleID)][happeningsCollection]["missing-parent"] = newRelatedParent()
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "child", childWithMissingParent, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "cannot be loaded")

	// 3. Parent does not link back to child (not reciprocal)
	parentWithoutChild := newTestEventDbo("Parent Without Child")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, "parent-norecip"), parentWithoutChild))
	}))
	childWithNoRecipParent := newTestEventDbo("Child")
	childWithNoRecipParent.Related = make(dbo4linkage.RelatedModules)
	childWithNoRecipParent.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	childWithNoRecipParent.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	childWithNoRecipParent.Related[string(moduleID)][happeningsCollection]["parent-norecip"] = newRelatedParent()
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "child", childWithNoRecipParent, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "is not reciprocal for child")

	// 4. Child cannot be loaded
	parentWithMissingChild := newTestEventDbo("Parent With Missing Child")
	parentWithMissingChild.Related = make(dbo4linkage.RelatedModules)
	parentWithMissingChild.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	parentWithMissingChild.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	parentWithMissingChild.Related[string(moduleID)][happeningsCollection]["missing-child"] = newRelatedChild()
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "parent", parentWithMissingChild, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "cannot be loaded")

	// 5. Child does not link back to parent (child not reciprocal)
	childWithoutParent := newTestEventDbo("Child Without Parent")
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, "child-norecip"), childWithoutParent))
	}))
	parentWithNoRecipChild := newTestEventDbo("Parent")
	parentWithNoRecipChild.Related = make(dbo4linkage.RelatedModules)
	parentWithNoRecipChild.Related[string(moduleID)] = make(dbo4linkage.RelatedCollections)
	parentWithNoRecipChild.Related[string(moduleID)][happeningsCollection] = make(dbo4linkage.RelatedItems)
	parentWithNoRecipChild.Related[string(moduleID)][happeningsCollection]["child-norecip"] = newRelatedChild()
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "parent", parentWithNoRecipChild, nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "is not reciprocal for parent")

	// 6. Cyclic parent chain: A -> B -> C -> A
	dboA := newTestEventDbo("Node A")
	dboB := newTestEventDbo("Node B")
	dboC := newTestEventDbo("Node C")
	linkParentAndChild(dboB, dboA, "nodeB", "nodeA") // B is parent of A
	linkParentAndChild(dboC, dboB, "nodeC", "nodeB") // C is parent of B
	linkParentAndChild(dboA, dboC, "nodeA", "nodeC") // A is parent of C
	overridesCycle := eventHappeningOverride{
		"nodeA": dboA,
		"nodeB": dboB,
		"nodeC": dboC,
	}
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "nodeA", dboA, overridesCycle)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "is cyclic at")

	// 7. Parent chain fails loading ancestor C
	dboChild := newTestEventDbo("Child")
	dboParent := newTestEventDbo("Parent")
	linkParentAndChild(dboParent, dboChild, "parent1", "child1")
	// Parent declares ancestor as parent
	dboParent.Related[string(moduleID)][happeningsCollection]["missing-ancestor"] = newRelatedParent()
	overridesAncestor := eventHappeningOverride{
		"child1":  dboChild,
		"parent1": dboParent,
	}
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "child1", dboChild, overridesAncestor)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "cannot be loaded")

	// 8. Parent chain: deriveEventHierarchy returns error on grandparent during traversal
	dboChild8 := newTestEventDbo("Child 8")
	dboParent8 := newTestEventDbo("Parent 8")
	dboGrandparent8 := newTestEventDbo("Grandparent 8")
	linkParentAndChild(dboParent8, dboChild8, "parent8", "child8")
	linkParentAndChild(dboGrandparent8, dboParent8, "grandparent8", "parent8")
	// Make grandparent declare an invalid structural Linkage item referencing itself
	dboGrandparent8.Related[string(moduleID)][happeningsCollection]["grandparent8"] = newRelatedParent()
	overridesGrandparent := eventHappeningOverride{
		"child8":       dboChild8,
		"parent8":      dboParent8,
		"grandparent8": dboGrandparent8,
	}
	_, err = validateAndProjectEventHierarchy(ctx, db, spaceID, "child8", dboChild8, overridesGrandparent)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "invalid structural Linkage endpoint")
}

func TestLoadEventHappeningForHierarchy_EdgeCases(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	spaceID := coretypes.SpaceID("space1")

	// 1. Override: Kind != Event
	badKindOverride := eventHappeningOverride{
		"h1": &dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindActivity,
				Type:   dbo4calendarius.HappeningTypeSingle,
				Status: dbo4calendarius.HappeningStatusActive,
			},
		},
	}
	_, err := loadEventHappeningForHierarchy(ctx, db, spaceID, "h1", badKindOverride)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "not a canonical Event Happening")

	// 2. Override: corrupt dbo (fails Validate)
	corruptOverride := eventHappeningOverride{
		"h1": &dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindEvent,
				Type:   dbo4calendarius.HappeningTypeSingle,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "", // invalid title
			},
		},
	}
	_, err = loadEventHappeningForHierarchy(ctx, db, spaceID, "h1", corruptOverride)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "is corrupt")

	// 3. Database: Kind != Event
	nonEventDbo := newTestEventDbo("Non-Event in DB")
	nonEventDbo.Kind = dbo4calendarius.HappeningKindBooking
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, "h-nonevent"), nonEventDbo))
	}))
	_, err = loadEventHappeningForHierarchy(ctx, db, spaceID, "h-nonevent", nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "not a canonical Event Happening")

	// 4. Database: corrupt dbo (fails Validate)
	corruptInDb := newTestEventDbo("Corrupt in DB")
	corruptInDb.Title = ""
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return dal.WithoutValidation(tx).Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, "h-corrupt"), corruptInDb))
	}))
	_, err = loadEventHappeningForHierarchy(ctx, db, spaceID, "h-corrupt", nil)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "is corrupt")
}

func TestDeriveEventHierarchy_EdgeCases(t *testing.T) {
	// 1. item == nil
	dboNilItem := newTestEventDbo("Nil Item")
	dboNilItem.Related = dbo4linkage.RelatedModules{
		string(moduleID): dbo4linkage.RelatedCollections{
			happeningsCollection: dbo4linkage.RelatedItems{
				"h2": nil,
			},
		},
	}
	_, err := deriveEventHierarchy("h1", dboNilItem)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "nil Linkage item")

	// 2. Item has no parent/child roles (e.g. contactus/contacts role) -> skipped via continue
	dboNonHierarchyRel := newTestEventDbo("Non-Hierarchy")
	dboNonHierarchyRel.Related = dbo4linkage.RelatedModules{
		"contactus": dbo4linkage.RelatedCollections{
			"contacts": dbo4linkage.RelatedItems{
				"c1": &dbo4linkage.RelatedItem{
					RolesOfItem: dbo4linkage.RelationshipRoles{"participant": &dbo4linkage.RelationshipRole{}},
				},
			},
		},
	}
	h, err := deriveEventHierarchy("h1", dboNonHierarchyRel)
	assert.NoError(t, err)
	assert.Empty(t, h.ParentHappeningID)
	assert.Empty(t, h.ChildHappeningIDs)

	// 3. Structural Linkage with wrong collection or self ID
	dboWrongColl := newTestEventDbo("Wrong Collection")
	dboWrongColl.Related = dbo4linkage.RelatedModules{
		string(moduleID): dbo4linkage.RelatedCollections{
			"wrong-coll": dbo4linkage.RelatedItems{
				"h2": newRelatedChild(),
			},
		},
	}
	_, err = deriveEventHierarchy("h1", dboWrongColl)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "invalid structural Linkage endpoint")

	// 4. Incomplete structural roles (e.g. hasParentOf but not hasChildTo)
	dboIncompleteRoles := newTestEventDbo("Incomplete Roles")
	dboIncompleteRoles.Related = dbo4linkage.RelatedModules{
		string(moduleID): dbo4linkage.RelatedCollections{
			happeningsCollection: dbo4linkage.RelatedItems{
				"h2": &dbo4linkage.RelatedItem{
					RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleParent: &dbo4linkage.RelationshipRole{}},
					RolesToItem: dbo4linkage.RelationshipRoles{}, // missing Child
				},
			},
		},
	}
	_, err = deriveEventHierarchy("h1", dboIncompleteRoles)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "incomplete structural roles")

	// 5. Multiple parents
	dboMultiParents := newTestEventDbo("Multiple Parents")
	dboMultiParents.Related = dbo4linkage.RelatedModules{
		string(moduleID): dbo4linkage.RelatedCollections{
			happeningsCollection: dbo4linkage.RelatedItems{
				"p1": newRelatedParent(),
				"p2": newRelatedParent(),
			},
		},
	}
	_, err = deriveEventHierarchy("h1", dboMultiParents)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)
	assert.Contains(t, err.Error(), "has multiple structural parents")
}

func TestListActiveEventHappeningDbos_Error(t *testing.T) {
	ctx := context.Background()
	failReader := failingQueryDB{err: errors.New("simulated query failure")}
	_, err := listActiveEventHappeningDbos(ctx, failReader, "space1")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "query active")
}

func TestSortEventHappenings(t *testing.T) {
	t1 := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

	events := []calendariusmodels.EventHappening{
		// Unscheduled with later CreatedAt
		{ID: "unsched-2", CreatedAt: t2},
		// Scheduled earlier
		{ID: "sched-1", Date: "2026-09-01", Time: "10:00", TimeZone: "UTC", UTCOffset: "+00:00"},
		// Scheduled later
		{ID: "sched-2", Date: "2026-09-01", Time: "12:00", TimeZone: "UTC", UTCOffset: "+00:00"},
		// Scheduled same start time, different ID
		{ID: "sched-1-b", Date: "2026-09-01", Time: "10:00", TimeZone: "UTC", UTCOffset: "+00:00"},
		// Unscheduled with earlier CreatedAt
		{ID: "unsched-1", CreatedAt: t1},
		// Unscheduled same CreatedAt, different ID
		{ID: "unsched-1-b", CreatedAt: t1},
	}

	sortEventHappenings(events)

	// Scheduled events must come first, sorted by start time, then ID
	assert.Equal(t, "sched-1", events[0].ID)
	assert.Equal(t, "sched-1-b", events[1].ID)
	assert.Equal(t, "sched-2", events[2].ID)
	// Unscheduled events sorted by CreatedAt, then ID
	assert.Equal(t, "unsched-1", events[3].ID)
	assert.Equal(t, "unsched-1-b", events[4].ID)
	assert.Equal(t, "unsched-2", events[5].ID)
}

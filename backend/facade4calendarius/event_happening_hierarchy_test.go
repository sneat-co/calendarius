package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dto4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/strongo/strongoapp/with"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type hierarchyMockTx struct {
	dal.ReadwriteTransaction
	getFunc func(ctx context.Context, record dalrecord.Record) error
}

func (m *hierarchyMockTx) Get(ctx context.Context, record dalrecord.Record) error {
	if m.getFunc != nil {
		return m.getFunc(ctx, record)
	}
	return dalrecord.ErrRecordNotFound
}

func TestEventHierarchyAdapter_LoadHierarchyEndpoint(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("space1")
	parentID := "parent1"
	validRef := dbo4linkage.ItemRef{
		ExtID:      const4calendarius.ExtensionID,
		Collection: const4calendarius.HappeningsCollection,
		ItemID:     parentID,
	}

	// 1. Space mismatch
	adapter := &eventHierarchyAdapter{
		spaceID:      spaceID,
		actorID:      "user1",
		directParent: parentID,
		dbos:         make(eventHappeningOverride),
		updated:      make(map[string]struct{}),
	}
	_, err := adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, "other-space", validRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyConflict)

	// 2. ExtID mismatch
	invalidExtRef := validRef
	invalidExtRef.ExtID = "other-ext"
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, invalidExtRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyConflict)

	// 3. Collection mismatch
	invalidCollRef := validRef
	invalidCollRef.Collection = "other-coll"
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, invalidCollRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyConflict)

	// 4. dbo == nil, load fails (error propagation)
	txErr := &hierarchyMockTx{
		getFunc: func(ctx context.Context, record dalrecord.Record) error {
			return errors.New("db error")
		},
	}
	_, err = adapter.LoadHierarchyEndpoint(ctx, txErr, spaceID, validRef)
	assert.Error(t, err)

	// 5. dbo == nil, loaded successfully from DB
	txSuccess := &hierarchyMockTx{
		getFunc: func(ctx context.Context, record dalrecord.Record) error {
			dbo := record.Data().(*dbo4calendarius.HappeningDbo)
			dbo.Kind = dbo4calendarius.HappeningKindEvent
			dbo.Type = dbo4calendarius.HappeningTypeSingle
			dbo.Status = dbo4calendarius.HappeningStatusActive
			dbo.Version = 1
			return nil
		},
	}
	ep, err := adapter.LoadHierarchyEndpoint(ctx, txSuccess, spaceID, validRef)
	require.NoError(t, err)
	assert.Equal(t, 1, ep.Version)
	assert.NotNil(t, adapter.dbos[parentID])

	// 6. dbo.Kind != HappeningKindEvent
	adapter.dbos[parentID] = &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindBooking,
			Type:   dbo4calendarius.HappeningTypeSingle,
			Status: dbo4calendarius.HappeningStatusActive,
		},
		Version: 1,
	}
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, validRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)

	// 7. dbo.Type != Single && dbo.Type != Recurring
	adapter.dbos[parentID] = &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindEvent,
			Type:   "other",
			Status: dbo4calendarius.HappeningStatusActive,
		},
		Version: 1,
	}
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, validRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningNotFound)

	// 8. ref.ItemID == directParent && Status != Active
	adapter.dbos[parentID] = &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindEvent,
			Type:   dbo4calendarius.HappeningTypeSingle,
			Status: dbo4calendarius.HappeningStatusCanceled,
		},
		Version: 1,
	}
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, validRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningClosed)

	// Status != Active but not directParent: allowed
	childRef := validRef
	childRef.ItemID = "child1"
	adapter.dbos["child1"] = &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindEvent,
			Type:   dbo4calendarius.HappeningTypeSingle,
			Status: dbo4calendarius.HappeningStatusArchived,
		},
		Version: 1,
	}
	childEp, err := adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, childRef)
	require.NoError(t, err)
	assert.Equal(t, 1, childEp.Version)

	// 9. Version < 0
	adapter.dbos[parentID].Status = dbo4calendarius.HappeningStatusActive
	adapter.dbos[parentID].Version = -1
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, validRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)

	// 10. Version > EventHappeningMaxSafeInteger
	adapter.dbos[parentID].Version = calendariusmodels.EventHappeningMaxSafeInteger + 1
	_, err = adapter.LoadHierarchyEndpoint(ctx, &hierarchyMockTx{}, spaceID, validRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)
}

func TestEventHierarchyAdapter_AuthorizeHierarchyAttachment(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("space1")
	adapter := &eventHierarchyAdapter{
		spaceID: spaceID,
		actorID: "user1",
	}

	// 1. Empty ActorID
	err := adapter.AuthorizeHierarchyAttachment(ctx, &hierarchyMockTx{}, contract4linkage.HierarchyAttachmentAuthorizationRequest{
		ActorID: "",
		Command: dto4linkage.HierarchyAttachmentCommand{SpaceID: spaceID},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningUnauthorized)

	// 2. Mismatched ActorID
	err = adapter.AuthorizeHierarchyAttachment(ctx, &hierarchyMockTx{}, contract4linkage.HierarchyAttachmentAuthorizationRequest{
		ActorID: "other-user",
		Command: dto4linkage.HierarchyAttachmentCommand{SpaceID: spaceID},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningUnauthorized)

	// 3. Mismatched SpaceID
	err = adapter.AuthorizeHierarchyAttachment(ctx, &hierarchyMockTx{}, contract4linkage.HierarchyAttachmentAuthorizationRequest{
		ActorID: "user1",
		Command: dto4linkage.HierarchyAttachmentCommand{SpaceID: "other-space"},
	})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningUnauthorized)

	// 4. Success
	err = adapter.AuthorizeHierarchyAttachment(ctx, &hierarchyMockTx{}, contract4linkage.HierarchyAttachmentAuthorizationRequest{
		ActorID: "user1",
		Command: dto4linkage.HierarchyAttachmentCommand{SpaceID: spaceID},
	})
	require.NoError(t, err)
}

func TestEventHierarchyAdapter_UpdateHierarchyEndpoint(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("space1")
	endpoint := contract4linkage.HierarchyEndpoint{
		SpaceID: spaceID,
		Ref: dbo4linkage.ItemRef{
			ExtID:      const4calendarius.ExtensionID,
			Collection: const4calendarius.HappeningsCollection,
			ItemID:     "parent1",
		},
		Version: 1,
	}

	adapter := &eventHierarchyAdapter{
		spaceID: spaceID,
		actorID: "user1",
		dbos:    make(eventHappeningOverride),
		updated: make(map[string]struct{}),
	}

	// 1. dbo == nil
	err := adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 1, dbo4linkage.WithRelatedAndIDs{})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)

	// 2. expectedVersion != dbo.Version
	dbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Kind:   dbo4calendarius.HappeningKindEvent,
			Type:   dbo4calendarius.HappeningTypeSingle,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Event 1",
		},
		WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{"user1"}},
		CreatedFields: with.CreatedFields{
			CreatedByField: with.CreatedByField{CreatedBy: "user1"},
			CreatedAtField: with.CreatedAtField{CreatedAt: time.Now().UTC()},
		},
		Version: 1,
	}
	adapter.dbos["parent1"] = dbo
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 2, dbo4linkage.WithRelatedAndIDs{})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)

	// 3. endpoint.Version != expectedVersion
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 0, dbo4linkage.WithRelatedAndIDs{})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)

	// 4. dbo.Version >= EventHappeningMaxSafeInteger
	dbo.Version = calendariusmodels.EventHappeningMaxSafeInteger
	epMax := endpoint
	epMax.Version = int(calendariusmodels.EventHappeningMaxSafeInteger)
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, epMax, int(calendariusmodels.EventHappeningMaxSafeInteger), dbo4linkage.WithRelatedAndIDs{})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)

	// 5. dbo.Validate() error
	dbo.Version = 1
	dbo.Status = "invalid-status"
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 1, dbo4linkage.WithRelatedAndIDs{})
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)

	// 6. deriveEventHierarchy error (incomplete structural roles)
	dbo.Status = dbo4calendarius.HappeningStatusActive
	dbo.Version = 1
	invalidLinks := dbo4linkage.WithRelatedAndIDs{
		WithRelated: dbo4linkage.WithRelated{
			Related: dbo4linkage.RelatedModules{
				string(const4calendarius.ExtensionID): dbo4linkage.RelatedCollections{
					const4calendarius.HappeningsCollection: dbo4linkage.RelatedItems{
						"child1": &dbo4linkage.RelatedItem{
							RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
						},
					},
				},
			},
		},
		WithRelatedIDs: dbo4linkage.WithRelatedIDs{
			RelatedIDs: []string{dbo4linkage.AnyRelatedID},
		},
	}
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 1, invalidLinks)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)

	// 7. hierarchy.Validate error (child ID contains @ which is invalid)
	invalidChildIDLinks := dbo4linkage.WithRelatedAndIDs{
		WithRelated: dbo4linkage.WithRelated{
			Related: dbo4linkage.RelatedModules{
				string(const4calendarius.ExtensionID): dbo4linkage.RelatedCollections{
					const4calendarius.HappeningsCollection: dbo4linkage.RelatedItems{
						"child@invalid": &dbo4linkage.RelatedItem{
							RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
							RolesToItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleParent: &dbo4linkage.RelationshipRole{}},
						},
					},
				},
			},
		},
		WithRelatedIDs: dbo4linkage.WithRelatedIDs{
			RelatedIDs: []string{dbo4linkage.AnyRelatedID},
		},
	}
	dbo.Version = 1
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 1, invalidChildIDLinks)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyConflict)

	// 8. Success
	validChildLinks := dbo4linkage.WithRelatedAndIDs{
		WithRelated: dbo4linkage.WithRelated{
			Related: dbo4linkage.RelatedModules{
				string(const4calendarius.ExtensionID): dbo4linkage.RelatedCollections{
					const4calendarius.HappeningsCollection: dbo4linkage.RelatedItems{
						"child1": &dbo4linkage.RelatedItem{
							RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
							RolesToItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleParent: &dbo4linkage.RelationshipRole{}},
						},
					},
				},
			},
		},
		WithRelatedIDs: dbo4linkage.WithRelatedIDs{
			RelatedIDs: []string{dbo4linkage.AnyRelatedID},
		},
	}
	dbo.Version = 1
	err = adapter.UpdateHierarchyEndpoint(ctx, &hierarchyMockTx{}, endpoint, 1, validChildLinks)
	require.NoError(t, err)
	assert.Equal(t, int64(2), dbo.Version)
	_, updated := adapter.updated["parent1"]
	assert.True(t, updated)
}

func TestEventHierarchyAdapter_LoadAttachmentReplay(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("space1")
	adapter := &eventHierarchyAdapter{spaceID: spaceID}

	// 1. Not found -> returns (nil, nil)
	notFoundTx := &hierarchyMockTx{
		getFunc: func(ctx context.Context, record dalrecord.Record) error {
			return dalrecord.ErrRecordNotFound
		},
	}
	res, err := adapter.LoadAttachmentReplay(ctx, notFoundTx, spaceID, "req1")
	require.NoError(t, err)
	assert.Nil(t, res)

	// 2. DB error -> returns (nil, err)
	dbErrTx := &hierarchyMockTx{
		getFunc: func(ctx context.Context, record dalrecord.Record) error {
			return errors.New("db error")
		},
	}
	_, err = adapter.LoadAttachmentReplay(ctx, dbErrTx, spaceID, "req1")
	assert.Error(t, err)

	// 3. Invalid stored receipt -> returns ErrEventHappeningHierarchyCorrupt
	invalidReceiptTx := &hierarchyMockTx{
		getFunc: func(ctx context.Context, record dalrecord.Record) error {
			// Leave fields empty so Validate() fails
			return nil
		},
	}
	_, err = adapter.LoadAttachmentReplay(ctx, invalidReceiptTx, spaceID, "req1")
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningHierarchyCorrupt)

	// 4. Valid stored receipt -> returns (&result, nil)
	validReceiptTx := &hierarchyMockTx{
		getFunc: func(ctx context.Context, record dalrecord.Record) error {
			dbo := record.Data().(*dbo4calendarius.HierarchyAttachmentReceiptDbo)
			dbo.SpaceID = spaceID
			dbo.RequestID = "req1"
			dbo.Parent = dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, "parent1")
			dbo.Child = dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, "child1")
			dbo.Fingerprint = strings.Repeat("a", 64)
			dbo.AuditID = strings.Repeat("b", 64)
			return nil
		},
	}
	res, err = adapter.LoadAttachmentReplay(ctx, validReceiptTx, spaceID, "req1")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, "req1", res.RequestID)
	assert.Equal(t, "parent1", res.Parent.ItemID)
	assert.Equal(t, "child1", res.Child.ItemID)
}

func TestEventHierarchyAdapter_StoreAttachmentReplay(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("space1")
	adapter := &eventHierarchyAdapter{spaceID: spaceID}

	validResult := contract4linkage.HierarchyAttachmentResult{
		SpaceID:     spaceID,
		RequestID:   "req1",
		Parent:      dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, "parent1"),
		Child:       dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, "child1"),
		Fingerprint: strings.Repeat("a", 64),
		AuditID:     strings.Repeat("b", 64),
	}

	// 1. Success
	err := adapter.StoreAttachmentReplay(ctx, &hierarchyMockTx{}, validResult)
	require.NoError(t, err)
	require.NotNil(t, adapter.replay)
	assert.Equal(t, "req1", adapter.replay.RequestID)

	// 2. Validation error (empty RequestID)
	invalidResult := validResult
	invalidResult.RequestID = ""
	err = adapter.StoreAttachmentReplay(ctx, &hierarchyMockTx{}, invalidResult)
	assert.Error(t, err)
}

func TestEventHierarchyAdapter_AuditHierarchyAttachment(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("space1")
	auth := contract4linkage.HierarchyAttachmentAuthorizationRequest{
		ActorID: "user1",
		Command: dto4linkage.HierarchyAttachmentCommand{SpaceID: spaceID},
	}
	validResult := contract4linkage.HierarchyAttachmentResult{
		Child: dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, "child1"),
	}

	validAudit := &dbo4calendarius.EventHappeningAuditDbo{
		PrincipalID:       "user1",
		SpaceID:           "space1",
		RequestID:         "req1",
		Operation:         calendariusmodels.EventHappeningOperationCreate,
		TargetHappeningID: "child1",
		At:                time.Now().UTC(),
	}

	// 1. ActorID mismatch
	adapter := &eventHierarchyAdapter{
		spaceID: spaceID,
		actorID: "user1",
		auditID: "audit1",
		audit:   validAudit,
	}
	mismatchedAuth := auth
	mismatchedAuth.ActorID = "other-user"
	_, err := adapter.AuditHierarchyAttachment(ctx, &hierarchyMockTx{}, mismatchedAuth, validResult)
	assert.Error(t, err)

	// 2. Child.ItemID == ""
	emptyChildResult := validResult
	emptyChildResult.Child.ItemID = ""
	_, err = adapter.AuditHierarchyAttachment(ctx, &hierarchyMockTx{}, auth, emptyChildResult)
	assert.Error(t, err)

	// 3. v.audit == nil
	adapterNoAudit := &eventHierarchyAdapter{
		spaceID: spaceID,
		actorID: "user1",
		auditID: "audit1",
		audit:   nil,
	}
	_, err = adapterNoAudit.AuditHierarchyAttachment(ctx, &hierarchyMockTx{}, auth, validResult)
	assert.Error(t, err)

	// 4. v.audit.Validate() error
	badAudit := *validAudit
	badAudit.PrincipalID = ""
	adapterBadAudit := &eventHierarchyAdapter{
		spaceID: spaceID,
		actorID: "user1",
		auditID: "audit1",
		audit:   &badAudit,
	}
	_, err = adapterBadAudit.AuditHierarchyAttachment(ctx, &hierarchyMockTx{}, auth, validResult)
	assert.Error(t, err)

	// 5. Success
	auditID, err := adapter.AuditHierarchyAttachment(ctx, &hierarchyMockTx{}, auth, validResult)
	require.NoError(t, err)
	assert.Equal(t, "audit1", auditID)
}

func TestEventHierarchyCommand(t *testing.T) {
	spaceID := coretypes.SpaceID("space1")

	// 1. Version < 0
	_, err := eventHierarchyCommand(spaceID, "parent1", "child1", "req1", -1)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)

	// 2. Version > EventHappeningMaxSafeInteger
	_, err = eventHierarchyCommand(spaceID, "parent1", "child1", "req1", calendariusmodels.EventHappeningMaxSafeInteger+1)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningVersionConflict)

	// 3. Valid
	cmd, err := eventHierarchyCommand(spaceID, "parent1", "child1", "req1", 5)
	require.NoError(t, err)
	assert.Equal(t, spaceID, cmd.SpaceID)
	assert.Equal(t, "parent1", cmd.Parent.ItemID)
	assert.Equal(t, "child1", cmd.Child.ItemID)
	assert.Equal(t, 5, cmd.ExpectedParentVersion)
	assert.Equal(t, 0, cmd.ExpectedChildVersion)
	assert.Equal(t, "req1", cmd.RequestID)
}

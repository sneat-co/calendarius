package facade4calendarius

import (
	"context"
	"errors"
	"fmt"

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
)

// eventHierarchyAdapter makes the generic sneat-core-modules hierarchy facade
// transactional over canonical Happening rows. Endpoint, audit and replay
// writes are staged until the generic facade has completed every read and
// validation step, preserving Firestore's no-read-after-write rule.
type eventHierarchyAdapter struct {
	spaceID      coretypes.SpaceID
	actorID      string
	directParent string
	dbos         eventHappeningOverride
	updated      map[string]struct{}
	auditID      string
	audit        *dbo4calendarius.EventHappeningAuditDbo
	replay       *dbo4calendarius.HierarchyAttachmentReceiptDbo
}

func (v *eventHierarchyAdapter) LoadHierarchyEndpoint(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	spaceID coretypes.SpaceID,
	ref dbo4linkage.ItemRef,
) (contract4linkage.HierarchyEndpoint, error) {
	if spaceID != v.spaceID || ref.ExtID != const4calendarius.ExtensionID ||
		ref.Collection != const4calendarius.HappeningsCollection {
		return contract4linkage.HierarchyEndpoint{}, contract4calendarius.ErrEventHappeningHierarchyConflict
	}
	dbo := v.dbos[ref.ItemID]
	if dbo == nil {
		var err error
		dbo, err = loadEventHappeningDbo(ctx, tx, spaceID, ref.ItemID)
		if err != nil {
			return contract4linkage.HierarchyEndpoint{}, err
		}
		v.dbos[ref.ItemID] = dbo
	}
	if dbo.Kind != dbo4calendarius.HappeningKindEvent ||
		(dbo.Type != dbo4calendarius.HappeningTypeSingle && dbo.Type != dbo4calendarius.HappeningTypeRecurring) {
		return contract4linkage.HierarchyEndpoint{}, contract4calendarius.ErrEventHappeningNotFound
	}
	if ref.ItemID == v.directParent && dbo.Status != dbo4calendarius.HappeningStatusActive {
		return contract4linkage.HierarchyEndpoint{}, contract4calendarius.ErrEventHappeningClosed
	}
	if dbo.Version < 0 || dbo.Version > calendariusmodels.EventHappeningMaxSafeInteger {
		return contract4linkage.HierarchyEndpoint{}, contract4calendarius.ErrEventHappeningCorrupt
	}
	return contract4linkage.HierarchyEndpoint{
		SpaceID: spaceID,
		Ref:     ref,
		Version: int(dbo.Version),
		Linkage: dbo.WithRelatedAndIDs,
	}, nil
}

func (v *eventHierarchyAdapter) AuthorizeHierarchyAttachment(
	_ context.Context,
	_ dal.ReadwriteTransaction,
	auth contract4linkage.HierarchyAttachmentAuthorizationRequest,
) error {
	if auth.ActorID == "" || auth.ActorID != v.actorID || auth.Command.SpaceID != v.spaceID {
		return contract4calendarius.ErrEventHappeningUnauthorized
	}
	return nil
}

func (v *eventHierarchyAdapter) UpdateHierarchyEndpoint(
	_ context.Context,
	_ dal.ReadwriteTransaction,
	endpoint contract4linkage.HierarchyEndpoint,
	expectedVersion int,
	links dbo4linkage.WithRelatedAndIDs,
) error {
	dbo := v.dbos[endpoint.Ref.ItemID]
	if dbo == nil || int64(expectedVersion) != dbo.Version || endpoint.Version != expectedVersion {
		return contract4calendarius.ErrEventHappeningVersionConflict
	}
	if dbo.Version >= calendariusmodels.EventHappeningMaxSafeInteger {
		return contract4calendarius.ErrEventHappeningVersionConflict
	}
	dbo.WithRelatedAndIDs = links
	dbo.Version++
	if err := dbo.Validate(); err != nil {
		return fmt.Errorf("%w: hierarchy endpoint %q after Linkage update: %v", contract4calendarius.ErrEventHappeningCorrupt, endpoint.Ref.ItemID, err)
	}
	hierarchy, err := deriveEventHierarchy(endpoint.Ref.ItemID, dbo)
	if err != nil {
		return err
	}
	if err = hierarchy.Validate(endpoint.Ref.ItemID); err != nil {
		return fmt.Errorf("%w: hierarchy endpoint %q after Linkage update: %v", contract4calendarius.ErrEventHappeningHierarchyConflict, endpoint.Ref.ItemID, err)
	}
	v.updated[endpoint.Ref.ItemID] = struct{}{}
	return nil
}

func (v *eventHierarchyAdapter) LoadAttachmentReplay(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	spaceID coretypes.SpaceID,
	requestID string,
) (*contract4linkage.HierarchyAttachmentResult, error) {
	dbo := new(dbo4calendarius.HierarchyAttachmentReceiptDbo)
	record := dalrecord.NewRecordWithData(dbo4calendarius.NewHierarchyAttachmentReceiptKey(spaceID, requestID), dbo)
	if err := tx.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if err := dbo.Validate(); err != nil {
		return nil, fmt.Errorf("%w: invalid hierarchy replay: %v", contract4calendarius.ErrEventHappeningHierarchyCorrupt, err)
	}
	result := dbo.Result()
	return &result, nil
}

func (v *eventHierarchyAdapter) StoreAttachmentReplay(
	_ context.Context,
	_ dal.ReadwriteTransaction,
	result contract4linkage.HierarchyAttachmentResult,
) error {
	v.replay = dbo4calendarius.NewHierarchyAttachmentReceiptDbo(result)
	return v.replay.Validate()
}

func (v *eventHierarchyAdapter) AuditHierarchyAttachment(
	_ context.Context,
	_ dal.ReadwriteTransaction,
	auth contract4linkage.HierarchyAttachmentAuthorizationRequest,
	result contract4linkage.HierarchyAttachmentResult,
) (string, error) {
	if auth.ActorID != v.actorID || result.Child.ItemID == "" || v.audit == nil {
		return "", errors.New("invalid Event hierarchy audit staging")
	}
	if err := v.audit.Validate(); err != nil {
		return "", err
	}
	return v.auditID, nil
}

func eventHierarchyCommand(
	spaceID coretypes.SpaceID,
	parentID, childID, requestID string,
	expectedParentVersion int64,
) (dto4linkage.HierarchyAttachmentCommand, error) {
	if expectedParentVersion < 0 || expectedParentVersion > calendariusmodels.EventHappeningMaxSafeInteger {
		return dto4linkage.HierarchyAttachmentCommand{}, contract4calendarius.ErrEventHappeningVersionConflict
	}
	return dto4linkage.HierarchyAttachmentCommand{
		SpaceID: spaceID,
		Parent: dbo4linkage.NewItemRefSameSpace(
			const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, parentID,
		),
		Child: dbo4linkage.NewItemRefSameSpace(
			const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, childID,
		),
		ExpectedParentVersion: int(expectedParentVersion),
		ExpectedChildVersion:  0,
		RequestID:             requestID,
	}, nil
}

var _ contract4linkage.HierarchyEndpointAdapter = (*eventHierarchyAdapter)(nil)

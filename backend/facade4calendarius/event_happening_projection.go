package facade4calendarius

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

type eventHappeningOverride map[string]*dbo4calendarius.HappeningDbo

func loadEventHappeningDbo(
	ctx context.Context,
	getter dal.ReadSession,
	spaceID coretypes.SpaceID,
	happeningID string,
) (*dbo4calendarius.HappeningDbo, error) {
	dbo := new(dbo4calendarius.HappeningDbo)
	record := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, happeningID), dbo)
	if err := getter.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, contract4calendarius.ErrEventHappeningNotFound
		}
		return nil, fmt.Errorf("load Event Happening %q: %w", happeningID, err)
	}
	return dbo, nil
}

func eventHappeningProjection(
	ctx context.Context,
	getter dal.ReadSession,
	spaceID coretypes.SpaceID,
	happeningID string,
	dbo *dbo4calendarius.HappeningDbo,
	overrides eventHappeningOverride,
) (calendariusmodels.EventHappening, error) {
	if dbo == nil || dbo.Kind != dbo4calendarius.HappeningKindEvent ||
		(dbo.Type != dbo4calendarius.HappeningTypeSingle && dbo.Type != dbo4calendarius.HappeningTypeRecurring) {
		return calendariusmodels.EventHappening{}, contract4calendarius.ErrEventHappeningNotFound
	}
	if err := dbo.Validate(); err != nil {
		return calendariusmodels.EventHappening{}, fmt.Errorf("%w: Happening %q: %v", contract4calendarius.ErrEventHappeningCorrupt, happeningID, err)
	}
	spec, recurrence, _ := dbo.EventHappeningSpecAndRecurrence()
	hierarchy, err := validateAndProjectEventHierarchy(ctx, getter, spaceID, happeningID, dbo, overrides)
	if err != nil {
		return calendariusmodels.EventHappening{}, err
	}
	event := calendariusmodels.EventHappening{
		WithHappeningPrices: eventPricesProjection(dbo.Prices),
		Hierarchy:           hierarchy,
		ID:                  happeningID,
		Type:                calendariusmodels.EventHappeningType(dbo.Type),
		Recurrence:          recurrence,
		Kind:                calendariusmodels.EventHappeningKind(dbo.Kind),
		Version:             dbo.Version,
		Title:               spec.Title,
		Date:                spec.Date,
		Time:                spec.Time,
		TimeZone:            spec.TimeZone,
		UTCOffset:           spec.UTCOffset,
		EndDate:             spec.EndDate,
		EndTime:             spec.EndTime,
		EndUTCOffset:        spec.EndUTCOffset,
		Location:            spec.Location,
		Description:         spec.Description,
		DurationMinutes:     spec.DurationMinutes,
		Status:              calendariusmodels.EventHappeningStatus(dbo.Status),
		CreatedBy:           dbo.CreatedBy,
		CreatedAt:           dbo.CreatedAt,
		ParticipantIDs:      append([]string(nil), dbo.ParticipantIDs...), // nil when there are none
	}
	if err = event.Validate(); err != nil {
		return calendariusmodels.EventHappening{}, fmt.Errorf("%w: Happening %q projection: %v", contract4calendarius.ErrEventHappeningCorrupt, happeningID, err)
	}
	return event, nil
}

// eventPricesProjection copies prices; no prices is always nil, as in a stored
// record, so a replayed mutation equals the first one.
func eventPricesProjection(prices []*dbo4calendarius.HappeningPrice) calendariusmodels.WithHappeningPrices {
	if len(prices) == 0 {
		return calendariusmodels.WithHappeningPrices{}
	}
	result := calendariusmodels.WithHappeningPrices{Prices: make([]*calendariusmodels.HappeningPrice, len(prices))}
	for i, price := range prices {
		if price == nil {
			continue
		}
		result.Prices[i] = &calendariusmodels.HappeningPrice{
			ID: price.ID,
			Term: calendariusmodels.Term{
				Unit: calendariusmodels.TermUnit(price.Term.Unit), Length: price.Term.Length,
			},
			Amount: price.Amount, ExpenseQuantity: price.ExpenseQuantity,
		}
	}
	return result
}

func eventPricesDbo(prices []*calendariusmodels.HappeningPrice) dbo4calendarius.WithHappeningPrices {
	result := dbo4calendarius.WithHappeningPrices{Prices: make([]*dbo4calendarius.HappeningPrice, len(prices))}
	for i, price := range prices {
		if price == nil {
			continue
		}
		result.Prices[i] = &dbo4calendarius.HappeningPrice{
			ID: price.ID,
			Term: dbo4calendarius.Term{
				Unit: dbo4calendarius.TermUnit(price.Term.Unit), Length: price.Term.Length,
			},
			Amount: price.Amount, ExpenseQuantity: price.ExpenseQuantity,
		}
	}
	return result
}

func validateAndProjectEventHierarchy(
	ctx context.Context,
	getter dal.ReadSession,
	spaceID coretypes.SpaceID,
	happeningID string,
	dbo *dbo4calendarius.HappeningDbo,
	overrides eventHappeningOverride,
) (calendariusmodels.EventHappeningHierarchy, error) {
	hierarchy, err := deriveEventHierarchy(happeningID, dbo)
	if err != nil {
		return hierarchy, err
	}
	if err = hierarchy.Validate(happeningID); err != nil {
		return hierarchy, fmt.Errorf("%w: Happening %q: %v", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID, err)
	}
	if hierarchy.ParentHappeningID != "" {
		parent, err := loadEventHappeningForHierarchy(ctx, getter, spaceID, hierarchy.ParentHappeningID, overrides)
		if err != nil {
			return hierarchy, err
		}
		parentHierarchy, err := deriveEventHierarchy(hierarchy.ParentHappeningID, parent)
		if err != nil || !slices.Contains(parentHierarchy.ChildHappeningIDs, happeningID) {
			return hierarchy, fmt.Errorf("%w: parent %q is not reciprocal for child %q", contract4calendarius.ErrEventHappeningHierarchyCorrupt, hierarchy.ParentHappeningID, happeningID)
		}
	}
	for _, childID := range hierarchy.ChildHappeningIDs {
		child, err := loadEventHappeningForHierarchy(ctx, getter, spaceID, childID, overrides)
		if err != nil {
			return hierarchy, err
		}
		childHierarchy, err := deriveEventHierarchy(childID, child)
		if err != nil || childHierarchy.ParentHappeningID != happeningID {
			return hierarchy, fmt.Errorf("%w: child %q is not reciprocal for parent %q", contract4calendarius.ErrEventHappeningHierarchyCorrupt, childID, happeningID)
		}
	}
	seen := map[string]struct{}{happeningID: {}}
	for currentID, current := happeningID, dbo; ; {
		currentHierarchy, err := deriveEventHierarchy(currentID, current)
		if err != nil {
			return hierarchy, err
		}
		if currentHierarchy.ParentHappeningID == "" {
			break
		}
		parentID := currentHierarchy.ParentHappeningID
		if _, exists := seen[parentID]; exists {
			return hierarchy, fmt.Errorf("%w: parent chain for %q is cyclic at %q", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID, parentID)
		}
		seen[parentID] = struct{}{}
		currentID = parentID
		if current, err = loadEventHappeningForHierarchy(ctx, getter, spaceID, parentID, overrides); err != nil {
			return hierarchy, err
		}
	}
	return hierarchy, nil
}

func loadEventHappeningForHierarchy(
	ctx context.Context,
	getter dal.ReadSession,
	spaceID coretypes.SpaceID,
	happeningID string,
	overrides eventHappeningOverride,
) (*dbo4calendarius.HappeningDbo, error) {
	if dbo := overrides[happeningID]; dbo != nil {
		if dbo.Kind != dbo4calendarius.HappeningKindEvent ||
			(dbo.Type != dbo4calendarius.HappeningTypeSingle && dbo.Type != dbo4calendarius.HappeningTypeRecurring) {
			return nil, fmt.Errorf("%w: hierarchy endpoint %q is not a canonical Event Happening", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID)
		}
		if err := dbo.Validate(); err != nil {
			return nil, fmt.Errorf("%w: hierarchy endpoint %q is corrupt: %v", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID, err)
		}
		return dbo, nil
	}
	dbo, err := loadEventHappeningDbo(ctx, getter, spaceID, happeningID)
	if err != nil {
		return nil, fmt.Errorf("%w: hierarchy endpoint %q cannot be loaded: %v", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID, err)
	}
	if dbo.Kind != dbo4calendarius.HappeningKindEvent ||
		(dbo.Type != dbo4calendarius.HappeningTypeSingle && dbo.Type != dbo4calendarius.HappeningTypeRecurring) {
		return nil, fmt.Errorf("%w: hierarchy endpoint %q is not a canonical Event Happening", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID)
	}
	if err = dbo.Validate(); err != nil {
		return nil, fmt.Errorf("%w: hierarchy endpoint %q is corrupt: %v", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID, err)
	}
	return dbo, nil
}

func deriveEventHierarchy(
	happeningID string,
	dbo *dbo4calendarius.HappeningDbo,
) (calendariusmodels.EventHappeningHierarchy, error) {
	var hierarchy calendariusmodels.EventHappeningHierarchy
	for relatedModuleID, collections := range dbo.Related {
		for collectionID, items := range collections {
			for itemID, item := range items {
				if item == nil {
					return hierarchy, fmt.Errorf("%w: nil Linkage item on %q", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID)
				}
				hasParentOf := item.RolesOfItem[dbo4linkage.RelationshipRoleParent] != nil
				hasChildOf := item.RolesOfItem[dbo4linkage.RelationshipRoleChild] != nil
				hasParentTo := item.RolesToItem[dbo4linkage.RelationshipRoleParent] != nil
				hasChildTo := item.RolesToItem[dbo4linkage.RelationshipRoleChild] != nil
				if !hasParentOf && !hasChildOf && !hasParentTo && !hasChildTo {
					continue
				}
				if relatedModuleID != string(moduleID) || collectionID != happeningsCollection || itemID == "" || itemID == happeningID {
					return hierarchy, fmt.Errorf("%w: invalid structural Linkage endpoint %s/%s/%s on %q", contract4calendarius.ErrEventHappeningHierarchyCorrupt, relatedModuleID, collectionID, itemID, happeningID)
				}
				isParent := hasParentOf && hasChildTo && !hasChildOf && !hasParentTo
				isChild := hasChildOf && hasParentTo && !hasParentOf && !hasChildTo
				switch {
				case isParent:
					if hierarchy.ParentHappeningID != "" {
						return hierarchy, fmt.Errorf("%w: Happening %q has multiple structural parents", contract4calendarius.ErrEventHappeningHierarchyCorrupt, happeningID)
					}
					hierarchy.ParentHappeningID = itemID
				case isChild:
					hierarchy.ChildHappeningIDs = append(hierarchy.ChildHappeningIDs, itemID)
				default:
					return hierarchy, fmt.Errorf("%w: incomplete structural roles for %q on %q", contract4calendarius.ErrEventHappeningHierarchyCorrupt, itemID, happeningID)
				}
			}
		}
	}
	sort.Strings(hierarchy.ChildHappeningIDs)
	return hierarchy, nil
}

func listActiveEventHappeningDbos(
	ctx context.Context,
	reader dal.ReadSession,
	spaceID coretypes.SpaceID,
) (map[string]*dbo4calendarius.HappeningDbo, error) {
	result := make(map[string]*dbo4calendarius.HappeningDbo)
	for _, happeningType := range []string{dbo4calendarius.HappeningTypeSingle, dbo4calendarius.HappeningTypeRecurring} {
		q := dal.NewQueryBuilder(dal.From(happeningsCollectionRef(spaceID))).
			WhereField("type", dal.Equal, happeningType).
			WhereField("kind", dal.Equal, dbo4calendarius.HappeningKindEvent).
			WhereField("status", dal.Equal, dbo4calendarius.HappeningStatusActive).
			Limit(calendariusmodels.EventHappeningListMax + 1).
			SelectIntoRecord(func() dalrecord.Record {
				return dalrecord.NewRecordWithIncompleteKey(happeningsCollection, reflect.String, new(dbo4calendarius.HappeningDbo))
			})
		records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, q, reader)
		if err != nil {
			return nil, fmt.Errorf("query active %s Event Happenings: %w", happeningType, err)
		}
		for _, record := range records {
			id, _ := record.Key().ID.(string)
			dbo, _ := record.Data().(*dbo4calendarius.HappeningDbo)
			if id != "" && dbo != nil {
				result[id] = dbo
			}
		}
		if len(result) > calendariusmodels.EventHappeningListMax {
			return nil, contract4calendarius.ErrEventHappeningListLimitExceeded
		}
	}
	return result, nil
}

// eventStartInstant is an event plan's start instant: its local date and
// time at its stored UTC offset. A validated plan's offset has been checked
// against its time zone (DST folds and gaps), so the offset alone names the
// instant. It fails when the plan has no complete start.
func eventStartInstant(spec calendariusmodels.EventHappeningSpec) (time.Time, error) {
	return time.Parse("2006-01-02T15:04Z07:00", spec.Date+"T"+spec.Time+spec.UTCOffset)
}

func sortEventHappenings(events []calendariusmodels.EventHappening) {
	sort.Slice(events, func(i, j int) bool {
		a, b := events[i], events[j]
		aScheduled, bScheduled := a.IsScheduled(), b.IsScheduled()
		if aScheduled != bScheduled {
			return aScheduled
		}
		if aScheduled {
			aStart, aErr := eventStartInstant(a.Spec())
			bStart, bErr := eventStartInstant(b.Spec())
			if aErr == nil && bErr == nil && !aStart.Equal(bStart) {
				return aStart.Before(bStart)
			}
		}
		if !aScheduled && !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
}

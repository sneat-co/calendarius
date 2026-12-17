package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendariustest"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

const (
	providerPrimaryUser      = "user1"
	providerSecondaryUser    = "user2"
	providerUnauthorizedUser = "outsider"
	providerPrimarySpace     = "space1"
	providerSecondarySpace   = "space2"
)

type productionEventProviderHarness struct {
	db     dal.DB
	facade *EventHappeningsFacade
	seedID atomic.Uint64
}

func newProductionEventProviderHarness(t *testing.T) *productionEventProviderHarness {
	t.Helper()
	db := sneatcoretesting.NewMemoryDB()
	h := &productionEventProviderHarness{db: db, facade: NewEventHappeningsFacade(db)}
	for _, spaceID := range []string{providerPrimarySpace, providerSecondarySpace} {
		h.seedSpace(t, spaceID)
	}
	return h
}

func (v *productionEventProviderHarness) seedSpace(t *testing.T, spaceID string) {
	t.Helper()
	now := time.Unix(1, 0).UTC()
	space := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID(spaceID))
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Provider conformance " + spaceID
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = "provider-seed"
	space.Data.UserIDs = []string{providerPrimaryUser, providerSecondaryUser}
	space.Data.IncreaseVersion(now, "provider-seed")
	if err := space.Data.Validate(); err != nil {
		t.Fatalf("invalid provider Space seed: %v", err)
	}
	if err := v.db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed provider Space: %v", err)
	}
}

func (v *productionEventProviderHarness) Facade() contract4calendarius.EventHappeningsFacade {
	return v.facade
}

func (*productionEventProviderHarness) PrimaryUserID() string { return providerPrimaryUser }
func (*productionEventProviderHarness) SecondaryAuthorizedUserID() string {
	return providerSecondaryUser
}
func (*productionEventProviderHarness) UnauthorizedUserID() string { return providerUnauthorizedUser }
func (*productionEventProviderHarness) PrimarySpaceID() string     { return providerPrimarySpace }
func (*productionEventProviderHarness) SecondarySpaceID() string   { return providerSecondarySpace }

// rawHappeningDbo deliberately has no Validate method. Provider conformance
// must be able to seed corrupt legacy rows and prove the production facade
// fails closed when reading them.
type rawHappeningDbo dbo4calendarius.HappeningDbo

func (v *productionEventProviderHarness) SeedHappening(
	t *testing.T,
	seed facade4calendariustest.StoredHappeningSeed,
) string {
	t.Helper()
	spaceID := seed.SpaceID
	if spaceID == "" {
		spaceID = providerPrimarySpace
	}
	id := seed.ID
	if id == "" {
		id = fmt.Sprintf("seed-%03d", v.seedID.Add(1))
	}
	dbo := new(dbo4calendarius.HappeningDbo)
	if err := dbo.ApplyEventHappeningPlan(
		calendariusmodels.EventHappeningType(seed.Type), seed.Recurrence, seed.Spec,
	); err != nil && seed.Type == string(calendariusmodels.EventHappeningTypeRecurring) {
		t.Fatalf("apply raw recurring seed: %v", err)
	}
	dbo.Type = seed.Type
	dbo.Kind = seed.Kind
	dbo.Status = seed.Status
	dbo.Version = seed.Version
	dbo.CreatedBy = seed.CreatedBy
	dbo.CreatedAt = seed.CreatedAt
	dbo.UserIDs = []string{providerPrimaryUser, providerSecondaryUser}
	dbo.WithHappeningPrices = eventPricesDbo(seed.Prices)
	dbo.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	now := time.Unix(2, 0).UTC()
	if seed.Status == dbo4calendarius.HappeningStatusCanceled {
		dbo.Cancellation = &dbo4calendarius.Cancellation{
			At: now,
			By: dbmodels.ByUser{UID: providerPrimaryUser},
		}
	}
	for _, parentID := range seed.LinkageParentHappeningIDs {
		_, err := dbo.ApplyDirectedRelationshipAndID(
			now, providerPrimaryUser, coretypes.SpaceID(spaceID),
			dbo4linkage.RelationshipItemRolesCommand{
				ItemRef: dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, parentID),
				Add: &dbo4linkage.RolesCommand{
					RolesOfItem: []string{dbo4linkage.RelationshipRoleParent},
					RolesToItem: []string{dbo4linkage.RelationshipRoleChild},
				},
			},
		)
		if err != nil {
			t.Fatalf("seed parent Linkage: %v", err)
		}
	}
	for _, childID := range seed.LinkageChildHappeningIDs {
		_, err := dbo.ApplyDirectedRelationshipAndID(
			now, providerPrimaryUser, coretypes.SpaceID(spaceID),
			dbo4linkage.RelationshipItemRolesCommand{
				ItemRef: dbo4linkage.NewItemRefSameSpace(const4calendarius.ExtensionID, const4calendarius.HappeningsCollection, childID),
				Add: &dbo4linkage.RolesCommand{
					RolesOfItem: []string{dbo4linkage.RelationshipRoleChild},
					RolesToItem: []string{dbo4linkage.RelationshipRoleParent},
				},
			},
		)
		if err != nil {
			t.Fatalf("seed child Linkage: %v", err)
		}
	}
	if seed.RelatedIDs != nil {
		dbo.RelatedIDs = append([]string(nil), seed.RelatedIDs...)
	} else {
		dbo4linkage.UpdateRelatedIDs(coretypes.SpaceID(spaceID), &dbo.WithRelated, &dbo.WithRelatedIDs)
	}
	record := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(coretypes.SpaceID(spaceID), id), (*rawHappeningDbo)(dbo),
	)
	if err := v.db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, record)
	}); err != nil {
		t.Fatalf("seed raw Happening %q: %v", id, err)
	}
	return id
}

func (v *productionEventProviderHarness) Observe(
	t *testing.T,
	spaceID string,
) facade4calendariustest.EventHappeningsProviderObservation {
	t.Helper()
	ctx := context.Background()
	space := coretypes.SpaceID(spaceID)
	happeningRecords := v.readCollection(t, ctx, happeningsCollectionRef(space), func() any {
		return new(dbo4calendarius.HappeningDbo)
	})
	observation := facade4calendariustest.EventHappeningsProviderObservation{
		Happenings: make([]facade4calendariustest.StoredHappeningObservation, 0, len(happeningRecords)),
	}
	for _, record := range happeningRecords {
		id, _ := record.Key().ID.(string)
		dbo, _ := record.Data().(*dbo4calendarius.HappeningDbo)
		spec, recurrence, _ := dbo.EventHappeningSpecAndRecurrence()
		row := facade4calendariustest.StoredHappeningObservation{
			SpaceID: spaceID, ID: id, Type: dbo.Type, Kind: dbo.Kind, Status: dbo.Status,
			Version: dbo.Version, Spec: spec, Prices: eventPricesProjection(dbo.Prices).Prices,
			RelatedIDs:     append([]string(nil), dbo.RelatedIDs...),
			ParticipantIDs: append([]string(nil), dbo.ParticipantIDs...),
		}
		if recurrence != nil {
			row.CanonicalRecurrence = &facade4calendariustest.StoredHappeningRecurrenceObservation{Repeats: recurrence.Repeats}
		}
		for moduleID, collections := range dbo.Related {
			for collectionID, items := range collections {
				for itemID, item := range items {
					if item == nil {
						continue
					}
					link := facade4calendariustest.StoredHappeningLinkageObservation{
						ModuleID: moduleID, CollectionID: collectionID, SpaceID: spaceID, ItemID: itemID,
					}
					for role, value := range item.RolesOfItem {
						if value != nil {
							link.RolesOfItem = append(link.RolesOfItem, role)
						}
					}
					for role, value := range item.RolesToItem {
						if value != nil {
							link.RolesToItem = append(link.RolesToItem, role)
						}
					}
					sort.Strings(link.RolesOfItem)
					sort.Strings(link.RolesToItem)
					row.Linkage = append(row.Linkage, link)
				}
			}
		}
		sort.Slice(row.Linkage, func(i, j int) bool {
			return fmt.Sprint(row.Linkage[i]) < fmt.Sprint(row.Linkage[j])
		})
		observation.Happenings = append(observation.Happenings, row)
	}
	sort.Slice(observation.Happenings, func(i, j int) bool {
		return observation.Happenings[i].ID < observation.Happenings[j].ID
	})

	audits := make(map[string]*dbo4calendarius.EventHappeningAuditDbo)
	for _, record := range v.readCollection(t, ctx, providerCollectionRef(space, const4calendarius.EventHappeningAuditsCollection), func() any {
		return new(dbo4calendarius.EventHappeningAuditDbo)
	}) {
		id, _ := record.Key().ID.(string)
		dbo, _ := record.Data().(*dbo4calendarius.EventHappeningAuditDbo)
		audits[id] = dbo
	}
	for _, record := range v.readCollection(t, ctx, providerCollectionRef(space, const4calendarius.EventHappeningReceiptsCollection), func() any {
		return new(dbo4calendarius.EventHappeningReceiptDbo)
	}) {
		dbo, _ := record.Data().(*dbo4calendarius.EventHappeningReceiptDbo)
		auditCount := 0
		exactAuditExists := false
		for auditID, audit := range audits {
			if audit == nil || audit.PrincipalID != dbo.PrincipalID || audit.SpaceID != dbo.SpaceID ||
				audit.RequestID != dbo.RequestID || audit.Operation != dbo.Operation ||
				audit.TargetHappeningID != dbo.TargetHappeningID {
				continue
			}
			auditCount++
			if auditID == dbo.AuditID {
				exactAuditExists = true
			}
		}
		if !exactAuditExists {
			auditCount = 0
		}
		observation.Receipts = append(observation.Receipts, facade4calendariustest.EventHappeningReceiptObservation{
			Scope: calendariusmodels.EventHappeningRequestScope{
				PrincipalID: dbo.PrincipalID, SpaceID: dbo.SpaceID, RequestID: dbo.RequestID,
			},
			Operation: dbo.Operation, TargetHappeningID: dbo.TargetHappeningID,
			Fingerprint: dbo.Fingerprint, OriginalMutation: dbo.OriginalMutation, AuditCount: auditCount,
		})
	}
	sort.Slice(observation.Receipts, func(i, j int) bool {
		a, b := observation.Receipts[i].Scope, observation.Receipts[j].Scope
		return fmt.Sprintf("%s\x00%s\x00%s", a.PrincipalID, a.SpaceID, a.RequestID) <
			fmt.Sprintf("%s\x00%s\x00%s", b.PrincipalID, b.SpaceID, b.RequestID)
	})
	return observation
}

func (v *productionEventProviderHarness) readCollection(
	t *testing.T,
	ctx context.Context,
	ref dal.CollectionRef,
	newData func() any,
) []dalrecord.Record {
	t.Helper()
	q := dal.From(ref).NewQuery().SelectIntoRecord(func() dalrecord.Record {
		return dalrecord.NewRecordWithIncompleteKey(ref.Name(), reflect.String, newData())
	})
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, q, v.db)
	if err != nil {
		t.Fatalf("observe collection %s: %v", ref.Name(), err)
	}
	return records
}

func providerCollectionRef(spaceID coretypes.SpaceID, collection string) dal.CollectionRef {
	spaceKey := dbo4spaceus.NewSpaceKey(spaceID)
	moduleKey := dalrecord.NewKeyWithParentAndID(spaceKey, dbo4spaceus.SpaceModulesCollection, string(const4calendarius.ExtensionID))
	return dal.NewCollectionRef(collection, "", moduleKey)
}

func TestProductionEventHappeningsFacadeConformance(t *testing.T) {
	facade4calendariustest.RunEventHappeningsFacadeConformance(t, func(t *testing.T) contract4calendarius.EventHappeningsFacade {
		return newProductionEventProviderHarness(t).facade
	})
}

func TestProductionEventHappeningsProviderConformance(t *testing.T) {
	facade4calendariustest.RunEventHappeningsProviderConformance(t, func(t *testing.T) facade4calendariustest.EventHappeningsProviderHarness {
		return newProductionEventProviderHarness(t)
	})
}

func TestSingleEventHappeningSlotUpdateMaintainsCanonicalScheduleAndVersion(t *testing.T) {
	h := newProductionEventProviderHarness(t)
	created, err := h.facade.CreateEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace,
		calendariusmodels.CreateEventHappeningRequest{
			RequestID: "generic-slot-create",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Planned event"},
		})
	if err != nil {
		t.Fatalf("create title-only Event Happening: %v", err)
	}
	request := dto4calendarius.HappeningSlotRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest:  dto4spaceus.NewSpaceRequest(providerPrimarySpace),
			HappeningID:   created.Event.ID,
			HappeningType: dbo4calendarius.HappeningTypeSingle,
		},
		Slot: dto4calendarius.HappeningSlotWithID{
			ID: dbo4calendarius.EventHappeningSingleSlotID,
			HappeningSlot: dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Timing: dbo4calendarius.Timing{
					Start:        dbo4calendarius.DateTime{Date: "2026-11-07", Time: "18:00"},
					End:          dbo4calendarius.DateTime{Time: "21:00"},
					TimeZone:     "Europe/Dublin",
					UTCOffset:    "+00:00",
					EndUTCOffset: "+00:00",
				},
				Repeats: dbo4calendarius.RepeatPeriodOnce,
			}},
		},
	}
	if err = UpdateHappeningSlot(h.facade.userContext(context.Background(), providerPrimaryUser), AddSlot, request); err != nil {
		t.Fatalf("add canonical single slot: %v", err)
	}
	got, err := h.facade.GetEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace, created.Event.ID)
	if err != nil {
		t.Fatalf("get updated Event Happening: %v", err)
	}
	if got.Version != 2 || got.Date != "2026-11-07" || got.Time != "18:00" || got.EndTime != "21:00" || !got.IsScheduled() {
		t.Fatalf("updated Event Happening = %+v, want scheduled version 2", got)
	}
	invalid := request
	invalid.Slot.TimeZone = "Mars/Olympus"
	if err = UpdateHappeningSlot(h.facade.userContext(context.Background(), providerPrimaryUser), UpdateSlot, invalid); err == nil {
		t.Fatal("invalid generic slot mutation succeeded")
	}
	afterInvalid, err := h.facade.GetEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace, created.Event.ID)
	if err != nil {
		t.Fatalf("get after rejected generic slot mutation: %v", err)
	}
	if !reflect.DeepEqual(afterInvalid, got) {
		t.Fatalf("rejected generic slot mutation changed Event Happening: before=%+v after=%+v", got, afterInvalid)
	}
}

func TestGenericHappeningPricesRemainCanonicalEventAuthority(t *testing.T) {
	h := newProductionEventProviderHarness(t)
	created, err := h.facade.CreateEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace,
		calendariusmodels.CreateEventHappeningRequest{
			RequestID: "generic-price-create",
			Spec:      calendariusmodels.EventHappeningSpec{Title: "Quarterly league"},
		})
	if err != nil {
		t.Fatalf("create Event Happening: %v", err)
	}
	happeningRequest := dto4calendarius.HappeningRequest{
		SpaceRequest:  dto4spaceus.NewSpaceRequest(providerPrimarySpace),
		HappeningID:   created.Event.ID,
		HappeningType: dbo4calendarius.HappeningTypeSingle,
	}
	price := &dbo4calendarius.HappeningPrice{
		Term:   dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitQuarter, Length: 1},
		Amount: money.NewAmount(money.CurrencyEUR, 2500),
	}
	if err = SetHappeningPrices(h.facade.userContext(context.Background(), providerPrimaryUser), dto4calendarius.HappeningPricesRequest{
		HappeningRequest:    happeningRequest,
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{Prices: []*dbo4calendarius.HappeningPrice{price}},
	}); err != nil {
		t.Fatalf("set canonical Happening price: %v", err)
	}
	priced, err := h.facade.GetEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace, created.Event.ID)
	if err != nil {
		t.Fatalf("get priced Event Happening: %v", err)
	}
	if priced.Version != 2 || priced.GetPriceByID("quarter1") == nil {
		t.Fatalf("priced Event Happening = %+v, want canonical quarter1 price at version 2", priced)
	}
	invalidPrice := *price
	invalidPrice.ID = ""
	invalidPrice.Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}
	invalidPrice.ExpenseQuantity = int(calendariusmodels.EventHappeningMaxSafeInteger + 1)
	if err = SetHappeningPrices(h.facade.userContext(context.Background(), providerPrimaryUser), dto4calendarius.HappeningPricesRequest{
		HappeningRequest:    happeningRequest,
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{Prices: []*dbo4calendarius.HappeningPrice{&invalidPrice}},
	}); err == nil {
		t.Fatal("unsafe generic Happening price mutation succeeded")
	}
	afterInvalid, err := h.facade.GetEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace, created.Event.ID)
	if err != nil {
		t.Fatalf("get after rejected price mutation: %v", err)
	}
	if !reflect.DeepEqual(afterInvalid, priced) {
		t.Fatalf("rejected generic price mutation changed Event Happening: before=%+v after=%+v", priced, afterInvalid)
	}
}

func TestEventHierarchyAttachmentRejectsChildBoundWithoutMutation(t *testing.T) {
	h := newProductionEventProviderHarness(t)
	const parentID = "full-parent"
	createdAt := time.Unix(100, 0).UTC()
	childIDs := make([]string, calendariusmodels.EventHappeningChildrenMax)
	for i := range childIDs {
		childIDs[i] = fmt.Sprintf("existing-child-%03d", i)
		h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
			ID: childIDs[i], Type: "single", Kind: "event", Status: "active", Version: 1,
			Spec:                      calendariusmodels.EventHappeningSpec{Title: fmt.Sprintf("Existing child %d", i)},
			LinkageParentHappeningIDs: []string{parentID}, CreatedBy: providerPrimaryUser, CreatedAt: createdAt,
		})
	}
	h.SeedHappening(t, facade4calendariustest.StoredHappeningSeed{
		ID: parentID, Type: "recurring", Kind: "event", Status: "active", Version: 1,
		Recurrence:               &calendariusmodels.EventHappeningRecurrence{Repeats: "yearly"},
		Spec:                     calendariusmodels.EventHappeningSpec{Title: "Full series"},
		LinkageChildHappeningIDs: childIDs, CreatedBy: providerPrimaryUser, CreatedAt: createdAt,
	})
	before := h.Observe(t, providerPrimarySpace)
	_, err := h.facade.CreateEventHappening(context.Background(), providerPrimaryUser, providerPrimarySpace,
		calendariusmodels.CreateEventHappeningRequest{
			RequestID: "child-over-bound", ParentHappeningID: parentID, ExpectedParentVersion: 1,
			Spec: calendariusmodels.EventHappeningSpec{Title: "One child too many"},
		})
	if !errors.Is(err, contract4calendarius.ErrEventHappeningHierarchyConflict) {
		t.Fatalf("over-bound hierarchy attachment error = %v, want hierarchy conflict", err)
	}
	after := h.Observe(t, providerPrimarySpace)
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("over-bound hierarchy attachment mutated provider state: before=%+v after=%+v", before, after)
	}
}

var _ facade4calendariustest.EventHappeningsProviderHarness = (*productionEventProviderHarness)(nil)

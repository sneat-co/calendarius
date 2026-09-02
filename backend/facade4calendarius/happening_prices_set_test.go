package facade4calendarius

import (
	"context"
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
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

const (
	pricesTestSpaceID     = coretypes.SpaceID("space1")
	pricesTestUserID      = "user1"
	pricesTestHappeningID = "hap1"
	pricesTestContactID   = "contact1"
)

// seedSpaceForPrices writes the space record the space worker requires before it
// will run any module worker (membership is checked against Space.Data.UserIDs).
func seedSpaceForPrices(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = pricesTestUserID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{pricesTestUserID}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed space: %v", err)
	}
}

// participantRelated builds the `related` map a happening carries for one
// participant contact, exactly as facade4calendarius writes it when a contact is
// added to a happening: related[contactus][contacts][{contactID}].
func participantRelated(contactID string) dbo4linkage.RelatedModules {
	return dbo4linkage.RelatedModules{
		"contactus": dbo4linkage.RelatedCollections{
			"contacts": dbo4linkage.RelatedItems{
				contactID: {
					RolesOfItem: dbo4linkage.RelationshipRoles{
						"participant": &dbo4linkage.RelationshipRole{},
					},
				},
			},
		},
	}
}

// seedRecurringHappeningWithParticipant writes both places a recurring happening
// lives: its own record, and the denormalized brief inside the calendarius space
// module record. Both carry the participant in `related`.
func seedRecurringHappeningWithParticipant(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()

	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Tuesday chess club"
	happening.UserIDs = []string{pricesTestUserID}
	happening.Related = participantRelated(pricesTestContactID)
	happening.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		}},
	}
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	brief := &dbo4calendarius.CalendarHappeningBrief{HappeningBase: happening.HappeningBase}
	brief.Related = participantRelated(pricesTestContactID)
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
		pricesTestHappeningID: brief,
	}
	moduleRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, happeningRec); err != nil {
			return err
		}
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatalf("seed recurring happening: %v", err)
	}
}

func readRecurringBrief(t *testing.T, ctx context.Context, db dal.DB) *dbo4calendarius.CalendarHappeningBrief {
	t.Helper()
	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read calendarius space module record: %v", err)
	}
	brief := moduleDbo.GetRecurringHappeningBrief(pricesTestHappeningID)
	if brief == nil {
		t.Fatalf("recurring happening brief %q is missing from the space module record", pricesTestHappeningID)
	}
	return brief
}

func participantIDsOf(brief *dbo4calendarius.CalendarHappeningBrief) []string {
	ids := make([]string, 0, 1)
	for contactID := range brief.Related["contactus"]["contacts"] {
		ids = append(ids, contactID)
	}
	return ids
}

// TestSetHappeningPrices_KeepsRelatedInRecurringBrief is the A0 regression guard.
//
// Setting prices on a RECURRING happening re-writes the denormalized brief held
// in the calendarius space module record. That write must persist the WHOLE
// brief. Writing only HappeningBase replaces the stored map value and silently
// drops `related` — i.e. every participant of the happening disappears from the
// brief, which is the only place budget/member rollups can read them from.
func TestSetHappeningPrices_KeepsRelatedInRecurringBrief(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)

	before := readRecurringBrief(t, ctx, db)
	if got := participantIDsOf(before); len(got) != 1 || got[0] != pricesTestContactID {
		t.Fatalf("precondition failed: seeded brief participants = %v, want [%s]", got, pricesTestContactID)
	}

	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	request := dto4calendarius.HappeningPricesRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{
					Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1},
					Amount:          money.NewAmount(money.CurrencyEUR, 1500),
					ExpenseQuantity: 1,
				},
			},
		},
	}
	if err := SetHappeningPrices(ctxWithUser, request); err != nil {
		t.Fatalf("SetHappeningPrices: %v", err)
	}

	after := readRecurringBrief(t, ctx, db)

	// The price must have landed in the brief (the point of the write).
	if len(after.Prices) != 1 {
		t.Errorf("brief prices after set_prices = %d, want 1", len(after.Prices))
	}

	// ...and the participant must still be there.
	if got := participantIDsOf(after); len(got) != 1 || got[0] != pricesTestContactID {
		t.Errorf("brief participants after set_prices = %v, want [%s] — related was wiped by the brief write",
			got, pricesTestContactID)
	}

	// The happening's own record must keep its participants too.
	happening := new(dbo4calendarius.HappeningDbo)
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, happeningRec); err != nil {
		t.Fatalf("read happening record: %v", err)
	}
	if _, ok := happening.Related["contactus"]["contacts"][pricesTestContactID]; !ok {
		t.Errorf("happening record lost participant %q from related", pricesTestContactID)
	}
}

// readRecurringBriefByID reads one recurring happening brief from the
// calendarius space-module record. readRecurringBrief above is the fixed-ID
// convenience over it, kept for the tests that predate created-ID happenings.
func readRecurringBriefByID(t *testing.T, ctx context.Context, db dal.DB, happeningID string) *dbo4calendarius.CalendarHappeningBrief {
	t.Helper()
	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read calendarius space module record: %v", err)
	}
	brief := moduleDbo.GetRecurringHappeningBrief(happeningID)
	if brief == nil {
		t.Fatalf("recurring happening brief %q is missing from the space module record", happeningID)
	}
	return brief
}

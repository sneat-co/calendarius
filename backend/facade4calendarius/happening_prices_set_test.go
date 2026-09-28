package facade4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/decimal"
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

func TestSetHappeningPrices_InvalidRequest(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	err := SetHappeningPrices(ctx, dto4calendarius.HappeningPricesRequest{})
	assert.Error(t, err)
}

func TestSetHappeningPricesTx_HappeningNotFound(t *testing.T) {
	ctx := context.Background()
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	params := &dal4calendarius.HappeningWorkerParams{
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	params.Happening.Record.SetError(dalrecord.ErrRecordNotFound)
	err := setHappeningPricesTx(userCtx, nil, params, dto4calendarius.HappeningPricesRequest{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening not found by key")
}

func TestSetHappeningPrices_UpdateExistingPrice_ExpenseQuantityAndTerm(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Set initial price
	setReq := dto4calendarius.HappeningPricesRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{
					ID:              "month",
					Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1},
					Amount:          money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(1000)),
					ExpenseQuantity: 1,
				},
			},
		},
	}
	if err := SetHappeningPrices(userCtx, setReq); err != nil {
		t.Fatalf("SetHappeningPrices failed: %v", err)
	}

	hInitial := readPriceHappening(t, ctx, db)
	existingID := hInitial.Prices[0].ID

	// Update existing price with new Term, Amount, and ExpenseQuantity
	updateReq := dto4calendarius.HappeningPricesRequest{
		HappeningRequest: setReq.HappeningRequest,
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{
					ID:              existingID,
					Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 2},
					Amount:          money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(2500)),
					ExpenseQuantity: 3,
				},
			},
		},
	}
	if err := SetHappeningPrices(userCtx, updateReq); err != nil {
		t.Fatalf("SetHappeningPrices update failed: %v", err)
	}

	h := readPriceHappening(t, ctx, db)
	p := h.GetPriceByID(existingID)
	assert.NotNil(t, p)
	assert.Equal(t, 2, p.Term.Length)
	assert.Equal(t, decimal.Decimal64p2(2500), p.Amount.Value)
	assert.Equal(t, 3, p.ExpenseQuantity)
}

func TestSetHappeningPrices_MultiplePricesSameTerm(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)

	// Set 2 prices with the identical Term so the second one collides on k=0 and gets a randomized ID on k=1
	setReq := dto4calendarius.HappeningPricesRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(1000))},
				{Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(2000))},
			},
		},
	}
	if err := SetHappeningPrices(userCtx, setReq); err != nil {
		t.Fatalf("SetHappeningPrices failed: %v", err)
	}

	h := readPriceHappening(t, ctx, db)
	assert.Len(t, h.Prices, 2)
	assert.NotEqual(t, h.Prices[0].ID, h.Prices[1].ID)
}

func TestSetHappeningPricesTx_TooManyAttempts(t *testing.T) {
	oldRandomID := randomID
	defer func() { randomID = oldRandomID }()
	randomID = func(_ int) string { return "dup" }

	ctx := context.Background()
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	params := &dal4calendarius.HappeningWorkerParams{
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	// Existing prices already contain both "month1" and "month1dup"
	params.Happening.Data.Prices = []*dbo4calendarius.HappeningPrice{
		{ID: "month1", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}},
		{ID: "month1dup", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}},
	}
	req := dto4calendarius.HappeningPricesRequest{
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}},
			},
		},
	}
	err := setHappeningPricesTx(userCtx, nil, params, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too many attempts to generate unique requestPrice ContactID")
}

func TestSetHappeningPricesTx_AppendRevisionFails(t *testing.T) {
	ctx := context.Background()
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	uCtx := facade.NewUserContext(pricesTestUserID)
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(uCtx, pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	req := dto4calendarius.HappeningPricesRequest{
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{
			Prices: []*dbo4calendarius.HappeningPrice{
				{Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(1000))},
			},
		},
		Reason: string(make([]byte, 501)), // reason > 500 characters triggers revision validation failure
	}
	err := setHappeningPricesTx(userCtx, nil, params, req)
	assert.Error(t, err)
}

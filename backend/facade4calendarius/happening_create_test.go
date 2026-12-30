package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/validation"
)

// TestCreateHappeningRefusesMissingHappeningWithoutPanicking is R5.6.
//
// CreateHappening used to dereference request.Happening (to trim its Title)
// BEFORE request.Validate() ran three lines later -- and Validate() is the
// thing that nil-checks Happening. So a JSON body with no "happening" key (or
// an explicit "happening": null) reached a nil-pointer field write and
// panicked: an authenticated remote 500, no mutation (the panic precedes every
// write). Pre-existing since the repo was extracted from the monolith; not
// introduced by this fix.
//
// This is the fourth instance of one class in this security programme -- PR
// #187's NewSpaceKey, the nil-`To` invite panic, NewContactKey, and now this
// one. All four are caller-controlled input reaching a panicking
// deref/constructor ahead of the request validator.
func TestCreateHappeningRefusesMissingHappeningWithoutPanicking(t *testing.T) {
	ctxWithUser := facade.NewContextWithUserID(context.Background(), pricesTestUserID)
	request := dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		// Happening deliberately left nil -- the shape of a body with no
		// "happening" key at all.
	}

	var err error
	if !assertNotPanics(t, func() { _, err = CreateHappening(ctxWithUser, request) }) {
		return
	}
	if err == nil {
		t.Fatal("BUG (R5.6): create_happening accepted a request with no happening")
	}
	if !validation.IsBadRequestError(err) {
		t.Fatalf("a missing required field must be a bad-request refusal (400) satisfying"+
			" validation.IsBadRequestError, got: %v", err)
	}
}

func TestCreateHappening_SingleEvent(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	req := dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening: &dbo4calendarius.HappeningBrief{
			HappeningBase: dbo4calendarius.HappeningBase{
				Kind:   dbo4calendarius.HappeningKindEvent,
				Type:   dbo4calendarius.HappeningTypeSingle,
				Title:  "Single Event Happening",
				Status: "active",
				Slots: map[string]*dbo4calendarius.HappeningSlot{
					"once": {
						HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Repeats: dbo4calendarius.RepeatPeriodOnce,
							Timing: dbo4calendarius.Timing{
								Start:        dbo4calendarius.DateTime{Date: "2026-03-01", Time: "10:00"},
								End:          dbo4calendarius.DateTime{Date: "2026-03-02", Time: "12:00"},
								TimeZone:     "Europe/London",
								UTCOffset:    "+00:00",
								EndUTCOffset: "+00:00",
							},
						},
					},
				},
			},
		},
	}
	resp, err := CreateHappening(ctxWithUser, req)
	if err != nil {
		t.Fatalf("CreateHappening failed: %v", err)
	}
	if resp.ID == "" {
		t.Fatal("expected non-empty happening ID")
	}
	if resp.Dbo.Version != 1 {
		t.Fatalf("expected version 1 for event happening, got %d", resp.Dbo.Version)
	}
	if len(resp.Dbo.Dates) != 2 {
		t.Fatalf("expected 2 dates, got %v", resp.Dbo.Dates)
	}
}

type failKeyGenTx struct {
	dal.ReadwriteTransaction
	err error
}

func (tx failKeyGenTx) Exists(context.Context, *dalrecord.Key) (bool, error) {
	if tx.err != nil {
		return false, tx.err
	}
	return false, nil // key does not exist yet, available
}

func newTestCreateHappeningParams() *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo] {
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	space.Data.UserIDs = []string{pricesTestUserID}
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	return &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
		SpaceWorkerParams: swp,
		SpaceModuleEntry:  spaceModule,
	}
}

func TestCreateHappeningTx_GenerateKeyFails(t *testing.T) {
	ctx := context.Background()
	params := newTestCreateHappeningParams()
	happeningDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Title:  "Test Happening",
			Status: "active",
		},
	}
	tx := failKeyGenTx{err: errors.New("simulated key gen error")}
	_, err := createHappeningTx(ctx, tx, happeningDbo, params)
	assert.Error(t, err)
}

func TestCreateHappeningTx_ValidateFails(t *testing.T) {
	ctx := context.Background()
	params := newTestCreateHappeningParams()
	params.Space.Data.UserIDs = []string{""} // invalid user ID triggers validation failure
	happeningDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Title:  "Test Happening",
			Status: "active",
		},
	}
	tx := failKeyGenTx{}
	_, err := createHappeningTx(ctx, tx, happeningDbo, params)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "happening record is not valid for insertion")
}

type failInsertMockTx struct {
	failKeyGenTx
	err error
}

func (tx failInsertMockTx) GetMulti(_ context.Context, records []dalrecord.Record) error {
	for _, record := range records {
		record.SetError(dalrecord.ErrRecordNotFound)
	}
	return nil
}

func (tx failInsertMockTx) Insert(_ context.Context, record dalrecord.Record, _ ...dal.InsertOption) error {
	if record.Key().Collection() == dbo4calendarius.DaysCollection {
		return nil
	}
	return tx.err
}

func TestCreateHappeningTx_InsertFails(t *testing.T) {
	ctx := context.Background()
	params := newTestCreateHappeningParams()
	happeningDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Title:  "Test Happening",
			Status: "active",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"once": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Repeats: dbo4calendarius.RepeatPeriodOnce,
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2026-03-01", Time: "10:00"},
							End:   dbo4calendarius.DateTime{Date: "2026-03-01", Time: "12:00"},
						},
					},
				},
			},
		},
	}
	tx := failInsertMockTx{
		failKeyGenTx: failKeyGenTx{},
		err:          errors.New("simulated insert error"),
	}
	_, err := createHappeningTx(ctx, tx, happeningDbo, params)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to insert new happening record")
}

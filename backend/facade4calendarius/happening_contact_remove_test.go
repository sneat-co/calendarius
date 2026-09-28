package facade4calendarius

import (
	"context"
	"errors"
	"testing"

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
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/validation"
)

func TestRemoveParticipantsFromHappening(t *testing.T) {
	type args struct {
		ctx     facade.ContextWithUser
		request dto4calendarius.RemoveHappeningContactsRequest
	}
	tests := []struct {
		name     string
		args     args
		checkErr func(t *testing.T, err error)
	}{
		{
			name: "remove participants from happening without participants",
			args: args{
				ctx: facade.NewContextWithUserID(context.Background(), "user1"),
				request: dto4calendarius.RemoveHappeningContactsRequest{
					HappeningRequest: dto4calendarius.HappeningRequest{
						SpaceRequest: dto4spaceus.SpaceRequest{
							SpaceID: "space1",
						},
					},
				},
			},
			checkErr: func(t *testing.T, err error) {
				if !validation.IsBadRequestError(err) {
					t.Errorf("RemoveParticipantsFromHappening() expected BadRequestError but returned  = %T: %v", err, err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := RemoveParticipantsFromHappening(tt.args.ctx, tt.args.request)
			if err != nil {
				if tt.checkErr == nil {
					t.Errorf("RemoveParticipantsFromHappening() returned unexpected error = %v", err)
				} else {
					tt.checkErr(t, err)
				}
			}
		})
	}
}

func seedSingleHappeningWithParticipant(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeSingle
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "One-time chess game"
	happening.Dates = []string{"2026-03-01"}
	happening.UserIDs = []string{pricesTestUserID}
	happening.Related = participantRelated(pricesTestContactID)
	happening.RelatedIDs = []string{dbo4linkage.AnyRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"once": {
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Repeats: dbo4calendarius.RepeatPeriodOnce,
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2026-03-01", Time: "18:00"},
					End:   dbo4calendarius.DateTime{Date: "2026-03-01", Time: "19:00"},
				},
			},
		},
	}
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	moduleRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, happeningRec); err != nil {
			return err
		}
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatalf("seed single happening: %v", err)
	}
}

func TestRemoveParticipantsFromHappening_SingleHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID)
	seedSingleHappeningWithParticipant(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)

	req := dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: pricesTestContactID},
		},
	}
	err := RemoveParticipantsFromHappening(userCtx, req)
	assert.NoError(t, err)

	happening := new(dbo4calendarius.HappeningDbo)
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, happeningRec); err != nil {
		t.Fatalf("read happening record: %v", err)
	}
	if _, ok := happening.Related["contactus"]["contacts"][pricesTestContactID]; ok {
		t.Errorf("expected participant %s to be removed from single happening", pricesTestContactID)
	}
}

func TestRemoveParticipantsFromHappeningTx_GetRecordsFails(t *testing.T) {
	ctx := context.Background()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	tx := failGetMultiTx{err: errors.New("simulated get_multi error")}
	req := dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: pricesTestContactID},
		},
	}
	err := removeParticipantsFromHappeningTxWorker(ctx, tx, params, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get records")
}

func TestRemoveParticipantsFromHappeningTx_UnknownHappeningType(t *testing.T) {
	ctx := context.Background()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	params.Happening.Data.Type = "unknown_type"
	tx := mockGetMultiTx{
		fn: func(_ context.Context, records []dalrecord.Record) error {
			for _, r := range records {
				r.SetError(dalrecord.ErrNoError)
			}
			return nil
		},
	}
	req := dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: pricesTestContactID},
		},
	}
	err := removeParticipantsFromHappeningTxWorker(ctx, tx, params, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid happenning record")
}

func TestRemoveParticipantsFromHappeningTx_MissingBriefInSpaceModule(t *testing.T) {
	ctx := context.Background()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	params.Happening.Data.Type = dbo4calendarius.HappeningTypeRecurring
	tx := mockGetMultiTx{
		fn: func(_ context.Context, records []dalrecord.Record) error {
			for _, r := range records {
				r.SetError(dalrecord.ErrNoError)
			}
			return nil
		},
	}
	req := dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: pricesTestContactID},
		},
	}
	err := removeParticipantsFromHappeningTxWorker(ctx, tx, params, req)
	assert.NoError(t, err)
}


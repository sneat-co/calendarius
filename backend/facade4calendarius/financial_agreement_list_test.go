package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestListFinancialAgreementsTargetsHappeningAndPaginatesAllCoverage(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	resolveTestFinancialEnrollment(t, ctx, db)
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), priceRequest(12000)); err != nil {
		t.Fatal(err)
	}
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, happening.Record); err != nil {
		t.Fatal(err)
	}
	request := validAgreementSaveRequest(happening.Data.Prices[0].ID, happening.Data.PriceRevision)
	if _, err := newTestFinancialAgreementService(db).Save(ctx, pricesTestUserID, request); err != nil {
		t.Fatal(err)
	}
	var base dbo4calendarius.FinancialAgreementDbo
	if err := db.Get(ctx, record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, request.AgreementID), &base)); err != nil {
		t.Fatal(err)
	}
	ended, future, other := base, base, base
	ended.EffectiveFromISO, ended.EffectiveToISO = "2020-01-01", "2020-12-31"
	future.EffectiveFromISO, future.EffectiveToISO = "2035-01-01", ""
	other.HappeningID = "other-happening"
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for id, value := range map[string]*dbo4calendarius.FinancialAgreementDbo{"agreement-ended": &ended, "agreement-future": &future, "agreement-other": &other} {
			if err := tx.Insert(ctx, record.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(pricesTestSpaceID, id), value)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	service := NewFinancialAgreementService(db)
	query := calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, PageSize: 2}
	first, err := service.List(ctx, pricesTestUserID, query)
	if err != nil || len(first.Agreements) != 2 || !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first page=%+v err=%v", first, err)
	}
	query.Cursor = first.NextCursor
	second, err := service.List(ctx, pricesTestUserID, query)
	if err != nil || len(second.Agreements) != 1 || second.HasMore {
		t.Fatalf("second page=%+v err=%v", second, err)
	}
	all := append(append([]calendariusmodels.FinancialAgreementFact{}, first.Agreements...), second.Agreements...)
	if len(all) != 3 {
		t.Fatalf("targeted agreements=%+v", all)
	}
	for _, agreement := range all {
		if agreement.HappeningID != pricesTestHappeningID {
			t.Fatalf("other happening leaked: %+v", agreement)
		}
	}
	if _, err = service.List(ctx, "removed-user", calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, PageSize: 10}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember error=%v", err)
	}
	otherSpace := dbo4spaceus.NewSpaceEntry(coretypes.SpaceID("otherspace"))
	otherSpace.Data.Type, otherSpace.Data.Status, otherSpace.Data.Title = coretypes.SpaceTypeGroup, dbmodels.StatusActive, "Other"
	otherSpace.Data.UserIDs = []string{"other-user"}
	otherSpace.Data.CreatedAt, otherSpace.Data.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	otherSpace.Data.CreatedBy, otherSpace.Data.UpdatedBy, otherSpace.Data.Version = "other-user", "other-user", 1
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Insert(ctx, otherSpace.Record) }); err != nil {
		t.Fatal(err)
	}
	if _, err = service.List(ctx, pricesTestUserID, calendariusmodels.FinancialAgreementListRequest{OwnerSpaceID: "otherspace", HappeningID: pricesTestHappeningID, PageSize: 10}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("other Space error=%v", err)
	}
}

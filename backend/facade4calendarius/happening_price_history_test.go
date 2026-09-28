// Copyright (c) 2026 Sneat.co

package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/decimal"
)

func priceRequest(amount int64) dto4calendarius.HappeningPricesRequest {
	return dto4calendarius.HappeningPricesRequest{
		HappeningRequest:    dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID}, HappeningID: pricesTestHappeningID},
		WithHappeningPrices: dbo4calendarius.WithHappeningPrices{Prices: []*dbo4calendarius.HappeningPrice{{ID: "single1", Term: dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1}, Amount: money.NewAmount(money.CurrencyEUR, decimal.Decimal64p2(amount)), ExpenseQuantity: 2}}},
	}
}

func readPriceRevision(t *testing.T, ctx context.Context, db dal.DB, revision int64) *dbo4calendarius.HappeningPriceRevisionDbo {
	t.Helper()
	data := new(dbo4calendarius.HappeningPriceRevisionDbo)
	rec := dbo4calendarius.NewHappeningPriceRevisionRecord(pricesTestSpaceID, pricesTestHappeningID, revision, data)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatal(err)
	}
	return data
}

func readPriceHappening(t *testing.T, ctx context.Context, db dal.DB) *dbo4calendarius.HappeningDbo {
	t.Helper()
	entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
	if err := db.Get(ctx, entry.Record); err != nil {
		t.Fatal(err)
	}
	return entry.Data
}

func TestHappeningPriceHistoryRetainsChangeDeleteAndNoop(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	create := priceRequest(1000)
	create.Prices[0].ID = ""
	if err := SetHappeningPrices(userCtx, create); err != nil {
		t.Fatal(err)
	}
	change := priceRequest(1200)
	change.Reason = "Price correction"
	change.Prices[0].Term = dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitMonth, Length: 1}
	if err := SetHappeningPrices(userCtx, change); err != nil {
		t.Fatal(err)
	}
	if err := SetHappeningPrices(userCtx, change); err != nil {
		t.Fatal(err)
	}
	if got := readPriceHappening(t, ctx, db).PriceRevision; got != 2 {
		t.Fatalf("no-op revision = %d, want 2", got)
	}
	revision := readPriceRevision(t, ctx, db, 2)
	if revision.Before[0].Amount.Value != 1000 || revision.After[0].Amount.Value != 1200 || revision.Before[0].ExpenseQuantity != 2 || revision.Before[0].Term.Unit != dbo4calendarius.TermUnitSingle || revision.After[0].Term.Unit != dbo4calendarius.TermUnitMonth || revision.Actor != pricesTestUserID || revision.At.IsZero() || revision.Reason != change.Reason {
		t.Fatalf("change revision = %+v", revision)
	}
	first := readPriceRevision(t, ctx, db, 1)
	if !first.EarliestKnown || len(first.Before) != 0 || first.After[0].Amount.Value != 1000 {
		t.Fatalf("earliest known revision = %+v", first)
	}
	deleteRequest := dto4calendarius.DeleteHappeningPricesRequest{HappeningRequest: change.HappeningRequest, PriceIDs: []string{"single1"}, Reason: "Activity became free"}
	if err := DeleteHappeningPrices(userCtx, deleteRequest); err != nil {
		t.Fatal(err)
	}
	deleted := readPriceRevision(t, ctx, db, 3)
	if deleted.Before[0].Amount.Value != 1200 || len(deleted.After) != 0 || deleted.Reason != deleteRequest.Reason {
		t.Fatalf("delete revision = %+v", deleted)
	}
}

func TestHappeningPriceMutationRequiresSpaceMembership(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	if err := SetHappeningPrices(facade.NewContextWithUserID(ctx, "nonmember"), priceRequest(1000)); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("nonmember error = %v", err)
	}
}

type failUpdateDB struct {
	dal.DB
	err error
}

func (db failUpdateDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, failUpdateTx{ReadwriteTransaction: tx, err: db.err})
	}, options...)
}

type failUpdateTx struct {
	dal.ReadwriteTransaction
	err error
}

func (tx failUpdateTx) Update(context.Context, *record.Key, []update.Update, ...dal.Precondition) error {
	return tx.err
}

func TestHappeningPriceHistoryRollsBackWithCurrentWrite(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	create := priceRequest(1000)
	create.Prices[0].ID = ""
	if err := SetHappeningPrices(userCtx, create); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("update failed")
	failingCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, failUpdateDB{DB: db, err: boom}), pricesTestUserID)
	if err := SetHappeningPrices(failingCtx, priceRequest(1200)); !errors.Is(err, boom) {
		t.Fatalf("error = %v", err)
	}
	stored := readPriceHappening(t, ctx, db)
	if stored.PriceRevision != 1 || stored.Prices[0].Amount.Value != 1000 {
		t.Fatalf("partial current write = %+v", stored)
	}
	if err := db.Get(ctx, dbo4calendarius.NewHappeningPriceRevisionRecord(pricesTestSpaceID, pricesTestHappeningID, 2, nil)); !record.IsNotFound(err) {
		t.Fatalf("partial history write: %v", err)
	}
}

type failInsertTx struct {
	dal.ReadwriteTransaction
	err error
}

func (tx failInsertTx) Insert(context.Context, record.Record, ...dal.InsertOption) error {
	return tx.err
}

func TestAppendHappeningPriceRevision_Errors(t *testing.T) {
	ctx := context.Background()
	userCtx := facade.NewUserContext(pricesTestUserID)
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	makeParams := func(rev int64) *dal4calendarius.HappeningWorkerParams {
		swp := dal4spaceus.NewSpaceWorkerParams(userCtx, pricesTestSpaceID)
		swp.Space = space
		p := &dal4calendarius.HappeningWorkerParams{
			CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
				SpaceWorkerParams: swp,
				SpaceModuleEntry:  spaceModule,
			},
			Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
		}
		p.Happening.Data.PriceRevision = rev
		return p
	}

	t.Run("exceeds_max_revisions", func(t *testing.T) {
		p := makeParams(dbo4calendarius.MaxPriceRevisions)
		err := appendHappeningPriceRevision(ctx, nil, p, nil, nil, "")
		assert.ErrorContains(t, err, "exceeds 10000 revisions")
	})

	t.Run("invalid_history_validation", func(t *testing.T) {
		p := makeParams(0)
		longReason := string(make([]byte, 501))
		err := appendHappeningPriceRevision(ctx, nil, p, nil, nil, longReason)
		assert.ErrorContains(t, err, "happening price revision is invalid")
	})

	t.Run("insert_fails", func(t *testing.T) {
		p := makeParams(0)
		tx := failInsertTx{err: errors.New("simulated insert error")}
		err := appendHappeningPriceRevision(ctx, tx, p, nil, nil, "valid reason")
		assert.ErrorContains(t, err, "failed to append happening price revision")
	})
}

package facade4calendarius

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memberRemovedBeforeTxDB removes userID from the Space as soon as a
// transaction is requested, before it starts. The space worker checks
// membership with a plain Get before it asks for the transaction, so that
// check still passes and only a check inside the transaction can refuse.
type memberRemovedBeforeTxDB struct {
	dal.DB
	t       *testing.T
	spaceID coretypes.SpaceID
	userID  string
	removed bool
}

func (db *memberRemovedBeforeTxDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	require.NoError(db.t, db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		space := dbo4spaceus.NewSpaceEntry(db.spaceID)
		if err := tx.Get(ctx, space.Record); err != nil {
			return err
		}
		require.Contains(db.t, space.Data.UserIDs, db.userID, "the user must be a member until now")
		space.Data.UserIDs = slices.DeleteFunc(space.Data.UserIDs, func(id string) bool { return id == db.userID })
		return tx.Set(ctx, space.Record)
	}))
	db.removed = true
	return db.DB.RunReadwriteTransaction(ctx, worker, options...)
}

// TestMemberRemovedBeforeTransactionIsRefused runs every operation twice on
// the same data: as a member, to prove that nothing but membership can refuse
// it, and with the membership removed between the early check and the
// transaction's own read.
func TestMemberRemovedBeforeTransactionIsRefused(t *testing.T) {
	happening := dto4calendarius.HappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		HappeningID:  pricesTestHappeningID,
	}
	// responsibilityFor is assigned to bob only, so that alice's removal does
	// not make the roster itself invalid.
	responsibilityFor := func(requestID string) calendariusmodels.CreateScheduledResponsibilityRequest {
		spec := responsibilitySpec()
		spec.Assignment = calendariusmodels.ResponsibilityAssignmentPolicy{Mode: calendariusmodels.ResponsibilityAssignmentFixed, RosterContactIDs: []string{"b"}}
		return calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: requestID, Spec: spec}
	}
	eventRequest := calendariusmodels.CreateEventHappeningRequest{RequestID: "create", Spec: calendariusmodels.EventHappeningSpec{Title: "Picnic"}}
	occurrenceQuery := func(happeningID string) calendariusmodels.FinancialOccurrenceQuery {
		return calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: happeningID, FromDate: "2026-09-01", ToDate: "2026-09-30"}
	}

	// seedPrices stores a recurring happening with one price.
	seedPrices := func(t *testing.T, ctx context.Context, db dal.DB) string {
		seedSpaceForPrices(t, ctx, db)
		seedRecurringHappeningWithParticipant(t, ctx, db)
		price := priceRequest(1000)
		price.Prices[0].ID = ""
		require.NoError(t, SetHappeningPrices(facade.NewContextWithUserID(ctx, pricesTestUserID), price))
		return readPriceHappening(t, ctx, db).Prices[0].ID
	}
	seedHousehold := func(t *testing.T, ctx context.Context, db dal.DB) string {
		seedResponsibilityHousehold(t, ctx, db, "alice", "bob")
		return ""
	}
	seedEventSpace := func(t *testing.T, _ context.Context, db dal.DB) string {
		(&productionEventProviderHarness{db: db}).seedSpace(t, providerPrimarySpace)
		return ""
	}

	for _, tt := range []struct {
		name    string
		spaceID coretypes.SpaceID
		userID  string
		wantErr error
		// seed returns an ID for call to use.
		seed func(t *testing.T, ctx context.Context, db dal.DB) string
		// call returns how many items it gave the caller.
		call func(ctx facade.ContextWithUser, db dal.DB, seededID string) (int, error)
	}{
		{
			name: "CreateScheduledResponsibility", spaceID: responsibilityTestSpace, userID: "alice",
			wantErr: contract4calendarius.ErrResponsibilityUnauthorized,
			seed:    seedHousehold,
			call: func(ctx facade.ContextWithUser, db dal.DB, _ string) (int, error) {
				got, err := NewScheduledResponsibilitiesFacade(db).CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), responsibilityFor("create"))
				return len(got.Responsibility.ID), err
			},
		},
		{
			name: "CompleteResponsibilityOccurrence", spaceID: responsibilityTestSpace, userID: "alice",
			wantErr: contract4calendarius.ErrResponsibilityUnauthorized,
			seed: func(t *testing.T, ctx context.Context, db dal.DB) string {
				seedHousehold(t, ctx, db)
				created, err := NewScheduledResponsibilitiesFacade(db).CreateScheduledResponsibility(ctx, "bob", string(responsibilityTestSpace), responsibilityFor("seed"))
				require.NoError(t, err)
				return created.Responsibility.ID
			},
			call: func(ctx facade.ContextWithUser, db dal.DB, id string) (int, error) {
				start := time.Date(2026, 9, 7, 17, 0, 0, 0, time.UTC) // 18:00 in Dublin
				got, err := NewScheduledResponsibilitiesFacade(db).CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{
					RequestID: "complete",
					Ref:       calendariusmodels.ResponsibilityOccurrenceRef{HappeningID: id, SlotID: responsibilitySlotID, Date: "2026-09-07", Start: start, End: start.Add(time.Hour)},
				})
				return len(got.Completion.OccurrenceKey), err
			},
		},
		{
			name: "CreateEventHappening", spaceID: providerPrimarySpace, userID: providerPrimaryUser,
			wantErr: contract4calendarius.ErrEventHappeningUnauthorized,
			seed:    seedEventSpace,
			call: func(ctx facade.ContextWithUser, db dal.DB, _ string) (int, error) {
				got, err := NewEventHappeningsFacade(db).CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, eventRequest)
				return len(got.Event.ID), err
			},
		},
		{
			name: "UpdateEventHappening", spaceID: providerPrimarySpace, userID: providerPrimaryUser,
			wantErr: contract4calendarius.ErrEventHappeningUnauthorized,
			seed: func(t *testing.T, ctx context.Context, db dal.DB) string {
				seedEventSpace(t, ctx, db)
				created, err := NewEventHappeningsFacade(db).CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, eventRequest)
				require.NoError(t, err)
				return created.Event.ID
			},
			call: func(ctx facade.ContextWithUser, db dal.DB, id string) (int, error) {
				title := "Renamed"
				got, err := NewEventHappeningsFacade(db).UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, id, calendariusmodels.UpdateEventHappeningRequest{RequestID: "update", ExpectedVersion: 1, Title: &title})
				return len(got.Event.ID), err
			},
		},
		{
			name: "ListFinancialOccurrences of a happening", spaceID: pricesTestSpaceID, userID: pricesTestUserID,
			wantErr: calendariusmodels.ErrFinancialOccurrenceUnauthorized,
			seed:    seedPrices,
			call: func(ctx facade.ContextWithUser, db dal.DB, _ string) (int, error) {
				got, err := NewFinancialOccurrenceProvider(db).ListFinancialOccurrences(ctx, pricesTestUserID, occurrenceQuery(pricesTestHappeningID))
				return len(got), err
			},
		},
		{
			name: "ListFinancialOccurrences of a Space", spaceID: pricesTestSpaceID, userID: pricesTestUserID,
			wantErr: calendariusmodels.ErrFinancialOccurrenceUnauthorized,
			seed:    seedPrices,
			call: func(ctx facade.ContextWithUser, db dal.DB, _ string) (int, error) {
				got, err := NewFinancialOccurrenceProvider(db).ListFinancialOccurrences(ctx, pricesTestUserID, occurrenceQuery(""))
				return len(got), err
			},
		},
		{
			name: "SetHappeningPrices", spaceID: pricesTestSpaceID, userID: pricesTestUserID,
			wantErr: facade.ErrUnauthorized,
			seed:    seedPrices,
			call: func(ctx facade.ContextWithUser, _ dal.DB, id string) (int, error) {
				request := priceRequest(2500)
				request.Prices[0].ID = id
				return 0, SetHappeningPrices(ctx, request)
			},
		},
		{
			name: "DeleteHappeningPrices", spaceID: pricesTestSpaceID, userID: pricesTestUserID,
			wantErr: facade.ErrUnauthorized,
			seed:    seedPrices,
			call: func(ctx facade.ContextWithUser, _ dal.DB, id string) (int, error) {
				return 0, DeleteHappeningPrices(ctx, dto4calendarius.DeleteHappeningPricesRequest{HappeningRequest: happening, PriceIDs: []string{id}, Reason: "removed"})
			},
		},
		{
			name: "GetRecurringHappeningBriefs", spaceID: pricesTestSpaceID, userID: pricesTestUserID,
			wantErr: facade.ErrUnauthorized,
			seed:    seedPrices,
			call: func(ctx facade.ContextWithUser, _ dal.DB, _ string) (int, error) {
				got, err := GetRecurringHappeningBriefs(ctx, happening.SpaceRequest)
				return len(got), err
			},
		},
		{
			name: "GetActiveSingleHappenings", spaceID: pricesTestSpaceID, userID: pricesTestUserID,
			wantErr: facade.ErrUnauthorized,
			seed:    seedPrices,
			call: func(ctx facade.ContextWithUser, _ dal.DB, _ string) (int, error) {
				got, err := GetActiveSingleHappenings(ctx, happening.SpaceRequest)
				return len(got), err
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := func(wrap func(dal.DB) dal.DB) (int, error) {
				ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
				id := tt.seed(t, ctx, db)
				db = wrap(db)
				return tt.call(facade.NewContextWithUserID(facade.WithSneatDB(ctx, db), tt.userID), db, id)
			}

			_, err := run(func(db dal.DB) dal.DB { return db })
			require.NoError(t, err, "a member must not be refused")

			var removing *memberRemovedBeforeTxDB
			got, err := run(func(db dal.DB) dal.DB {
				removing = &memberRemovedBeforeTxDB{DB: db, t: t, spaceID: tt.spaceID, userID: tt.userID}
				return removing
			})
			require.True(t, removing.removed, "refused before the transaction, so this does not test the check inside it")
			assert.ErrorIs(t, err, tt.wantErr)
			assert.Zero(t, got, "a removed member must get no data")
		})
	}
}

// runWithSpaceParams calls worker as RunHappeningSpaceWorker would: in a
// transaction, with params whose Space the runner has already loaded.
func runWithSpaceParams(t *testing.T, worker func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) error) error {
	t.Helper()
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	return dal4calendarius.RunCalendariusSpaceWorker(facade.NewContextWithUserID(ctx, pricesTestUserID),
		dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID}, worker)
}

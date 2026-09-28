package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

const (
	testSinglesUserID      = "user1"
	testSinglesSpaceID     = coretypes.SpaceID("space1")
	testSinglesHappeningID = "happening1"
)

// newTestSinglesDB creates an in-memory DB with a valid space record seeded.
// Optionally seeds a single active happening when seedHappening is true.
func newTestSinglesDB(t *testing.T, userIDs []string, seedHappening bool) context.Context {
	t.Helper()
	db := sneatcoretesting.NewMemoryDB()

	now := time.Now()
	space := dbo4spaceus.NewSpaceEntry(testSinglesSpaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = "seed"
	space.Data.IncreaseVersion(now, "seed")
	space.Data.UserIDs = userIDs
	if err := space.Data.Validate(); err != nil {
		t.Fatalf("seed space invalid: %v", err)
	}

	if err := db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Insert(ctx, space.Record); err != nil {
			return err
		}
		if !seedHappening {
			return nil
		}
		happeningDbo := &dbo4calendarius.HappeningDbo{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type:   dbo4calendarius.HappeningTypeSingle,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Test single happening",
				Slots: map[string]*dbo4calendarius.HappeningSlot{
					"once": {
						HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
							Timing: dbo4calendarius.Timing{
								Start: dbo4calendarius.DateTime{Date: "2026-07-09", Time: "10:00"},
								End:   dbo4calendarius.DateTime{Date: "2026-07-09", Time: "11:00"},
							},
							Repeats: dbo4calendarius.RepeatPeriodOnce,
						},
					},
				},
			},
			WithUserIDs: dbmodels.WithUserIDs{UserIDs: userIDs},
		}
		happeningDbo.Dates = []string{"2026-07-09"}
		// A record with no related items yet must carry the canonical
		// placeholder relatedIDs=['-'] rather than an empty/nil slice.
		happeningDbo.RelatedIDs = []string{dbo4linkage.NoRelatedID}
		happeningEntry := dbo4calendarius.NewHappeningEntryWithDbo(testSinglesSpaceID, testSinglesHappeningID, happeningDbo)
		return tx.Insert(ctx, happeningEntry.Record)
	}); err != nil {
		t.Fatalf("failed to seed DB: %v", err)
	}
	return facade.WithSneatDB(context.Background(), db)
}

// TestGetActiveSingleHappenings_InvalidRequest checks that an empty SpaceID is
// rejected before any DB access.
func TestGetActiveSingleHappenings_InvalidRequest(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), testSinglesUserID)
	_, err := GetActiveSingleHappenings(ctx, dto4spaceus.SpaceRequest{})
	if err == nil {
		t.Error("expected validation error for missing SpaceID, got nil")
	}
}

// TestGetActiveSingleHappenings_NonMember verifies that a user who is not a
// member of the space receives an unauthorized error.
func TestGetActiveSingleHappenings_NonMember(t *testing.T) {
	ctx := newTestSinglesDB(t, []string{"otherUser"}, false)
	userCtx := facade.NewContextWithUserID(ctx, testSinglesUserID)
	_, err := GetActiveSingleHappenings(userCtx, dto4spaceus.SpaceRequest{SpaceID: testSinglesSpaceID})
	if err == nil {
		t.Fatal("expected unauthorized error, got nil")
	}
	if !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got: %v", err)
	}
}

// TestGetActiveSingleHappenings_DBError verifies that DB failures propagate.
func TestGetActiveSingleHappenings_DBError(t *testing.T) {
	dbErr := errors.New("test: no DB configured")
	ctx := facade.WithSneatDBProvider(context.Background(), func(context.Context) (dal.DB, error) {
		return nil, dbErr
	})

	userCtx := facade.NewContextWithUserID(ctx, testSinglesUserID)
	_, err := GetActiveSingleHappenings(userCtx, dto4spaceus.SpaceRequest{SpaceID: testSinglesSpaceID})
	if err == nil {
		t.Fatal("expected error when DB is unavailable, got nil")
	}
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected error to wrap dbErr, got: %v", err)
	}
}

// TestGetActiveSingleHappenings_EmptySpace verifies that an empty space returns
// no happenings (no error).
func TestGetActiveSingleHappenings_EmptySpace(t *testing.T) {
	ctx := newTestSinglesDB(t, []string{testSinglesUserID}, false)
	userCtx := facade.NewContextWithUserID(ctx, testSinglesUserID)
	happenings, err := GetActiveSingleHappenings(userCtx, dto4spaceus.SpaceRequest{SpaceID: testSinglesSpaceID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(happenings) != 0 {
		t.Fatalf("expected 0 happenings, got %d", len(happenings))
	}
}

// TestGetActiveSingleHappenings_ReturnsSeeded verifies that a seeded active
// single happening is returned by the query.
//
// NOTE: This test exercises the query path through dalgo2memory. The in-memory
// adapter supports WhereField equality filters, so the "type == single AND
// status == active" filter IS executed in-memory. If a future dalgo2memory
// version drops that support the test would need to be adjusted.
func TestGetActiveSingleHappenings_ReturnsSeeded(t *testing.T) {
	ctx := newTestSinglesDB(t, []string{testSinglesUserID}, true)
	userCtx := facade.NewContextWithUserID(ctx, testSinglesUserID)
	happenings, err := GetActiveSingleHappenings(userCtx, dto4spaceus.SpaceRequest{SpaceID: testSinglesSpaceID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(happenings) != 1 {
		t.Fatalf("expected 1 happening, got %d", len(happenings))
	}
	h := happenings[0]
	if h.ID != testSinglesHappeningID {
		t.Errorf("expected ID=%q, got %q", testSinglesHappeningID, h.ID)
	}
	if h.Data.Type != dbo4calendarius.HappeningTypeSingle {
		t.Errorf("expected type=%q, got %q", dbo4calendarius.HappeningTypeSingle, h.Data.Type)
	}
	if h.Data.Status != dbo4calendarius.HappeningStatusActive {
		t.Errorf("expected status=%q, got %q", dbo4calendarius.HappeningStatusActive, h.Data.Status)
	}
}

type failExecuteQueryDB struct {
	dal.DB
	err error
}

func (db failExecuteQueryDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, failExecuteQueryTx{ReadwriteTransaction: tx, err: db.err})
	}, options...)
}

type failExecuteQueryTx struct {
	dal.ReadwriteTransaction
	err error
}

func (tx failExecuteQueryTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	return nil, tx.err
}

func TestGetActiveSingleHappenings_QueryError(t *testing.T) {
	memDB := sneatcoretesting.NewMemoryDB()
	seedSpaceInDB(t, memDB, []string{testSinglesUserID})
	queryErr := errors.New("simulated query failure")
	ctx := facade.WithSneatDB(context.Background(), failExecuteQueryDB{DB: memDB, err: queryErr})
	userCtx := facade.NewContextWithUserID(ctx, testSinglesUserID)
	_, err := GetActiveSingleHappenings(userCtx, dto4spaceus.SpaceRequest{SpaceID: testSinglesSpaceID})
	if err == nil || !errors.Is(err, queryErr) {
		t.Fatalf("expected error wrapping %v, got %v", queryErr, err)
	}
}

func seedSpaceInDB(t *testing.T, db dal.DB, userIDs []string) {
	t.Helper()
	now := time.Now()
	space := dbo4spaceus.NewSpaceEntry(testSinglesSpaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt = now
	space.Data.CreatedBy = "seed"
	space.Data.IncreaseVersion(now, "seed")
	space.Data.UserIDs = userIDs
	if err := db.RunReadwriteTransaction(context.Background(), func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed space failed: %v", err)
	}
}

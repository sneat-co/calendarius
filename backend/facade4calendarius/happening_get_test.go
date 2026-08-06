package facade4calendarius

import (
	"context"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/dalgo/mocks/mock_dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"go.uber.org/mock/gomock"
)

// TestGetByID_PopulatesDto is the regression guard for the value-vs-pointer bug:
// GetByID must load the stored happening INTO the caller's dto. When dto was
// passed by value, dal.Get unmarshalled into a throwaway copy and the caller's
// struct stayed empty.
func TestGetByID_PopulatesDto(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewMemoryDB()
	const spaceID = coretypes.SpaceID("space1")
	const hapID = "hap1"

	seed := &dbo4calendarius.HappeningDbo{}
	seed.Type = dbo4calendarius.HappeningTypeRecurring
	seed.Kind = dbo4calendarius.HappeningKindActivity
	seed.Status = dbo4calendarius.HappeningStatusActive
	seed.Title = "Test happening"
	seed.UserIDs = []string{"user1"}
	// A record with no related items yet must carry the canonical
	// placeholder relatedIDs=['-'] rather than an empty/nil slice.
	seed.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	seed.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
		}},
	}
	seedRec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(spaceID, hapID), seed)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, seedRec)
	}); err != nil {
		t.Fatalf("seed happening: %v", err)
	}

	got := new(dbo4calendarius.HappeningDbo)
	if _, err := GetByID(ctx, db, spaceID, hapID, got); err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Kind != dbo4calendarius.HappeningKindActivity {
		t.Errorf("Kind not populated: got %q", got.Kind)
	}
	if got.Status != dbo4calendarius.HappeningStatusActive {
		t.Errorf("Status not populated: got %q", got.Status)
	}

	if _, err := GetByID(ctx, db, spaceID, "missing", new(dbo4calendarius.HappeningDbo)); !dalrecord.IsNotFound(err) {
		t.Errorf("expected not-found for missing happening, got %v", err)
	}
}

func TestGetForUpdate(t *testing.T) {
	ctx := context.Background()
	spaceID := coretypes.SpaceID("test_space")
	happeningID := "test_happening"
	dto := &dbo4calendarius.HappeningDbo{}

	ctrl := gomock.NewController(t)
	tx := mock_dal.NewMockReadwriteTransaction(ctrl)

	called := false
	tx.EXPECT().Get(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, record dalrecord.Record) error {
		called = true
		if record.Key().ID != happeningID {
			t.Errorf("expected happeningID %s, got %v", happeningID, record.Key().ID)
		}
		return nil
	})

	record, err := GetForUpdate(ctx, tx, spaceID, happeningID, dto)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !called {
		t.Error("expected Get to be called")
	}
	if record == nil {
		t.Fatal("expected record, got nil")
	}
}

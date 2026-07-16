package facade4calendarius

import (
	"context"
	"testing"

	"github.com/dal-go/dalgo/adapters/dalgo2memory"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
)

const testSysHappeningID = "sysH1"

// TestGetSystemHappeningByID_RoundTrip verifies that a system-namespace
// happening (spaceless, stored at ext/calendarius/happenings/{id} per
// sneat-specs Decision 0002) can be inserted and reloaded via the in-memory
// dalgo adapter. It checks that the key path, kind, and title survive the
// round-trip, confirming the key builder and record codec are consistent.
func TestGetSystemHappeningByID_RoundTrip(t *testing.T) {
	ctx := context.Background()
	db := dalgo2memory.NewDB()

	dto := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Thursday basketball",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"th": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Time: "18:00"},
							End:   dbo4calendarius.DateTime{Time: "19:00"},
						},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
					},
				},
			},
		},
	}

	// Verify the key shape before any DB interaction.
	wantKeyPath := "ext/calendarius/happenings/" + testSysHappeningID
	gotKeyPath := dbo4calendarius.NewSystemHappeningKey(testSysHappeningID).String()
	if gotKeyPath != wantKeyPath {
		t.Fatalf("system happening key path = %q, want %q", gotKeyPath, wantKeyPath)
	}

	// Insert via transaction.
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := InsertSystemHappening(ctx, tx, testSysHappeningID, dto)
		return err
	}); err != nil {
		t.Fatalf("insert system happening: %v", err)
	}

	// Read back in a read-only session.
	loaded, err := GetSystemHappeningByID(ctx, db, testSysHappeningID)
	if err != nil {
		t.Fatalf("GetSystemHappeningByID: %v", err)
	}

	if loaded.ID != testSysHappeningID {
		t.Errorf("loaded.ID = %q, want %q", loaded.ID, testSysHappeningID)
	}
	if loaded.Data.Kind != dbo4calendarius.HappeningKindActivity {
		t.Errorf("loaded.Data.Kind = %q, want %q", loaded.Data.Kind, dbo4calendarius.HappeningKindActivity)
	}
	if loaded.Data.Title != dto.Title {
		t.Errorf("loaded.Data.Title = %q, want %q", loaded.Data.Title, dto.Title)
	}
	if loaded.Key.String() != wantKeyPath {
		t.Errorf("loaded key path = %q, want %q", loaded.Key.String(), wantKeyPath)
	}
}

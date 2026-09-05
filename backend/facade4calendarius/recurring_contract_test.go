package facade4calendarius

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestRecurringFacadeProjectsUpdatesAndExpands(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	facade := NewRecurringFacade(db)
	dbo := &dbo4calendarius.HappeningDbo{}
	dbo.Type = dbo4calendarius.HappeningTypeRecurring
	dbo.Kind = dbo4calendarius.HappeningKindActivity
	dbo.Status = dbo4calendarius.HappeningStatusActive
	dbo.Title = "Weekly practice"
	dbo.UserIDs = []string{"user1"}
	// A record with no related items yet must carry the canonical
	// placeholder relatedIDs=['-'] rather than an empty/nil slice.
	dbo.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	// Reproduce the actual arrayValue integer representation Firestore used for
	// json.RawMessage before extension values became native Firestore values.
	dbo.Ext = map[coretypes.ExtID]any{"consumer": []any{int64('{'), int64('"'), int64('v'), int64('"'), int64(':'), int64('1'), int64('}')}}
	dbo.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
		}},
	}
	record := dalrecord.NewRecordWithData(recurringHappeningKey("spot~one", "h1"), dbo)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, record)
	}); err != nil {
		t.Fatal(err)
	}

	got, err := facade.GetRecurring(ctx, "spot~one", "h1")
	if err != nil || !got.Active || string(got.Extensions["consumer"]) != `{"v":1}` {
		t.Fatalf("GetRecurring = (%+v, %v)", got, err)
	}
	if err = facade.SetExtensionData(ctx, "spot~one", "h1", "consumer", json.RawMessage(`{"v":2}`)); err != nil {
		t.Fatal(err)
	}
	stored := new(dbo4calendarius.HappeningDbo)
	if err = db.Get(ctx, dalrecord.NewRecordWithData(recurringHappeningKey("spot~one", "h1"), stored)); err != nil {
		t.Fatal(err)
	}
	if object, ok := stored.Ext["consumer"].(map[string]any); !ok || object["v"] != float64(2) {
		t.Fatalf("extension data stored as %#v, want native object", stored.Ext["consumer"])
	}
	got, err = facade.GetRecurring(ctx, "spot~one", "h1")
	if err != nil || string(got.Extensions["consumer"]) != `{"v":2}` {
		t.Fatalf("updated GetRecurring = (%+v, %v)", got, err)
	}

	from := time.Date(2026, time.July, 20, 0, 0, 0, 0, time.UTC)
	occurrences, err := facade.ExpandOccurrences(ctx, "spot~one", "h1", "Europe/Dublin", from, from.AddDate(0, 0, 7))
	if err != nil || len(occurrences) != 1 {
		t.Fatalf("ExpandOccurrences = (%+v, %v)", occurrences, err)
	}
	if occurrences[0].Start.In(mustLocation(t, "Europe/Dublin")).Hour() != 18 {
		t.Fatalf("start = %v, want 18:00 Europe/Dublin", occurrences[0].Start)
	}

	listed, err := facade.ListActiveRecurring(ctx, string(dbo4calendarius.HappeningKindActivity))
	if err != nil || len(listed) != 1 || listed[0].ID != "h1" {
		t.Fatalf("ListActiveRecurring = (%+v, %v)", listed, err)
	}
}

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return location
}

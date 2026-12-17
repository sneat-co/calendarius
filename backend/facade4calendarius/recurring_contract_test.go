package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/strongo/strongoapp/with"
)

type failingQueryDB struct {
	dal.DB
	err error
}

func (f failingQueryDB) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	return nil, f.err
}

type failingGetDB struct {
	dal.DB
	err error
}

func (f failingGetDB) Get(ctx context.Context, record dalrecord.Record) error {
	return f.err
}

func TestRecurringFacadeProjectsUpdatesAndExpands(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	seedNamedSpace(t, ctx, db, "spot~one", "user1")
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

func TestLegacyRawMessage(t *testing.T) {
	// int values
	raw, ok := legacyRawMessage([]any{int('{'), int('}')})
	assert.True(t, ok)
	assert.Equal(t, json.RawMessage("{}"), raw)

	// int64 values
	raw, ok = legacyRawMessage([]any{int64('{'), int64('}')})
	assert.True(t, ok)
	assert.Equal(t, json.RawMessage("{}"), raw)

	// float64 integer values
	raw, ok = legacyRawMessage([]any{float64('{'), float64('}')})
	assert.True(t, ok)
	assert.Equal(t, json.RawMessage("{}"), raw)

	// float64 non-integer values
	_, ok = legacyRawMessage([]any{12.34})
	assert.False(t, ok)

	// default (unknown type)
	_, ok = legacyRawMessage([]any{"invalid"})
	assert.False(t, ok)

	// codepoint < 0
	_, ok = legacyRawMessage([]any{int64(-1)})
	assert.False(t, ok)

	// codepoint > 255
	_, ok = legacyRawMessage([]any{int64(256)})
	assert.False(t, ok)

	// invalid json
	_, ok = legacyRawMessage([]any{int64('a'), int64('b')})
	assert.False(t, ok)
}

func TestRecurringProjection_ExtensionTypes(t *testing.T) {
	dbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Status: dbo4calendarius.HappeningStatusActive,
		},
	}
	dbo.Ext = map[coretypes.ExtID]any{
		"raw":   json.RawMessage(`{"key":"raw"}`),
		"bytes": []byte(`{"key":"bytes"}`),
		"array": []any{"item1", "item2"},
		"other": map[string]any{"key": "other"},
	}

	proj := recurringProjection("space1", "h1", dbo)
	assert.Equal(t, "h1", proj.ID)
	assert.True(t, proj.Active)
	assert.JSONEq(t, `{"key":"raw"}`, string(proj.Extensions["raw"]))
	assert.JSONEq(t, `{"key":"bytes"}`, string(proj.Extensions["bytes"]))
	assert.JSONEq(t, `["item1","item2"]`, string(proj.Extensions["array"]))
	assert.JSONEq(t, `{"key":"other"}`, string(proj.Extensions["other"]))
}

func TestRecurringFacade_GetRecurring_Errors(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	facade := NewRecurringFacade(db)

	// 1. Not found
	_, err := facade.GetRecurring(ctx, "space1", "nonexistent")
	assert.Error(t, err)

	// 2. Not recurring (Single)
	singleDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeSingle,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Single",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Date: "2026-09-01", Time: "10:00"},
							End:   dbo4calendarius.DateTime{Time: "11:00"},
						},
						Repeats: dbo4calendarius.RepeatPeriodOnce,
					},
				},
			},
		},
		DatesFields: with.DatesFields{Dates: []string{"2026-09-01"}},
		WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{"user1"}},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(recurringHappeningKey("space1", "h-single"), singleDbo))
	}))

	_, err = facade.GetRecurring(ctx, "space1", "h-single")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "is not recurring")
}

func TestRecurringFacade_SetExtensionData_ErrorsAndNilExt(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	seedNamedSpace(t, ctx, db, "space1", "user1")
	facade := NewRecurringFacade(db)

	// 1. Validation failures wrap ErrInvalidRecurringRequest, before any read.
	err := facade.SetExtensionData(ctx, "space1", "h1", "ext1", json.RawMessage(`invalid-json`))
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
	assert.Contains(t, err.Error(), "must be a JSON object")
	// Only JSON objects read back exactly as written: a numeric array would
	// read back as the bytes of legacy raw-message storage.
	for _, data := range []string{`[123,125]`, `"x"`, `1`, `true`, `null`} {
		assert.ErrorIs(t, facade.SetExtensionData(ctx, "space1", "h1", "ext1", json.RawMessage(data)), calendariusmodels.ErrInvalidRecurringRequest, data)
	}
	for name, args := range map[string][3]string{
		"malformed space":     {"bad-space", "h1", "ext1"},
		"malformed happening": {"space1", "a/b", "ext1"},
		"blank extension":     {"space1", "h1", " "},
	} {
		assert.ErrorIs(t, facade.SetExtensionData(ctx, args[0], args[1], args[2], json.RawMessage(`{"v":1}`)),
			calendariusmodels.ErrInvalidRecurringRequest, name)
	}

	// 2. Not found in Get
	err = facade.SetExtensionData(ctx, "space1", "nonexistent", "ext1", json.RawMessage(`{"v":1}`))
	assert.Error(t, err)

	// 3. dbo.Ext == nil initializes map
	recDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Recurring No Ext",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Time: "10:00"},
							End:   dbo4calendarius.DateTime{Time: "11:00"},
						},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
					},
				},
			},
		},
		WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{"user1"}},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(recurringHappeningKey("space1", "h-noext"), recDbo))
	}))

	err = facade.SetExtensionData(ctx, "space1", "h-noext", "ext1", json.RawMessage(`{"v":1}`))
	require.NoError(t, err)
}

func TestRecurringFacade_ExpandOccurrences_ErrorsAndFallbacks(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()
	facade := NewRecurringFacade(db)

	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)

	// 1. Not found returns nil, nil
	occs, err := facade.ExpandOccurrences(ctx, "space1", "nonexistent", "UTC", from, to)
	assert.NoError(t, err)
	assert.Nil(t, occs)

	// 2. DB error (non-NotFound) returns nil, err
	failFacade := NewRecurringFacade(failingGetDB{DB: db, err: errors.New("simulated db failure")})
	_, err = failFacade.ExpandOccurrences(ctx, "space1", "h1", "UTC", from, to)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "simulated db failure")

	// 3. Timezone empty "" and invalid timezone fallback
	recDbo := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Recurring TZ",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"s1": {
					HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
						Timing: dbo4calendarius.Timing{
							Start: dbo4calendarius.DateTime{Time: "10:00"},
							End:   dbo4calendarius.DateTime{Time: "11:00"},
						},
						Repeats:  dbo4calendarius.RepeatPeriodWeekly,
						Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
					},
				},
			},
		},
		WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{"user1"}},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(recurringHappeningKey("space1", "h-tz"), recDbo))
	}))

	// Empty timezone -> UTC
	occs, err = facade.ExpandOccurrences(ctx, "space1", "h-tz", "", from, to)
	assert.NoError(t, err)
	assert.NotEmpty(t, occs)

	// Invalid fallback timezone -> error, never a silent UTC
	_, err = facade.ExpandOccurrences(ctx, "space1", "h-tz", "Invalid/Timezone", from, to)
	assert.ErrorIs(t, err, calendariusmodels.ErrInvalidRecurringRequest)
}

func TestRecurringFacade_ListActiveRecurring_ErrorsAndFiltering(t *testing.T) {
	ctx := context.Background()
	db := sneatcoretesting.NewInMemoryTestDB()

	// 1. Query error returns error
	failFacade := NewRecurringFacade(failingQueryDB{DB: db, err: errors.New("simulated query error")})
	_, err := failFacade.ListActiveRecurring(ctx, string(dbo4calendarius.HappeningKindActivity))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "simulated query error")

	// 2. Filtering: inactive or single or different kind
	facade := NewRecurringFacade(db)
	slot := &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "10:00"},
				End:   dbo4calendarius.DateTime{Time: "11:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
		},
	}
	hArchived := &dbo4calendarius.HappeningDbo{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusArchived,
			Title:  "Archived",
			Slots:  map[string]*dbo4calendarius.HappeningSlot{"s1": slot},
		},
		WithUserIDs: dbmodels.WithUserIDs{UserIDs: []string{"user1"}},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelatedIDs: dbo4linkage.WithRelatedIDs{RelatedIDs: []string{dbo4linkage.NoRelatedID}},
		},
	}
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(recurringHappeningKey("space1", "h-archived"), hArchived))
	}))

	list, err := facade.ListActiveRecurring(ctx, string(dbo4calendarius.HappeningKindActivity))
	assert.NoError(t, err)
	assert.Empty(t, list)
}

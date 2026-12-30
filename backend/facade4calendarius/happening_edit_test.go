package facade4calendarius

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
	"github.com/strongo/validation"
)

func TestHappeningEdit_ReviewAndAtomicSave(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	require.True(t, before.CanEdit)
	require.True(t, before.CanReschedule)
	require.Equal(t, HappeningEditSingle, before.Scope)
	require.Equal(t, "2027-01-03", before.Schedule.EndDate)

	title, summary := "Updated lunch", ""
	request := reviewedHappeningEdit(before)
	request.Title, request.Summary = &title, &summary
	request.Schedule = &HappeningEditSchedule{StartDate: "2027-01-04", StartTime: "12:15", EndDate: "2027-01-04", EndTime: "13:45"}
	preview, err := PreviewHappeningEdit(ctx, pricesTestUserID, request)
	require.NoError(t, err)
	require.Equal(t, before.Revision, preview.Revision)
	require.Equal(t, title, preview.Title)
	require.Empty(t, preview.Summary)
	require.Equal(t, *request.Schedule, *preview.Schedule)

	unwritten, err := GetHappeningEdit(ctx, pricesTestUserID, request.SpaceID, id)
	require.NoError(t, err)
	require.Equal(t, before, unwritten)

	saved, err := SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.NoError(t, err)
	require.NotEqual(t, before.Revision, saved.Revision)
	require.Equal(t, preview.Title, saved.Title)
	require.Equal(t, preview.Schedule, saved.Schedule)
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, happening.Record))
	require.Equal(t, "Existing details", happening.Data.Description)
	require.Equal(t, []string{"2027-01-04"}, happening.Data.Dates)
	require.Equal(t, "Café", happening.Data.Slots["s1"].Locations[0].Title)
	require.Equal(t, dbo4calendarius.RepeatPeriodOnce, happening.Data.Slots["s1"].Repeats)
	fresh, err := GetHappeningEdit(ctx, pricesTestUserID, request.SpaceID, id)
	require.NoError(t, err)
	require.Equal(t, saved, fresh)
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorIs(t, err, ErrHappeningEditStale)
}

func TestHappeningEdit_RejectsLegacyConcurrentUpdate(t *testing.T) {
	ctx, _, id := seedHappeningEdit(t, false)
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	request := reviewedHappeningEdit(before)
	requestedTitle, writtenSummary := "Reviewed title", "Changed after opening"
	request.Title = &requestedTitle
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, request)
	require.NoError(t, err)
	require.NoError(t, UpdateHappeningTexts(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: request.target(), Summary: &writtenSummary,
	}))
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorIs(t, err, ErrHappeningEditStale)
	fresh, err := GetHappeningEdit(ctx, pricesTestUserID, request.SpaceID, id)
	require.NoError(t, err)
	require.Equal(t, writtenSummary, fresh.Summary)
	require.Equal(t, before.Title, fresh.Title)
	request.Revision = fresh.Revision
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.NoError(t, err)
}

func TestHappeningEdit_RequiresExplicitSeriesScope(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, true)
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	require.Equal(t, HappeningEditSeries, before.Scope)
	require.Nil(t, before.Schedule)
	require.False(t, before.CanReschedule)

	request := reviewedHappeningEdit(before)
	title, description := "Whole series", ""
	request.Title, request.Description = &title, &description
	request.Scope = HappeningEditSingle
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, request)
	require.True(t, validation.IsBadRequestError(err), "%v", err)
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.True(t, validation.IsBadRequestError(err), "%v", err)

	request.Scope = HappeningEditSeries
	request.Schedule = &HappeningEditSchedule{StartDate: "2027-01-04", StartTime: "12:00", EndDate: "2027-01-04", EndTime: "13:00"}
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorIs(t, err, ErrHappeningEditUnavailable)
	request.Schedule = nil
	saved, err := SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.NoError(t, err)
	require.Equal(t, title, saved.Title)
	require.Empty(t, saved.Description)
	module := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, module.Record))
	require.Equal(t, title, module.Data.GetRecurringHappeningBrief(id).Title)
	require.Equal(t, dbo4calendarius.RepeatPeriodWeekly, module.Data.GetRecurringHappeningBrief(id).Slots["s1"].Repeats)
}

func TestHappeningEdit_RefusesUnauthorizedAndInvalidEdits(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	request := reviewedHappeningEdit(before)
	title := "Changed"
	request.Title = &title
	_, err = GetHappeningEdit(ctx, "other_user", request.SpaceID, id)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = GetHappeningEdit(ctx, pricesTestUserID, request.SpaceID, "missing")
	require.True(t, record.IsNotFound(err), "%v", err)
	_, err = SaveHappeningEdit(ctx, "other_user", request)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = SaveHappeningEdit(ctx, "", request)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = GetHappeningEdit(ctx, "", request.SpaceID, id)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = GetHappeningEdit(ctx, pricesTestUserID, request.SpaceID, "folder/event")
	require.True(t, validation.IsBadRequestError(err), "%v", err)

	blank := " "
	bad := request
	bad.Title = &blank
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, bad)
	require.True(t, validation.IsBadRequestError(err), "%v", err)
	bad = request
	bad.Schedule = &HappeningEditSchedule{StartDate: "2027-01-03", StartTime: "13:00", EndDate: "2027-01-03", EndTime: "12:00"}
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, bad)
	require.True(t, validation.IsBadRequestError(err), "%v", err)

	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, space.Record))
	space.Data.Status = dbmodels.StatusArchived
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}))
	_, err = GetHappeningEdit(ctx, pricesTestUserID, request.SpaceID, id)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
}

func seedHappeningEdit(t *testing.T, series bool) (context.Context, dal.DB, string) {
	t.Helper()
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	slot := &dbo4calendarius.HappeningSlot{
		HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Date: "2027-01-03", Time: "12:00"},
				End:   dbo4calendarius.DateTime{Time: "13:30"},
			},
			Repeats: dbo4calendarius.RepeatPeriodOnce,
		},
		Locations: []dbo4calendarius.Location{{Type: "physical", Title: "Café"}},
	}
	happeningType := dbo4calendarius.HappeningTypeSingle
	if series {
		happeningType = dbo4calendarius.HappeningTypeRecurring
		slot.Start.Date = ""
		slot.Repeats = dbo4calendarius.RepeatPeriodWeekly
		slot.Weekdays = []dbo4calendarius.WeekdayCode{dbo4calendarius.Sunday2}
	}
	created, err := CreateHappening(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening: &dbo4calendarius.HappeningBrief{
			HappeningBase: dbo4calendarius.HappeningBase{
				Type: happeningType, Kind: dbo4calendarius.HappeningKindActivity,
				Status: dbo4calendarius.HappeningStatusActive,
				Title:  "Sunday lunch", Summary: "Lunch together",
				Slots: map[string]*dbo4calendarius.HappeningSlot{"s1": slot},
			},
		},
	})
	require.NoError(t, err)
	description := "Existing details"
	require.NoError(t, UpdateHappeningTexts(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID}, HappeningID: created.ID},
		Description:      &description,
	}))
	return ctx, db, created.ID
}

func reviewedHappeningEdit(view HappeningEditView) HappeningEditRequest {
	return HappeningEditRequest{SpaceID: view.SpaceID, HappeningID: view.HappeningID, Revision: view.Revision, Scope: view.Scope}
}

func TestHappeningEdit_FailsClosedForManagedAndInactiveRecords(t *testing.T) {
	dal4calendarius.RegisterManagingExtension(testShowExt)
	for _, tc := range []struct {
		name   string
		gated  bool
		modify func(*dbo4calendarius.HappeningDbo)
	}{
		{name: "gated Space", gated: true},
		{name: "cancelled", modify: func(h *dbo4calendarius.HappeningDbo) { h.Status = dbo4calendarius.HappeningStatusCanceled }},
		{name: "source linked", modify: func(h *dbo4calendarius.HappeningDbo) {
			h.SourceLinkedDateTask = new(dbo4calendarius.SourceLinkedDateTaskDbo)
		}},
		{name: "booking", modify: func(h *dbo4calendarius.HappeningDbo) { h.Kind = dbo4calendarius.HappeningKindBooking }},
		{name: "managed show", modify: func(h *dbo4calendarius.HappeningDbo) {
			h.Ext = map[coretypes.ExtID]any{testShowExt.ID: map[string]any{"kind": dal4calendarius.ManagedShowKind}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(dbo4calendarius.HappeningDbo)
			h.Status = dbo4calendarius.HappeningStatusActive
			if tc.modify != nil {
				tc.modify(h)
			}
			view, err := happeningEditView("space1", "fixture", h, tc.gated, nil)
			require.NoError(t, err)
			require.False(t, view.CanEdit)
			require.False(t, view.CanReschedule)
			require.NotEmpty(t, view.Reason)
		})
	}
}

func TestHappeningEdit_RejectsBadRecordsAndText(t *testing.T) {
	ctx, rawDB, id := seedHappeningEdit(t, false)
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	request := reviewedHappeningEdit(before)
	injected := errors.New("synthetic database failure")
	broken := facade.WithSneatDBProvider(ctx, func(context.Context) (dal.DB, error) { return nil, injected })
	_, err = GetHappeningEdit(broken, pricesTestUserID, request.SpaceID, id)
	require.ErrorIs(t, err, injected)

	bad := request
	bad.HappeningID = "folder/event"
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, bad)
	require.True(t, validation.IsBadRequestError(err), "%v", err)
	bad.HappeningID = "missing"
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, bad)
	require.True(t, record.IsNotFound(err), "%v", err)

	oversized := strings.Repeat("x", 101)
	bad = request
	bad.Title = &oversized
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, bad)
	require.True(t, validation.IsBadRequestError(err), "%v", err)

	corrupt := editFaultDB{DB: rawDB}
	_, err = SaveHappeningEdit(facade.WithSneatDB(ctx, corrupt), pricesTestUserID, request)
	require.ErrorContains(t, err, "encode happening revision")

	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, rawDB.Get(ctx, happening.Record))
	slot := happening.Data.Slots["s1"]
	request.Schedule = &HappeningEditSchedule{StartDate: "2027-01-03", StartTime: "11:00", EndDate: "2027-01-03", EndTime: "12:00"}
	actual := slot.Locations
	slot.Locations = []dbo4calendarius.Location{{Title: "Invalid legacy location type"}}
	_, err = planHappeningEdit(before, happening.Data, request)
	require.True(t, validation.IsBadRequestError(err), "%v", err)
	slot.Locations = actual
	slot.Related = dbo4linkage.RelatedModules{dbo4calendarius.ParticipantRolesModuleID: {
		dbo4calendarius.ParticipantRolesCollectionID: {"fixture": {RolesOfItem: dbo4linkage.RelationshipRoles{dbo4calendarius.HappeningParticipantRoleHost: {}}}},
	}}
	_, err = planHappeningEdit(before, happening.Data, request)
	require.ErrorIs(t, err, facade.ErrBadRequest)
}

type editFaultDB struct{ dal.DB }

func (db editFaultDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, editFaultTx{tx})
	}, options...)
}

type editFaultTx struct{ dal.ReadwriteTransaction }

func (tx editFaultTx) Get(ctx context.Context, r record.Record) error {
	if err := tx.ReadwriteTransaction.Get(ctx, r); err != nil {
		return err
	}
	if h, ok := r.Data().(*dbo4calendarius.HappeningDbo); ok {
		h.Ext = map[coretypes.ExtID]any{"synthetic": math.NaN()}
	}
	return nil
}

func TestHappeningEdit_RejectsGatedSpaceSaveWithCurrentRevision(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	require.NoError(t, db.Get(ctx, space.Record))
	space.Data.InviteGate = "product_owner"
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}))
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	require.NotEmpty(t, before.Revision)
	require.False(t, before.CanEdit)
	request := reviewedHappeningEdit(before)
	title := "Should remain gated"
	request.Title = &title
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorIs(t, err, ErrHappeningEditUnavailable)
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	after, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestHappeningEdit_ReschedulesLegacyOvernightAndIndexesBothDates(t *testing.T) {
	ctx, db, id := seedHappeningEdit(t, false)
	rec := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, id)
	require.NoError(t, db.Get(ctx, rec.Record))
	slot := rec.Data.Slots["s1"]
	slot.Start.Time, slot.End.Time, slot.End.Date = "23:00", "01:00", ""
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rec.Record)
	}))
	before, err := GetHappeningEdit(ctx, pricesTestUserID, string(pricesTestSpaceID), id)
	require.NoError(t, err)
	require.True(t, before.CanReschedule)
	require.Equal(t, "2027-01-04", before.Schedule.EndDate)
	request := reviewedHappeningEdit(before)
	request.Schedule = &HappeningEditSchedule{StartDate: "2027-01-05", StartTime: "23:00", EndDate: "2027-01-07", EndTime: "01:00"}
	_, err = PreviewHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorContains(t, err, "two consecutive dates")
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.ErrorContains(t, err, "two consecutive dates")
	request.Schedule.EndDate = "2027-01-06"
	_, err = SaveHappeningEdit(ctx, pricesTestUserID, request)
	require.NoError(t, err)
	require.NoError(t, db.Get(ctx, rec.Record))
	require.Equal(t, []string{"2027-01-05", "2027-01-06"}, rec.Data.Dates)
}

func TestHappeningEdit_ExplainsReadOnlySchedules(t *testing.T) {
	h := new(dbo4calendarius.HappeningDbo)
	h.Type, h.Status = dbo4calendarius.HappeningTypeSingle, dbo4calendarius.HappeningStatusActive
	slot := &dbo4calendarius.HappeningSlot{}
	slot.Repeats = dbo4calendarius.RepeatPeriodOnce
	slot.Start = dbo4calendarius.DateTime{Date: "2027-01-03", Time: "12:00"}
	for _, tc := range []struct {
		name   string
		modify func()
		want   string
	}{
		{"missing slot", func() { h.Slots = nil }, "complete start and end"},
		{"multiple slots", func() { h.Slots = map[string]*dbo4calendarius.HappeningSlot{"s1": slot, "s2": slot} }, "multiple time slots"},
		{"incomplete", func() { h.Slots = map[string]*dbo4calendarius.HappeningSlot{"s1": slot} }, "Change date or time"},
		{"equal times", func() { slot.End = slot.Start }, "Change date or time"},
		{"overnight with offset", func() { slot.TimeZone = "Europe/Dublin"; slot.End.Time = "10:00" }, "time zone"},
		{"priced", func() { h.Prices = []*dbo4calendarius.HappeningPrice{{}} }, "priced happening"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.modify()
			view, err := happeningEditView("space1", "fixture", h, false, nil)
			require.NoError(t, err)
			require.True(t, view.CanEdit)
			require.False(t, view.CanReschedule)
			require.Contains(t, view.RescheduleReason, tc.want)
		})
	}
}

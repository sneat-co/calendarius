package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
)

func TestSingleCalendarEventContractMovesBetweenReferenceAndDay(t *testing.T) {
	ctx := context.Background()
	h := newEventEdgeHarness(t)
	first, last, shortEnd := "2027-02-01", "2027-03-01", "2027-02-02"
	create := calendariusmodels.CreateEventHappeningRequest{
		RequestID: "calendar-long",
		Spec: calendariusmodels.EventHappeningSpec{
			Title: "A long event", Date: first, Time: "23:00", TimeZone: "UTC", UTCOffset: "+00:00",
			EndDate: last, EndTime: "01:00", EndUTCOffset: "+00:00",
		},
	}
	f := NewEventHappeningsFacade(h.db)
	result, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, create)
	require.NoError(t, err)
	id := result.Event.ID
	getSpace := func() *dbo4calendarius.CalendariusSpaceDbo {
		space := dal4calendarius.NewCalendariusSpaceEntry(providerPrimarySpace)
		require.NoError(t, h.db.Get(ctx, space.Record))
		return space.Data
	}
	require.Equal(t, dbo4calendarius.SingleCalendarRef{DateMin: new(first), DateMax: new(last)}, getSpace().SingleRefs[id])
	updated, err := f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, id, calendariusmodels.UpdateEventHappeningRequest{
		RequestID: "calendar-shorten", ExpectedVersion: result.Event.Version, EndDate: &shortEnd,
	})
	require.NoError(t, err)
	require.NotContains(t, getSpace().SingleRefs, id)
	for _, date := range []string{first, shortEnd} {
		day := dbo4calendarius.NewCalendarDayEntry(providerPrimarySpace, date)
		require.NoError(t, h.db.Get(ctx, day.Record))
		require.Contains(t, day.Data.Singles, id)
	}
	_, err = f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, id, calendariusmodels.UpdateEventHappeningRequest{
		RequestID: "calendar-lengthen", ExpectedVersion: updated.Event.Version, EndDate: &last,
	})
	require.NoError(t, err)
	require.Equal(t, dbo4calendarius.SingleCalendarRef{DateMin: new(first), DateMax: new(last)}, getSpace().SingleRefs[id])
	for _, date := range []string{first, shortEnd} {
		day := dbo4calendarius.NewCalendarDayEntry(providerPrimarySpace, date)
		require.NoError(t, h.db.Get(ctx, day.Record))
		require.NotContains(t, day.Data.Singles, id)
	}
}

func TestSingleCalendarFirestoreWireFields(t *testing.T) {
	dbo := &dbo4calendarius.HappeningDbo{
		Description: "private details",
		HappeningBase: dbo4calendarius.HappeningBase{
			Type: dbo4calendarius.HappeningTypeSingle, Kind: dbo4calendarius.HappeningKindEvent, Status: dbo4calendarius.HappeningStatusCanceled,
			Title: "Day summary", Summary: "private summary",
			Slots: map[string]*dbo4calendarius.HappeningSlot{"once": {
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2027-03-28", Time: "09:00"}, End: dbo4calendarius.DateTime{Time: "10:00"}, TimeZone: "Europe/Dublin", UTCOffset: "+01:00", EndUTCOffset: "+01:00"},
					Repeats: dbo4calendarius.RepeatPeriodOnce,
				},
				Locations: []dbo4calendarius.Location{{Type: "physical", Title: "private address"}},
			}},
		},
	}
	brief := dbo4calendarius.ProjectSingleCalendar(providerPrimarySpace, dbo).Days["2027-03-28"]
	require.NotNil(t, brief)
	fieldPaths := newFirestoreFieldPaths(t)
	require.ElementsMatch(t, []string{
		"singles", "singles.e", "singles.e.type", "singles.e.kind", "singles.e.status", "singles.e.title", "singles.e.slots", "singles.e.contactIDs",
		"singles.e.slots.once", "singles.e.slots.once.start", "singles.e.slots.once.start.date", "singles.e.slots.once.start.time",
		"singles.e.slots.once.end", "singles.e.slots.once.end.time", "singles.e.slots.once.repeats", "singles.e.slots.once.timeZone",
		"singles.e.slots.once.utcOffset", "singles.e.slots.once.endUTCOffset",
	}, fieldPaths(dbo4calendarius.CalendarDayDbo{Singles: map[string]*dbo4calendarius.SingleCalendarBrief{"e": brief}}))
	require.ElementsMatch(t, []string{"singleRefs", "singleRefs.u", "singleRefs.long", "singleRefs.long.dateMin", "singleRefs.long.dateMax"},
		fieldPaths(dbo4calendarius.CalendariusSpaceDbo{SingleRefs: map[string]dbo4calendarius.SingleCalendarRef{
			"u": {}, "long": {DateMin: new("2027-01-01"), DateMax: new("2027-01-10")},
		}}))
}

type failedCalendarDayTx struct {
	dal.ReadwriteTransaction
	readErr, writeErr error
}

func (tx *failedCalendarDayTx) GetMulti(ctx context.Context, records []record.Record) error {
	if tx.readErr != nil {
		for _, r := range records {
			if r.Key().Collection() == dbo4calendarius.DaysCollection {
				return tx.readErr
			}
		}
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

func (tx *failedCalendarDayTx) Insert(ctx context.Context, r record.Record, opts ...dal.InsertOption) error {
	if tx.writeErr != nil && r.Key().Collection() == dbo4calendarius.DaysCollection {
		return tx.writeErr
	}
	return tx.ReadwriteTransaction.Insert(ctx, r, opts...)
}

func TestSingleCalendarEventContractRollsBackOnDayReadFailure(t *testing.T) {
	ctx := context.Background()
	h := newEventEdgeHarness(t)
	fault := errors.New("day read failed")
	failing := NewEventHappeningsFacade(eventEdgeMockDB{DB: h.db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
		return &failedCalendarDayTx{ReadwriteTransaction: tx, readErr: fault}
	}})
	create := calendariusmodels.CreateEventHappeningRequest{
		RequestID: "calendar-fault",
		Spec:      calendariusmodels.EventHappeningSpec{Title: "Created when the day is available", Date: "2027-02-01"},
	}
	_, err := failing.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, create)
	require.ErrorIs(t, err, fault)
	f := NewEventHappeningsFacade(h.db)
	created, err := f.CreateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, create)
	require.NoError(t, err)
	title := "Changed when the day is available"
	patch := calendariusmodels.UpdateEventHappeningRequest{RequestID: "calendar-update-fault", ExpectedVersion: created.Event.Version, Title: &title}
	_, err = failing.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, created.Event.ID, patch)
	require.ErrorIs(t, err, fault)
	_, err = f.UpdateEventHappening(ctx, providerPrimaryUser, providerPrimarySpace, created.Event.ID, patch)
	require.NoError(t, err)
}

func TestSourceDateTaskDoesNotCommitWhenItsDayIsUnavailable(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	request := linkedDateTaskRequest("calendar-fault", "2027-02-01", 0, calendariusmodels.SourceLinkedDateTaskActive)
	fault := errors.New("day unavailable")
	provider := NewSourceLinkedDateTaskProvider()
	for _, onRead := range []bool{true, false} {
		err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			failing := &failedCalendarDayTx{ReadwriteTransaction: tx}
			if onRead {
				failing.readErr = fault
			} else {
				failing.writeErr = fault
			}
			plan, err := provider.PlanSourceLinkedDateTask(ctx, failing, pricesTestUserID, request)
			if err != nil {
				return err
			}
			return plan.Apply(ctx, failing)
		})
		require.ErrorIs(t, err, fault)
	}
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		plan, err := provider.PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, request)
		if err != nil {
			return err
		}
		return plan.Apply(ctx, tx)
	})
	require.NoError(t, err)
}

func TestManagedShowContactProjectionPreparationRequiresDay(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	fault := errors.New("day read failed")
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		observed := &failedCalendarDayTx{ReadwriteTransaction: tx, readErr: fault}
		_, err := port.PrepareShowStaffRoleInTx(ctx, observed, testShowRef, pricesTestUserID, readerMember, "follow-upper")
		require.ErrorIs(t, err, fault)
		_, err = port.PrepareShowCallerInTx(ctx, observed, testShowRef, pricesTestUserID, outsiderUser)
		require.ErrorIs(t, err, fault)
		return nil
	}))
}

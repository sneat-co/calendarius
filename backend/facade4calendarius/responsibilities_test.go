package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

func TestScheduledResponsibilityPersistsGenericHappeningFieldsAndRejectsCrossSpaceRefs(t *testing.T) {
	ctx, db, f := newResponsibilityFacade(t)
	linked := calendariusmodels.CreateScheduledResponsibilityRequest{
		RequestID: "linked-cleaning",
		Spec:      responsibilitySpec(),
		HappeningFields: &calendariusmodels.ResponsibilityHappeningFields{
			Ext:     map[string]json.RawMessage{"listus": json.RawMessage(`{"listTemplate":{"sourceListID":"do!regular","destinationListID":"do!tasks"}}`)},
			Related: json.RawMessage(`{"listus":{"lists":{"do!regular":{},"do!tasks":{}}}}`),
		},
	}
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), linked)
	if err != nil {
		t.Fatal(err)
	}
	dbo := new(dbo4calendarius.HappeningDbo)
	if err = db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(responsibilityTestSpace, created.Responsibility.ID), dbo)); err != nil {
		t.Fatal(err)
	}
	ext, ok := dbo.Ext["listus"].(map[string]any)
	if !ok || ext["listTemplate"].(map[string]any)["sourceListID"] != "do!regular" || len(dbo.Related["listus"]["lists"]) != 2 {
		t.Fatalf("happening composition not persisted as an object: ext=%#v related=%+v", dbo.Ext["listus"], dbo.Related)
	}
	if dbo.Responsibility == nil || dbo.Slots[responsibilitySlotID] == nil {
		t.Fatal("generic happening fields overwrote reserved responsibility schedule")
	}

	foreign := linked
	foreign.RequestID = "foreign-link"
	foreign.HappeningFields = &calendariusmodels.ResponsibilityHappeningFields{Related: json.RawMessage(`{"listus":{"lists":{"do!regular@another_home":{}}}}`)}
	if _, err = f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), foreign); !errors.Is(err, contract4calendarius.ErrResponsibilityInvalid) {
		t.Fatalf("cross-Space related ref error=%v", err)
	}
}

const responsibilityTestSpace = coretypes.SpaceID("shared_home")

func seedResponsibilityHousehold(t *testing.T, ctx context.Context, db dal.DB, users ...string) {
	t.Helper()
	space := dbo4spaceus.NewSpaceEntry(responsibilityTestSpace)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Status = dbmodels.StatusActive
	space.Data.CountryID = "IE"
	space.Data.UserIDs = append([]string(nil), users...)
	space.Data.CreatedAt = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	space.Data.CreatedBy = users[0]
	space.Data.IncreaseVersion(space.Data.CreatedAt, users[0])
	contacts := new(contactusSpaceProjection)
	contacts.Contacts = make(map[string]*briefs4contactus.ContactBrief, len(users))
	for i, userID := range users {
		contactID := string(rune('a' + i))
		brief := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: contactID}
		brief.UserID = userID
		brief.Roles = []string{const4contactus.SpaceMemberRoleMember}
		contacts.Contacts[contactID] = brief
	}
	contactRecord := dalrecord.NewRecordWithData(coretypes.NewSpaceModuleKey(responsibilityTestSpace, const4contactus.ExtensionID), contacts)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, space.Record); err != nil {
			return err
		}
		return tx.Set(ctx, contactRecord)
	}); err != nil {
		t.Fatal(err)
	}
}

func responsibilitySpec() calendariusmodels.ScheduledResponsibilitySpec {
	return calendariusmodels.ScheduledResponsibilitySpec{
		Title: "Bathroom cleaning", TimeZone: "Europe/Dublin", FirstDate: "2026-09-07", Weekday: "mo", StartTime: "18:00",
		Assignment: calendariusmodels.ResponsibilityAssignmentPolicy{Mode: calendariusmodels.ResponsibilityAssignmentRotating, RosterContactIDs: []string{"a", "b", "c"}},
	}
}

func newResponsibilityFacade(t *testing.T) (context.Context, dal.DB, *ScheduledResponsibilitiesFacade) {
	t.Helper()
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedResponsibilityHousehold(t, ctx, db, "alice", "bob", "charlie")
	return ctx, db, NewScheduledResponsibilitiesFacade(db)
}

func TestScheduledResponsibilityAssignmentDependsOnScheduledOccurrenceNotQueryWindow(t *testing.T) {
	ctx, _, f := newResponsibilityFacade(t)
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "create-cleaning", Spec: responsibilitySpec()})
	if err != nil {
		t.Fatal(err)
	}
	wide, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(wide) != 4 {
		t.Fatalf("wide occurrences = (%+v, %v)", wide, err)
	}
	narrow, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC))
	if err != nil || len(narrow) != 1 {
		t.Fatalf("narrow occurrences = (%+v, %v)", narrow, err)
	}
	if narrow[0].Ref.Key() != wide[2].Ref.Key() || narrow[0].AssignedContactID != "c" || wide[3].AssignedContactID != "a" {
		t.Fatalf("assignment changed with window: wide=%+v narrow=%+v", wide, narrow)
	}
}

func TestScheduledResponsibilityCompletionIsSingleAndLateCompletionDoesNotShiftRotation(t *testing.T) {
	ctx, _, f := newResponsibilityFacade(t)
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "create-completion", Spec: responsibilitySpec()})
	if err != nil {
		t.Fatal(err)
	}
	occurrences, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC))
	if err != nil || len(occurrences) != 2 {
		t.Fatalf("occurrences = (%+v, %v)", occurrences, err)
	}
	requests := []calendariusmodels.CompleteResponsibilityOccurrenceRequest{
		{RequestID: "alice-completes", Ref: occurrences[0].Ref},
		{RequestID: "bob-retries-same-occurrence", Ref: occurrences[0].Ref},
	}
	results := make([]calendariusmodels.ResponsibilityCompletionMutation, len(requests))
	errs := make([]error, len(requests))
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			userID := []string{"alice", "bob"}[i]
			results[i], errs[i] = f.CompleteResponsibilityOccurrence(ctx, userID, string(responsibilityTestSpace), requests[i])
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("completion %d: %v", i, err)
		}
	}
	if results[0].Completion.CompletedBy != results[1].Completion.CompletedBy || results[0].Completion.OccurrenceKey != results[1].Completion.OccurrenceKey {
		t.Fatalf("concurrent completion produced different history: %+v %+v", results[0], results[1])
	}
	replay, err := f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), requests[0])
	if err != nil || replay.Disposition != calendariusmodels.ResponsibilityReused || replay.Completion.CompletedAt != results[0].Completion.CompletedAt {
		t.Fatalf("retry = (%+v, %v)", replay, err)
	}
	after, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	if err != nil || len(after) != 1 || after[0].AssignedContactID != "b" {
		t.Fatalf("late completion shifted scheduled turn: (%+v, %v)", after, err)
	}
}

func TestScheduledResponsibilityDepartedAssigneeNeedsReassignmentAndCannotBeCompleted(t *testing.T) {
	ctx, db, f := newResponsibilityFacade(t)
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "create-departure", Spec: responsibilitySpec()})
	if err != nil {
		t.Fatal(err)
	}
	space := dbo4spaceus.NewSpaceEntry(responsibilityTestSpace)
	if err = db.Get(ctx, space.Record); err != nil {
		t.Fatal(err)
	}
	space.Data.UserIDs = []string{"alice", "charlie"}
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }); err != nil {
		t.Fatal(err)
	}
	occurrences, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	if err != nil || len(occurrences) != 1 || occurrences[0].AssignedContactID != "b" || !occurrences[0].NeedsReassignment {
		t.Fatalf("departed assignment = (%+v, %v)", occurrences, err)
	}
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{RequestID: "complete-departed", Ref: occurrences[0].Ref})
	if !errors.Is(err, contract4calendarius.ErrResponsibilityInvalid) {
		t.Fatalf("departed assignee completion error = %v", err)
	}
}

func TestScheduledResponsibilityCompletionUsesCanonicalCalendariusSchedule(t *testing.T) {
	ctx, db, f := newResponsibilityFacade(t)
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "create-canonical", Spec: responsibilitySpec()})
	if err != nil {
		t.Fatal(err)
	}
	occurrences, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || len(occurrences) != 1 {
		t.Fatalf("initial occurrence = (%+v, %v)", occurrences, err)
	}
	oldRef := occurrences[0].Ref
	happening := new(dbo4calendarius.HappeningDbo)
	record := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(responsibilityTestSpace, created.Responsibility.ID), happening)
	if err = db.Get(ctx, record); err != nil {
		t.Fatal(err)
	}
	happening.Slots[responsibilitySlotID].Start.Time = "20:00"
	happening.Slots[responsibilitySlotID].End.Time = "21:00"
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, record) }); err != nil {
		t.Fatal(err)
	}
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{RequestID: "stale-ref", Ref: oldRef})
	if !errors.Is(err, contract4calendarius.ErrResponsibilityInvalid) {
		t.Fatalf("stale generic schedule reference accepted: %v", err)
	}
	updated, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID,
		time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || len(updated) != 1 || updated[0].Ref.Start.Hour() != 20 || updated[0].AssignedContactID != "a" {
		t.Fatalf("updated canonical occurrence = (%+v, %v)", updated, err)
	}
	happening.Adjustments.Slots = map[string]*dbo4calendarius.SlotAdjustment{responsibilitySlotID: {
		Adjustment:   &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Timing: dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Date: "2026-09-07"}}}},
		Cancellation: &dbo4calendarius.Cancellation{At: time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC), By: dbmodels.ByUser{UID: "alice"}},
	}}
	if err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, record) }); err != nil {
		t.Fatal(err)
	}
	_, err = f.CompleteResponsibilityOccurrence(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CompleteResponsibilityOccurrenceRequest{RequestID: "cancelled-ref", Ref: updated[0].Ref})
	if !errors.Is(err, contract4calendarius.ErrResponsibilityInvalid) {
		t.Fatalf("cancelled occurrence accepted: %v", err)
	}
}

func TestScheduledResponsibilityRefusesNonMemberMutation(t *testing.T) {
	ctx, _, f := newResponsibilityFacade(t)
	_, err := f.CreateScheduledResponsibility(ctx, "outsider", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "outsider-create", Spec: responsibilitySpec()})
	if !errors.Is(err, contract4calendarius.ErrResponsibilityUnauthorized) && !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("non-member error = %v", err)
	}
}

func TestScheduledResponsibilityOccurrencesRefuseNonMember(t *testing.T) {
	ctx, _, f := newResponsibilityFacade(t)
	created, err := f.CreateScheduledResponsibility(ctx, "alice", string(responsibilityTestSpace), calendariusmodels.CreateScheduledResponsibilityRequest{RequestID: "create-private", Spec: responsibilitySpec()})
	if err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	member, err := f.ListResponsibilityOccurrences(ctx, "alice", string(responsibilityTestSpace), created.Responsibility.ID, from, to)
	if err != nil || len(member) != 4 {
		t.Fatalf("member occurrences = (%+v, %v)", member, err)
	}
	for _, tt := range []struct{ name, userID, spaceID, happeningID string }{
		{"outsider", "outsider", string(responsibilityTestSpace), created.Responsibility.ID},
		// A non-member must not learn whether a happening or a Space exists.
		{"outsider, missing happening", "outsider", string(responsibilityTestSpace), "missing"},
		{"outsider, missing space", "outsider", "no_such_space", created.Responsibility.ID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.ListResponsibilityOccurrences(ctx, tt.userID, tt.spaceID, tt.happeningID, from, to)
			if !errors.Is(err, contract4calendarius.ErrResponsibilityUnauthorized) {
				t.Errorf("error = %v, want ErrResponsibilityUnauthorized", err)
			}
			if len(got) != 0 {
				t.Errorf("returned %d occurrences to a non-member", len(got))
			}
		})
	}
}

func TestResponsibilityOccurrenceExpansionHonoursFirstDate(t *testing.T) {
	slot := &dbo4calendarius.HappeningSlot{HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
		Timing:  dbo4calendarius.Timing{Start: dbo4calendarius.DateTime{Time: "18:00"}, End: dbo4calendarius.DateTime{Time: "19:00"}},
		Repeats: dbo4calendarius.RepeatPeriodWeekly, Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Monday2},
	}}
	slot.Start.Date = "2026-09-07"
	got := dbo4calendarius.Occurrences(map[string]*dbo4calendarius.HappeningSlot{"weekly": slot}, nil,
		time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC), time.UTC)
	if len(got) != 1 || got[0].Start.Format(time.DateOnly) != "2026-09-07" {
		t.Fatalf("occurrences before recurrence anchor were emitted: %+v", got)
	}
}

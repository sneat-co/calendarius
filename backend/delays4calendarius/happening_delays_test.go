package delays4calendarius

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/delaying"
)

type mockDelayer struct {
	delaying.Delayer
	enqueued bool
}

func (m *mockDelayer) EnqueueWork(_ context.Context, params delaying.Params, args ...any) error {
	_, _ = params, args
	m.enqueued = true
	return nil
}

func TestDelayUpdateHappeningBrief(t *testing.T) {
	mock := &mockDelayer{}
	InitDelaying(func(key string, i any) delaying.Delayer {
		return mock
	})

	err := DelayUpdateHappeningBrief(context.Background(), "user1", "space1", "happening1")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !mock.enqueued {
		t.Error("expected work to be enqueued")
	}
}

// TestDelayedUpdateHappeningBriefKeepsTags is the participant-wipe REGRESSION
// guard for the delayed brief worker (the class of defect fixed in v0.6.14).
//
// This worker REPLACES the whole recurring brief from the happening record, so
// any brief field its projection forgets is silently ERASED — nothing errors,
// the data is simply gone the next time anything touches the happening. Tags
// were the newest such field, so this test seeds a happening carrying tags and
// participants, runs the worker, and asserts BOTH survive.
func TestDelayedUpdateHappeningBriefKeepsTags(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())

	const (
		spaceID     = coretypes.SpaceID("space1")
		userID      = "user1"
		happeningID = "hap1"
		contactID   = "teachercontact"
	)

	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Thursday guitar"
	happening.Tags = []string{"guitar"}
	happening.UserIDs = []string{userID}
	happening.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	happening.Related = dbo4linkage.RelatedModules{
		"contactus": dbo4linkage.RelatedCollections{
			"contacts": dbo4linkage.RelatedItems{
				contactID: {RolesOfItem: dbo4linkage.RelationshipRoles{
					dbo4calendarius.HappeningParticipantRoleTeacher: &dbo4linkage.RelationshipRole{},
				}},
			},
		},
	}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "16:00"},
				End:   dbo4calendarius.DateTime{Time: "17:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
		}},
	}

	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = userID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{userID}

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	// The stored brief is deliberately STALE: no tags, no participants. The
	// worker must rebuild it from the record, tags included.
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
		happeningID: {HappeningBase: happening.HappeningBase},
	}

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, space.Record); err != nil {
			return err
		}
		if err := tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), moduleDbo)); err != nil {
			return err
		}
		return tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(spaceID, happeningID), happening))
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if err := delayedUpdateHappeningBrief(ctx, userID, spaceID, happeningID); err != nil {
		t.Fatalf("delayedUpdateHappeningBrief: %v", err)
	}

	readBack := new(dbo4calendarius.CalendariusSpaceDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), readBack)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read space module record: %v", err)
	}
	brief := readBack.GetRecurringHappeningBrief(happeningID)
	if brief == nil {
		t.Fatal("the worker removed the brief for an existing happening")
	}
	if !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("the delayed brief worker dropped the tags: got %v, want [guitar]", brief.Tags)
	}
	// The participant is the field this bug class is named after; assert it too
	// so this test guards the whole projection, not just its newest member.
	if item := brief.Related["contactus"]["contacts"][contactID]; item == nil {
		t.Error("the delayed brief worker dropped the participants")
	} else if _, ok := item.RolesOfItem[dbo4calendarius.HappeningParticipantRoleTeacher]; !ok {
		t.Errorf("the delayed brief worker dropped the participant's role: %v", item.RolesOfItem)
	}
}

func TestDelayedUpdateHappeningBrief_NilRecurringHappenings(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	const (
		spaceID     = coretypes.SpaceID("space_nil")
		userID      = "user_nil"
		happeningID = "hap_nil"
	)

	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Music Lesson"
	happening.UserIDs = []string{userID}
	happening.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "16:00"},
				End:   dbo4calendarius.DateTime{Time: "17:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
		}},
	}
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = userID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{userID}

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	// RecurringHappenings is nil

	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, space.Record); err != nil {
			return err
		}
		if err := tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), moduleDbo)); err != nil {
			return err
		}
		return tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4calendarius.NewHappeningKey(spaceID, happeningID), happening))
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if err := delayedUpdateHappeningBrief(ctx, userID, spaceID, happeningID); err != nil {
		t.Fatalf("delayedUpdateHappeningBrief: %v", err)
	}
}

func TestDelayedUpdateHappeningBrief_DeleteNonExistentHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	const (
		spaceID     = coretypes.SpaceID("space_del")
		userID      = "user_del"
		happeningID = "hap_del"
	)

	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = userID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{userID}

	brief := &dbo4calendarius.CalendarHappeningBrief{}
	brief.Type = dbo4calendarius.HappeningTypeRecurring
	brief.Kind = dbo4calendarius.HappeningKindActivity
	brief.Status = dbo4calendarius.HappeningStatusActive
	brief.Title = "Deleted Happening"
	brief.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "16:00"},
				End:   dbo4calendarius.DateTime{Time: "17:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
		}},
	}

	moduleDbo := &dbo4calendarius.CalendariusSpaceDbo{
		RecurringHappenings: map[string]*dbo4calendarius.CalendarHappeningBrief{
			happeningID: brief,
		},
	}

	// Do NOT seed the happening record, so it does not exist
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, space.Record); err != nil {
			return err
		}
		return tx.Set(ctx, dalrecord.NewRecordWithData(
			dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), moduleDbo))
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if err := delayedUpdateHappeningBrief(ctx, userID, spaceID, happeningID); err != nil {
		t.Fatalf("delayedUpdateHappeningBrief: %v", err)
	}

	readBack := new(dbo4calendarius.CalendariusSpaceDbo)
	rec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(spaceID, const4calendarius.ExtensionID), readBack)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read space module record: %v", err)
	}
	if brief := readBack.GetRecurringHappeningBrief(happeningID); brief != nil {
		t.Error("expected brief to be deleted for non-existent happening")
	}
}

type failSecondGetMultiTx struct {
	dal.ReadwriteTransaction
	callCount int
}

func (t *failSecondGetMultiTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	t.callCount++
	if t.callCount > 1 {
		return errors.New("simulated GetRecords failure")
	}
	return t.ReadwriteTransaction.GetMulti(ctx, records)
}

type errorOnGetMultiDB struct {
	dal.DB
}

func (d *errorOnGetMultiDB) RunReadwriteTransaction(ctx context.Context, f func(ctx context.Context, tx dal.ReadwriteTransaction) error, options ...dal.TransactionOption) error {
	return d.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return f(ctx, &failSecondGetMultiTx{ReadwriteTransaction: tx})
	}, options...)
}

func TestDelayedUpdateHappeningBrief_GetRecordsError(t *testing.T) {
	ctx, rawDb := sneatcoretesting.ContextWithMemoryDB(context.Background())
	const (
		spaceID     = coretypes.SpaceID("space_err")
		userID      = "user_err"
		happeningID = "hap_err"
	)

	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.CreatedAt = time.Now()
	space.Data.CreatedBy = userID
	space.Data.IncreaseVersion(space.Data.CreatedAt, space.Data.CreatedBy)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.CountryID = "IE"
	space.Data.Status = dbmodels.StatusActive
	space.Data.UserIDs = []string{userID}

	if err := rawDb.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, space.Record)
	}); err != nil {
		t.Fatalf("seed space: %v", err)
	}

	errDb := &errorOnGetMultiDB{DB: rawDb}
	ctxWithErrDb := facade.WithSneatDB(ctx, errDb)

	err := delayedUpdateHappeningBrief(ctxWithErrDb, userID, spaceID, happeningID)
	if err == nil {
		t.Fatal("expected error from GetRecords")
	}
}

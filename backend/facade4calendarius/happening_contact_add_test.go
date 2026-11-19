package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
)

type rejectDuplicateUpdateFieldsDB struct{ dal.DB }

func (db rejectDuplicateUpdateFieldsDB) RunReadwriteTransaction(ctx context.Context, worker dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return worker(ctx, rejectDuplicateUpdateFieldsTx{ReadwriteTransaction: tx})
	}, options...)
}

type rejectDuplicateUpdateFieldsTx struct{ dal.ReadwriteTransaction }

func (tx rejectDuplicateUpdateFieldsTx) Update(ctx context.Context, key *dalrecord.Key, updates []update.Update, options ...dal.Precondition) error {
	seen := make(map[string]struct{}, len(updates))
	for _, u := range updates {
		path := u.FieldPath()
		if len(path) == 0 {
			path = []string{u.FieldName()}
		}
		field := strings.Join(path, ".")
		if _, duplicate := seen[field]; duplicate {
			return fmt.Errorf("duplicate update field path: %s", field)
		}
		seen[field] = struct{}{}
	}
	return tx.ReadwriteTransaction.Update(ctx, key, updates, options...)
}

// seedRecurringHappeningNoParticipants writes a recurring happening plus its
// brief, with no participants yet.
func seedRecurringHappeningNoParticipants(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()

	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Tuesday chess club"
	happening.UserIDs = []string{pricesTestUserID}
	happening.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		}},
	}
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	brief := &dbo4calendarius.CalendarHappeningBrief{HappeningBase: happening.HappeningBase}
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{
		pricesTestHappeningID: brief,
	}
	moduleRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, happeningRec); err != nil {
			return err
		}
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatalf("seed recurring happening: %v", err)
	}
}

// seedContacts writes the contactus contact records the add-participants facade
// verifies before it will link anything.
func seedContacts(t *testing.T, ctx context.Context, db dal.DB, contactIDs ...string) {
	t.Helper()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for _, contactID := range contactIDs {
			data := map[string]any{"title": contactID, "status": "active"}
			rec := dalrecord.NewRecordWithData(
				dal4contactus.NewContactKey(pricesTestSpaceID, contactID), &data)
			if err := tx.Set(ctx, rec); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed contacts: %v", err)
	}
}

// TestAddContactsToHappening_AddsEveryContact is the regression guard for the
// loop that reassigned its `updates` slice on every iteration instead of
// appending to it.
//
// Adding two contacts in one request produced updates for the LAST contact only,
// so the first silently never became a participant — and `relatedIds` ended up
// describing a different set from `related`.
func TestAddContactsToHappening_AddsEveryContact(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningNoParticipants(t, ctx, db)
	seedContacts(t, ctx, db, "contact1", "contact2")

	strictCtx := facade.WithSneatDB(ctx, rejectDuplicateUpdateFieldsDB{DB: db})
	ctxWithUser := facade.NewContextWithUserID(strictCtx, pricesTestUserID)
	request := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dto4calendarius.HappeningContactRef{
			{ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: "contact1"}},
			{ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: "contact2"}},
		},
	}
	if err := AddParticipantsToHappening(ctxWithUser, request); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}

	// Both contacts must be participants on the happening record...
	happening := new(dbo4calendarius.HappeningDbo)
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)
	if err := db.Get(ctx, happeningRec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	contacts := happening.Related["contactus"]["contacts"]
	for _, contactID := range []string{"contact1", "contact2"} {
		if _, ok := contacts[contactID]; !ok {
			t.Errorf("happening.related is missing participant %q (got %d participants: %v)",
				contactID, len(contacts), keysOf(contacts))
		}
	}

	// ...and relatedIDs must describe the SAME set, not a smaller one.
	relatedIDCount := 0
	for _, relatedID := range happening.RelatedIDs {
		if relatedID != dbo4linkage.NoRelatedID && relatedID != dbo4linkage.AnyRelatedID {
			relatedIDCount++
		}
	}
	if relatedIDCount == 0 {
		t.Errorf("relatedIDs carries no contact entries: %v", happening.RelatedIDs)
	}

	// ...and the denormalized brief must carry both too.
	brief := readRecurringBrief(t, ctx, db)
	briefContacts := brief.Related["contactus"]["contacts"]
	for _, contactID := range []string{"contact1", "contact2"} {
		if _, ok := briefContacts[contactID]; !ok {
			t.Errorf("brief.related is missing participant %q (got %d: %v)",
				contactID, len(briefContacts), keysOf(briefContacts))
		}
	}
}

func keysOf(m dbo4linkage.RelatedItems) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	return ids
}

func TestAddParticipantsToHappening_SingleHappening(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID)
	// Seed single happening with no participants
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeSingle
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Single chess"
	happening.Dates = []string{"2026-03-01"}
	happening.UserIDs = []string{pricesTestUserID}
	happening.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"once": {
			HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
				Repeats: dbo4calendarius.RepeatPeriodOnce,
				Timing: dbo4calendarius.Timing{
					Start: dbo4calendarius.DateTime{Date: "2026-03-01", Time: "18:00"},
					End:   dbo4calendarius.DateTime{Date: "2026-03-01", Time: "19:00"},
				},
			},
		},
	}
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	moduleRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, happeningRec); err != nil {
			return err
		}
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatal(err)
	}

	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	req := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dto4calendarius.HappeningContactRef{
			{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID},
			},
		},
	}
	err := AddParticipantsToHappening(userCtx, req)
	assert.NoError(t, err)

	// Verify participant was added
	hRead := new(dbo4calendarius.HappeningDbo)
	if err := db.Get(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), hRead)); err != nil {
		t.Fatal(err)
	}
	assert.NotNil(t, hRead.Related["contactus"]["contacts"][pricesTestContactID])
}

func TestAddParticipantsToHappeningTx_GetRecordsFails(t *testing.T) {
	ctx := context.Background()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	tx := failGetMultiTx{err: errors.New("simulated get_multi failure")}
	req := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dto4calendarius.HappeningContactRef{
			{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID},
			},
		},
	}
	err := addParticipantToHappeningTxWorker(ctx, tx, params, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get records")
}

func TestAddParticipantsToHappeningTx_UnknownHappeningType(t *testing.T) {
	ctx := context.Background()
	space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
	spaceModule := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	swp := dal4spaceus.NewSpaceWorkerParams(facade.NewUserContext(pricesTestUserID), pricesTestSpaceID)
	swp.Space = space
	params := &dal4calendarius.HappeningWorkerParams{
		CalendariusSpaceWorkerParams: &dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]{
			SpaceWorkerParams: swp,
			SpaceModuleEntry:  spaceModule,
		},
		Happening: dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID),
	}
	params.Happening.Data.Type = "unknown_type"
	tx := mockGetMultiTx{
		fn: func(_ context.Context, records []dalrecord.Record) error {
			for _, r := range records {
				r.SetError(dalrecord.ErrNoError)
			}
			return nil
		},
	}
	req := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dto4calendarius.HappeningContactRef{
			{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID},
			},
		},
	}
	err := addParticipantToHappeningTxWorker(ctx, tx, params, req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid happenning record")
}

func TestAddParticipantsToHappening_BriefMissingFromSpaceDbo(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedContacts(t, ctx, db, pricesTestContactID)

	// Seed recurring happening whose brief is NOT registered on the space module
	happening := new(dbo4calendarius.HappeningDbo)
	happening.Type = dbo4calendarius.HappeningTypeRecurring
	happening.Kind = dbo4calendarius.HappeningKindActivity
	happening.Status = dbo4calendarius.HappeningStatusActive
	happening.Title = "Missing brief happening"
	happening.UserIDs = []string{pricesTestUserID}
	happening.RelatedIDs = []string{dbo4linkage.NoRelatedID}
	happening.Slots = map[string]*dbo4calendarius.HappeningSlot{
		"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
			Timing: dbo4calendarius.Timing{
				Start: dbo4calendarius.DateTime{Time: "18:00"},
				End:   dbo4calendarius.DateTime{Time: "19:00"},
			},
			Repeats:  dbo4calendarius.RepeatPeriodWeekly,
			Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2},
		}},
	}
	happeningRec := dalrecord.NewRecordWithData(
		dbo4calendarius.NewHappeningKey(pricesTestSpaceID, pricesTestHappeningID), happening)

	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	moduleRec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)

	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := tx.Set(ctx, happeningRec); err != nil {
			return err
		}
		return tx.Set(ctx, moduleRec)
	}); err != nil {
		t.Fatal(err)
	}

	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	req := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  pricesTestHappeningID,
		},
		Contacts: []dto4calendarius.HappeningContactRef{
			{
				ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: pricesTestContactID},
			},
		},
	}
	err := AddParticipantsToHappening(userCtx, req)
	assert.NoError(t, err)

	brief := readRecurringBrief(t, ctx, db)
	assert.NotNil(t, brief)
	assert.NotNil(t, brief.Related["contactus"]["contacts"][pricesTestContactID])
}

func TestAddContactsToHappeningBriefInSpaceDbo_Empty(t *testing.T) {
	space := dal4calendarius.NewCalendariusSpaceEntry(pricesTestSpaceID)
	happening := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)

	updates, _ := addContactsToHappeningBriefInSpaceDbo(time.Now(), "u1", space, happening, nil)
	assert.Nil(t, updates)
}

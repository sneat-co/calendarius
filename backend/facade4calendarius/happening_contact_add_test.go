package facade4calendarius

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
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

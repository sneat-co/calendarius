package facade4calendarius

import (
	"context"
	"slices"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/strongo/strongoapp/with"
	"github.com/strongo/validation"
)

// recurringHappeningBriefWithTags is the create payload a school posts for a
// Thursday-4pm guitar lesson.
func recurringHappeningBriefWithTags(tags ...string) *dbo4calendarius.HappeningBrief {
	return &dbo4calendarius.HappeningBrief{
		HappeningBase: dbo4calendarius.HappeningBase{
			Type:   dbo4calendarius.HappeningTypeRecurring,
			Kind:   dbo4calendarius.HappeningKindActivity,
			Status: dbo4calendarius.HappeningStatusActive,
			Title:  "Thursday guitar",
			Slots: map[string]*dbo4calendarius.HappeningSlot{
				"weekly": {HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{
					Timing: dbo4calendarius.Timing{
						Start: dbo4calendarius.DateTime{Time: "16:00"},
						End:   dbo4calendarius.DateTime{Time: "17:00"},
					},
					Repeats:  dbo4calendarius.RepeatPeriodWeekly,
					Weekdays: []dbo4calendarius.WeekdayCode{dbo4calendarius.Thursday2},
				}},
			},
		},
		TagsField: with.TagsField{Tags: tags},
	}
}

// seedCalendariusModuleRecord writes the (empty) calendarius space-module
// document. CreateHappening UPDATES that record when it registers a recurring
// brief, and dalgo's update refuses a record that does not exist -- so a space
// that has never held a happening needs it seeded first, exactly as
// dal4spaceus creates it in production.
func seedCalendariusModuleRecord(t *testing.T, ctx context.Context, db dal.DB) {
	t.Helper()
	moduleDbo := new(dbo4calendarius.CalendariusSpaceDbo)
	moduleDbo.RecurringHappenings = map[string]*dbo4calendarius.CalendarHappeningBrief{}
	rec := dalrecord.NewRecordWithData(
		dbo4spaceus.NewSpaceModuleKey(pricesTestSpaceID, const4calendarius.ExtensionID), moduleDbo)
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, rec)
	}); err != nil {
		t.Fatalf("seed calendarius space module record: %v", err)
	}
}

func readHappeningTags(t *testing.T, ctx context.Context, db dal.DB, happeningID string) []string {
	t.Helper()
	happening := new(dbo4calendarius.HappeningDbo)
	rec := dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(pricesTestSpaceID, happeningID), happening)
	if err := db.Get(ctx, rec); err != nil {
		t.Fatalf("read happening: %v", err)
	}
	return happening.Tags
}

func createTaggedHappening(t *testing.T, ctxWithUser facade.ContextWithUser, tags ...string) string {
	t.Helper()
	response, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
		SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		Happening:    recurringHappeningBriefWithTags(tags...),
	})
	if err != nil {
		t.Fatalf("CreateHappening: %v", err)
	}
	return response.ID
}

// TestCreateHappeningStoresTags is AC:tags-survive-a-create. Before this change
// HappeningBrief did not embed TagsField, so `tags` posted to create_happening
// was silently discarded before it ever reached the record.
func TestCreateHappeningStoresTags(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	if got := readHappeningTags(t, ctx, db, happeningID); !slices.Equal(got, []string{"guitar"}) {
		t.Errorf("stored tags = %v, want [guitar]", got)
	}
	// ...and on the brief the client actually reads.
	brief := readRecurringBriefByID(t, ctx, db, happeningID)
	if !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("brief tags = %v, want [guitar]", brief.Tags)
	}
}

// TestCreateHappeningNormalizesTags: a school typing "Guitar" and a school
// typing "guitar" must end up filterable as the same lesson.
func TestCreateHappeningNormalizesTags(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	happeningID := createTaggedHappening(t, ctxWithUser, " Guitar ", "PIANO", "guitar")

	want := []string{"guitar", "piano"}
	if got := readHappeningTags(t, ctx, db, happeningID); !slices.Equal(got, want) {
		t.Errorf("stored tags = %v, want %v", got, want)
	}
}

// TestCreateHappeningRejectsBadTags: bad tags are the caller's error, so the
// answer is 400 and nothing is stored.
func TestCreateHappeningRejectsBadTags(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)

	tooMany := make([]string, dbo4calendarius.HappeningTagsMaxCount+1)
	for i := range tooMany {
		tooMany[i] = string(rune('a' + i))
	}
	tooLong := make([]byte, dbo4calendarius.HappeningTagMaxRunes+1)
	for i := range tooLong {
		tooLong[i] = 'x'
	}
	for name, tags := range map[string][]string{
		"too_many": tooMany,
		"too_long": {string(tooLong)},
		"newline":  {"guitar\npiano"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := CreateHappening(ctxWithUser, dto4calendarius.CreateHappeningRequest{
				SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
				Happening:    recurringHappeningBriefWithTags(tags...),
			})
			if err == nil {
				t.Fatalf("tags %q were accepted", tags)
			}
			if !validation.IsBadRequestError(err) {
				t.Errorf("got %T (%v), want a bad-request error", err, err)
			}
		})
	}
}

// TestUpdateHappeningTagsAfterCreate is AC:tags-are-editable-after-create.
func TestUpdateHappeningTagsAfterCreate(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	newTags := []string{"guitar", "beginner-group"}
	if err := UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title: strPtr("Thursday guitar"),
		Tags:  &newTags,
	}); err != nil {
		t.Fatalf("UpdateHappeningTexts: %v", err)
	}

	if got := readHappeningTags(t, ctx, db, happeningID); !slices.Equal(got, newTags) {
		t.Errorf("stored tags = %v, want %v", got, newTags)
	}
	brief := readRecurringBriefByID(t, ctx, db, happeningID)
	if !slices.Equal(brief.Tags, newTags) {
		t.Errorf("brief tags = %v, want %v", brief.Tags, newTags)
	}
}

// TestUpdateHappeningWithoutTagsKeepsThem is the pointer's whole reason for
// existing: every already-deployed client posts title/summary/description and
// no tags at all. If "absent" meant "clear", the first edit from an old client
// would wipe a school's tags — the participant-wipe defect, again.
func TestUpdateHappeningWithoutTagsKeepsThem(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	if err := UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title:   strPtr("Thursday guitar renamed"),
		Summary: strPtr("now with a summary"),
		// Tags deliberately nil -- an old client's request.
	}); err != nil {
		t.Fatalf("UpdateHappeningTexts: %v", err)
	}

	if got := readHappeningTags(t, ctx, db, happeningID); !slices.Equal(got, []string{"guitar"}) {
		t.Errorf("an update that did not mention tags changed them to %v, want [guitar]", got)
	}
}

// TestUpdateHappeningWithEmptyTagsClearsThem: an EXPLICIT empty list is the one
// way to remove every tag, and it must leave the field absent rather than an
// empty array, so "no tags" has one representation.
func TestUpdateHappeningWithEmptyTagsClearsThem(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	empty := []string{}
	if err := UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title: strPtr("Thursday guitar"),
		Tags:  &empty,
	}); err != nil {
		t.Fatalf("UpdateHappeningTexts: %v", err)
	}

	if got := readHappeningTags(t, ctx, db, happeningID); len(got) != 0 {
		t.Errorf("stored tags = %v, want none", got)
	}
	brief := readRecurringBriefByID(t, ctx, db, happeningID)
	if len(brief.Tags) != 0 {
		t.Errorf("brief tags = %v, want none", brief.Tags)
	}
}

// TestUpdateHappeningRejectsBadTags: a bad tag on the update path is a 400 too.
func TestUpdateHappeningRejectsBadTags(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	bad := []string{"guitar\npiano"}
	err := UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title: strPtr("Thursday guitar"),
		Tags:  &bad,
	})
	if err == nil {
		t.Fatal("a tag containing a newline was accepted")
	}
	if !validation.IsBadRequestError(err) {
		t.Errorf("got %T (%v), want a bad-request error", err, err)
	}
	if got := readHappeningTags(t, ctx, db, happeningID); !slices.Equal(got, []string{"guitar"}) {
		t.Errorf("a refused update still changed the stored tags to %v", got)
	}
}

// TestRecurringBriefKeepsTagsWhenParticipantsChange is the participant-wipe
// REGRESSION guard for tags (the class of defect fixed in v0.6.14): every path
// that rewrites the recurring brief must carry every brief field, or the field
// is silently erased and nothing fails. Adding and then removing a participant
// exercises both brief-writing facades.
func TestRecurringBriefKeepsTagsWhenParticipantsChange(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	seedContacts(t, ctx, db, "teachercontact")
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	request := dto4calendarius.HappeningContactsRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Contacts: []dto4calendarius.HappeningContactRef{{
			ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: "teachercontact"},
			Role:                    dbo4calendarius.HappeningParticipantRoleTeacher,
		}},
	}
	if err := AddParticipantsToHappening(ctxWithUser, request); err != nil {
		t.Fatalf("AddParticipantsToHappening: %v", err)
	}
	if brief := readRecurringBriefByID(t, ctx, db, happeningID); !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("adding a participant wiped the brief's tags: %v", brief.Tags)
	}
	if got := readHappeningTags(t, ctx, db, happeningID); !slices.Equal(got, []string{"guitar"}) {
		t.Errorf("adding a participant wiped the record's tags: %v", got)
	}

	if err := RemoveParticipantsFromHappening(ctxWithUser, dto4calendarius.RemoveHappeningContactsRequest{
		HappeningRequest: request.HappeningRequest,
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: "teachercontact"},
		},
	}); err != nil {
		t.Fatalf("RemoveParticipantsFromHappening: %v", err)
	}
	if brief := readRecurringBriefByID(t, ctx, db, happeningID); !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("removing a participant wiped the brief's tags: %v", brief.Tags)
	}
}

// TestUpdateHappeningTextsKeepsTagsOnTheBrief: renaming a happening must not
// erase its tags from the brief either -- update_happening_texts is one of the
// paths that can REBUILD the brief from scratch.
func TestUpdateHappeningTextsKeepsTagsOnTheBrief(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	ctxWithUser := facade.NewContextWithUserID(ctx, pricesTestUserID)
	happeningID := createTaggedHappening(t, ctxWithUser, "guitar")

	if err := UpdateHappeningTexts(ctxWithUser, dto4calendarius.UpdateHappeningRequest{
		HappeningRequest: dto4calendarius.HappeningRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
			HappeningID:  happeningID,
		},
		Title: strPtr("Thursday guitar renamed"),
	}); err != nil {
		t.Fatalf("UpdateHappeningTexts: %v", err)
	}
	if brief := readRecurringBriefByID(t, ctx, db, happeningID); !slices.Equal(brief.Tags, []string{"guitar"}) {
		t.Errorf("renaming the happening wiped the brief's tags: %v", brief.Tags)
	}
}

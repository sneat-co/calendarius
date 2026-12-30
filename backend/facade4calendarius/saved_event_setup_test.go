package facade4calendarius

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
)

const (
	savedEventTestCreateID = "b48d929d-2304-46da-a09d-a1f99b9f4e3b"
	savedEventTestSaveID   = "8519313a-e99a-4a37-9c6e-796e1dffcc6c"
	savedEventTestOtherID  = "4409b06f-28d0-4630-80a3-962eb82b62d3"
	savedEventTestToken    = "app-only-create-proof"
	savedEventTestDate     = "2027-01-12"
	savedEventHiddenMember = "hidden1"
)

type savedEventProbe struct {
	proof                 dto4calendarius.SavedEventCreateProof
	members               []dto4calendarius.SavedEventMember
	calendarDenied        bool
	contactsDenied        bool
	ineligibleMember      bool
	proofErr              error
	confirmationErr       error
	listErr               error
	lastAuthority         SavedEventAuthority
	authorizationCalls    int
	directoryCalls        int
	memberValidationCalls int
	verifiedContacts      []string
	onMemberValidation    func()
}

func (p *savedEventProbe) AuthorizeSavedEvent(_ facade.ContextWithUser, _ dal.ReadTransaction, _ dbo4spaceus.SpaceEntry, _ dto4calendarius.SavedEventKey, authority SavedEventAuthority) error {
	p.lastAuthority = authority
	p.authorizationCalls++
	if p.calendarDenied || authority.ContactsRead && p.contactsDenied {
		return facade.ErrUnauthorized
	}
	return nil
}

func (p *savedEventProbe) OpenSavedEventCreateProof(_ context.Context, token string) (dto4calendarius.SavedEventCreateProof, error) {
	if token != savedEventTestToken {
		return dto4calendarius.SavedEventCreateProof{}, facade.ErrUnauthorized
	}
	return p.proof, p.proofErr
}

func (p *savedEventProbe) VerifySavedEventConfirmation(_ facade.ContextWithUser, request dto4calendarius.SaveSavedEventSetupRequest) error {
	p.verifiedContacts = slices.Clone(request.ContactIDs)
	return p.confirmationErr
}

func (p *savedEventProbe) ListSavedEventMembers(_ facade.ContextWithUser, _ dal.ReadTransaction, _ dbo4spaceus.SpaceEntry) ([]dto4calendarius.SavedEventMember, error) {
	p.directoryCalls++
	return p.members, p.listErr
}

func (p *savedEventProbe) ValidateSavedEventMembers(_ facade.ContextWithUser, _ dal.ReadTransaction, _ dbo4spaceus.SpaceEntry, ids []string) error {
	p.memberValidationCalls++
	if p.ineligibleMember {
		return facade.ErrUnauthorized
	}
	for _, id := range ids {
		if !slices.ContainsFunc(p.members, func(member dto4calendarius.SavedEventMember) bool { return member.ContactID == id }) {
			return facade.ErrUnauthorized
		}
	}
	if p.onMemberValidation != nil {
		p.onMemberValidation()
	}
	return nil
}

type savedEventFixture struct {
	ctx    facade.ContextWithUser
	db     dal.DB
	create dto4calendarius.CreateHappeningRequest
	key    dto4calendarius.SavedEventKey
	access *savedEventProbe
}

func newSavedEventFixture(t *testing.T, timing dbo4calendarius.HappeningSlotTiming, eventType dbo4calendarius.HappeningType) savedEventFixture {
	t.Helper()
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	create := dto4calendarius.CreateHappeningRequest{
		SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID},
		WithRequestID: receipts4spaceus.WithRequestID{RequestID: savedEventTestCreateID},
		Happening: &dbo4calendarius.HappeningBrief{HappeningBase: dbo4calendarius.HappeningBase{
			Type: eventType, Title: "Morning practice", Status: dbo4calendarius.HappeningStatusActive,
			Slots: map[string]*dbo4calendarius.HappeningSlot{"s1": {HappeningSlotTiming: timing}},
		}},
	}
	create.Happening.Related = participantRelated(savedEventHiddenMember)
	created, err := CreateHappening(userCtx, create)
	require.NoError(t, err)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		contact := dal4contactus.NewContactRecord(pricesTestSpaceID, pricesTestContactID)
		return tx.Set(ctx, contact)
	}))
	key := dto4calendarius.SavedEventKey{SpaceRequest: create.SpaceRequest, EventID: created.ID}
	proof, _ := NewSavedEventCreateProof(key.SpaceID, savedEventTestCreateID, created)
	return savedEventFixture{ctx: userCtx, db: db, create: create, key: key, access: &savedEventProbe{
		proof: proof, members: []dto4calendarius.SavedEventMember{{ContactID: pricesTestContactID, DisplayName: "Family contact"}},
	}}
}

func savedEventTestTiming() dbo4calendarius.HappeningSlotTiming {
	// The MCP create shape uses a local start date, an IANA zone, and no
	// explicit end date on a same-day occurrence. This local date differs
	// from the UTC date of the start instant.
	return dbo4calendarius.HappeningSlotTiming{
		Repeats: dbo4calendarius.RepeatPeriodOnce,
		Timing: dbo4calendarius.Timing{
			Start: dbo4calendarius.DateTime{Date: savedEventTestDate, Time: "07:00"},
			End:   dbo4calendarius.DateTime{Time: "08:15"}, TimeZone: "Pacific/Auckland",
		},
	}
}

func (f savedEventFixture) open(includeParticipants bool) (dto4calendarius.SavedEventSetup, error) {
	return GetSavedEventSetup(f.ctx, dto4calendarius.SavedEventSetupRequest{
		SavedEventKey: f.key, CreateToken: savedEventTestToken, IncludeParticipants: includeParticipants,
	}, f.access)
}

func (f savedEventFixture) edit(t *testing.T, edit func(*dbo4calendarius.HappeningDbo)) {
	t.Helper()
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		event := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
		if err := tx.Get(ctx, event.Record); err != nil {
			return err
		}
		edit(event.Data)
		return tx.Set(ctx, event.Record)
	}))
}

func (f savedEventFixture) request(t *testing.T) dto4calendarius.SaveSavedEventSetupRequest {
	t.Helper()
	setup, err := f.open(true)
	require.NoError(t, err)
	return dto4calendarius.SaveSavedEventSetupRequest{
		SavedEventKey: f.key, CreateToken: savedEventTestToken, Review: setup.Review,
		WithRequestID: receipts4spaceus.WithRequestID{RequestID: savedEventTestSaveID},
		ContactIDs:    []string{pricesTestContactID},
		ExpectedCost:  &dto4calendarius.SavedEventExpectedCost{AmountMinor: 1250, Currency: "EUR"},
	}
}

func TestSavedEventSetupAdditiveSaveAndLocalCommitment(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	setup, err := f.open(false)
	require.NoError(t, err)
	require.Equal(t, "Morning practice", setup.Title)
	require.True(t, setup.CanAddExpectedCost)
	require.Empty(t, setup.Participants)
	require.Zero(t, f.access.directoryCalls)
	request := f.request(t)
	require.Equal(t, 1, f.access.directoryCalls)

	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
	_, err = GetSavedEventCommitment(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
	saved, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.NoError(t, err)
	require.Equal(t, dto4calendarius.SaveSavedEventSetupResult{EventID: f.key.EventID}, saved)

	fact, err := GetSavedEventCommitment(f.ctx, request, f.access)
	require.NoError(t, err)
	require.Equal(t, SavedEventAuthority{ContactsRead: true}, f.access.lastAuthority)
	require.Empty(t, fact.ContactLinks)
	require.Empty(t, fact.AssetIDs)
	require.Len(t, fact.Prices, 1)
	require.Equal(t, int64(1250), fact.Prices[0].AmountMinor)
	require.Equal(t, "single1", fact.Prices[0].PriceID)
	require.Equal(t, int64(1), fact.Prices[0].ExpenseQuantity)
	require.Equal(t, 1, fact.PriceRevision)
	require.Len(t, fact.Occurrences, 1)
	require.Equal(t, "s1@"+savedEventTestDate, fact.Occurrences[0].OccurrenceID)
	require.Equal(t, savedEventTestDate, fact.Occurrences[0].ScheduledDate)
	require.Equal(t, savedEventTestDate, fact.Occurrences[0].EffectiveDate)
	require.Empty(t, fact.Occurrences[0].ContactLinks)

	setup, err = f.open(true)
	require.NoError(t, err)
	require.False(t, setup.CanAddExpectedCost)
	require.Equal(t, []dto4calendarius.SavedEventMember{{ContactID: pricesTestContactID, DisplayName: "Family contact", AlreadyParticipating: true}}, setup.Participants)
	stored := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, stored.Record))
	require.True(t, savedEventHasParticipant(stored.Data, savedEventHiddenMember))
	require.True(t, savedEventHasParticipant(stored.Data, pricesTestContactID))
	require.Empty(t, stored.Data.ParticipantIDs)
	require.NoError(t, f.db.Get(f.ctx, dbo4calendarius.NewHappeningPriceRevisionRecord(f.key.SpaceID, f.key.EventID, 1, nil)))

	// A second submission with an independent request ID but the same
	// reviewed revision cannot overwrite the first estimate.
	competing := request
	competing.RequestID = savedEventTestOtherID
	_, err = SaveSavedEventSetup(f.ctx, competing, f.access)
	require.ErrorIs(t, err, facade.ErrConflict)
	competing.Review = setup.Review
	_, err = SaveSavedEventSetup(f.ctx, competing, f.access)
	require.ErrorIs(t, err, facade.ErrConflict)

	// The prior result still resolves after the event stops being eligible.
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Status = dbo4calendarius.HappeningStatusArchived })
	result, err := GetSavedEventSetupResult(f.ctx, request, f.access)
	require.NoError(t, err)
	require.True(t, result.AlreadyApplied)
	f.access.contactsDenied = true
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	f.access.contactsDenied = false
	request.ExpectedCost = &dto4calendarius.SavedEventExpectedCost{AmountMinor: 1251, Currency: "EUR"}
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, receipts4spaceus.ErrOtherContent)
}

func TestSavedEventSetupUsesOriginalScheduleAndLiveRights(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	replayed, err := CreateHappening(f.ctx, f.create)
	require.NoError(t, err)
	require.NotNil(t, replayed.AlreadyApplied)
	_, err = NewSavedEventCreateProof(f.key.SpaceID, savedEventTestCreateID, replayed)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)

	f.access.ineligibleMember = true
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventNotApplied)
	entry := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.NoError(t, f.db.Get(f.ctx, entry.Record))
	require.Empty(t, entry.Data.Prices)
	require.False(t, savedEventHasParticipant(entry.Data, pricesTestContactID))
	f.access.ineligibleMember = false

	// The legacy writer did not bump its version. The current
	// snapshot fingerprint must still reject the old confirmation.
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Title = "Revised title" })
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrConflict)
	f.edit(t, func(event *dbo4calendarius.HappeningDbo) { event.Slots["s1"].Start.Time = "06:00" })
	_, err = f.open(true)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)

	f.access.calendarDenied = true
	_, err = f.open(true)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
}

func TestSavedEventSetupDoesNotInterpretWeeklySlotEndAsSeriesEnd(t *testing.T) {
	timing := savedEventTestTiming()
	timing.Repeats = dbo4calendarius.RepeatPeriodWeekly
	timing.Weekdays = []dbo4calendarius.WeekdayCode{dbo4calendarius.Tuesday2}
	for _, endDate := range []string{"", "2027-02-16"} {
		timing.End.Date = endDate
		f := newSavedEventFixture(t, timing, dbo4calendarius.HappeningTypeRecurring)
		_, err := f.open(true)
		require.ErrorIs(t, err, ErrSavedEventUnavailable)
	}
}

func TestSavedEventSetupRejectsAdjustedOccurrence(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	day := dbo4calendarius.NewCalendarDayEntry(f.key.SpaceID, savedEventTestDate)
	day.Data.HappeningIDs = []string{f.key.EventID}
	day.Data.HappeningAdjustments = map[string]*dbo4calendarius.HappeningAdjustment{f.key.EventID: {
		Slots: map[string]*dbo4calendarius.SlotAdjustment{"s1": {Cancellation: &dbo4calendarius.Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: pricesTestUserID}}}},
	}}
	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, day.Record)
	}))
	_, err := f.open(true)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
	_, err = SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
}

func TestSavedEventSetupExpiredAndUnavailable(t *testing.T) {
	f := newSavedEventFixture(t, savedEventTestTiming(), dbo4calendarius.HappeningTypeSingle)
	request := f.request(t)
	request.Review.ExpiresAt = time.Now().Add(-time.Minute)
	_, err := SaveSavedEventSetup(f.ctx, request, f.access)
	require.ErrorIs(t, err, facade.ErrConflict)

	f.access.proofErr = errors.New("proof unavailable")
	_, err = f.open(false)
	require.ErrorIs(t, err, f.access.proofErr)
	f.access.proofErr = nil
	f.access.listErr = errors.New("directory unavailable")
	setup, err := f.open(true)
	require.ErrorIs(t, err, f.access.listErr)
	require.Empty(t, setup)
	f.access.confirmationErr = errors.New("confirmation unavailable")
	_, err = GetSavedEventSetupResult(f.ctx, request, f.access)
	require.ErrorIs(t, err, f.access.confirmationErr)

	require.NoError(t, f.db.RunReadwriteTransaction(f.ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dbo4calendarius.NewHappeningKey(f.key.SpaceID, f.key.EventID))
	}))
	_, err = f.open(false)
	require.ErrorIs(t, err, ErrSavedEventUnavailable)
	missing := dbo4calendarius.NewHappeningEntry(f.key.SpaceID, f.key.EventID)
	require.True(t, record.IsNotFound(f.db.Get(f.ctx, missing.Record)))
}

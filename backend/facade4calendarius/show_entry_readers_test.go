package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/dto4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	contract4calendarius "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Contacts of the readers' Space: each is bound to its own member user
// ("u"+contactID, seedSpaceOwnerContact); the test user is the owner, bound
// to "cowner".
const (
	readerHost      = "chost"
	readerModerator = "cmoderator"
	readerCaller    = "ccaller"
	readerSpeaker   = "cspeaker"
	readerMulti     = "cmulti"
	readerMember    = "cmember" // a member of the Space, not on the entry
)

func readerUser(contactID string) string { return "u" + contactID }

// newReaderShow creates the show entry through the port, with the Space's
// member contacts, and returns the port.
func newReaderShow(t *testing.T) (context.Context, dal.DB, *ShowEntries) {
	t.Helper()
	ctx, db := newShowDB(t)
	seedSpaceOwnerContact(t, ctx, db, readerHost, readerModerator, readerCaller, readerSpeaker, readerMulti, readerMember)
	port := NewShowEntries(testShowExt)
	createShowEntry(t, ctx, db, port)
	return ctx, db, port
}

// grantShowRoles grants roles through the participants route, as the Space's
// owner.
func grantShowRoles(t *testing.T, ctx context.Context, refs ...dto4calendariusContactRef) {
	t.Helper()
	request := addParticipantsRequest()
	for _, ref := range refs {
		request.Contacts = append(request.Contacts, contactRefWithRole(ref.contactID, ref.role))
	}
	require.NoError(t, AddParticipantsToHappening(facade.NewContextWithUserID(ctx, pricesTestUserID), request))
}

type dto4calendariusContactRef struct{ contactID, role string }

func roleOf(contactID, role string) dto4calendariusContactRef {
	return dto4calendariusContactRef{contactID: contactID, role: role}
}

// rewriteShowEntry changes the stored entry by hand.
func rewriteShowEntry(t *testing.T, ctx context.Context, db dal.DB, change func(entry *dbo4calendarius.HappeningDbo)) {
	t.Helper()
	entry := readShowEntry(t, ctx, db)
	require.NotNil(t, entry)
	change(entry)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, dalrecord.NewRecordWithData(dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID), entry))
	}))
}

func TestShowEntryRolesResolvesOnlyFollowUpper(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	grantShowRoles(t, ctx, roleOf(readerMember, dbo4calendarius.HappeningParticipantRoleFollowUpper))
	roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerMember))
	require.NoError(t, err)
	assert.Equal(t, []string{"follow-upper"}, roles)
}

func TestShowEntryRolesReadWhatTheRoutesGrant(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	grantShowRoles(t, ctx,
		roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost),
		roleOf(readerModerator, dbo4calendarius.HappeningParticipantRoleModerator),
		roleOf(readerCaller, dbo4calendarius.HappeningParticipantRoleCaller),
		roleOf(readerSpeaker, dbo4calendarius.HappeningParticipantRoleSpeaker),
		roleOf(readerMulti, dbo4calendarius.HappeningParticipantRoleModerator),
	)
	// A second grant adds beside the first (the route adds role keys).
	grantShowRoles(t, ctx,
		roleOf(readerMulti, dbo4calendarius.HappeningParticipantRoleHost),
		roleOf(readerMulti, dbo4calendarius.HappeningParticipantRoleSpeaker),
	)

	for _, tt := range []struct {
		name   string
		userID string
		want   []string
	}{
		{"host", readerUser(readerHost), []string{"host"}},
		{"moderator", readerUser(readerModerator), []string{"moderator"}},
		{"caller", readerUser(readerCaller), []string{"caller"}},
		{"speaker", readerUser(readerSpeaker), []string{"speaker"}},
		{"several roles, sorted", readerUser(readerMulti), []string{"host", "moderator", "speaker"}},
		{"a member of the Space not on the entry", readerUser(readerMember), nil},
		{"the Space owner holds no show role", pricesTestUserID, nil},
		{"not a member of the Space", "ustranger", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			roles, err := port.ShowEntryRoles(ctx, db, testShowRef, tt.userID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, roles)
		})
	}

	t.Run("inside a read-only transaction", func(t *testing.T) {
		var roles []string
		require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) (err error) {
			roles, err = port.ShowEntryRoles(ctx, tx, testShowRef, readerUser(readerHost))
			return err
		}))
		assert.Equal(t, []string{"host"}, roles)
	})
}

func TestShowEntryRolesOnlyShowRoles(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	// A participant (no show role) on the entry: no show roles, and nothing
	// but the entry is read.
	grantShowRoles(t, ctx, roleOf(readerMember, dbo4calendarius.HappeningParticipantRoleParticipant))
	counting := &countingGetter{ReadSession: db}
	roles, err := port.ShowEntryRoles(ctx, counting, testShowRef, readerUser(readerMember))
	require.NoError(t, err)
	assert.Nil(t, roles)
	assert.Equal(t, 1, counting.gets, "only the entry is read")

	// Beside a show role, the ordinary role is not answered.
	grantShowRoles(t, ctx, roleOf(readerMember, dbo4calendarius.HappeningParticipantRoleCaller))
	roles, err = port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerMember))
	require.NoError(t, err)
	assert.Equal(t, []string{"caller"}, roles)
}

func TestShowEntryRolesRemoved(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
	roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
	require.NoError(t, err)
	require.Equal(t, []string{"host"}, roles)

	require.NoError(t, RemoveParticipantsFromHappening(facade.NewContextWithUserID(ctx, pricesTestUserID),
		removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: readerHost})))
	roles, err = port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
	require.NoError(t, err)
	assert.Nil(t, roles)
}

// The identity rule of show_role_grants.go decides whose roles they are.
func TestShowEntryRolesFollowTheIdentityRule(t *testing.T) {
	t.Run("a holder who left the Space holds none", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
		leaveSpace(t, ctx, db, readerUser(readerHost))
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		require.NoError(t, err)
		assert.Nil(t, roles)
	})
	// Each case reads the entry, the Space and the contactus Space record;
	// the rule refuses the user there, so no contact document is read.
	identityCase := func(t *testing.T, setUp func(t *testing.T, ctx context.Context, db dal.DB), userID string) {
		t.Helper()
		ctx, db, port := newReaderShow(t)
		setUp(t, ctx, db)
		counting := &countingGetter{ReadSession: db}
		roles, err := port.ShowEntryRoles(ctx, counting, testShowRef, userID)
		require.NoError(t, err)
		assert.Nil(t, roles)
		assert.Equal(t, 3, counting.gets, "entry, Space, contactus Space record")
	}
	t.Run("a Space user whose only contact is an active guest holds none", func(t *testing.T) {
		identityCase(t, func(t *testing.T, ctx context.Context, db dal.DB) {
			joinSpace(t, ctx, db, "uguest")
			addBoundContact(t, ctx, db, "cguest", "uguest", const4contactus.SpaceMemberRoleSpectator)
			grantShowRoles(t, ctx, roleOf("cguest", dbo4calendarius.HappeningParticipantRoleCaller))
		}, "uguest")
	})
	t.Run("a non-member contact sharing a member's user gives that member nothing", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		addBoundContact(t, ctx, db, "cshadow", readerUser(readerMember), const4contactus.SpaceMemberRoleSpectator)
		grantShowRoles(t, ctx, roleOf("cshadow", dbo4calendarius.HappeningParticipantRoleCaller))
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerMember))
		require.NoError(t, err)
		assert.Nil(t, roles, "the member's own contact holds no show role")
	})
	t.Run("two active member contacts of one user give none", func(t *testing.T) {
		identityCase(t, func(t *testing.T, ctx context.Context, db dal.DB) {
			grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
			addBoundContact(t, ctx, db, "ctwin", readerUser(readerHost), const4contactus.SpaceMemberRoleMember)
		}, readerUser(readerHost))
	})
}

// joinSpace adds userID to the Space's users.
func joinSpace(t *testing.T, ctx context.Context, db dal.DB, userID string) {
	t.Helper()
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		space := dbo4spaceus.NewSpaceEntry(pricesTestSpaceID)
		if err := tx.Get(ctx, space.Record); err != nil {
			return err
		}
		space.Data.UserIDs = append(space.Data.UserIDs, userID)
		return tx.Set(ctx, space.Record)
	}))
}

// addBoundContact adds an active contact bound to userID, its brief and its
// document agreeing, with roles.
func addBoundContact(t *testing.T, ctx context.Context, db dal.DB, contactID, userID string, roles ...string) {
	t.Helper()
	rewriteContacts(t, ctx, db, func(briefs map[string]*briefs4contactus.ContactBrief) {
		brief := &briefs4contactus.ContactBrief{Type: briefs4contactus.ContactTypePerson, Title: contactID}
		brief.UserID, brief.Roles = userID, roles
		briefs[contactID] = brief
	}, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return seedContactDoc(ctx, tx, contactID, userID, "active", roles...)
	})
}

func TestShowEntryReadersMarkerRule(t *testing.T) {
	t.Run("another extension's marker", func(t *testing.T) {
		ctx, db := newShowDB(t)
		seedSpaceOwnerContact(t, ctx, db, readerHost)
		createUnregisteredShowEntry(t, ctx, db)
		grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))

		port := NewShowEntries(testShowExt)
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		require.NoError(t, err)
		assert.Nil(t, roles)
		brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
		require.NoError(t, err)
		assert.Nil(t, brief)

		// The extension whose marker it carries reads it.
		other := NewShowEntries(dal4calendarius.ManagingExtension{ID: unregisteredShowExtID, Title: "Other"})
		roles, err = other.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		require.NoError(t, err)
		assert.Equal(t, []string{"host"}, roles)
		brief, err = other.ShowEntryBrief(ctx, db, testShowRef)
		require.NoError(t, err)
		require.NotNil(t, brief)
		assert.Equal(t, testShowTitle, brief.Title)
	})
	for _, tt := range []struct {
		name string
		ext  map[coretypes.ExtID]any
	}{
		{"no marker", nil},
		{"the extension's key without the show kind", map[coretypes.ExtID]any{testShowExt.ID: map[string]any{"kind": "other"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db, port := newReaderShow(t)
			grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
			rewriteShowEntry(t, ctx, db, func(entry *dbo4calendarius.HappeningDbo) { entry.Ext = tt.ext })
			roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
			require.NoError(t, err)
			assert.Nil(t, roles)
			brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
			require.NoError(t, err)
			assert.Nil(t, brief)
		})
	}
}

func TestShowEntryReadersMissingDeletedCancelled(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		ctx, db := newShowDB(t)
		port := NewShowEntries(testShowExt)
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, pricesTestUserID)
		require.NoError(t, err)
		assert.Nil(t, roles)
		brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
		require.NoError(t, err)
		assert.Nil(t, brief)
	})
	t.Run("deleted through the port", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.DeleteShowEntry(ctx, tx, pricesTestUserID, testShowRef)
		}))
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		require.NoError(t, err)
		assert.Nil(t, roles)
		brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
		require.NoError(t, err)
		assert.Nil(t, brief)
	})
	t.Run("marked deleted", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
		rewriteShowEntry(t, ctx, db, func(entry *dbo4calendarius.HappeningDbo) { entry.Status = dbo4calendarius.HappeningStatusDeleted })
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		require.NoError(t, err)
		assert.Nil(t, roles)
		brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
		require.NoError(t, err)
		assert.Nil(t, brief)
	})
	t.Run("cancelled: roles stand, the brief says so", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
		}))
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		require.NoError(t, err)
		assert.Equal(t, []string{"host"}, roles)
		brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
		require.NoError(t, err)
		require.NotNil(t, brief)
		assert.True(t, brief.Canceled)
		assert.Equal(t, time.Date(2026, 11, 21, 18, 0, 0, 0, time.UTC), brief.Start)
	})
}

func TestShowEntryBriefOfTheCreatedEntry(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
	require.NoError(t, err)
	assert.Equal(t, &calendariusmodels.HappeningBrief{
		ID:              testShowRef.ShowID,
		Title:           testShowTitle,
		Start:           time.Date(2026, 11, 21, 18, 0, 0, 0, time.UTC),
		DurationMinutes: 60,
	}, brief)
	assert.Equal(t, time.UTC, brief.Start.Location())

	// The title and schedule as the port changes them.
	moved := ShowEntrySchedule{Date: "2026-12-01", Time: "09:15", TimeZone: "Asia/Kolkata", UTCOffset: "+05:30", DurationMinutes: 90}
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntrySchedule(ctx, tx, pricesTestUserID, testShowRef, moved)
	}))
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "Renamed")
	}))
	brief, err = port.ShowEntryBrief(ctx, db, testShowRef)
	require.NoError(t, err)
	assert.Equal(t, "Renamed", brief.Title)
	assert.Equal(t, time.Date(2026, 12, 1, 3, 45, 0, 0, time.UTC), brief.Start)
	assert.Equal(t, 90, brief.DurationMinutes)
	assert.False(t, brief.Canceled)
}

// The start comes from the stored date, time and offset, which the event
// rules checked against the zone when the port wrote them.
func TestShowEntryBriefStartAcrossZones(t *testing.T) {
	for _, tt := range []struct {
		name     string
		schedule ShowEntrySchedule
		want     time.Time
	}{
		{"Dublin, the first 01:30 of the autumn fold (summer time)",
			ShowEntrySchedule{Date: "2026-10-25", Time: "01:30", TimeZone: "Europe/Dublin", UTCOffset: "+01:00"},
			time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)},
		{"Dublin, the second 01:30 of the autumn fold (winter time)",
			ShowEntrySchedule{Date: "2026-10-25", Time: "01:30", TimeZone: "Europe/Dublin", UTCOffset: "+00:00"},
			time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC)},
		{"Dublin, just after the spring gap",
			ShowEntrySchedule{Date: "2026-03-29", Time: "02:00", TimeZone: "Europe/Dublin", UTCOffset: "+01:00"},
			time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC)},
		{"New York, a negative offset in the autumn fold (EDT)",
			ShowEntrySchedule{Date: "2026-11-01", Time: "01:30", TimeZone: "America/New_York", UTCOffset: "-04:00"},
			time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)},
		{"New York, a negative offset in the autumn fold (EST)",
			ShowEntrySchedule{Date: "2026-11-01", Time: "01:30", TimeZone: "America/New_York", UTCOffset: "-05:00"},
			time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC)},
		{"Kiritimati (+14:00): new year's day there is still the old year in UTC",
			ShowEntrySchedule{Date: "2027-01-01", Time: "00:30", TimeZone: "Pacific/Kiritimati", UTCOffset: "+14:00"},
			time.Date(2026, 12, 31, 10, 30, 0, 0, time.UTC)},
		{"Pago Pago (-11:00): new year's eve there is already the new year in UTC",
			ShowEntrySchedule{Date: "2026-12-31", Time: "23:30", TimeZone: "Pacific/Pago_Pago", UTCOffset: "-11:00"},
			time.Date(2027, 1, 1, 10, 30, 0, 0, time.UTC)},
		{"a show running past midnight keeps its length",
			ShowEntrySchedule{Date: "2026-11-21", Time: "23:00", TimeZone: "Europe/Dublin", UTCOffset: "+00:00", DurationMinutes: 180},
			time.Date(2026, 11, 21, 23, 0, 0, 0, time.UTC)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db := newShowDB(t)
			port := NewShowEntries(testShowExt)
			require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return port.CreateShowEntry(ctx, tx, pricesTestUserID, testShowRef, testShowTitle, tt.schedule)
			}))
			brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
			require.NoError(t, err)
			require.NotNil(t, brief)
			assert.True(t, tt.want.Equal(brief.Start), "start = %v, want %v", brief.Start, tt.want)
			assert.Equal(t, time.UTC, brief.Start.Location())
			assert.Equal(t, tt.schedule.DurationMinutes, brief.DurationMinutes)
		})
	}

	// A wall time that does not exist, or an offset the zone does not have at
	// that time, is never stored, so the brief never has to answer it.
	for _, schedule := range []ShowEntrySchedule{
		{Date: "2026-03-29", Time: "01:30", TimeZone: "Europe/Dublin", UTCOffset: "+00:00"},
		{Date: "2026-03-29", Time: "01:30", TimeZone: "Europe/Dublin", UTCOffset: "+01:00"},
		{Date: "2026-07-01", Time: "12:00", TimeZone: "America/New_York", UTCOffset: "-05:00"},
	} {
		ctx, db := newShowDB(t)
		err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return NewShowEntries(testShowExt).CreateShowEntry(ctx, tx, pricesTestUserID, testShowRef, testShowTitle, schedule)
		})
		assert.Error(t, err, "%+v", schedule)
		assert.Nil(t, readShowEntry(t, ctx, db))
	}
}

func TestShowEntryBriefWithoutAStart(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	rewriteShowEntry(t, ctx, db, func(entry *dbo4calendarius.HappeningDbo) {
		entry.Slots, entry.Dates, entry.DateMin, entry.DateMax = nil, nil, "", ""
	})
	brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
	require.NoError(t, err)
	require.NotNil(t, brief)
	assert.True(t, brief.Start.IsZero())
	assert.Equal(t, testShowTitle, brief.Title)
}

func TestShowEntryReadersRefusals(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))

	_, err := port.ShowEntryRoles(ctx, db, testShowRef, "")
	assert.ErrorIs(t, err, facade.ErrBadRequest)
	for _, ref := range []ShowEntryRef{
		{SpaceID: testShowRef.SpaceID},
		{ShowID: testShowRef.ShowID},
		{SpaceID: testShowRef.SpaceID, ShowID: "show@1"},
		{SpaceID: testShowRef.SpaceID, ShowID: " " + testShowRef.ShowID},
	} {
		_, err = port.ShowEntryRoles(ctx, db, ref, readerUser(readerHost))
		assert.ErrorIs(t, err, facade.ErrBadRequest)
		_, err = port.ShowEntryBrief(ctx, db, ref)
		assert.ErrorIs(t, err, facade.ErrBadRequest)
	}
}

func TestShowEntryReadersReadErrors(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
	readFailed := errors.New("read failed")

	for _, failOn := range []string{
		dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID).String(),
		dbo4spaceus.NewSpaceKey(testShowRef.SpaceID).String(),
		coretypes.NewSpaceModuleKey(testShowRef.SpaceID, const4contactus.ExtensionID).String(),
		dal4contactus.NewContactKey(testShowRef.SpaceID, readerHost).String(),
	} {
		t.Run("roles, "+failOn, func(t *testing.T) {
			getter := &failingGetter{ReadSession: db, failOn: failOn, err: readFailed}
			roles, err := port.ShowEntryRoles(ctx, getter, testShowRef, readerUser(readerHost))
			assert.ErrorIs(t, err, readFailed)
			assert.Nil(t, roles)
		})
	}
	t.Run("brief", func(t *testing.T) {
		getter := &failingGetter{ReadSession: db, failOn: dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID).String(), err: readFailed}
		brief, err := port.ShowEntryBrief(ctx, getter, testShowRef)
		assert.ErrorIs(t, err, readFailed)
		assert.Nil(t, brief)
	})
	t.Run("roles, the Space record is gone", func(t *testing.T) {
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Delete(ctx, dbo4spaceus.NewSpaceEntry(testShowRef.SpaceID).Key)
		}))
		roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
		assert.Error(t, err)
		assert.True(t, dalrecord.IsNotFound(err), "%v", err)
		assert.Nil(t, roles)
	})
}

func TestShowEntryBriefOfAnInvalidEntry(t *testing.T) {
	// The database refuses to store an invalid entry, so the read is altered.
	ctx, db, port := newReaderShow(t)
	getter := &alteringGetter{ReadSession: db, alter: func(entry *dbo4calendarius.HappeningDbo) {
		entry.Slots[dbo4calendarius.EventHappeningSingleSlotID].UTCOffset = "+05:00"
	}}
	brief, err := port.ShowEntryBrief(ctx, getter, testShowRef)
	assert.ErrorIs(t, err, contract4calendarius.ErrEventHappeningCorrupt)
	assert.Nil(t, brief)
}

// A marked record that is not a single event is not a show entry: the port
// never writes one, but the calendar's create could before the host
// registers the extension.
func TestShowEntryReadersOnlyASingleEvent(t *testing.T) {
	for _, tt := range []struct {
		name  string
		alter func(entry *dbo4calendarius.HappeningDbo)
	}{
		{"an activity", func(entry *dbo4calendarius.HappeningDbo) {
			entry.Kind = dbo4calendarius.HappeningKindActivity
			slot := entry.Slots[dbo4calendarius.EventHappeningSingleSlotID]
			slot.End, slot.DurationInMinutes, slot.UTCOffset = dbo4calendarius.DateTime{Date: slot.Start.Date, Time: "19:00"}, 0, ""
		}},
		{"a recurring event", func(entry *dbo4calendarius.HappeningDbo) {
			entry.Type = dbo4calendarius.HappeningTypeRecurring
			entry.Slots = map[string]*dbo4calendarius.HappeningSlot{dbo4calendarius.EventHappeningYearlySlotID: {
				HappeningSlotTiming: dbo4calendarius.HappeningSlotTiming{Repeats: dbo4calendarius.RepeatPeriodYearly},
			}}
			entry.Dates, entry.DateMin, entry.DateMax = nil, "", ""
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db, port := newReaderShow(t)
			grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
			rewriteShowEntry(t, ctx, db, tt.alter)
			stored := readShowEntry(t, ctx, db)
			require.True(t, dal4calendarius.HasShowMarker(stored, testShowExt.ID), "stored with the marker")
			require.Equal(t, []string{"host"}, dbo4calendarius.ShowRolesInRelated(stored.Related)[readerHost])

			roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
			require.NoError(t, err)
			assert.Nil(t, roles)
			brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
			require.NoError(t, err)
			assert.Nil(t, brief)
		})
	}
}

// The brief is one read of the entry: the Linkage hierarchy on it, even
// written wrong through the unguarded linkage routes (backstage issue 702),
// neither breaks the brief nor costs reads.
func TestShowEntryBriefIgnoresTheHierarchy(t *testing.T) {
	structural := dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleParent: &dbo4linkage.RelationshipRole{}}
	for _, tt := range []struct {
		name    string
		related dbo4linkage.RelatedModules
	}{
		{"none", nil},
		{"a parent role on a contact", dbo4linkage.RelatedModules{"contactus": {"contacts": {"cparent": {RolesOfItem: structural}}}}},
		{"a parent that does not list the entry", dbo4linkage.RelatedModules{"calendarius": {"happenings": {"hparent": {
			RolesOfItem: structural,
			RolesToItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
		}}}}},
		{"a child that is missing", dbo4linkage.RelatedModules{"calendarius": {"happenings": {"hchild": {
			RolesOfItem: dbo4linkage.RelationshipRoles{dbo4linkage.RelationshipRoleChild: &dbo4linkage.RelationshipRole{}},
			RolesToItem: structural,
		}}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db, port := newReaderShow(t)
			if tt.related != nil {
				rewriteShowEntry(t, ctx, db, func(entry *dbo4calendarius.HappeningDbo) { entry.Related = tt.related })
			}
			counting := &countingGetter{ReadSession: db}
			brief, err := port.ShowEntryBrief(ctx, counting, testShowRef)
			require.NoError(t, err)
			require.NotNil(t, brief)
			assert.Equal(t, time.Date(2026, 11, 21, 18, 0, 0, 0, time.UTC), brief.Start)
			assert.Equal(t, 1, counting.gets, "only the entry is read")
		})
	}
}

func TestShowEntryReadersWithoutAReadSession(t *testing.T) {
	port := NewShowEntries(testShowExt)
	roles, err := port.ShowEntryRoles(context.Background(), nil, testShowRef, pricesTestUserID)
	assert.Error(t, err)
	assert.Nil(t, roles)
	brief, err := port.ShowEntryBrief(context.Background(), nil, testShowRef)
	assert.Error(t, err)
	assert.Nil(t, brief)
}

// alteringGetter alters every happening it reads.
type alteringGetter struct {
	dal.ReadSession
	alter func(entry *dbo4calendarius.HappeningDbo)
}

func (g *alteringGetter) Get(ctx context.Context, r dalrecord.Record) error {
	err := g.ReadSession.Get(ctx, r)
	if entry, ok := r.Data().(*dbo4calendarius.HappeningDbo); ok && err == nil {
		g.alter(entry)
	}
	return err
}

// countingGetter counts Get calls.
type countingGetter struct {
	dal.ReadSession
	gets int
}

func (g *countingGetter) Get(ctx context.Context, r dalrecord.Record) error {
	g.gets++
	return g.ReadSession.Get(ctx, r)
}

// failingGetter fails the Get of the key failOn, and passes every other one
// through.
type failingGetter struct {
	dal.ReadSession
	failOn string
	err    error
}

func (g *failingGetter) Get(ctx context.Context, r dalrecord.Record) error {
	if r.Key().String() == g.failOn {
		return g.err
	}
	return g.ReadSession.Get(ctx, r)
}

// A marked entry cannot be soft-deleted through the calendar while its
// extension is registered: delete_slot on its last slot is refused by the
// managed-entry guard, so the readers still answer it.
func TestShowEntryCannotBeSoftDeletedThroughTheCalendar(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
	err := DeleteSlot(facade.NewContextWithUserID(ctx, pricesTestUserID), dto4calendarius.DeleteHappeningSlotRequest{
		HappeningSlotRefRequest: dto4calendarius.HappeningSlotRefRequest{HappeningRequest: showHappeningRequest(), SlotID: dbo4calendarius.EventHappeningSingleSlotID}})
	require.True(t, isManagedEntryError(err), "want the managed-entry refusal, got %v", err)
	assert.Equal(t, dbo4calendarius.HappeningStatusActive, readShowEntry(t, ctx, db).Status)
	brief, err := port.ShowEntryBrief(ctx, db, testShowRef)
	require.NoError(t, err)
	assert.NotNil(t, brief)
	roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
	require.NoError(t, err)
	assert.Equal(t, []string{"host"}, roles)
}

// Linkage data on the entry that fails the record's own rules (an empty role
// key) reaches the readers only as stored data: written before the linkage
// guard existed, or by a path that skips it. Neither reader checks Linkage
// data, so neither breaks on it.
func TestShowEntryReadersSurviveInvalidStoredLinkage(t *testing.T) {
	for _, tt := range []struct {
		name string
		item map[string]any
	}{
		{"an empty role of the item", map[string]any{"rolesOfItem": map[string]any{"": map[string]any{}}}},
		{"an empty role to the item", map[string]any{"rolesToItem": map[string]any{"": map[string]any{}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, db, port := newReaderShow(t)
			grantShowRoles(t, ctx, roleOf(readerHost, dbo4calendarius.HappeningParticipantRoleHost))
			// Stored straight on the entry record, past every route.
			require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Update(ctx, dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID), []update.Update{
					update.ByFieldPath([]string{"related", string(const4contactus.ExtensionID), const4contactus.ContactsCollection, "clinked"}, tt.item),
				})
			}))
			stored := readShowEntry(t, ctx, db)
			require.ErrorContains(t, stored.Validate(), "relationship key is empty string", "the stored entry fails its own record rules")

			counting := &countingGetter{ReadSession: db}
			brief, err := port.ShowEntryBrief(ctx, counting, testShowRef)
			require.NoError(t, err)
			require.NotNil(t, brief)
			assert.Equal(t, time.Date(2026, 11, 21, 18, 0, 0, 0, time.UTC), brief.Start)
			assert.Equal(t, 1, counting.gets)

			roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerHost))
			require.NoError(t, err)
			assert.Equal(t, []string{"host"}, roles)
		})
	}
}

// With the calendar's linkage policy bound, a plain member's change on the
// show entry through the generic linkage route is refused and stores
// nothing, the empty role key included.
func TestShowEntryRefusesMemberLinkageWrites(t *testing.T) {
	for _, command := range []dbo4linkage.RolesCommand{
		{RolesOfItem: []string{""}},
		{RolesOfItem: []string{dbo4calendarius.HappeningParticipantRoleHost}},
	} {
		ctx, db, _ := newReaderShow(t)
		// The member's contact as contactus stores one: with relatedIDs.
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Update(ctx, dal4contactus.NewContactKey(pricesTestSpaceID, readerMember),
				[]update.Update{update.ByFieldName("relatedIDs", []string{dbo4linkage.NoRelatedID})})
		}))
		before := readShowEntry(t, ctx, db)
		member := facade.NewContextWithUserID(linkagePolicies(t).Bind(ctx), readerUser(readerMember))
		_, err := facade4linkage.UpdateItemRelationships(member, dto4linkage.UpdateItemRequest{
			SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: testShowRef.SpaceID},
			ItemRef:      entryRef(testShowRef.ShowID),
			UpdateRelatedFieldRequest: dto4linkage.UpdateRelatedFieldRequest{Related: []dbo4linkage.RelationshipItemRolesCommand{{
				ItemRef: contactRef(readerMember),
				Add:     &command,
			}}},
		})
		if command.RolesOfItem[0] == "" {
			// Core linkage validation refuses an empty role before the calendar
			// policy runs; any refusal is acceptable as long as nothing is stored.
			assert.Error(t, err, "%q: an empty role must be refused", command.RolesOfItem)
		} else {
			assert.True(t, isManagedEntryError(err), "%q: want the managed-entry refusal, got %v", command.RolesOfItem, err)
		}
		assert.Equal(t, before, readShowEntry(t, ctx, db), "nothing stored")
	}
}

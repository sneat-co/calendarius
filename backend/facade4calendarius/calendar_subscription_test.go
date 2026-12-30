package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/userus/dbo4userus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/require"
)

func newCalendarEnv(t *testing.T) *apiEnv {
	env := newAPIEnv(t)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.LifecycleEpoch = strings.Repeat("a", 32) })
	env.calendarContact(envSpace, envMember, "b")
	env.calendarContact(envSpace, envKeeper, "b")
	return env
}
func (env *apiEnv) calendarContact(sid coretypes.SpaceID, uid, epoch string) {
	env.set(dbo4userus.NewUserKey(uid), map[string]any{"status": "active", "spaceIDs": []string{string(sid)}, "spaces": map[string]any{string(sid): map[string]any{"userContactID": uid}}})
	env.set(dal4contactus.NewContactKey(sid, uid), map[string]any{"type": "person", "title": "Test", "status": "active", "userID": uid, "roles": []string{"member"}, "membershipGeneration": strings.Repeat(epoch, 32), "bindingGeneration": strings.Repeat("c", 32)})
}

// An in-memory test double. No production key or real calendar is involved.
type fakeCalendarBox struct {
	fail string
	data map[string][]byte
}

func (b *fakeCalendarBox) Seal(data, binding []byte) ([]byte, error) {
	if strings.HasPrefix(string(binding), b.fail) && b.fail != "" {
		return nil, errors.New("fail")
	}
	if b.fail == "too large" {
		return make([]byte, 256000), nil
	}
	k := string(rune('a' + len(b.data)))
	b.data[string(binding)+k] = data
	return []byte(k), nil
}
func (b *fakeCalendarBox) Open(data, binding []byte) ([]byte, error) {
	raw, ok := b.data[string(binding)+string(data)]
	if !ok || b.fail == "open" {
		return nil, errors.New("wrong binding")
	}
	return raw, nil
}
func fakeCalendarService() (facade4calendarius.CalendarConnections, *fakeCalendarBox) {
	box := &fakeCalendarBox{data: map[string][]byte{}}
	return facade4calendarius.CalendarConnections{Cipher: box, SubscriptionURL: "https://calendar.example/subscription.ics"}, box
}
func feedToken(t *testing.T, issued string) string {
	t.Helper()
	address, err := url.Parse(issued)
	require.NoError(t, err)
	k := address.Query().Get("k")
	require.NotEmpty(t, k)
	return k
}
func TestPrivateCalendarSubscription(t *testing.T) {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) {
		space.LifecycleEpoch = strings.Repeat("a", 32)
		space.Timezone = &dbmodels.Timezone{Iana: "Europe/Dublin"}
	})
	h := weekly("Practice", "09:00", "10:00", "mo")
	h.Slots["s1"].Start.Date = "2026-03-16"
	h.Slots["s1"].End.Date = "2026-03-30"
	env.setHappenings(happenings{
		"weekly": h,
		"school": once("Holiday", "2026-03-29", "", "2026-03-30", ""),
		"draft":  once("Unscheduled", "", "", "", ""),
		"off":    withStatus(dbo4calendarius.HappeningStatusCanceled, once("Off", "2026-03-04", "", "", "")),
	})
	env.setDay("2026-03-23", "weekly", dbo4calendarius.SlotAdjustment{Cancellation: &dbo4calendarius.Cancellation{}})
	env.db.writes = 0
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, box := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "status"}
	cmd.SpaceID = envSpace
	before, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Nil(t, before.Apple)
	require.Zero(t, env.db.writes)
	cmd.Action = "apple_create"
	cmd.EntireSpace = true
	_, err = c.Command(facade.NewContextWithUserID(ctx, envOutsider), cmd)
	require.Error(t, err)
	env.db.attempts = 2
	issued, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Equal(t, 1, env.db.writes)
	k := feedToken(t, issued.IssuedURL)
	_, err = c.Command(user, cmd)
	require.ErrorIs(t, err, facade.ErrConflict)
	now := time.Date(2026, 3, 15, 12, 30, 0, 0, time.UTC)
	for _, bad := range []string{"", "%!.test", "YQ.foo", k + "b"} {
		_, err = c.Subscription(ctx, bad, now)
		require.ErrorIs(t, err, facade4calendarius.ErrSubscriptionGone)
	}
	busy, err := c.Subscription(ctx, k, now)
	require.NoError(t, err)
	require.NotContains(t, busy.Body, "Practice")
	require.Equal(t, 3, strings.Count(busy.Body, "SUMMARY:Busy"), busy.Body)
	require.Contains(t, busy.Body, "DTEND;VALUE=DATE:20260331")
	require.Equal(t, 2, env.db.writes)
	again, err := c.Subscription(ctx, k, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, busy.ETag, again.ETag)
	require.Equal(t, 2, env.db.writes)
	cmd.Action = "status"
	status, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Empty(t, status.IssuedURL)
	require.Equal(t, "2026-03-15T12:30:00Z", status.Apple.LastFetch)
	statusJSON, _ := json.Marshal(status)
	require.NotContains(t, string(statusJSON), k)
	other, err := c.Command(facade.NewContextWithUserID(ctx, envKeeper), cmd)
	require.NoError(t, err)
	require.Nil(t, other.Apple)
	cmd.Action = "apple_rotate"
	cmd.EntireSpace = false
	cmd.ShowTitle = true
	cmd.HappeningIDs = []string{"weekly"}
	cmd.ConnectionID = issued.Apple.ID
	rotated, err := c.Command(user, cmd)
	require.NoError(t, err)
	_, err = c.Command(user, cmd)
	require.ErrorIs(t, err, facade.ErrConflict)
	_, err = c.Subscription(ctx, k, now)
	require.ErrorIs(t, err, facade4calendarius.ErrSubscriptionGone)
	k = feedToken(t, rotated.IssuedURL)
	withTitle, err := c.Subscription(ctx, k, now)
	require.NoError(t, err)
	require.NotContains(t, withTitle.Body, "Holiday")
	require.Equal(t, 2, strings.Count(withTitle.Body, "SUMMARY:Practice"))
	require.NotEqual(t, withTitle.ETag, busy.ETag)
	env.setIndexedAgendaMoves(movedAgendaFixture("weekly", "2026-03-30", "2026-03-31", "12:00", "13:00", "Europe/Dublin"))
	moved, err := c.Subscription(ctx, k, now)
	require.NoError(t, err)
	require.Contains(t, moved.Body, "DTSTART:20260331T110000Z")
	require.NotContains(t, moved.Body, "DTSTART:20260330")
	require.NotEqual(t, moved.ETag, withTitle.ETag)
	box.fail = "open"
	_, err = c.Subscription(ctx, k, now)
	require.Error(t, err)
	box.fail = ""
	env.removeMember(envMember)
	empty, err := c.Subscription(ctx, k, now)
	require.NoError(t, err)
	require.NotContains(t, empty.Body, "BEGIN:VEVENT")
	cmd.Action = "apple_remove"
	cmd.ConnectionID = rotated.Apple.ID
	_, err = c.Command(user, cmd)
	require.NoError(t, err)
	_, err = c.Subscription(ctx, k, now)
	require.ErrorIs(t, err, facade4calendarius.ErrSubscriptionGone)
}

func TestPrivateCalendarFailures(t *testing.T) {
	env := newCalendarEnv(t)
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, box := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "apple_create", EntireSpace: true}
	_, err := c.Command(user, cmd)
	require.Error(t, err)
	cmd.SpaceID = envSpace
	disabled, err := (facade4calendarius.CalendarConnections{}).Command(user, cmd)
	require.NoError(t, err)
	require.False(t, disabled.AppleAvailable)
	notReady, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, notReady.Problem)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) {
		space.LifecycleEpoch = strings.Repeat("a", 32)
		space.Timezone = &dbmodels.Timezone{Iana: "UTC"}
	})
	cmd.HappeningIDs = []string{""}
	_, err = c.Command(user, cmd)
	require.Error(t, err)
	cmd.HappeningIDs = nil
	for _, fail := range []string{"feed", "settings", "too large"} {
		box.fail = fail
		_, err = c.Command(user, cmd)
		require.Error(t, err)
	}
	box.fail = ""
	issued, err := c.Command(user, cmd)
	require.NoError(t, err)
	k := feedToken(t, issued.IssuedURL)
	bad := facade.WithSneatDBProvider(t.Context(), func(context.Context) (dal.DB, error) { return nil, errors.New("unavailable") })
	_, err = c.Command(facade.NewContextWithUserID(bad, envMember), cmd)
	require.Error(t, err)
	_, err = c.Subscription(bad, k, time.Now())
	require.Error(t, err)
	for _, collection := range []string{"ext", "spaces", "query"} {
		env.db.failRead = func(name string) error {
			if name == collection {
				return errors.New("unavailable")
			}
			return nil
		}
		snap, err := c.Subscription(ctx, k, time.Now())
		require.Error(t, err, collection)
		require.Empty(t, snap.Body)
	}
	env.db.failRead = nil
	box.fail = "open"
	_, err = c.Command(user, cmd)
	require.Error(t, err)
	box.fail = ""
	_, err = c.Subscription(ctx, k, time.Now())
	require.NoError(t, err)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.LifecycleEpoch = strings.Repeat("a", 32) })
	_, err = c.Subscription(ctx, k, time.Now())
	require.Error(t, err)
}
func TestPrivatePreview(t *testing.T) {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) {
		space.LifecycleEpoch = strings.Repeat("a", 32)
		space.Timezone = &dbmodels.Timezone{Iana: "UTC"}
	})
	today := time.Now().UTC().Format(time.DateOnly)
	env.setHappenings(happenings{
		"invalid": once("Needs review", today, "10:00", "", ""),
		"lesson":  weekly("Piano", "10:10", "11:10", "mo"),
	})
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "status"}
	cmd.SpaceID = envSpace
	before, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Len(t, before.Choices, 1)
	require.Equal(t, "Piano", before.Choices[0].Title)
	require.Len(t, before.Warnings, 1)
	require.Contains(t, before.Warnings[0], "Needs review")
	cmd.Action = "apple_create"
	cmd.EntireSpace = true
	issued, err := c.Command(user, cmd)
	require.NoError(t, err)
	k := feedToken(t, issued.IssuedURL)
	env.db.failRead = func(collection string) error {
		if collection == "happenings" {
			return errors.New("unavailable")
		}
		return nil
	}
	_, err = c.Subscription(ctx, k, time.Now())
	require.Error(t, err)
	env.db.failRead = nil
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) {
		space.LifecycleEpoch = strings.Repeat("a", 32)
		space.Timezone = &dbmodels.Timezone{Iana: "No/Zone"}
	})
	_, err = c.Subscription(ctx, k, time.Now())
	require.Error(t, err)
	cmd.Action = "status"
	bad, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, bad.Problem)
}

func calendarZone(s *dbo4spaceus.SpaceDbo) {
	s.LifecycleEpoch = strings.Repeat("a", 32)
	s.Timezone = &dbmodels.Timezone{Iana: "UTC"}
}

func TestSubscriptionMembershipContinuity(t *testing.T) {
	for _, between := range []bool{false, true} {
		env := newCalendarEnv(t)
		env.setSpace(envSpace, calendarZone)
		env.setHappenings(happenings{"piano": weekly("Private piano", "10:00", "10:45", "fr")})
		ctx := facade.WithSneatDB(t.Context(), env.db)
		user := facade.NewContextWithUserID(ctx, envMember)
		c, _ := fakeCalendarService()
		cmd := dto4calendarius.CalendarCommand{Action: "apple_create", EntireSpace: true}
		cmd.SpaceID = envSpace
		created, err := c.Command(user, cmd)
		require.NoError(t, err)
		k := feedToken(t, created.IssuedURL)
		env.removeMember(envMember)
		cmd.Action = "status"
		if between {
			snap, err := c.Subscription(ctx, k, time.Now())
			require.NoError(t, err)
			require.NotContains(t, snap.Body, "BEGIN:VEVENT")
			state, err := c.Command(user, cmd)
			require.NoError(t, err)
			require.NotEmpty(t, state.Problem)
			require.Empty(t, state.Choices)
			require.Equal(t, created.Apple.ID, state.Apple.ID)
		}
		env.setSpace(envSpace, calendarZone)
		env.calendarContact(envSpace, envMember, "d")
		snap, err := c.Subscription(ctx, k, time.Now())
		require.NoError(t, err)
		require.NotContains(t, snap.Body, "BEGIN:VEVENT")
		state, err := c.Command(user, cmd)
		require.NoError(t, err)
		require.NotEmpty(t, state.Paused)
		cmd.SpaceID = envOtherSpace
		state, err = c.Command(user, cmd)
		require.NoError(t, err)
		require.Len(t, state.OtherLinks, 1)
		cmd.Action = "apple_remove"
		cmd.SpaceID = envSpace
		_, err = c.Command(user, cmd)
		require.ErrorIs(t, err, facade.ErrConflict)
		cmd.ConnectionID = state.OtherLinks[0].ID
		_, err = c.Command(user, cmd)
		require.NoError(t, err)
	}
}

func TestLimitedPublicationAndWarnings(t *testing.T) {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	today := time.Now().UTC().Format(time.DateOnly)
	orphan := once("Orphan", today, "10:00", "", "10:05")
	orphan.Related = dbo4linkage.RelatedModules{"calendarius": {"happenings": {"deleted": nil}}}
	bad := once("Invalid", today, "10:00", "", "10:00")
	piano := weekly("Piano", "10:00", "11:00", "mo")
	env.setHappenings(happenings{"broken": orphan, "zero": bad, "piano": piano, "old": withStatus(dbo4calendarius.HappeningStatusCanceled, once("Off", today, "10:00", "", "10:15"))})
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "status", EntireSpace: true}
	cmd.SpaceID = envSpace
	preview, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Contains(t, preview.Paused, "Orphan")
	require.Len(t, preview.Warnings, 1)
	require.Contains(t, preview.Warnings[0], "Invalid")
	cmd.Action = "apple_create"
	refused, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Contains(t, refused.Problem, "Orphan")
	require.Empty(t, refused.IssuedURL)
	cmd.EntireSpace = false
	cmd.HappeningIDs = []string{"zero", "piano", "piano", "old"}
	env.db.failRead = func(collection string) error {
		if collection == "query" {
			return errors.New("must not scan Space")
		}
		return nil
	}
	created, err := c.Command(user, cmd)
	require.NoError(t, err)
	k := feedToken(t, created.IssuedURL)
	snap, err := c.Subscription(ctx, k, time.Now())
	require.NoError(t, err)
	require.InDelta(t, 30, strings.Count(snap.Body, "BEGIN:VEVENT"), 1)
	env.db.failRead = nil
	cmd.Action = "status"
	state, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Empty(t, state.Paused)
}

func TestMissingCalendarAuthorityAndLimits(t *testing.T) {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "apple_create", EntireSpace: true}
	cmd.SpaceID = envSpace
	env.db.failRead = func(col string) error {
		if col == "users" {
			return errors.New("unavailable")
		}
		return nil
	}
	_, err := c.Command(user, cmd)
	require.Error(t, err)
	env.db.failRead = nil
	env.setSpace(envSpace, nil)
	noProof, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, noProof.Problem)
	env.setSpace(envSpace, calendarZone)
	env.calendarContact(envSpace, envMember, "x")
	refused, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, refused.Problem)
	env.set(dbo4userus.NewUserKey(envMember), map[string]any{})
	refused, err = c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, refused.Problem)
	env.set(dbo4userus.NewUserKey(envMember), map[string]any{"status": "active", "spaceIDs": []string{string(envSpace)}, "spaces": map[string]any{string(envSpace): map[string]any{"userContactID": "missing"}}})
	refused, err = c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, refused.Problem)
	env.setSpace(envSpace, func(s *dbo4spaceus.SpaceDbo) { calendarZone(s); s.UserIDs = append(s.UserIDs, "missing") })
	refused, err = c.Command(facade.NewContextWithUserID(ctx, "missing"), cmd)
	require.NoError(t, err)
	require.NotEmpty(t, refused.Problem)
	for i := 0; i <= 10; i++ {
		sid := coretypes.SpaceID(fmt.Sprintf("test%d", i))
		env.setSpace(sid, calendarZone)
		env.calendarContact(sid, envMember, "b")
		cmd.SpaceID = sid
		result, err := c.Command(user, cmd)
		require.NoError(t, err)
		if i == 10 {
			require.Contains(t, result.Problem, "10")
			require.Empty(t, result.IssuedURL)
		} else {
			require.NotEmpty(t, result.IssuedURL)
		}
	}
}
func TestPublicationRejectsPartialReads(t *testing.T) {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	env.setHappenings(happenings{"piano": weekly("Private piano", "10:00", "10:45", "fr")})
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "apple_create", EntireSpace: true}
	cmd.SpaceID = envSpace
	created, err := c.Command(user, cmd)
	require.NoError(t, err)
	k := feedToken(t, created.IssuedURL)
	for _, collection := range []string{"days", "ext"} {
		reads := 0
		env.db.failRead = func(col string) error {
			if col == collection {
				reads++
				if col != "ext" || reads == 2 {
					return errors.New("unavailable")
				}
			}
			return nil
		}
		snapshot, err := c.Subscription(ctx, k, time.Now())
		require.Error(t, err, collection)
		require.Empty(t, snapshot)
	}
}
func TestBriefOnlyCalendar(t *testing.T) {
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	brief := dbo4calendarius.NewCalendarHappeningBriefFromDbo(weekly("Piano", "10:00", "10:45", "fr"))
	invalid := dbo4calendarius.NewCalendarHappeningBriefFromDbo(weekly("Warning", "10:00", "10:00", "tu"))
	space := &dbo4calendarius.CalendariusSpaceDbo{RecurringHappenings: map[string]*dbo4calendarius.CalendarHappeningBrief{"legacy": brief, "bad": invalid}}
	key := dbo4spaceus.NewSpaceModuleKey(envSpace, const4calendarius.ExtensionID)
	env.set(key, space)
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "status"}
	cmd.SpaceID = envSpace
	state, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.Len(t, state.Warnings, 1)
	require.Len(t, state.Choices, 1)
	require.Equal(t, "Piano", state.Choices[0].Title)
	cmd.Action = "apple_create"
	cmd.HappeningIDs = []string{"legacy"}
	created, err := c.Command(user, cmd)
	require.NoError(t, err)
	k := feedToken(t, created.IssuedURL)
	env.db.failRead = func(col string) error {
		if col == "query" {
			return errors.New("unavailable")
		}
		return nil
	}
	cmd.Action = "status"
	state, err = c.Command(user, cmd)
	require.NoError(t, err)
	require.Empty(t, state.Problem)
	require.Len(t, state.Choices, 1)
	snap, err := c.Subscription(ctx, k, time.Now())
	require.NoError(t, err)
	require.Contains(t, snap.Body, "BEGIN:VEVENT")
	cmd.Preview = true
	cmd.HappeningIDs = []string{"legacy"}
	state, err = c.Command(user, cmd)
	require.NoError(t, err)
	require.Len(t, state.Choices, 1)
	cmd.Preview = false
	cmd.Discover = true
	state, err = c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, state.Problem)
	env.db.failRead = nil
	space.RecurringHappenings["legacy"] = nil
	env.set(key, space)
	cmd.Offset = 100
	state, err = c.Command(user, cmd)
	require.NoError(t, err)
	require.Equal(t, 100, state.Offset)
	require.Contains(t, state.Paused, "legacy")
	_, err = c.Subscription(ctx, k, time.Now())
	require.Error(t, err)
}

func TestPublicationKeepsLongMoveIdentityAndElapsedTime(t *testing.T) {
	const origin, destination, zone = "2026-01-04", "2026-11-01", "America/New_York"
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	h := inZone(zone, weekly("Practice", "09:00", "10:00", "su"))
	slot := h.Slots["s1"]
	slot.Start.Date, slot.End.Date = origin, "2026-01-10"
	env.setHappenings(happenings{"weekly": h})
	ctx := facade.WithSneatDB(t.Context(), env.db)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "apple_create", EntireSpace: true}
	cmd.SpaceID = envSpace
	issued, err := c.Command(facade.NewContextWithUserID(ctx, envMember), cmd)
	require.NoError(t, err)
	k := feedToken(t, issued.IssuedURL)
	january := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	october := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	before, err := c.Subscription(ctx, k, january)
	require.NoError(t, err)
	require.Contains(t, before.Body, "DTSTART:20260104T140000Z")
	uid := func(body string) string {
		_, suffix, found := strings.Cut(body, "\r\nUID:")
		require.True(t, found)
		line, _, _ := strings.Cut(suffix, "\r\n")
		return line
	}
	move := movedAgendaFixture("weekly", origin, destination, "00:30", "01:30", zone)
	env.setIndexedAgendaMoves(move)
	source := slotFor(destination, "00:30", destination, "01:30")
	source.TimeZone, source.DurationInMinutes = zone, 120
	env.setDay(origin, "weekly", dbo4calendarius.SlotAdjustment{Adjustment: source})
	early, err := c.Subscription(ctx, k, january)
	require.NoError(t, err)
	require.NotContains(t, early.Body, "BEGIN:VEVENT")
	reads := 0
	env.db.failRead = func(name string) error {
		if name == "days" {
			reads++
		}
		return nil
	}
	moved, err := c.Subscription(ctx, k, october)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(moved.Body, "BEGIN:VEVENT"))
	require.Equal(t, uid(before.Body), uid(moved.Body))
	require.Contains(t, moved.Body, "DTSTART:20261101T043000Z")
	require.Contains(t, moved.Body, "DTEND:20261101T063000Z")
	require.InDelta(t, 221, reads, 1)
	last := reads
	env.db.failRead = func(name string) error {
		if name == "days" {
			last--
			if last == 0 {
				return errors.New("source missing")
			}
		}
		return nil
	}
	_, err = c.Subscription(ctx, k, october)
	require.Error(t, err)
	env.db.failRead = nil
	whole := env.download("weekly", "", "")
	require.Empty(t, whole.Problem)
	require.Contains(t, whole.Content, "RECURRENCE-ID;TZID=America/New_York:20260104T090000")
	require.Contains(t, whole.Content, "DTEND:20261101T063000Z")
	slot.Weekdays = []string{"mo"}
	env.setHappenings(happenings{"weekly": h})
	require.NotEmpty(t, env.download("weekly", "", "").Problem)
	require.Contains(t, env.download("weekly", "s1", origin).Content, "DTEND:20261101T063000Z")
	// The overlap margin includes the fold but neither possible end touches the window.
	after, err := c.Subscription(ctx, k, time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.NotContains(t, after.Body, "BEGIN:VEVENT")
	env.setIndexedAgendaMoves(move)
	_, err = c.Subscription(ctx, k, october)
	require.Error(t, err)
	move.Canceled = true
	env.setIndexedAgendaMoves(move)
	canceled, err := c.Subscription(ctx, k, october)
	require.NoError(t, err)
	require.NotContains(t, canceled.Body, "BEGIN:VEVENT")
}

// The typed reschedule writer before destination rows cloned the weekly
// slot, changed the start date and set an end clock with no end date.
func TestCalendarPriorTypedMove(t *testing.T) {
	const origin, destination, zone = "2026-10-26", "2026-11-01", "America/New_York"
	env := newCalendarEnv(t)
	env.setSpace(envSpace, calendarZone)
	h := inZone(zone, weekly("Practice", "09:00", "11:00", "mo"))
	slot := h.Slots["s1"]
	slot.Start.Date, slot.End.Date, slot.DurationInMinutes = origin, origin, 120
	env.setHappenings(happenings{"weekly": h})
	ctx := facade.WithSneatDB(t.Context(), env.db)
	c, _ := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "apple_create", EntireSpace: true}
	cmd.SpaceID = envSpace
	issued, err := c.Command(facade.NewContextWithUserID(ctx, envMember), cmd)
	require.NoError(t, err)
	k := feedToken(t, issued.IssuedURL)
	moved := *slot
	moved.Start = dbo4calendarius.DateTime{Date: destination, Time: "00:30"}
	moved.End = dbo4calendarius.DateTime{Time: "01:30"}
	adjustment := dbo4calendarius.SlotAdjustment{Adjustment: &moved, RequestIDs: []string{"earlier-typed-move"}}
	for _, canceled := range []bool{false, true, false} {
		adjustment.Cancellation = nil
		if canceled {
			adjustment.Cancellation = &dbo4calendarius.Cancellation{}
		}
		env.setDay(origin, "weekly", adjustment)
		one := env.download("weekly", "s1", origin)
		body, err := c.Subscription(ctx, k, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		if canceled {
			require.NotEmpty(t, one.Problem)
			require.NotContains(t, body.Body, "BEGIN:VEVENT")
			continue
		}
		for _, file := range []string{one.Content, env.download("weekly", "", "").Content, body.Body} {
			require.Contains(t, file, "DTSTART:20261101T043000Z")
			require.Contains(t, file, "DTEND:20261101T063000Z")
		}
		require.Len(t, env.agenda(agendaQuery(destination, destination, "UTC")).Events, 1)
		require.Empty(t, env.agenda(agendaQuery(origin, origin, "UTC")).Events)
	}
	slot.Weekdays = []string{"tu"}
	slot.End.Date = "2026-11-15"
	env.setHappenings(happenings{"weekly": h})
	require.Len(t, env.agenda(agendaQuery(destination, destination, "UTC")).Events, 1)
	require.Contains(t, env.download("weekly", "s1", origin).Content, "DTEND:20261101T063000Z")
	require.NotEmpty(t, env.download("weekly", "", "").Problem)
}

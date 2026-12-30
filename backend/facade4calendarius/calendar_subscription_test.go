package facade4calendarius_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/facade4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/require"
)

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
	env := newAPIEnv(t)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.Timezone = &dbmodels.Timezone{Iana: "Europe/Dublin"} })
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
	env.setDay("2026-03-30", "weekly", dbo4calendarius.SlotAdjustment{Adjustment: slotFor("2026-03-31", "12:00", "", "13:00")})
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
	env := newAPIEnv(t)
	ctx := facade.WithSneatDB(t.Context(), env.db)
	user := facade.NewContextWithUserID(ctx, envMember)
	c, box := fakeCalendarService()
	cmd := dto4calendarius.CalendarCommand{Action: "apple_create"}
	_, err := c.Command(user, cmd)
	require.Error(t, err)
	cmd.SpaceID = envSpace
	disabled, err := (facade4calendarius.CalendarConnections{}).Command(user, cmd)
	require.NoError(t, err)
	require.False(t, disabled.AppleAvailable)
	notReady, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, notReady.Problem)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.Timezone = &dbmodels.Timezone{Iana: "UTC"} })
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
	env.setSpace(envSpace, nil)
	_, err = c.Subscription(ctx, k, time.Now())
	require.Error(t, err)
}
func TestPrivatePreview(t *testing.T) {
	env := newAPIEnv(t)
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.Timezone = &dbmodels.Timezone{Iana: "UTC"} })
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
	env.setSpace(envSpace, func(space *dbo4spaceus.SpaceDbo) { space.Timezone = &dbmodels.Timezone{Iana: "No/Zone"} })
	_, err = c.Subscription(ctx, k, time.Now())
	require.Error(t, err)
	cmd.Action = "status"
	bad, err := c.Command(user, cmd)
	require.NoError(t, err)
	require.NotEmpty(t, bad.Problem)
}

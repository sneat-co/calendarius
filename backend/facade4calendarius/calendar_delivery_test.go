package facade4calendarius

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/stretchr/testify/require"
)

func TestCheckpoint(t *testing.T) {
	now := time.Now()
	g := googleSettings{Delivery: deliveryState{Generation: "g"}, Selections: []googleSelection{{Selection: feedSelection{SpaceID: "family"}}}}
	require.Contains(t, g.status("family", now).Problem, "overdue")
	require.Equal(t, 1, g.status("elsewhere", now).OtherSpaces)
	g.checkpoint(0, now, false, publicationProblem("ambiguous"))
	require.Equal(t, "ambiguous", g.Selections[0].Problem)
	c := CalendarConnections{}
	g.checkpoint(0, now.Add(24*time.Hour), false, googlecal.ErrRetry)
	require.Equal(t, "ambiguous", g.Selections[0].Problem)
	require.NotEmpty(t, g.Delivery.Generation)
	g.Selections[0].Failed = time.Time{}
	g.Selections[0].Stopping = now
	g.Delivery.Generation = "next"
	g.checkpoint(0, now, false, nil)
	g.checkpoint(0, now.Add(time.Minute), true, nil)
	require.Zero(t, g.Selections[0].Cleared)
	g.checkpoint(0, now.Add(2*time.Minute), false, nil)
	g.checkpoint(0, now.Add(3*time.Minute), false, nil)
	require.Empty(t, g.Selections)
	require.Empty(t, g.Delivery.Generation)
	g.Reader = googlecal.Grant{}
	c.revoke(t.Context(), &g, now)
	require.Empty(t, g.Delivery.Problem)
}

func TestPausedAndCleanup(t *testing.T) {
	now := time.Now()
	g := googleSettings{Delivery: deliveryState{Generation: "g"}, Selections: []googleSelection{{Selection: feedSelection{SpaceID: "family"}}}}
	target := &g.Selections[0]
	g.checkpoint(0, now, false, googlecal.RetryAfter{Until: now.Add(time.Hour)})
	require.GreaterOrEqual(t, g.Delivery.Due, now.Add(time.Hour).Unix())
	later := now.Add(25 * time.Hour)
	require.Error(t, target.checkActive(later))
	target.stop(later)
	require.NoError(t, target.checkActive(later))
	c := CalendarConnections{}
	c.runBatch(t.Context(), nil, "u", &g, later.Add(24*time.Hour))
	require.Empty(t, g.Delivery.Generation)
	require.Equal(t, residualWarning, g.Delivery.Problem)
}

func TestRetryCannotDelayRevocation(t *testing.T) {
	now := time.Now()
	for _, full := range []bool{false, true} {
		g := googleSettings{Delivery: deliveryState{Generation: "g"}, Selections: []googleSelection{{}}}
		start := now.Add(-23 * time.Hour)
		if full {
			g.Delivery.Started = start
			g.Delivery.Stopping = "disconnect"
		} else {
			g.Selections[0].stop(start)
		}
		g.checkpoint(0, now, false, googlecal.RetryAfter{Until: now.Add(24 * time.Hour)})
		require.Equal(t, start.Add(24*time.Hour).Unix(), g.Delivery.Due)
	}
}

type revokeOffline struct{}

func (revokeOffline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline")
}
func TestFinalRevocationAttempt(t *testing.T) {
	c := CalendarConnections{Google: &GoogleOptions{Transport: revokeOffline{}}}
	deadline := time.Unix(1_810_000_000, 900_000_000)
	g := googleSettings{Writer: googlecal.Grant{Refresh: "fake"}, Delivery: deliveryState{Stopping: "disconnect", Generation: "g", Due: deadline.Unix(), Started: deadline.Add(-24 * time.Hour)}}
	c.revoke(t.Context(), &g, deadline.Add(-800*time.Millisecond))
	require.Equal(t, deadline.Unix()+1, g.Delivery.Due)
	c.revoke(t.Context(), &g, time.Unix(g.Delivery.Due, 0))
	require.Empty(t, g.Writer.Refresh)
	require.Empty(t, g.Delivery.Generation)
	require.Equal(t, disconnectedWarning, g.Delivery.Problem)
}

func TestCalendarMidnightSkip(t *testing.T) {
	zone, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	day := time.Date(2025, 9, 7, 0, 0, 0, 0, time.UTC)
	require.Equal(t, "2025-09-07T01:00:00-03:00", civilBoundary(day, zone).Format(time.RFC3339))
}

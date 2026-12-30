package dto4calendarius

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestExternalCommand(t *testing.T) {
	r := ExternalCalendarCommand{Action: "catalog"}
	require.Error(t, r.Validate())
	r.SpaceID = "family"
	require.Error(t, r.Validate())
	r.ConnectionID = "g"
	require.NoError(t, r.Validate())
	r.Action = "unknown"
	require.Error(t, r.Validate())
	r.Action = "select"
	x := ExternalChoice{Key: strings.Repeat("a", 64)}
	r.Selection = []ExternalChoice{x}
	require.NoError(t, r.Validate())
	r.Selection = []ExternalChoice{x, x}
	require.Error(t, r.Validate())
	r.Selection = make([]ExternalChoice, 51)
	require.Error(t, r.Validate())
	r.Selection = nil
	r.Action = "events"
	r.Days = 1
	require.NoError(t, r.Validate())
	r.Date = "2026-02-29"
	require.Error(t, r.Validate())
	r.Date = "2026-02-28"
	r.Days = 7
	require.NoError(t, r.Validate())
	r.Days = 8
	require.Error(t, r.Validate())
}

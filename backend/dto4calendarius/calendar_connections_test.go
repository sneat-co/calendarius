package dto4calendarius

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCalendarCommand(t *testing.T) {
	var c CalendarCommand
	require.Error(t, c.Validate())
	c.SpaceID = "family"
	require.Error(t, c.Validate())
	c.Action = "status"
	require.NoError(t, c.Validate())
	c.HappeningIDs = make([]string, 51)
	require.Error(t, c.Validate())
}

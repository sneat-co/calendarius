package dto4calendarius

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestGoogleCalendarCommand(t *testing.T) {
	var c GoogleCalendarCommand
	require.Error(t, c.Validate())
	c.SpaceID = "family"
	c.Action = "begin_publish"
	require.NoError(t, c.Validate())
	c.Action = "finish"
	require.Error(t, c.Validate())
	c.Code, c.State = "code", "state"
	require.NoError(t, c.Validate())
	c.Action = "recover"
	c.CalendarID = "a/b"
	require.Error(t, c.Validate())
	c.CalendarID = "test@example.com"
	require.NoError(t, c.Validate())
	c.Action = "publish"
	require.Error(t, c.Validate())
	c.EntireSpace = true
	require.NoError(t, c.Validate())
}

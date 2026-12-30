package dbo4calendarius

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCalendarSettingsKey(t *testing.T) {
	require.Equal(t, "users/member1/ext/calendarius", NewCalendarSettingsKey("member1").String())
}

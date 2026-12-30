package dto4calendarius

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestLinkCommand(t *testing.T) {
	r := CalendarLinkCommand{}
	require.Error(t, r.Validate())
	r.SpaceID = "family"
	require.Error(t, r.Validate())
	r.ConnectionID = "g"
	r.Reference = "ref"
	require.Error(t, r.Validate())
	r.Scope = "one"
	require.Error(t, r.Validate())
	r.Action = "apply"
	require.Error(t, r.Validate())
	r.Preview = strings.Repeat("a", 64)
	require.NoError(t, r.Validate())
	r.Management = true
	require.Error(t, r.Validate())
	r.Management = false
	r.Action = "preview"
	require.NoError(t, r.Validate())
}

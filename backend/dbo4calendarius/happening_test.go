package dbo4calendarius

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsKnownHappeningStatus(t *testing.T) {
	tests := []struct {
		status string
		want   bool
	}{
		{HappeningStatusActive, true},
		{HappeningStatusArchived, true},
		{HappeningStatusCanceled, true},
		{HappeningStatusDeleted, true},
		{"", false},
		{"unknown", false},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			assert.Equal(t, tt.want, IsKnownHappeningStatus(tt.status))
		})
	}
}

func TestIsKnownSlotStatus(t *testing.T) {
	assert.True(t, IsKnownSlotStatus(SlotStatusActive))
	assert.True(t, IsKnownSlotStatus(SlotStatusCanceled))
	assert.False(t, IsKnownSlotStatus("unknown"))
}

func TestIsKnownHappeningKind(t *testing.T) {
	tests := []struct {
		kind string
		want bool
	}{
		// HappeningKindActivity: host-less ToGethered Regular Activity (ToGethered
		// recurring activity). Approved groundwork G1 2026-07-16.
		{HappeningKindActivity, true},
		{HappeningKindAppointment, true},
		{HappeningKindTask, true},
		{HappeningKindEvent, true},
		// empty kind is optional (not validated here)
		{"", false},
		{"unknown", false},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			assert.Equal(t, tt.want, IsKnownHappeningKind(tt.kind))
		})
	}
}

func TestNewHappeningKey(t *testing.T) {
	key := NewHappeningKey("space1", "h1")
	assert.NotNil(t, key)
	assert.Equal(t, "h1", key.ID)
	// space-bound path: spaces/{spaceID}/ext/calendarius/happenings/{happeningID}
	assert.Equal(t, "spaces/space1/ext/calendarius/happenings/h1", key.String())
}

func TestNewHappeningEntry(t *testing.T) {
	entry := NewHappeningEntry("space1", "h1")
	assert.Equal(t, "h1", entry.ID)
	assert.NotNil(t, entry.Key)
	assert.NotNil(t, entry.Data)
	assert.NotNil(t, entry.Record)
}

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
		{HappeningKindAvailability, true},
		{HappeningKindBooking, true},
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

// TestAC_AvailabilityAndBookingKindsRegistered verifies
// eventius/asset-bookings#ac:availability-template-attaches-to-asset and
// eventius/asset-bookings#ac:booking-created-as-single-happening:
// the "availability" and "booking" kinds are registered and accepted by
// IsKnownHappeningKind (additive registration, no structural change).
func TestAC_AvailabilityAndBookingKindsRegistered(t *testing.T) {
	assert.True(t, IsKnownHappeningKind(HappeningKindAvailability),
		"availability kind must be registered")
	assert.True(t, IsKnownHappeningKind(HappeningKindBooking),
		"booking kind must be registered")
	// Validate method on HappeningBase accepts both kinds without error.
	for _, kind := range []HappeningKind{HappeningKindAvailability, HappeningKindBooking} {
		h := validHappeningBase()
		h.Kind = kind
		assert.NoError(t, h.Validate(), "kind %q should be valid", kind)
	}
}

func TestNewHappeningPriceRevisionRecord(t *testing.T) {
	t.Run("nil_data", func(t *testing.T) {
		r := NewHappeningPriceRevisionRecord("space1", "h1", 1, nil)
		assert.NotNil(t, r)
		assert.NotNil(t, r.Data())
	})
	t.Run("non_nil_data", func(t *testing.T) {
		data := &HappeningPriceRevisionDbo{Reason: "initial"}
		r := NewHappeningPriceRevisionRecord("space1", "h1", 2, data)
		assert.NotNil(t, r)
		assert.Same(t, data, r.Data())
	})
}

package dbo4calendarius

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"

	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/stretchr/testify/assert"
)

func TestHappeningAdjustment_IsEmpty(t *testing.T) {
	var nilAdj *HappeningAdjustment
	assert.True(t, nilAdj.IsEmpty())
	assert.True(t, (&HappeningAdjustment{}).IsEmpty())
	assert.False(t, (&HappeningAdjustment{Slots: map[string]*SlotAdjustment{"s1": {}}}).IsEmpty())
}

func TestHappeningAdjustment_Validate(t *testing.T) {
	var nilAdj *HappeningAdjustment
	assert.NoError(t, nilAdj.Validate())

	assert.NoError(t, (&HappeningAdjustment{Slots: map[string]*SlotAdjustment{"s1": {}}}).Validate())

	badCancellation := &Cancellation{Reason: string(make([]byte, ReasonMaxLen+1))}
	bad := &HappeningAdjustment{Slots: map[string]*SlotAdjustment{
		"s1": {Cancellation: badCancellation},
	}}
	assert.Error(t, bad.Validate())
}

func TestSlotAdjustment_IsEmpty(t *testing.T) {
	assert.True(t, (&SlotAdjustment{}).IsEmpty())

	withCancellation := &SlotAdjustment{Cancellation: &Cancellation{}}
	assert.False(t, withCancellation.IsEmpty())

	withAdjustment := &SlotAdjustment{
		Adjustment: &HappeningSlot{Locations: []Location{{Type: "online", Title: "Zoom"}}},
	}
	assert.False(t, withAdjustment.IsEmpty())

	weeklyOverride := &SlotAdjustment{Adjustment: &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{
		Timing:   Timing{Start: DateTime{Date: "2026-10-22", Time: "18:30"}, End: DateTime{Time: "19:30"}},
		Weekdays: []WeekdayCode{"th"},
	}}}
	assert.True(t, weeklyOverride.Adjustment.IsEmpty(), "HappeningSlot.IsEmpty calls a weekly slot empty")
	assert.False(t, weeklyOverride.IsEmpty(), "a stored weekly slot is still a time override")
}

func TestSlotAdjustment_Validate(t *testing.T) {
	var nilAdj *SlotAdjustment
	assert.Error(t, nilAdj.Validate())

	assert.NoError(t, (&SlotAdjustment{}).Validate())

	validCanc := &Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: "u1"}}
	assert.NoError(t, (&SlotAdjustment{Cancellation: validCanc}).Validate())

	badCanc := &Cancellation{}
	assert.Error(t, (&SlotAdjustment{Cancellation: badCanc}).Validate())
}

func TestCancellation_Validate(t *testing.T) {
	tests := []struct {
		name    string
		c       Cancellation
		wantErr bool
	}{
		{"valid", Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: "u1"}}, false},
		{"missing_at", Cancellation{By: dbmodels.ByUser{UID: "u1"}}, true},
		{"missing_by", Cancellation{At: time.Now()}, true},
		{"reason_too_long", Cancellation{At: time.Now(), By: dbmodels.ByUser{UID: "u1"}, Reason: string(make([]byte, ReasonMaxLen+1))}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.c.Validate()
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func testReservation(minute int, holder, requestID string) SlotReservation {
	return SlotReservation{StartsAt: time.Date(2026, 12, 21, 10, minute, 0, 0, time.UTC), Minutes: 30, Resource: testResource, Holder: holder, RequestID: requestID}
}

var testResource = coretypes.ItemRef{ExtID: "contactus", Collection: "contacts", ItemID: "c_ana"}

func TestSlotAdjustment_WasReleased(t *testing.T) {
	adjustment := &SlotAdjustment{RequestIDs: []string{"r1", ReleasedReservationKey("h", "r2")}}
	assert.True(t, adjustment.WasReleased("h", "r2"))
	assert.False(t, adjustment.WasReleased("h", "r1"), "a bare request ID is another writer's")
	assert.Equal(t, "~released:3:a:b:c", ReleasedReservationKey("a:b", "c"))
	assert.Error(t, calendariusmodels.ValidateRecurringRequestID(ReleasedReservationKey("h", "r2")), "no request ID can match it")
	assert.NotEqual(t, ReleasedReservationKey("a:b", "c"), ReleasedReservationKey("a", "b:c"))
}

func otherContact(r SlotReservation) SlotReservation {
	r.Resource.ItemID = "c_bob"
	return r
}

func TestSlotAdjustment_IsEmptyWithReservations(t *testing.T) {
	onlyReservations := &SlotAdjustment{Reservations: []SlotReservation{testReservation(0, "h", "r1")}}
	assert.False(t, onlyReservations.IsEmpty())
	assert.False(t, (&SlotAdjustment{RequestIDs: []string{"r"}}).IsEmpty(), "applied request IDs are kept")
}

func TestSlotAdjustment_ValidateReservations(t *testing.T) {
	valid := &SlotAdjustment{Reservations: []SlotReservation{
		testReservation(0, "a", "r1"),
		testReservation(0, "a", "r2"),                // the holder may overlap itself
		testReservation(30, "b", "r1"),               // adjacent to another holder
		otherContact(testReservation(30, "c", "r1")), // another resource may overlap
	}}
	assert.NoError(t, valid.Validate())
	for name, reservations := range map[string][]SlotReservation{
		"invalid entry":  {{StartsAt: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC), Holder: "h", RequestID: "r"}},
		"duplicate":      {testReservation(0, "a", "r1"), testReservation(5, "a", "r1")},
		"other overlaps": {testReservation(0, "a", "r1"), testReservation(15, "b", "r1")},
		"not ordered":    {testReservation(30, "a", "r1"), testReservation(0, "b", "r1")},
	} {
		assert.Error(t, (&SlotAdjustment{Reservations: reservations}).Validate(), name)
	}
	assert.Error(t, (&HappeningAdjustment{Slots: map[string]*SlotAdjustment{"s": {Reservations: []SlotReservation{{}}}}}).Validate())
}

func TestSlotReservation_Conversions(t *testing.T) {
	dublin, _ := time.LoadLocation("Europe/Dublin")
	model := calendariusmodels.SlotReservation{StartsAt: time.Date(2026, 12, 21, 10, 0, 0, 0, dublin), Minutes: 30, Resource: testResource, Holder: "cmSessions/ab12", RequestID: "r1"}
	stored := NewSlotReservation(model)
	assert.Equal(t, time.UTC, stored.StartsAt.Location())
	raw, err := json.Marshal(stored)
	assert.NoError(t, err)
	assert.JSONEq(t, `{"startsAt":"2026-12-21T10:00:00Z","minutes":30,`+
		`"resource":{"module":"contactus","collection":"contacts","itemID":"c_ana"},"holder":"cmSessions/ab12","requestID":"r1"}`, string(raw))
	assert.True(t, stored.Model().StartsAt.Equal(model.StartsAt))
	assert.Nil(t, SlotReservationModels(nil))
	assert.Equal(t, []calendariusmodels.SlotReservation{stored.Model()}, SlotReservationModels([]SlotReservation{stored}))

	adjustment := &SlotAdjustment{Reservations: []SlotReservation{stored, testReservation(30, "b", "r2")}}
	assert.Equal(t, 1, adjustment.FindReservation("b", "r2"))
	assert.Equal(t, -1, adjustment.FindReservation("b", "r1"))
}

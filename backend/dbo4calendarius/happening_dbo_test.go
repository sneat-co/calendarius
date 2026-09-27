package dbo4calendarius

import (
	"testing"
	"time"

	"github.com/crediterra/money"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sharing/dbo4sharing"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/strongoapp/with"
)

func validSingleHappeningDbo() *HappeningDbo {
	dbo := &HappeningDbo{
		HappeningBase: *validHappeningBase(),
	}
	dbo.UserIDs = []string{"u1"}
	dbo.Dates = []string{"2020-01-01"}
	dbo.RelatedIDs = []string{"-"}
	return dbo
}

func validEventHappeningDbo() *HappeningDbo {
	dbo := &HappeningDbo{
		HappeningBase: HappeningBase{
			Type:   HappeningTypeSingle,
			Kind:   HappeningKindEvent,
			Title:  "Valid Event",
			Status: HappeningStatusActive,
			Slots: map[string]*HappeningSlot{
				EventHappeningSingleSlotID: {
					HappeningSlotTiming: HappeningSlotTiming{
						Timing: Timing{
							Start:     DateTime{Date: "2026-06-01", Time: "10:00"},
							TimeZone:  "Europe/Dublin",
							UTCOffset: "+01:00",
						},
						Repeats: RepeatPeriodOnce,
					},
				},
			},
		},
		Version: 1,
	}
	dbo.CreatedBy = "u1"
	dbo.CreatedAt = time.Now().UTC()
	dbo.UserIDs = []string{"u1"}
	dbo.Dates = []string{"2026-06-01"}
	dbo.RelatedIDs = []string{"-"}
	return dbo
}

func TestHappeningDbo_Validate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(v *HappeningDbo)
		wantErr bool
	}{
		{"valid_single", func(v *HappeningDbo) {}, false},
		{
			name:    "invalid_base",
			modify:  func(v *HappeningDbo) { v.Title = "" },
			wantErr: true,
		},
		{
			name:    "missing_user_ids",
			modify:  func(v *HappeningDbo) { v.WithUserIDs = dbmodels.WithUserIDs{} },
			wantErr: true,
		},
		{
			name:    "single_without_dates",
			modify:  func(v *HappeningDbo) { v.DatesFields = with.DatesFields{} },
			wantErr: true,
		},
		{
			name: "single_with_two_slots",
			modify: func(v *HappeningDbo) {
				v.Slots["s2"] = &HappeningSlot{HappeningSlotTiming: validSlotTiming()}
			},
			wantErr: true,
		},
		{
			name: "level_with_whitespace",
			modify: func(v *HappeningDbo) {
				v.Levels = []string{" lvl "}
			},
			wantErr: true,
		},
		{
			name: "empty_level",
			modify: func(v *HappeningDbo) {
				v.Levels = []string{"  "}
			},
			wantErr: true,
		},
		{
			name: "recurring_with_dates",
			modify: func(v *HappeningDbo) {
				v.Type = HappeningTypeRecurring
				v.Slots["s1"].Repeats = RepeatPeriodWeekly
				v.Slots["s1"].Weekdays = []WeekdayCode{Monday2}
			},
			wantErr: true,
		},
		{
			name: "valid_recurring",
			modify: func(v *HappeningDbo) {
				v.Type = HappeningTypeRecurring
				v.Slots["s1"].Repeats = RepeatPeriodWeekly
				v.Slots["s1"].Weekdays = []WeekdayCode{Monday2}
				v.DatesFields = with.DatesFields{}
			},
			wantErr: false,
		},
		{
			name: "invalid_tags",
			modify: func(v *HappeningDbo) {
				v.Tags = []string{" invalid tag with space "}
			},
			wantErr: true,
		},
		{
			name: "invalid_dates",
			modify: func(v *HappeningDbo) {
				v.Dates = []string{"not-a-date"}
			},
			wantErr: true,
		},
		{
			name: "invalid_adjustments",
			modify: func(v *HappeningDbo) {
				v.Adjustments = HappeningAdjustment{Slots: map[string]*SlotAdjustment{"s1": {Cancellation: &Cancellation{Reason: string(make([]byte, ReasonMaxLen+1))}}}}
			},
			wantErr: true,
		},
		{
			name: "invalid_shared_to",
			modify: func(v *HappeningDbo) {
				v.SharedTo = &dbo4sharing.To{Spaces: map[string]dbo4sharing.Shared{"bad/space": {}}}
			},
			wantErr: true,
		},
		{
			name: "missing_type",
			modify: func(v *HappeningDbo) {
				v.Type = ""
			},
			wantErr: true,
		},
		{
			name: "unknown_type",
			modify: func(v *HappeningDbo) {
				v.Type = "unknown"
			},
			wantErr: true,
		},
		{
			name: "invalid_related_ids",
			modify: func(v *HappeningDbo) {
				v.RelatedIDs = []string{""}
			},
			wantErr: true,
		},
		{
			name: "mismatched_related_and_related_ids",
			modify: func(v *HappeningDbo) {
				v.RelatedIDs = []string{"some-id"}
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := validSingleHappeningDbo()
			tt.modify(v)
			err := v.Validate()
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestEventHappeningDbo_Validate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(v *HappeningDbo)
		wantErr bool
	}{
		{"valid_event", func(v *HappeningDbo) {}, false},
		{
			name:    "version_less_than_1",
			modify:  func(v *HappeningDbo) { v.Version = 0 },
			wantErr: true,
		},
		{
			name:    "empty_created_by",
			modify:  func(v *HappeningDbo) { v.CreatedBy = "" },
			wantErr: true,
		},
		{
			name:    "zero_created_at",
			modify:  func(v *HappeningDbo) { v.CreatedAt = time.Time{} },
			wantErr: true,
		},
		{
			name:    "non_utc_created_at",
			modify:  func(v *HappeningDbo) { v.CreatedAt = time.Now().In(time.FixedZone("EST", -5*3600)) },
			wantErr: true,
		},
		{
			name: "event_spec_validate_error",
			modify: func(v *HappeningDbo) {
				v.Description = " bad description with leading space "
			},
			wantErr: true,
		},
		{
			name: "invalid_event_price",
			modify: func(v *HappeningDbo) {
				v.Prices = []*HappeningPrice{{ID: "p1", Term: Term{Unit: TermUnitMonth, Length: 9007199254740992}, Amount: money.NewAmount(money.CurrencyEUR, 100)}}
			},
			wantErr: true,
		},
		{
			name: "dates_mismatch",
			modify: func(v *HappeningDbo) {
				v.Dates = []string{"2026-06-02"}
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := validEventHappeningDbo()
			tt.modify(v)
			err := v.Validate()
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}


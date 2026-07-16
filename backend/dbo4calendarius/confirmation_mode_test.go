package dbo4calendarius

import (
	"encoding/json"
	"testing"
)

func TestWithConfirmationMode_Validate(t *testing.T) {
	tests := []struct {
		name    string
		mode    ConfirmationMode
		wantErr bool
	}{
		{"valid_empty_no_override", "", false},
		{"valid_auto", ConfirmationModeAuto, false},
		{"valid_manual", ConfirmationModeManual, false},
		{"invalid_value", "always", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := WithConfirmationMode{ConfirmationMode: tt.mode}
			err := w.Validate()
			if tt.wantErr && err == nil {
				t.Errorf("expected error for confirmationMode %q, got nil", tt.mode)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("expected no error for confirmationMode %q, got: %v", tt.mode, err)
			}
		})
	}
}

func TestHappeningDbo_ConfirmationModeOverride(t *testing.T) {
	t.Run("no_override_validates", func(t *testing.T) {
		dbo := validSingleHappeningDbo()
		if dbo.ConfirmationMode != "" {
			t.Fatalf("expected empty ConfirmationMode on default DBO, got %q", dbo.ConfirmationMode)
		}
		if err := dbo.Validate(); err != nil {
			t.Errorf("expected valid happening without override, got: %v", err)
		}
	})

	t.Run("manual_override_validates_and_round_trips", func(t *testing.T) {
		dbo := validSingleHappeningDbo()
		dbo.ConfirmationMode = ConfirmationModeManual
		if err := dbo.Validate(); err != nil {
			t.Fatalf("expected valid happening with manual override, got: %v", err)
		}
		data, err := json.Marshal(dbo)
		if err != nil {
			t.Fatalf("marshal failed: %v", err)
		}
		var decoded HappeningDbo
		if err = json.Unmarshal(data, &decoded); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if decoded.ConfirmationMode != ConfirmationModeManual {
			t.Errorf("expected manual after round-trip, got %q", decoded.ConfirmationMode)
		}
		if err = decoded.Validate(); err != nil {
			t.Errorf("expected decoded happening to validate, got: %v", err)
		}
	})

	t.Run("invalid_override_rejected", func(t *testing.T) {
		dbo := validSingleHappeningDbo()
		dbo.ConfirmationMode = "always"
		if err := dbo.Validate(); err == nil {
			t.Error("expected error for invalid confirmationMode, got nil")
		}
	})

	t.Run("no_override_omitted_from_json", func(t *testing.T) {
		dbo := validSingleHappeningDbo()
		data, err := json.Marshal(dbo)
		if err != nil {
			t.Fatalf("marshal failed: %v", err)
		}
		var m map[string]any
		if err = json.Unmarshal(data, &m); err != nil {
			t.Fatalf("unmarshal to map failed: %v", err)
		}
		if _, found := m["confirmationMode"]; found {
			t.Error("expected confirmationMode to be omitted when empty (omitempty)")
		}
	})
}

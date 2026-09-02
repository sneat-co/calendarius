package dbo4calendarius

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeHappeningTags(t *testing.T) {
	for _, tt := range []struct {
		name string
		in   []string
		want []string
	}{
		{"nil_stays_nil", nil, nil},
		{"empty_stays_nil", []string{}, nil},
		{"lowercases", []string{"Guitar", "PIANO"}, []string{"guitar", "piano"}},
		{"trims", []string{"  guitar  "}, []string{"guitar"}},
		{"drops_blanks", []string{"guitar", "", "   "}, []string{"guitar"}},
		{"all_blank_becomes_nil", []string{"", "  "}, nil},
		{"collapses_case_duplicates", []string{"Guitar", "guitar", "GUITAR"}, []string{"guitar"}},
		{"preserves_first_appearance_order", []string{"piano", "guitar", "piano"}, []string{"piano", "guitar"}},
		{"keeps_inner_spaces_and_hyphens", []string{"Beginner-Group", "adult class"}, []string{"beginner-group", "adult class"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeHappeningTags(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("NormalizeHappeningTags(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

// TestNormalizeHappeningTagsAcceptsTheInputsCallersActuallySend checks the
// normalise-then-validate split on the shapes a real client produces: mixed
// case, padding, duplicates, empties, non-Latin scripts.
//
// N-3: it used to be named …OutputIsAlwaysValid and to claim a PROPERTY it does
// not have. Normalisation lower-cases, trims and de-duplicates; it does not
// strip control characters, so the pairing below is the honest boundary rather
// than a universal law. The test's claim must not be stronger than the code's.
func TestNormalizeHappeningTagsAcceptsTheInputsCallersActuallySend(t *testing.T) {
	for _, in := range [][]string{
		{"Guitar", " piano ", "GUITAR", "", "  ", "Beginner-Group"},
		{"ГИТАРА", "гитара"},
		{"a"},
	} {
		if err := ValidateHappeningTags(NormalizeHappeningTags(in)); err != nil {
			t.Errorf("ValidateHappeningTags(NormalizeHappeningTags(%v)) = %v, want nil", in, err)
		}
	}
}

// TestNormalizeHappeningTagsDoesNotLaunderControlCharacters states the limit of
// the normaliser explicitly, so nobody reads the test above as a guarantee.
//
// A normalised value can still be REFUSED, and that is the correct outcome: the
// alternative — silently deleting bytes out of the middle of a caller's tag —
// would store something the caller never sent. The only requirement is that the
// refusal reaches the caller as their error (400), which is why both write
// routes validate the normalised form at the REQUEST layer.
func TestNormalizeHappeningTagsDoesNotLaunderControlCharacters(t *testing.T) {
	normalized := NormalizeHappeningTags([]string{"guitar\npiano"})
	if err := ValidateHappeningTags(normalized); err == nil {
		t.Errorf("a control character survived normalisation and was then ACCEPTED: %q", normalized)
	}
}

func TestValidateHappeningTags(t *testing.T) {
	tooMany := make([]string, HappeningTagsMaxCount+1)
	for i := range tooMany {
		tooMany[i] = string(rune('a' + i))
	}
	atLimit := tooMany[:HappeningTagsMaxCount]

	for _, tt := range []struct {
		name    string
		tags    []string
		wantErr bool
	}{
		{"nil_is_valid", nil, false},
		{"empty_is_valid", []string{}, false},
		{"single_tag", []string{"guitar"}, false},
		{"at_count_limit", atLimit, false},
		{"over_count_limit", tooMany, true},
		{"at_rune_limit", []string{strings.Repeat("a", HappeningTagMaxRunes)}, false},
		{"over_rune_limit", []string{strings.Repeat("a", HappeningTagMaxRunes+1)}, true},
		// Runes, not bytes: 32 Cyrillic characters are 64 bytes and must pass.
		{"at_rune_limit_multibyte", []string{strings.Repeat("я", HappeningTagMaxRunes)}, false},
		{"over_rune_limit_multibyte", []string{strings.Repeat("я", HappeningTagMaxRunes+1)}, true},
		{"uppercase_rejected", []string{"Guitar"}, true},
		{"padded_rejected", []string{" guitar"}, true},
		{"empty_tag_rejected", []string{""}, true},
		{"duplicate_rejected", []string{"guitar", "guitar"}, true},
		{"newline_rejected", []string{"guitar\npiano"}, true},
		{"tab_rejected", []string{"guitar\tpiano"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateHappeningTags(tt.tags)
			if tt.wantErr && err == nil {
				t.Errorf("ValidateHappeningTags(%q) = nil, want error", tt.tags)
			} else if !tt.wantErr && err != nil {
				t.Errorf("ValidateHappeningTags(%q) = %v, want nil", tt.tags, err)
			}
		})
	}
}

// TestHappeningBaseValidateRefusesANilSlotWithoutPanicking: the slots map is
// caller-supplied on create_happening and add_slot, so `{"slots":{"weekly":null}}`
// is a body somebody will post. HappeningSlot.Validate dereferences its pointer
// receiver, so this used to be an authenticated remote panic — a 500 for the
// caller's own bad input, the fifth instance of the validate-before-deref class.
func TestHappeningBaseValidateRefusesANilSlotWithoutPanicking(t *testing.T) {
	base := HappeningBase{
		Type:   HappeningTypeRecurring,
		Kind:   HappeningKindActivity,
		Status: HappeningStatusActive,
		Title:  "Thursday guitar",
		Slots:  map[string]*HappeningSlot{"weekly": nil},
	}
	var err error
	if didPanic := func() (panicked bool) {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		err = base.Validate()
		return false
	}(); didPanic {
		t.Fatal("a nil slot panicked instead of being refused")
	}
	if err == nil {
		t.Error("a nil slot was accepted")
	}
}

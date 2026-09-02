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

// TestNormalizeHappeningTagsOutputIsAlwaysValid is the property that makes the
// normalise-then-validate split safe: whatever a caller sends, if the result is
// short enough it must pass ValidateHappeningTags. A normaliser that can emit
// something its own validator rejects would turn caller input into a 500.
func TestNormalizeHappeningTagsOutputIsAlwaysValid(t *testing.T) {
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

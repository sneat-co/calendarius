package dbo4calendarius

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/strongo/strongoapp/with"
	"github.com/strongo/validation"
)

// Happening tag limits.
//
// These sit ON TOP of with.TagsField.Validate — they do not replace it and they
// do not introduce a second tag mechanism. with.TagsField is the storage and
// contributes the fleet-wide rules it already enforces (non-empty after trim, no
// leading/trailing whitespace, no duplicates); what it does NOT do is bound the
// list or the item, which on a client-writable field is the part that matters.
const (
	// HappeningTagsMaxCount caps how many tags one happening may carry. A tag is
	// a filter facet ("guitar", "beginner-group"), not free-text; ten is far
	// past what a diary filter stays usable with, and it bounds the document.
	HappeningTagsMaxCount = 10

	// HappeningTagMaxRunes caps one tag's length in RUNES, not bytes: a
	// Cyrillic or CJK tag must get the same 32 characters a Latin one does.
	HappeningTagMaxRunes = 32
)

// TagsField is the field name on the happening record and on its brief.
const TagsField = "tags"

// NormalizeHappeningTags canonicalises caller-supplied tags for storage:
// trimmed, lower-cased, empties dropped, duplicates collapsed, ORDER OF FIRST
// APPEARANCE preserved.
//
// Normalisation happens on the WRITE path so that "Guitar", "guitar " and
// "GUITAR" are one tag rather than three that never match each other in a
// filter. It is deliberately separate from ValidateHappeningTags: a stored
// record is validated as-is (an un-normalised tag in storage is a defect worth
// surfacing), while a request is normalised first and then validated.
//
// It returns nil for an empty result so an absent tag list stays absent rather
// than becoming an empty array in Firestore.
func NormalizeHappeningTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	normalized := make([]string, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		normalized = append(normalized, tag)
	}
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

// ValidateHappeningTags enforces the calendarius tag rules on an already-stored
// or already-normalised tag list. It returns record-level errors; the request
// layer converts them to 400s.
func ValidateHappeningTags(tags []string) error {
	// Delegate first: with.TagsField owns non-emptiness, whitespace padding and
	// duplicate detection fleet-wide. Re-implementing those here is how two tag
	// mechanisms are born.
	if err := (with.TagsField{Tags: tags}).Validate(); err != nil {
		return err
	}
	if len(tags) > HappeningTagsMaxCount {
		return validation.NewErrBadRecordFieldValue(TagsField,
			fmt.Sprintf("too many tags: %d, max %d", len(tags), HappeningTagsMaxCount))
	}
	for i, tag := range tags {
		field := fmt.Sprintf("%s[%d]", TagsField, i)
		if count := utf8.RuneCountInString(tag); count > HappeningTagMaxRunes {
			return validation.NewErrBadRecordFieldValue(field,
				fmt.Sprintf("too long: %d characters, max %d", count, HappeningTagMaxRunes))
		}
		if tag != strings.ToLower(tag) {
			return validation.NewErrBadRecordFieldValue(field,
				fmt.Sprintf("must be lower case: %q", tag))
		}
		// Control characters (including the newline that turns one tag into two
		// in every rendering of it) are never part of a facet.
		for _, r := range tag {
			if unicode.IsControl(r) {
				return validation.NewErrBadRecordFieldValue(field,
					fmt.Sprintf("must not contain control characters: %q", tag))
			}
		}
	}
	return nil
}

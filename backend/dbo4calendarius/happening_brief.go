package dbo4calendarius

import (
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/strongo/strongoapp/with"
)

// HappeningBrief hold data that stored both in entity record and in a brief.
type HappeningBrief struct {
	HappeningBase
	dbo4linkage.WithRelated
	// TagsField is the SAME with.TagsField HappeningDbo already embedded — the
	// brief is where it was missing, which is why a `tags` value posted to
	// create_happening was silently dropped before ever reaching the record.
	// There is no second tag list: this is the create payload's view of the one
	// stored field.
	with.TagsField
}

func (v *HappeningBrief) Validate() error {
	if err := v.HappeningBase.Validate(); err != nil {
		return err
	}
	if err := v.WithRelated.Validate(); err != nil {
		return err
	}
	if err := ValidateHappeningTags(v.Tags); err != nil {
		return err
	}
	return nil
}

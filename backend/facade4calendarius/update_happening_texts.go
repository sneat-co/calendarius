package facade4calendarius

import (
	"fmt"
	"slices"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-go-core/facade"
)

func UpdateHappeningTexts(ctx facade.ContextWithUser, request dto4calendarius.UpdateHappeningRequest) (err error) {
	if err = request.Validate(); err != nil {
		return err
	}
	if err = dal4calendarius.RunHappeningSpaceWorker(ctx, request.HappeningRequest,
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
			return updateHappeningTextsTxWorker(ctx, tx, params, request)
		}); err != nil {
		return fmt.Errorf("failed to update happening: %w", err)
	}
	return nil
}

func updateHappeningTextsTxWorker(
	ctx facade.ContextWithUser,
	tx dal.ReadwriteTransaction,
	params *dal4calendarius.HappeningWorkerParams,
	request dto4calendarius.UpdateHappeningRequest,
) (err error) {
	if err = params.GetRecords(ctx, tx); err != nil {
		return err
	}
	applyHappeningTextUpdates(params, request)
	return nil
}

func applyHappeningTextUpdates(params *dal4calendarius.HappeningWorkerParams, request dto4calendarius.UpdateHappeningRequest) {
	// nil means "this request does not mention the field", which is what a
	// tag-only save sends for all three. Only a request that NAMES a text field
	// may change it -- see the pointer rationale on the DTO.
	if request.Title != nil && *request.Title != params.Happening.Data.Title {
		params.Happening.Data.Title = *request.Title
		params.Happening.Record.MarkAsChanged()
		params.HappeningUpdates = append(params.HappeningUpdates,
			update.ByFieldName("title", *request.Title))
	}
	if request.Summary != nil && *request.Summary != params.Happening.Data.Summary {
		params.Happening.Data.Summary = *request.Summary
		params.Happening.Record.MarkAsChanged()
		params.HappeningUpdates = append(params.HappeningUpdates,
			update.ByFieldName("summary", *request.Summary))
	}
	if request.Description != nil && *request.Description != params.Happening.Data.Description {
		params.Happening.Data.Description = *request.Description
		params.Happening.Record.MarkAsChanged()
		params.HappeningUpdates = append(params.HappeningUpdates,
			update.ByFieldName("description", *request.Description))
	}
	// request.Tags == nil means "this request does not mention tags", which is
	// what every already-deployed client sends. Only a request that names the
	// field touches them.
	tagsChanged := false
	if request.Tags != nil {
		tags := request.NormalizedTags()
		if !slices.Equal(tags, params.Happening.Data.Tags) {
			params.Happening.Data.Tags = tags
			params.Happening.Record.MarkAsChanged()
			var value any = tags
			if len(tags) == 0 {
				// Delete rather than write an empty array, so "no tags" reads
				// back as an absent field exactly as it does on a fresh
				// happening — one representation, not two.
				value = update.DeleteField
			}
			params.HappeningUpdates = append(params.HappeningUpdates,
				update.ByFieldName(dbo4calendarius.TagsField, value))
			tagsChanged = true
		}
	}
	if params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring {
		brief := params.SpaceModuleEntry.Data.GetRecurringHappeningBrief(request.HappeningID)
		if brief == nil {
			// One shared projection -- see NewCalendarHappeningBriefFromDbo.
			brief = dbo4calendarius.NewCalendarHappeningBriefFromDbo(params.Happening.Data)
			params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID}, brief))
			// SF-3: without this, dal4spaceus refuses the update it was just
			// handed -- "space module record should be marked as changed before
			// applying updates" -- and the whole call 500s. This PR found and
			// fixed the identical omission in delays4calendarius, quoting that
			// exact error string, and left this one three lines above it.
			params.SpaceModuleEntry.Record.MarkAsChanged()
		} else {
			if brief.Title != params.Happening.Data.Title {
				brief.Title = params.Happening.Data.Title
				params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID, "title"}, brief.Title))
				params.SpaceModuleEntry.Record.MarkAsChanged()
			}
			if brief.Summary != params.Happening.Data.Summary {
				brief.Summary = params.Happening.Data.Summary
				var summary any
				if brief.Summary == "" {
					summary = update.DeleteField
				} else {
					summary = brief.Summary
				}
				params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID, "summary"}, summary))
				params.SpaceModuleEntry.Record.MarkAsChanged()
			}
			// The brief is what the client READS, so a tag written only to the
			// record would be invisible in the calendar.
			if tagsChanged {
				brief.Tags = params.Happening.Data.Tags
				var tags any = brief.Tags
				if len(brief.Tags) == 0 {
					tags = update.DeleteField
				}
				params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID, dbo4calendarius.TagsField}, tags))
				params.SpaceModuleEntry.Record.MarkAsChanged()
			}
		}
	}
}

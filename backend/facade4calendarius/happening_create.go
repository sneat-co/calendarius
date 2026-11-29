package facade4calendarius

import (
	"context"
	"fmt"
	"strings"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/linkage/facade4linkage"
	dal4spaceus2 "github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/strongoapp/with"
)

// CreateHappening creates a recurring happening
func CreateHappening(
	ctx facade.ContextWithUser, request dto4calendarius.CreateHappeningRequest,
) (
	response dto4calendarius.CreateHappeningResponse, err error,
) {
	// R5.6: this used to deref request.Happening unconditionally, before
	// request.Validate() below nil-checks it -- so a body with no "happening"
	// key (or an explicit "happening": null) reached a nil-pointer field write
	// here and panicked, an authenticated remote 500. The nil-check restores the
	// original pre-validation trim (so a legitimate whitespace-padded title is
	// still silently trimmed before ValidateTitle sees it, exactly as before)
	// while letting a genuinely missing happening fall through to Validate()'s
	// existing 400 three lines below instead of panicking here. Fourth instance
	// of this class in the programme (validate-before-deref) -- validate first,
	// or nil-check, always; no unguarded field access ahead of
	// request.Validate().
	if request.Happening != nil {
		request.Happening.Title = strings.TrimSpace(request.Happening.Title)
	}
	// Canonicalise tags BEFORE Validate() so a caller sending "Guitar " is
	// accepted and stored as "guitar", rather than 400'd for a difference that
	// has no meaning to a filter. The rule itself lives on the REQUEST (N-2),
	// beside the update route's NormalizedTags, so the two routes cannot drift;
	// it is nil-safe, so it needs no guard of its own here.
	request.NormalizeTags()
	// Derive the end time of any one-time slot from its duration (default 60m)
	// when the caller supplied only a start time — so callers that only know
	// "when it starts" need not invent an end time. Runs before validation,
	// which requires an end time for "once" slots. fillOnceSlotEnds also
	// nil-checks request.Happening internally.
	fillOnceSlotEnds(request)
	if err = request.Validate(); err != nil {
		return
	}
	// A managing extension's ext key is written by its show entry port only.
	if err = dal4calendarius.RefuseManagedExtKeys(request.Happening.Ext); err != nil {
		return
	}
	// B'-GAP-1: request.Happening.WithRelated is copied VERBATIM into the new
	// record below, so create_happening is a third way to plant a cross-space
	// related ref -- the participant add/remove paths were gated, this was not.
	// WithRelated.Validate checks shape, never authority, so the forged map
	// passes it. Same provenance rule as the other two paths: a CALLER may not
	// name a foreign Space, while the storage layer stays open for a future
	// server-side link flow.
	if request.Happening != nil {
		if err = facade4linkage.ValidateCallerSuppliedRelatedRefs(
			request.SpaceID, request.Happening.Related); err != nil {
			return
		}
	}
	happeningDto := &dbo4calendarius.HappeningDbo{
		HappeningBase: request.Happening.HappeningBase,
		// Tags were dropped here before: HappeningBrief did not carry them, so
		// a create request's tags never reached the record. AC:tags-survive-a-create.
		TagsField: with.TagsField{Tags: request.Happening.Tags},
		WithRelatedAndIDs: dbo4linkage.WithRelatedAndIDs{
			WithRelated: request.Happening.WithRelated,
		},
	}
	err = dal4spaceus2.CreateSpaceItem(ctx, request.SpaceRequest,
		const4calendarius.ExtensionID,
		new(dbo4calendarius.CalendariusSpaceDbo),
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4spaceus2.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) (err error) {
			if err = dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
				return err
			}
			// A new entry has no host or moderator yet, so a show role in the
			// request needs the Space's owner or admins (show_role_grants.go).
			for slotID, slot := range happeningDto.Slots {
				if err = refuseSlotShowRoles("slot "+slotID, slot.Related); err != nil {
					return err
				}
			}
			if err = authorizeShowRoleGrants(ctx, tx, params.Space, ctx.User().GetUserID(), nil,
				showRoleChangesBetween(nil, happeningDto.Related)); err != nil {
				return err
			}
			// The caller's related map is stored as sent; its show-role keys get
			// the server's created, never the caller's.
			stampShowRoles(happeningDto.Related, ctx.User().GetUserID(), params.Started)
			response, err = createHappeningTx(ctx, tx, happeningDto, params)
			return
		},
	)
	response.Dbo = *happeningDto
	return
}

func createHappeningTx(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	happeningDbo *dbo4calendarius.HappeningDbo,
	params *dal4spaceus2.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo],
) (
	response dto4calendarius.CreateHappeningResponse, err error,
) {
	initNewHappening(happeningDbo, params)

	var happeningID string
	var happeningKey *dalrecord.Key
	if happeningID, happeningKey, err = dal4spaceus2.GenerateNewSpaceModuleItemKey(
		ctx, tx, params.Space.ID, moduleID, happeningsCollection, 5, 10); err != nil {
		return response, err
	}
	response.ID = happeningID
	err = insertHappeningTx(ctx, tx, happeningID, happeningKey, happeningDbo, params)
	return
}

// initNewHappening sets what the create step owns on every new happening:
// createdBy, createdAt, userIDs, status, an event's version and a single
// happening's dates. Today's create route and the show entry port both call
// it, so the two cannot drift.
func initNewHappening(
	happeningDbo *dbo4calendarius.HappeningDbo,
	params *dal4spaceus2.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo],
) {
	happeningDbo.CreatedBy = params.UserID()
	happeningDbo.CreatedAt = params.Started.UTC()
	happeningDbo.UserIDs = params.Space.Data.UserIDs
	happeningDbo.Status = "active"
	if happeningDbo.Kind == dbo4calendarius.HappeningKindEvent {
		happeningDbo.Version = 1
	}
	if happeningDbo.Type == dbo4calendarius.HappeningTypeSingle {
		// TODO:add comment why we doing it only for single happening
		for _, slot := range happeningDbo.Slots {
			if slot.Start.Date != "" {
				_ = happeningDbo.AddDate(slot.Start.Date)
			}
			if happeningDbo.Kind == dbo4calendarius.HappeningKindEvent && slot.End.Date != "" {
				_ = happeningDbo.AddDate(slot.End.Date)
			}
			// TODO(help-wanted): populate dates between start & end dates
		}
	}
}

// insertHappeningTx inserts a prepared happening under a known ID and, for a
// recurring one, adds its brief to the Calendarius Space record.
func insertHappeningTx(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	happeningID string,
	happeningKey *dalrecord.Key,
	happeningDbo *dbo4calendarius.HappeningDbo,
	params *dal4spaceus2.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo],
) (err error) {
	record := dalrecord.NewRecordWithData(happeningKey, happeningDbo)

	_ = dbo4linkage.UpdateRelatedIDs(params.Space.ID, &happeningDbo.WithRelated, &happeningDbo.WithRelatedIDs)

	if err = happeningDbo.Validate(); err != nil {
		return fmt.Errorf("happening record is not valid for insertion: %w", err)
	}
	//panic("spaceDates: " + strings.Join(happeningDbo.TeamDates, ","))
	if err = tx.Insert(ctx, record); err != nil {
		return fmt.Errorf("failed to insert new happening record: %w", err)
	}
	if happeningDbo.Type == dbo4calendarius.HappeningTypeRecurring {
		params.SpaceModuleEntry.Record.MarkAsChanged()
		if params.SpaceModuleEntry.Data.RecurringHappenings == nil {
			params.SpaceModuleEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
		}
		calendarHappeningBrief := dbo4calendarius.NewCalendarHappeningBriefFromDbo(happeningDbo)
		params.SpaceModuleEntry.Data.RecurringHappenings[happeningID] = calendarHappeningBrief
		params.SpaceModuleUpdates = append(params.SpaceModuleUpdates,
			update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, happeningID}, calendarHappeningBrief))
	}
	return
}

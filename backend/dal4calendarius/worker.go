package dal4calendarius

import (
	"context"
	"fmt"
	"slices"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

type CalendariusSpaceWorkerParams = dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]

type HappeningWorkerParams struct {
	*CalendariusSpaceWorkerParams
	Happening        dbo4calendarius.HappeningEntry
	HappeningUpdates []update.Update
}

type HappeningWorker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) (err error)

// HappeningWorkerOption adjusts RunHappeningSpaceWorker for one route.
type HappeningWorkerOption uint8

// AllowManagedEntry lets a route run on an entry managed by a registered
// extension (see GuardManagedEntry). Only the participant routes and the show
// entry port pass it.
const AllowManagedEntry HappeningWorkerOption = 1

func RunHappeningSpaceWorker(
	ctx facade.ContextWithUser,
	request dto4calendarius.HappeningRequest,
	happeningWorker HappeningWorker,
	options ...HappeningWorkerOption,
) (err error) {
	return runHappeningSpaceWorker(ctx, request, happeningWorker, nil, options)
}

// RunHappeningSpaceWorkerWithWriteAuthorization is the owning service path.
// The callback executes in the actual transaction before replay or effects on
// every attempt. Ordinary public callers use RunHappeningSpaceWorker instead.
func RunHappeningSpaceWorkerWithWriteAuthorization(ctx facade.ContextWithUser, request dto4calendarius.HappeningRequest, authorize func(context.Context, dal.ReadwriteTransaction) error, worker HappeningWorker, options ...HappeningWorkerOption) error {
	if authorize == nil {
		return facade.ErrUnauthorized
	}
	return runHappeningSpaceWorker(ctx, request, worker, authorize, options)
}

func runHappeningSpaceWorker(
	ctx facade.ContextWithUser,
	request dto4calendarius.HappeningRequest,
	happeningWorker HappeningWorker,
	authorize func(context.Context, dal.ReadwriteTransaction) error,
	options []HappeningWorkerOption,
) (err error) {
	if err = request.Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}
	return RunCalendariusSpaceWorker(ctx, request.SpaceRequest, happeningSpaceWorker(request, happeningWorker, authorize, options))
}

// RunHappeningSpaceWorkerTx is RunHappeningSpaceWorker inside a transaction
// the caller already opened: the same membership check, guards and event
// version bump, with the caller's own reads before and writes after it.
func RunHappeningSpaceWorkerTx(
	ctx facade.ContextWithUser,
	tx dal.ReadwriteTransaction,
	request dto4calendarius.HappeningRequest,
	happeningWorker HappeningWorker,
	options ...HappeningWorkerOption,
) (err error) {
	if err = request.Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}
	return dal4spaceus.RunModuleSpaceWorkerTx(ctx, tx, request.SpaceID, const4calendarius.ExtensionID,
		new(dbo4calendarius.CalendariusSpaceDbo), happeningSpaceWorker(request, happeningWorker, nil, options))
}

// RunHappeningSpaceWorkerTxWithWriteAuthorization is RunHappeningSpaceWorkerTx
// for an explicitly authorized owning service: authorize runs in the caller's
// transaction, before the entry is read, on every attempt, in place of the
// ordinary gated-home refusal. A nil authorize is refused.
func RunHappeningSpaceWorkerTxWithWriteAuthorization(
	ctx facade.ContextWithUser,
	tx dal.ReadwriteTransaction,
	request dto4calendarius.HappeningRequest,
	authorize func(context.Context, dal.ReadwriteTransaction) error,
	happeningWorker HappeningWorker,
	options ...HappeningWorkerOption,
) (err error) {
	if authorize == nil {
		return facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return validation.NewBadRequestError(err)
	}
	return dal4spaceus.RunModuleSpaceWorkerTx(ctx, tx, request.SpaceID, const4calendarius.ExtensionID,
		new(dbo4calendarius.CalendariusSpaceDbo), happeningSpaceWorker(request, happeningWorker, authorize, options))
}

func happeningSpaceWorker(
	request dto4calendarius.HappeningRequest,
	happeningWorker HappeningWorker,
	authorize func(context.Context, dal.ReadwriteTransaction) error,
	options []HappeningWorkerOption,
) func(facade.ContextWithUser, dal.ReadwriteTransaction, *CalendariusSpaceWorkerParams) error {
	return func(
		ctx facade.ContextWithUser,
		tx dal.ReadwriteTransaction,
		moduleSpaceParams *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo],
	) (err error) {
		if authorize != nil {
			if err = authorize(ctx, tx); err != nil {
				return err
			}
		} else if err = CheckUngatedSpaceWrite(moduleSpaceParams.Space.Data); err != nil {
			return err
		}
		params := &HappeningWorkerParams{
			CalendariusSpaceWorkerParams: moduleSpaceParams,
			Happening:                    dbo4calendarius.NewHappeningEntry(request.SpaceID, request.HappeningID),
		}
		if err = tx.Get(ctx, params.Happening.Record); err != nil {
			if record.IsNotFound(err) {
				params.Happening.Data.Type = request.HappeningType
			} else {
				return fmt.Errorf("failed to get happening: %w", err)
			}
		}
		// Every command routed through this legacy worker is an ordinary
		// happening operation. Source-managed tasks use their transaction-bound
		// owner port instead, including completion, rescheduling and removal.
		// Reject before the callback because some legacy callbacks write related
		// records directly without marking HappeningUpdates.
		if params.Happening.Data.SourceLinkedDateTask != nil {
			return validation.NewBadRequestError(fmt.Errorf("source-linked date task must be changed through its source owner"))
		}
		// The same rule for an entry another extension manages as a show:
		// only the routes that pass AllowManagedEntry may touch it.
		if !slices.Contains(options, AllowManagedEntry) {
			if err = GuardManagedEntry(params.Happening.Data); err != nil {
				return err
			}
		}

		if err = happeningWorker(ctx, tx, params); err != nil {
			return err
		}
		if err = SaveHappeningUpdates(ctx, tx, params); err != nil {
			return err
		}
		// The brief is refreshed FROM the happening record, so it may only be
		// written when that record actually exists. On a brief-only path the
		// happening data is a near-empty shell (its type comes from the request,
		// nothing else), and writing it would replace a real brief -- title,
		// slots, prices, participants and all -- with that shell.
		if len(params.SpaceModuleUpdates) == 0 &&
			params.Happening.Record.Exists() &&
			params.Happening.Data.Type == dbo4calendarius.HappeningTypeRecurring &&
			(len(params.HappeningUpdates) > 0 || params.Happening.Record.HasChanged()) &&
			params.SpaceModuleEntry.Data != nil /* Special case when for example we cancel happening on a specific date */ {
			// MB-3: this is the FIFTH full-value brief-write site, and the one
			// backstage/WINDOW-MODEL.md names as "the one a search for 'where
			// is the brief written' is most likely to miss" -- the shared
			// fallback inside RunHappeningSpaceWorker, reached by essentially
			// every happening mutation that appends no SpaceModuleUpdates of
			// its own. The other four went through the shared projection; this
			// one still hand-assembled the brief from two fields, so it wrote a
			// brief with NO tags whenever one had to be created, and left tags
			// STALE when one already existed. The comment on
			// NewCalendarHappeningBriefFromDbo promised that could not happen.
			//
			// Rebuilding the whole brief from the record is not just the fix
			// but the correct shape: the update below is a field-path write
			// that REPLACES the stored value at
			// recurringHappenings.{happeningID}, so anything the assembled
			// value omits is erased -- which is exactly how the participant
			// wipe (v0.6.14) happened, and how the next field added to
			// CalendarHappeningBrief would have been lost here silently.
			recurringHappening := dbo4calendarius.NewCalendarHappeningBriefFromDbo(params.Happening.Data)
			if params.SpaceModuleEntry.Data.RecurringHappenings == nil {
				params.SpaceModuleEntry.Data.RecurringHappenings = make(map[string]*dbo4calendarius.CalendarHappeningBrief)
			}
			params.SpaceModuleEntry.Data.RecurringHappenings[params.Happening.ID] = recurringHappening
			moduleSpaceParams.SpaceModuleUpdates = append(moduleSpaceParams.SpaceModuleUpdates,
				update.ByFieldPath([]string{dbo4calendarius.RecurringHappeningsField, request.HappeningID},
					recurringHappening))
			moduleSpaceParams.SpaceModuleEntry.Record.MarkAsChanged()
		}
		return nil
	}
}

// SaveHappeningUpdates writes params.HappeningUpdates to the happening record,
// bumping an event's version first.
func SaveHappeningUpdates(ctx context.Context, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) (err error) {
	eventMutation := params.Happening.Data.Kind == dbo4calendarius.HappeningKindEvent &&
		(len(params.HappeningUpdates) > 0 || params.Happening.Record.HasChanged())
	if eventMutation {
		if params.Happening.Data.Version >= calendariusmodels.EventHappeningMaxSafeInteger {
			return fmt.Errorf("event Happening version cannot be incremented beyond %d", calendariusmodels.EventHappeningMaxSafeInteger)
		}
		params.Happening.Data.Version++
		params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("version", params.Happening.Data.Version))
		if err = params.Happening.Data.Validate(); err != nil {
			return fmt.Errorf("event Happening is invalid after mutation: %w", err)
		}
	}
	if len(params.HappeningUpdates) > 0 {
		if err = tx.Update(ctx, params.Happening.Key, params.HappeningUpdates); err != nil {
			return fmt.Errorf("failed to update happening record: %w", err)
		}
	}
	return nil
}

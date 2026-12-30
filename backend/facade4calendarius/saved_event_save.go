package facade4calendarius

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/crediterra/money"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	core "github.com/sneat-co/sneat-go-core"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/decimal"
)

const (
	savedEventSetupTool   = "event_setup"
	maxSavedEventContacts = 50
)

// ErrSavedEventNotApplied is a receipt miss. Checking it never applies a change.
var ErrSavedEventNotApplied = fmt.Errorf("%w: saved event details have no matching result", facade.ErrConflict)

// SaveSavedEventSetup atomically adds the reviewed optional details and receipt.
func SaveSavedEventSetup(ctx facade.ContextWithUser, request dto4calendarius.SaveSavedEventSetupRequest, access SavedEventAccess) (dto4calendarius.SaveSavedEventSetupResult, error) {
	return executeSavedEventSetup(ctx, request, access, true, time.Now)
}

// GetSavedEventSetupResult checks an authorized receipt without making a change.
func GetSavedEventSetupResult(ctx facade.ContextWithUser, request dto4calendarius.SaveSavedEventSetupRequest, access SavedEventAccess) (dto4calendarius.SaveSavedEventSetupResult, error) {
	return executeSavedEventSetup(ctx, request, access, false, time.Now)
}

func executeSavedEventSetup(ctx facade.ContextWithUser, request dto4calendarius.SaveSavedEventSetupRequest, access SavedEventAccess, apply bool, now func() time.Time) (result dto4calendarius.SaveSavedEventSetupResult, err error) {
	err = withSavedEventSetupReceipt(ctx, &request, access, true, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, pending *receipts4spaceus.Pending, applied *receipts4spaceus.Applied) error {
		result = dto4calendarius.SaveSavedEventSetupResult{EventID: request.EventID, AlreadyApplied: applied != nil}
		if applied != nil {
			return nil
		}
		if !apply {
			return ErrSavedEventNotApplied
		}
		stillLive := func() error {
			currentTime := now()
			if !request.Review.ExpiresAt.After(currentTime) || request.Review.ExpiresAt.After(currentTime.Add(savedEventReviewDuration)) {
				return fmt.Errorf("%w: saved event confirmation expired or invalid", facade.ErrConflict)
			}
			return nil
		}
		if err := stillLive(); err != nil {
			return err
		}
		if err := applySavedEventSetup(ctx, tx, request, access, stillLive); err != nil {
			return err
		}
		return pending.Save(ctx, tx, request.EventID)
	})
	if err != nil {
		return dto4calendarius.SaveSavedEventSetupResult{}, err
	}
	return result, nil
}

// withSavedEventSetupReceipt authenticates the canonical review and rechecks
// current permissions before looking up its receipt on every attempt. Callers
// that read a result leave the pending receipt unwritten.
func withSavedEventSetupReceipt(ctx facade.ContextWithUser, request *dto4calendarius.SaveSavedEventSetupRequest, access SavedEventAccess, edit bool,
	useReceipt func(facade.ContextWithUser, dal.ReadwriteTransaction, *receipts4spaceus.Pending, *receipts4spaceus.Applied) error,
) error {
	if err := validateSavedEventSave(*request); err != nil {
		return err
	}
	if access == nil {
		return facade.ErrUnauthorized
	}
	request.ContactIDs = slices.Clone(request.ContactIDs)
	slices.Sort(request.ContactIDs)
	if err := access.VerifySavedEventConfirmation(ctx, *request); err != nil {
		return err
	}
	authority := SavedEventAuthority{Edit: edit, ContactsRead: len(request.ContactIDs) != 0}
	return facade.RunReadwriteTransaction(ctx, func(txCtx context.Context, tx dal.ReadwriteTransaction) error {
		ctx := facade.NewContextWithUser(txCtx, ctx.User())
		space := dal4spaceus.NewSpaceWorkerParams(ctx.User(), request.SpaceID)
		if err := authorizeSavedEvent(ctx, tx, space, request.SavedEventKey, authority, access); err != nil {
			return err
		}
		pending, applied, err := receipts4spaceus.Begin(ctx, tx, space, receipts4spaceus.Change{
			ExtID: const4calendarius.ExtensionID, Tool: savedEventSetupTool, RequestID: request.RequestID, Content: request,
		})
		if err != nil {
			return err
		}
		if applied != nil && (len(applied.ResultIDs) != 1 || applied.ResultIDs[0] != request.EventID) {
			return ErrSavedEventUnavailable
		}
		return useReceipt(ctx, tx, pending, applied)
	})
}

func validateSavedEventSave(request dto4calendarius.SaveSavedEventSetupRequest) error {
	if err := validateSavedEventKey(request.SavedEventKey); err != nil {
		return err
	}
	if err := validateSavedEventRequestID(request.RequestID); err != nil {
		return err
	}
	if len(request.ContactIDs) > maxSavedEventContacts || len(request.ContactIDs) == 0 && request.ExpectedCost == nil {
		return fmt.Errorf("%w: select participants or enter an expected cost", facade.ErrBadRequest)
	}
	seen := make(map[string]bool, len(request.ContactIDs))
	for _, id := range request.ContactIDs {
		if len(id) > 150 || !core.IsAlphanumericOrUnderscore(id) || seen[id] {
			return fmt.Errorf("%w: invalid or duplicate participant ID", facade.ErrBadRequest)
		}
		seen[id] = true
	}
	if amount := request.ExpectedCost; amount != nil && !validSavedEventAmount(amount.AmountMinor, amount.Currency) {
		return fmt.Errorf("%w: invalid expected cost amount or currency", facade.ErrBadRequest)
	}
	return nil
}

func validSavedEventAmount(amount int64, currency string) bool {
	return 0 < amount && amount <= calendariusmodels.MaxJavaScriptSafeInteger && (currency == "EUR" || currency == "GBP" || currency == "USD")
}

func applySavedEventSetup(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, request dto4calendarius.SaveSavedEventSetupRequest, access SavedEventAccess, stillLive func() error) error {
	entry := dbo4calendarius.NewHappeningEntry(request.SpaceID, request.EventID)
	schedule, err := loadSavedEvent(ctx, tx, request.SavedEventKey, entry, ctx.User().GetUserID())
	if err != nil {
		return err
	}
	if err = verifySavedEventCreate(ctx, access, request.SavedEventKey, request.CreateToken, entry.Data, schedule); err != nil {
		return err
	}
	current, err := reviewSavedEvent(entry.Data, request.Review.ExpiresAt)
	if err != nil {
		return err
	}
	if current.Version != request.Review.Version || current.PriceRevision != request.Review.PriceRevision || current.StateFingerprint != request.Review.StateFingerprint {
		return fmt.Errorf("%w: saved event changed since review", facade.ErrConflict)
	}
	if request.ExpectedCost != nil && !canAddSavedEventCost(entry.Data, schedule) {
		return fmt.Errorf("%w: expected cost needs a single occurrence with no prior pricing", facade.ErrConflict)
	}
	happeningRequest := dto4calendarius.HappeningRequest{
		SpaceRequest: request.SpaceRequest, HappeningID: request.EventID, HappeningType: dbo4calendarius.HappeningTypeSingle,
	}
	return dal4calendarius.RunHappeningSpaceWorkerTx(ctx, tx, happeningRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		if len(request.ContactIDs) != 0 {
			if err := access.ValidateSavedEventMembers(ctx, tx, params.Space, request.ContactIDs); err != nil {
				return err
			}
			contacts := dto4calendarius.HappeningContactsRequest{HappeningRequest: happeningRequest}
			for _, id := range request.ContactIDs {
				if !savedEventHasParticipant(params.Happening.Data, id) {
					contacts.Contacts = append(contacts.Contacts, dto4calendarius.HappeningContactRef{
						ShortSpaceModuleItemRef: dbo4linkage.ShortSpaceModuleItemRef{ID: id},
					})
				}
			}
			if len(contacts.Contacts) != 0 {
				if err := addParticipantToHappeningTxWorker(ctx, tx, params, contacts); err != nil {
					return err
				}
			}
		}
		// The contact worker has gathered its reads and staged link updates.
		// The price worker or final event update is the first write.
		if err := stillLive(); err != nil {
			return err
		}
		if cost := request.ExpectedCost; cost != nil {
			price := &dbo4calendarius.HappeningPrice{
				Term:            dbo4calendarius.Term{Unit: dbo4calendarius.TermUnitSingle, Length: 1},
				Amount:          money.NewAmount(money.CurrencyCode(cost.Currency), decimal.Decimal64p2(cost.AmountMinor)),
				ExpenseQuantity: 1,
			}
			return setHappeningPricesTx(ctx, tx, params, dto4calendarius.HappeningPricesRequest{
				HappeningRequest: happeningRequest, WithHappeningPrices: dbo4calendarius.WithHappeningPrices{Prices: []*dbo4calendarius.HappeningPrice{price}},
			})
		}
		return nil
	})
}

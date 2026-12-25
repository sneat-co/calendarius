// Copyright (c) 2026 Sneat.co

package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

type FinancialOccurrenceProvider struct{ db dal.DB }

func NewFinancialOccurrenceProvider(db dal.DB) *FinancialOccurrenceProvider {
	return &FinancialOccurrenceProvider{db: db}
}

// ResolveFinancialOccurrence resolves one source occurrence inside a caller-owned
// DALgo transaction. Splitus uses this before inserting a bill, so the selected
// source and the bill are checked against one transaction snapshot.
func (p *FinancialOccurrenceProvider) ResolveFinancialOccurrence(ctx context.Context, tx dal.ReadwriteTransaction, actorUserID string, query calendariusmodels.FinancialOccurrenceQuery, occurrenceID string) (candidate calendariusmodels.FinancialOccurrenceCandidate, err error) {
	if p == nil || p.db == nil || tx == nil {
		return candidate, errors.New("calendarius database and transaction are required")
	}
	if err = query.ValidateForResolve(); err != nil {
		return candidate, err
	}
	if err = calendariusmodels.ValidateFinancialOccurrenceID(occurrenceID); err != nil {
		return candidate, err
	}
	userCtx := facade.NewContextWithUser(ctx, facade.NewUserContext(actorUserID))
	err = dal4spaceus.RunModuleSpaceWorkerTx(userCtx, tx, coretypes.SpaceID(query.SpaceID), const4calendarius.ExtensionID, new(dbo4calendarius.CalendariusSpaceDbo), func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, moduleParams *dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]) error {
		params := &dal4calendarius.HappeningWorkerParams{
			CalendariusSpaceWorkerParams: moduleParams,
			Happening:                    dbo4calendarius.NewHappeningEntry(coretypes.SpaceID(query.SpaceID), query.HappeningID),
		}
		if getErr := params.GetRecords(ctx, tx, params.Happening.Record); getErr != nil {
			if record.IsNotFound(getErr) && !params.Happening.Record.Exists() {
				return calendariusmodels.ErrFinancialOccurrenceNotFound
			}
			return getErr
		}
		if !params.Happening.Record.Exists() || params.Happening.Data.Type != dbo4calendarius.HappeningTypeRecurring || params.Happening.Data.Status != dbo4calendarius.HappeningStatusActive {
			return calendariusmodels.ErrFinancialOccurrenceNotFound
		}
		candidates, listErr := financialOccurrenceCandidates(ctx, tx, params, query)
		if listErr != nil {
			return listErr
		}
		for _, item := range candidates {
			if item.OccurrenceID == occurrenceID {
				candidate = item
				return nil
			}
		}
		return calendariusmodels.ErrFinancialOccurrenceNotFound
	})
	if errors.Is(err, facade.ErrUnauthorized) {
		return candidate, calendariusmodels.ErrFinancialOccurrenceUnauthorized
	}
	return candidate, err
}

func (p *FinancialOccurrenceProvider) ListFinancialOccurrences(ctx context.Context, actorUserID string, query calendariusmodels.FinancialOccurrenceQuery) (result []calendariusmodels.FinancialOccurrenceCandidate, err error) {
	if p == nil || p.db == nil {
		return nil, errors.New("calendarius database is required")
	}
	if err = query.Validate(); err != nil {
		return nil, err
	}
	result = make([]calendariusmodels.FinancialOccurrenceCandidate, 0)
	if query.HappeningID == "" {
		return p.listFinancialOccurrencesForSpace(ctx, actorUserID, query)
	}
	request := dto4calendarius.HappeningRequest{
		SpaceRequest:  dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(query.SpaceID)},
		HappeningID:   query.HappeningID,
		HappeningType: dbo4calendarius.HappeningTypeRecurring,
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, p.db), actorUserID)
	// A read: membership-checked but not write-fenced, so a member of a
	// product-gated home can still list. The entry guards that apply to the
	// ordinary happening worker are kept.
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, moduleParams *dal4calendarius.CalendariusSpaceWorkerParams) error {
		// The runner checks membership only before the transaction: check it again here.
		if err := moduleParams.GetRecords(ctx, tx); err != nil {
			return err
		}
		params := &dal4calendarius.HappeningWorkerParams{CalendariusSpaceWorkerParams: moduleParams, Happening: dbo4calendarius.NewHappeningEntry(request.SpaceID, request.HappeningID)}
		if getErr := tx.Get(ctx, params.Happening.Record); getErr != nil && !record.IsNotFound(getErr) {
			return fmt.Errorf("failed to get happening: %w", getErr)
		}
		if params.Happening.Data.SourceLinkedDateTask != nil {
			return validation.NewBadRequestError(errors.New("source-linked date task must be changed through its source owner"))
		}
		if err := dal4calendarius.GuardManagedEntry(params.Happening.Data); err != nil {
			return err
		}
		if !params.Happening.Record.Exists() || params.Happening.Data.Type != dbo4calendarius.HappeningTypeRecurring || params.Happening.Data.Status != dbo4calendarius.HappeningStatusActive {
			return calendariusmodels.ErrFinancialOccurrenceNotFound
		}
		result, err = financialOccurrenceCandidates(ctx, tx, params, query)
		return err
	})
	if errors.Is(err, facade.ErrUnauthorized) {
		return nil, calendariusmodels.ErrFinancialOccurrenceUnauthorized
	}
	return result, err
}

func (p *FinancialOccurrenceProvider) listFinancialOccurrencesForSpace(ctx context.Context, actorUserID string, query calendariusmodels.FinancialOccurrenceQuery) (result []calendariusmodels.FinancialOccurrenceCandidate, err error) {
	result = make([]calendariusmodels.FinancialOccurrenceCandidate, 0)
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, p.db), actorUserID)
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(query.SpaceID)}, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, moduleParams *dal4calendarius.CalendariusSpaceWorkerParams) error {
		// The runner checks membership only before the transaction: check it again here.
		if err := moduleParams.GetRecords(ctx, tx); err != nil {
			return err
		}
		briefs := moduleParams.SpaceModuleEntry.Data.RecurringHappenings
		happeningIDs := make([]string, 0, len(briefs))
		for happeningID := range briefs {
			happeningIDs = append(happeningIDs, happeningID)
		}
		sort.Strings(happeningIDs)
		tooBroad := len(happeningIDs) > calendariusmodels.MaxFinancialOccurrenceSources
		if tooBroad {
			happeningIDs = happeningIDs[:calendariusmodels.MaxFinancialOccurrenceSources]
		}
		entries := make([]dbo4calendarius.HappeningEntry, len(happeningIDs))
		records := make([]record.Record, len(happeningIDs))
		for i, happeningID := range happeningIDs {
			entries[i] = dbo4calendarius.NewHappeningEntry(coretypes.SpaceID(query.SpaceID), happeningID)
			records[i] = entries[i].Record
		}
		if len(records) > 0 {
			if getErr := tx.GetMulti(ctx, records); getErr != nil && !record.IsNotFound(getErr) {
				return fmt.Errorf("load financial occurrence sources: %w", getErr)
			}
		}
		paramsByHappening := make([]*dal4calendarius.HappeningWorkerParams, 0, len(entries))
		for i := range entries {
			entry := &entries[i]
			if !entry.Record.Exists() || entry.Data.Type != dbo4calendarius.HappeningTypeRecurring || entry.Data.Status != dbo4calendarius.HappeningStatusActive {
				continue
			}
			paramsByHappening = append(paramsByHappening, &dal4calendarius.HappeningWorkerParams{CalendariusSpaceWorkerParams: moduleParams, Happening: *entry})
		}
		days, loadErr := loadFinancialOccurrenceDays(ctx, tx, paramsByHappening, query)
		if loadErr != nil {
			return loadErr
		}
		for _, params := range paramsByHappening {
			candidates := financialOccurrenceCandidatesWithDays(params, query, days)
			if len(result)+len(candidates) > calendariusmodels.MaxFinancialOccurrenceResults {
				remaining := calendariusmodels.MaxFinancialOccurrenceResults - len(result)
				result = append(result, candidates[:remaining]...)
				return calendariusmodels.ErrFinancialOccurrenceQueryTooBroad
			}
			result = append(result, candidates...)
		}
		if tooBroad {
			return calendariusmodels.ErrFinancialOccurrenceQueryTooBroad
		}
		return nil
	})
	if errors.Is(err, facade.ErrUnauthorized) {
		return nil, calendariusmodels.ErrFinancialOccurrenceUnauthorized
	}
	return result, err
}

func financialOccurrenceCandidates(ctx context.Context, tx dal.ReadTransaction, params *dal4calendarius.HappeningWorkerParams, query calendariusmodels.FinancialOccurrenceQuery) ([]calendariusmodels.FinancialOccurrenceCandidate, error) {
	days, err := loadFinancialOccurrenceDays(ctx, tx, []*dal4calendarius.HappeningWorkerParams{params}, query)
	if err != nil {
		return nil, err
	}
	return financialOccurrenceCandidatesWithDays(params, query, days), nil
}

func financialOccurrenceCandidatesWithDays(params *dal4calendarius.HappeningWorkerParams, query calendariusmodels.FinancialOccurrenceQuery, days map[string]*dbo4calendarius.CalendarDayDbo) []calendariusmodels.FinancialOccurrenceCandidate {
	location := time.UTC
	if query.Timezone != "" {
		location, _ = time.LoadLocation(query.Timezone)
	}
	from, _ := time.ParseInLocation("2006-01-02", query.FromDate, location)
	to, _ := time.ParseInLocation("2006-01-02", query.ToDate, location)
	after := to.AddDate(0, 0, 1)
	price, availability, unavailableReason := financialOccurrencePrice(params.Happening.Data.Prices)
	if price != nil && price.Term.Unit == dbo4calendarius.TermUnitMonth && price.Term.Length == 1 {
		return monthlyFinancialCandidates(params, price, availability, unavailableReason, from, to)
	}
	// Financial projections retain canceled attendance because cancellation
	// does not establish that the fee was waived. The occurrence remains with
	// an explicit unknown financial effect for the consumer to explain.
	expanded := dbo4calendarius.Occurrences(params.Happening.Data.Slots, nil, from, after, location)
	result := make([]calendariusmodels.FinancialOccurrenceCandidate, 0, len(expanded))
	for _, occurrence := range expanded {
		date := occurrence.Start.In(location).Format("2006-01-02")
		candidate := financialCandidateBase(params, price, availability, unavailableReason)
		candidate.SlotID = occurrence.SlotID
		candidate.ContactLinks = financialContactLinks(params, occurrence.SlotID)
		candidate.ScheduledDate = date
		candidate.PeriodStartDate, candidate.PeriodEndDate = date, date
		candidate.OccurrenceID = occurrence.SlotID + "@" + date
		if slotAdjustment := params.Happening.Data.Adjustments.Slots[occurrence.SlotID]; slotAdjustment != nil && slotAdjustment.Cancellation != nil && slotAdjustment.Adjustment != nil && slotAdjustment.Adjustment.Start.Date == date {
			candidate.CancellationFinancialEffect = calendariusmodels.CancellationFinancialEffectUnknown
		}
		if adjustment, slot := days[date].GetAdjustment(params.Happening.ID, occurrence.SlotID); adjustment != nil && slot != nil && slot.Cancellation != nil {
			candidate.CancellationFinancialEffect = calendariusmodels.CancellationFinancialEffectUnknown
		}
		result = append(result, candidate)
	}
	return result
}

func loadFinancialOccurrenceDays(ctx context.Context, tx dal.ReadTransaction, sources []*dal4calendarius.HappeningWorkerParams, query calendariusmodels.FinancialOccurrenceQuery) (map[string]*dbo4calendarius.CalendarDayDbo, error) {
	location := time.UTC
	if query.Timezone != "" {
		location, _ = time.LoadLocation(query.Timezone)
	}
	from, _ := time.ParseInLocation(time.DateOnly, query.FromDate, location)
	to, _ := time.ParseInLocation(time.DateOnly, query.ToDate, location)
	days := make(map[string]*dbo4calendarius.CalendarDayDbo)
	records := make([]record.Record, 0)
	for _, params := range sources {
		price, _, _ := financialOccurrencePrice(params.Happening.Data.Prices)
		if price != nil && price.Term.Unit == dbo4calendarius.TermUnitMonth && price.Term.Length == 1 {
			continue
		}
		for _, occurrence := range dbo4calendarius.Occurrences(params.Happening.Data.Slots, nil, from, to.AddDate(0, 0, 1), location) {
			date := occurrence.Start.In(location).Format(time.DateOnly)
			if _, exists := days[date]; exists {
				continue
			}
			day := new(dbo4calendarius.CalendarDayDbo)
			days[date] = day
			records = append(records, record.NewRecordWithData(dbo4calendarius.NewCalendarDayKey(coretypes.SpaceID(query.SpaceID), date), day))
		}
	}
	if len(records) > 0 {
		if err := tx.GetMulti(ctx, records); err != nil && !record.IsNotFound(err) {
			return nil, fmt.Errorf("load calendar-day financial effects: %w", err)
		}
	}
	return days, nil
}

const maxFinancialMinor = int64(9_007_199_254_740_991)

func financialOccurrencePrice(prices []*dbo4calendarius.HappeningPrice) (*dbo4calendarius.HappeningPrice, calendariusmodels.FinancialPricingAvailability, string) {
	expensePrices := make([]*dbo4calendarius.HappeningPrice, 0, len(prices))
	for _, price := range prices {
		if price == nil {
			return nil, calendariusmodels.FinancialPricingUnsupported, "invalid_price"
		}
		if price.ExpenseQuantity < 0 {
			return nil, calendariusmodels.FinancialPricingUnsupported, "invalid_quantity"
		}
		if price.ExpenseQuantity > 0 {
			expensePrices = append(expensePrices, price)
		}
	}
	if len(expensePrices) == 0 {
		return nil, calendariusmodels.FinancialPricingUnsupported, "not_expense"
	}
	if len(expensePrices) != 1 {
		return nil, calendariusmodels.FinancialPricingAmbiguous, "multiple_expense_prices"
	}
	price := expensePrices[0]
	if price.Term.Length != 1 || (price.Term.Unit != dbo4calendarius.TermUnitSingle && price.Term.Unit != dbo4calendarius.TermUnitMonth) {
		return nil, calendariusmodels.FinancialPricingUnsupported, "unsupported_term"
	}
	switch price.Amount.Currency {
	case "EUR", "GBP", "USD":
	default:
		return nil, calendariusmodels.FinancialPricingUnsupported, "unsupported_currency"
	}
	amount, quantity := int64(price.Amount.Value), int64(price.ExpenseQuantity)
	if amount <= 0 || amount > maxFinancialMinor {
		return nil, calendariusmodels.FinancialPricingUnsupported, "invalid_amount"
	}
	if quantity <= 0 || quantity > maxFinancialMinor || amount > maxFinancialMinor/quantity {
		return nil, calendariusmodels.FinancialPricingUnsupported, "unsafe_quantity"
	}
	return price, calendariusmodels.FinancialPricingAvailable, ""
}

func financialCandidateBase(params *dal4calendarius.HappeningWorkerParams, price *dbo4calendarius.HappeningPrice, availability calendariusmodels.FinancialPricingAvailability, unavailableReason string) calendariusmodels.FinancialOccurrenceCandidate {
	candidate := calendariusmodels.FinancialOccurrenceCandidate{HappeningID: params.Happening.ID, Title: params.Happening.Data.Title, PriceRevision: params.Happening.Data.PriceRevision, AssetIDs: sameSpaceAssetIDs(params), ContactLinks: financialContactLinks(params, ""), PricingAvailability: availability, PricingUnavailableReason: unavailableReason}
	if price == nil {
		return candidate
	}
	quantity := int64(price.ExpenseQuantity)
	amount := int64(price.Amount.Value)
	if quantity <= 0 || amount <= 0 || amount > maxFinancialMinor/quantity {
		candidate.PricingAvailability = calendariusmodels.FinancialPricingUnsupported
		candidate.PricingUnavailableReason = "unsafe_total"
		return candidate
	}
	expected := amount * quantity
	candidate.PriceID, candidate.Currency, candidate.ExpectedMinor = price.ID, string(price.Amount.Currency), &expected
	return candidate
}

func financialContactLinks(params *dal4calendarius.HappeningWorkerParams, slotID string) []calendariusmodels.FinancialOccurrenceContactLink {
	rolesByContact := make(map[string]map[string]struct{})
	add := func(items map[string]*dbo4linkage.RelatedItem) {
		for ref, item := range items {
			contactID := ref
			if separator := strings.LastIndexByte(ref, '@'); separator >= 0 {
				if separator == 0 || ref[separator+1:] != string(params.Space.ID) {
					continue
				}
				contactID = ref[:separator]
			}
			if contactID == "" {
				continue
			}
			roles := rolesByContact[contactID]
			if roles == nil {
				roles = make(map[string]struct{})
				rolesByContact[contactID] = roles
			}
			if item == nil || len(item.RolesOfItem) == 0 {
				roles[dbo4calendarius.HappeningParticipantRoleParticipant] = struct{}{}
			} else {
				for role := range item.RolesOfItem {
					roles[role] = struct{}{}
				}
			}
		}
	}
	add(params.Happening.Data.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID])
	if slotID != "" {
		if slot := params.Happening.Data.Slots[slotID]; slot != nil {
			add(slot.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID])
		}
	}
	contactIDs := make([]string, 0, len(rolesByContact))
	for contactID := range rolesByContact {
		contactIDs = append(contactIDs, contactID)
	}
	sort.Strings(contactIDs)
	result := make([]calendariusmodels.FinancialOccurrenceContactLink, 0, len(contactIDs))
	for _, contactID := range contactIDs {
		roles := make([]string, 0, len(rolesByContact[contactID]))
		for role := range rolesByContact[contactID] {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		result = append(result, calendariusmodels.FinancialOccurrenceContactLink{ContactID: contactID, Roles: roles})
	}
	return result
}

func sameSpaceAssetIDs(params *dal4calendarius.HappeningWorkerParams) []string {
	items := params.Happening.Data.Related["assetus"]["assets"]
	assetIDs := make([]string, 0, len(items))
	for ref := range items {
		separator := strings.LastIndexByte(ref, '@')
		if separator <= 0 || ref[separator+1:] != string(params.Space.ID) {
			continue
		}
		assetIDs = append(assetIDs, ref[:separator])
	}
	sort.Strings(assetIDs)
	return assetIDs
}

func monthlyFinancialCandidates(params *dal4calendarius.HappeningWorkerParams, price *dbo4calendarius.HappeningPrice, availability calendariusmodels.FinancialPricingAvailability, unavailableReason string, from, to time.Time) []calendariusmodels.FinancialOccurrenceCandidate {
	month := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, from.Location())
	last := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, to.Location())
	var result []calendariusmodels.FinancialOccurrenceCandidate
	for !month.After(last) {
		monthEnd := month.AddDate(0, 1, 0).AddDate(0, 0, -1)
		if !happeningActiveDuring(params.Happening.Data.Slots, month, monthEnd) {
			month = month.AddDate(0, 1, 0)
			continue
		}
		candidate := financialCandidateBase(params, price, availability, unavailableReason)
		candidate.OccurrenceID = "month:" + month.Format("2006-01")
		candidate.PeriodStartDate = month.Format("2006-01-02")
		candidate.PeriodEndDate = monthEnd.Format("2006-01-02")
		// A monthly price establishes expected economic cost, but Calendarius
		// does not know the invoice or cash-due date.
		result = append(result, candidate)
		month = month.AddDate(0, 1, 0)
	}
	return result
}

func happeningActiveDuring(slots map[string]*dbo4calendarius.HappeningSlot, from, to time.Time) bool {
	for _, slot := range slots {
		if slot == nil {
			continue
		}
		if slot.Start.Date != "" {
			start, err := time.ParseInLocation(time.DateOnly, slot.Start.Date, from.Location())
			if err != nil || start.After(to) {
				continue
			}
		}
		if slot.End.Date != "" {
			end, err := time.ParseInLocation(time.DateOnly, slot.End.Date, from.Location())
			if err != nil || end.Before(from) {
				continue
			}
		}
		return true
	}
	return false
}

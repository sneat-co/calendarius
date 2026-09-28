package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

type financialCommitmentCursor struct {
	SpaceID      string `json:"spaceID"`
	FromMonthISO string `json:"fromMonthISO"`
	Months       int    `json:"months"`
	Offset       int    `json:"offset"`
	SourceDigest string `json:"sourceDigest"`
}

func (p *FinancialOccurrenceProvider) ListFinancialCommitments(ctx context.Context, actorUserID string, query calendariusmodels.FinancialCommitmentQuery) (page calendariusmodels.FinancialCommitmentPage, err error) {
	page.Facts = make([]calendariusmodels.FinancialCommitmentFact, 0)
	if p == nil || p.db == nil {
		return page, errors.New("calendarius database is required")
	}
	if err = query.Validate(); err != nil {
		return page, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, p.db), actorUserID)
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(query.SpaceID)}, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, moduleParams *dal4calendarius.CalendariusSpaceWorkerParams) error {
		happeningIDs := make([]string, 0, len(moduleParams.SpaceModuleEntry.Data.RecurringHappenings))
		for happeningID := range moduleParams.SpaceModuleEntry.Data.RecurringHappenings {
			happeningIDs = append(happeningIDs, happeningID)
		}
		sort.Strings(happeningIDs)
		digest := financialCommitmentSourceDigest(happeningIDs, moduleParams.SpaceModuleEntry.Data.RecurringHappenings)
		offset, cursorErr := decodeFinancialCommitmentCursor(query, digest)
		if cursorErr != nil {
			return cursorErr
		}
		if offset > len(happeningIDs) {
			return errors.New("financial commitment cursor is stale")
		}
		end := min(offset+query.PageSize, len(happeningIDs))
		entries := make([]dbo4calendarius.HappeningEntry, end-offset)
		records := make([]record.Record, len(entries))
		for i, happeningID := range happeningIDs[offset:end] {
			entries[i] = dbo4calendarius.NewHappeningEntry(coretypes.SpaceID(query.SpaceID), happeningID)
			records[i] = entries[i].Record
		}
		if len(records) > 0 {
			if getErr := tx.GetMulti(ctx, records); getErr != nil && !record.IsNotFound(getErr) {
				return fmt.Errorf("load financial commitment sources: %w", getErr)
			}
		}
		params := make([]*dal4calendarius.HappeningWorkerParams, 0, len(entries))
		for i := range entries {
			entry := &entries[i]
			if !entry.Record.Exists() || entry.Data.Type != dbo4calendarius.HappeningTypeRecurring || entry.Data.Status != dbo4calendarius.HappeningStatusActive {
				continue
			}
			params = append(params, &dal4calendarius.HappeningWorkerParams{CalendariusSpaceWorkerParams: moduleParams, Happening: *entry})
		}
		from, _ := time.Parse("2006-01", query.FromMonthISO)
		exclusiveEnd := from.AddDate(0, query.Months, 0)
		occurrenceQuery := calendariusmodels.FinancialOccurrenceQuery{SpaceID: query.SpaceID, FromDate: from.Format(time.DateOnly), ToDate: exclusiveEnd.AddDate(0, 0, -1).Format(time.DateOnly)}
		days, loadErr := loadFinancialOccurrenceDays(ctx, tx, params, occurrenceQuery)
		if loadErr != nil {
			return loadErr
		}
		for _, source := range params {
			fact := financialCommitmentFact(source, from, exclusiveEnd, days)
			if validateErr := fact.Validate(); validateErr != nil {
				return fmt.Errorf("invalid financial commitment source %s: %w", source.Happening.ID, validateErr)
			}
			page.Facts = append(page.Facts, fact)
		}
		if end < len(happeningIDs) {
			page.HasMore = true
			page.NextCursor = encodeFinancialCommitmentCursor(query, end, digest)
		}
		return page.Validate()
	})
	if errors.Is(err, facade.ErrUnauthorized) {
		return calendariusmodels.FinancialCommitmentPage{Facts: make([]calendariusmodels.FinancialCommitmentFact, 0)}, calendariusmodels.ErrFinancialOccurrenceUnauthorized
	}
	return page, err
}

func financialCommitmentFact(params *dal4calendarius.HappeningWorkerParams, from, exclusiveEnd time.Time, days map[string]*dbo4calendarius.CalendarDayDbo) calendariusmodels.FinancialCommitmentFact {
	fact := calendariusmodels.FinancialCommitmentFact{
		SpaceID:       string(params.Space.ID),
		HappeningID:   params.Happening.ID,
		Title:         params.Happening.Data.Title,
		PriceRevision: int(params.Happening.Data.PriceRevision),
		AssetIDs:      sameSpaceAssetIDs(params),
		ContactLinks:  commitmentContactLinks(financialContactLinks(params, "")),
		Prices:        make([]calendariusmodels.FinancialCommitmentPriceFact, 0),
		Occurrences:   make([]calendariusmodels.FinancialCommitmentOccurrenceFact, 0),
		Diagnostics:   make([]string, 0),
	}
	for _, price := range params.Happening.Data.Prices {
		if price == nil || price.ExpenseQuantity <= 0 {
			continue
		}
		if price.ID == "" || price.Amount.Value < 0 || int64(price.Amount.Value) > calendariusmodels.MaxJavaScriptSafeInteger {
			fact.Diagnostics = append(fact.Diagnostics, "invalid_expense_price")
			continue
		}
		priceFact := calendariusmodels.FinancialCommitmentPriceFact{
			PriceID:         price.ID,
			AmountMinor:     int64(price.Amount.Value),
			Currency:        string(price.Amount.Currency),
			ExpenseQuantity: int64(price.ExpenseQuantity),
			Term:            calendariusmodels.FinancialCommitmentTerm{Unit: string(price.Term.Unit), Length: int64(price.Term.Length)},
			Periods:         make([]calendariusmodels.FinancialCommitmentPeriodFact, 0),
		}
		if price.Term.Unit != dbo4calendarius.TermUnitSingle {
			for month := from; month.Before(exclusiveEnd); month = month.AddDate(0, 1, 0) {
				monthEnd := month.AddDate(0, 1, -1)
				if !happeningActiveDuring(params.Happening.Data.Slots, month, monthEnd) {
					continue
				}
				priceFact.Periods = append(priceFact.Periods, calendariusmodels.FinancialCommitmentPeriodFact{OccurrenceID: "month:" + month.Format("2006-01"), PeriodStartDate: month.Format(time.DateOnly), PeriodEndDate: monthEnd.Format(time.DateOnly)})
			}
		}
		fact.Prices = append(fact.Prices, priceFact)
	}
	sort.Slice(fact.Prices, func(i, j int) bool { return fact.Prices[i].PriceID < fact.Prices[j].PriceID })
	expanded := dbo4calendarius.Occurrences(params.Happening.Data.Slots, nil, from, exclusiveEnd, time.UTC)
	for _, occurrence := range expanded {
		if len(fact.Occurrences) == calendariusmodels.MaxFinancialCommitmentOccurrencesPerFact {
			fact.OccurrencesIncompleteReason = "occurrence_limit"
			break
		}
		date := occurrence.Start.UTC().Format(time.DateOnly)
		item := calendariusmodels.FinancialCommitmentOccurrenceFact{OccurrenceID: occurrence.SlotID + "@" + date, SlotID: occurrence.SlotID, ScheduledDate: date, EffectiveDate: date, ContactLinks: commitmentContactLinks(financialContactLinks(params, occurrence.SlotID)), Diagnostics: make([]string, 0)}
		if day := days[date]; day != nil {
			if adjustment, slot := day.GetAdjustment(params.Happening.ID, occurrence.SlotID); adjustment != nil && slot != nil {
				if slot.Cancellation != nil {
					item.CancellationFinancialEffect = "unknown"
				}
				if slot.Adjustment != nil && slot.Adjustment.Start.Date != "" && slot.Adjustment.Start.Date != date {
					item.EffectiveDate = slot.Adjustment.Start.Date
					item.DateAdjustmentFinancialEffect = "unknown"
				}
			}
		}
		fact.Occurrences = append(fact.Occurrences, item)
	}
	return fact
}

func commitmentContactLinks(source []calendariusmodels.FinancialOccurrenceContactLink) []calendariusmodels.FinancialCommitmentContactLink {
	result := make([]calendariusmodels.FinancialCommitmentContactLink, len(source))
	for i, link := range source {
		result[i] = calendariusmodels.FinancialCommitmentContactLink{ContactID: link.ContactID, Roles: append([]string(nil), link.Roles...)}
	}
	return result
}

func financialCommitmentSourceDigest(ids []string, briefs any) string {
	b, _ := json.Marshal(struct {
		IDs    []string `json:"ids"`
		Briefs any      `json:"briefs"`
	}{IDs: ids, Briefs: briefs})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func encodeFinancialCommitmentCursor(query calendariusmodels.FinancialCommitmentQuery, offset int, digest string) string {
	b, _ := json.Marshal(financialCommitmentCursor{SpaceID: query.SpaceID, FromMonthISO: query.FromMonthISO, Months: query.Months, Offset: offset, SourceDigest: digest})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeFinancialCommitmentCursor(query calendariusmodels.FinancialCommitmentQuery, digest string) (int, error) {
	if query.Cursor == "" {
		return 0, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(query.Cursor)
	if err != nil {
		return 0, errors.New("invalid financial commitment cursor")
	}
	var cursor financialCommitmentCursor
	if err = json.Unmarshal(b, &cursor); err != nil || cursor.SpaceID != query.SpaceID || cursor.FromMonthISO != query.FromMonthISO || cursor.Months != query.Months || cursor.Offset < 0 || cursor.SourceDigest != digest {
		return 0, errors.New("financial commitment cursor is stale or belongs to another query")
	}
	return cursor.Offset, nil
}

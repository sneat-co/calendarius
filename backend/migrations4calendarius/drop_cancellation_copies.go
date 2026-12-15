// Package migrations4calendarius holds one-off, idempotent data repairs of
// Calendarius records. Each is an exported function over a dal.DB; a host
// command (such as those under sneat-go/cmd) supplies the database and
// prints the result.
package migrations4calendarius

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// DropCancellationCopiesOptions configures DropCancellationCopies. The zero
// value is a dry run.
type DropCancellationCopiesOptions struct {
	// Apply writes the changes. Without it nothing is written, and the
	// result lists what a run with Apply would change.
	Apply bool
}

// SlotOccurrence names one slot adjustment on a calendar day record:
// spaces/{SpaceID}/ext/calendarius/days/{Date}, HappeningID, SlotID.
type SlotOccurrence struct {
	SpaceID, Date, HappeningID, SlotID string
}

// SkippedDay is a day record the cleanup left alone, and why.
type SkippedDay struct {
	SpaceID, Date, Reason string
}

// DropCancellationCopiesResult is what DropCancellationCopies found and did.
type DropCancellationCopiesResult struct {
	Applied bool
	// DaysScanned counts the Calendarius day records found: the control
	// that tells "nothing to drop" from a scan that matched nothing.
	DaysScanned int
	// Candidates counts slot adjustments holding both a cancellation and a
	// stored slot.
	Candidates int
	// Dropped are the copies removed (or, in a dry run, to be removed): each
	// equals its happening's current weekly slot with the date swapped in.
	Dropped []SlotOccurrence
	// Ambiguous are stored slots next to a cancellation that differ from the
	// current weekly slot (or whose happening or slot is gone). A copy whose
	// series has changed since cannot be told from a real time change, so
	// these stay.
	Ambiguous []SlotOccurrence
	// Skipped are day records not processed (gone since the scan, or not
	// valid after the change).
	Skipped []SkippedDay
}

// DropCancellationCopies removes the copies of the weekly slot that earlier
// releases stored next to a single-date cancellation on Calendarius day
// records (founder ruling 2026-12-15: a one-off cleanup at deploy).
//
// A slot adjustment's stored slot is dropped only when the adjustment also
// holds a cancellation and the stored slot equals, as JSON, the happening's
// current slot with the occurrence date swapped in. Everything else on the
// adjustment (the cancellation, reservations, applied request IDs) stays,
// and nothing outside day records (such as HappeningDbo.Adjustments) is
// touched. Each day record is re-read and changed in its own transaction, so
// the cleanup is idempotent and safe to re-run.
//
// It is a dry run unless options.Apply is set. Run it after the release that
// stops storing copies is deployed everywhere, and once more after the
// rollout window. Copies whose series already changed stay as overrides
// (Ambiguous).
func DropCancellationCopies(ctx context.Context, db dal.DB, options DropCancellationCopiesOptions) (result DropCancellationCopiesResult, err error) {
	result.Applied = options.Apply
	keys, err := listDayKeys(ctx, db)
	if err != nil {
		return result, fmt.Errorf("failed to list calendar day records: %w", err)
	}
	for _, key := range keys {
		spaceID, date, ok := calendarDayOf(key)
		if !ok {
			continue // a "days" record of another module
		}
		result.DaysScanned++
		var day dayCleanup
		if options.Apply {
			err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				day, err = planDay(ctx, tx, spaceID, date)
				if err != nil || day.skipped != "" || len(day.dropped) == 0 {
					return err
				}
				return tx.Set(ctx, day.entry.Record)
			})
		} else {
			day, err = planDay(ctx, db, spaceID, date)
		}
		if err != nil {
			return result, fmt.Errorf("calendar day %s of space %s: %w", date, spaceID, err)
		}
		if day.skipped != "" {
			result.Skipped = append(result.Skipped, SkippedDay{SpaceID: string(spaceID), Date: date, Reason: day.skipped})
			continue
		}
		result.Candidates += day.candidates
		result.Dropped = append(result.Dropped, day.dropped...)
		result.Ambiguous = append(result.Ambiguous, day.ambiguous...)
	}
	return result, nil
}

// listDayKeys lists the keys of every "days" record (a keys-only,
// unfiltered collection-group query: day records live under
// spaces/{spaceID}/ext/calendarius/days, and a filtered or ordered
// collection-group query would need an index).
var listDayKeys = func(ctx context.Context, db dal.DB) ([]*dalrecord.Key, error) {
	query := dal.From(dal.NewCollectionGroupRef(dbo4calendarius.DaysCollection, "")).
		NewQuery().
		SelectKeysOnly(reflect.String)
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, query, db)
	if err != nil {
		return nil, err
	}
	keys := make([]*dalrecord.Key, len(records))
	for i, r := range records {
		keys[i] = r.Key()
	}
	return keys, nil
}

// calendarDayOf returns the space and date of a Calendarius day record key,
// or ok=false for any other key (another module's "days" collection).
func calendarDayOf(key *dalrecord.Key) (spaceID coretypes.SpaceID, date string, ok bool) {
	date, _ = key.ID.(string)
	module := key.Parent()
	if date == "" || module == nil || module.Parent() == nil {
		return "", "", false
	}
	id, _ := module.Parent().ID.(string)
	if calendariusmodels.ValidateRecurringSpaceID(id) != nil {
		return "", "", false
	}
	spaceID = coretypes.SpaceID(id)
	if dbo4calendarius.NewCalendarDayKey(spaceID, date).String() != key.String() {
		return "", "", false
	}
	return spaceID, date, true
}

// dayCleanup is planDay's verdict on one day record.
type dayCleanup struct {
	entry              dbo4calendarius.CalendarDayEntry
	candidates         int
	dropped, ambiguous []SlotOccurrence
	skipped            string
}

// planDay reads the day record and the happenings of its cancelled slot
// adjustments that hold a stored slot, and drops (in entry) every stored
// slot equal to its happening's current slot with the date swapped in.
func planDay(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, date string) (day dayCleanup, err error) {
	day.entry = dbo4calendarius.NewCalendarDayEntry(spaceID, date)
	if err = reader.Get(ctx, day.entry.Record); err != nil {
		if dalrecord.IsNotFound(err) {
			day.skipped = "gone since the scan"
			return day, nil
		}
		return day, err
	}
	happenings := make(map[string]dbo4calendarius.HappeningEntry)
	var records []dalrecord.Record
	var candidates []SlotOccurrence
	for happeningID, happeningAdjustment := range day.entry.Data.HappeningAdjustments {
		if happeningAdjustment == nil {
			continue
		}
		for slotID, adjustment := range happeningAdjustment.Slots {
			if adjustment == nil || adjustment.Cancellation == nil || adjustment.Adjustment == nil {
				continue
			}
			candidates = append(candidates, SlotOccurrence{SpaceID: string(spaceID), Date: date, HappeningID: happeningID, SlotID: slotID})
			if _, ok := happenings[happeningID]; !ok {
				happening := dbo4calendarius.NewHappeningEntry(spaceID, happeningID)
				happenings[happeningID] = happening
				records = append(records, happening.Record)
			}
		}
	}
	day.candidates = len(candidates)
	if len(candidates) == 0 {
		return day, nil
	}
	if err = reader.GetMulti(ctx, records); err != nil {
		return day, fmt.Errorf("failed to read happenings: %w", err)
	}
	slices.SortFunc(candidates, func(a, b SlotOccurrence) int {
		return strings.Compare(a.HappeningID+"/"+a.SlotID, b.HappeningID+"/"+b.SlotID)
	})
	for _, c := range candidates {
		_, adjustment := day.entry.Data.GetAdjustment(c.HappeningID, c.SlotID)
		if happening := happenings[c.HappeningID]; happening.Record.Exists() && isSeriesCopy(adjustment.Adjustment, happening.Data.GetSlot(c.SlotID), date) {
			adjustment.Adjustment = nil
			day.dropped = append(day.dropped, c)
		} else {
			day.ambiguous = append(day.ambiguous, c)
		}
	}
	if len(day.dropped) > 0 {
		if err = day.entry.Data.Validate(); err != nil {
			return dayCleanup{skipped: "not valid after the change: " + err.Error()}, nil
		}
	}
	return day, nil
}

// isSeriesCopy reports whether stored equals slot with date swapped in.
func isSeriesCopy(stored, slot *dbo4calendarius.HappeningSlot, date string) bool {
	if slot == nil {
		return false
	}
	expected := *slot
	expected.Start.Date = date
	got, _ := json.Marshal(stored)
	want, _ := json.Marshal(&expected)
	return bytes.Equal(got, want)
}

// WriteReport prints the result for an operator: counts first, then each
// dropped, ambiguous and skipped entry.
func (r DropCancellationCopiesResult) WriteReport(w io.Writer) error {
	mode, verb := "DRY RUN: nothing was written", "would drop"
	if r.Applied {
		mode, verb = "APPLIED", "dropped"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "mode:         %s\n", mode)
	fmt.Fprintf(&b, "day records:  %d scanned\n", r.DaysScanned)
	fmt.Fprintf(&b, "candidates:   %d (a cancellation next to a stored slot)\n", r.Candidates)
	fmt.Fprintf(&b, "%-13s %d\n", verb+":", len(r.Dropped))
	fmt.Fprintf(&b, "ambiguous:    %d (kept: differs from the current weekly slot)\n", len(r.Ambiguous))
	fmt.Fprintf(&b, "skipped days: %d\n", len(r.Skipped))
	for _, list := range []struct {
		title string
		items []SlotOccurrence
	}{{verb, r.Dropped}, {"ambiguous", r.Ambiguous}} {
		for _, o := range list.items {
			fmt.Fprintf(&b, "  %s: space %s, day %s, happening %s, slot %s\n", list.title, o.SpaceID, o.Date, o.HappeningID, o.SlotID)
		}
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "  skipped: space %s, day %s: %s\n", s.SpaceID, s.Date, s.Reason)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

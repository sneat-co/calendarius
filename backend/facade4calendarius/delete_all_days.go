package facade4calendarius

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
)

const (
	defaultDeleteDaysBatchSize = 200
	maxDeleteDaysBatchSize     = 400
)

// DeleteAllCalendarDaysOptions configures a DeleteAllCalendarDays run.
// The zero value is a dry run that counts every Calendarius day record without
// writing or deleting anything.
type DeleteAllCalendarDaysOptions struct {
	// Apply deletes matched day records that contain no one-off calendar data.
	// Dry runs report matched and protected counts.
	Apply bool
	// BatchSize bounds the number of deletes per read-write transaction.
	// Values <= 0 default to 200; values > 400 are capped at 400 to stay below
	// Firestore's 500-write transaction limit.
	BatchSize int
}

// DeleteAllCalendarDaysResult summarizes a DeleteAllCalendarDays run.
type DeleteAllCalendarDaysResult struct {
	// Scanned is the total number of records returned by the "days" collection-group query.
	Scanned int `json:"scanned"`
	// Matched is the number of records under spaces/*/ext/calendarius/days/*.
	Matched int `json:"matched"`
	// Deleted is the number of Calendarius day records deleted (always 0 in a dry run).
	Deleted int `json:"deleted"`
	// SkippedOtherCollections counts "days" documents outside spaces/*/ext/calendarius/days/*.
	SkippedOtherCollections int `json:"skippedOtherCollections,omitempty"`
	// Protected counts calendar day records with one-off entries.
	Protected int `json:"protected,omitempty"`
	// BySpace maps each spaceID to the number of matched Calendarius day records in that space.
	BySpace map[string]int `json:"bySpace,omitempty"`
	// FailedBatches records per-batch errors encountered during Apply while continuing remaining batches.
	FailedBatches []string `json:"failedBatches,omitempty"`
}

type calendarDayTarget struct {
	spaceID string
	dayID   string
	key     *dalrecord.Key
}

// DeleteAllCalendarDays scans every Calendarius day record
// (spaces/{spaceID}/ext/calendarius/days/{dayID}) across all spaces via an
// unfiltered collection-group query on "days", strictly rejecting documents in
// any other extension's "days" collection.
//
// In dry-run mode (options.Apply == false), no writes occur and the returned
// result carries the exact counts by space for operator confirmation.
// Apply rechecks each candidate in a bounded transaction and protects every
// record with one-off entries. Re-running after apply is idempotent.
func DeleteAllCalendarDays(ctx context.Context, db dal.DB, options DeleteAllCalendarDaysOptions) (result DeleteAllCalendarDaysResult, err error) {
	if db == nil {
		return result, errors.New("delete all calendar days: db is nil")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	batchSize := options.BatchSize
	if batchSize <= 0 {
		batchSize = defaultDeleteDaysBatchSize
	} else if batchSize > maxDeleteDaysBatchSize {
		batchSize = maxDeleteDaysBatchSize
	}

	query := dal.From(dal.NewCollectionGroupRef(dbo4calendarius.DaysCollection, "")).
		NewQuery().
		SelectIntoRecord(func() dalrecord.Record {
			return dalrecord.NewRecordWithData(
				dalrecord.NewIncompleteKey(dbo4calendarius.DaysCollection, reflect.String, nil),
				new(map[string]any),
			).SetError(nil)
		})
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, query, db)
	if err != nil {
		return result, fmt.Errorf("list calendarius day records: %w", err)
	}

	targets := make([]calendarDayTarget, 0, len(records))
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		result.Scanned++
		spaceID, dayID, ok := calendariusDayLocation(rec.Key())
		if !ok {
			result.SkippedOtherCollections++
			continue
		}
		result.Matched++
		if result.BySpace == nil {
			result.BySpace = make(map[string]int)
		}
		result.BySpace[spaceID]++
		if dayContainsSingles(rec) {
			result.Protected++
			continue
		}

		targets = append(targets, calendarDayTarget{spaceID: spaceID, dayID: dayID, key: rec.Key()})
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}
	if !options.Apply || len(targets) == 0 {
		return result, nil
	}

	slices.SortFunc(targets, func(a, b calendarDayTarget) int {
		if c := cmp.Compare(a.spaceID, b.spaceID); c != 0 {
			return c
		}
		return cmp.Compare(a.dayID, b.dayID)
	})

	for start := 0; start < len(targets); start += batchSize {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		end := min(start+batchSize, len(targets))
		batch := targets[start:end]
		var deleted, protected int
		if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			deleted, protected = 0, 0
			days := make([]dalrecord.Record, 0, len(batch))
			for _, target := range batch {
				days = append(days, dalrecord.NewRecordWithData(target.key, new(map[string]any)))
			}
			if err := tx.GetMulti(ctx, days); err != nil {
				return err
			}
			for _, day := range days {
				if !day.Exists() {
					continue
				}
				if dayContainsSingles(day) {
					protected++
					continue
				}
				if err := tx.Delete(ctx, day.Key()); err != nil {
					return err
				}
				deleted++
			}
			return nil
		}); err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			first := batch[0]
			last := batch[len(batch)-1]
			result.FailedBatches = append(result.FailedBatches, fmt.Sprintf("%s/%s..%s/%s: %v", first.spaceID, first.dayID, last.spaceID, last.dayID, err))
			continue
		}
		result.Deleted += deleted
		result.Protected += protected
	}
	if len(result.FailedBatches) > 0 {
		return result, fmt.Errorf("delete all calendar days: %d batch(es) failed: %s", len(result.FailedBatches), strings.Join(result.FailedBatches, "; "))
	}
	return result, nil
}

func dayContainsSingles(day dalrecord.Record) bool {
	field := (*day.Data().(*map[string]any))[dbo4calendarius.SinglesField]
	if field == nil {
		return false
	}
	singles, ok := field.(map[string]any)
	return !ok || len(singles) != 0
}

// calendariusDayLocation extracts (spaceID, dayID) from a parent-chained
// collection-group key under spaces/{spaceID}/ext/calendarius/days/{dayID}.
// Keys from any other collection/extension, flat slash-containing IDs, or keys
// whose serialized path (Key.String(), used by dalgo2firestore.PathFromKey)
// differs from the exact unescaped path are rejected so Apply can never delete
// a different Firestore document than the one scanned.
func calendariusDayLocation(key *dalrecord.Key) (spaceID, dayID string, ok bool) {
	if key == nil || key.Parent() == nil || key.Validate() != nil {
		return "", "", false
	}
	id := fmt.Sprint(key.ID)
	if id == "" || strings.ContainsAny(id, "/%") {
		return "", "", false
	}
	var segments []string
	for parent := key.Parent(); parent != nil; parent = parent.Parent() {
		pid := fmt.Sprint(parent.ID)
		if pid == "" || strings.ContainsAny(pid, "/%") {
			return "", "", false
		}
		segments = append([]string{parent.Collection(), pid}, segments...)
	}
	segments = append(segments, key.Collection(), id)
	if len(segments) != 6 ||
		segments[0] != dbo4spaceus.SpacesCollection ||
		segments[2] != "ext" ||
		segments[3] != string(const4calendarius.ExtensionID) ||
		segments[4] != dbo4calendarius.DaysCollection {
		return "", "", false
	}
	spaceID, dayID = segments[1], segments[5]
	expectedPath := dbo4spaceus.SpacesCollection + "/" + spaceID + "/ext/" + string(const4calendarius.ExtensionID) + "/" + dbo4calendarius.DaysCollection + "/" + dayID
	if key.String() != expectedPath {
		return "", "", false
	}
	return spaceID, dayID, true
}

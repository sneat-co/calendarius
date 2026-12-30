package dal4calendarius

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/strongo/validation"
)

type singleCalendarWrite struct {
	record.Record
	update update.Update
	exists bool
}

// SingleCalendarWritePlan is built from an attempt's reads and applied by its
// writer in the same transaction. Each existing document gets a field-path
// write, preserving unrelated fields, slots and happenings.
type SingleCalendarWritePlan struct {
	days  []singleCalendarWrite
	space singleCalendarWrite
}

// PlanSingleCalendarChange reads all changed keys and checks capacity before
// the caller enqueues any writes. params, when supplied, holds the Space
// summary already loaded by the module worker. The plan does not mutate it.
func PlanSingleCalendarChange(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID, eventID string,
	before, after dbo4calendarius.SingleCalendarProjection, params *CalendariusSpaceWorkerParams,
) (SingleCalendarWritePlan, error) {
	var plan SingleCalendarWritePlan
	dates := dbo4calendarius.SingleCalendarDates(before, after)
	reads := make([]record.Record, 0, len(dates))
	changed := make([]string, 0, len(dates))
	for _, date := range dates {
		if reflect.DeepEqual(before.Days[date], after.Days[date]) {
			continue
		}
		changed = append(changed, date)
		key := dbo4calendarius.NewCalendarDayKey(spaceID, date)
		reads = append(reads, record.NewRecordWithData(key, new(map[string]any)))
	}
	if len(reads) != 0 {
		if err := tx.GetMulti(ctx, reads); err != nil {
			return plan, fmt.Errorf("load one-off calendar days: %w", err)
		}
	}
	for i, day := range reads {
		fields := *day.Data().(*map[string]any)
		field := fields[dbo4calendarius.SinglesField]
		singles, ok := field.(map[string]any)
		if field != nil && !ok {
			return plan, validation.NewErrBadRecordFieldValue(dbo4calendarius.SinglesField, "expected a map of one-off events")
		}
		next := after.Days[changed[i]]
		var value any = update.DeleteField
		if next == nil {
			if _, exists := singles[eventID]; !exists {
				continue
			}
		} else {
			value = next
			nextFields := make(map[string]any, len(fields)+1)
			maps.Copy(nextFields, fields)
			nextSingles := make(map[string]any, len(singles)+1)
			maps.Copy(nextSingles, singles)
			nextSingles[eventID] = next
			nextFields[dbo4calendarius.SinglesField] = nextSingles
			if measureCalendarRecord(day.Key(), nextFields).growsPastLimit(measureCalendarRecord(day.Key(), fields)) {
				return plan, validation.NewErrBadRequestFieldValue("date", "the calendar day is full")
			}
		}
		exists := day.Exists()
		if !exists {
			data := &dbo4calendarius.CalendarDayDbo{Singles: map[string]*dbo4calendarius.SingleCalendarBrief{eventID: next}}
			day = record.NewRecordWithData(day.Key(), data)
		}
		plan.days = append(plan.days, singleCalendarWrite{
			Record: day, update: update.ByFieldPath([]string{dbo4calendarius.SinglesField, eventID}, value), exists: exists,
		})
	}
	if reflect.DeepEqual(before.Ref, after.Ref) {
		return plan, nil
	}
	space := NewCalendariusSpaceEntry(spaceID)
	if params != nil {
		space = params.SpaceModuleEntry
	} else if err := tx.Get(ctx, space.Record); err != nil && !record.IsNotFound(err) {
		return plan, fmt.Errorf("load Calendarius Space: %w", err)
	}
	current, exists := space.Data.SingleRefs[eventID]
	if (after.Ref == nil && !exists) || (after.Ref != nil && exists && reflect.DeepEqual(current, *after.Ref)) {
		return plan, nil
	}
	nextSpace := *space.Data
	nextSpace.SingleRefs = make(map[string]dbo4calendarius.SingleCalendarRef, len(space.Data.SingleRefs)+1)
	for id, ref := range space.Data.SingleRefs {
		nextSpace.SingleRefs[id] = ref
	}
	var value any = update.DeleteField
	if after.Ref == nil {
		delete(nextSpace.SingleRefs, eventID)
	} else {
		value = *after.Ref
		nextSpace.SingleRefs[eventID] = *after.Ref
		fields := make(map[string]any)
		if space.Record.Exists() {
			if err := tx.Get(ctx, record.NewRecordWithData(space.Key, &fields)); err != nil {
				return plan, fmt.Errorf("measure Calendarius Space: %w", err)
			}
		}
		nextFields := maps.Clone(fields)
		nextFields[dbo4calendarius.SingleRefsField] = nextSpace.SingleRefs
		if len(nextSpace.RecurringHappenings) != 0 {
			nextFields[dbo4calendarius.RecurringHappeningsField] = nextSpace.RecurringHappenings
		}
		if measureCalendarRecord(space.Key, nextFields).growsPastLimit(measureCalendarRecord(space.Key, fields)) {
			return plan, validation.NewErrBadRequestFieldValue("schedule", "the calendar's unscheduled and long events list is full")
		}
	}
	plan.space = singleCalendarWrite{
		Record: record.NewRecordWithData(space.Key, &nextSpace),
		exists: space.Record.Exists(),
		update: update.ByFieldPath([]string{dbo4calendarius.SingleRefsField, eventID}, value),
	}
	return plan, nil
}

// Apply writes a prepared change after the transaction's last read.
func (v SingleCalendarWritePlan) Apply(ctx context.Context, tx dal.ReadwriteTransaction) error {
	for _, day := range v.days {
		if err := day.apply(ctx, tx); err != nil {
			return fmt.Errorf("save one-off calendar day: %w", err)
		}
	}
	if v.space.Record != nil {
		if err := v.space.apply(ctx, tx); err != nil {
			return fmt.Errorf("save Calendarius Space: %w", err)
		}
	}
	return nil
}

func (v singleCalendarWrite) apply(ctx context.Context, tx dal.ReadwriteTransaction) error {
	if v.exists {
		return tx.Update(ctx, v.Key(), []update.Update{v.update})
	}
	// Insert is conditional on absence. A simultaneous creator cannot replace
	// the document with a smaller projection; the transaction has to retry.
	return tx.Insert(ctx, v.Record)
}

// WriteSingleCalendarChange is the single-step form used by module workers.
// The recurring summary and long/undated ref changes share one module write.
func WriteSingleCalendarChange(ctx context.Context, tx dal.ReadwriteTransaction, params *CalendariusSpaceWorkerParams,
	spaceID coretypes.SpaceID, eventID string, before, after dbo4calendarius.SingleCalendarProjection,
) error {
	plan, err := PlanSingleCalendarChange(ctx, tx, spaceID, eventID, before, after, params)
	if err != nil {
		return err
	}
	if params != nil && plan.space.Record != nil {
		params.SpaceModuleEntry.Data.SingleRefs = plan.space.Data().(*dbo4calendarius.CalendariusSpaceDbo).SingleRefs
		params.AddSpaceModuleUpdates(plan.space.update)
		plan.space = singleCalendarWrite{}
	}
	return plan.Apply(ctx, tx)
}

type calendarRecordMeasure struct {
	bytes, indexes, indexBytes int
}

func (after calendarRecordMeasure) growsPastLimit(before calendarRecordMeasure) bool {
	const (
		maxDocumentBytes = 512 << 10
		maxIndexEntries  = 24_000
		maxIndexBytes    = 6 << 20
	)
	return (after.bytes >= maxDocumentBytes && after.bytes > before.bytes) ||
		(after.indexes >= maxIndexEntries && after.indexes > before.indexes) ||
		(after.indexBytes >= maxIndexBytes && after.indexBytes > before.indexBytes)
}

// Measure all fields on the document, including fields this writer does not own.
// Leave room for Firestore's binary accounting and document envelopes.
// Index estimates count maps and array members pessimistically, including the
// UTF-8 field paths and both document names in each possible index entry.
func measureCalendarRecord(key *record.Key, data any) (result calendarRecordMeasure) {
	raw, err := json.Marshal(data)
	if err != nil {
		return calendarRecordMeasure{1 << 30, 1 << 30, 1 << 30}
	}
	var fields map[string]any
	if err = json.Unmarshal(raw, &fields); err != nil {
		return calendarRecordMeasure{1 << 30, 1 << 30, 1 << 30}
	}
	keyBytes := len(key.String()) + 64
	result.bytes = len(raw) + keyBytes
	for name, value := range fields {
		result.addFieldIndexes(value, len(name)+1, 2*keyBytes+32)
	}
	// JSON integers and booleans can occupy less than their stored values.
	result.bytes += 4 * result.indexes
	return result
}

func (v *calendarRecordMeasure) addFieldIndexes(value any, pathBytes, docBytes int) {
	v.indexes += 2
	valueBytes := 8
	switch field := value.(type) {
	case string:
		valueBytes = min(len(field)+1, 1500)
	case map[string]any:
		for name, value := range field {
			v.addFieldIndexes(value, pathBytes+len(name)+1, docBytes)
		}
	case []any:
		for _, element := range field {
			v.addFieldIndexes(element, pathBytes, docBytes)
		}
	}
	v.indexBytes += 2 * (docBytes + pathBytes + valueBytes)
}

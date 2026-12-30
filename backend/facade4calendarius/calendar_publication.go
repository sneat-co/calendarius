package facade4calendarius

import (
	"cmp"
	"context"
	"errors"
	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"maps"
	"reflect"
	"slices"
)

func (a *agenda) forPublication(sel feedSelection) ([]icalendar.Event, error) {
	for _, id := range slices.Sorted(maps.Keys(a.ambiguous)) {
		if len(sel.HappeningIDs) == 0 || slices.Contains(sel.HappeningIDs, id) {
			return nil, errors.New("Check the related events for " + a.ambiguous[id] + " or exclude it before sharing. Devices may still show older entries.")
		}
	}
	return publicationEvents(a.items, sel)
}

// Specific selections use only native keys. An entire Space uses the same
// date queries as the agenda, streaming one result at a time. Never use a
// partially read snapshot. Bound the raw rows as well as each multi-read.
func (a *agenda) readPublication(ctx context.Context, tx dal.ReadTransaction, sel feedSelection) error {
	sid := sel.SpaceID
	ids := slices.Clone(sel.HappeningIDs)
	entries := map[string]*dbo4calendarius.HappeningDbo{}
	if len(ids) == 0 {
		calendar := dal4calendarius.NewCalendariusSpaceEntry(sid)
		if err := tx.Get(ctx, calendar.Record); err != nil && !record.IsNotFound(err) {
			return err
		}
		ids = slices.Collect(maps.Keys(calendar.Data.RecurringHappenings))
		if err := a.publicationSingles(ctx, tx, sid, entries, 10000); err != nil {
			return err
		}
	}
	slices.Sort(ids)
	for page := range slices.Chunk(slices.Compact(ids), 100) {
		batch := make([]record.Record, 0, len(page))
		for _, id := range page {
			batch = append(batch, dbo4calendarius.NewHappeningEntry(sid, id).Record)
		}
		if err := tx.GetMulti(ctx, batch); err != nil {
			return err
		}
		for _, rec := range batch {
			if rec.Exists() {
				entries[rec.Key().ID.(string)] = rec.Data().(*dbo4calendarius.HappeningDbo)
			}
		}
	}
	a.ambiguous = map[string]string{}
	var weekly []agendaSlot
	days := exportDays{}
	var records []record.Record
	for id, h := range entries {
		if h.Status != dbo4calendarius.HappeningStatusActive || h.Cancellation != nil {
			continue
		}
		// Canonical hierarchy children are independent events. An actual moved
		// occurrence is a day adjustment and retains the original slot/date.
		if len(h.Related) > 0 {
			if _, err := validateAndProjectEventHierarchy(ctx, tx, sid, id, h, entries); err != nil {
				a.ambiguous[id] = cmp.Or(h.Title, id)
			}
		}
		slots := a.addHappening(id, &h.HappeningBase)
		for _, slot := range slots {
			for _, date := range slot.dates {
				if days[date] == nil {
					day := dbo4calendarius.NewCalendarDayEntry(sid, date)
					days[date] = day.Data
					records = append(records, day.Record)
				}
			}
		}
		weekly = append(weekly, slots...)
	}
	for page := range slices.Chunk(records, 100) {
		if err := tx.GetMulti(ctx, page); err != nil {
			return err
		}
	}
	for _, s := range weekly {
		a.addWeekly(s, &entries[s.eventID].Adjustments, days)
	}
	return nil
}

func (a *agenda) publicationSingles(ctx context.Context, tx dal.ReadTransaction, sid coretypes.SpaceID, entries map[string]*dbo4calendarius.HappeningDbo, capacity int) error {
	count := 0
	for _, builder := range a.singleQueries(sid) {
		q := builder.Limit(capacity - count + 1).SelectIntoRecord(func() record.Record {
			return record.NewRecordWithIncompleteKey(happeningsCollection, reflect.String, new(dbo4calendarius.HappeningDbo))
		})
		reader, err := tx.ExecuteQueryToRecordsReader(ctx, q)
		if err != nil {
			return err
		}
		err = dal.SelectAll(ctx, reader, func(r record.Record) {
			count++
			h := r.Data().(*dbo4calendarius.HappeningDbo)
			if h.Type == dbo4calendarius.HappeningTypeSingle && a.mayTouch(h) {
				entries[r.Key().ID.(string)] = h
			}
		})
		if err != nil || count > capacity {
			return errPrivateCalendar
		}
	}
	return nil
}

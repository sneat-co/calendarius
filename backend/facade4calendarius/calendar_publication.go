package facade4calendarius

import (
	"cmp"
	"context"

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

type publicationProblem string

func (p publicationProblem) Error() string { return string(p) }

func (a *agenda) forPublication(sel feedSelection) ([]icalendar.Event, error) {
	if a.limited && len(sel.HappeningIDs) == 0 {
		return nil, publicationProblem("Too many entries for an entire Space link. Choose individual happenings from the available selection.")
	}
	for _, id := range slices.Sorted(maps.Keys(a.ambiguous)) {
		if len(sel.HappeningIDs) == 0 || slices.Contains(sel.HappeningIDs, id) {
			return nil, publicationProblem("Check the related events for " + a.ambiguous[id] + " or exclude it before sharing. Devices may still show older entries.")
		}
	}
	return publicationEvents(a.items, sel)
}

// Specific selections use only native keys. An entire Space uses the same
// date queries as the agenda, streaming one result at a time. Never use a
// partially read snapshot. Bound the raw rows as well as each multi-read.
func (a *agenda) readPublication(ctx context.Context, tx dal.ReadTransaction, sel feedSelection) error {
	a.ambiguous = map[string]string{}
	sid := sel.SpaceID
	ids := slices.Clone(sel.HappeningIDs)
	entries := map[string]*dbo4calendarius.HappeningDbo{}
	// An older series can legitimately have only a Space brief. Consult
	// this single document for both selected and entire-Space feeds.
	calendar := dal4calendarius.NewCalendariusSpaceEntry(sid)
	if err := tx.Get(ctx, calendar.Record); err != nil && !record.IsNotFound(err) {
		return err
	}
	if len(ids) == 0 {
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
			id := rec.Key().ID.(string)
			if rec.Exists() {
				entries[id] = rec.Data().(*dbo4calendarius.HappeningDbo)
			} else if brief, present := calendar.Data.RecurringHappenings[id]; present {
				if brief == nil {
					a.ambiguous[id] = id
					continue
				}
				entries[id] = &dbo4calendarius.HappeningDbo{HappeningBase: brief.HappeningBase}
			}
		}
	}
	var weekly []agendaSlot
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
		weekly = append(weekly, a.addHappening(id, &h.HappeningBase)...)
	}
	if len(weekly) == 0 {
		return nil
	}
	return a.publicationDays(ctx, tx, sid, weekly, entries)
}

// The cost depends on the visible date window, never on how far a lesson
// moved. Ordinary and destination dates share the same bounded day reads.
func (a *agenda) publicationDays(ctx context.Context, tx dal.ReadTransaction, sid coretypes.SpaceID, weekly []agendaSlot, entries map[string]*dbo4calendarius.HappeningDbo) error {
	days := exportDays{}
	var records []record.Record
	type slotKey struct{ event, slot string }
	active := make(map[slotKey]agendaSlot, len(weekly))
	for _, slot := range weekly {
		active[slotKey{slot.eventID, slot.slotID}] = slot
	}
	add := func(date string) {
		if days[date] != nil {
			return
		}
		day := dbo4calendarius.NewCalendarDayEntry(sid, date)
		days[date] = day.Data
		records = append(records, day.Record)
	}
	for _, date := range dbo4calendarius.PossibleMovedDates(a.start.Add(-agendaMaxOccurrence), a.end) {
		add(date)
	}
	for _, slot := range weekly {
		for _, date := range slot.dates {
			add(date)
		}
	}
	for page := range slices.Chunk(records, 100) {
		if err := tx.GetMulti(ctx, page); err != nil {
			return err
		}
	}
	eligible := func(m dbo4calendarius.MovedOccurrence) bool {
		_, exists := active[slotKey{m.HappeningID, m.SlotID}]
		return exists && !m.Canceled && m.OriginalDate != dbo4calendarius.LegacyCancelledDate(&entries[m.HappeningID].Adjustments, m.SlotID)
	}
	if err := loadAmbiguousMoveSources(ctx, tx, sid, days, a.start, a.end, true, eligible); err != nil {
		return err
	}
	for _, s := range weekly {
		a.includeWeeklyOverrides(&s, days)
		a.addWeekly(s, &entries[s.eventID].Adjustments, days)
	}
	// A source-only read made to disambiguate a fold is not a new
	// destination date. Never fan out from those extra records.
	for _, rec := range records {
		date := rec.Key().ID.(string)
		for _, m := range days[date].MovedHere {
			if !eligible(m) {
				continue
			}
			start, end, ok := m.ResolvedTimes(days[m.OriginalDate])
			// A repeated end entirely outside the interval needs no source
			// read. The surrounding days are only a time-zone/overlap margin.
			if !ok && days[m.OriginalDate] == nil {
				first, _, later, valid := m.Times()
				if valid && !later.IsZero() && (!first.Before(a.end) || !later.After(a.start)) {
					continue
				}
			}
			if !ok || m.Start.Date != date || !isAgendaDate(m.OriginalDate) || m.OriginalDate == date {
				return errPrivateCalendar
			}
			a.addTimed(active[slotKey{m.HappeningID, m.SlotID}], m.OriginalDate, start, end)
		}
	}
	return nil
}

func (a *agenda) publicationSingles(ctx context.Context, tx dal.ReadTransaction, sid coretypes.SpaceID, entries map[string]*dbo4calendarius.HappeningDbo, capacity int) error {
	count := 0
	queries := a.singleQueries(sid)
	// Keep near-term choices available if the historical queries overflow.
	slices.Reverse(queries)
	for _, builder := range queries {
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
		if count > capacity && err == nil {
			a.limited = true
			break
		}
		if err != nil {
			return errPrivateCalendar
		}
	}
	return nil
}

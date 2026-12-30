package facade4calendarius

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/strongo/validation"
)

// moveDestination returns only an existing indexed move. Legacy source-only
// adjustments can carry the series' start date without moving an occurrence.
func moveDestination(adjustment *dbo4calendarius.SlotAdjustment, originalDate string) string {
	if !dbo4calendarius.HasMovedDestination(adjustment, originalDate) {
		return ""
	}
	return requestedMoveDestination(adjustment, originalDate)
}

func requestedMoveDestination(adjustment *dbo4calendarius.SlotAdjustment, originalDate string) string {
	if dbo4calendarius.MovedFrom(adjustment, originalDate) && isAgendaDate(adjustment.Adjustment.Start.Date) {
		return adjustment.Adjustment.Start.Date
	}
	return ""
}

// syncMovedOccurrence reads all affected destination keys before enqueuing any
// writes. The caller saves the source in the same transaction. The destination
// includes only the cancellation flag, never its details.
func syncMovedOccurrence(
	ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID,
	happeningID, slotID, originalDate, oldDestination string,
	base *dbo4calendarius.HappeningSlot, adjustment *dbo4calendarius.SlotAdjustment, fallback *time.Location, explicit bool,
) error {
	newDestination := moveDestination(adjustment, originalDate)
	if explicit {
		newDestination = requestedMoveDestination(adjustment, originalDate)
	}
	var moved dbo4calendarius.MovedOccurrence
	if newDestination != "" {
		timing := adjustment.Adjustment
		if !explicit {
			// Cancellation and reinstatement update only status. Preserve
			// the timing already frozen on the source record.
			existing := *timing
			timing = &existing
		}
		if err := normalizeOccurrenceTiming(base, timing, fallback, explicit); err != nil {
			return err
		}
		moved = dbo4calendarius.MovedOccurrence{
			HappeningID: happeningID, SlotID: slotID, OriginalDate: originalDate,
			Start: timing.Start, End: timing.End, TimeZone: timing.TimeZone,
			Canceled: adjustment.Cancellation != nil,
		}
	}
	var modified []dbo4calendarius.CalendarDayEntry
	for _, date := range []string{oldDestination, newDestination} {
		if date == "" || (len(modified) != 0 && modified[0].ID == date) {
			continue
		}
		day, err := loadCalendarDay(ctx, tx, spaceID, date)
		if err != nil {
			return err
		}
		original := day.Data.MovedHere
		before := measureMoveDay(day.Data)
		day.Data.MovedHere = slices.DeleteFunc(slices.Clone(original), func(m dbo4calendarius.MovedOccurrence) bool {
			return m.Matches(happeningID, slotID, originalDate)
		})
		if date == newDestination {
			day.Data.MovedHere = append(day.Data.MovedHere, moved)
			if err = checkGrowingMoveDay(before, day.Data); err != nil {
				return err
			}
		}
		if !slices.Equal(original, day.Data.MovedHere) {
			modified = append(modified, day)
		}
		if oldDestination == newDestination {
			break
		}
	}
	return storeCalendarDays(ctx, tx, modified)
}

type moveDaySize struct {
	bytes, entries int
}

func measureMoveDay(day *dbo4calendarius.CalendarDayDbo) moveDaySize {
	bytes, entries := dayRecordMeasure(day)
	return moveDaySize{bytes: bytes, entries: entries}
}

// Cleanup can still shrink a record written before these limits applied.
func checkGrowingMoveDay(before moveDaySize, day *dbo4calendarius.CalendarDayDbo) error {
	after := measureMoveDay(day)
	if (after.bytes >= reservationDayBytesMax && after.bytes > before.bytes) ||
		(after.entries >= reservationDayIndexEntriesMax && after.entries > before.entries) {
		return validation.NewErrBadRequestFieldValue("date", "the calendar day is full")
	}
	return nil
}

func normalizeOccurrenceTiming(base, adjustment *dbo4calendarius.HappeningSlot, fallback *time.Location, newMove bool) error {
	if base == nil {
		return validation.NewErrBadRequestFieldValue("slotID", "the selected slot is unavailable")
	}
	zone, err := dbo4calendarius.SlotLocation(base, fallback)
	if err != nil {
		return err
	}
	zone, err = dbo4calendarius.SlotLocation(adjustment, zone)
	if err != nil {
		return err
	}
	timing := changedTiming(base.Timing, adjustment.Timing)
	// A recurring slot's previous offset may be from another season.
	timing.UTCOffset, timing.EndUTCOffset = adjustment.UTCOffset, adjustment.EndUTCOffset
	start, ok := agendaInstant(adjustment.Start.Date, timing.Start.Time, timing.UTCOffset, zone)
	if !ok {
		return validation.NewErrBadRequestFieldValue("schedule", "enter a valid moved start")
	}
	timing.Start.Date = adjustment.Start.Date
	timing.End.Date = adjustment.End.Date
	end := start.Add(time.Duration(adjustment.DurationInMinutes) * time.Minute)
	// Forms can supply an elapsed duration and both clocks without the
	// end date. A matching duration disambiguates a fold or full day.
	if timing.End.Date == "" && adjustment.DurationInMinutes > 0 &&
		adjustment.DurationInMinutes <= 7*24*60 && timing.EndUTCOffset == "" &&
		end.In(zone).Format("15:04") == timing.End.Time {
		timing.End.Date = end.In(zone).Format(time.DateOnly)
	}
	if timing.End.Date == "" || end.In(zone).Format(editScheduleDateTime) != timing.End.Date+"T"+timing.End.Time {
		var reason agendaReason
		end, reason = agendaEnd(start, timing, zone)
		if reason != agendaPlaced {
			return validation.NewErrBadRequestFieldValue("schedule", fmt.Sprintf("cannot place the moved end: %s", reason))
		}
	}
	// A skipped clock hour can normalize two distinct inputs to the
	// same instant. Never turn a positive schedule into an empty one.
	if end.Equal(start) && (adjustment.DurationInMinutes > 0 || timing.Start.Time != timing.End.Time && timing.End.Time != "") {
		return validation.NewErrBadRequestFieldValue("schedule", "these times coincide after the clock change, choose another start or end")
	}
	if newMove && end.Sub(start) > agendaMaxOccurrence {
		return validation.NewErrBadRequestFieldValue("schedule", "a moved occurrence must end within seven days of its start")
	}
	m := dbo4calendarius.MovedOccurrence{
		TimeZone: zone.String(),
		Start:    dbo4calendarius.DateTime{Date: start.In(zone).Format(time.DateOnly), Time: start.In(zone).Format("15:04")},
		End:      dbo4calendarius.DateTime{Date: end.In(zone).Format(time.DateOnly), Time: end.In(zone).Format("15:04")},
	}
	// The civil endpoint can have two instants. The contract writer supplies
	// elapsed duration; ordinary edits supply only the requested clocks.
	startStored, endStored, alternate, good := m.Times()

	if !good || m.Start.Date != adjustment.Start.Date || !startStored.Equal(start) ||
		(!endStored.Equal(end) && !alternate.Equal(end)) {
		return validation.NewErrBadRequestFieldValue("schedule", "this moved time cannot be represented in the slot time zone")
	}
	// Freeze projected timing on the definitive source, so restore after a
	// cancellation or a series edit does not re-derive it from the base slot.
	adjustment.Start, adjustment.End, adjustment.TimeZone = m.Start, m.End, m.TimeZone
	adjustment.UTCOffset, adjustment.EndUTCOffset = "", ""
	adjustment.DurationInMinutes = int(end.Sub(start) / time.Minute)
	return nil
}

func moveFallback(spaceZone string) *time.Location {
	zone, _ := calendariusmodels.LoadRecurringTimeZone(spaceZone)
	return zone
}

// loadAmbiguousMoveSources adds only the original days needed to choose
// between two valid end instants for incoming rows in the display window.
func loadAmbiguousMoveSources(ctx context.Context, tx dal.MultiGetter, spaceID coretypes.SpaceID,
	days map[string]*dbo4calendarius.CalendarDayDbo, from, to time.Time, overlap bool, eligible func(dbo4calendarius.MovedOccurrence) bool,
) error {
	needed := make(map[string]*dbo4calendarius.CalendarDayDbo)
	var records []record.Record
	for date, day := range days {
		for _, moved := range day.MovedHere {
			if moved.Start.Date != date || !eligible(moved) || days[moved.OriginalDate] != nil || needed[moved.OriginalDate] != nil ||
				!isAgendaDate(moved.OriginalDate) {
				continue
			}
			start, _, alternate, ok := moved.Times()
			if !ok || alternate.IsZero() || !start.Before(to) || !alternate.After(from) || (!overlap && start.Before(from)) {
				continue
			}
			source := dbo4calendarius.NewCalendarDayEntry(spaceID, moved.OriginalDate)
			needed[moved.OriginalDate] = source.Data
			records = append(records, source.Record)
		}
	}
	if len(records) == 0 {
		return nil
	}
	if err := tx.GetMulti(ctx, records); err != nil {
		return err
	}
	for date, day := range needed {
		days[date] = day
	}
	return nil
}

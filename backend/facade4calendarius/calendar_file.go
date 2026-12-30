package facade4calendarius

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

type exportRequest = dto4calendarius.CalendarFileRequest
type exportResult = dto4calendarius.CalendarFile
type exportDays = map[string]*dbo4calendarius.CalendarDayDbo

const (
	invalidSelection  = "This date is unavailable or cancelled. Choose a scheduled date."
	invalidTiming     = "Check the start, end and time zone before downloading."
	unsupportedSeries = "This series cannot be represented faithfully. Choose one occurrence instead."
)

// CalendarFileForHappening reads a single consistent, authorized snapshot. It
// never accepts a title, time or list of exceptions from the caller.
func CalendarFileForHappening(ctx facade.ContextWithUser, r exportRequest) (result exportResult, err error) {
	if err = r.Validate(); err != nil {
		return result, validation.NewBadRequestError(err)
	}
	if strings.ContainsAny(string(r.SpaceID)+r.HappeningID, "/\x00") || (r.OriginalDate != "" && (r.SlotID == "" || !isAgendaDate(r.OriginalDate))) {
		return result, validation.NewErrBadRequestFieldValue("happeningID", "invalid selection")
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return result, err
	}
	params := dal4spaceus.NewSpaceWorkerParams(ctx.User(), r.SpaceID)
	now := time.Now()
	err = db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		if err := params.AuthorizeSpaceAccess(ctx, tx); err != nil {
			return err
		}
		h := dbo4calendarius.NewHappeningEntry(r.SpaceID, r.HappeningID)
		if err := tx.Get(ctx, h.Record); err != nil {
			return err
		}
		var fallback *time.Location
		if zone := params.Space.Data.Timezone; zone != nil && zone.Iana != "" {
			fallback, _ = calendariusmodels.LoadRecurringTimeZone(zone.Iana)
		}
		days := exportDays{}
		if h.Data.Type == dbo4calendarius.HappeningTypeRecurring {
			records, err := exportAdjustments(ctx, tx, r)
			if err != nil {
				return err
			}
			if len(records) > 100 {
				return setExportProblem(&result, unsupportedSeries)
			}
			for _, rec := range records {
				days[rec.Key().ID.(string)] = rec.Data().(*dbo4calendarius.CalendarDayDbo)
			}
		}
		result = makeCalendarFile(r, h.Data, days, fallback, now)
		return nil
	})
	if err != nil {
		return exportResult{}, err
	}
	return result, nil
}

func setExportProblem(result *exportResult, message string) error {
	*result = exportResult{Problem: message}
	return nil
}

func exportAdjustments(ctx context.Context, tx dal.ReadTransaction, r exportRequest) ([]record.Record, error) {
	if r.OriginalDate != "" {
		d := dbo4calendarius.NewCalendarDayEntry(r.SpaceID, r.OriginalDate)
		err := tx.Get(ctx, d.Record)
		if record.IsNotFound(err) {
			return nil, nil
		}
		return []record.Record{d.Record}, err
	}
	parent := record.NewKeyWithParentAndID(dbo4spaceus.NewSpaceKey(r.SpaceID), dbo4spaceus.SpaceModulesCollection, string(moduleID))
	ref := dal.NewCollectionRef(dbo4calendarius.DaysCollection, "", parent)
	q := dal.From(ref).NewQuery().WhereArrayContainsAny("happeningIDs", []string{r.HappeningID}).Limit(101).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithIncompleteKey(dbo4calendarius.DaysCollection, reflect.String, new(dbo4calendarius.CalendarDayDbo))
	})
	return dal.ExecuteQueryAndReadAllToRecords(ctx, q, tx)
}

func makeCalendarFile(r exportRequest, h *dbo4calendarius.HappeningDbo, days exportDays, fallback *time.Location, now time.Time) exportResult {
	if h.Status != dbo4calendarius.HappeningStatusActive || h.Cancellation != nil || len(h.Slots) == 0 {
		return exportResult{Problem: invalidSelection}
	}
	ids := slices.Sorted(maps.Keys(h.Slots))
	if r.SlotID != "" {
		ids = []string{r.SlotID}
	}
	var events []icalendar.Event
	for _, id := range ids {
		slot := h.Slots[id]
		if slot == nil {
			return exportResult{Problem: invalidSelection}
		}
		e := icalendar.Event{Title: cmp.Or(strings.TrimSpace(h.Title), "Busy"), UID: icalendar.UID(string(r.SpaceID), r.HappeningID, id, r.OriginalDate)}
		if h.Type == dbo4calendarius.HappeningTypeSingle {
			if r.OriginalDate != "" || slot.Repeats != "" && slot.Repeats != dbo4calendarius.RepeatPeriodOnce {
				return exportResult{Problem: invalidSelection}
			}
			if !singleExport(&e, slot, fallback) {
				return exportResult{Problem: invalidTiming}
			}
			events = append(events, e)
			continue
		}
		if h.Type != dbo4calendarius.HappeningTypeRecurring || slot.Repeats != dbo4calendarius.RepeatPeriodWeekly || weeklySlotProblem(slot) != agendaPlaced {
			return exportResult{Problem: unsupportedSeries}
		}
		zone, ok := exportZone(slot, fallback)
		if !ok || slot.End.Time == "" && slot.DurationInMinutes <= 0 {
			return exportResult{Problem: invalidTiming}
		}
		s := agendaSlot{eventID: r.HappeningID, slotID: id, HappeningSlot: slot, zone: zone}
		batch, problem := s.exportWeekly(e, r.OriginalDate, &h.Adjustments, days, now)
		if problem != "" {
			return exportResult{Problem: problem}
		}
		events = append(events, batch...)
	}
	content, ok := icalendar.Encode(events, now)
	if !ok {
		return exportResult{Problem: unsupportedSeries}
	}
	return exportResult{Content: content}
}

func exportZone(slot *dbo4calendarius.HappeningSlot, fallback *time.Location) (*time.Location, bool) {
	zone, err := dbo4calendarius.SlotLocation(slot, fallback)
	return zone, err == nil && (slot.TimeZone != "" || fallback != nil)
}

func singleExport(e *icalendar.Event, slot *dbo4calendarius.HappeningSlot, fallback *time.Location) bool {
	if slot.Start.Time == "" {
		e.AllDay = true
		var err error
		if e.Start, err = time.Parse(time.DateOnly, slot.Start.Date); err != nil {
			return false
		}
		last, err := time.Parse(time.DateOnly, cmp.Or(slot.End.Date, slot.Start.Date))
		e.End = last.AddDate(0, 0, 1)
		return err == nil && e.End.After(e.Start) && slot.End.Time == "" && slot.DurationInMinutes == 0
	}
	zone, ok := exportZone(slot, fallback)
	if !ok && (slot.UTCOffset == "" || slot.End.Time != "" && slot.EndUTCOffset == "") {
		return false
	}
	if slot.End.Time == "" && slot.DurationInMinutes <= 0 {
		return false
	}
	if e.Start, ok = agendaInstant(slot.Start.Date, slot.Start.Time, slot.UTCOffset, zone); !ok {
		return false
	}
	var reason agendaReason
	e.End, reason = agendaEnd(e.Start, slot.Timing, zone)
	return reason == agendaPlaced && e.End.After(e.Start)
}

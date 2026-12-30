package facade4calendarius

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

var errAgendaChanged = fmt.Errorf("%w: the agenda has changed since the page before: start again without a cursor", facade.ErrConflict)

// GetAgenda returns one page of what is on in a Space: every occurrence that
// takes place, or would have if it were not cancelled, from the start of
// request.From to the end of request.To in the requested time zone.
//
// Calendarius has no per-entry visibility: a member of the Space may see every
// entry, as in the apps (HappeningDbo.SharedTo only names people outside).
func GetAgenda(ctx facade.ContextWithUser, request dto4calendarius.AgendaRequest) (response dto4calendarius.AgendaResponse, err error) {
	if err = request.Validate(); err != nil {
		return response, validation.NewBadRequestError(err)
	}
	offset, prefix, err := decodeAgendaCursor(request)
	if err != nil {
		return response, err
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return response, err
	}
	userCtx := ctx.User()
	var built *agenda
	// Read-only: it sees one state of the Space and locks nothing.
	if err = db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) (err error) {
		built, err = readAgenda(ctx, tx, dal4spaceus.NewSpaceWorkerParams(userCtx, request.SpaceID), request)
		return err
	}); err != nil {
		return response, fmt.Errorf("failed to read the agenda: %w", err)
	}
	return built.page(request, offset, prefix)
}

func readAgenda(
	ctx context.Context, tx dal.ReadTransaction, params *dal4spaceus.SpaceWorkerParams, request dto4calendarius.AgendaRequest,
) (*agenda, error) {
	if err := params.AuthorizeSpaceAccess(ctx, tx); err != nil {
		return nil, err
	}
	a, err := newAgenda(request, agendaSpaceZone(params.Space.Data))
	if err != nil {
		return nil, err
	}
	if err = a.readCalendar(ctx, tx, request.SpaceID); err != nil {
		return nil, err
	}
	a.sort()
	return a, nil
}

func agendaSpaceZone(space *dbo4spaceus.SpaceDbo) string {
	if space.Timezone != nil {
		return space.Timezone.Iana
	}
	return ""
}

// newAgenda resolves the time zones. An event without a zone of its own was
// entered in the time of the Space.
func newAgenda(request dto4calendarius.AgendaRequest, spaceZone string) (*agenda, error) {
	name := cmp.Or(request.TimeZone, spaceZone)
	if name == "" {
		return nil, validation.NewErrRequestIsMissingRequiredField("timeZone")
	}
	zone, err := calendariusmodels.LoadRecurringTimeZone(name)
	if err != nil {
		return nil, validation.NewErrBadRequestFieldValue("timeZone", "is required, because the time zone of the space is not valid")
	}
	a := &agenda{
		from: request.From, to: request.To, zone: zone, fallback: zone,
	}
	a.start, _ = agendaInstant(request.From, "00:00", "", zone)
	a.end, _ = agendaInstant(addDays(request.To, 1), "00:00", "", zone)
	if spaceLocation, err := calendariusmodels.LoadRecurringTimeZone(spaceZone); err == nil {
		a.fallback = spaceLocation
	}
	return a, nil
}

// readCalendar loads the schedule, then shares keyed day reads across singles,
// recurring adjustments and moved destinations.
func (a *agenda) readCalendar(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID) error {
	space := dal4calendarius.NewCalendariusSpaceEntry(spaceID)
	if err := tx.Get(ctx, space.Record); err != nil && !record.IsNotFound(err) {
		return fmt.Errorf("failed to read the calendar of the space: %w", err)
	}
	var weekly []agendaSlot
	for id, brief := range space.Data.RecurringHappenings {
		if brief == nil {
			a.addUnreadable(id, "", "", agendaEmpty)
			continue
		}
		weekly = append(weekly, a.addHappening(id, &brief.HappeningBase)...)
	}
	days := make(map[string]*dbo4calendarius.CalendarDayDbo)
	happenings := make(map[string]*dbo4calendarius.HappeningDbo)
	var records []record.Record
	addDay := func(date string) {
		if days[date] == nil {
			day := dbo4calendarius.NewCalendarDayEntry(spaceID, date)
			days[date] = day.Data
			records = append(records, day.Record)
		}
	}
	// A civil day key may refer to a time in any supported time zone. Share
	// the smallest date envelope for those instants with recurring reads.
	singleDates := dbo4calendarius.PossibleMovedDates(a.start, a.end)
	if len(singleDates) == 0 {
		// A time-zone change can skip a whole date. Date-only entries still
		// appear on the date requested, even when it held no instants.
		singleDates = datesBetween(a.from, a.to)
	}
	for _, date := range singleDates {
		addDay(date)
	}
	addHappening := func(id string) {
		if happenings[id] == nil {
			happening := dbo4calendarius.NewHappeningEntry(spaceID, id)
			happenings[id] = happening.Data
			records = append(records, happening.Record)
		}
	}
	for _, s := range weekly {
		for _, date := range s.dates {
			addDay(date)
		}
		// Only the authoritative series keeps the legacy cancellations.
		if len(s.dates) != 0 {
			addHappening(s.eventID)
		}
	}
	if len(weekly) != 0 {
		for _, date := range dbo4calendarius.PossibleMovedDates(a.start.Add(-agendaMaxOccurrence), a.end) {
			addDay(date)
		}
	}
	for id, ref := range space.Data.SingleRefs {
		switch {
		case ref.Undated():
			// Active and canceled undated Events are diagnosed by key without
			// loading their title, details or any unrelated full record.
			a.addUnreadable(id, "", "", agendaNoDate)
		case ref.Overlaps(singleDates[0], singleDates[len(singleDates)-1]):
			addHappening(id)
		}
	}
	// Missing days and old brief-only series leave empty data in the batch.
	if err := tx.GetMulti(ctx, records); err != nil {
		return fmt.Errorf("failed to read calendar days or happenings: %w", err)
	}
	a.addSingles(space.Data.SingleRefs, singleDates, days, happenings)

	movedBrief := func(moved dbo4calendarius.MovedOccurrence) *dbo4calendarius.CalendarHappeningBrief {
		brief := space.Data.GetRecurringHappeningBrief(moved.HappeningID)
		if brief == nil || brief.Type != dbo4calendarius.HappeningTypeRecurring ||
			(brief.Status != dbo4calendarius.HappeningStatusActive && brief.Status != dbo4calendarius.HappeningStatusCanceled) ||
			brief.Slots[moved.SlotID] == nil {
			return nil
		}
		return brief
	}
	if err := loadAmbiguousMoveSources(ctx, tx, spaceID, days, a.start, a.end, true, func(moved dbo4calendarius.MovedOccurrence) bool {
		return movedBrief(moved) != nil
	}); err != nil {
		return fmt.Errorf("load moved occurrence sources: %w", err)
	}
	var overrideHappenings []record.Record
	for i := range weekly {
		s := &weekly[i]
		a.includeWeeklyOverrides(s, days)
		if len(s.dates) != 0 && happenings[s.eventID] == nil {
			happening := dbo4calendarius.NewHappeningEntry(spaceID, s.eventID)
			happenings[s.eventID] = happening.Data
			overrideHappenings = append(overrideHappenings, happening.Record)
		}
	}
	if len(overrideHappenings) != 0 {
		if err := tx.GetMulti(ctx, overrideHappenings); err != nil {
			return fmt.Errorf("load legacy cancellations for occurrence adjustments: %w", err)
		}
	}
	for _, s := range weekly {
		if len(s.dates) != 0 {
			a.addWeekly(s, &happenings[s.eventID].Adjustments, days)
		}
	}
	for date, day := range days {
		for _, moved := range day.MovedHere {
			if moved.Start.Date != date {
				continue
			}
			brief := movedBrief(moved)
			if brief == nil {
				continue
			}
			start, end, ok := moved.ResolvedTimes(days[moved.OriginalDate])
			if !ok {
				continue
			}
			a.addTimed(agendaSlot{
				eventID: moved.HappeningID, slotID: moved.SlotID, title: brief.Title,
				cancelled: moved.Canceled || brief.Status == dbo4calendarius.HappeningStatusCanceled,
			}, moved.OriginalDate, start, end)
		}
	}
	return nil
}

// addSingles combines the slots of short happenings across the fetched days.
// Long happenings are represented only by their relevant keyed detail reads.
func (a *agenda) addSingles(refs map[string]dbo4calendarius.SingleCalendarRef, dates []string,
	days map[string]*dbo4calendarius.CalendarDayDbo, happenings map[string]*dbo4calendarius.HappeningDbo,
) {
	singles := make(map[string]*dbo4calendarius.HappeningBase)
	for _, date := range dates {
		for id, brief := range days[date].Singles {
			if brief == nil || brief.Type != dbo4calendarius.HappeningTypeSingle {
				continue
			}
			if _, hasRef := refs[id]; hasRef {
				continue
			}
			base := brief.HappeningBase()
			if current := singles[id]; current != nil {
				for slotID, slot := range base.Slots {
					current.Slots[slotID] = slot
				}
			} else {
				singles[id] = &base
			}
		}
	}
	for id, happening := range happenings {
		if _, hasRef := refs[id]; hasRef && happening.Type == dbo4calendarius.HappeningTypeSingle {
			singles[id] = &happening.HappeningBase
		}
	}
	for id, happening := range singles {
		if happening.Status == dbo4calendarius.HappeningStatusActive || happening.Status == dbo4calendarius.HappeningStatusCanceled {
			a.addHappening(id, happening)
		}
	}
}

// page returns the items after offset. A cursor names how many items came
// before and a hash of them. So an event that was added to, moved from or moved
// into the pages that the client has read is not missed: the client gets a
// conflict and starts again.
func (a *agenda) page(request dto4calendarius.AgendaRequest, offset int, prefix string) (response dto4calendarius.AgendaResponse, err error) {
	if offset > len(a.items) || (offset > 0 && a.hash(offset) != prefix) {
		return response, errAgendaChanged
	}
	response.TimeZone = a.zone.String()
	response.Events = []dto4calendarius.AgendaEvent{}
	if offset == 0 {
		response.Unreadable = a.unreadable
	}
	last := min(offset+cmp.Or(request.Limit, dto4calendarius.AgendaMaxLimit), len(a.items))
	for _, item := range a.items[offset:last] {
		response.Events = append(response.Events, item.AgendaEvent)
	}
	if last < len(a.items) {
		response.NextCursor = base64.RawURLEncoding.EncodeToString(
			fmt.Appendf(nil, "%d.%s.%s", last, agendaQueryHash(request), a.hash(last)))
	}
	return response, nil
}

// hash identifies the first n items and what the client was told with them.
func (a *agenda) hash(n int) string {
	parts := []string{a.zone.String()}
	for _, u := range a.unreadable {
		parts = append(parts, u.EventID, u.When, u.Reason)
	}
	for _, item := range a.items[:n] {
		parts = append(parts, item.EventID, item.SlotID, item.localDate, item.Start)
	}
	return agendaHash(parts...)
}

func agendaQueryHash(request dto4calendarius.AgendaRequest) string {
	return agendaHash(string(request.SpaceID), request.From, request.To, request.TimeZone)
}

func agendaHash(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = fmt.Fprintf(h, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

func decodeAgendaCursor(request dto4calendarius.AgendaRequest) (offset int, prefix string, err error) {
	if request.Cursor == "" {
		return 0, "", nil
	}
	decoded, _ := base64.RawURLEncoding.DecodeString(request.Cursor)
	if parts := strings.Split(string(decoded), "."); len(parts) == 3 && parts[1] == agendaQueryHash(request) {
		if offset, err = strconv.Atoi(parts[0]); err == nil && offset > 0 {
			return offset, parts[2], nil
		}
	}
	return 0, "", validation.NewErrBadRequestFieldValue("cursor", "must be the nextCursor of a request with the same other parameters")
}

func addDays(date string, days int) string {
	day, _ := time.Parse(time.DateOnly, date)
	return day.AddDate(0, 0, days).Format(time.DateOnly)
}

func datesBetween(first, last string) (dates []string) {
	for date := first; date <= last; date = addDays(date, 1) {
		dates = append(dates, date)
	}
	return dates
}

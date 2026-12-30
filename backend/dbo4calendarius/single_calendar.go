package dbo4calendarius

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

const (
	SinglesField    = "singles"
	SingleRefsField = "singleRefs"
	singleDayLimit  = 7
)

// SingleCalendarSlot carries only the existing timing fields needed to place a
// one-off slot. The authoritative slot contains its details and relationships.
type SingleCalendarSlot struct {
	Timing
	Repeats RepeatPeriod `json:"repeats" firestore:"repeats"`
}

// SingleCalendarBrief is the small calendar rendering of a one-off happening.
type SingleCalendarBrief struct {
	Type   HappeningType                  `json:"type" firestore:"type"`
	Kind   HappeningKind                  `json:"kind,omitempty" firestore:"kind,omitempty"`
	Status string                         `json:"status" firestore:"status"`
	Title  string                         `json:"title" firestore:"title"`
	Slots  map[string]*SingleCalendarSlot `json:"slots" firestore:"slots"`
	// Non-nil means the contact list is known, including an explicit empty list.
	ContactIDs *[]string `json:"contactIDs,omitempty" firestore:"contactIDs,omitempty"`
}

func (v SingleCalendarBrief) HappeningBase() HappeningBase {
	base := HappeningBase{Type: v.Type, Kind: v.Kind, Status: v.Status, Title: v.Title, Slots: make(map[string]*HappeningSlot, len(v.Slots))}
	for id, slot := range v.Slots {
		if slot == nil {
			base.Slots[id] = nil
		} else {
			base.Slots[id] = &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: slot.Timing, Repeats: slot.Repeats}}
		}
	}
	return base
}

// SingleCalendarRef addresses a long or unscheduled happening by ID. Both
// bounds are inclusive civil dates, or both are absent for an undated event.
type SingleCalendarRef struct {
	DateMin *string `json:"dateMin,omitempty" firestore:"dateMin,omitempty"`
	DateMax *string `json:"dateMax,omitempty" firestore:"dateMax,omitempty"`
}

// Undated requires both bounds to be absent. A malformed partial reference is
// ignored by the agenda, even if its only present bound is an empty string.
func (v SingleCalendarRef) Undated() bool {
	return v.DateMin == nil && v.DateMax == nil
}

func (v SingleCalendarRef) Overlaps(first, last string) bool {
	return v.DateMin != nil && v.DateMax != nil && isCalendarDate(*v.DateMin) && isCalendarDate(*v.DateMax) &&
		*v.DateMin <= *v.DateMax && *v.DateMin <= last && *v.DateMax >= first
}

type SingleCalendarProjection struct {
	Days map[string]*SingleCalendarBrief
	Ref  *SingleCalendarRef
}

type slotCalendarRange struct {
	first string
	last  string
	slot  *SingleCalendarSlot
}

// ProjectSingleCalendar derives a detached snapshot from the authoritative slot
// fields. The legacy dates list is a fallback for malformed records only.
func ProjectSingleCalendar(spaceID coretypes.SpaceID, h *HappeningDbo) SingleCalendarProjection {
	if h == nil || h.Type != HappeningTypeSingle || (h.Status != HappeningStatusActive && h.Status != HappeningStatusCanceled) {
		return SingleCalendarProjection{}
	}
	bound := singleCalendarBounds{}
	slots := make(map[string]slotCalendarRange, len(h.Slots))
	for id, slot := range h.Slots {
		first, last := singleSlotDates(slot)
		var brief *SingleCalendarSlot
		if slot != nil {
			brief = &SingleCalendarSlot{Timing: slot.Timing, Repeats: slot.Repeats}
		}
		slots[id] = slotCalendarRange{first: first, last: last, slot: brief}
		extendSingleBounds(&bound, first, last)
	}
	if bound.first == "" {
		for _, date := range h.Dates {
			if isCalendarDate(date) {
				extendSingleBounds(&bound, date, date)
			}
		}
	}
	if bound.first == "" {
		if h.Kind == HappeningKindEvent {
			return SingleCalendarProjection{Ref: &SingleCalendarRef{}}
		}
		return SingleCalendarProjection{}
	}
	if end := addCalendarDays(bound.first, singleDayLimit-1); isCalendarDate(end) && bound.last > end {
		return SingleCalendarProjection{Ref: &SingleCalendarRef{DateMin: &bound.first, DateMax: &bound.last}}
	}

	contactIDs := SingleCalendarContactIDs(spaceID, h.Related)
	days := make(map[string]*SingleCalendarBrief)
	for date := bound.first; ; date = addCalendarDays(date, 1) {
		brief := &SingleCalendarBrief{
			Type: h.Type, Kind: h.Kind, Status: h.Status, Title: h.Title,
			Slots: make(map[string]*SingleCalendarSlot), ContactIDs: &contactIDs,
		}
		for id, slot := range slots {
			if (slot.first == "" && date == bound.first) || (slot.first <= date && date <= slot.last) {
				brief.Slots[id] = slot.slot
			}
		}
		if len(brief.Slots) != 0 || len(slots) == 0 {
			days[date] = brief
		}
		if date == bound.last {
			break
		}
	}
	return SingleCalendarProjection{Days: days}
}

// SingleCalendarContactIDs returns the sorted whole-event, same-Space
// contact IDs used by the one-off calendar filter.
func SingleCalendarContactIDs(spaceID coretypes.SpaceID, related dbo4linkage.RelatedModules) []string {
	ids := make(map[string]struct{})
	for key, relationship := range related[ParticipantRolesModuleID][ParticipantRolesCollectionID] {
		if relationship == nil || (!relationship.Associated && len(relationship.RolesOfItem) == 0 && len(relationship.RolesToItem) == 0) {
			continue
		}
		id, owner, qualified := strings.Cut(key, "@")
		if id == "" || (qualified && owner != string(spaceID)) {
			continue
		}
		ids[id] = struct{}{}
	}
	contacts := make([]string, 0, len(ids))
	contacts = slices.AppendSeq(contacts, maps.Keys(ids))
	slices.Sort(contacts)
	return contacts
}

type singleCalendarBounds struct {
	first, last string
}

func extendSingleBounds(bounds *singleCalendarBounds, first, last string) {
	if first != "" {
		bounds.first = min(cmp.Or(bounds.first, first), first)
		bounds.last = max(bounds.last, last)
	}
}

func singleSlotDates(slot *HappeningSlot) (first, last string) {
	if slot == nil || !isCalendarDate(slot.Start.Date) {
		return "", ""
	}
	first, last = slot.Start.Date, slot.Start.Date
	if slot.Start.Time == "" {
		if isCalendarDate(slot.End.Date) {
			last = max(first, slot.End.Date)
		}
		return first, last
	}
	// A slot without its own zone uses its recorded wall clock for the index.
	// This makes its keys stable even if the Space changes time zone. The
	// agenda reads adjacent days and resolves its actual instants in the Space.
	zone, err := SlotLocation(slot, time.UTC)
	if err != nil {
		return first, last
	}
	start, ok := SlotInstant(first, slot.Start.Time, slot.UTCOffset, zone)
	if !ok {
		return first, last
	}
	end, reason := TimedSlotEnd(start, slot.Timing, zone)
	if reason != "" {
		return first, last
	}
	if slot.TimeZone == "" && slot.UTCOffset != "" {
		_, offset := start.Zone()
		if offset >= -12*60*60 && offset <= 14*60*60 {
			zone = time.FixedZone("", offset)
		}
	}
	first = start.In(zone).Format(time.DateOnly)
	// Timed ranges are half-open. An event that ends at midnight leaves that
	// date unoccupied, and an event of zero length still appears at its start.
	if end.After(start) {
		end = end.Add(-time.Nanosecond)
	}
	last = end.In(zone).Format(time.DateOnly)
	if !isCalendarDate(first) || !isCalendarDate(last) {
		return slot.Start.Date, slot.Start.Date
	}
	return first, max(first, last)
}

// SingleCalendarDates returns the sorted union of keys affected by two versions.
func SingleCalendarDates(before, after SingleCalendarProjection) []string {
	set := make(map[string]struct{}, len(before.Days)+len(after.Days))
	for date := range before.Days {
		set[date] = struct{}{}
	}
	for date := range after.Days {
		set[date] = struct{}{}
	}
	return slices.Sorted(maps.Keys(set))
}

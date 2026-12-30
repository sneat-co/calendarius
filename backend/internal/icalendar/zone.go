package icalendar

import (
	"fmt"
	"regexp"
	"slices"
	"time"
)

type zoneRange struct {
	location    *time.Location
	first, last int // last == 1 denotes no end date
}

func offset(seconds int) string {
	sign := "+"
	if seconds < 0 {
		seconds = -seconds
		sign = "-"
	}
	return fmt.Sprintf("%s%02d%02d", sign, seconds/3600, seconds%3600/60)
}

var zoneName = regexp.MustCompile("^[A-Za-z0-9_+/-]+$")

type transition struct {
	kind, from, to, rule string
}

func (w *writer) observance(t transition, at time.Time) {
	w.line("BEGIN:" + t.kind)
	w.line("DTSTART:" + at.Format(dateTime))
	w.line("TZOFFSETFROM:" + t.from)
	w.line("TZOFFSETTO:" + t.to)
	if t.rule != "" {
		w.line(t.rule)
	}
	w.line("END:" + t.kind)
}

func (w *writer) zone(z zoneRange) bool {
	if !zoneName.MatchString(z.location.String()) || z.first < 1970 || z.last-z.first > 100 {
		return false
	}
	w.line("BEGIN:VTIMEZONE")
	w.line("TZID:" + z.location.String())
	start := time.Date(z.first, 1, 1, 0, 0, 0, 0, z.location)
	_, initial := start.Zone()
	w.observance(transition{"STANDARD", offset(initial), offset(initial), ""}, start)
	// Finite series use actual transitions. Open series must have a stable
	// annual rule over two complete weekday/leap cycles of the installed tzdata.
	last := z.last
	if last == 1 {
		last = z.first + 27
	}
	var firstYear []transition
	for year := z.first; year <= last; year++ {
		var thisYear []transition
		at := time.Date(year, 1, 1, 0, 0, 0, 0, z.location)
		for {
			_, next := at.ZoneBounds()
			if !next.After(at) || next.Year() != year {
				break
			}
			_, before := at.Zone()
			_, after := next.Zone()
			at = next
			if before == after {
				continue
			}
			local := next.UTC().Add(time.Duration(before) * time.Second)
			kind := "STANDARD"
			if after > before {
				kind = "DAYLIGHT"
			}
			change := transition{kind: kind, from: offset(before), to: offset(after)}
			if z.last == 1 {
				n := (local.Day()-1)/7 + 1
				if local.AddDate(0, 0, 7).Month() != local.Month() {
					n = -1
				}
				day := []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}[local.Weekday()]
				change.rule = fmt.Sprintf("RRULE:FREQ=YEARLY;BYMONTH=%d;BYDAY=%d%s", local.Month(), n, day)
				if year == z.first {
					w.observance(change, local)
				}
				change.rule += local.Format("150405")
				thisYear = append(thisYear, change)
			} else {
				w.observance(change, local)
			}
		}
		if year == z.first {
			firstYear = thisYear
		} else if !slices.Equal(firstYear, thisYear) {
			return false
		}
	}
	w.line("END:VTIMEZONE")
	return true
}

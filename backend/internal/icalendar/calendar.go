// Package icalendar encodes read-only snapshots. Callers supply the authorized,
// effective schedule. No recipient data or scheduling messages enter this API.
package icalendar

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	dateTime = "20060102T150405"
	date     = "20060102"
)

// UID keeps the original slot, even if a cancellation, move or rename changes
// what is displayed. A separate occurrence file is distinct from a master.
func UID(space, happening, slot, original string) string {
	data, _ := json.Marshal([4]string{space, happening, slot, original})
	return fmt.Sprintf("%x@sneat.app", sha256.Sum256(data))
}

type Event struct {
	UID, Title string
	Start, End time.Time
	AllDay     bool
	// Weekly series use the original start's location and inclusive final date.
	Weekdays []string
	Until    time.Time
	Excluded []time.Time
	// A moved instance uses its master's UID and the original local start.
	RecurrenceID time.Time
}

type writer struct{ strings.Builder }

func (w *writer) line(s string) {
	limit := 75
	for len(s) > limit {
		n := limit
		for !utf8.RuneStart(s[n]) {
			n--
		}
		w.WriteString(s[:n])
		w.WriteString("\r\n ")
		s = s[n:]
		limit = 74
	}
	w.WriteString(s)
	w.WriteString("\r\n")
}

var escape = strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\r\n", "\\n", "\n", "\\n", "\r", "\\n")

func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, escape.Replace(s))
}

func (w *writer) clock(name string, t time.Time) {
	if t.Location() == time.UTC {
		w.line(name + ":" + t.Format(dateTime) + "Z")
	} else {
		w.line(name + ";TZID=" + t.Location().String() + ":" + t.Format(dateTime))
	}
}

func (w *writer) event(e Event, stamp string) {
	w.line("BEGIN:VEVENT")
	w.line("UID:" + e.UID)
	w.line("DTSTAMP:" + stamp)
	w.line("SEQUENCE:0")
	w.line("SUMMARY:" + safeText(e.Title))
	w.line("STATUS:CONFIRMED")
	if !e.RecurrenceID.IsZero() {
		w.clock("RECURRENCE-ID", e.RecurrenceID)
	}
	switch {
	case e.AllDay:
		w.line("DTSTART;VALUE=DATE:" + e.Start.Format(date))
		w.line("DTEND;VALUE=DATE:" + e.End.Format(date))
	case len(e.Weekdays) > 0:
		w.clock("DTSTART", e.Start)
		// A local DTEND in the autumn fold can name the earlier instant.
		w.line(fmt.Sprintf("DURATION:PT%dS", int64(e.End.Sub(e.Start)/time.Second)))
		rule := "RRULE:FREQ=WEEKLY;BYDAY=" + strings.ToUpper(strings.Join(e.Weekdays, ","))
		if !e.Until.IsZero() {
			rule += ";UNTIL=" + e.Until.UTC().Format(dateTime) + "Z"
		}
		w.line(rule)
		for _, t := range e.Excluded {
			w.clock("EXDATE", t)
		}
	default:
		w.clock("DTSTART", e.Start.UTC())
		w.clock("DTEND", e.End.UTC())
	}
	w.line("END:VEVENT")
}

// Encode rejects an unrepresentable zone rather than exporting a misleading
// UTC-based weekly recurrence. Multiple slots in one zone share its definition.
func Encode(events []Event, now time.Time) (string, bool) {
	var w writer
	w.line("BEGIN:VCALENDAR")
	w.line("VERSION:2.0")
	w.line("PRODID:-//Sneat App//Calendarius//EN")
	w.line("CALSCALE:GREGORIAN")
	zones := map[string]zoneRange{}
	for _, e := range events {
		if len(e.Weekdays) == 0 || e.Start.Location() == time.UTC {
			continue
		}
		name := e.Start.Location().String()
		z, ok := zones[name]
		if !ok {
			z = zoneRange{e.Start.Location(), e.Start.Year(), e.Until.Year()}
		}
		z.first = min(z.first, e.Start.Year())
		if e.Until.IsZero() || z.last == 1 {
			z.last = 1
		} else {
			z.last = max(z.last, e.Until.Year())
		}
		zones[name] = z
	}
	names := make([]string, 0, len(zones))
	for name := range zones {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if !w.zone(zones[name]) {
			return "", false
		}
	}
	stamp := now.UTC().Format(dateTime) + "Z"
	for _, e := range events {
		w.event(e, stamp)
	}
	w.line("END:VCALENDAR")
	return w.String(), true
}

# One-off calendar days

Calendarius keeps the authoritative one-off happening under
`spaces/{spaceID}/ext/calendarius/happenings/{eventID}`. It projects eligible
active and canceled events onto the existing `days/{YYYY-MM-DD}` documents
under the same extension. The projection uses a `singles` map keyed by event ID.

```json
{
  "singles": {
    "picnic": {
      "type": "single",
      "kind": "event",
      "status": "active",
      "title": "Family picnic",
      "slots": {
        "once": {
          "start": {"date": "2027-05-01", "time": "11:00"},
          "timeZone": "Europe/Dublin",
          "durationInMinutes": 90,
          "repeats": "once"
        }
      },
      "contactIDs": ["alex"]
    }
  }
}
```

The brief carries the relevant slot timings, including an explicit end and UTC
offsets when supplied. Timed events occupy a half-open range, so an event that
ends at midnight occupies the preceding day. Date-only ranges include both
endpoints. A legacy slot without its own zone uses its recorded wall clock
for indexing and the Space zone for server agenda timing.

The owner replied “Approve same-Space contact references” on Dec 30. The optional
`contactIDs` list contains normalized IDs for whole-event Contactus contact
relationships with a document-level role or typed association. An explicit
empty list records that the event has no eligible contacts. An absent field
identifies a legacy brief whose contact filter keys are unknown. The projection
carries neither the relationship payload nor the contact record.
For a short one-off, changing these contact IDs goes through the Calendar
participant operations so the day brief and happening update together.
Generic linkage still handles changes that keep the projected contact IDs.

An undated Event or a one-off spanning more than seven civil dates uses
`singleRefs.{eventID}` on the existing `spaces/{spaceID}/ext/calendarius` Space
document. Each dated reference has inclusive `dateMin` and `dateMax` bounds.
An undated Event has an empty reference. Documents for individual days carry
short one-offs, recurring adjustments, and incoming moves.

Writers update authoritatively stored data and affected projection keys in
one transaction. Short changes visit at most seven old and seven new dates,
with at most one update per affected day and one optional Space update.
Regular calendar writes, the Event contract, managed shows and their
participant plans, and source-linked date tasks use the same projection.
Existing day documents receive field-path updates. The legacy administrative
day cleanup skips any day that carries one-offs and rechecks candidates
inside the deletion transaction.

The server agenda reads the readable Space and its Calendarius schedule, then
the exact day keys in the requested instant range's civil-date envelope. It
shares that key batch with recurring adjustments, reads legacy recurring data
when required, and opens long-event details only through overlapping reference
keys. A UTC day has three possible civil date keys and a UTC week has nine,
whether there are five short events or one hundred. The undated diagnostic
uses its reference key without loading the event. Agenda reads never write
the calendar.

Synthetic checks exercise read counts, conditional inserts, transaction retries,
same-day updates, contact keys, cancellations, rescheduling, short and long
transitions, DST, and Firestore field encoding. The 512 KiB, 24,000-entry and
6 MiB index-data budgets leave room below the platform limits. They estimate all
stored fields and coexist with the recurring writer's separate capacity checks.

Existing authoritative happenings may lack this projection. That inventory
blocks a live cutover until the owner authorizes a backfill and its verification.

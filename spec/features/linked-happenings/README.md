---
format: https://specscore.md/feature-specification
status: Draft
---

# Feature: Linked happenings (hub and copies across Spaces)

> [SpecScore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/sneat-co/calendarius/spec/features/linked-happenings?op=explore) | [Edit](https://specscore.studio/app/github.com/sneat-co/calendarius/spec/features/linked-happenings?op=edit) | [Ask question](https://specscore.studio/app/github.com/sneat-co/calendarius/spec/features/linked-happenings?op=ask) | [Request change](https://specscore.studio/app/github.com/sneat-co/calendarius/spec/features/linked-happenings?op=request-change) |
**Status:** Draft
**Source Ideas:** —
**Date:** 2026-11-09
**Owner:** alex

## Summary

One happening lives in several Spaces at once, kept in step through one hub happening.

A **hub** happening in one
Space is the source of truth for the fields everyone shares. Each other Space
that must see it holds a **copy**: an ordinary happening in that Space, so
each person's calendar is just their own Space. Copies are never synced with
each other directly. Every change goes through the hub:

1. **Stage 1 (one transaction):** the actor's change is written to the hub and
   to the actor's copy, together with every copy that can refuse the change.
   When the hub has few copies, all copies are written here too.
2. **Stage 2 (queue):** the remaining copies are updated by queued tasks that
   carry the hub's new revision and apply only if that revision is newer than
   the copy's.

Calendarius owns the mechanism. A consuming module only declares the links:
which hub, which Spaces get copies, and which copies can refuse a change. No
consuming product appears in this mechanism.

Founder, 2026-11-09: "duplicate happenings will be used widely and belongs to
calednarius". The two-stage model is quoted from the same ruling: "user initiage
chage - his and group happening updated in transaction - a message to update
other happenings queued".

## Problem

Calendarius happenings are Space-bound:
`/spaces/{spaceID}/ext/calendarius/happenings/{id}`
(`backend/dbo4calendarius/happening.go:16-18`). Products need the same meeting
to appear in several Spaces, for example a group's Space and each participant's
own Space. Today Calendarius has nothing for that:

- The happening hierarchy (`related["calendarius"]["happenings"]`) is same-Space
  only. The adapter rejects any endpoint outside the hub's Space
  (`backend/facade4calendarius/event_happening_hierarchy.go:41-43`).
- `HappeningDbo.Version` is an optimistic-concurrency revision for
  `kind=event` happenings only. Other happenings have no revision
  (`backend/dbo4calendarius/happening_dbo.go:21-23`).
- There is no copy, link or propagation code. The only queued task
  (`QueueHappeningBrief`, `backend/const4calendarius/queues.go:3`) rebuilds one
  Space's brief. Its own comment says nothing enqueues it today
  (`backend/delays4calendarius/happening_delays.go:56-65`), so Calendarius has
  never run a queued task in production.
- There is no double-booking or availability check. The only overlap checks
  are financial (`backend/facade4calendarius/financial_agreement_charges.go:644`).
  Slot claims exist in eventius, not here
  (`sneat-co/eventius backend/eventius/handlers.go:125,522-552`).

## Behavior

### Terms

| Term | Meaning |
|---|---|
| Hub | The happening that holds the shared fields and the revision. It lives in the hub Space. |
| Copy | A happening in another Space that mirrors the hub's shared fields. It is a normal happening, so that Space's calendar, brief and reminders work unchanged. |
| Link | The hub's record of one copy: copy Space, copy happening ID, and whether the copy is **gating**. |
| Gating copy | A copy whose Space can refuse a change, for example because its owner is busy at the new time. It is always written in stage 1. |
| Revision | `linkRevision` on the hub. It is a monotonic int64, incremented on every change to a shared field. |
| Applied revision | `linkedFrom.appliedRevision` on a copy: the hub revision the copy reflects. |
| Declaring module | The module that creates links and supplies the authorizer (see REQ: injected-authorizer). |

### Storage

- The hub carries `linkRevision` and `linkedCopies`, a map keyed by
  `{spaceID}/{happeningID}`. Each entry holds `{spaceID, happeningID, gating,
  linkedAt}`. The hub does not record per-copy progress, because writing the
  hub after every queued apply would make the hub a contention point.
- A copy carries `linkedFrom {spaceID, happeningID, appliedRevision, endedAt?}`.
- Both live on the existing happening record and Space brief. There is no new
  collection, so `firestore-approved-root-collections` and
  `sneat-is-space-bounded` hold: each record stays under its own
  `/spaces/{spaceID}/ext/calendarius/`.

### Shared and private fields

| Shared (copied from the hub) | Private (never travels) |
|---|---|
| `type`, `kind`, `status`, `canceled` | `tags` (personal tags) |
| `title`, `summary`, `description` | notes, reminders and any field a later copy-local feature adds |
| `slots` (times, recurrence, zone, duration), `levels` | `related` (contact links are Space-local IDs) |
| `adjustments` (cancelled or rescheduled occurrences) | `userIDs`, `participantIDs`, `sharedTo` |
| `dates` | `prices`, `priceRevision` (money is never mirrored; see paymentus) |
| `ext[<id>]` only for extension IDs the link names as shared | every other `ext[<id>]`, `createdAt`, `createdBy` |

On a copy, shared fields are read-only. An edit to a shared field through a
copy goes through the hub (stage 1). Private fields on a copy are edited
directly, in that Space only.

### Stage 1: the transaction

`ChangeLinkedHappening(actor, ref, change)` is called with the hub or any copy
as `ref`. In one transaction, with all reads before the first write (Firestore
rejects reads after writes):

1. Read the hub, the actor's copy (if any), and every gating copy together with
   the records its conflict check needs (see Conflict check in stage 1).
2. If the hub plus all copies is at most `InlineHappeningWriteLimit` (10)
   happenings, read all the copies too.
3. Ask the injected authorizer whether the actor may make this change.
4. Run the conflict check for every gating copy (see REQ: conflict-check-in-stage-1).
   A refusal aborts the transaction and returns the reason.
5. Write the hub with `linkRevision + 1`.
6. Write each copy that was read, through the apply function.
7. If any copy was not written, enqueue one fan-out task (see Stage 2).

### Inline limit

Founder, 2026-11-09: "But maybe allow sync update for small groups. Like up to
10?", then "10 is a good resonable number. You can hardcode it for now. Can be
made configurable later if needed.", and "So it's up to 9 members - 10
happenings to update (group happening included)".

- `InlineHappeningWriteLimit = 10` is a hard-coded Calendarius constant. It
  counts happenings written in the stage-1 transaction, the hub included. It is
  not a per-caller setting. It can become configurable later if a product needs
  a different value.
- A hub with up to 9 copies writes all of them in stage 1. Each copy is also its
  Space's brief document, so this is up to 20 document writes.
- A hub with 10 or more copies writes the hub, the actor's copy and the gating
  copies in stage 1. It queues the rest. An actor who has no copy (for example
  an operator acting for the declaring module) writes the hub and the gating
  copies only.
- The limit also bounds that path. `LinkCopy` refuses a new gating link when
  the hub already has `InlineHappeningWriteLimit - 2` (8) gating copies, so the
  hub, the actor's copy and the gating copies never exceed 10 happenings.
- Reads count too: each gating copy adds its conflict-check reads to the
  transaction's lock set.
- Consequences: a hub with 2 copies (for example a 1:1 meeting) and most small
  groups are consistent when the transaction commits. A larger transaction
  holds more document locks, so contention rises and it is bounded by
  Firestore's transaction limits. That is why the limit stays small. If one
  inline copy cannot be written, the whole change fails. At this size that is
  acceptable.

### One apply function

`applyLinkedCopy(tx, hub, copyRef)` is the only code that writes shared fields
to a copy. Stage 1 and the queue handler both call it, with the same revision
check. There is no second sync implementation.

- If the copy is gone, or its link has ended, the function writes nothing and
  returns.
- If `copy.appliedRevision >= hub.linkRevision`, the function writes nothing and
  returns.
- Otherwise it overwrites the copy's shared fields from the hub, sets
  `appliedRevision = hub.linkRevision`, and rebuilds the copy Space's brief
  through `NewCalendarHappeningBriefFromDbo`
  (`backend/dbo4calendarius/calendarius_space_dbo.go:55`), the single brief
  projection.

### Who may write a copy

A copy usually sits in a Space the actor does not belong to: a participant's
change writes the organizer's copy, and a queued task has no actor at all.
Core's Space worker admits only members (`sneat-core-modules
spaceus/dal4spaceus/space_worker.go:126-137`).

- Consent is given once, at link time. `LinkCopy` calls `AuthorizeLink`, which
  must prove authority over the **target** Space: the actor is a member of it
  (for example the person joining links their own Space), or the declaring
  module presents a one-use consent from such a member. Authority over the hub
  alone is never enough.
- After that, `applyLinkedCopy` writes the copy through a Calendarius link
  worker. It authorizes by the link, not by membership: the copy must be listed
  in the hub's `linkedCopies`, and the copy's `linkedFrom` must name that hub.
  It writes only shared fields and the brief.
- The link worker never relies on the empty-user branch of that check, which
  lets an empty user ID through for non-system Spaces (`space_worker.go:133`).
  An empty principal is an error.

### Stage 2: the queue

The queue is the one Sneat already uses: `strongo/delaying` delayers registered
through `extension.RegisterDelays` (Calendarius already does this in
`backend/calendariusext/module.go:26`). In production these are backed by
Google Cloud Tasks through `sneat-go-host` `taskshost`: `CreateTask` sends an
OIDC-authenticated HTTP POST to `/_tasks/{key}`
(`sneat-go-host@v0.7.1 taskshost/service.go:17-22,85-119`; sneat-go pins
`sneat-go-host v0.20.0` and `strongo/delaying v0.2.10`, `go.mod:115,135`). A
new queue `linked-happenings` is added next to `QueueHappeningBrief`.

- Stage 1 enqueues exactly one **fan-out task** `(hubSpaceID, hubHappeningID,
  minRevision)`, whatever the number of copies, so the transaction makes one
  queue call. The fan-out handler reads the hub and enqueues one **apply task**
  `(hubSpaceID, hubHappeningID, copySpaceID, copyHappeningID, minRevision)` for
  each copy that stage 1 did not write. Tasks never carry field values. The
  apply handler reads the hub's current state, so tasks that arrive out of
  order converge on the latest revision.
- The fan-out task is enqueued inside the stage-1 transaction, before commit.
  This follows the precedent of `facade4auth.SetRegistrationRecordedHook`,
  which schedules a delayed task from inside the transaction
  (`sneat-core-modules auth/facade4auth/app_registration.go:117-120`). If the
  enqueue fails, the transaction fails, so a committed change is never left
  without its task. When Firestore retries the transaction body, the task may be
  enqueued more than once. That is harmless, because applying is idempotent.
- A task can run before its transaction commits, or for a transaction that
  aborted. If `hub.linkRevision < minRevision`, the handler returns a retryable
  error and Cloud Tasks retries with backoff. A task for an aborted transaction
  either runs out of retries without writing anything or, after a later change,
  applies that later state. Both are correct.
- The apply handler runs `applyLinkedCopy` in one transaction on the copy's
  Space, and reads the hub in that transaction too.
- Operations: the Cloud Tasks queue `linked-happenings` must be provisioned in
  each Google Cloud project before the feature is enabled.
- Local development uses the goroutine delayer, which sleeps briefly and runs
  the task once with no retry (`strongo/delaying goroutine_delayer.go`). An
  early task there would be lost, so the local delayer must retry a retryable
  error before AC: early-task-retries can hold locally.
- Propagation is event-driven. Nothing polls.

### Link creation and ending

- `LinkCopy(actor, hubRef, targetSpaceID, gating)` runs in one transaction. It
  calls `AuthorizeLink` (see Who may write a copy). For a gating link it also
  runs the conflict check against the target Space and refuses on conflict. It
  then creates the copy from the hub's current shared fields, with
  `appliedRevision = linkRevision`, and adds the entry to `linkedCopies`. Adding
  a link does not change the revision.
- `UnlinkCopy(actor, hubRef, copyRef)` calls `AuthorizeUnlink`, removes the entry from `linkedCopies`
  and sets `linkedFrom.endedAt` on the copy. By default it also sets the copy's
  `status` to `archived`, so the past stays visible and nothing future is shown
  (see Open Questions: ended-copy-fate).
- A copy's Space owner may not delete a linked copy. Ending the link is the
  declaring module's operation, because it usually means leaving something
  (see Open Questions: copy-owner-delete).
- Cancelling or deleting the hub is a change to a shared field (`status`), so
  it propagates like any other change.

### Conflict check in stage 1

A gating copy's Space refuses a change when a new or moved occurrence of the
hub overlaps another active happening in that Space, the copy itself excluded.

- Recurring happenings come from the Space's brief map `recurringHappenings`
  (`backend/dbo4calendarius/calendarius_space_dbo.go:70`). Their occurrences are
  expanded with the existing helpers (`WeeklyOccurrenceStart` and
  `originalOccurrences`, `backend/dbo4calendarius/recurring_expand.go:60,92`)
  over a bounded horizon.
- Single happenings, bookings and events are not in that map. They are read by
  a query, inside the transaction, of the Space's active happenings in the
  horizon.
- If the Space has `kind=availability` happenings, the new occurrences must
  also fall inside them.
- The same check runs when a gating link is created. The check reads only the gating Space's own records. The
double-booking question is therefore answered inside each person's own Space,
and never needs a cross-Space index.

### Failure and retry

| Failure | Result |
|---|---|
| The authorizer or a conflict check refuses | Stage 1 aborts. Nothing is written or enqueued. The caller gets the reason. |
| An inline copy cannot be written | Stage 1 aborts. The whole change fails. |
| Enqueue fails inside stage 1 | Stage 1 aborts. |
| The transaction body is retried | The fan-out task may be enqueued once per attempt. `taskshost` sets no task name, so nothing deduplicates it (`taskshost/service.go:94-117`). Duplicates are harmless because applying is idempotent. |
| A queued apply fails with a transient error | Cloud Tasks retries with backoff. Retries are safe because the apply is idempotent. |
| The copy, or its Space, no longer exists | The apply writes nothing. It enqueues one hub-side task that ends the link. |
| Retries are exhausted | The failure is logged as an error. Any later change to the hub enqueues every non-inline copy again, and `ResyncLinkedHappening(hubRef)` enqueues all copies on demand, so a stale copy is repaired by the next event. |

## Requirements

### REQ: hub-is-source-of-truth
Shared fields of a linked happening are changed only on the hub. A copy never
writes shared fields to another copy, and a copy's shared fields are read-only
except through `applyLinkedCopy`.

### REQ: hub-revision
Every change to a hub's shared fields increments `linkRevision` by exactly 1 in
the same transaction.

### REQ: private-fields-stay
Fields in the private column of the table above are never read from one Space
and written to another by this feature.

### REQ: two-stage-change
A change writes the hub, the actor's copy and all gating copies in one
transaction. Every other copy is written either in that same transaction
(REQ: inline-write-limit) or by a queued task.

### REQ: inline-write-limit
`InlineHappeningWriteLimit` is a hard-coded constant equal to 10. It counts
happenings written in the stage-1 transaction, the hub included. When the hub
has at most 9 copies, stage 1 writes every copy. Otherwise stage 1 writes the
hub, the actor's copy and the gating copies, and queues the rest.

### REQ: single-apply-function
Stage 1 and the queue handler write copies only through `applyLinkedCopy`. It
applies a copy only when the hub's revision is newer than the copy's applied
revision.

### REQ: queued-and-event-driven
Queued work uses the existing `strongo/delaying` delayers backed by Cloud Tasks,
on a `linked-happenings` queue. Stage 1 enqueues one fan-out task inside its
transaction. No job polls for stale copies.

### REQ: idempotent-out-of-order
Delivering the same task twice, or delivering tasks for revisions N and N+1 in
either order, leaves the copy at the hub's latest revision with one write per
newer revision at most.

### REQ: conflict-check-in-stage-1
For each gating copy, stage 1 runs the overlap check described above against
that copy's own Space. A conflict aborts the change.

### REQ: injected-authorizer
The declaring module supplies a `LinkedHappeningAuthorizer` with
`AuthorizeLink`, `AuthorizeUnlink` and `AuthorizeChange`. It is called inside the
transaction after the reads and before the writes, the same shape as
`facade4linkage.SpaceLinkAuthorizer`
(`sneat-core-modules linkage/facade4linkage/space_links.go:34-43`). Calendarius
has no global default policy. A queued apply is not re-authorized, because it
only replays a change that was already authorized.

### REQ: link-lifecycle
`LinkCopy` authorizes against the target Space, checks conflicts for a gating
link, and creates the copy and the link in one transaction. `UnlinkCopy`
removes the link and marks the copy ended in one transaction. Linking and
unlinking never change `linkRevision`.

### REQ: link-is-the-write-authority
After a link exists, `applyLinkedCopy` writes the copy by the link's authority,
checked on both ends. It never writes with an empty principal and never writes
private fields.

### REQ: gating-cap
A hub has at most `InlineHappeningWriteLimit - 2` gating copies.

## Acceptance Criteria

### AC: small-hub-consistent-at-commit
Given a hub with 9 copies (8 participants plus the organizer),
When the organizer moves the meeting from 18:00 to 19:00,
Then all 10 happenings show 19:00 and `appliedRevision = linkRevision` when the
transaction commits, and no task is enqueued.

### AC: large-hub-queues-the-rest
Given a hub with 10 copies, of which the organizer's copy is the only gating copy,
When the organizer moves the meeting,
Then the stage-1 transaction writes the hub and the organizer's copy and
enqueues one fan-out task, which enqueues 9 apply tasks. After they run, all 11
happenings carry the new revision.

### AC: conflict-refuses
Given an organizer whose gating copy's Space already has a happening on
Tuesday 19:00-19:30,
When a participant asks to move the shared meeting to Tuesday 19:00,
Then the change is refused with a conflict reason, the hub's revision is
unchanged, and no copy is written or enqueued.

### AC: out-of-order-tasks
Given a copy at revision 4 and tasks for revisions 5 and 6 delivered as 6 then 5,
When both run,
Then the copy is at revision 6 after the first task, and the second task writes
nothing.

### AC: early-task-retries
Given a task enqueued for revision 7 whose transaction has not committed,
When the handler runs and reads `linkRevision = 6`,
Then it returns a retryable error, and a later retry after commit applies
revision 7.

### AC: private-tags-survive
Given a copy with the personal tag `prep` and a hub change to the title,
When the copy is applied,
Then the copy has the new title and still has the tag `prep`, and the hub and
other copies have no `prep` tag.

### AC: copy-edit-goes-through-hub
Given an authorizer that lets participants edit the title, and a participant
who edits the title on their own copy,
When the change is saved,
Then the hub and the participant's copy carry the new title in one transaction,
and every other copy receives it inline or by queue.

### AC: unlink-archives-copy
Given a linked copy,
When the declaring module calls `UnlinkCopy`,
Then the hub no longer lists the copy, the copy has `linkedFrom.endedAt` and
`status = archived`, and later hub changes do not touch it.

### AC: gating-link-refuses-on-conflict
Given a hub meeting on Tuesdays 19:00 and a target Space with a happening on
Tuesday 19:00-19:30,
When the declaring module links a gating copy into that Space,
Then the link is refused, no copy is created, and the hub is unchanged.

### AC: link-needs-target-consent
Given an actor who is a member of the hub's Space but not of the target Space,
and no consent from a member of the target Space,
When the actor calls `LinkCopy` into the target Space,
Then the call is refused and nothing is written.

### AC: gating-cap-enforced
Given a hub that already has 8 gating copies,
When a ninth gating link is requested,
Then it is refused, and a non-gating link to the same Space is still allowed.

## Open Questions

Each item is a decision with a recommended default. Each requires
product-owner approval unless marked as decided.

### Decided: inline write limit
`InlineHappeningWriteLimit = 10`, hard-coded, counting the hub (founder,
2026-11-09; see Behavior, Inline limit). Not open.

### Decision: gating copies in stage 1
- Options: (a) every copy that can refuse a change (for example the organizer's
  availability, read from their own copy's Space) is written in stage 1, and
  display-only copies are queued; (b) every copy is display-only and conflicts
  are detected after the fact.
- Consequences: (a) prevents double-booking at the cost of a slightly larger
  transaction. (b) is simpler but can commit a change that a gating Space
  cannot honour.
- Recommended default: (a). This is the orchestrator's default and is recorded
  here only as a default.
- Requires product-owner approval.

### Decision: ended-copy-fate
- Options: (a) archive the copy and keep its history; (b) cancel it; (c) delete it.
- Consequences: (a) keeps past meetings in the person's calendar; (c) loses
  them.
- Recommended default: (a).
- Requires product-owner approval.

### Decision: copy-owner-delete
- Options: (a) a linked copy cannot be deleted by its Space's owner, only hidden
  through a private field; (b) deleting a copy ends the link.
- Consequences: (b) makes a calendar action silently mean "leave", which is a
  product decision that the declaring module should own.
- Recommended default: (a).
- Requires product-owner approval.

### Decision: maximum copies per hub
- Options: a hard cap on `linkedCopies` (for example 500), or no cap.
- Consequences: the hub document is limited to 1 MiB. A cap fails clearly
  instead of failing on document size.
- Recommended default: a cap of 500.
- Requires product-owner approval.

### Decision: conflict horizon
- Options: expand recurring occurrences for 8, 12 or 26 weeks when checking
  conflicts.
- Consequences: a longer horizon catches more conflicts and costs more CPU in
  stage 1.
- Recommended default: 12 weeks.
- Requires product-owner approval.

### Decision: link fields versus Linkage `related`
- Options: (a) dedicated `linkedCopies` and `linkedFrom` fields; (b) cross-Space
  `related` edges with `@{spaceID}` refs.
- Consequences: `related` edges authorize nothing by themselves
  (`sneat-core-modules linkage/const4linkage/reserved_space_link_roles.go:7-17`),
  and per-copy revision state does not fit them. (a) keeps the mechanism
  self-contained.
- Recommended default: (a).
- Requires product-owner approval.

---
*This document follows the https://specscore.md/feature-specification*

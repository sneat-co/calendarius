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

Round-1 review records (finding IDs `A-*` and `F-*` cited below) are in
commitius
[`spec/assets/committedme-group-spaces/reviews/`](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/README.md).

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
  Space's brief. Its own comment says nothing on `origin/main` enqueues it
  (`backend/delays4calendarius/happening_delays.go:56-65`). This spec makes no
  claim about past production runs.
- There is no double-booking or availability check. The only overlap checks
  are financial (`backend/facade4calendarius/financial_agreement_charges.go:644`).
  Slot claims exist in eventius, not here
  (`sneat-co/eventius backend/eventius/handlers.go:125,522-552`).
- Every existing happening mutation authorizes by Space membership only. All
  HTTP write routes (`backend/api4calendarius/routes.go:11-37`) run through
  `RunHappeningSpaceWorker` (`backend/dal4calendarius/worker.go:27`), which
  ends in Core's membership check (`sneat-core-modules
  spaceus/dal4spaceus/space_worker.go:126-137`). That worker already refuses
  one kind of externally owned happening, source-linked date tasks
  (`worker.go:51-58`). Nothing refuses linked happenings yet (A-B1, F-B1).

## Behavior

### Terms

| Term | Meaning |
|---|---|
| Hub | The happening that holds the shared fields and the revision. It lives in the hub Space. |
| Copy | A happening in another Space that mirrors the hub's shared fields through the projection below. It is a normal happening, so that Space's calendar, brief and reminders work unchanged. |
| Link | One hub-to-copy relationship, identified by a link ID. It records the target Space, whether the copy is **gating**, its state and its effective times. |
| Link ID | A deterministic ID: a base32 SHA-256 of hub Space ID, hub happening ID, target Space ID and link generation, truncated to 26 characters. It is alphanumeric, so it is a safe Firestore map key (F-m6). The copy's happening ID is the link ID. |
| Link generation | 1 for the first link of a target Space to a hub, plus 1 for each later link of the same target (rejoin). |
| Copy index | The hub's server-only record of its links (see Storage). |
| Gating copy | A copy whose Space can refuse a change, for example because its owner is busy at the new time. It is always written in stage 1. |
| Revision | `linkRevision` on the hub: a monotonic int64, incremented on every change to a shared field or an occurrence exception. |
| Applied revision | `linkedFrom.appliedRevision` on a copy: the hub revision the copy reflects. |
| Declaring module | The module that creates links and supplies the authorizer and observer. The hub stores its ID. |
| Effective window | A link's `[joinedAt, endedAt)`. The copy shows occurrences only inside it. |

### Storage

| Record | Path | Fields this feature adds |
|---|---|---|
| Hub | the existing happening record in the hub Space | `linkRevision`; `linkModule` (the declaring module's extension ID); `linkReceipts` (most recent last, at most 20, each `{requestID, fingerprint, revision}`), the same bounded-receipt pattern as `participantsRequestIDs` (`backend/dbo4calendarius/happening_dbo.go:42-44`); `linkExceptions` (see Occurrence exceptions) |
| Copy index | `/spaces/{hubSpaceID}/ext/calendarius/happeningLinks/{hubHappeningID}`, built with `dbo4spaceus.NewSpaceModuleItemKey` (`sneat-core-modules spaceus/dbo4spaceus/space_module_item.go:12`), the factory the day records use (`backend/dbo4calendarius/calendar_day.go:64-66`) | `links`: map from link ID to `{spaceID, happeningID, gating, state, joinedAt, endAt?, endMode?}`, with `state` one of `active` or `ending`; `generations`: map from target Space ID to its last generation |
| Copy | the existing happening record in the target Space | `linkedFrom {spaceID, happeningID, linkID, module, appliedRevision, joinedAt, endedAt?}` |

- There is no new root collection. Every record stays under its own
  `/spaces/{spaceID}/ext/calendarius/`, so `firestore-approved-root-collections`
  and `sneat-is-space-bounded` hold.
- The copy index is a separate document so that the hub, which members read,
  never lists other members' personal Space IDs. It is server-only (see
  Visibility).
- A target Space has at most one link in state `active` or `ending` per hub.
- Size: an index entry is about 200 bytes, so the 500-link cap (Decision:
  maximum copies per hub) keeps the index near 100 KB, far below Firestore's
  1 MiB document limit. Ended links are removed from `links`; `generations`
  keeps one counter per target ever linked.

### Visibility

`space.userIDs` is the Firestore read gate for the whole Space subtree
(`sneat-core-modules invitus/facade4invitus/claim_personal_invite.go:379-391`),
apart from server-only collections listed in the deployed rules
(`sneat-co/sneat-firebase firebase/firestore.rules:167-203`, for example
bookius `bookings` at `:200`).

| Record | Who can read it |
|---|---|
| Hub: shared fields, `linkRevision`, `linkModule`, `linkReceipts`, `linkExceptions` | Members of the hub Space. Receipts hold request IDs and payload hashes only. |
| Copy index | The backend only. `happeningLinks` is added to the server-only list (P-LH1). |
| Copy, shared and private fields | Members of the copy's Space. `linkedFrom` names only the hub, which a copy owner can already read as a hub-Space member. |
| Day exceptions | Members of the Space that holds that day record. |

No member-readable document lists another member's Space ID (ruling 2, F-M4).
See Decision: copy-index-visibility.

### Projection of shared fields

`projectLinkedFields(hub)` builds a copy's shared value from an allowlist.
Anything not allowlisted is copy-local and never travels (ruling 4, A-B5,
F-M9). The allowlist is recursive: a composite field is shared only in the
sub-fields named here.

| Field (`happening_base.go:14-36`, `happening_dbo.go:18-50`) | Class | Rule |
|---|---|---|
| `type` | shared | Only `single` and `recurring` hubs exist. |
| `kind` | shared | `kind=event` hubs are refused (Decision: event-hubs). `availability`, `task` and `booking` hubs are refused, because they change conflict or ownership semantics. |
| `status` | shared, constrained | `active`, `canceled`. A copy's final status after its link ends is in Link ending. |
| `canceled` (`Cancellation`, `happening_slot.go:11-15`) | shared in part | `at` and `reason` are copied. `by.uid` is copied, because validation requires it (`happening_slot.go:21-23`); `by.title` is not. |
| `title`, `summary`, `description`, `levels` | shared | Copied as is. |
| `slots` keys | shared | A slot removed on the hub is removed from the copy with its private sub-fields. A new slot starts with empty private sub-fields. |
| `slots[*]` timing (`HappeningSlotTiming`, `slot_time.go:114-151`): `start`, `end`, `durationInMinutes`, `timeZone`, `utcOffset`, `endUTCOffset`, `repeats`, `weekdays`, `weeks` | shared | `repeats` must be `once` or `weekly` (Decision: repeat-periods). A linked slot must carry an explicit IANA `timeZone`. |
| `slots[*].locations` | shared | The meeting place is common to everyone. |
| `slots[*].related` (`WithRelated`, `slot.go:15`) | copy-local | Contact links are Space-local IDs. |
| `slots[*].pricing` (`WithSlotPricing`, `slot.go:16`, `slot_payment_terms.go:91-93`) | copy-local | Money is never mirrored; see paymentus. |
| `adjustments` (`HappeningAdjustment`, `adjustments.go:11-13`) | shared in part | Per slot: `adjustment` is projected with the same slot rules (timing and locations only); `canceled` follows the `canceled` rule; `requestIDs` is copy-local. |
| `dates`, `dateMin`, `dateMax` (`with.DatesFields`) | derived | Recomputed on each copy from its projected slots, never copied. |
| `ext[<id>]` | copy-local by default | Shared only for extension IDs the link names as shared, and then only through that extension's own projection function. |
| `responsibility`, `sourceLinkedDateTask` | refused | A hub that has either is refused, and copies never carry them. |
| `prices`, `priceRevision` (`WithHappeningPrices`) | copy-local | Money is never mirrored. |
| `version` | copy-local | Event-only revision (`happening_dbo.go:21-23`); unused because event hubs are refused. |
| `createdAt`, `createdBy` | copy-local | Set when the copy is created (see Who may write a copy for attribution). |
| `tags` (`with.TagsField`) | copy-local | Personal tags. |
| `userIDs`, `related`, `relatedIDs`, `participantIDs`, `participantsRequestIDs`, `sharedTo`, `confirmationMode`, `createRequestFingerprint` | copy-local | Space-local or request-local. |

- Merge rule: an apply writes only the allowlisted leaf paths with
  field-path updates, so copy-local values, including the nested
  `slots[*].related` and `slots[*].pricing`, survive. It never sets a whole
  composite field.
- Link fields (`linkRevision`, `linkModule`, `linkReceipts`, `linkExceptions`,
  `linkedFrom`) are never accepted from a request DTO. Only the entry points of
  this feature write them.

### Existing write routes

Every existing Calendarius mutation refuses linked records, in the same place
as the source-linked date-task guard (`backend/dal4calendarius/worker.go:51-58`)
(ruling 1, A-B1, F-B1).

| Route (`backend/api4calendarius/routes.go`) | On a hub with live links | On a copy with a live link |
|---|---|---|
| `update_happening_texts` (`:12`), `add_slot` (`:20`), `update_slot` (`:21`), `delete_slot` (`:14`), `adjust_slot` (`:24`), `cancel_adjustment` (`:25`), `cancel_happening` (`:15`), `revoke_happening_cancellation` (`:16`) | Refused with `linked_happening`. The declaring module calls `ChangeLinkedHappening`. | Refused with `edit_through_hub`. |
| `delete_happening` (`:13`) | Refused with `hub_has_copies` (Decision: hub-deletion). | Refused with `linked_copy` (Decision: copy-owner-delete). |
| `add_participants` (`:17`), `remove_participants` (`:18`) | Refused with `linked_happening`. | Allowed: `related` is copy-local. |
| `set_prices` (`:27`), `delete_prices` (`:28`), `financial_agreements_save` (`:30`) | Refused with `linked_happening`. | Refused in v1. Money on linked records is out of scope. |

- In-process facades are guarded the same way:
  `EventHappeningsFacade.UpdateEventHappening`
  (`backend/facade4calendarius/event_happenings.go:207-226`), which uses its
  own module worker, and `RecurringScheduleFacade` occurrence and participant
  mutations (`backend/facade4calendarius/recurring_schedule.go:178-241,244-325`),
  which reach `RunHappeningSpaceWorker` through `recurringHappeningWorker`
  (`recurring_schedule.go:160`).
- `ChangeLinkedHappening` finds the authorizer through the hub's `linkModule`,
  so generic code and queued tasks never guess the owner.

### Stage 1: the transaction

`ChangeLinkedHappening(actor, ref, change, requestID, expectedRevision)` is
called with the hub or any copy as `ref`. `change` is either a series change
(shared fields) or an occurrence change (cancel or reschedule one occurrence;
see Occurrence exceptions). In one transaction, with all reads before the first
write (Firestore rejects reads after writes):

1. Read the hub and the copy index. If `linkReceipts` holds `requestID` with the
   same fingerprint, return the recorded revision and write nothing. If it holds
   `requestID` with another fingerprint, refuse with `request_id_reused`.
2. If `hub.linkRevision != expectedRevision`, refuse with `stale_revision`, so
   a retried older edit never overwrites a newer one (ruling 7, A-M2).
3. Read the actor's copy (if any), and for every gating link the copy, its
   Space's Calendarius module document and the records the conflict check
   needs (see Conflict check).
4. If the hub plus all copies is at most `InlineHappeningWriteLimit` (10)
   happenings, read all the copies and, for recurring copies, their Spaces'
   module documents. For an occurrence change, read the hub's and each copy
   Space's day record for that date.
5. Ask the declaring module's authorizer whether the actor may make this change.
6. If a gating copy or its Space is missing, refuse with
   `gating_endpoint_missing` (fail closed; see Missing endpoints).
7. Run the conflict check for every gating copy. A refusal aborts the
   transaction and returns the reason.
8. Write the hub with `linkRevision + 1` and the new receipt. Write each gating
   Space's Calendarius module document (the serialization point; see Conflict
   check).
9. Write each copy that was read, through `applyLinkedCopy`.
10. If any active link was not written, enqueue one fan-out task (see Stage 2).

### Inline limit and transaction budget

Founder, 2026-11-09: "But maybe allow sync update for small groups. Like up to
10?", then "10 is a good resonable number. You can hardcode it for now. Can be
made configurable later if needed.", and "So it's up to 9 members - 10
happenings to update (group happening included)".

- `InlineHappeningWriteLimit = 10` is a hard-coded Calendarius constant. It
  counts happenings written in the stage-1 transaction, the hub included. It is
  not a per-caller setting. It can become configurable later if a product needs
  a different value.
- A hub with up to 9 copies writes all of them in stage 1.
- A hub with 10 or more copies writes the hub, the actor's copy and the gating
  copies in stage 1. It queues the rest. An actor who has no copy (for example
  an operator acting for the declaring module) writes the hub and the gating
  copies only.
- `LinkCopy` refuses a new gating link when the hub already has
  `InlineHappeningWriteLimit - 2` (8) gating links, so the hub, the actor's
  copy and the gating copies never exceed 10 happenings.
- Worst-case stage-1 budget, counting every record, with an occurrence change
  on a hub with 9 copies:

| Record | Reads | Writes |
|---|---|---|
| Hub happening (with receipt) | 1 | 1 |
| Copy index | 1 | 0 |
| Copies | 9 | 9 |
| Calendarius module documents (hub Space and copy Spaces; brief entry for recurring happenings, and the gating serialization write) | 10 | 10 |
| Day records for the changed date (hub and copy Spaces) | 10 | 10 |
| Conflict check per gating copy: one bounded query of the Space's single and booked happenings in the horizon (at most 200 rows), one range query of its day records in the horizon | up to 200 + 84 per gating Space | 0 |
| Fan-out task | 0 | 1 enqueue (not a document) |

- That is at most 30 document writes. Reads are bounded by the query limits.
  A query that would exceed its limit refuses the change with
  `conflict_check_too_large` (fail closed). The transaction must also fit
  Firestore's request-size and deadline limits; the caps above are chosen so
  that it does.
- Consequences: a hub with 2 copies (for example a 1:1 meeting) and most small
  groups are consistent when the transaction commits. A larger transaction
  holds more document locks, so the limit stays small. If one inline copy
  cannot be written, the whole change fails.

### One apply function

`applyLinkedCopy(tx, hubState, copyRef)` is the only code that writes shared
fields to a copy. Stage 1 and the queue handler both call it, with the same
revision check. There is no second sync implementation.

- If the copy is gone, or its `linkedFrom.endedAt` is set, the function writes
  nothing and returns.
- If `copy.appliedRevision >= hubState.linkRevision`, it writes nothing and
  returns.
- Otherwise it writes `projectLinkedFields(hub)` by the merge rule, writes the
  copy Space's day record for every entry of `linkExceptions` newer than the
  copy's applied revision, sets `appliedRevision = hubState.linkRevision`, and,
  for a recurring copy, rebuilds its brief entry through
  `NewCalendarHappeningBriefFromDbo`
  (`backend/dbo4calendarius/calendarius_space_dbo.go:55-64`). Only recurring
  happenings have a brief entry (`calendarius_space_dbo.go:69-83`) (F-m1).
- For a link in state `ending`, it applies the latest state and then sets
  `linkedFrom.endedAt` and the final status in the same transaction (see Link
  ending).

### Who may write a copy

A copy usually sits in a Space the actor does not belong to: a participant's
change writes the organizer's copy, and a queued task has no actor at all.
Core's Space worker admits only members (`sneat-core-modules
spaceus/dal4spaceus/space_worker.go:126-137`). This is ruling 6 (F-M3).

- Consent is given once, at link time. `LinkCopy` calls `AuthorizeLink`, which
  must prove authority over the **target** Space: the actor is a member of it,
  or the declaring module presents a one-use consent from such a member.
  Authority over the hub alone is never enough.
- After that, every copy write goes through one Calendarius entry point,
  `dal4calendarius.RunLinkedCopyWorker(ctx, hubRef, linkID, worker)`. It is the
  only Calendarius code that calls `facade.SpaceAccessAuthorizedByCaller`
  (`sneat-go-core facade/context_with_user.go:74-108`), and it calls it only
  after the two-ended link check:
  - the copy index of `hubRef` lists `linkID` in state `active` or `ending`
    with this target Space; and
  - the copy's `linkedFrom` names the same hub and the same `linkID`.
- Why it is safe: the helper is documented for exactly this case, an
  operation authorized by its own proof (`context_with_user.go:84-105`).
  Core already uses it for the same shape: a self-join authorized by the
  extension's policy (`contactus backend/facade4contactus/ensure_space_member.go:38-46`).
  The proof here is the link. Only `LinkCopy` creates it, after
  `AuthorizeLink`, and it lives in a server-only document that no client or
  generic route can write. The worker writes only projected shared fields, the
  copy's day records and its brief entry.
- An empty principal outside this entry point remains an error. The link
  worker never relies on the empty-user branch of the Space check
  (`space_worker.go:133`) anywhere else.
- Attribution: the original actor's user ID travels with the change, and the
  hub receipt and the `canceled.by` rule record it. The DAL's empty user ID
  is not used for audit, as the helper requires (`context_with_user.go:97-101`).

### Stage 2: the queue

The queue is the one Sneat already uses: `strongo/delaying` delayers registered
through `extension.RegisterDelays` (Calendarius already does this in
`backend/calendariusext/module.go:26`). In production these are backed by
Google Cloud Tasks through `sneat-go-host` `taskshost`. Sneat-go pins
`sneat-go-host v0.20.0` and `strongo/delaying v0.2.10` (`sneat-go
go.mod:115,135`). At `v0.20.0`, `taskshost` `enqueue` sends an
OIDC-authenticated POST to `/_tasks/{key}` and sets no task name
(`taskshost/service.go:85-119`), and the receiver answers 500 for any handler
error (`taskshost/receiver.go:69-73`). A new queue `linked-happenings` is added
next to `QueueHappeningBrief`.

- Stage 1 enqueues exactly one **fan-out task** `(hubSpaceID, hubHappeningID,
  minRevision)`, whatever the number of copies, so the transaction makes one
  queue call. The fan-out handler reads the copy index and enqueues one
  **apply task** `(hubSpaceID, hubHappeningID, linkID, minRevision)` for each
  active or ending link that stage 1 did not write. Tasks never carry field
  values. The apply handler reads the hub's current state, so tasks that arrive
  out of order converge on the latest revision.
- The fan-out task is enqueued inside the stage-1 transaction, before commit.
  This follows the precedent of `facade4auth.SetRegistrationRecordedHook`,
  which schedules a delayed task from inside the transaction
  (`sneat-core-modules auth/facade4auth/app_registration.go:117-120`). If the
  enqueue fails, the transaction fails, so a committed change is never left
  without its task. When Firestore retries the transaction body, the task may be
  enqueued more than once. That is harmless, because applying is idempotent.
- The apply handler reads the hub and its `linkExceptions` day records
  **outside** the copy transaction, then runs `applyLinkedCopy` in one
  transaction on the copy's Space only. A stale hub read is safe because the
  `appliedRevision` check refuses to move a copy backwards, and a later task
  carries the later state. This keeps up to 500 applies off the hub's locks
  (F-M7).
- Local development uses the goroutine delayer, which sleeps briefly and runs
  the task once with no retry (`strongo/delaying goroutine_delayer.go`). It
  must retry a retryable error before AC: early-task-retries can hold locally
  (P-LH4).
- Propagation is event-driven. Nothing polls.

#### Queue policy

Ruling 12 (A-M7, F-M6). The `linked-happenings` queue is provisioned next to
the existing queues (`sneat-go docs/CLOUD-RUN-PROVISIONING.md:37-58`), which
all use `--max-attempts=100`. This queue uses its own policy:

| Setting | Value |
|---|---|
| Max attempts | 20 |
| Backoff | min 1 s, max 300 s, max doublings 8 |
| Max retry duration | 24 h |
| Task retention | Cloud Tasks deletes a task when it succeeds or exhausts its attempts. There is no other retention, because tasks carry no state that is not on the hub. |

- **Not yet committed.** If `hub.linkRevision < minRevision`, the handler
  returns a retryable error. From attempt 5 on (about 15 s after enqueue, with the backoff above), it
  returns success and writes nothing: the stage-1 transaction either aborted
  or committed a later revision whose own task will apply it. This is a clean
  drop, not an error. It needs the attempt count, which `taskshost` does not
  pass to handlers today (P-LH2).
- **Exhausted.** A task that fails on its last attempt for another reason
  writes `staleSince` on its index entry, in a hub-side transaction, and logs
  an error with the hub and link ID.
- **Repair.** Calendarius owns repair; the declaring module's on-call owner
  owns the alert. Repair is event-triggered:
  - every later change to the hub enqueues every link that stage 1 did not
    write, stale ones included;
  - `ResyncLinkedHappening(hubRef)` enqueues every link with `staleSince`. The
    declaring module calls it from an event it already handles, for example a
    member opening the group or staff acting on it, and only an actor whom
    `AuthorizeChange` admits may call it.
  - No job scans for stale copies.

### Link creation

`LinkCopy(actor, hubRef, targetSpaceID, gating, consent, requestID)` runs in
one transaction (ruling 7, A-M2):

1. Read the hub and the copy index. Derive the link ID from the next
   generation for the target. If the copy with that ID already exists and
   names this hub and link ID, return it and write nothing: the call is a
   replay.
2. Refuse if the target already has an `active` or `ending` link to this hub.
3. Call `AuthorizeLink`. It reads the presented consent in the same transaction
   and returns the write that consumes it. For a gating link, run the conflict
   check against the target Space and refuse on conflict.
4. Write the copy from `projectLinkedFields(hub)` with `appliedRevision =
   linkRevision` and `joinedAt = now`, add the index entry, bump `generations`,
   and apply the consent's consume write. Consent is therefore consumed if and
   only if the link commits.

Adding a link does not change the revision.

### Link ending and the temporal model

Ruling 9 (A-M4) and ruling 5 (A-B6, F-M5).

- A link's effective window is `[joinedAt, endedAt)`. Calendarius readers, in
  the backend and in the Calendarius frontend, expand a copy only inside its
  window:
  - occurrences before `joinedAt` are never shown;
  - occurrences in the window keep their per-occurrence state (held,
    cancelled, rescheduled) after the link ends;
  - nothing after `endedAt` is shown;
  - the copy's own `status` describes it from `endedAt` on.
- `UnlinkCopy(actor, hubRef, linkID, endMode, requestID)` calls
  `AuthorizeUnlink` and sets the index entry to `ending` with `endAt = now` and
  `endMode`. With 10 or fewer happenings in total, it applies and ends the copy
  in the same transaction. Otherwise it enqueues a fan-out for the ending link.
- Applying an ending link writes the latest shared state and then, in the same
  copy transaction, `linkedFrom.endedAt = endAt` and the final status:

| `endMode` | Used for | Copy's final status |
|---|---|---|
| `leave` | A participant leaves | Unchanged (normally `active`); the window hides the future (Decision: ended-copy-fate) |
| `terminal` | The hub is cancelled for good (for example a group is archived) | `canceled`, with `canceled` populated. This passes validation, which accepts `canceled` only for canceled or deleted happenings (`backend/dbo4calendarius/happening_base.go:99-104`). |

- After the copy has ended, a hub-side task removes the index entry and calls
  the observer's `OnLinkEnded(hubRef, linkID, endMode)`.
- **Terminal end is atomic per copy and resumable.**
  `EndAllLinks(actor, hubRef, requestID)` is one series change that cancels the
  hub and sets every link to `ending` with `endMode = terminal`, all in stage 1.
  A copy is never ended without also receiving the cancellation, because both
  happen in one transaction on that copy. Calling `EndAllLinks` again with the
  same request ID re-enqueues every link still in `ending`, so a crash in the
  middle is finished by the retry. The hub is finished when its index has no
  entries.
- **Rejoin.** A later link for the same target gets the next generation, so a
  new link ID and a new copy. The ended copy keeps its history, and the two
  windows do not overlap, because a target can have only one live link. Cleanup
  of an old link never touches a newer one, because each is addressed by its
  link ID.
- **Series edits and history.** A timing change to a recurring hub takes an
  effective date that is today or later. It ends the current slot on that date
  and adds a new slot that starts there, so occurrences before it expand as
  they did (Decision: series-edit-history).

### Hub deletion

- `delete_happening` on a hub with any `active` or `ending` link is refused
  (Decision: hub-deletion). The declaring module ends the links with
  `EndAllLinks`. A hub with no live links may be deleted; its ended copies keep
  `linkedFrom`, and nothing applies to them any more.
- A copy with a live link cannot be deleted by its Space's owner (Decision:
  copy-owner-delete).

### Occurrence exceptions

A recurring happening's cancelled or rescheduled occurrence is stored in that
Space's day record, `/spaces/{spaceID}/ext/calendarius/days/{date}`
(`backend/dbo4calendarius/calendar_day.go:24-27,63-66`), keyed by happening ID
and slot ID (`backend/facade4calendarius/recurring_schedule.go:203-238`). The
happening's own `adjustments` field is not where occurrence exceptions live
(A-B3). This is ruling 3.

- An occurrence change on a hub writes the hub Space's day record, as today,
  and adds `linkExceptions[date][slotID] = newRevision` on the hub.
- Applying a copy writes, for every exception newer than the copy's applied
  revision, the copy Space's day record for that date, keyed by the **copy's**
  happening ID (the link ID). The value comes from the projection
  (`adjustment` timing and locations, `canceled.at`, `canceled.reason`,
  `canceled.by.uid`). It also adds the copy's ID to that day's `happeningIDs`.
- Because exceptions are tracked by revision, tasks that arrive out of order
  still deliver every exception: the newest task applies all exceptions newer
  than the copy.
- `linkExceptions` keeps only dates from today on. At most 50 future exception
  dates per hub; a further one is refused with `too_many_exceptions`.

### Conflict check in stage 1

A gating copy's Space refuses a change when a new or moved occurrence of the
hub overlaps a **busy interval** of that Space, or, if the Space has
availability, falls outside its **allowed intervals** (A-B4, F-M8).

- **Busy intervals** come from every happening in the Space with `status =
  active`, except:
  - `kind=availability` happenings, which are never busy;
  - this hub's own copy, and any other copy of the same hub;
  - occurrences cancelled in that Space's day records.
- Rescheduled occurrences count at their new time, from that Space's day
  records.
- **Allowed intervals** come only from the Space's active
  `kind=availability` happenings, with their day-record exceptions applied. A
  Space with no availability happening has no allowed-interval constraint.
- **Sources.** Recurring happenings, events included, come from the Space's
  brief map `recurringHappenings`
  (`backend/dbo4calendarius/calendarius_space_dbo.go:69-71`). Recurring events
  are written there too
  (`backend/facade4calendarius/event_happenings.go:459-470`). Single
  happenings are read by one bounded query of the Space's active happenings in
  the horizon. Day records are read by one range query of the Space's `days`
  collection over the horizon.
- **Expansion.** Busy items are expanded for every repeat period Calendarius
  stores (`once`, `daily`, `weekly`, `monthly`, `yearly`,
  `backend/dbo4calendarius/slot_time.go:14-30,167-182`). The existing helpers
  are weekly-only (`WeeklyOccurrenceStart` and `originalOccurrences`,
  `backend/dbo4calendarius/recurring_expand.go:58-104`), so this feature adds
  expansion for the other periods. Event happenings are expanded through their
  event projection (`HappeningDbo.eventHappeningSpecAndRecurrence`,
  `backend/dbo4calendarius/event_happening.go:70`). A busy item that cannot be
  expanded refuses the change with `conflict_check_unsupported` (fail closed).
  Linked hubs themselves are limited to `once` and `weekly` (Decision:
  repeat-periods).
- **Timezone and DST.** Each slot is expanded in its own IANA zone
  (`SlotLocation`, `recurring_expand.go:24-37`), falling back to the gating
  Space's zone only for legacy busy items that have none. Local wall-clock
  times are resolved by `calendariusmodels.ResolveLocalTime`: a time in a DST
  gap moves forward by the gap, and a fold takes the earlier instant
  (`sneat-ext-contracts calendarius/calendariusmodels/recurring_schedule.go:254-273`).
  Intervals are compared as instants.
- **Horizon.** The horizon starts at the later of now and the change's first
  new occurrence, and runs for the conflict horizon (Decision: conflict
  horizon). Occurrences beyond it are not checked. That is a stated
  consequence: a booking made later beyond the horizon is not refused by an
  earlier link change.
- **Serialization point.** Stage 1 always writes each gating Space's
  Calendarius module document `/spaces/{gating}/ext/calendarius`. Two hubs
  moving into the same slot of one gating Space therefore contend on that
  document. Firestore serializes them, and the retried transaction sees the
  first one's copy in its query. This holds even when both are single
  happenings, which have no brief entry.
- The same check runs when a gating link is created. It reads only the gating
  Space's own records, so the double-booking question is answered inside each
  person's own Space and never needs a cross-Space index.

### Missing endpoints and the observer

Ruling 10 (A-M5, F-M11).

- The declaring module supplies a `LinkedHappeningObserver` with
  `OnLinkEnded(hubRef, linkID, endMode)` and
  `OnLinkEndpointMissing(hubRef, linkID, gating)`. Calendarius calls them from
  queued tasks, so a slow observer never blocks a transaction.
- A gating copy, or its Space, that is missing in stage 1 refuses the change
  with `gating_endpoint_missing`. After the abort, Calendarius enqueues one
  `OnLinkEndpointMissing` task. The declaring module decides what happens next,
  for example suspending changes and replacing the gating participant.
- A non-gating copy that is missing is skipped by the apply. Its link is set
  to `ending` with `endMode = leave`, which ends with `OnLinkEnded`.
- Cleanup is idempotent and addressed by link ID, so it never removes a later
  link of the same target.

### Failure and retry

| Failure | Result |
|---|---|
| The authorizer or a conflict check refuses | Stage 1 aborts. Nothing is written or enqueued. The caller gets the reason. |
| A gating endpoint is missing | Stage 1 aborts with `gating_endpoint_missing`; the observer is notified. |
| An inline copy cannot be written | Stage 1 aborts. The whole change fails. |
| Enqueue fails inside stage 1 | Stage 1 aborts. |
| The transaction body is retried | The fan-out task may be enqueued once per attempt. Nothing deduplicates it (`taskshost/service.go:94-109` sets no task name). Duplicates are harmless because applying is idempotent. |
| The caller retries a committed change | The receipt returns the original revision; nothing is written. |
| The caller retries an older change after a newer one | Refused with `stale_revision`. |
| A task runs before its transaction commits, or for an aborted one | Retried, then dropped cleanly from attempt 5 (Queue policy). |
| A queued apply fails with a transient error | Retried with backoff. Retries are safe because the apply is idempotent. |
| A non-gating copy, or its Space, no longer exists | The apply writes nothing, and the link is ended with `OnLinkEnded`. |
| Retries are exhausted | `staleSince` is recorded and an error is logged; repair is event-triggered (Queue policy). |

### Changes outside Calendarius

| # | Repository | Change |
|---|---|---|
| P-LH1 | sneat-co/sneat-firebase | Add `calendarius` / `happeningLinks` to the server-only collections in `firebase/firestore.rules:167-203`. |
| P-LH2 | sneat-co/sneat-go-host | `taskshost` passes the Cloud Tasks attempt count to the handler's context. Today the receiver passes only the decoded arguments (`taskshost/receiver.go:62-73`). |
| P-LH3 | sneat-co/sneat-go | Provision the `linked-happenings` queue with the Queue policy, next to the queues in `docs/CLOUD-RUN-PROVISIONING.md:37-58`, before the feature is enabled in each project. |
| P-LH4 | strongo/delaying | The goroutine delayer retries a retryable error, so local runs behave like Cloud Tasks. |

Consuming products list these in their own platform-change lists.

## Requirements

### REQ: hub-is-source-of-truth
Shared fields of a linked happening are changed only on the hub. A copy never
writes shared fields to another copy, and a copy's shared fields are read-only
except through `applyLinkedCopy`.

### REQ: hub-revision
Every change to a hub's shared fields, and every occurrence exception, increments
`linkRevision` by exactly 1 in the same transaction.

### REQ: projection-allowlist
Only the fields the projection table marks shared travel from hub to copy, by
field-path writes that preserve every copy-local value, nested ones included.

### REQ: private-fields-stay
Copy-local fields are never read from one Space and written to another by this
feature.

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

### REQ: linked-records-guarded
Every existing Calendarius write route and in-process facade listed in Existing
write routes refuses a hub with live links, and refuses a shared-field or
delete change on a copy with a live link. Link fields are never accepted from a
request DTO.

### REQ: hub-binds-declaring-module
A hub stores the declaring module's ID in `linkModule`, and every authorizer
and observer call is routed by it.

### REQ: command-idempotency
`ChangeLinkedHappening`, `LinkCopy`, `UnlinkCopy` and `EndAllLinks` take a
request ID. A repeat with the same payload returns the original result. A
repeat with another payload is refused. `ChangeLinkedHappening` also takes an
expected revision and refuses when it does not match.

### REQ: stable-copy-identity
A copy's happening ID is its link ID. A target has at most one live link per
hub. `LinkCopy` consumes the presented consent in the same transaction that
creates the link.

### REQ: copy-index-server-only
The list of a hub's copies, with their Space IDs, is kept only in the
server-only copy index. No member-readable record lists another member's Space
ID.

### REQ: queued-and-event-driven
Queued work uses the existing `strongo/delaying` delayers backed by Cloud Tasks,
on a `linked-happenings` queue with the stated Queue policy. Stage 1 enqueues
one fan-out task inside its transaction. No job polls for stale copies.

### REQ: idempotent-out-of-order
Delivering the same task twice, or delivering tasks for revisions N and N+1 in
either order, leaves the copy at the hub's latest revision, with every
occurrence exception applied and at most one write per newer revision.

### REQ: occurrence-exceptions-propagate
An occurrence exception on the hub reaches every copy's own day record, keyed
by the copy's happening ID.

### REQ: conflict-check-in-stage-1
For each gating copy, stage 1 runs the conflict check described above against
that copy's own Space: availability supplies allowed intervals and is never
busy, and the gating Space's module document is written as the serialization
point. A conflict aborts the change.

### REQ: fail-closed-gating
A missing gating endpoint, an unexpandable busy item or an over-limit check
query refuses the change.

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
link, and creates the copy and the link in one transaction. Ending a link
applies the latest state, sets `endedAt` and the final status in one copy
transaction, then notifies the declaring module. Linking and unlinking never
change `linkRevision`.

### REQ: link-temporal-window
Readers show a copy's occurrences only inside its link's `[joinedAt, endedAt)`,
and keep per-occurrence state inside that window after the link ends.

### REQ: link-is-the-write-authority
After a link exists, copies are written only through `RunLinkedCopyWorker`, after
the two-ended link check. It never writes private fields.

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

### AC: availability-allows
Given a gating Space whose only happening is an availability window on
Tuesdays 18:00-21:00,
When the meeting is moved to Tuesday 19:00,
Then the change succeeds, and moving it to Tuesday 21:30 is refused as outside
availability.

### AC: cancelled-occurrence-not-busy
Given a gating Space with a weekly Tuesday 19:00 call whose occurrence on
2026-12-01 is cancelled in that Space's day record,
When the meeting is moved to 2026-12-01 19:00 as a one-off occurrence change,
Then the change succeeds.

### AC: two-hubs-same-slot
Given two hubs that share one gating Space,
When both are moved to the same free slot at the same time,
Then exactly one change commits and the other is refused with a conflict.

### AC: out-of-order-tasks
Given a copy at revision 4 and tasks for revisions 5 and 6 delivered as 6 then 5,
When both run,
Then the copy is at revision 6 after the first task, and the second task writes
nothing.

### AC: out-of-order-exceptions
Given a copy at revision 4, where revision 5 cancelled the occurrence on
2026-12-01 and revision 6 cancelled the occurrence on 2026-12-08,
When the task for revision 6 runs first,
Then the copy Space's day records for both dates show the cancellation under
the copy's happening ID, and the task for revision 5 writes nothing.

### AC: early-task-retries
Given a task enqueued for revision 7 whose transaction has not committed,
When the handler runs and reads `linkRevision = 6`,
Then it returns a retryable error, and a later retry after commit applies
revision 7.

### AC: aborted-task-dropped
Given a task for revision 7 whose transaction aborted,
When it reaches attempt 5 and the hub is still at revision 6,
Then the handler returns success, writes nothing and logs no error.

### AC: retried-change-replays
Given a committed change with request ID `r1` that produced revision 8,
When the caller repeats `r1` with the same payload,
Then revision 8 is returned and nothing is written; and a different change sent
with expected revision 7 is refused with `stale_revision`.

### AC: private-tags-survive
Given a copy with the personal tag `prep` and a hub change to the title,
When the copy is applied,
Then the copy has the new title and still has the tag `prep`, and the hub and
other copies have no `prep` tag.

### AC: nested-private-survive
Given a copy whose slot `weekly` has its own `related` contacts and `pricing`,
When the hub moves that slot by one hour,
Then the copy's slot has the new time and the same `related` and `pricing`.

### AC: copy-edit-goes-through-hub
Given an authorizer that lets participants edit the title, and a participant
who edits the title on their own copy,
When the change is saved,
Then the hub and the participant's copy carry the new title in one transaction,
and every other copy receives it inline or by queue.

### AC: generic-route-refused
Given a member of the hub Space,
When they call `delete_happening`, `cancel_happening` or `update_slot` on the
hub, or the copy owner calls `update_slot` or `delete_happening` on their copy,
Then each call is refused and nothing is written.

### AC: unlink-keeps-history
Given a linked copy with two past occurrences,
When the declaring module ends its link with `endMode = leave`,
Then the copy index no longer lists the link, the copy has `linkedFrom.endedAt`,
both past occurrences are still shown, no later occurrence is shown, and later
hub changes do not touch it.

### AC: terminal-end-cancels-every-copy
Given a hub with 30 copies,
When the declaring module calls `EndAllLinks`, and the process crashes after 12
copies have ended,
Then a retry with the same request ID finishes the other 18, every copy ends
with `status = canceled` and `endedAt` set, and the index is empty.

### AC: hub-delete-refused
Given a hub with one active link,
When anyone deletes the hub,
Then the deletion is refused with `hub_has_copies`.

### AC: rejoin-new-copy
Given a target whose first link ended,
When the declaring module links the same target again,
Then a new copy with a new link ID is created, and the first copy is unchanged.

### AC: gating-link-refuses-on-conflict
Given a hub meeting on Tuesdays 19:00 and a target Space with a happening on
Tuesday 19:00-19:30,
When the declaring module links a gating copy into that Space,
Then the link is refused, no copy is created, and the hub is unchanged.

### AC: missing-gating-fails-closed
Given a hub whose gating copy's Space no longer exists,
When anyone changes the hub,
Then the change is refused with `gating_endpoint_missing`, and the declaring
module's observer receives `OnLinkEndpointMissing`.

### AC: link-needs-target-consent
Given an actor who is a member of the hub's Space but not of the target Space,
and no consent from a member of the target Space,
When the actor calls `LinkCopy` into the target Space,
Then the call is refused and nothing is written.

### AC: consent-consumed-once
Given a one-use consent,
When `LinkCopy` is called twice with it and the same request ID,
Then one link exists, the second call returns it, and the consent is consumed.

### AC: gating-cap-enforced
Given a hub that already has 8 gating copies,
When a ninth gating link is requested,
Then it is refused, and a non-gating link to the same Space is still allowed.

## Open Questions

Each item is a decision with options, consequences and a recommended default.
Each requires product-owner approval unless marked as decided.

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

### Decision: copy-index-visibility
- Options: (a) the copy index is a separate server-only document per hub;
  (b) the hub lists copies under hashed Space IDs.
- Consequences: (a) needs one Firestore-rules change (P-LH1) and one more read
  in stage 1 and in the fan-out. (b) needs no rules change, but the fan-out
  cannot recover a Space ID from a hash, so it would still need a server-side
  map.
- Recommended default: (a).
- Requires product-owner approval.

### Decision: link-worker-write-access
- Options: (a) one Calendarius entry point, `RunLinkedCopyWorker`, uses
  `facade.SpaceAccessAuthorizedByCaller` after the two-ended link check;
  (b) a new Core worker entry point that authorizes by a link record.
- Consequences: (a) reuses a Core helper documented for this case and changes
  no Core code. Its safety rests on one audited call site. (b) moves the check
  into Core, but Core would have to understand Calendarius links.
- Recommended default: (a).
- Requires product-owner approval.

### Decision: event-hubs
- Options: (a) refuse `kind=event` hubs in v1; (b) allow them and define how
  `version` relates to `linkRevision`.
- Consequences: (a) keeps one revision per hub. A consumer that uses event
  happenings today must create its linked hubs as non-event happenings. (b)
  needs two concurrency counters and the event hierarchy rules
  (`happening_dbo.go:21-23`).
- Recommended default: (a).
- Requires product-owner approval.

### Decision: repeat-periods
- Options: (a) linked hubs support `once` and `weekly` only, and other periods
  are refused with `unsupported_repeat_period`; (b) support every period.
- Consequences: (a) matches the existing weekly helpers and the known consumer.
  Busy items still expand for every period, so the conflict check stays
  correct. (b) needs occurrence identity and exception rules for daily,
  monthly and yearly hubs.
- Recommended default: (a).
- Requires product-owner approval.

### Decision: series-edit-history
- Options: (a) a timing change to a recurring hub takes an effective date and
  splits the slot there; (b) a timing change rewrites the whole series.
- Consequences: (a) keeps past occurrences as they were and gives "this and
  following" for free, at the cost of more slots over time. (b) is simpler but
  moves past sessions in everyone's history.
- Recommended default: (a).
- Requires product-owner approval.

### Decision: ended-copy-fate
- Options: (a) on `leave`, keep the copy's status and hide the future through
  the link window; (b) set the copy to `archived`; (c) delete it.
- Consequences: (a) keeps past meetings in the person's calendar with their
  real state. (b) depends on every reader showing archived happenings'
  past occurrences. (c) loses them.
- Recommended default: (a). A terminal end always ends `canceled`.
- Requires product-owner approval.

### Decision: hub-deletion
- Options: (a) refuse deleting a hub that has live links; (b) treat "hub
  missing" as ending every link.
- Consequences: (a) keeps every copy's end explicit and resumable through
  `EndAllLinks`. (b) lets a plain delete orphan copies until a cleanup runs.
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
- Options: a hard cap on links per hub (for example 500), or no cap.
- Consequences: the copy index is limited to 1 MiB. A cap fails clearly
  instead of failing on document size.
- Recommended default: a cap of 500.
- Requires product-owner approval.

### Decision: conflict horizon
- Options: expand occurrences for 8, 12 or 26 weeks from the horizon anchor
  when checking conflicts.
- Consequences: a longer horizon catches more conflicts and reads more day
  records in stage 1. Conflicts beyond it are not prevented.
- Recommended default: 12 weeks.
- Requires product-owner approval.

### Decision: link fields versus Linkage `related`
- Options: (a) dedicated link fields and the copy index; (b) cross-Space
  `related` edges with `@{spaceID}` refs.
- Consequences: `related` edges authorize nothing by themselves
  (`sneat-core-modules linkage/const4linkage/reserved_space_link_roles.go:7-17`),
  and per-copy revision state does not fit them. (a) keeps the mechanism
  self-contained.
- Recommended default: (a).
- Requires product-owner approval.

---
*This document follows the https://specscore.md/feature-specification*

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
   carry the hub's new revision and apply only if shared or scope state needs
   catch-up, with lifecycle completion checked independently.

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
Round-4 IDs `A4-*` / `F4-*` refer to the independent reviews of commitius
`974e26e` / calendarius `3602315`; their source verification/dispositions are
[archived with those reviews](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r4-dispositions.md).
Round-5 IDs `A5-*` / `F5-*` refer to the independent reviews of commitius
`229cf1d` / calendarius `565b078`; verification and dispositions are in the
[round-5 record](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r5-dispositions.md).
Round-6 IDs `A6-*` / `F6-*` refer to the independent reviews of commitius
`039b6da` / calendarius `6f876d4`; source verification and dispositions are in
the [round-6 record](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r6-dispositions.md).

Round-7 IDs `A7-*` / `F7-*` refer to the independent reviews of commitius
`db88f27` / calendarius `7e74ba1`; source verification and dispositions are in
the [round-7 record](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r7-dispositions.md).

Round-8 IDs `A8-*` / `G8-*` refer to Astra and Gemini 4 Argon High's blind
reviews of commitius `023f04f` / calendarius `d454fe3`; verification and
dispositions are in the [round-8 record](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r8-dispositions.md).

Round-9 IDs `A9-B1`, `G9-B1`, `G9-m1`, `G9-m2` and `O9-B1` are verified in the
[round-9 record](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r9-dispositions.md).

All code citations below refer to `origin/main` in the read-only
`/home/ai/projects/sneat-co/` clones and the Host/delaying provider clones listed
in the round-9 record, not this branch. Unqualified backend paths
belong to calendarius; shortened filenames keep their preceding path. `A2-*`
identifies Astra's round-2 review. `A3-*` and `F3-*` identify the blind round-3
reviews and their [verified dispositions](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/reviews/r3-dispositions.md).
Proposed behavior describes required changes,
not existing capabilities. Money belongs to
[paymentus](https://github.com/sneat-co/paymentus/blob/main/spec/features/wallet-money-movements/README.md);
this feature only links to it.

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
- The ordinary happening worker uses Space membership
  (`backend/dal4calendarius/worker.go:27`; sneat-core-modules
  `spaceus/dal4spaceus/space_worker.go:126-137`) and already refuses
  source-linked date tasks (`backend/dal4calendarius/worker.go:51-58`). The
  HTTP routes are listed at `backend/api4calendarius/routes.go:11-40`, but they
  do not all use that worker: creation calls `CreateSpaceItem`
  (`backend/facade4calendarius/happening_create.go:101-107`), and financial
  confirmation/revocation use module workers
  (`backend/facade4calendarius/financial_agreement_confirmation.go:149-177`).
  Linked-happening guards must cover each entry point, not just one worker
  (A-B1, F-B1, A2-m1, A3-m1).

### Decided: round-2 founder answers

The following rows quote every answer in the binding
[founder record](https://github.com/sneat-co/commitius/blob/cm-group-spaces/spec/assets/committedme-group-spaces/founder-decisions-2026-11-09.md).
They supersede conflicting round-1 defaults and rulings, including private
check-ins, Core-side leave forwarding, substitution hubs and slot-split history.

| Status | Decision | Founder answer (verbatim) |
|---|---|---|
| Decided | invite-gating | **(a)**: group Spaces and `committedme` get a CommittedMe-owned invite gate. |
| Decided | member-read-scope | **(b)**: "Check-ins visible to group". Members of a group see every member's check-ins in the group Space. This reverses the recommended default. |
| Decided | core-side-leave | **(b)**: "Block it outside CM". Core refuses self-removal in a gated Space, and the user leaves in CommittedMe. This reverses the recommended default. |
| Decided | occurrence-substitution | "We have a one-off adjustments in Calendarius - use it". A substitute for a single occurrence is a Calendarius one-off adjustment of that occurrence, not a new hub and not an unlinked happening. |
| Decided | series-edit-history | "We have recurring and single Happenings. I think when we have a call/meeting on recurring session we can create a single happening that will record attendence and anything that is needed to save for history. If we change recurring happening the single happenings remains and history is stored. Singles should lunk to recurring so we don't show both on same splot. When we change recurring the start date changes to current or to future defined by user." |
| Decided | held-session-records | "The historical \"single\" happenings created by result of a call to be stored in group space only for now." Held singles live only in the group Space; they are not copied into personal Spaces. |
| Decided | ended-copy-fate | **(a)**: keep past sessions, drop future ones. |
| Decided | repeat-periods | **(b)**: "All repeat types". Linked hubs support every repeat period at launch. This reverses the recommended default. |
| Decided | group-listing, copy-index-visibility, link-worker-write-access, event-hubs, hub-deletion, copy-owner-delete, maximum copies per hub (500) | Approved: "Approve all (Recommended)". |

## Behavior

### Terms

| Term | Meaning |
|---|---|
| Hub | The happening that holds the shared fields and the revision. It lives in the hub Space. |
| Copy | A happening in another Space that mirrors the hub's shared fields through the projection below. Its calendar, brief and reminders use the temporal and history contract below; those readers must change. |
| Link | One hub-to-copy relationship, identified by a link ID. It records the target Space, whether the copy is **gating**, its state and its effective times. |
| Link ID | A deterministic ID: a base32 SHA-256 of hub Space ID, hub happening ID, target Space ID and link generation, truncated to 26 characters. It is alphanumeric, so it is a safe Firestore map key (F-m6). The copy's happening ID is the link ID. |
| Link generation | 1 for the first link of a target Space to a hub, plus 1 for each later link of the same target (rejoin). |
| Space incarnation | The native Space document's valid `LifecycleEpoch`, distinct from link generation. Bind both hub and target epochs; neither IDs nor matching surviving link records prove the same incarnation (A8-B1). |
| Copy index | The hub's server-only record of its links (see Storage). |
| Gating copy | A copy whose Space can refuse a change, for example because its owner is busy at the new time. It is always written in stage 1. |
| Revision | `linkRevision` on the hub: a monotonic int64, incremented on every change to a shared field or an occurrence exception. |
| Projection currency | Both `linkedFrom.appliedRevision` and `linkedFrom.appliedScopeRevision` must match the authoritative shared and scope revisions. Shared revision alone never proves a widened scope is seeded (A8-M1). |
| Declaring module | The module that creates links and supplies the authorizer and observer. The hub stores its ID. |
| Effective window | A link's `[joinedAt, endedAt)`. The copy shows occurrences only inside it. |

### Storage

| Record | Path | Fields this feature adds |
|---|---|---|
| Hub | the existing happening record in the hub Space | `linkRevision`; `linkModule` (ownership, independent of link count); bounded exception manifest/checkpoint pointer; suspension/replacement gate state. Durable command receipts are separate server-only records, not a 20-entry map. |
| Copy-index header | `/spaces/{hubSpaceID}/ext/calendarius/happeningLinks/{hubHappeningID}`, built with `dbo4spaceus.NewSpaceModuleItemKey` (`sneat-core-modules spaceus/dbo4spaceus/space_module_item.go:12`), the factory the day records use (`backend/dbo4calendarius/calendar_day.go:64-66`) | Small fixed-shape admission version, native hub epoch and bulk-ending/completion barrier, no per-target map. |
| Per-link index record | `/spaces/{hubSpaceID}/ext/calendarius/happeningLinks/{hubHappeningID}/links/{linkID}` | One live generation: `{spaceID, happeningID, hubSpaceEpoch, targetSpaceEpoch, gating, occurrenceScope?, gatingScope?, excludedOccurrences?, scopeRevision, joinedAt, lifecycleVersion, commandID}`. Effective `ending`, `endAt` and `endMode` derive from the header's bulk command/barrier until atomic retirement; no per-link bulk-start write is implied. Retirement deletes only this record in the end-proof transaction; generation/replay truth stays separate (F4-M3, F5-m4, A8-B1). |
| Copy | the existing happening record in the target Space | `linkedFrom {spaceID, happeningID, linkID, module, hubSpaceEpoch, targetSpaceEpoch, appliedRevision, appliedLifecycleVersion, appliedScopeRevision, joinedAt, endedAt?, occurrenceScope?, excludedOccurrences?}`. Index/delivery scope and epochs must match; a restricted link projects only its accepted occurrence set. Held singles are not copies. |
| Command receipt | `/spaces/{hubSpaceID}/ext/calendarius/linkCommands/{commandID}` | Actor-scoped request identity, payload fingerprint, original human actor or system-operation reference, operation kind, expected/shared revision, lifecycle version, generation, result, completion/expiry state. This is the authoritative audit record for every linked change (A2-m2). |
| Target generation | `/spaces/{hubSpaceID}/ext/calendarius/linkTargets/{targetKey}` | One per hub/target, last generation and live link ID; `targetKey` hashes the hub and target, so counters do not accumulate inside one document. |
| Delivery/completion | `/spaces/{hubSpaceID}/ext/calendarius/linkDeliveries/{deliveryID}` | Durable committed intent, fan-out cursor and per-link acknowledgment, apply/end/cleanup/observer progress, overdue time and repair status; identity includes command and lifecycle version. Child progress uses separate bounded records, not one unbounded map. |
| Held single | `/spaces/{hubSpaceID}/ext/calendarius/happenings/{singleID}` | `linkModule`, actual schedule, canonical final attendance/history and immutable recurring-occurrence or completed-single source identity. A source relation is not `linkedFrom`: no copy index or live links, and no personal single is created. |
| Copy epoch checkpoint | `/spaces/{targetSpaceID}/ext/calendarius/linkExceptionStates/{checkpointID}` | Paged local shared-schedule epochs, effective-dated historical scope/exclusion versions, cutover/link bounds and copy-local exceptions; read through the copy API, with no group attendance or held-single suppression. |
| Source tombstone | `/spaces/{hubSpaceID}/ext/calendarius/linkExceptionStates/{sourceTombstoneID}` | Retained immutable source/epoch identity after release or deletion, no member personal endpoints. |
| Exception checkpoint | `/spaces/{hubSpaceID}/ext/calendarius/linkExceptionStates/{checkpointID}` | Immutable, versioned authoritative exception snapshot in bounded pages, including original and effective dates, clears/tombstones, and held-single references. Day records remain the calendar read projection. |

- There is no new root collection. Every record stays under its own
  `/spaces/{spaceID}/ext/calendarius/`, so `firestore-approved-root-collections`
  and `sneat-is-space-bounded` hold.
- The logical copy index consists of the small header plus per-link documents;
  no member-readable hub lists personal Space IDs. All index records and their
  children are server-only (see Visibility, F4-M3).
- Under Decision: copy-index-layout, cap the header at 16 KiB and each live
  link at 64 KiB, including existing fields; occurrence keys are at most 256
  UTF-8 bytes and each of the three scope sets remains capped at 50. Enforce
  actual serialized size, not a rough estimate. Read at most 501 live link
  records to detect violation of the approved 500 cap. Link admission/gating
  expansion serializes through the header and checks the bounded live set.
  Normal apply and per-link retirement write only their link record, never a
  hub-wide entry map or shared header counter. Bulk ending writes its barrier
  once; no new admission can pass it. Stage 1 reads the header and relevant
  current per-link records transactionally. No cap or founder atomicity changes.
- A target Space has at most one link in effective state `active` or `ending`
  per hub; effective `ending` is header-derived, not a persisted per-link state.
  `ChangeLinkScope` expands/reduces occurrence scope or promotes/demotes gating
  on that same generation, using fresh consent and `expectedScopeRevision`;
  no duplicate link is needed (A3-M2, F3-M14).
- The founder-approved 500 cap limits **live** links only. Bounded per-target,
  per-command and per-delivery documents replace lifetime maps. Size estimates
  are not proof: enforce serialized document/index budgets before writing.
- The proposed lifetime and replay contract is Decision:
  replay-and-lifetime-storage. No active or ending generation counter, pending
  delivery or unacknowledged completion may expire. An ended generation's
  counter remains separate and durable, so an old ID is never reused.
- Held singles are ordinary paged happening records **in the hub Space only**,
  with no live links and no effect on the 500-live-link or 8-gating caps. Recurring edits replace
  the prospective schedule and move its start; they do not accumulate old slots.
  Historical schedule snapshots live on the singles, not in a growing hub map.

### Visibility

Current rules grant Calendarius module/subtree reads through Space membership,
document userIDs or shared-Space intersection (`sneat-firebase:firebase/firestore.rules:51-90,161-203`).
The proposed P-LH1 server-only exclusions and P-LH9 native read/publication
boundary must constrain every overlapping grant before links launch.

| Record | Who can read it |
|---|---|
| Hub: shared fields, `linkRevision`, `linkModule`, bounded manifest | Members with native owning-Space read/publication proof under P-LH9; no target IDs or private audit payloads. |
| Held single, including final attendance/history and `linkModule` | Members of the source group Space under P-LH9 publication/original-history proof; never copied to a personal Space. The native boundary preserves the founder's group history policy. |
| Copy index, command receipts, target generations, delivery/completion and exception checkpoints | Backend only; all these collections and subtrees join the server-only list (P-LH1). |
| Copy, shared and private fields | Authorized members of the owning native Space incarnation, subject to P-LH9 read/publication proof; membership at a reused ID alone is insufficient. `linkedFrom` names only the authorized hub. Link consent grants no hub membership; occurrence-only participants receive only accepted projections. Original authorized history remains available through the native history proof below. |
| Day exceptions, recurring briefs and other calendar entry pages/manifests | Same native-incarnation read/publication boundary for every exposed entry; mixed or unproven raw aggregates are not readable until safe publication. Backend history access preserves original native authority. |

No member-readable document may list another member's personal Space ID
(ruling 2, F-M4, A2-B1). The server-only copy index is necessary but insufficient:
shared membership currently permits whole-user reads through `sharesSpaceWithUser`
(sneat-firebase `firebase/firestore.rules:83-90,230-238`), exposing the user's
Space maps (sneat-core-modules `userus/dbo4userus/user_dbo.go:68-79`). CommittedMe
P14 must close that route and supply limited group profiles before launch.
Other declaring modules must prove the same privacy boundary before linking
otherwise unrelated users; the link mechanism does not grant full profile access.
See Decided: copy-index-visibility.

### Projection of shared fields

`projectLinkedFields(hub)` builds a copy's shared value from an allowlist.
Anything not allowlisted is copy-local and never travels (ruling 4, A-B5,
F-M9). The allowlist is recursive: a composite field is shared only in the
sub-fields named here.

| Field (`happening_base.go:14-36`, `happening_dbo.go:18-50`) | Class | Rule |
|---|---|---|
| `type` | shared | Only `single` and `recurring` hubs exist. |
| `kind` | shared | `kind=event` hubs are refused (Decided: event-hubs). `availability`, `task` and `booking` hubs are refused, because they change conflict or ownership semantics. |
| `status` | shared, constrained | `active`, `canceled`. A copy's final status after its link ends is in Link ending. |
| `canceled` (`Cancellation`, `happening_slot.go:11-15`) | shared in part | `at` and `reason` are copied. `by.uid` is copied, because validation requires it (`happening_slot.go:21-23`); `by.title` is not. |
| `title`, `summary`, `description`, `levels` | shared | Copied as is. |
| `slots` keys | shared | A slot removed on the hub is removed from the copy with its private sub-fields. A new slot starts with empty private sub-fields. |
| `slots[*]` timing (`HappeningSlotTiming`, `slot_time.go:114-151`): `start`, `end`, `durationInMinutes`, `timeZone`, `utcOffset`, `endUTCOffset`, `repeats`, `weekdays`, `weeks` | shared | All repeat periods are supported at launch (Decided: repeat-periods), including the event vocabulary when expanding busy items; invalid/unknown stored values fail closed. A linked slot must carry an explicit IANA `timeZone`. |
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
- Link fields (`linkRevision`, `linkModule`, exception manifest,
  `linkedFrom`, lifecycle and history-source metadata) are never accepted from a request DTO. Only the entry points of
  this feature write them.

### Existing write routes

Every existing Calendarius mutation refuses linked records, in the same place
as the source-linked date-task guard (`backend/dal4calendarius/worker.go:51-58`)
(ruling 1, A-B1, F-B1).

| Route (`backend/api4calendarius/routes.go`) | On every `linkModule`-owned hub | On a copy with a live link | On a module-owned held single (F4-M5) |
|---|---|---|---|
| `update_happening_texts` (`:12`), `add_slot` (`:20`), `update_slot` (`:21`), `delete_slot` (`:14`), `adjust_slot` (`:24`), `cancel_adjustment` (`:25`), `cancel_happening` (`:15`), `revoke_happening_cancellation` (`:16`) | Refused with `linked_happening`. The declaring module calls `ChangeLinkedHappening`. | Refused with `edit_through_hub`. | Refused; module-authorized held-record correction only. |
| `delete_happening` (`:13`) | Refused through generic routes even with zero links; with live links, `hub_has_copies` also applies (Decided: hub-deletion). | Refused with `linked_copy` (Decided: copy-owner-delete). | Refused; source history cannot be deleted by a generic route. |
| `add_participants` (`:17`), `remove_participants` (`:18`) | Refused with `linked_happening`. | Allowed: `related` is copy-local. | Refused; attendance correction is module-authorized. |
| `set_prices` (`:27`), `delete_prices` (`:28`), `financial_agreements_save` (`:30`) | Refused with `linked_happening`. | Refused in v1. Money on linked records is out of scope. | Refused; money behavior stays in paymentus. |
| `financial_agreements_confirm` (`:32`), `financial_agreements_revoke` (`:33`) | Refuse mutations referencing a product-owned linked hub through their separate module-worker paths. | Refused in v1 for linked records; money behavior belongs to paymentus. | Refused through the separate module-worker paths too. |
| `financial_enrollments_resolve` (`:36`) | Refused through the ordinary happening-worker guard. | Refused; money behavior stays in paymentus. | Refused through that guard too (F5-m5). |
| Responsibilities `create` (`:38`), `complete` (`:40`) | Create cannot forge/adopt link ownership; complete must refuse any guarded record through its separate module-worker path. | Same admission/ownership guard; responsibility is a refused linked field. | Same ownership guard, including held history outside product-gated Spaces (F5-m5). |

Financial enrollment resolution uses `RunHappeningSpaceWorker`
(`backend/facade4calendarius/financial_enrollment_resolve.go:34-50`). Responsibility
creation and completion use module workers (`backend/facade4calendarius/responsibilities.go:45-51,169-175`);
completion loads only an active task carrying `responsibility` (`:239-251`),
whereas this design refuses that field on hubs/copies. That validation already
prevents ordinary linked records being completed as responsibilities; explicit
ownership/creation guards still close alternate entry points rather than relying
on CM's Space policy. These routes specify no new money behavior.

- In-process facades are guarded the same way:
  `EventHappeningsFacade.UpdateEventHappening`
  (`backend/facade4calendarius/event_happenings.go:207-226`), which uses its
  own module worker, and `RecurringScheduleFacade` occurrence and participant
  mutations (`backend/facade4calendarius/recurring_schedule.go:178-241,244-325`),
  which reach `RunHappeningSpaceWorker` through `recurringHappeningWorker`
  (`recurring_schedule.go:160`). Creation and
  financial confirmation use their separate workers cited in Problem and must
  also enforce ownership/link metadata admission; no request can forge a hub,
  clear `linkModule`, or mutate a guarded record through an alternate route.
- Held singles carry the declaring module's `linkModule` from materialization,
  but have no `linkedFrom` or live copy links. Every generic mutation/facade
  refuses them, even outside CM-gated Spaces; corrections require that module's
  explicit held-record authority. Creation cannot forge the marker (F4-M5).
- `linkModule` is the ownership boundary from creation onward, including zero
  live links, archive and terminal cleanup (A2-B7). The link count never bypasses
  authorization. Only the declaring module may delete an empty hub or explicitly
  release ownership, after verifying no live/pending links or deliveries remain.
- `ChangeLinkedHappening` finds the authorizer through the hub's `linkModule`,
  so generic code and queued tasks never guess the owner.

### Stage 1: the transaction

`ChangeLinkedHappening(actor, ref, change, requestID, expectedRevision)` is
called with the hub or any copy as `ref`. `change` is either a series change
(shared fields) or an occurrence change (cancel or reschedule one occurrence;
see Occurrence exceptions). In one transaction, with all reads before the first
write (Firestore rejects reads after writes):

1. Resolve the actor-scoped command receipt **before** revision or consent
   checks. A matching fingerprint returns its original result/completion state;
   reuse with another payload refuses. An expired request refuses rather than
   executing again (Decision: replay-and-lifetime-storage).
2. Read the hub, copy index, declaring-module authority/fences and exception
   checkpoint; require `hub.linkRevision == expectedRevision`, otherwise
   `stale_revision`. Suspension without a replacement gate refuses schedule
   changes and new links/scope expansion. Authorized terminal cancellation or
   sealed-single close uses Decision: suspended-terminal-exit instead (A7-B1).
3. Read the actor's copy and every gating copy, their Space/module records and
   all conflict candidates. At most 9 copies means read **all** copies.
4. Preload every applicable exception, clear/tombstone, source day record and
   target day record needed for each inline copy's complete catch-up, not just
   the changed date. Include temporal/scope state and only suppression applicable to that Space;
   group-only held suppression never travels to personal copies. No reads after
   the first write. Preflight the full read/write/byte plan below.
5. Ask the declaring-module authorizer; a missing gating endpoint or conflict
   aborts prospective admission/schedule changes with no shared change. Authorized
   terminal closure uses Decision: suspended-terminal-exit (A8-m2).
   Missing-endpoint notification is recorded by a
   separate idempotent authorized transaction after the abort.
6. Write the hub at `linkRevision + 1`, the durable command receipt with original
   actor, authoritative exception/checkpoint state, and each gating Space's
   serialization document. Write all selected copies through `applyLinkedCopy`.
7. In the **same** transaction, persist one delivery intent if anything remains
   to propagate. The provisioned Eventarc dispatcher creates fan-out/apply tasks only
   from committed intents. There is no external enqueue in the transaction
   (A2-B4, A2-M4, Decision: durable-delivery).

### Inline limit and transaction budget

Founder, 2026-11-09: "But maybe allow sync update for small groups. Like up to
10?", then "10 is a good resonable number. You can hardcode it for now. Can be
made configurable later if needed.", and "So it's up to 9 members - 10
happenings to update (group happening included)".

- `InlineHappeningWriteLimit = 10` is a hard-coded Calendarius constant. It
  counts happenings written in the stage-1 transaction, the hub included. It is
  not a per-caller setting. It can become configurable later if a product needs
  a different value.
- A hub with up to 9 live copies writes all of them in stage 1. Effective
  `active` and header-derived `ending` both count until the end transaction and
  index cleanup commit; held
  singles do not count because they have no copy links (F3-m8).
- Evaluate this threshold against the resulting live set in the transaction,
  including every new `LinkCopy` composed with a shared change. Nine existing
  copies plus a first substitute is ten copies: use the large-hub path, writing
  the hub, actor/new copy and gating copies inline, and queue the other copies.
  Coalesce identities before counting; new non-gating copies also consume inline
  headroom. Refuse a composed plan whose required inline union exceeds ten
  happenings, even if the gate cap alone passes. This applies the founder's
  existing limit without adding a temporary exemption (F5-M5).
- A hub with 10 or more copies writes the hub, the actor's copy and the gating
  copies in stage 1. It queues the rest. An actor who has no copy (for example
  an operator acting for the declaring module) writes the hub and the gating
  copies only.
- `LinkCopy` refuses a new gating link when the hub already has
  `InlineHappeningWriteLimit - 2` (8) gating links, so the hub, the actor's
  copy and the gating copies never exceed 10 happenings.
The ten-happening rule is atomicity, not a document-write estimate (A2-M3).
The proposed resource policy is Decision: exception-catchup-budget. For a hub
with 9 lagging copies and 50 pending exception dates:

| Record | Maximum reads/writes to plan before mutation |
|---|---|
| Hub and copies | 10 reads and 10 writes |
| Calendarius calendar storage, including gating serialization | Actual bounded entry pages/manifests and storage-generation fences for every touched Space; account for all reads/writes under P-LH7, not one assumed module write per happening (A7-M2) |
| Target day catch-up | Up to **450** reads and writes (9 × 50), plus one hub day for the new change |
| Exception source state | Up to 50 source day/checkpoint records plus bounded manifest pages; read each once |
| Receipt, copy index, bounded checkpoint/manifest update and durable intent | Receipt/index/manifest reads and their actual writes, including lifecycle/completion records when applicable; included in preflight, never hidden in the ten-happening count |
| Authorizer | Both native Space status/epoch reads plus every declaring-module role, consent, membership and operation-fence read; the injected policy must declare a bounded read/write footprint |
| Conflict candidates per gating Space | Up to 200 single/booked rows plus bounded recurring-storage pages under P-LH7; 146 day records is the baseline for 12 weeks plus 31 days on both sides, before timezone boundary dates and overlap-duration padding. Include every page/manifest read. The actual widened query and the whole-transaction read cap govern, not the baseline. |

- The day count is over 450 before auxiliary writes, rather than the previous
  claim of 30. Coalesce multiple changes to one document. Enforce an explicit
  plan of at most 480 distinct writes, 5,000 document reads, 256 KiB per written
  document including existing module/day content, and 8 MiB of conservatively
  accounted request/index-entry bytes; query one extra row to detect overflow.
  These are proposed safety margins, not Firestore guarantees. Unknown index
  cost, unreadable state, an oversized module/day document or an over-limit
  query refuses with `linked_change_too_large`/`conflict_check_too_large`.
- Firestore's request-size calculation includes modified documents and index
  entries; row counts alone do not establish fit. See its
  [transaction limits](https://firebase.google.com/docs/firestore/manage-data/transactions#transaction_failure).
  Implementation must validate its conservative estimator against deployed
  indexes and platform limits before enabling links.
- Before admitting exception 51, require all affected copies to acknowledge the
  previous checkpoint, then compact acknowledged state to bounded immutable
  pages. Do not prune an unacknowledged exception by date. Creation and repair
  can rebuild from the complete checkpoint plus deltas.
- If a proposed small-hub change cannot fit, refuse it **without changing the
  hub**. An authorized resync may catch copies up first in bounded copy-local
  transactions and retry the original command. Never silently queue small-hub
  copies or partly commit its change to get under budget. If one inline copy
  fails, all inline happenings and the hub remain unchanged.

#### Ambient calendar growth and closure (A7-M2)

Ordinary creation currently adds recurring briefs to the shared module map
(`backend/facade4calendarius/happening_create.go:169-177`), whose validator checks
entries without a serialized-byte cap
(`backend/dbo4calendarius/calendarius_space_dbo.go:69-83`). Resync of a linked
copy cannot shrink unrelated entries in that map. Therefore resync alone is
not a recovery prescription for an oversized module/day aggregate.

Under Decision: ambient-storage-recovery, P-LH7 is a launch dependency for all
calendar writers/readers, including ordinary creation, apply, end, reminders and
conflicts. Store recurring briefs and per-day entries in bounded independently
addressed records/pages with bounded, paged manifests and direct entry lookup,
not one growing map. Enforce
the 256 KiB serialized-document safety margin on all new/rewritten aggregates;
split before growth exceeds it. A terminal operation updates only the relevant
pages and bounded metadata, never unrelated calendar entries. Full plan limits
still apply, including at most ten inline happenings.

For an existing oversized aggregate encountered after link admission, return
`calendar_storage_recovery_required` with durable recovery status, not an
instruction to delete unrelated personal data. Its committed recovery intent
invokes **storage-only** repacking through the Event-driven recovery contract,
under a calendar storage-generation
fence. Read the legacy source (which may exceed the proposed margin), copy all
entries into bounded staging pages in bounded transactions, verify complete
coverage against the same source generation, and atomically publish the manifest
and retire the oversized map. The publication shrinks the legacy document; it
must satisfy deployed platform request/index limits, even though its preimage
exceeds 256 KiB. Readers see exactly one complete generation throughout. Ordinary
writers serialize with that fence or wait; they cannot append to a legacy map
during repacking. A crash resumes pages/publication, never loses unrelated data.
No schedule, link window, attendance, membership or end proof changes in repacking.

After publication, retry the original Leave/Archive/compensation/close under its
retained operation and current generation/revision checks. For small hubs its
hub/copies still end in one transaction; page preparation is never a partly
committed end or per-copy queue workaround. Other genuine plan overflows retain
their existing refusal rules. P-LH7 must demonstrate ordinary post-admission
growth beyond 300 KiB of logical entries without an oversized physical document,
and recovery from a valid legacy 300 KiB module encountered after admission;
storage repair
is not contingent on a customer retry or deleting unrelated calendar content.

### One apply function

`applyLinkedCopy(tx, committedState, copyRef)` is the only shared projection
writer. Stage 1 and queue delivery use the same function (A2-B2, A2-B5).

- Read the current hub revision/checkpoint pointer, copy-index header including
  its bulk command/barrier, per-link entry, target
  generation, scope revision and committed command identity **inside the same
  transaction as the copy write**. Also read both native Space documents and
  validate their epochs against admission, receipt and both link ends under
  Decision: native-space-incarnation. A preloaded immutable snapshot may be used
  only if these reads prove it current; otherwise retry/reload. An apply must
  find its exact generation at both ends in effective `active` or header-derived
  `ending` state. No outside read
  is write authority. This replaces leases entirely (A3-M5, F3-M13).
- End and apply contend on that **per-link document**, not an entry in a shared
  document (F4-M3). A stale apply either commits before
  end (whose transaction sees it), or retries and refuses after end; it cannot
  commit after the index entry is retired. A crash before commit writes nothing;
  a crash after commit replays the receipt/proof and acknowledges once. There
  is no lease holder, expiry, takeover or abandoned-owner barrier to recover.
- Projection is current only when both applied shared and scope revisions equal
  their current authoritative revisions. Skip shared/scope projection only when
  both match; an ahead or inconsistent stamp refuses/reloads rather than proving
  currency. With the shared revision unchanged but scope advanced, seed the newly
  authorized schedule, exceptions/clears, day projections and recurring brief
  before stamping that scope applied (A8-M1). Lifecycle processing is
  **independent**: `appliedLifecycleVersion` must reach
  the committed ending version even if shared revisions already match. Apply
  all pending exceptions/clears before declaring a copy current; creation uses
  a full seed rather than pretending an empty copy has applied the revision.
- An ending apply atomically writes the latest permitted shared state, final
  status, `endedAt` and `appliedLifecycleVersion`, and completion proof, and updates/retires the hub-side index entry in that
  same transaction, with durable observer intent for later acknowledgment. An already ended generation rejects
  later active applies. Missing targets use the authorized retirement path,
  never an invented successful copy write.
- Recurring brief rewrites go through `NewCalendarHappeningBriefFromDbo`
  (`backend/dbo4calendarius/calendarius_space_dbo.go:55-64`); only recurring
  happenings have brief entries (`calendarius_space_dbo.go:69-83`). Extend that
  contract/constructor to preserve link windows and history suppression. A
  revision-only no-op must not skip pending lifecycle or delivery acknowledgments.
- Transactional index/end/completion details are pending Decision: lifecycle-completion.
  Membership may end only after the durable end proof, not after task acceptance.

### Who may write a copy

A copy usually sits in a Space the actor does not belong to: a participant's
change writes the organizer's copy, and a queued task has no actor at all.
Core's Space worker admits only members (`sneat-core-modules
spaceus/dal4spaceus/space_worker.go:126-137`). This is ruling 6 (F-M3).

- Consent is given once, at link time. `LinkCopy` calls `AuthorizeLink`, which
  must prove authority over the **target** Space: the actor is a member of it,
  or the declaring module presents a one-use consent from such a member.
  Authority over the hub alone is never enough.
- Admission, consent derivatives, command receipts and delivery identity bind
  both native Space epochs as well as link generation. Every creation, apply,
  end and cross-Space cleanup transaction rechecks that binding before any
  write or membership bypass. A stale epoch grants no write authority, even
  when both old link ends survive (A8-B1; Decision: native-space-incarnation).
- First creation uses `dal4calendarius.RunLinkedCopyCreationWorker(tx, ctx,
  hubRef, targetSpaceID, command, worker)` inside `LinkCopy`. Before invoking
  `SpaceAccessAuthorizedByCaller`, it resolves the receipt and proves module
  authority, current target consent/native generations, header admission, no
  competing live target generation and the full conflict/seed budget in that
  transaction. It then atomically consumes consent and creates both link ends,
  copy/day/brief state and receipt. No pre-existing two-ended link is assumed;
  the consumed admission proof authorizes only this named first projection.
  No public DTO can supply that proof (F5-m2; Decision: hub-ownership-commands).
- After creation, every copy write goes through one Calendarius entry point,
  `dal4calendarius.RunLinkedCopyWorker(ctx, hubRef, linkID, worker)`. It is the
  only existing-link writer that calls `facade.SpaceAccessAuthorizedByCaller`
  (`sneat-go-core facade/context_with_user.go:74-108`), and it calls it only
  after the two-ended link check **inside the copy transaction**:
  - the copy index of `hubRef` lists `linkID` in effective state `active` or
    header-derived `ending`, with this target Space, current generation and
    scope revision (F6-m1);
  - the copy's `linkedFrom` names the same hub and the same `linkID`; and
  - both native Space epochs are valid and equal the admitted epochs at both
    ends; admission and active projection also require active native Spaces. Terminal work
    follows the restricted retirement contract for an obsolete incarnation.
- Why it is safe: the helper is documented for exactly this case, an
  operation authorized by its own proof (`context_with_user.go:84-105`).
  Core already uses it for the same shape: a self-join authorized by the
  extension's policy (`contactus backend/facade4contactus/ensure_space_member.go:38-46`).
  The proof here is the link. Only `LinkCopy` creates it, after
  `AuthorizeLink`, and it lives in a server-only document that no client or
  generic route can write. The worker writes only projected shared fields, the
  copy's day records and its brief entry.
- These two proof-checked entry points are the only Calendarius link-write
  callers of that helper. An empty principal outside them remains an error. The link
  worker never relies on the empty-user branch of the Space check
  (`space_worker.go:133`) anywhere else.
- Attribution: every ordinary title/schedule edit, occurrence change and
  lifecycle command has a server-only durable receipt carrying original actor,
  acting principal, fingerprint, revision/lifecycle version and CM operation
  reference where present. Delivery references it; cancellation attribution is
  additional, not the audit mechanism for other edits. The DAL's empty user ID
  is never used for audit (`sneat-go-core facade/context_with_user.go:97-101`)
  (A2-m2).

Under Decision: committed-delivery-boundary (A6-M3, F6-M2), a declaring module's
pause/role removal stops its new commands, not delivery already authorized by
a committed Calendarius command. Queued shared projection, committed completion
close, end proofs and cleanup may converge under the same current generation,
header and receipt checks; delivery never consumes new consent, admits a new
link or invents a new module command. There is no delivery-time reauthorization
of the original human or check of a CM system role. Module observer effects may
remain pending until that module resumes; Calendarius retains intent and retries
acknowledgment without repeating completed copy writes. Delivery/failure alarms
remain active. Committed work can therefore change calendars while CM is paused;
CM's system-pause-control decision states this boundary and rejects new user
commands with `system_paused` before effects.

### Stage 2: the queue

Use registered `strongo/delaying` delayers, as Calendarius already does
(`backend/calendariusext/module.go:26`), on a new `linked-happenings` queue.
Sneat-go pins `sneat-go-host v0.20.0` and `strongo/delaying v0.2.10`
(`sneat-go go.mod:115,135`). Those dependency lines do not prove the pinned
Host implementation's behavior; no such source claim is needed here.

The proposed contract is Decision: durable-delivery (A2-B4, A2-M4). It supersedes
round-1 ruling 12's attempt-count drop: a retry count cannot prove abortion.

1. Stage 1 writes a durable intent with the mutation. A provisioned Eventarc
   Firestore `google.cloud.firestore.document.v1.created` trigger filtered to
   document path `spaces/{spaceID}/ext/calendarius/linkDeliveries/{deliveryID}`
   only (F4-m4), excluding every progress/acknowledgment child. The trigger invokes an
   authenticated Cloud Run dispatcher; an aborted transaction has no intent.
   This is proposed infrastructure, not an existing fleet facility (F3-M12).
   Tasks carry intent/command identity, admitted native epochs, minimum shared
   and scope revisions and lifecycle version,
   never copied field values. Unknown intent retries; only an authoritative
   aborted/superseded terminal record permits a clean drop. See the official
   [Firestore-to-Cloud Run trigger contract](https://docs.cloud.google.com/eventarc/standard/docs/run/route-trigger-cloud-firestore).
2. Fan-out persists bounded cursor/progress and each required apply delivery
   before acknowledging its intent. If it stops before all tasks are enqueued,
   unexpanded targets remain in the intent and repair resumes the cursor.
3. Apply may preload immutable checkpoint data, but reads current hub/index,
   generation, native epochs and scope authority again in the copy transaction
   described above. Duplicate and out-of-order deliveries converge. Success is acknowledged durably; a crash
   after applying but before acknowledgment repeats harmlessly.
4. End cleanup atomically persists terminal completion and pending observer
   delivery and retires the per-link index entry in the same transaction.
   `OnLinkEnded` has a stable event ID, originating command/module-operation,
   end reason and link/membership generation; the consumer routes by that durable
   provenance, commits idempotent effects and acknowledges (A5-M1, F5-m4).
   A lost response or failed observer repeats the same event. Never discard the
   only notification when deleting an index entry.

#### Queue policy and recovery

Proposed queue settings remain max attempts 20, min/max backoff 1/300 seconds,
max doublings 8, max retry duration 24 hours and queue-wide max concurrent
dispatches 20 (Decision: copy-index-layout, F4-M3). These bound transport use,
not completion: Cloud Tasks applies attempt/duration limits together and also
has finite retention. See the [Cloud Tasks retry contract](https://docs.cloud.google.com/tasks/docs/configuring-queues#set_retry_parameters).
[Eventarc's retry contract](https://docs.cloud.google.com/eventarc/docs/retry-events)
also has finite retention; undelivered messages can be discarded without a
configured dead-letter topic. Neither transport nor a DLQ is permanent intent
storage. No final application invocation is assumed when either expires.

#### Event-driven recovery contract

This is the canonical recovery contract for Calendarius fan-out, apply, end,
cleanup, observer and storage-repack intents, and consuming CM operations,
outbox and deadline intents (A9-B1, G9-B1; Decision: durable-delivery).
It supersedes all earlier five-minute Scheduler/discovery and periodic
escalation recommendations, including F3-M12 and round-8 dispositions' description
of that architecture as approved. Those recommendations were not founder
approvals. Binding Addendum A.5 forbids cron and polling.

Reuse existing providers rather than invent a timing engine. On origin/main,
CM arms after successful mutations (`sneat-go:pkg/modules/commitius/committedme_cm_routes.go:70-74`),
coalesces delaying wakes from NextWake (`committedme_cm_delays.go:18-59,71-102`),
and re-evaluates after jobs/payment events (`committedme_cm_runtime.go:154-173`).
NextWake returns zero with no pending work (`commitius:backend/cmapp4commitius/committedme.go:86-113`).
The existing Cloud Run provider converts delay to ScheduleTime and submits a
Cloud Task (`sneat-go-host:taskshost/service.go:65-79,110-119`); host selection
uses local goroutines for development (`taskshost/platform.go:49-63`), whose
in-process invocation is not durable (`strongo/delaying:goroutine_delayer.go:66-89`).
These are reuse points, not proof of the additional recovery contract below;
the existing CM coalescer explicitly relies on a later mutation after a lost
wake (`sneat-go:pkg/modules/commitius/committedme_cm_delays.go:18-20`). P-LH2/P-LH4
and CM P12/P22/P24 must supply and test the missing guarantees.

- **Retained truth and dispatch.** Commit intent, exact owner/generation/epochs,
  phase/cursor, due/retry time and required acknowledgments with the mutation.
  Pending work never expires, including when no handler/enqueue ran. The
  creation-only Eventarc trigger dispatches; after-commit/after-mutation enqueue
  is a fast path. Only durable business effects/end proofs and consumer
  acknowledgments complete work, never task success, enqueue, DLQ forwarding,
  retry count or an operator's incident acknowledgment. Repack intents are
  committed with recovery status; their completed publication emits retry of
  the blocked original operation. All reads/writes retain authority checks,
  whole-plan budgets, fixed end bounds and small-hub atomicity.
- **Owners and failure events.** Calendarius owns link/repack handlers and
  acknowledgments; CM owns operation compensation/roll-forward, domain outbox
  and business-deadline handlers. sneat-go composes them through the existing
  delaying providers. sneat-go-host owns authenticated dispatcher lifecycle and
  control-plane failure collection. Provision Eventarc transport dead-letter
  forwarding/subscription and delivery-failure alerts; host failure collection
  consumes DLQ arrivals and Cloud Tasks dispatch/enqueue/queue/IAM failure
  signals independently of the product handler. It retains a replay request
  and incident with affected intent IDs or queue/trigger scope before
  acknowledging a failure event. Platform on-call owns that incident, DLQ
  inspection and authorized replay after repair; product staff own business
  refusals. No-handler transport failures must reach that channel. DLQ/log
  retention can also end, so recovery never depends on their completeness.
- **Named replay triggers.** After dispatcher startup/restart and dependency
  readiness, sneat-go-host initiates one bounded recovery pass for its owned
  intent namespaces. Queue resume, trigger/IAM/config restoration and incident
  recovery actions must invoke the same authenticated recovery entry point;
  the platform on-call runbook explicitly invokes it after an outage/retention
  loss even if no process restarted and no DLQ event survived. A received
  failure event requests targeted replay immediately when dependencies are
  healthy, otherwise keeps the incident pending for that recovery action.
  Declaring-module-authorized `ResyncLinkedHappening(hubRef)` and CM staff/owner
  resync request the same protocol for their authorized scope. Host recovery
  dispatches retained work only; it grants no new business/native authority and
  cannot bypass intentional CM pause. Owner resume emits a replay event, with
  expired consent/paymentus resolution preceding new activation.
- **Bounded replay, no rediscovery loop.** A replay request durably fixes its
  namespace/scope and high-water cutoff, pages *all* nonterminal intents through
  that cutoff (including never-dispatched and retry-exhausted records), at most
  100 records/page, with stable cursor and fenced replay ownership. It persists
  progress and continuation intent in the owning Space's existing server-only
  intent namespace. Replay-control/incident/cursor records are excluded from
  business-intent discovery and cannot dispatch another recovery run themselves.
  Each continuation advances that finite cursor; a crash
  replays the page idempotently. Completed steps are skipped, due work resumes
  under retry-owner fencing, and future deadlines are rearmed from retained
  state. Post-cutoff creations use normal creation dispatch. Exhausting the
  snapshot ends discovery; an empty pass stops. Unresolved work stays pending
  with an incident/status and needs its specific retry/deadline or a new named
  recovery event, never a recurring global/per-record sweep.
- **Work-bound continuations and deadlines.** Use delaying for a known pending
  step/page, transient-failure retry at recorded nextRetryAt, or a single real
  business deadline. A lease-expiry takeover retries only that unfinished step;
  it never becomes an idle lease heartbeat. Retry episodes obey the Queue
  policy; exhausted episodes park with retained failure/incident until replay,
  rather than renewing themselves forever. NextWake may coalesce these known
  due intents, returns no wake for empty/terminal work, and must not invent a
  periodic discovery timestamp. Generation-bound deadline intents are created
  or superseded by relevant mutations, perform one due transition/notification,
  and terminate on resolution, supersession or terminal acknowledgment. Human
  waits use expiry, not repeated work retries. No daily re-alert loop; persistent
  escalation is visible on reads and relevant state-change notifications.
- **Observable latency and supplemental reads.** Five minutes is a proposed
  per-intent overdue threshold/healthy-dispatch retry target, not an independent
  recovery interval or unconditional completion guarantee. A retained one-shot
  overdue alarm targets 15 minutes past due; host failure events alert on-call
  independently of product execution. During total transport outage alarms too
  may lag; startup/recovery/resync reports retained ages, missing acknowledgments,
  cursors and blocked reasons and emits missed alarms. There is no guaranteed
  discovery time without a delivered event or an on-call recovery action after
  silent transport loss. Launch requires that runbook, failure channel and
  tested recovery hooks. Group/hub/copy/ops reads and mutations can request
  authorized targeted repair and show overdue/expiry status, but are supplemental;
  tests must recover unexecuted committed work with no customer activity.

P-LH2/P-LH3/P-LH4/P-LH6 provision and verify these proposed facilities before
links launch. Local execution uses the same retained-intent/cursor/acknowledgment
protocol and restart/failure injection; a goroutine enqueue alone proves none of
its durability.

### Hub declaration and release

Only trusted module composition calls `DeclareLinkedHub(tx, actor, module,
hubSpec, requestID)` (F3-M8, Decision: hub-ownership-commands). It takes the
caller's transaction so a product can create its group record atomically with
the hub. Resolve the module-scoped receipt first, then verify module authority
and Space/gate policy. In that same transaction read the native hub Space,
require active status and a valid LifecycleEpoch under P-LH8, and bind that
`hubSpaceEpoch` into both the new copy-index header and declaration receipt.
Preload/preflight the full plan and create the non-event hub, ownership
declaration, bounded calendar projection, empty index and receipt/result
atomically. Missing/corrupt epoch refuses unchanged; native lifecycle changes
contend with that read (G9-m1).
It cannot adopt an existing unrelated happening or trust DTO-supplied link fields.
The authorizer also exposes declaration/release/scope/materialization authority;
these calls are not generic membership bypasses.

`ReleaseLinkedHub(tx, actor, hubRef, mode=release or delete, requestID)` resolves its
receipt, verifies owning-module authority and checks no live/ending links,
pending operations/deliveries, unacknowledged completions or unresolved future
exceptions. Then it releases ownership or deletes the empty prospective hub,
retaining a server-only source/receipt tombstone so ended copies and group-only
history still resolve their source identity. Held-single retention is separate;
release is never a means to erase attendance. CM does not write these metadata
fields itself. All reads precede writes; retry returns the original result.

### Link creation

The convenience `LinkCopy(actor, hubRef, targetSpaceID, scope, gating, consent,
requestID)` wraps the transaction-taking `LinkCopy(tx, actor, hubRef,
targetSpaceID, scope, gating, consent, requestID)` (F4-M2). Scope explicitly
names a series activation boundary or a bounded occurrence set and gate scope.
The latter form composes all reads/preflight before writes with the full
stage-1 adjustment plan; a first outside substitute's copy, adjustment and
regular-mentor exclusion activate atomically. Both obey the same receipt,
consent, conflict and inline-copy rules (ruling 7, A-M2):

1. Resolve the receipt by actor, command kind and request ID **first**. It
   binds fingerprint, target, generation, link ID and original result. A matching
   replay returns it before checking consumed consent or allocating a generation,
   even after unlink/rejoin; a mismatched payload refuses (A2-B3).
2. Read the hub, live copy index and separate target-generation record. Refuse
   another active/ending link unless an authorized missing-endpoint retirement
   has finalized that generation. Allocate the next generation only for a new
   command, never for its replay. Transactionally validate both native Space
   epochs; bind the exact values into consent/admission and both ends. A legacy
   missing or corrupt epoch cannot authorize (A8-B1, P-LH8).
3. `AuthorizeLink` proves target-Space authority and reads one-use, named-hub
   consent, or a trusted once-bound enrolment authorization naming the eventual
   hub within its accepted plan/schedule/count bounds (CM Decision:
   automatic-match-consent, A3-M3, F3-M10); apply the gating conflict check. Consent derivatives are scoped by
   the declaring module's explicit bundle/occurrence policy, never inferred
   from already consumed tokens. Authorizer/fence reads precede writes.
4. Preload the authoritative exception checkpoint, deltas and all target day
   records applicable to the new link window, including a moved occurrence
   whose original date is past. Seed every applicable exception/clear and
   Space-local suppression only before setting `appliedRevision = linkRevision`
   and `appliedScopeRevision = scopeRevision`.
   A personal copy never seeds a held-single/group-suppression reference (F4-M4).
5. Atomically write the copy, brief (if recurring), seeded day records, index,
   target generation, consumed consent and receipt/result. Resource overflow
   refuses before consumption; repair/compaction may prepare a bounded seed
   then retry. A partially seeded copy is never advertised as current (A2-B5).

Adding a link does not change the shared revision. The request receipt, not
the next-generation calculation, proves replay. Mentor-transfer preparation is
an actual live scoped `LinkCopy` (or `ChangeLinkScope` for an existing copy),
reserving busy time and counting against both approved caps without granting
hub-Space membership. Before product cutover, only an owned, new, unadopted
preparation with no accepted history may use `discard-preparation`: atomically
delete its copy/brief/seeded day state, retire its per-link index and persist
end proof/observer intent. Retain generation/command receipts. Never use this
mode for a pre-existing/adopted participant copy or post-cutover state; compensate its owned scope
or roll forward instead (F4-M2, Decision: link-scope-transitions).
An Add hub may prepare a new unadopted copy for an existing group member;
`discard-preparation` removes only that new link/copy, never the member or any
pre-existing participant projection (A5-M1).

### Link ending and the temporal model

Ruling 9 (A-M4), ruling 5 (A-B6, F-M5), and founder Decided:
series-edit-history/ended-copy-fate. Lifecycle and temporal-reader details below
are proposed in Decisions: lifecycle-completion and temporal-history-delivery.

`UnlinkCopy(actor, hubRef, linkID, expectedGeneration, endMode, origin,
requestID)` is the convenience form of the same transaction-taking command with
`tx` first. `origin` binds the durable module operation/step, semantic reason
and expected membership generation (when applicable); replay verifies the
fingerprint including these values. Modes are `leave` (including transfer or
substitute-scope retirement), `terminal` (archive/cancellation),
`discard-preparation` (owned pre-cutover new copy only) and `complete-single`
(the sealed single-hub completion only). Semantic reasons distinguish these
operations even when they share an end mode. No caller can request arbitrary
membership removal through an end-mode string (F5-m3, A5-M1).

- A link's effective window is `[joinedAt, endedAt)`, further constrained by
  effective-dated historical scope/exclusion versions (A4-M2). Compare **effective
  occurrence start instants after adjustment**, in the slot's timezone/DST
  rules, with these bounds. Before-join and at/after-end occurrences are hidden;
  ended history inside the window stays visible. A terminal cancellation affects
  prospective occurrences from the end, not the status/history of held singles.
  An optional bounded occurrence set further limits display, projection,
  reminders and gating. A series link may temporarily gate specific occurrences
  without allocating another live link to the same target. Per-link exclusions
  hide a substituted regular mentor's occurrence and remove it from busy state.
- A single `UnlinkCopy` is synchronous: receipt replay/authorization, latest
  shared/exception catch-up, fixed `endAt`, new lifecycle version, copy's final
  status and end proof, index retirement, command result and observer intent
  commit in **one transaction**. It need not increment `linkRevision`. If its
  full plan cannot fit, refuse unchanged with catch-up required; resync first
  for projection lag, or use storage-only P-LH7 recovery for oversized ambient
  aggregates, then retry (A7-M2). There is no persisted per-link `ending` state
  for a single unlink:
  it retires atomically. Only a bulk header can derive effective `ending` for
  a still-live entry. There is no pending lease to drain (A3-M5, F3-M13, F6-m1).
- `EndAllLinks(actor, hubRef, requestID, expectedRevision, origin)` resolves its receipt
  first, then preloads the stage-1 plan and all selected end plans. In one
  transaction it cancels the prospective hub at `linkRevision + 1`, fixes
  `endAt`, records the header's admission barrier and bulk lifecycle command,
  and updates/ends every selected copy with its independent lifecycle version
  and durable proof. With at most 9 live copies **all** end atomically with the
  hub. With 10 or more, actor/gating copies end inline and one committed intent
  queues the remaining per-link ending plans. Full preflight/refusal rules
  apply, with the explicit suspension/absence exception below; no small-hub
  queue fallback. Cancellation is a shared-field change;
  pure link/unlink remains revision-neutral (A4-M4).
- Under Decision: suspended-terminal-exit, authorized `EndAllLinks` cancellation
  and the sealed `CompleteSingleHub` close are admitted on suspended hubs without
  a replacement gate (A7-B1). Terminal preflight retains receipt-first replay,
  module/operation authority, revision/generation/header checks and resource
  limits; it skips availability/conflict and replacement-gate requirements
  because it admits no prospective time or audience. For each selected missing
  endpoint, verify authoritative absence for its exact snapshotted generation
  and commit its absence/end proof, retirement and reason-aware observer intent
  in place of a copy write. Existing selected endpoints still end atomically
  with the hub under the ten-happening rule. Never count a missing copy as a
  successful write or require a new consent to close it. If an unselected endpoint
  disappears during large-hub queued closure, the same terminal command's fixed
  `endAt` and generation authorize absence retirement then; completion still
  waits for its proof and acknowledgment. Recreated endpoints/new generations
  never satisfy the old absence proof. Keep suspension plus the terminal barrier;
  closure does not clear suspension to reopen scheduling or replacement links.
- The barrier/bulk command establishes the ending version for every snapshotted
  generation even before its per-link task runs. Applies consult it and cannot
  apply a later active state; new link/scope/schedule admissions refuse after
  the terminal barrier. Racing earlier shared changes serialize on expected
  revision/hub/header and are either included in preflight or refused unchanged.
  Each queued end atomically commits cancellation, temporal catch-up, end proof
  and per-link retirement. A current shared revision never skips lifecycle work.
  Bulk completion stays `pending` until all proofs and observer acknowledgments
  exist; CM cannot remove membership/finalize archive earlier.
- `leave` keeps the copy's status and suppresses future occurrences; `terminal`
  sets `canceled` with valid cancellation data
  (`backend/dbo4calendarius/happening_base.go:99-104`). Neither changes a held
  single: those have no personal copies, deliveries or live links to end.
- Cleanup commits a durable completion, observer intent and retirement of the
  live entry atomically. Repeated `UnlinkCopy`/`EndAllLinks` return the original result and
  resume pending delivery, cleanup and observer acknowledgment.
- `EndAllLinks` cancels the prospective hub and establishes ending lifecycle
  versions for every live generation. It is complete only after all end proofs
  and required observer acknowledgments exist, including missing-endpoint
  retirements; an empty live index alone does not prove completion.
- Rejoin allocates a new generation and copy after the previous end proof.
  Windows cannot overlap. Old cleanup, consent or replay never touches the new
  generation; an old `LinkCopy` replay returns its old link, not a new join.

#### Held singles and recurring edits

Founder clarification: "The historical \"single\" happenings created by result of a call to be stored in group space only for now."
A held single exists **only in the source group Space**. It carries its actual
schedule, canonical final attendance/history, `linkModule` and immutable source
occurrence key (series ID,
epoch, slot ID, original local date). This is a source relation, not a copy link:
it has no personal copies, `linkedFrom`, copy index or live/gating cap usage
(A3-M1, F3-M9). Singles remain readable to group members after archive; a member
who leaves retains only their ended recurring copy in their own calendar.

The declaring module explicitly admits a held occurrence; CM's proposed trigger
is mentor/staff Complete session. Final actual timing/attendance belongs to the
held single; the group `cmSessions` workflow stores completion state and its reference (CM Decision: held-session-capture). Calendarius
`MaterializeHeldOccurrence(tx, actor, hubRef, occurrenceKey, snapshot, requestID)`
authorizes that capture and, in one group-Space transaction, writes one single,
the **group** day suppression, immutable source snapshot, receipt and declaring-module workflow
reference, atomically with the CM workflow completion in the caller's transaction
(F4-m5). It accepts late capture against a retained epoch/source tombstone;
wall-clock passage or an async check-in alone never infers held status. Replay
returns the original single, even after series edit, Leave or archive. There is
no target-Space write, inherited personal consent or delivery-after-end exception.
Held capture never increments a prospective recurring revision.

#### Completing a single hub (F5-M2)

Under Decision: single-hub-completion, a prospective single hub is one accepted
meeting, not its attendance record. `CompleteSingleHub(tx, actor, hubRef,
snapshot, origin, requestID, expectedRevision)` authorizes explicit held capture
after the effective scheduled end. Receipt-first replay returns the original
result. The group transaction materializes a separate, module-owned group-only
held single (source identity: single hub ID and immutable schedule version),
suppresses the prospective source in group reads, commits the declaring-module
workflow reference, seals schedule/link/scope admissions and records durable
pending close work. This capture transaction changes no shared field or personal
copy and does not begin per-link ends. It does not cancel the accepted meeting
or project attendance.

The successful **capture transaction** fixes and persists `endAt` at its server
completion time after the scheduled end; the later close transaction and every
retry reuse that immutable command timestamp, never their own wall clock
(F6-m5). Thus
the accepted scheduled occurrence remains inside personal link windows.
Full completion uses a separate non-canceling bulk-close transaction under that
same durable command: write the hub/end barrier and all copies when there are at most nine,
atomically, or the hub and actor/gating copies for a larger hub with queued
remaining ends. The history single was already created in the group capture
transaction; it adds no eleventh happening to this close transaction. No small
hub uses a per-copy queue fallback. The founder's inline rule and
full preflight apply, with Decision: suspended-terminal-exit's generation-bound
absence retirement for missing endpoints and no replacement-gate requirement
(A7-B1). Explicit held capture still requires verified completion; suspension
never proves attendance. Every `complete-single` end freezes its accepted scheduled
projection/history, writes its proof and retires its link atomically, with a
reason-aware observer event. No actual timing, attendance, held single or group
suppression reaches personal Spaces. A prior ended generation stays untouched;
late capture writes only group history. No automatic elapsed-time completion.

This completion is revision-neutral because it changes lifecycle/history rather
than shared schedule/status; expected revision and hub/header contention fence
concurrent edits. Replay after interruption resumes proofs/notifications through
the same completion command. The hub remains completing until every proof and
observer acknowledgment exists, then leaves the product's prospective hub set;
group membership is unchanged. The source remains guarded/tombstoned for history,
and completed history has no live links or live/gating cap usage. Calendars,
briefs, reminders and conflicts suppress the duplicate source only in the group
Space through P-LH5/P-LH6. A product never needs to copy a held single to end links.

#### Recurring edit history

Before a recurring edit, every **explicitly held** session must have its group
single and group suppression committed. Pending capture blocks the edit and is
resumable; there is no requirement to materialize every elapsed occurrence.
The edit advances the prospective start to now or a user-picked future date,
never moves a held single and never copies group suppression into personal day
records. Personal calendars continue to expand their recurring copies within
membership/slot bounds, including their own prior visible occurrences.
To keep that history when the prospective start advances, retain bounded,
paged **schedule-epoch snapshots** in each copy Space's server-only
`linkExceptionStates` records. Each includes the shared schedule, activation/
cutover bounds and that copy's window/exceptions, never group attendance or
another person's data. Copy read APIs expand prior epochs up to their cutover
and the current epoch afterward; no new historical single is introduced.
Ending/resync must finish local epoch catch-up before proving completion. These
snapshots are included in the full transaction budget and P-LH5/P-LH6, with
preparation/refusal on overflow (Decision: temporal-history-delivery).

Under Decision: future-exception-edits (A3-M4), a prospective timing/start/zone,
slot-identity or cadence change advances the series epoch once. Title/text-only
edits do not. Old occurrence keys, snapshots and held singles never change epoch.
Before committing the new epoch, enumerate all unresolved exceptions/substitutions
whose effective interval or reserved gate is future, including moved occurrences
whose original date precedes the new start. Refuse `future_exceptions_need_resolution`
until the user explicitly resolves each. They may withdraw the exception (with
required regular-mentor conflict check and consent/scope release), or re-confirm
it against a named new-epoch occurrence with fresh substitute consent and gating
checks. No implicit migration, date-only applicability or silent loss is allowed.
Store each resolution and old-key tombstone durably; the edit atomically verifies
the complete resolution set against the expected epoch/revision. Historical
exceptions stay in old-epoch checkpoints; retired future ones never seed a new
copy as active. Normal unchanged-epoch LinkCopy/resync still seeds every applicable
exception. If resolution exceeds the transaction budget, prepare it in bounded
steps under the edit fence, then commit or refuse unchanged.

#### Calendar read contract

The current brief embeds `HappeningBase`, relationships and tags only
(`backend/dbo4calendarius/calendarius_space_dbo.go:11-22,55-63`); adding fields
only to a happening would lose them on brief-driven reads (A2-M6). Extend the
published Calendarius contract, DBO, brief constructor and every brief rebuild
with link window, lifecycle state and source occurrence/suppression identity.
Backend expansion, frontend calendar feeds, reminders and conflict checks must
all apply the same sequence: expand, apply day adjustments, enforce slot/start,
link and occurrence-scope bounds from the version effective at that occurrence's
start, then apply **Space-local** suppression (A4-M2). Only
the hub/group Space replaces a held occurrence with its single. Personal
copies receive neither held singles nor group suppression, and keep recurring
history inside the membership window. Group single queries must still return
held history if the prospective source is canceled; never filter it by source
status. Source relations do not authorize reads across Spaces.

Weekly expansion currently checks `slot.Start.Date` but not `slot.End.Date`
(`backend/dbo4calendarius/recurring_expand.go:60-87`). Add explicit start/end
date enforcement for all periods, including legacy finite slots, and advance
the recurring start on edit. Deduplication uses the immutable source occurrence
key, not time equality, so a moved single or edited recurring slot is still
shown once. Activation must wait until all these readers consume the contract.

### Hub deletion

- Generic routes refuse every declaring-module-owned hub, regardless of link
  count (A2-B7). Only an authorized declaring-module transition may delete an
  empty hub or release ownership; it must verify no live links, pending
  deliveries or unacknowledged completions, and preserve history-source identity
  as a tombstone for singles and ended copies. Live hubs remain undeletable
  (Decided: hub-deletion). See Decision: lifecycle-completion.
- A copy with a live link cannot be deleted by its owner (Decided:
  copy-owner-delete). Ended recurring copies keep their in-window history;
  group-only singles retain their separate source relation.

### Occurrence exceptions

A recurring happening's cancelled or rescheduled occurrence is stored in that
Space's day record, `/spaces/{spaceID}/ext/calendarius/days/{date}`
(`backend/dbo4calendarius/calendar_day.go:24-27,63-66`), keyed by happening ID
and slot ID (`backend/facade4calendarius/recurring_schedule.go:203-238`). The
happening's own `adjustments` field is not where occurrence exceptions live
(A-B3). This is ruling 3.

- A cancellation/reschedule/substitution occurrence change writes the hub's own day projection and authoritative
  checkpoint/delta, keyed by stable source occurrence identity, with original
  date, effective interval and revision. Copy application maps that identity to
  the copy's own happening/slot IDs and adds its ID to that day's `happeningIDs`.
  Include explicit clears/tombstones, so reversing an adjustment also replays.
- One-off substitution is an adjustment on the same occurrence, not another
  hub (founder). Its full identity/consent stays in the declaring module's
  server-only session/consent state. A declared shared extension projection on
  that day adjustment carries only occurrence key, public participant reference
  and display label; it never carries UID-to-personal-Space mappings. It is an
  explicit extension allowlist, separate from timing/location projection and
  from copy-local `related` contacts. Unregistered extension projections refuse rather
  than silently omit substitution identity. P-LH5 publishes the read shape (F3-M14).
- `ChangeLinkScope(tx, actor, hubRef, linkID, expectedGeneration,
  expectedScopeRevision, scopeChange, consent, requestID)` resolves its receipt,
  checks module/target consent and lifecycle authority, preflights reads and
  conflicts, then updates index/copy scopes and receipt atomically. Before any
  write, preload the complete resulting authorized schedule and exception
  checkpoint/deltas, including previously canceled/moved occurrences outside the
  old scope, clears, source/target day records and the recurring brief. In the
  same transaction, seed that state and consume consent with the index/copy
  scope update, both applied stamps and receipt. Scope is never advertised as
  applied before its projections are complete. Check newly admitted gating time
  against conflicts/availability and preflight the whole read/write/byte plan;
  overflow refuses with all scopes, projections, stamps, consent and receipt
  unchanged. Bounded repair may precede retry, never partial scope activation
  (A8-M1). New scope
  admission requires fresh one-use consent; remove only owned temporary scope
  on withdrawal. A second substitute occurrence expands the same generation;
  permanent mentor promotion adds series/gating scope to an existing participant
  link. A pure scope change advances scope revision, not shared revision; an
  associated occurrence adjustment also advances `linkRevision` through the full
  `ChangeLinkedHappening` stage-1 plan, including every required inline copy.
  It composes the scope updates in that transaction; no partial activation
  between the two commands is allowed (A3-M2).
- Index/copy fields explicitly hold occurrence/gating scope and regular-mentor
  exclusions, fenced by scope revision. Each restricted set is bounded at 50
  occurrence keys; at capacity refuse rather than silently start another link.
  Completion removes only finished **live** temporary scope, retaining historical
  entitlement as specified below (A4-M2). End the generation only
  when no series or remaining occurrence scope exists (Decision:
  link-scope-transitions). A gating link counts once toward the 8-gate limit
  even if its gate is occurrence-only, and every live restricted link counts
  toward 500; no cap is waived for substitution or handover.
- Prepare consent and target authority/conflicts first; atomically activate the
  adjustment, substitute gate/projection and the regular mentor's occurrence
  exclusion. The exclusion hides that date from the regular mentor's calendar,
  reminders and busy state; other dates retain their series gate. Refusal leaves
  the original occurrence unchanged. Restoring it requires a regular-mentor
  conflict check before clearing the exclusion. Later joins seed the shared
  adjustment, but only the mentor's own link receives its private exclusion.
  Leave/archive end live prospective scopes only; held singles stay group-only.
- Live delivery/gating scope and retained historical visibility are separate
  (A4-M2). Each scope/exclusion change closes an immutable effective-dated
  historical version and opens the new one in the copy Space's paged
  `linkExceptionStates`. Expansion/promotion has an explicit effective boundary
  at acceptance or a later consented instant, never before acceptance; it
  cannot expose earlier unaccepted occurrences since the original `joinedAt`.
  Finishing substitute occurrence A removes its live gate but preserves A's
  accepted historical projection while B remains live. Ending the last scope
  proves local historical catch-up first, so A/B remain inside their original
  entitlement/window. Past regular-mentor exclusions remain historical too.
  Pages contain at most 50 versions and must fit the document/transaction
  budgets; prepare/compact or refuse unchanged on overflow. Readers evaluate
  the historical scope version for each effective occurrence start, then its
  live/final window, rather than filtering all history by today's scope set.
  These are personal recurring/exception snapshots, never held singles,
  attendance or group suppression; P-LH5/P-LH6 publish/index the scope history.
- Every copy, including a newly linked one, seeds/replays **all** applicable
  exceptions before advancing its revision. Out-of-order tasks apply complete
  state, not just the last changed date (A2-B5).
- Never prune solely because an original date is before today: a moved
  occurrence may be future, and delayed copies may still need it. Retain state
  until affected generations acknowledge it, or until an authoritative complete
  checkpoint can rebuild them and preserve history. Proposed bound: 50 pending
  exception dates per checkpoint batch; at capacity, catch up/compact or refuse
  new mutations. A paged checkpoint retains older effective/history state
  without a lifetime map on the hub (Decision: exception-catchup-budget).

### Conflict check in stage 1

A gating copy's Space refuses a change when a new or moved occurrence of the
hub overlaps a **busy interval** of that Space, or, if the Space has
availability, falls outside its **allowed intervals** (A-B4, F-M8).

- **Busy intervals** come from every happening in the Space with `status =
  active`, except:
  - `kind=availability` happenings, which are never busy;
  - the exact source occurrence being replaced, identified by epoch/slot/date;
    the proposed resulting interval replaces that candidate only (A4-M3);
  - occurrences cancelled in that Space's day records.
- Compare all distinct resulting proposed occurrences against one another and
  against unchanged occurrences of this same hub, inside the same checked
  horizon. Refuse any overlap, including two proposed slots in one series or
  a one-off move onto another day/slot occurrence. Map copy identities to source
  keys so an occurrence is not compared against its own old projection. No
  whole-copy or whole-hub exclusion is permitted (A4-M3, Decision: conflict horizon).
- Rescheduled occurrences count at their new time, from that Space's day
  records.
- **Allowed intervals** come only from the Space's active
  `kind=availability` happenings, with their day-record exceptions applied. A
  Space with no availability happening has no allowed-interval constraint.
- **Sources.** Recurring happenings, events included, come from the Space's
  brief map `recurringHappenings` in today's code
  (`backend/dbo4calendarius/calendarius_space_dbo.go:69-71`). Recurring events
  are written there too
  (`backend/facade4calendarius/event_happenings.go:459-470`). At launch P-LH7
  replaces that single map with bounded recurring-brief pages/manifests; conflict
  checks read one complete published generation under its storage-generation
  fence, accounting for every page/manifest in preflight (G8-m3). Single
  happenings are read by one bounded query of the Space's active happenings in
  the horizon, including single intervals starting before it but overlapping it.
  Day-record candidate dates cover the horizon expanded by the permitted
  movement range on **both** sides, then adjustments are applied and effective
  intervals compared with the actual horizon. The existing
  `RecurringCandidateDates` already widens candidates this way
  (`backend/dbo4calendarius/recurring_expand.go:106-120`); the current shift is
  31 days (sneat-ext-contracts
  `calendarius/calendariusmodels/recurring_schedule.go:69-72`). Account for
  timezone boundary dates and the maximum interval duration when finding
  overlaps. Generalize candidate generation to every supported period (A2-B6).
- **Expansion.** Busy items are expanded for every repeat period Calendarius
  stores: slots define `once`, `daily`, `weekly`, `monthly`, `yearly`
  (`backend/dbo4calendarius/slot_time.go:14-30`), and recurring events also
  accept `fortnightly` (`backend/dbo4calendarius/event_happening.go:35-39`).
  `UNKNOWN`/invalid values are not a recurrence period to expand. The existing helpers
  are weekly-only (`WeeklyOccurrenceStart` and `originalOccurrences`,
  `backend/dbo4calendarius/recurring_expand.go:58-104`), so this feature adds
  expansion for the other periods. Event happenings are expanded through their
  event projection (`HappeningDbo.eventHappeningSpecAndRecurrence`,
  `backend/dbo4calendarius/event_happening.go:70`). A busy item that cannot be
  expanded refuses the change with `conflict_check_unsupported` (fail closed).
  Linked hubs support **all** those repeat periods from launch (Decided:
  repeat-periods), despite the existing helpers being weekly-only. Add canonical
  occurrence identity, adjustment and finite-bound rules for each cadence;
  monthly/yearly dates that do not exist are skipped, fortnightly cadence is
  anchored to the series start (proposed Decision: temporal-history-delivery).
  The event-hub exclusion remains approved; event busy items still expand.
- **Timezone and DST.** Each slot is expanded in its own IANA zone
  (`SlotLocation`, `recurring_expand.go:24-37`), falling back to the gating
  Space's zone only for legacy busy items that have none. Preserve each busy event's explicit `utcOffset` and `endUTCOffset` when
  resolving start and explicit end; the event contract uses these to select
  either fold instant and rejects invalid zone/offset/gap combinations
  (sneat-ext-contracts `calendarius/calendariusmodels/happening.go:171-178,266-276`).
  Duration-based event ends add duration to that resolved instant. Apply
  `calendariusmodels.ResolveLocalTime` only to recurrence wall-clock values
  governed by its earlier-fold/forward-gap policy
  (`calendarius/calendariusmodels/recurring_schedule.go:254-273`), not as an
  override of explicit event offsets. Intervals are compared as instants;
  unreadable/ambiguous unsupported values fail closed (A3-B3).
- **Horizon.** The horizon starts at the later of now and the change's first
  new occurrence, and runs for the conflict horizon (Decision: conflict
  horizon). Occurrences beyond it are not checked. That is a stated
  consequence: a booking made later beyond the horizon is not refused by an
  earlier link change. Ordinary non-gating writes do not invoke this guard;
  a later ordinary booking may overlap a gating copy even inside the horizon
  (F4-m7). This feature checks linked commands, not all calendar admission.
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

Ruling 10 (A-M5, F-M11), A2-M7; proposed Decision: missing-gating-retirement.

- Observer deliveries (`OnLinkEnded`, `OnLinkEndpointMissing`) carry stable
  event IDs, originating command/module-operation, semantic reason and original
  link/membership generations; durable pending state and idempotent consumer
  acknowledgment survive crashes between cleanup and notification.
  Consumers verify durable provenance before effects. Compensation, transfer
  retirement, substitute completion, archive and completed single sessions never
  imply Leave; the declaring module chooses their distinct effects. Unexpected
  endpoint loss is an explicit reason, checked against current generation/absence,
  not inferred from any end proof (A5-M1, Decision: lifecycle-completion).
- A missing gating copy/Space refuses schedule-change stage 1 with
  `gating_endpoint_missing`; terminal closure uses the exception above (A7-B1).
  After abort, an idempotent authorized transaction verifies the missing
  generation, suspends the hub and persists endpoint-missing notification intent.
  Apply discovering the same absence also records this state; it cannot simply
  return success while leaving an unfinishable active link.
- `RetireMissingGatingEndpoint(actor, hubRef, linkID, expectedGeneration,
  requestID, origin)` verifies declaring-module authority and authoritative absence,
  records fixed `endAt` and retirement completion in place of the impossible
  copy end fence, finalizes that generation and persists `OnLinkEnded`. It
  leaves a hub suspension requiring a replacement gate for **continued scheduling**.
  `origin` may instead bind an authorized Archive/cancellation or sealed single
  completion, with its fixed `endAt`; retirement satisfies that terminal command's
  proof/observer obligations without replacement. This covers absence already
  present at terminal admission and absence discovered during queued closure
  (A7-B1). Retries return the same
  receipt and cannot retire a replacement generation.
- A new, consented replacement generation may link after retirement, including
  into a recreated personal Space. Suspension clears only when its gating link
  and declaring-module replacement binding commit; failure keeps it suspended.
  Native epoch checks, in addition to index/link generation checks, reject stale
  writes even when deletion/recreation completes before any worker observes
  absence and the old copy survives (A8-B1).
- `RetireMissingEndpoint(actor, hubRef, linkID, expectedGeneration, origin,
  requestID)` is the non-gating command. It resolves the receipt first, verifies
  module authority, the exact non-gating generation and authoritative absence,
  then atomically retires that index entry with an absence/end proof and durable
  reason-aware observer intent. It cannot retire a live/recreated generation or
  substitute for the gating retirement command; no replacement-gate suspension
  is added (F5-m3). Every cleanup
  and observer event is addressed to the old link ID/generation only.

#### Native Space incarnation (A8-B1)

Core already defines `SpaceDbo.LifecycleEpoch` as changing on archive/restore
and genuine recreation, never on title/profile edits, and forbids missing or
corrupt epochs as authorization evidence (sneat-core-modules
`spaceus/dbo4spaceus/space_dbo.go:204-212`). Native root transitions rotate it
atomically and no-op transitions preserve it
(`spaceus/facade4spaceus/root_space_lifecycle.go:55-57,89-107`); trusted legacy
enrollment mints fresh randomness rather than reconstructing a historical token
(`root_space_lifecycle.go:121-131`). Reuse that source; Core work for all linked
Space types is P-LH8, not a Calendarius generation service.

Under Decision: native-space-incarnation, an archive invalidates old delivery
authority; restore does not revive it because it rotates again. New projection
requires fresh current-incarnation consent/admission after old-link retirement,
with a new link generation. Normal CM Archive ends links before its native
status transition; restoring a Space never silently relinks its members.
An unavailable/malformed epoch fails closed; only trusted native enrollment or
repair can establish a valid current epoch, never an apply worker or request.

For an obsolete link, an authorized retirement transaction reads the native
Space evidence and proves absence or a valid epoch different from the admitted
epoch, alongside the exact old link, receipt and header. It atomically records
an obsolete-incarnation end proof, retires only that old index entry and emits
the reason-aware observer intent; gating loss keeps scheduling suspended.
It writes no copy, day record, brief or other calendar projection in a changed
Space, even if the old copy is still present and its `linkedFrom` matches.
The existing gating/non-gating retirement commands use this obsolete-epoch
proof as an alternative to absence; they never relabel the replacement missing.
Absence/mismatch is an alternative end proof, never permission to use the new
epoch for the old command. If the hub incarnation itself changed, current
gate-owner authority must explicitly authorize retirement of that old epoch's
server-only state; the old module receipt alone grants no new-hub authority.
Conditional identity/epoch checks protect any replacement index/header as well
as its copy. Terminal closure retains its fixed reason/endAt and acknowledgment
obligations while using this proof instead of an impossible old-incarnation
write. Every later cleanup/task remains scoped to the old link and epochs.
Readers must not treat surviving obsolete-epoch projections as active calendar,
reminder or busy state (P-LH5); retirement neither rewrites those projections
into the new incarnation nor deletes a replacement. Group-only held singles
remain outside this personal-copy mechanism. Native write fencing and inactive
calendar filtering do not establish confidentiality; the read/publication
boundary below is also required (O9-B1).

#### Native read/publication boundary (O9-B1)

The direct-read concern is real, without assuming any new business history
restriction: current rules authorize from the current Space's userIDs and also
from document-listed users or shared-Space intersections, with no native epoch
condition (`sneat-firebase:firebase/firestore.rules:51-90,161-203`). Native
lifecycle evidence is explicitly not a permission or membership grant
(`sneat-core-modules:spaceus/contract4spaceus/root_space_lifecycle.go:23-31`);
current native membership checks bind current Space/user state, not surviving
calendar history (`spaceus/facade4spaceus/read_session_access_authority.go:78-96`).
Inference: these contracts do not prove that every reader admitted after same-ID recreation
owns the prior incarnation's data. Generic deletion currently restricts deletion
to group Spaces and refuses nonempty module data
(`spaceus/facade4spaceus/delete_space.go:155-156,191-199`); that does not protect
the required same-ID recreation/surviving-subtree scenario for linked endpoints.

Under Decision: native-incarnation-read-boundary, P-LH9 is mandatory before
publishing linked calendars. Every readable copy (shared **and** target-private
fields), hub/history record, day projection/exception, recurring brief, calendar
entry/page and manifest must have server-owned native read-publication evidence
bound to its owning Space's LifecycleEpoch and authoritative read scope.
Every overlapping client grant must require that evidence, or exclude that
entire raw path and use the authorized backend read port. Missing, malformed,
obsolete or mixed-incarnation raw documents fail closed even when the reader is
listed in the new root, in the document, or through a shared-Space intersection.
A rule on the copy alone cannot protect its brief/day aggregates. Queries must
prove the same boundary for every returned document; client filtering is not
access control. Legacy/mixed aggregates stay backend-only while bounded P-LH7
publication makes their readable contents safe; staging remains server-only.

Epoch mismatch alone is **not** a decision to erase or revoke original history.
The P-LH9 native read port must verify current principal plus authoritative
original Space/history ownership and permitted continuity across archive/restore
or recreation, then return only that principal's already-authorized history.
Current membership in a replacement is not, by itself, continuity proof; the
same original personal owner or other natively authorized history reader must
retain access through that port. No new CM/Calendarius history-sharing policy,
parallel Space epoch or automatic permission based on surviving link metadata
is introduced. If native proof is unavailable, retain data, return explicit
`calendar_history_authority_unavailable`, and block launch until that provider
contract exists; do not guess an entitlement or silently drop history.

Backend reads and bounded publication recheck native authority/epoch in the
same read session/transaction, with publication contending with lifecycle
changes. Publication may expose only proven entries and must not relabel an
entire stale/mixed aggregate to the new epoch. Archive/restore may republish
historically authorized data under native continuity proof, but cannot reactivate
old schedule/link consent or delivery authority. A new incarnation's membership
can be published while stale raw calendar paths remain denied; it cannot open
those subtrees. No worker observation of absence is needed for denial.
Group-only held singles remain group-only, and the founder's existing group
history/check-in visibility and ended-copy policy are unchanged.

### Failure and retry

| Failure | Result |
|---|---|
| Authorizer, conflict, resource preflight or inline write refuses | Abort the whole change; no committed intent or partial new shared state. |
| Gating endpoint missing | Refuse schedule/link admission, then durably suspend/notify. Authorized terminal cancellation/closure instead uses exact-generation absence retirement without replacement (A7-B1). |
| Transaction retries or aborts | No external enqueue; only a committed intent can dispatch. |
| Queue task has no committed intent yet | Retry; a count or elapsed time never proves abortion. |
| Caller repeats a retained command | Receipt returns the original result; pending completion resumes. Expired commands refuse rather than execute anew. |
| Old task or active snapshot arrives after ending | Current index/generation/scope reads in the copy transaction prevent new writes. |
| Fan-out/apply/cleanup/observer stops, even without executing application code | Retained intent/acknowledgments survive; the Event-driven recovery contract resumes bounded cursors on startup, infrastructure recovery or authorized resync, including no-handler failure. |
| Copy/Space missing | Authorized absence retirement proves end; scheduling stays suspended until replacement, while terminal closure completes without replacement (A7-B1). |
| Ambient module/day aggregate exceeds the safety margin | Persist repack intent with storage-recovery status; canonical event/recovery dispatch repacks without changing unrelated content, then retries closure with its original proof/atomicity rules (A7-M2). |
| Task retries/retention exhausted | Durable work stays pending; host failure/DLQ events and startup/infrastructure-recovery/authorized-resync replay recover it without a last handler invocation or surviving transport message. |

### Changes outside Calendarius

| # | Repository | Change |
|---|---|---|
| P-LH1 | sneat-co/sneat-firebase | Add Calendarius `happeningLinks`, `linkCommands`, `linkTargets`, `linkDeliveries` and `linkExceptionStates`, including child records, to server-only exclusions (`firebase/firestore.rules:167-203`); verify overlapping grants cannot expose target IDs or audit state. These metadata exclusions do not protect calendar content by themselves; P-LH9 additionally gates every copy/aggregate read. |
| P-LH2 | sneat-co/sneat-go-host, sneat-co/sneat-go | Provision creation-only Eventarc trigger on `spaces/{spaceID}/ext/calendarius/linkDeliveries/{deliveryID}` (no leading slash; no updates/progress/ack children), authenticated dispatcher and the canonical Event-driven recovery contract. Host owns failure/DLQ collection, retained incidents/replay requests, startup/dependency-ready and infrastructure-recovery hooks; on-call owns incident recovery/resync. Wire queue resume/trigger/IAM restoration to bounded replay (100/page) and missed-alarm reporting, including no-handler/expired-transport cases. Use existing delaying providers; no cron/empty heartbeat. These recovery hooks are new prerequisites, not existing guarantees (A9-B1, G9-B1). |
| P-LH3 | sneat-co/sneat-go | Provision the `linked-happenings` queue with the Queue policy, next to the queues in `docs/CLOUD-RUN-PROVISIONING.md:37-58`, before the feature is enabled in each project. |
| P-LH4 | strongo/delaying, local host composition | Local retained-intent dispatch, restart/recovery/resync replay, bounded continuations, retry/deadline and acknowledgment behavior exercises the canonical recovery contract; test lost in-process wakes, not just successful goroutine invocation. |
| P-LH5 | sneat-ext-contracts (published Calendarius frontend/backend contract), sneat-libs (calendar consumers) | Add link-window/lifecycle/scope/effective-dated-scope-history/epoch/history-source, single-completion/group-source suppression and explicit substitution-projection fields to published DTOs and recurring briefs; update calendar expansion, single/history queries, reminders and conflict consumers before activation. The existing brief constructor only projects base/relationships/tags (`calendarius backend/dbo4calendarius/calendarius_space_dbo.go:55-63`). No local contract package. |
| P-LH6 | sneat-firebase | Indexes for bounded exception checkpoint pages, collection-group nonterminal delivery/recovery lookup by stable cursor/high-water cutoff, due/retry/deadline lookup, recurring/single history-source identity and suppression lookup, source tombstones, scope state and interval candidate queries; index exemptions and measured size accounting must satisfy the preflight contract. |
| P-LH7 | calendarius, sneat-ext-contracts, sneat-libs, sneat-firebase | Bounded recurring-brief/day-entry storage with bounded paged manifests and direct entry lookup; all ordinary/linked writers enforce serialized size and storage-generation fencing, all readers/reminders/conflicts consume one complete published generation. Server-only repair staging/progress, appropriate read rules for published projections, event-driven pending-repack dispatch and canonical startup/infrastructure-recovery/resync replay, plus all required indexes. Resumably repack oversized legacy aggregates without deleting unrelated data, publish a smaller manifest atomically, then resume terminal operations. Validate platform request/index bytes for the shrinking legacy-publication transaction and post-admission growth recovery before links launch (A7-M2). |
| P-LH8 | sneat-core-modules | Reuse native `LifecycleEpoch` as the authoritative incarnation for every linked Space, including CM children; supply transaction-bound status/epoch evidence and trusted missing-epoch enrollment/repair without caller-selected or parallel epochs. Ensure native creation/recreation and genuine archive/restore rotate epochs, no-op/profile edits preserve them, and lifecycle writes contend with link authorization reads. Extend the current root lifecycle foundation to required child transitions (CM P9). Empty/corrupt epochs never authorize; no inference from surviving subcollections or link generations (A8-B1). |
| P-LH9 | sneat-core-modules, sneat-firebase, calendarius, sneat-ext-contracts, sneat-libs | Native-incarnation-aware read/publication contract reusing LifecycleEpoch, native principals/membership and authoritative original history ownership/continuity, with no new product history policy or local epoch. Cover every copy/shared/private field, hub/history record, day/brief entry, page and manifest; server-only legacy/mixed/staging records until bounded safe publication. Every matching Firestore grant must gate or exclude the path, including Space-member, document userIDs, sharesSpaceWithUser, recursive/list/collection-group grants; no narrower deny can override another allow. Backend reads and publication use same-session native evidence, contend with lifecycle changes and never restamp unproven entries; supply filtered history access for original authorized readers across archive/restore/recreation. Publish DTO/read-port changes and adapt all readers before enabling links, with direct-get/list/emulator tests for all overlapping grants, stale/missing/mixed evidence and positive authorized-history cases (O9-B1). |

P-LH5 also publishes both native epoch bindings and both projection-currency
stamps; all calendar/reminder/conflict consumers recognize obsolete incarnations
and scoped catch-up. P-LH8 is a linked-copy launch prerequisite, alongside the
existing P-LH1 to P-LH7 gates (A8-B1, A8-M1). P-LH9 read/publication proof
is an additional launch prerequisite; CM lists it as P27 (O9-B1).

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
Stage 1 and the queue handler write copies only through `applyLinkedCopy`.
Currency requires matching shared and scope revisions, with complete authorized
schedule/exception/brief state; either changed revision requires projection work.
Lifecycle versions remain independent. A current shared revision never skips
scope catch-up or an end fence (A8-M1).

### REQ: linked-records-guarded
Every existing Calendarius write route and in-process facade listed in Existing
write routes protects every `linkModule`-owned hub regardless of live-link count,
refuses all generic mutations on module-owned held singles (F4-M5), and refuses a shared-field or
delete change on a copy with a live link. Link fields are never accepted from a
request DTO.

### REQ: hub-binds-declaring-module
A hub stores the declaring module's ID in `linkModule`, and every authorizer
and observer call is routed by it.

### REQ: command-idempotency
`DeclareLinkedHub`, `ReleaseLinkedHub`, `ChangeLinkedHappening`, `LinkCopy`,
`ChangeLinkScope`, `MaterializeHeldOccurrence`, `UnlinkCopy`, `EndAllLinks` and
`RetireMissingGatingEndpoint`, plus `CompleteSingleHub` and
`RetireMissingEndpoint`, take a request ID and retain durable receipts (A6-m1).
Within the explicit receipt-retention window a repeat with the
same payload returns the original result, including after unlink/rejoin; another
payload refuses. A retained accepted receipt is resolved even after its request
admission expires; an expired ID without such a receipt returns `request_expired`
without a new mutation. `ChangeLinkedHappening` also takes an expected revision
and checks it only for a new command, after receipt replay resolution.

### REQ: stable-copy-identity
A copy's happening ID is its link ID. A target has at most one live link per
hub. `LinkCopy` consumes the presented consent in the same transaction that
creates the link.

### REQ: copy-index-server-only
The list of a hub's copies, with their Space IDs, is kept only in the
server-only copy index. No member-readable record lists another member's Space
ID.

### REQ: native-incarnation-readable-projections
Before links launch, P-LH9 protects copies and every exposed calendar aggregate
through native read/publication proof across all overlapping client grants and
backend reads. A recreated root cannot authorize stale raw data merely by
membership; original authorized history remains available through native proof.
Missing or mixed proof denies raw reads, never falls back to UI hiding (O9-B1).

### REQ: queued-and-event-driven
Queued work uses the existing `strongo/delaying` delayers backed by Cloud Tasks,
on a `linked-happenings` queue with the stated Queue policy. Stage 1 writes
durable delivery intent with the mutation; committed events dispatch fan-out.
The canonical Event-driven recovery contract covers every delivery/repack phase
through retained intents, failure/dead-letter handling and bounded startup,
infrastructure-recovery and authorized-resync replay, even when no dispatcher
handler ran or transport retention expired. No cron/polling loop (A9-B1, G9-B1).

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
query refuses prospective admission or schedule/scope expansion. Authorized
terminal cancellation/sealed-single close uses Decision: suspended-terminal-exit
and its absence/obsolete-incarnation proofs; authority, resource limits and
atomicity still apply (A8-m2). Unknown cadence values fail closed; every valid
repeat period is supported at launch, not deferred behind the weekly-only helpers.

### REQ: held-single-history
Each explicitly held recurring occurrence materializes one group-only single with
attendance/history and source occurrence identity. Calendars, briefs, reminders
and conflicts suppress the duplicate only in the group Space; no personal
single or group suppression is copied. A recurring edit advances its
start to now or a user-chosen future date and preserves those singles.
Single hubs complete through Decision: single-hub-completion: one group-only
attendance record, group-only source suppression and resumable non-canceling
end proofs for scheduled personal projections. Neither held-record kind is copied
to a personal Space (F5-M2).

### REQ: durable-completion-and-repair
Fan-out, apply, cleanup and observer work remain pending until durably
acknowledged. Retained intent and the canonical Event-driven recovery contract
recover work even when no application handler ran and every transport message
expired; reads supplement named recovery triggers, not replace them. Unlink
completion independently fences its lifecycle version before product membership removal.

### REQ: injected-authorizer
The declaring module supplies a `LinkedHappeningAuthorizer` with
`AuthorizeDeclare`, `AuthorizeRelease`, `AuthorizeLink`, `AuthorizeUnlink`,
`AuthorizeChange`, `AuthorizeScopeChange` and `AuthorizeHeldCapture`. Each is
called inside the
transaction after the reads and before the writes, the same shape as
`facade4linkage.SpaceLinkAuthorizer`
(`sneat-core-modules linkage/facade4linkage/space_links.go:34-43`). Calendarius
has no global default policy. A queued apply is not re-authorized, because it
only replays a change that was already authorized. Under Decision:
committed-delivery-boundary, even after the declaring module pauses new commands,
delivery continues with current link/header/generation/receipt proof; only the
module's observer effects/acknowledgments may wait for resume (A6-M3, F6-M2).

### REQ: link-lifecycle
`LinkCopy` authorizes against the target Space, checks conflicts for a gating
link, and creates the copy and the link in one transaction. Ending a link
applies the latest state, sets `endedAt` and the final status in one copy
transaction, proves its lifecycle end durably, then delivers an acknowledged,
idempotent observer event. Pure linking/unlinking do not change `linkRevision`;
terminal hub cancellation increments it once and obeys the inline limit (A4-M4);
ending has its own monotonically increasing lifecycle version.

### REQ: link-temporal-window
Readers show a copy's occurrences only inside its link's `[joinedAt, endedAt)`,
and keep per-occurrence state and prior schedule epochs inside that window
after the link ends, without creating personal held singles.

### REQ: link-is-the-write-authority
After a link exists, copies are written only through `RunLinkedCopyWorker`, after
the two-ended link and current header/barrier checks. First creation instead
uses the receipt/consent-authorized `RunLinkedCopyCreationWorker` inside
`LinkCopy`; it creates both ends atomically. Neither writes private fields
(F5-m2, F5-m4). Admission and every cross-Space write also require current native
hub/target epochs matching both ends and the committed command. Missing/corrupt
or changed epochs cannot authorize projection or cleanup into a replacement;
use Decision: native-space-incarnation and P-LH8 (A8-B1).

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
Then stage 1 writes the hub, organizer's copy and durable intent. Its committed
event dispatches fan-out and 9 apply tasks; no queue call occurs in the
transaction. After delivery all 11 happenings carry the new revision.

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
Given a delivery for revision 7 whose committed intent is temporarily unreadable,
When the handler runs and can only read revision 6,
Then it returns a retryable error; when the authoritative state becomes readable,
retry applies revision 7 instead of guessing that the command aborted.

### AC: aborted-change-has-no-delivery
Given a transaction for revision 7 that aborts,
When its speculative transaction body has run repeatedly,
Then no committed intent exists and no external task was enqueued by it.

### AC: attempt-count-never-proves-abortion
Given a delayed committed delivery or an unknown intent at attempt 5,
When its task runs before authoritative state is available,
Then the handler retries; it never discards work based only on attempts.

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
Given a recurring linked copy with two past occurrences and group-only held singles,
When the declaring module ends its link with `endMode = leave`,
Then the current shared revision does not bypass its lifecycle end, a durable
end proof exists before membership removal, past recurring occurrences remain
visible locally,
no later occurrence shows, and stale/early tasks cannot write after its end.
The removed live-index entry retains durable observer delivery until acknowledged;
the group singles are unchanged and no personal single exists.

### AC: terminal-end-cancels-every-copy
Given a hub with 30 copies,
When the declaring module calls `EndAllLinks`, and the process crashes after 12
copies have ended,
Then a retry with the same request ID finishes the other 18, every copy ends
with `status = canceled` and `endedAt` set, every completion/observer event is
acknowledged, and the live index is empty. Group-only held singles remain visible
and have no live links to cancel.

### AC: hub-delete-refused
Given a hub with one active link,
When anyone deletes the hub,
Then the deletion is refused with `hub_has_copies`; and generic deletion or
editing also refuses before the first link and after the last link ends while
`linkModule` still declares product ownership.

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
When anyone attempts prospective admission or a schedule/scope expansion,
Then the change is refused with `gating_endpoint_missing`, and the declaring
module's observer receives `OnLinkEndpointMissing`. Authorized terminal
cancellation or sealed-single close instead follows AC: suspended-terminal-exit,
with absence/end proofs and acknowledgments, without replacement (A8-m2).

### AC: link-needs-target-consent
Given an actor who is a member of the hub's Space but not of the target Space,
and no consent from a member of the target Space,
When the actor calls `LinkCopy` into the target Space,
Then the call is refused and nothing is written.

### AC: consent-consumed-once
Given a one-use consent,
When `LinkCopy` is called twice with it and the same request ID,
Then one link exists, the second call resolves the stored receipt before
consent/generation checks and returns it, and the consent is consumed once.
After unlink/rejoin, replay of the old command still returns the old link.

### AC: gating-cap-enforced
Given a hub that already has 8 gating copies,
When a ninth gating link is requested,
Then it is refused, and a non-gating link to the same Space is still allowed.

### AC: late-join-seeds-exceptions
Given an occurrence canceled before join and another moved from yesterday into
next week,
When a copy is created or a delayed copy is rebuilt from a checkpoint,
Then both exceptions are present before it is marked current, and the moved
occurrence remains even though its original date is past.

### AC: moved-into-horizon-conflicts
Given a busy occurrence originally outside the conflict horizon but within the
permitted movement range, adjusted into the requested slot,
When a gating check runs,
Then widened candidate reads find it and refuse the conflict.

### AC: catchup-overflow-keeps-small-hub-atomic
Given nine copies each behind fifty exception dates and a plan over its byte bound,
When a small-hub edit is requested,
Then it refuses without a changed hub or copy; resync and retry can prepare a
bounded plan, and no inline copy silently falls back to the queue.

### AC: delivery-and-observer-recovery
Given failures before fan-out finishes, after apply, and after live-index removal,
When the original handlers never run or an observer response is lost and all
Eventarc/Cloud Tasks/DLQ messages expire, then dispatcher startup, infrastructure
recovery or authorized on-call resync invokes canonical replay,
Then every retained phase/cursor resumes without customer activity, acknowledgments
follow real effects, and CM frees the seat or finishes archive once. Repeat with
the first handler never invoked, a repack publication crash and a lost replay
page continuation. Empty/terminal snapshots stop; stale tasks preserve every
authority fence, cap and small-hub transaction rule (A9-B1, G9-B1).

### AC: missing-gate-replacement
Given a suspended hub whose old gating Space is missing,
When authorized retirement is retried and a recreated Space is linked,
Then only the missing generation retires, its notification completes, and the
hub remains suspended until the replacement gate and product binding commit.

### AC: suspended-terminal-exit
Given a suspended small hub with a missing gating endpoint before cancellation,
and a large hub whose non-inline endpoint disappears after close admission,
When the authorized terminal commands run and retry after a crash,
Then exact-generation absence/end proofs replace only impossible copy writes;
the small hub and all surviving copies end atomically, large queued ends finish,
every observer acknowledges and closure completes without a replacement mentor.
Schedule changes/new links remain blocked; a recreated endpoint/new generation
cannot be retired by the old command. A sealed-single close follows the same
absence rule without canceling accepted past timing or copying attendance (A7-B1).

### AC: ambient-growth-terminal-recovery
Given a successfully admitted link and later ordinary growth beyond 300 KiB
of unrelated recurring entries,
When all ordinary writers run under P-LH7,
Then they split storage before any physical aggregate exceeds 256 KiB and
Leave/Archive/compensation can update the relevant bounded pages.
Given instead a valid legacy 300 KiB aggregate encountered after admission,
When an end requests storage recovery,
Then independent repair preserves all
entries in bounded pages, survives a crash before manifest publication and
serializes a concurrent ordinary write. Readers never see partial/double entries.
The original end then retries and completes under its normal proof/acknowledgment
and ten-happening atomicity rules; no unrelated entry is deleted and no small-hub
copy end is queued as a budget workaround (A7-M2).

### AC: history-single-and-brief-agree
Given a held occurrence materialized as a single with attendance and a future
recurring-start edit,
When backend, frontend, reminders and conflicts read either full records or briefs,
Then group readers show/count the single once and preserve attendance;
personal readers receive no single or group suppression, honor link/slot bounds
and expand their recurring copies. Only the new epoch expands prospectively.

### AC: every-repeat-period-at-launch
Given linked daily, weekly, fortnightly, monthly and yearly schedules,
When links, adjustments, history and conflict checks run,
Then each uses its canonical occurrence identity and timezone rules; unknown
stored values refuse rather than silently omitting a busy item.

### AC: later-fold-event-conflicts
Given an existing New York event on 2027-11-07 at 01:30 with offset -05:00
and duration 60 minutes (06:30–07:30 UTC),
When a gating change requests 02:00 local (07:00 UTC),
Then it refuses the overlap; it never moves the existing busy start to the
earlier 05:30 UTC fold instant. Explicit end offsets are preserved too (A3-B3).

### AC: apply-crash-and-single-unlink
Given a stale apply snapshot and a single unlink racing that apply,
When either transaction commits and its process crashes before acknowledgment,
Then transactional current-index checks serialize them; retry returns the
original proof/result and no resumed apply can write after end. No lease or
owner timeout blocks completion (A3-M5, F3-M13).

### AC: scope-expansion-and-promotion
Given a substitute with one accepted future occurrence and a participant's
existing non-gating series copy,
When the substitute accepts a second date and the participant accepts mentoring,
Then each uses a consented `ChangeLinkScope` on its existing generation; only
owned temporary scope is removed on withdrawal, and the regular mentor's
substituted date is hidden and non-busy (A3-M2, F3-M14).

### AC: unchanged-shared-revision-scope-catchup
Given an occurrence-only substitute at shared revision N and scope revision S,
and a later occurrence canceled or moved outside that scope before promotion,
When fresh consent promotes the substitute to permanent series/gating scope
without changing shared revision N,
Then one transaction seeds every newly authorized schedule/exception/clear,
day projection and brief before setting scope and applied scope to S+1. The
canceled occurrence stays absent and the moved occurrence appears only at its
effective time within the accepted boundary. Conflicts or resource overflow
leave scope, stamps, projections, consent and receipt unchanged. A stale task
cannot roll back S+1 or skip its catch-up merely because shared N matches (A8-M1).

### AC: native-incarnation-fences-delivery
Given an admitted link whose old copy and both link ends survive,
When the target Space is deleted and recreated at the same ID before any worker
observes absence, then old delivery, end and cleanup tasks run,
Then the changed native epoch refuses every old cross-Space write. Authorized
retirement records only the old incarnation's end proof/index retirement and
observer intent, even while that old copy remains. A newly consented replacement
link/copy is unchanged by all old tasks. Repeat for hub recreation, archive then
restore between deliveries, and missing/corrupt epochs: neither restore nor
matching shared/scope stamps revives old authority. Trusted enrollment supplies
fresh native evidence before new admission; title edits and no-op native status
changes preserve valid current authority (A8-B1).

### AC: native-incarnation-direct-read
Given a root recreated at the same ID before any worker observes absence,
with old copy shared/private fields, day exceptions, recurring briefs, entry
pages/manifests and group history still present,
When a newly admitted principal without original-history authority directly
gets/lists/collection-group queries those raw paths through the Firestore emulator,
Then every matching rule denies stale/mixed/unproven documents, including when
malformed userIDs/spaceIDs would match document-listed/shared-user grants.
Repeat for missing/corrupt publication proof and archive/restore races with
backend reads/publication; no mixed aggregate is relabeled wholesale. Test both
server-only fallback and positive current-incarnation publications. Original
natively authorized history readers, including the original personal owner,
retain their permitted history through the read port across valid lifecycle
continuity; that read never reactivates old links or copies held singles to a
personal Space. Concurrent lifecycle change cannot publish against a stale
proof. Feature activation refuses until P-LH9 and all grant/read-path tests pass
(O9-B1).

### AC: declaration-native-epoch
Given a trusted DeclareLinkedHub call, including an atomic CM group declaration,
When the native hub epoch is missing/corrupt or its status changes concurrently,
Then declaration refuses or transactionally retries without a partial group,
hub, header or receipt. Successful header and receipt bind the same active native
hubSpaceEpoch observed in the declaration transaction (G9-m1).

### AC: completed-scope-history
Given a substitute accepted A and B without series access,
When A completes, then B completes and the last live scope ends,
Then both accepted past projections remain in the personal calendar without
held singles, attendance or group suppression. Promotion to permanent mentor
from time T exposes the series only from T, not earlier unaccepted dates (A4-M2).

### AC: same-hub-overlap-refused
Given Tuesday and Wednesday occurrences of one hub and no unrelated busy item,
When Wednesday is moved onto Tuesday, or a proposed series has overlapping slots,
Then conflict preflight refuses unchanged; it excludes only the occurrence's own
replaced projection (A4-M3).

### AC: terminal-cancel-inline-and-race
Given a hub with 9 copies and a concurrent shared edit,
When EndAllLinks executes with the expected revision,
Then one revision/barrier plan wins and the other retries/refuses stale;
cancellation increments revision once and all 9 copy end proofs commit with
the hub. No per-copy queue fallback is allowed; observer acknowledgment may
finish asynchronously (A4-M4).

### AC: first-substitute-link-atomic
Given an outside substitute with no link and an owned preparation later refused,
When the first occurrence adjustment is accepted or preparation is compensated,
Then first-link scope/gate, adjustment and mentor exclusion commit atomically;
owned-new-copy discard leaves no calendar projection, while adopted participant
scope compensation preserves that participant's copy/history (F4-M2).
With nine pre-existing copies, include the first substitute in the resulting
ten-copy set: hub, actor/new substitute and gating copies stay inline, other
copies queue, and the unique required inline union never exceeds ten happenings
(F5-M5).

### AC: per-link-index-isolation
Given a 500-link hub with several bounded occurrence-scoped links,
When independent applies/ends run concurrently,
Then each uses its own current link document and retires without writing a
hub-wide entry map/counter; overflow size plans refuse before mutation. Shared
admission/barrier and founder inline/cap checks still hold (F4-M3).

### AC: held-record-generic-writes-refused
Given a module-owned held single in a Space outside CM policy,
When any generic text, schedule, participant, delete or financial mutation path
targets it,
Then it refuses through its linkModule ownership guard; only explicit module
held-record correction authority can modify attendance/history (F4-M5).

### AC: intent-trigger-does-not-loop
Given a committed delivery intent and its progress/acknowledgment updates,
When Firestore events are dispatched,
Then only creation of the intent document invokes primary dispatch; independent
repair still discovers unfinished work after any lost event (F4-m4).

### AC: schedule-edit-resolves-future-exceptions
Given an unresolved moved or substituted occurrence whose effective date is
future but original date precedes the proposed new start,
When a prospective cadence/weekday/start edit is requested,
Then it refuses until explicit resolution and any new substitute consent/gating
checks finish; the epoch advances once and held singles remain unchanged (A3-M4).

### AC: single-hub-completes-without-personal-history-record
Given an accepted single hub whose scheduled end has passed and 9 live copies,
When explicit module completion runs and repeats after a response loss,
Then one group-only held single owns actual timing/attendance, group readers
suppress the source, all nine scheduled copies end atomically without cancellation,
and replay returns that result. Personal readers retain scheduled history with
no attendance/single/suppression. With ten copies, actor/gating ends commit inline
and durable repair finishes the others without changing membership (F5-M2).

### AC: creation-proof-before-bypass
Given an actor outside the target Space and no pre-existing link,
When first `LinkCopy` presents valid consumed/expired/forged consent,
Then only current valid one-use admission allows the creation worker's bypass;
copy, both link ends and receipt commit together or nothing commits. Existing-link
applies still require the current header/barrier and two-ended proof (F5-m2).

### AC: reasoned-end-and-atomic-retirement
Given compensation, archive and unexpected endpoint-loss commands for different
generations, and an active apply racing a bulk-end barrier,
When end notifications repeat and index retirement crashes before acknowledgment,
Then completion/intent/index retirement were one transaction, apply rechecks the
header, and consumers recover only the originating operation's effects. Missing
non-gating retirement never touches a replacement generation or implies a
gating suspension (A5-M1, F5-m3, F5-m4).

### AC: committed-delivery-during-module-pause
Given a stage-1 command committed before its declaring module pauses new work,
When queued projection/end work runs before module resume,
Then current generation/header/receipt proofs allow committed deliveries to
converge without new command admission or human/system-role reauthorization.
Observer effects remain pending if the module cannot acknowledge; resume
replays those effects once, and delivery/infrastructure alarms remain enabled
(A6-M3, F6-M2).

### AC: single-close-reuses-capture-time
Given successful single-hub capture and a crash before its bulk close,
When close retries at a later time,
Then all selected links use the capture transaction's persisted `endAt` and
the original completion command; no retry moves the boundary or copies group
attendance/history into a personal Space (F6-m5).

## Open Questions

Each item is a pending decision with options, consequences and a recommended
default. Every new design detail above belongs to these proposed defaults;
only the founder rows and quoted inline limit are approved.

### Decision: native-space-incarnation
- Options: (a) bind admission and every cross-Space write to Core's native hub
  and target `LifecycleEpoch`, retiring obsolete links without writing into a
  replacement; (b) rely on Space IDs, link generations and surviving link ends.
- Consequences: (a) requires P-LH8 transaction evidence for every linked Space
  type and P-LH5 reader changes. Archive/restore invalidates prior delivery
  authority and needs retirement plus fresh consent/admission to relink; legacy
  missing/corrupt epochs block until trusted native enrollment/repair. Old-copy
  survival cannot authorize new information or replacement cleanup. Terminal
  closure uses explicit absence/epoch-mismatch proofs and still awaits observer
  acknowledgment. (b) permits old writes after recreation or archive/restore
  even when no worker observed absence. Neither changes group-only held history.
- Recommended default: (a), reuse native epochs, never invent another Space
  generation source; preserve the terminal-only exception and existing caps
  (A8-B1, A8-m2).
- Requires product-owner approval.

### Decision: native-incarnation-read-boundary
- Options: (a) native epoch/read-scope publication proof for raw projections,
  with backend-only access to stale/mixed/unproven documents and a native
  original-history read port; (b) require a native quarantine/purge protocol
  proving all old subtrees inaccessible before publishing replacement membership.
- Consequences: (a) needs P-LH9 across rules, native authority, every calendar
  projection/writer and all readers. Original authorized history stays readable;
  current membership at a reused ID alone grants no old-history authority.
  Mixed aggregates cannot be raw-read or blindly restamped. (b) needs complete
  provider-wide publication fencing and history retention/relocation before
  recreation; an asynchronous cleanup after membership publication is unsafe.
  Neither option introduces a new business entitlement or deletes original history.
- Recommended default: (a), same-session native proof and bounded publication within all existing
  read/write/document/request/index-byte caps,
  explicit unavailable status if authoritative history proof is missing; gate
  launch on provider support and overlapping-grant/direct-read/emulator evidence.
  Native epoch write fences and client hiding alone are insufficient (O9-B1).
- Requires product-owner approval.

### Decision: committed-delivery-boundary
- Options: (a) allow delivery of previously committed commands while a declaring
  module pauses new commands; (b) add a module execution-policy check inside
  every delivery transaction and preserve pending work until resume.
- Consequences: (a) keeps calendars converging under current two-ended
  link/header/generation proof, even while CM lacks its system role. Module
  observer effects/acknowledgments may lag until resume; intent remains durable.
  It authorizes no new command, link or consent. (b) also freezes committed
  calendar changes and needs an execution gate distinct from reauthorizing the
  original human, including pause-aware repair/alarms.
- Recommended default: (a), matching CM Decision: system-pause-control;
  retain Calendarius delivery/failure alarms and receipt attribution while
  the module rejects new commands before effects (A6-M3, F6-M2).
- Requires product-owner approval.

### Decision: single-hub-completion
- Options: (a) one meeting per prospective single hub, explicit group-only
  held capture plus non-canceling end of scheduled links; (b) retain live links
  indefinitely and store attendance in a separate product-only record.
- Consequences: (a) adds `CompleteSingleHub`, immutable source identity,
  group-source suppression and P-LH5/P-LH6 readers/indexes. Completion after
  effective scheduled end fixes `endAt` in the capture transaction's receipt;
  close/replay reuse it rather than taking a later timestamp (F6-m5). This
  preserves the accepted personal schedule without
  attendance/history-single delivery. A revision-fenced completion barrier and
  resumable end proofs free live capacity without removing membership; the
  founder's inline threshold still applies. (b) grows live work and leaves
  calendar history/attendance split. Neither option copies held singles to
  personal Spaces or changes the founder's recurring-history decision.
- Recommended default: (a), caller-transaction capture/workflow and admission
  seal, then independently repaired bulk close under the same command. Small
  hubs close hub plus all copies atomically; history creation is in the earlier
  group-only transaction, keeping that close within ten happenings. Large hubs
  persist remaining end intents; no elapsed-time inference (F5-M2).
- Requires product-owner approval.

### Decision: copy-index-layout
- Options: (a) small admission/barrier header plus one server-only document per
  live link; (b) keep all 500 entries and their scopes in one document.
- Consequences: (a) adds bounded live-set reads but isolates unrelated apply/end
  writes; admission/gating expansion still serializes through the header.
  Retirement never rewrites a hub-wide map/counter. (b) couples every end/apply
  to one document and can exceed byte limits as scoped entries grow.
- Recommended default: (a), 16 KiB header, 64 KiB per-link records, 256-byte
  occurrence keys, existing 50-key scope-set limits, 501-row overflow probe and
  queue-wide max concurrent dispatches 20. All plans still obey complete
  serialized transaction preflight, the approved 500-live-link cap, the founder's
  ten-happening inline limit and the derived eight-gate cap (A6-m2);
  queue concurrency is a resource bound, never a substitute for transaction
  fencing (F4-M3).
- Requires product-owner approval.

### Decision: durable-delivery
- Options: (a) mutation-atomic retained intents, creation-only Eventarc dispatch,
  existing delaying providers and the canonical Event-driven recovery contract;
  (b) after-commit enqueue with only later user-action/on-read repair;
  (c) enqueue in the transaction and infer abortion from attempts.
- Consequences: (a) needs P-LH2/P-LH4 failure/DLQ collection, startup and explicit
  infrastructure-recovery hooks, bounded replay and an on-call resync runbook.
  It recovers never-run work after transport expiry without a customer read.
  Total transport loss still needs a recovery event or on-call action; no
  unconditional five-minute recovery SLA is claimed. (b) can strand committed
  work indefinitely without a user; (c) can lose changes/notifications.
- Recommended default: (a), canonical 100-record replay pages, work-bound
  retries/deadlines and conditional overdue targets; durable acknowledgment is
  the only completion evidence. Supersedes the incompatible Scheduler/periodic
  discovery recommendation (F3-M12, A9-B1, G9-B1); no idle heartbeat or daily
  re-alert loop. Binding A.5 is unchanged.
- Requires product-owner approval.

### Decision: lifecycle-completion
- Options: (a) committed lifecycle versions, transactional index/generation/scope
  checks and end proofs,
  durable completion receipts and acknowledged observers, with module ownership
  protected even at zero links; (b) infer end from shared revision/index absence.
- Consequences: (a) makes Leave and archive await proof, prevents stale writes
  and needs lifecycle records plus per-link document contention on each apply; (b) can
  leave propagation live after leave
  and expose unlinked/archived product hubs to generic mutations.
- Recommended default: (a), no apply leases; single unlink is one synchronous
  transaction. Bulk terminal cancellation follows the approved ten-happening
  inline rule, increments shared revision once and advances lifecycle versions
  separately; only large hubs queue remaining ends (A4-M4). Bulk completion is
  resumable through proofs/acknowledgments (A3-M5, F3-M13). Only the module
  may release ownership/delete an
  empty hub after all pending work is complete, retaining history tombstones.
  End-proof/observer-intent/index retirement is one transaction. Events bind
  command/module-operation, semantic reason and original link/membership
  generations, so consumers route compensation, transfer, archive, substitute,
  single completion and unexpected loss separately. The header barrier supplies
  effective bulk-ending state and every apply reads it transactionally
  (A5-M1, F5-m3, F5-m4). Single completion uses the non-canceling policy in
  Decision: single-hub-completion, not terminal cancellation.
- Requires product-owner approval.

### Decision: replay-and-lifetime-storage
- Options: (a) separate per-target generations, per-command receipts and paged
  history/checkpoints, with an explicit 30-day replay window after completion;
  (b) retain every receipt forever; (c) evict after twenty commands.
- Consequences: (a) bounds individual documents and replay storage rate, not
  lifetime history volume. Pending commands/deliveries never expire; completed
  receipts may expire after 30 days. External callers use a server-issued token
  with signed issue time and 30-day admission expiry. Trusted module calls may
  use a deterministic ID derived from a durable operation and step instead:
  composition supplies a non-DTO admission proof binding module, operation,
  step, payload fingerprint and server-recorded operation acceptance time.
  The CM operation must itself have been admitted within 30 days; its pending
  record preserves admission for still-unexecuted steps until terminal, so a
  long recovery is possible. First-seen calls from a terminal/expired operation
  refuse. Resolve an accepted downstream receipt first even after admission
  expiry; absent a retained receipt/proof, refuse `request_expired` rather than
  execute again. Pending commands remain resolvable indefinitely, completed
  receipts for at least 30 days after completion (F3-M11).
  Target counters stay durable in separate records (quota and paged tooling),
  and history singles remain until an explicit future retention policy. (b)
  costs unlimited audit storage; (c) cannot promise replay of older requests.
- Recommended default: (a), max 100 new commands per hub per hour and 64 KiB
  per receipt, with backpressure at quota; fingerprint mismatch always refuses.
  External requests first seen after expiry cannot execute, and a fresh token
  cannot
  reuse an old command identity. CM operations keep their accepted downstream
  receipts until their own completion, even if recovery takes over 30 days.
- Requires product-owner approval.

### Decision: exception-catchup-budget
- Options: (a) complete paged checkpoints plus at most 50 pending exception
  dates, acknowledgment/compaction barriers and explicit transaction preflight;
  (b) prune past dates and assume ten happenings fit.
- Consequences: (a) seeds late joins, survives delayed delivery and moved dates,
  but over-budget changes refuse pending catch-up/compaction. The proposed
  preflight caps are 480 writes, 5,000 reads, 256 KiB per written document and
  8 MiB request/index bytes, validated before launch. (b) loses exceptions
  and can exceed platform limits. Lifetime snapshots are paged; a rebuild may
  need bounded preparation before an atomic link activation or small-hub edit.
- Recommended default: (a); preserve the founder's ten-happening atomicity,
  never queue small-hub writes as an overflow workaround. Ambient aggregate
  growth uses Decision: ambient-storage-recovery and P-LH7 rather than ordinary
  projection resync (A7-M2).
- Requires product-owner approval.

### Decision: temporal-history-delivery
- Options: (a) explicit held-capture command, group-only source-keyed singles
  and group-day suppression, with an edit barrier and one temporal read contract;
  (b) keep group-only singles but let each reader infer deduplication.
- Consequences: (a) needs P-LH5 and idempotent capture/suppression, but no personal
  history-single delivery or end-after-history barrier. Personal calendars retain
  recurring copies and local paged schedule epochs to preserve past windows;
  group history survives archive. Membership windows use
  adjusted starts, fortnightly cadence anchors to series start and invalid
  monthly/yearly dates are skipped. (b) risks group duplicates or dropped history.
  Neither option reopens group-only held singles or all-repeat-period launch.
- Recommended default: (a); module-authorized explicit held capture, no automatic
  elapsed-occurrence inference, and materialization before an edit (A3-M1, F3-M9).
- Requires product-owner approval.

### Decision: future-exception-edits
- Options: (a) advance epoch on prospective schedule/start/slot/cadence/zone
  changes and require explicit resolution of future exceptions/substitutions;
  (b) automatically rebase them; (c) silently discard them.
- Consequences: (a) may block an edit until exceptions are withdrawn or
  re-confirmed against named new-epoch occurrences with new substitute consent
  and conflict checks. Moved-in future exceptions are included even if their
  original dates precede the new start. Historical keys/singles stay immutable.
  (b) can change accepted meeting identity; (c) loses cancellations and bookings.
- Recommended default: (a), durable resolution/tombstones and a complete-set
  revision check at commit; never silently infer applicability (A3-M4).
- Requires product-owner approval.

### Decision: hub-ownership-commands
- Options: (a) transaction-taking module-authorized declare/release/delete-empty
  commands with receipt-first replay; (b) let products write link metadata directly.
- Consequences: (a) supports atomic product-record/hub creation and checked
  retirement while preserving source tombstones; (b) bypasses generic ownership,
  retry, privacy and pending-work guards.
- Recommended default: (a), including declaration, release, scope and held-capture
  calls in the idempotency/authorizer contract (F3-M8). First-copy writes use
  the dedicated creation worker's current receipt/target-consent proof before
  the membership bypass, creating both link ends in the same transaction;
  existing-copy writes retain the two-ended proof (F5-m2).
- Requires product-owner approval.

### Decision: link-scope-transitions
- Options: (a) consented same-generation scope/gating changes with scope revision
  fencing; (b) end and re-create a link for every substitution/promotion.
- Consequences: (a) preserves an existing participant's copy and handles multiple
  substitute dates, but adds index/copy scope fields and explicit public
  occurrence-participant projection. First links take explicit scope and compose
  in the adjustment transaction. Mentor preparation is an actual live consented
  projection, not a reservation; pre-cutover owned-new-copy compensation uses
  `discard-preparation`, deleting its projection with proof/retained receipt
  but never an adopted participant copy (F4-M2). Restrict each live occurrence set to 50 keys;
  refuse overflow. Regular-mentor exclusion removes that date from calendar,
  reminders and busy state. Preserve completed accepted occurrences and past
  exclusions in bounded, effective-dated local scope history (50 versions/page
  within byte/preflight limits). Promotion/expansion starts at explicit
  acceptance or a later consented boundary and never widens earlier visibility
  (A4-M2). This needs P-LH5/P-LH6 readers/indexes and history catch-up before
  last-scope end. (b) loses unrelated participation/history windows
  or conflicts with one-live-link-per-target. Both obey the approved caps.
  In (a), currency requires both shared and scope revisions: expansion/promotion
  atomically seeds newly authorized schedule/exception/clear/day/brief state,
  consumes fresh consent and updates scopes/stamps/receipt only after conflict
  and whole-plan resource checks. Matching shared revision is insufficient;
  overflow refuses unchanged rather than partly applying scope (A8-M1).
- Recommended default: (a), atomic adjustment/gating activation, fresh consent
  for expansion/promotion and owned-scope-only compensation (A3-M2, F3-M14).
- Requires product-owner approval.

### Decision: suspended-terminal-exit
- Options: (a) allow authorized terminal cancellation or sealed-single close on
  suspended hubs using exact-generation absence proofs; (b) require a replacement
  mentor gate even to close the hub.
- Consequences: (a) needs reason/operation-bound absence retirement at
  terminal admission and during queued closure, plus all normal end proofs and
  observer acknowledgments. It preserves suspension/admission barriers, guards
  replacement generations and never infers held attendance. Schedule changes,
  new links and scope expansion remain blocked. (b) can strand Archive and
  nontransferable goal-pair offboarding indefinitely when no replacement exists.
- Recommended default: (a), terminal-only preflight exception to suspension and
  availability/conflict checks, preserving authority, revisions, resource limits
  and the founder's small-hub atomicity rule (A7-B1).
- Requires product-owner approval.

### Decision: ambient-storage-recovery
- Options: (a) bounded calendar aggregate pages/entry records for every writer,
  with independent resumable storage-only repacking of oversized legacy maps;
  (b) retain one growing module/day map and require ordinary resync before end;
  (c) raise only the terminal document budget.
- Consequences: (a) needs P-LH7 published reader/storage contracts, indexing,
  writer fencing, complete-generation publication and canonical event/recovery
  replay of retained repack intents. Repair may delay closure
  but preserves every unrelated entry and changes no schedule or link lifecycle.
  Legacy preimages may exceed the safety margin; staging pages and the smaller
  published result must fit, as must actual platform request/index costs.
  (b) cannot shrink unrelated content; (c) postpones failure to the platform ceiling.
- Recommended default: (a), 256 KiB maximum new/rewritten aggregate, storage-only
  preparation before retrying the original atomic end; no unrelated-data deletion
  or small-hub queue fallback. Gate launch on all-writer/reader enforcement and
  verified post-admission 300 KiB recovery (A7-M2).
- Requires product-owner approval.

### Decision: missing-gating-retirement
- Options: (a) authorized, generation-fenced absence retirement plus retained
  scheduling suspension until a replacement gate and product binding commit,
  with terminal closure under Decision: suspended-terminal-exit; (b) keep the
  missing link forever; (c) silently downgrade it to non-gating.
- Consequences: (a) provides resumable recovery into a recreated Space and
  durable observer completion; (b) blocks replacement; (c) bypasses conflicts.
- Recommended default: (a), with fresh replacement consent and no stale-generation
  cleanup of the replacement. Terminal closure requires no replacement and keeps
  its admission barrier (A7-B1).
- Requires product-owner approval.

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

### Decision: conflict horizon
- Options: (a) 12-week checks with a 200-row single/booked candidate limit per
  gating Space and fail-closed overflow; (b) 8-week checks with the same bound;
  (c) 26-week/unbounded candidate reads. For distinct same-hub occurrences,
  refuse overlap or explicitly permit it as a separate product policy.
- Consequences: longer horizons read more days; a busy calendar over the
  candidate cap may refuse a valid change. Query row 201 detects overflow and
  refuses `conflict_check_too_large` before mutation (F4-m8). Beyond-horizon
  conflicts are unchecked. Ordinary calendar writers do not run this linked
  guard, so a later ordinary booking can overlap a gating copy even inside the
  horizon (F4-m7). Refusing distinct same-hub overlaps catches one-off moves
  onto unchanged sessions and overlapping proposed slots (A4-M3); permitting
  them would allow the mentor to be double-booked by one hub.
- Recommended default: (a), with same-hub overlap refusal, exact-occurrence-only
  replacement exclusion and the full whole-transaction preflight limits.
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

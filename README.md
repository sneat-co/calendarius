# Calendarius

**Calendarius** is the time-and-place backbone of the [Sneat](https://sneat.app)
ecosystem: one recurrence engine, one *happening*/slot timing model, and one
calendar surface that other Sneat modules (Debtus, Eventus, Assetus, Listus, …)
schedule through instead of each re-inventing dates, recurrence and reminders.

A *happening* is a single or recurring calendar entity made of *slots* (timing +
location + participants), with per-date adjustments and cancellations, persisted
as a space module at `/spaces/{spaceID}/ext/calendarius/happenings/{happeningID}`.

## Layout

```
backend/                       # Go module: github.com/sneat-co/calendarius/backend
  const4calendarius/           # extension id, collection names
  dbo4calendarius/             # persisted models (happenings, slots, days, prices)
  dto4calendarius/             # API request/response DTOs
  dal4calendarius/             # dalgo data-access helpers
  facade4calendarius/          # use-case logic (create/cancel/adjust/… happenings)
  api4calendarius/             # HTTP handlers
  delays4calendarius/          # deferred-task (delays) handlers
  calendariusext/              # Extension() entrypoint registered by a host
  cmd/calendariusd/            # standalone scaffold service (health only)
  internal/health/             # health-check handler
frontend/                      # Nx implementation workspace
  libs/extensions/calendarius/runtime/ # @sneat/extension-calendarius
  libs/extensions/calendarius/ui/      # @sneat/extension-calendarius-ui
```

The public contract is owned independently by
[`ext-calendarius`](../ext-calendarius) for both backend and frontend consumers.
`facade4calendarius.NewRecurringFacade` implements its recurring-happenings
backend contract without exposing Calendarius DBOs. This repository owns the
implementation: the host-facing runtime and the reusable UI package.

## Frontend

```sh
cd frontend
pnpm install
pnpm nx run-many -t lint build
```

Host apps call `provideCalendarius()` and mount `calendariusRoutes` from
`@sneat/extension-calendarius`. Extension libraries use the contract or the
explicitly reusable `@sneat/extension-calendarius-ui` package; they do not import
the runtime.

## Backend

```sh
cd backend
go build ./...
go test ./...
```

The extension is consumed by a host (e.g. `sneat-go-backend`) which imports
`calendariusext.Extension()` and registers it. The standalone `calendariusd`
command is a scaffold that exposes only `/health`.

## History

Extracted from `sneat-go-backend/pkg/extensions/calendarius` — see
[`MIGRATION-PLAN.md`](MIGRATION-PLAN.md).

## Standards

This is a **Sneat extension** — build it against the shared platform standards:

- **[Sneat extension standards](https://github.com/sneat-co/sneat-libs/blob/main/docs/extension-standards/README.md)** — backend wiring, frontend apps, and UX conventions.
- **[Frontend UX standards](https://github.com/sneat-co/sneat-specs/blob/main/standards/frontend-ux/README.md)** — cards, buttons, lists, page layout, forms, modals, and loading/empty/error states.
- **[Screen flows & the UI component checklist](https://github.com/sneat-co/sneat-specs/blob/main/standards/frontend-ux/flows.md)** — read **before** building any form, page, or wizard: it covers how screens connect (entry → action → exit) so they don't end up orphaned.

## Funnel channels

Runtime user-flow hand-offs this product takes part in — how it feeds, and is
fed by, the rest of the Sneat ecosystem. Canonical map (all products, chains
and statuses): [backstage `docs/architecture/funnel-map.md`](https://github.com/sneat-co/backstage/blob/main/docs/architecture/funnel-map.md); [the record format](https://github.com/sneat-co/backstage/blob/main/docs/standards/funnel-channels-format.md).

These are **not** spec dependencies — see this product's backstage Idea doc
(`Related Ideas`) for those. Rows are verbatim excerpts of the canonical map;
edit them there, not here.

### Outbound

| ID | Source | Target | Channel | Trigger | Payload | Acquisition role | Status | Evidence |
|---|---|---|---|---|---|---|---|---|
| FC-calendarius-budgetus-01 | calendarius | budgetus | priced-happening-to-budget-line | User puts a price on a happening | Budget line (dated amount) | retains:sneat-app — budgeter | building | [budgetus `budget-projection`](https://github.com/sneat-co/budgetus/blob/main/spec/features/budget-projection/README.md) `Implementing`; PR #41 and #44 merged; host wiring code-complete in open `sneat-apps` PR #3503 — **see note B1** |

### Inbound

| ID | Source | Target | Channel | Trigger | Payload | Acquisition role | Status | Evidence |
|---|---|---|---|---|---|---|---|---|
| FC-school-portal-calendarius-01 | school-portal | calendarius | enrollment-to-family-calendar | Parent enrols a student in a class | Cross-space calendar projection of the timetable | acquires:sneat-app — parent | planned | [ADR 0021 §4](https://github.com/sneat-co/backstage/blob/main/docs/decisions/0021-ecosystem-funnel-doctrine-standalone-products-bridge-to-sneat-app.md) anchor bridge; capability not built |
| FC-gametable-calendarius-01 | gametable | calendarius | session-on-personal-calendar | Player takes a seat at a session | Cross-space calendar projection | acquires:sneat-app — player | planned | ADR 0021 §4 names venues as a consumer; capability not built |
| FC-communitycentrum-calendarius-01 | communitycentrum | calendarius | activity-to-personal-calendar | Resident signs up for a centre activity | Cross-space calendar projection | acquires:sneat-app — attendee | planned | ADR 0021 §4 names activity centres as a consumer; capability not built |
| FC-sneat-club-calendarius-01 | sneat-club | calendarius | fixture-to-family-calendar | Coach rosters a player to a fixture | Cross-space calendar projection | acquires:sneat-app — guardian | planned | ADR 0021 §4 names clubs as a consumer; capability not built |
| FC-togethered-calendarius-01 | togethered | calendarius | spot-day-to-calendar | Someone posts an intent for a spot-day | Happening on the participant's calendar | acquires:sneat-app — spot regular | planned | [`togethered` idea](https://github.com/sneat-co/backstage/blob/main/spec/ideas/togethered.md) lists it under "Aspirational (not built)" |
| FC-renewon-calendarius-01 | renewon | calendarius | consented-save-dates | User approves a discovered renewal | Renewal/expiry date as a happening | acquires:sneat-app — renewer | planned | [`renewon` idea](https://github.com/sneat-co/backstage/blob/main/spec/ideas/renewon.md) consented-save routing; repo is a scaffold |

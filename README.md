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

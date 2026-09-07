# Calendarius

The calendar module (happenings, slots, scheduling).

## Selected financial agreement implementation plan

An authorized member selects one catalog price for one enrollment. Calendarius
resolves and snapshots that option, derives exact money allocations from share
weights, and atomically saves the agreement, immutable revision, operation
receipt, and narrow reporting grant. A reporting Space sees only its authorized
side. Each contractual party confirms the same terms revision before the deal
becomes confirmed. Corrections remain auditable and effective-dated replacement
terms may not overlap.

1. Persist Calendarius-owned DBOs below the owner Space with explicit Firestore
   tags, nested revisions and operation receipts, plus ID-only reporting grants.
2. Save through one DALgo transaction after actor authority, source price,
   referenced-party, CAS/replay, allocation and effective-range validation.
3. Confirm or revoke only for an authorized party and exact terms revision.
   Externally recorded deals remain local and never fabricate acceptance.
4. Expose bounded agreement, history and narrow cross-Space source-detail reads,
   rechecking reporting-Space membership on every page.
5. Project payer shares as expenses and receiver shares as income using one
   owner-issued charge identity/time basis; exclude internal Space movement.

The module's persisted extension id is `calendarius` (see `const4calendarius/module_id.go`),
so its data lives under `/spaces/{spaceID}/ext/calendarius/...`.

## Why `calendarius`?

The name follows the Sneat house style: an English root plus a Latinate suffix that ends in `-us`
(the "us / we" family pun). `calendarius` keeps the descriptive **calendar** root and matches the
existing `-ius` coinages **yardius** (Yard → Yardius) and **companius** (Company → Companius).

The two previous names were retired because each broke the convention:

- `calendarium` (Go backend) — grammatically fine Latin, but the lone `-ium`/`-m` outlier in the
  ecosystem; it does not end in `-us`.
- `schedulus` (Angular frontend) — ends in `-us`, but loses the *calendar* root.

Brand: [calendarius.app](https://calendarius.app). See
`backstage/marketing/brand-strategy/module-naming-and-domains.md` for the full naming rationale.

# calendarius backend extraction plan

Extract the `calendarius` extension from `sneat-go-backend` into this repo
(`github.com/sneat-co/calendarius/backend`), mirroring the listus extraction.

## Scope

**In scope (now):** the self-contained calendarius backend extension packages.
**Deferred:** the frontend (`schedulus`) — it lives in `sneat-libs` and is mid
package-rename refactor; it will be extracted here once that settles.

## Source

`sneat-go-backend/pkg/extensions/calendarius/` containing:
`const4calendarius`, `dbo4calendarius`, `dto4calendarius`, `dal4calendarius`,
`facade4calendarius`, `api4calendarius`, `delays4calendarius`, and `module.go`
(exports `Extension()`).

## Dependencies (clean)
- `github.com/sneat-co/sneat-go-core` (extension, facade, apicore, coretypes, dbmodels, validate)
- `github.com/sneat-co/sneat-core-modules/*` (spaceus, linkage, contactus)
- `github.com/dal-go/dalgo`, `github.com/strongo/*`
- **No** dependency on `sneat-go-backend` (other extensions) or `sneat-go`.

## Target layout

```
calendarius/backend/
  go.mod                       # module github.com/sneat-co/calendarius/backend
  const4calendarius/ dbo4calendarius/ dto4calendarius/ dal4calendarius/
  facade4calendarius/ api4calendarius/ delays4calendarius/
  calendariusext/module.go     # Extension() entrypoint (renamed from module.go)
  cmd/calendariusd/ internal/health/   # scaffold
```

New import paths become `github.com/sneat-co/calendarius/backend/<pkg>`.

## Steps

1. Copy the packages into this repo at the layout above.
2. Set up `go.mod` (requires for sneat-go-core, sneat-core-modules, dalgo,
   strongo at the versions sneat-go-backend pins).
3. Fix internal imports (`sneat-go-backend/pkg/extensions/calendarius/...` ->
   `calendarius/backend/...`); rename `module.go` package to `calendariusext`.
4. `go build ./... && go test ./...` in this repo until green.
5. In `sneat-go-backend`: delete `pkg/extensions/calendarius/`, add a require on
   `github.com/sneat-co/calendarius/backend`, and update
   `pkg/extensions/standard_extensions.go` to import `calendariusext.Extension()`
   from the new module (least-churn: keep registering it from sneat-go-backend).
   Add a local `replace` to the sibling calendarius checkout for dev.
6. `go build ./... && go test ./...` green in `sneat-go-backend` and `sneat-go`.

## Verification
- `go build ./... && go test ./...` green in calendarius, sneat-go-backend, sneat-go.
- No remaining references to `sneat-go-backend/pkg/extensions/calendarius`.

## Notes / decisions
- **Registration ownership:** keep sneat-go-backend registering calendarius
  (step 5) for minimal churn.
- Do not commit/push automatically — leave changes for review.

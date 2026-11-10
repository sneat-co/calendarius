---
format: https://specscore.md/plan-specification
status: Draft
---

# Plan: Calendarius validation prerequisites

**Status:** Draft
**Source:** none
**Date:** 2026-11-10
**Owner:** Sol
**Supersedes:** —

## Summary

Restore the existing validation contract before integrating peer-groups work. This is a source-less maintenance prerequisite authorized by the private `calendarius-quality-prerequisite.md` brief, not approval or delivery of the pending product specifications/plans. Independent plan review precedes a separate Gemini implementation author; independent code review follows implementation. Sol does not approve this plan. No Claude/Fable reviewers. The dispatcher owns reviewer selection and dispatch.

## Evidence and dependencies

- The exact WB receipt `gs10-integration-calendarius.out` refused integration at `b4292bd328a933293736c93bd99e98c15161db34`: missing `@nx/eslint:lint` and `@nx/vitest:test`; Astro rejected native Node `22.23.2` because it requires `>=22.23.4`. Nothing was pushed. Frozen installs, frontend build, and Go vet/test/build passed; frontend/landings typecheck and landings lint/test had no scripts. Those omissions are not new successes.
- This authoring checkout is `cm-calendarius-quality`, base `715a1d9b25fc6c5c6b4630332ac412236e46c6f9`. `git diff b4292bd328a933293736c93bd99e98c15161db34 HEAD -- frontend/nx.json frontend/package.json frontend/pnpm-lock.yaml frontend/libs/extensions/calendarius/runtime/project.json frontend/libs/extensions/calendarius/ui/project.json landings/package.json landings/pnpm-lock.yaml` is empty. The same paths are unchanged by the failed integration merge relative to its first parent: the validation defects predate that lane.
- Read-only installed evidence: `/home/ai/projects/.worktrees/cm-peer-groups/github.com/sneat-co/calendarius/frontend/node_modules/@nx/{eslint,vitest}` are `24.0.5`, both with empty `executors.json`. Their bundled `dist/src/migrations/update-24-0-0/remove-deprecated-executors.md` prescribes inference, not renamed executors. ESLint's `dist/src/plugins/plugin.js` emits `eslint .` with project cwd. Vitest's `dist/src/plugins/plugin.{js,d.ts}` supports `testTargetName` and `testMode: 'run'`, emitting `vitest run` with project cwd. Do not execute generators against or modify that dependency tree.
- Existing `nx.json` already registers `@nx/eslint/plugin` as `lint` and `@nx/vitest` as `vite:test`. Both libraries have ESLint and Vite configs. Preserve all 7 runtime and 62 UI unit spec files, their setup/Angular isolation and existing coverage thresholds/reporters. The two live Playwright specs are separate and remain unchanged.
- `.github/workflows/ci.yml` uses shared Nx CI with `targets: "lint build"` and `nx run-many -t test --projects=ext-calendarius-runtime,ext-calendarius-ui` for coverage (aggregate minimum 25%). Go CI requires 100% statement coverage. Deploy/publish workflows remain untouched and must not be invoked.
- Existing runtime policy/provider: local inspection of `sneat-co/cicd`'s `nx-ci.yml`, `cf-deploy.yml`, and `actions/setup-pnpm-node/action.yml` shows `node-version` default `"22"` supplied to `actions/setup-node@v6`. Local pnpm `10.31.0` implements command-scoped `--use-node-version` and downloads official releases from `https://nodejs.org/download/release/` into `$PNPM_HOME/nodejs/<version>`. Use an exact compatible Node 22 patch locally; no shared workflow edit is needed. Frontend already declares `pnpm@12.18.0`; preserve that selection and all locks.

## File scope and approach

| Implementation file | Minimal change |
| --- | --- |
| `frontend/nx.json` | Keep ESLint inference; set Vitest `testTargetName: "test"`, `testMode: "run"`. Remove obsolete executor-keyed defaults only after replacing their applicable cache/input contract with inferred settings. Preserve unrelated plugins/defaults. |
| `frontend/libs/extensions/calendarius/runtime/project.json` | Replace stale lint/test executor overrides with inference-compatible metadata. Retain test coverage output path; remove executor-only `tsConfig` from CLI options (the existing Vite Angular plugin reads `./tsconfig.spec.json`). Preserve build/configurations/tags. |
| `frontend/libs/extensions/calendarius/ui/project.json` | Same conversion, preserving this project's distinct coverage output path and complete suite. |
| `frontend/vite.config.base.ts` | Anchor cache/coverage paths to the frontend directory containing this config, with the project-relative suffix derived from `options.dirname`, rather than `process.cwd()`. Inference resolves configs at workspace cwd but executes at project cwd: both must resolve to `frontend/coverage/libs/extensions/calendarius/<project>` and the existing frontend cache tree. Change no test selection, setup, isolation, instrumentation or thresholds. |

Keep `lint`, `test`, and the existing `vite:test` entry point callable on both libraries. For the last, prefer a second `@nx/vitest` inference registration with `testTargetName: "vite:test", testMode: "run"` so CLI flags still reach Vitest; the same plugin options above are supported. Verify both names resolve to the same suite/config. Removing a stale explicit executor declaration is allowed only when the effective target remains present and executes the real CLI. Do not substitute a successful no-op target. Do not bulk-run migrations or change dependency versions.

Only these four implementation files and this plan/index are expected to change. No product behavior/UI/backend changes, architecture features, package/lock changes, global runtime/package-manager settings, secrets/settings, production deployment, main PRs, or cleanup. Preserve CodeGrapher checks: the implementation author reads applicable guidance and traces affected configuration consumers before editing; no bypass flags or unaudited deletion.

## Tasks

### Task 1: Bind baseline and task-local runtime

**Status:** planning
**Depends-On:** —

After independent plan approval, the Gemini author guards its WB worktree, records its exact head, lock hashes, native `node --version`, resolved pnpm versions and installed Nx/Vitest/ESLint/Astro versions. Repeat the baseline diff above and frozen-install checks with dependencies installed only in its own worktree. Never symlink the read-only integration dependency tree for execution: Nx/Vite write caches there.

Use a subshell rooted at this worktree (or the implementing successor's own root):

```sh
(
  set -eu
  task_state="$PWD/node_modules/.cache/validation-prerequisites"
  export PNPM_HOME="$task_state/pnpm"
  export XDG_CACHE_HOME="$task_state/cache"
  export XDG_DATA_HOME="$task_state/data"
  export XDG_STATE_HOME="$task_state/state"
  pnpm --dir landings --use-node-version=22.23.4 exec node --version
  export PATH="$PNPM_HOME/nodejs/22.23.4/bin:$PATH"
  node -p 'JSON.stringify({version:process.version, executable:process.execPath})'
  pnpm --dir frontend --version
  pnpm --dir landings --version
  # Execute Task 2–3 checks here; keep the same PATH for the final WB check.
)
node --version
```

The bootstrap uses the already installed pnpm interface and task-owned download/cache directories; frontend must select its declared `12.18.0`. Record the landings pnpm version as well. Confirm `process.execPath` is task-local and Node is exactly `22.23.4`; if the provider cannot supply it, retain the error and resolve runtime acquisition before validation, without suppressing Astro's check or downgrading Astro. Leaving the subshell reverses the runtime selection; native Node must still report `22.23.2`. Task-owned caches may remain ignored for audit; no cleanup is required. This remedy is not machine provisioning and does not make a native-runtime WB retry pass automatically.

### Task 2: Convert effective tasks and preserve artifacts

**Status:** planning
**Depends-On:** 1

Implement the four-file conversion above. Before changing targets, record the pre-fix graph/error on the bound baseline under the compatible runtime. Afterward inspect both projects with `pnpm exec nx show project <name> --json`: verify lint runs ESLint, test and vite:test run Vitest once from the correct cwd, production build remains `@nx/angular:package`, and coverage outputs resolve identically at graph and execution time. No legacy executor options may leak into CLI flags. Keep failures fatal and retain all lint rules, test files and coverage gates.

### Task 3: Verify, independently review, then hand off

**Status:** planning
**Depends-On:** 2

Run these commands in the compatible-runtime subshell, using `wb run --` for governed checks and recording command, cwd, exact source head/diff digest, runtime/pnpm identity, exit status and output under `$task_state` in this worktree. Run each gate even if another fails; the overall verdict fails on any nonzero gate. Do not hide exit codes behind pipes.

```sh
# frontend/
pnpm install --frozen-lockfile
pnpm exec nx show project ext-calendarius-runtime --json
pnpm exec nx show project ext-calendarius-ui --json
node node_modules/nx/dist/bin/nx.js run-many --target=lint --all --skip-nx-cache
node node_modules/nx/dist/bin/nx.js run-many --target=test --all --skip-nx-cache
pnpm exec nx run-many -t test --projects=ext-calendarius-runtime,ext-calendarius-ui --skip-nx-cache
pnpm exec nx run-many -t vite:test --projects=ext-calendarius-runtime,ext-calendarius-ui --skip-nx-cache
node node_modules/nx/dist/bin/nx.js run-many --target=build --all --skip-nx-cache
# repository root
COVERAGE_PATH="$PWD/frontend/coverage" COVERAGE_MINIMUM_PERCENT=25 \
  bash /home/ai/projects/sneat-co/cicd/actions/check-lcov-coverage/check.sh
node frontend/tools/peer-range-guard/check.mjs
# landings/
pnpm install --frozen-lockfile
pnpm run build
cmp app-shell/index.html dist/index.html
test -s dist/landing.html
test -s dist/_redirects
# backend/
go vet ./...
go test -timeout 0 ./...
go build ./...
go test -count=1 -coverprofile=cover.out ./...
awk 'NR>1 && $NF==0 {print; bad=1} END{exit bad}' cover.out
# repository root; same runtime PATH, fresh full aggregate check
wb check . --profile ci --report-dir "$task_state/wb-check" --format json
git diff --check
```

Success evidence requires both full unit suites passing with the same spec inventory (explain any collection-count difference), both lint tasks passing, unchanged production outputs, and distinct nonempty `coverage/libs/extensions/calendarius/{runtime,ui}/coverage-summary.json` and `lcov.info`. Compare coverage paths to the project graph and apply the existing shared CI aggregate 25% gate; preserve per-suite thresholds of lines 18, statements 19, branches 0, functions 9. Go must retain its 100% statement gate. Landing output must contain the app shell at `dist/index.html`, Astro home at `dist/landing.html`, and unchanged root redirect; `astro build` alone is insufficient. Recheck manifest/lock hashes and diff scope after installs/checks.

The LCOV command uses the existing shared action's read-only script; record its SHA256 and the `sneat-co/cicd` checkout head with the receipt. Missing reports or zero instrumented lines must fail, as in CI. Confirm both libraries' reports are present before aggregation so a partial suite cannot satisfy the floor.

If execution exposes a separate existing failure, the implementation author must reproduce and diagnose it, establish whether it also occurs on the unchanged baseline using the same dependencies/runtime, and minimally repair it within this validation scope. Record exact additional files, causal evidence and a focused regression check in this plan before expanding the patch; obtain independent review of the repair and rerun affected plus full gates. Do not accept a red baseline, skip tests, exclude files, lower coverage, suppress lint, change locks/packages, or call it an unrelated waiver. A repair requiring product behavior or prohibited changes blocks this lane for scoped review rather than weakening the gate.

Independent reviewers receive the exact implementation head, complete diff and gate receipts; changed heads invalidate prior approval. After approval, the dispatcher integrates this prerequisite through WB into `integration/cm-peer-groups`, reruns its refused integration checks with the same task-local runtime, and preserves the resulting receipt. No authoring-session commits, pushes, PRs, delegation or reviewer invocation; no main landing/deployment. The full peer-groups spec/plan gates remain pending.

## Author checks and open work

Read-only inspection verified the receipt, clean initial worktree, baseline equality, installed plugin/migration interfaces, existing workflows/runtime provider and 69 tracked unit spec files. No installs, plugin execution, tests or builds ran during plan authoring. `specscore spec lint --no-telemetry --project .` cannot start because this main-based checkout has no `specscore.yaml`; do not add config in this lane. The failed integration head already contains that config, so rerun SpecScore lint after authorized integration, without overwriting its existing specs/indexes. Author checks also include Markdown/link/command-scope inspection and `git diff --check`; these do not claim independent approval or passing runtime validation.

## Open Questions

None for this bounded plan. Independent review and implementation verification are outstanding.

---
*This document follows the https://specscore.md/plan-specification*

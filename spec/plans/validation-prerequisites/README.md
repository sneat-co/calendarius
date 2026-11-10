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

Restore existing validation before peer-groups integration. This source-less maintenance prerequisite is authorized by the private `calendarius-quality-prerequisite.md` brief; it does not approve or deliver product plans. Round1 requires revision: [review log and unchanged reports](reviews/README.md). Fresh independent Astra and Gemini plan approval precedes a separate Gemini implementation session and independent code review. Sol authors the plan; Root owns publishing, dispatch and integration. No Claude/Fable calls.

## Evidence and boundaries

- Authoring head `6b59ddcd074902dd8542bc30a2266fad757e26c8` was clean, main-based at `715a1d9b25fc6c5c6b4630332ac412236e46c6f9`. Runtime source matches refused integration `b4292bd328a933293736c93bd99e98c15161db34`. Private `gs10-integration-calendarius.out` records missing Nx executors and Astro rejecting native Node `22.23.2`; nothing was pushed. Historical frontend build and Go vet/test/build passed. Missing frontend typecheck and landings lint/test/typecheck scripts were skipped, not passed.
- Read-only installed Nx `24.0.5` in the named integration checkout has empty ESLint/Vitest executor registries and migrations prescribing inference. ESLint infers `eslint .`; Vitest supports `testTargetName`, `testMode: 'run'`, project cwd, cache inputs and coverage outputs. [Source checks/dispositions](reviews/README.md) distinguish correctness from cost. Never execute against or symlink that dependency tree.
- Preserve **69 unit files** (7 runtime, 62 UI), setup/AOT, thread isolation, coverage include/exclude/reporters, per-suite floors **18/19/0/9** (lines/statements/branches/functions), shared CI aggregate **25%**, meaningful lint, Angular production packaging and existing Go **100%** policy. The two Playwright specs remain unchanged. No gate waivers.
- Shared cicd workflows select Node major `22`; locked Astro `7.4.7` requires `>=22.23.4`. Root verified the official [22.23.4 release checksums](https://nodejs.org/download/release/v22.23.4/SHASUMS256.txt), recorded in private `node-22.23.4-availability.json`: Linux x64 xz SHA256 `1805bcd35e6815559bd2eb97db438d3fdb0eb3a5e6a977b7c1badca76337e9ce`. This revision's web/DNS attempts failed; no runtime was downloaded. Installed pnpm `10.31.0` supports exact command-scoped acquisition from the official release provider.

## File scope and effective configuration

These remain the **four expected implementation files**. This revision edits documentation only.

| File | Required change |
| --- | --- |
| [frontend/nx.json](../../../frontend/nx.json) | Retain ESLint inference. Register `@nx/vitest` twice, with `testTargetName` values `test` and `vite:test`, both `testMode: 'run'`. Remove obsolete executor-keyed defaults; preserve unrelated settings. |
| [runtime/project.json](../../../frontend/libs/extensions/calendarius/runtime/project.json) | Delete explicit `lint` and `test` blocks, including obsolete executors and `options.tsConfig`; inference supplies real targets and coverage output. Preserve build/configurations/tags. |
| [ui/project.json](../../../frontend/libs/extensions/calendarius/ui/project.json) | Same deletion; preserve its distinct inferred coverage output. |
| [frontend/vite.config.base.ts](../../../frontend/vite.config.base.ts) | Use `relative` from this config's directory to `options.dirname` and `join` to anchor cache/coverage under frontend, independent of cwd. Preserve explicit `reportsDirectory` behavior and test semantics. Remove obsolete coverage `all` only as required by installed Vitest 5; retain explicit `coverage.include` for untested files. |

**Alias decision:** preserve `vite:test` through the second supported registration, not a forwarding/no-op task. Plugin inference caches are keyed by options hash. Extra inference is a cost, not a correctness defect; preserve the existing entry point. Both names must resolve to the same suite/config, cwd, inputs and output for each library.

| Targets | Preserve from inference | Additive treatment |
| --- | --- | --- |
| `lint` | `default`, `^default`, resolved ESLint configs/ignore, external ESLint dependency, external tsconfig chain, custom `tools/eslint-rules/**/*`, output-file metadata | Do not transplant legacy arrays. Verify applicable old inputs remain covered; append only demonstrated missing inputs with `inputs: ["...", "{workspaceRoot}/<missing-path>"]`. |
| `test`, `vite:test` | `default`, `^production`, dependency spec/storybook tsconfigs, compilerOptions chain, setup inputs, external Vitest dependency, `CI`, dependent JS outputs, cache and outputs | Add target-name defaults `inputs: ["...", "{workspaceRoot}/vite.config.base.ts"]` to **both** names. Shared base is outside project inputs and absent from inference-cache hashes. |

Installed Nx `mergeArrayValue` supports literal `"..."`; without it arrays replace inferred inputs. Verify merged targets, not just authored JSON. For every config probe, validation and handoff use `NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=false`: installed graph/plugin code bypasses persisted reads. A persistent plugin-invalidation repair would need sourced diagnosis and independent review first.

Before TypeScript implementation, follow applicable CodeGrapher guidance and trace config consumers. No product/backend behavior, package/lock changes, global settings, dependency upgrades, deployment or cleanup. Any necessary additional repair needs baseline reproduction under identical runtime/dependencies, causal sources, an exact plan scope update and independent review **before** editing it. Prohibited changes block the lane.

## Tasks

### Task 1: Capacity, runtime and frozen dependencies

**Status:** planning
**Depends-On:** —

After dual plan approval, guard the implementing WB worktree. Record exact head/diff digest, manifest/lock hashes, native Node identity, providers and 7/62 inventory. Recheck equality with `b4292bd` for the four configs/manifests/locks before changing them.

**Capacity is a prerequisite.** Before creating task state, record `df -Pk` for worktree, temporary area and existing store filesystems. Floor is **5,000,000,000 available bytes**, without rounding up. Initial **5 GiB additional peak reservation**: 0.5 GiB runtime/package-manager acquisition, 2 GiB fresh dependencies, 1 GiB graph/build/coverage/cache plus restoration snapshots, 1.5 GiB Go/build temporary files. These are planning reservations, not measured guarantees. Check provider/archive sizes and named existing trees; include store misses, hardlink/copy behavior and concurrent use. Increase reservation if estimates exceed it; if unbounded, stop before writing. Assume no cleanup or deduplication.

Require `free >= floor + remaining peak reservation` before acquisition, **each** install, graph, WB aggregate, coverage run, cache seed/snapshot/replay, and check again between artifact phases. Debit completed allocations only after measurement. Monitor long child process groups and stop if floor/reserved headroom is endangered; the aggregate's bound includes all internal WB children. Below 5 GB stop artifact creation immediately, report and stop dependent work. No deletion is authorized. Revision-time free space was about 6.4 GB; named dependencies occupy about 1.6 GB. The initial reservation **did not fit that author-time observation**; execution requires a fresh capacity measurement and remains gated by the formula above.

Only after that gate, create ignored task state in the implementing worktree:

```sh
# Subshell rooted at the implementing worktree; no unguarded set -e.
repo=$(pwd -P)
task_state="$repo/node_modules/.cache/validation-prerequisites"
mkdir -p "$task_state/pnpm" "$task_state/cache" "$task_state/tmp"
export PNPM_HOME="$task_state/pnpm"
export XDG_CACHE_HOME="$task_state/cache"
export TMPDIR="$task_state/tmp"
export npm_config_store_dir=/home/ai/.local/share/pnpm/store
export NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=false
```

Keep HOME, `XDG_DATA_HOME`, `XDG_STATE_HOME` and global config unchanged. The store override is process-scoped and inherited by WB, separate from task-owned runtime/cache. `pnpm --dir <dir> store path` must resolve frontend to **`/home/ai/.local/share/pnpm/store/v11`** with declared pnpm **12.18.0**, landings to **`/home/ai/.local/share/pnpm/store/v10`** with pnpm **10.31.0**. Compare populated `.modules.yaml` before installs, including integration. Unexpected identity stops work; never reinstall a populated tree against a new store.

Through the runner below, acquire once at repo cwd: `pnpm --dir landings --use-node-version=22.23.4 exec node --version`. Then export `PATH="$PNPM_HOME/nodejs/22.23.4/bin:$PATH"`. Record Node realpath/SHA256 and pnpm entry points; require exact `v22.23.4` and task-owned executable through bare Node before installs.

Run governed **`pnpm install --frozen-lockfile` in frontend then landings**, with per-install capacity/store checks. Acquisition or either install failure stops all baseline/graph/implementation work. Check unchanged manifest/lock hashes and installed versions afterward. No symlinked dependencies.

After successful installs, require the same runtime identity through **both** `pnpm --dir frontend exec node -p 'JSON.stringify({version:process.version,executable:process.execPath})'` and the equivalent landings command, without the acquisition flag. Record resolved pnpm versions again before any baseline/graph probe.

For actual script identity, the private driver creates a task-state Node `--require` preload: log version/real executable/cwd and fail unless version and realpath match recorded Node. Apply through process-scoped `NODE_OPTIONS` to landings' existing `pnpm run astro --version` and later `pnpm run build` inside WB. Preserve/log any existing NODE_OPTIONS deliberately. Frontend has no scripts; verify its exec and actual WB Nx processes. No manifest script is added. Do not assume `/usr/bin` prepending or add a speculative prepend override; diagnose any observed mismatch first.

### Task 2: Baseline and effective targets

**Status:** planning
**Depends-On:** 1

After successful prerequisite installs, save fresh `pnpm exec nx show project <name> --json` for both libraries. Reproduce missing executors with focused `pnpm exec nx run ext-calendarius-runtime:lint` and `:test`; capture each expected nonzero **and named diagnostic** separately. No baseline full suite/build.

Implement the four-file conversion. Save fresh effective JSON for both libraries: real `eslint .`/`vitest run`, project cwd, complete preserved inputs, both aliases, no leaked `tsConfig` CLI option, and distinct `{workspaceRoot}/coverage/libs/extensions/calendarius/{runtime,ui}` outputs. Build stays `@nx/angular:package`, production default. Resolve project Vite configs through the installed provider from frontend and project cwd; require identical absolute cache/coverage paths and unchanged selection/setup.

Record shared/project config SHA256 with every fresh graph. Prove **task hash sensitivity**, not just source hashes: a private probe uses installed `createTaskGraph(projectGraph, extraTargetDependencies, projectNames, targets, configuration, overrides)`, `createTaskHasher(projectGraph, nxJson)` and `hashTask(task, taskGraph, env, cwd)`. In fresh processes hash both libraries' `test` and `vite:test`; make a temporary comment-only shared-base edit, require all four hashes to change, restore exact bytes and require original hashes/outputs again. Keep dependencies/env constant. These declarations were inspected; execution is pending. An interface mismatch stops for a sourced probe revision, not a speculative bypass.

### Task 3: Verification and handoff

**Status:** planning
**Depends-On:** 2

Use a private driver, not a shipping script. Record per invocation cwd, shell-escaped argv, source head/diff digest, environment/runtime/store identity, status and log. Minimal Bash contract:

```sh
set -u -o pipefail             # no errexit
aggregate=0
capacity() {                   # additional bytes reserved for the next phase
  local peak=$1 path rows free
  for path in "$repo" "$TMPDIR" /home/ai/.local/share/pnpm/store; do
    rows=$(df -Pk "$path") || return 90
    free=$(printf '%s\n' "$rows" | awk 'NR==2 {printf "%.0f", $4*1024}')
    [[ "$free" =~ ^[0-9]+$ ]] || return 90
    printf '%s free=%s reserve=%s\n' "$path" "$free" "$peak"
    [ "$free" -ge "$((5000000000 + peak))" ] || return 90
  done
}
run() {                        # mode id absolute-cwd peak-bytes argv...
  local mode=$1 id=$2 cwd=$3 peak=$4 rc=0
  shift 4
  capacity "$peak" || exit 90
  printf 'cwd=%q argv=' "$cwd" >"$task_state/$id.meta"
  printf '%q ' "$@" >>"$task_state/$id.meta"
  (cd "$cwd" && wb run -- "$@") >"$task_state/$id.log" 2>&1 || rc=$?
  printf '\nstatus=%s\n' "$rc" >>"$task_state/$id.meta"
  capacity 0 || exit 90
  case "$mode" in
    prerequisite) [ "$rc" -eq 0 ] || exit "$rc" ;;
    expected-failure) record_expected "$id" "$rc" || aggregate=1 ;;
    gate) [ "$rc" -eq 0 ] || aggregate=1 ;;
  esac
}
```

`capacity` implements Task 1 on all affected filesystems, with monitoring for long phases; fill measured peak reservations before execution. `record_expected` requires nonzero plus the exact missing-executor diagnostic. Keep pass/fail/dependency-skipped state per id. Continue independent gates after failure; stop dependent checks (no stale LCOV success after failed tests). A required skip fails aggregate. Runtime/install/capacity failures stop the lane. Exit with aggregate verdict after scope/hash checks; do not pipe away statuses.

For the final WB aggregate, the private driver also supplies task-owned PATH guards for `pnpm`, `node` and `go`, forwarding unchanged argv to recorded absolute real executables. Each guards capacity before/after its artifact-producing child and records status; a failed frozen install or capacity/runtime check latches a stop sentinel, so no later underlying child runs. A monitor terminates active child groups on capacity danger. This is necessary because inspected WB `VerifyWithOptions` continues after install failure. Guards never convert failures to success or change tests/flags. Record their bytes/hash in the handoff; these private verification aids are not shipping code.

| Order / cwd | Governed argv or assertions | Evidence / dependency |
| --- | --- | --- |
| 1 / frontend | `node node_modules/nx/dist/bin/nx.js run-many --target=lint --all --skip-nx-cache`; same argv with `--target=test`, then `--target=build` | **One** full uncached run per target; collect independent statuses. Preserve production packaging. |
| 2 / repo | `env COVERAGE_PATH="$repo/frontend/coverage" COVERAGE_MINIMUM_PERCENT=25 bash /home/ai/projects/sneat-co/cicd/actions/check-lcov-coverage/check.sh`; `node frontend/tools/peer-range-guard/check.mjs` | After passing suites, require both nonempty coverage-summary.json/LCOV pairs, positive instrumented lines and per-suite floors. Record cicd head and shared script SHA256. Peer guard is independent. |
| 3 / landings | `pnpm run build`; then `cmp app-shell/index.html dist/index.html`; `test -s dist/landing.html`; `cmp public/_redirects dist/_redirects` | One complete build/assembly, not Astro alone; assertions depend on success. |
| 4 / backend | `go vet ./...`; `go test -count=1 -coverprofile=cover.out ./...`; `awk 'NR>1 && $NF==0 {print; bad=1} END{exit bad}' cover.out`; `go build ./...` | Fresh nonempty profile; one instrumented suite preserves existing 100% statement policy. No redundant plain local test. |
| 5 / frontend | Cache experiment below | Requires fresh graph and passing full suites. |
| 6 / repo | `git diff --check`, manifest/lock hash comparison, scope and 7/62 inventory checks | Any failure invalidates verdict; retain full logs/status aggregate. |

**One bounded cache-restoration experiment:** use a new empty task-owned `NX_CACHE_DIRECTORY`, with supported `NX_SKIP_REMOTE_CACHE=true`; ensure `NX_SKIP_NX_CACHE`/`NX_DISABLE_NX_CACHE` are absent for this experiment. Keep source/env/`CI` constant. Seed once with `pnpm exec nx run-many -t vite:test --projects=ext-calendarius-runtime,ext-calendarius-ui`, caching enabled. This necessary extra two-project seed also exercises the alias; do not add separate full uncached test/alias runs. Record task hashes and file SHA256 manifests of **both** coverage folders. Move only those generated folders to unique task-owned snapshots; verify original paths absent. Repeat identical argv once; require **two local cache hits**, no Vitest execution, both folders restored and matching file manifests. A miss fails the experiment, not permission for repeated seeds. Snapshots stay in peak budget. Skip-cache runs cannot seed this proof. No duplicate standalone full builds/lint/landing runs.

Do not add a redundant local `wb check`: on this main-based tree its SpecScore stage would fail for missing config. The **required final WB aggregate** is the integration retry below on the combined tree with existing config. Its full checks remain mandatory; it is a separate integration gate, not a waiver or a locally passing receipt. Local receipts and independent code review authorize assembly, while Complete remains blocked on the final aggregate and combined lint.

Independent reviewers receive exact implementation head/diff and complete receipts; changed source invalidates approval. After code approval Root integrates through WB and retains its final receipt. Handoff includes **absolute** task-state and Node paths/hashes, pnpm/store/cache/tmp identities and the private driver/preload. In the integration session recreate Task 1 exports using recorded absolute paths, repeat capacity/store/exec/script checks, then use:

```sh
# Set these path/options variables from the handoff receipt.
# absolute_node_bin must equal $absolute_task_state/pnpm/nodejs/22.23.4/bin.
env PATH="$absolute_guard_bin:$absolute_node_bin:$PATH" \
  PNPM_HOME="$absolute_task_state/pnpm" \
  XDG_CACHE_HOME="$absolute_task_state/cache" TMPDIR="$absolute_task_state/tmp" \
  npm_config_store_dir=/home/ai/.local/share/pnpm/store \
  NODE_OPTIONS="$recorded_node_options" \
  NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=false \
  wb integration merge sneat-co/calendarius integration/cm-peer-groups \
  --worktree /home/ai/projects/.worktrees/cm-peer-groups/github.com/sneat-co/calendarius
```

`absolute_guard_bin` is the recorded task-owned guard directory; its Node guard forwards to the recorded runtime. Apply the driver/runtime preload to this retry too, parse every WB child result/status and preserve full command/cwd logs. Missing optional scripts stay explicit skips. No redownload just because cwd changed; native Node must revert to `22.23.2` after leaving the subshell. This plan-authoring session runs no integration and edits no other worktree.

## Documentation and stage gates

After integration add only a `plans/` row linking `plans/README.md` to existing `spec/README.md` Contents, preserving group-source features/ideas. Never replace that index with a main-based copy. Inspected SpecScore source supports local plans lint without `plans_repo`; no speculative config edit.

Run **`specscore spec lint --no-telemetry --project .` on the combined integration tree**, its unchanged strict anchor checker, document-link and whitespace checks. Diagnose real failures; do not weaken the checker or pad sources. Raw reports are `.txt` data so historical installed-package URI strings are not active Markdown links.

Keep plan/index stages honest: Draft/planning now; record approval only after new dual reviews, implementation/verification after receipts, Complete only after independent code review, integration retry and combined documentation lint pass. Pending product gates remain pending.

## Author checks and open work

Read both complete round1 reports and Root's combined dispositions; inspected named source/provider interfaces, archived reports unchanged, checked links/whitespace/scope. Actual `specscore spec lint --no-telemetry --project .` failed before lint: this main-based lane has no `specscore.yaml`; do not add one here. Official checksum access failed in this session (web unavailable, curl DNS failure); Root's successful official-release receipt is identified above. No installs, runtime acquisition, graph execution, tests, builds, cache experiment, implementation, contacts, delegation, commits, pushes or PRs ran.

## Open Questions

No unresolved design choice. Author-time capacity was insufficient for the initial reservation; execution must stop unless a fresh preflight fits. Fresh plan review, implementation and all execution gates remain pending.

---
*This document follows the https://specscore.md/plan-specification*

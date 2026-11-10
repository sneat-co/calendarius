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

Restore existing validation before peer-groups integration. This source-less maintenance prerequisite is authorized by the private `calendarius-quality-prerequisite.md` brief; it does not approve or deliver product plans. Round2 independently approved head `8c1dc83086b321e782cec9149a71dc1b01aa19a1`. Its first implementation attempt **failed the actual full frontend test gate** on 2026-11-10. Round3 addressed Vite alias and Analog include config requirements. Round4 incorporates the source-backed test helper project membership diagnosis and is approved by Astra (0B/0M/0m; plan SHA256 `4b9db30956a8e4416c163f966c11dfd7be17d6606c3c2e3eceea75bc10004e9a`, review SHA256 `809be38b379456a864e4b4138b9be71cca624cba415fad31137843bed869569f`): [Round4 review disposition](reviews/README.md#round4-source-amendment-disposition), [review history](reviews/README.md). Execution rearm remains strictly blocked pending separate declarative source-contract repin by Root. Sol authors the plan; Root owns publishing, dispatch and integration. No Claude/Fable calls.

## Evidence and boundaries

- Authoring head `6b59ddcd074902dd8542bc30a2266fad757e26c8` was clean, main-based at `715a1d9b25fc6c5c6b4630332ac412236e46c6f9`. Runtime source matches refused integration `b4292bd328a933293736c93bd99e98c15161db34`. Private `gs10-integration-calendarius.out` records missing Nx executors and Astro rejecting native Node `22.23.2`; nothing was pushed. Historical frontend build and Go vet/test/build passed. Missing frontend typecheck and landings lint/test/typecheck scripts were skipped, not passed.
- Read-only installed Nx `24.0.5` in the named integration checkout has empty ESLint/Vitest executor registries and migrations prescribing inference. ESLint infers `eslint .`; Vitest supports `testTargetName`, `testMode: 'run'`, project cwd, cache inputs and coverage outputs. [Source checks/dispositions](reviews/README.md) distinguish correctness from cost. Never execute against or symlink that dependency tree.
- Preserve **69 unit files** (7 runtime, 62 UI), setup/AOT, thread isolation, coverage include/exclude/reporters, per-suite floors **18/19/0/9** (lines/statements/branches/functions), shared CI aggregate **25%**, meaningful lint, Angular production packaging and existing Go **100%** policy. The two Playwright specs remain unchanged. No gate waivers.
- Shared cicd workflows select Node major `22`; locked Astro `7.4.7` requires `>=22.23.4`. Root verified the official [22.23.4 release checksums](https://nodejs.org/download/release/v22.23.4/SHASUMS256.txt), recorded in private `node-22.23.4-availability.json`: Linux x64 xz SHA256 `1805bcd35e6815559bd2eb97db438d3fdb0eb3a5e6a977b7c1badca76337e9ce`. Round2 author's network checks failed; subsequent Root acquisition and binary identity receipts succeeded. R3 performs no acquisition or network check. Installed pnpm `10.31.0` supports exact command-scoped acquisition from the official release provider.

### Round3 failed attempt and preservation

On 2026-11-10 Gemini3.8 attempted the prescribed four configs. Existing receipts establish successful frozen installs, meaningful lint (two tasks), fresh inferred targets/config paths and four-task hash sensitivity for those attempted bytes. At 12:47–12:49 UTC the uncached `test --all` returned **1**: runtime **5 failed / 2 passed files, 14 passed tests**; UI's actual task log records **62 passed files / 236 passed tests**. The whole gate failed; 250 executed passing tests do not account for the five suites that failed before collection. Runtime coverage excluded six TypeScript files after transform/parse failures; no valid runtime summary or aggregate coverage pass exists. No Angular build, Go, landings or cache-restoration success follows from this attempt.

Root independently backed up exact source bytes/hashes and then atomically stashed **only** the four shipping configs as `af00727a545b56bcd91b88cb16b8d0e1e1746d29`. Private `/home/ai/.wb/reports/cm-peer-groups-park/cal-quality-first-config-attempt-preserved/manifest.json` identifies the preserved patch, copies, runtime and aggregate logs, driver/preload, task hashes and `STOP_LATCH`. Author read-only byte checks confirm all four current configs equal `8c1dc83086b321e782cec9149a71dc1b01aa19a1`. Preserve stash, backup, latch and pre-existing Round2 review documents. Do not apply/drop the stash or clear the latch in this author session. Historical reviews approve the original scope only.

Installed checkout sources support two additional **same-file** corrections in `frontend/vite.config.base.ts`: replace the inert Nx path plugin with Vite native paths, and include project source in Analog's AOT compilation so untested coverage receives emitted JavaScript. Exact source citations, hashes, causal limits and preserved raw logs are in [Round3 evidence](reviews/round3/README.md#source-diagnosis). No external dependency patch or additional shipping file is proposed. Source support is not a passing test or proof that no later defect remains.

### Round4 source amendment and probe correction

On 2026-11-10, an actual Task 2 probe execution under R4 private infrastructure revealed a failure in `vite:import-analysis` when resolving the UI alias from `src/lib/testing/test-utils.ts`, even though `src/lib/provide-calendarius.ts` resolved both aliases and emitted valid JavaScript. Sol's source-backed diagnosis (`sol-cal-alias-failure-diagnosis.out`) established that Rolldown 1.2.16 / Oxc 11.24.3 automatic discovery relies on project ownership (`files`, `include`, `exclude`, referenced projects); `tsconfig.lib.json` explicitly excludes test helpers and `tsconfig.spec.json` previously omitted them. Analog 2.9.6 adds include globs to compiler root names, enabling TypeScript emission while native alias lookup failed in `vite:import-analysis`.

Astra independently reviewed and approved the amendment (`cal-quality-r4-source-amendment-astra.out`) with **0 blockers / 0 majors / 0 minors**:
- Reviewed plan SHA256: `4b9db30956a8e4416c163f966c11dfd7be17d6606c3c2e3eceea75bc10004e9a`
- Reviewed review SHA256: `809be38b379456a864e4b4138b9be71cca624cba415fad31137843bed869569f`
- Reviewed snapshot SHA256: `162d79529176bcb962069de45a00c8238ff8ab64a9745190c4bd1f03fe9fb029`

The amendment adds `"src/lib/testing/**/*.ts"` immediately after `"src/**/*.spec.ts"` in `frontend/libs/extensions/calendarius/runtime/tsconfig.spec.json`. In the private probe `direct_transform_probe.mjs`, `server.ws: false` is added to prevent WebSocket listener collisions, and BOTH-alias assertions loop over BOTH real importers (`provide-calendarius.ts` and `test-utils.ts`).

**Mandatory stop condition:** Approval authorizes only the exact source and probe patch. Execution rearm and executable guard expansion remain explicitly unauthorized. Current `driver.py:1001` accepts only four hard-coded modified paths/hashes; admitting the fifth config and documentation requires a separately reviewed declarative source-contract repin prepared by Root. All runtime gates, coverage floors (18/19/0/9), 25% aggregate, Go 100%, and cache restoration remain strictly pending.

## File scope and effective configuration

These are the **five shipping implementation files**:

| File | Required change |
| --- | --- |
| [frontend/nx.json](../../../frontend/nx.json) | Retain ESLint inference. Register `@nx/vitest` twice, with `testTargetName` values `test` and `vite:test`, both `testMode: 'run'`. Remove obsolete executor-keyed defaults; preserve unrelated settings. |
| [runtime/project.json](../../../frontend/libs/extensions/calendarius/runtime/project.json) | Delete explicit `lint` and `test` blocks, including obsolete executors and `options.tsConfig`; inference supplies real targets and coverage output. Preserve build/configurations/tags. |
| [ui/project.json](../../../frontend/libs/extensions/calendarius/ui/project.json) | Same deletion; preserve its distinct inferred coverage output. |
| [frontend/vite.config.base.ts](../../../frontend/vite.config.base.ts) | Retain the approved `relative(__dirname, dirname)` / `join` cache and coverage anchoring and explicit `reportsDirectory` override. Remove obsolete coverage `all`, retaining `coverage.include`. **R3:** remove the `nxViteTsPaths` import and invocation; add `resolve.tsconfigPaths: true`. In the existing `angular({...})` add exactly `workspaceRoot: dirname` and `include: ['/src/**/*.ts']`, preserving `jit: false` and `tsconfig: './tsconfig.spec.json'`. |
| [runtime/tsconfig.spec.json](../../../frontend/libs/extensions/calendarius/runtime/tsconfig.spec.json) | **R4:** Add `"src/lib/testing/**/*.ts",` immediately after `"src/**/*.spec.ts",` to assign test helpers to the referenced spec project, matching Oxc ownership rules while preserving the library exclusion and all other options. |

Analog 2.9.6 joins its normalized `workspaceRoot` and each include pattern by string concatenation: the leading slash in `'/src/**/*.ts'` is intentional and resolves to each library's absolute source tree. It adds these files to compiler root names, not Vitest test selection or coverage exclusions. Keep `root: dirname`, dedupe, alias entries, dependency inlining, environment, setup, reporters, thresholds and pool unchanged. Keep Analog's normal AOT transform; do not enable a blanket Oxc fallback, fast compilation, JIT or another runner. The original three JSON conversions and all cache/input contracts below remain required.

**Alias decision:** preserve `vite:test` through the second supported registration, not a forwarding/no-op task. Plugin inference caches are keyed by options hash. Extra inference is a cost, not a correctness defect; preserve the existing entry point. Both names must resolve to the same suite/config, cwd, inputs and output for each library.

| Targets | Preserve from inference | Additive treatment |
| --- | --- | --- |
| `lint` | `default`, `^default`, resolved ESLint configs/ignore, external ESLint dependency, external tsconfig chain, custom `tools/eslint-rules/**/*`, output-file metadata | Do not transplant legacy arrays. Verify applicable old inputs remain covered; append only demonstrated missing inputs with `inputs: ["...", "{workspaceRoot}/<missing-path>"]`. |
| `test`, `vite:test` | `default`, `^production`, dependency spec/storybook tsconfigs, compilerOptions chain, setup inputs, external Vitest dependency, `CI`, dependent JS outputs, cache and outputs | Add target-name defaults `inputs: ["...", "{workspaceRoot}/vite.config.base.ts"]` to **both** names. Shared base is outside project inputs and absent from inference-cache hashes. |

Installed Nx `mergeArrayValue` supports literal `"..."`; without it arrays replace inferred inputs. Verify merged targets, not just authored JSON. For every config probe, validation and handoff use `NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=true`. Installed Nx 24.0.5 needs persisted native ProjectGraph coordination metadata: the `run-many` parent creates the graph, while the Angular package executor child synchronously reads it before compilation. With `false`, the parent suppresses graph writes and the child can fail before invoking Angular. Graph metadata is separate from task-result caching: full test/build commands retain `--skip-nx-cache`, and the single cache seed/replay contract is unchanged. Fresh processes must use native graph construction; freeze `NX_FORCE_REUSE_CACHED_GRAPH`, `NX_WORKSPACE_DATA_DIRECTORY`, `NX_PROJECT_GRAPH_CACHE_DIRECTORY` and `NX_WORKSPACE_ROOT_PATH` at their unset defaults through the existing identity/child guards, so force reuse or alternate graph/root locations fail identity verification; recheck effective targets and all four task hashes through shared-base mutation and exact restoration under this same profile. Enabling native graph/plugin persistence does not prove cache correctness; those actual probes, proper AOT/maps, full suites/coverage and build gates remain required. Any further plugin-invalidation repair needs sourced diagnosis and independent review first.

Before TypeScript implementation, follow applicable CodeGrapher guidance and trace config consumers. No product/backend behavior, package/lock changes, global settings, dependency upgrades, deployment or cleanup. Any necessary additional repair needs baseline reproduction under identical runtime/dependencies, causal sources, an exact plan scope update and independent review **before** editing it. Prohibited changes block the lane.

## Tasks

### Task 1: Capacity, runtime and frozen dependencies

**Status:** planning
**Depends-On:** —

After **new Round3 dual plan approval**, guard the implementing WB worktree. Record exact head/diff digest, manifest/lock hashes, native Node identity, providers and 7/62 inventory. Preserve the original baseline comparisons with `b4292bd` and `8c1dc83086b321e782cec9149a71dc1b01aa19a1`. Reuse successful frozen-install/acquisition receipts only with unchanged locks/manifests, package versions, tree/store identity and exact runtime bytes; do not reacquire or reinstall merely to restart this attempt. Repeat identity/capacity checks, not unchanged installations. The installation procedure below remains mandatory for any genuinely missing or changed prerequisite and for WB's own final aggregate.

**Capacity is a prerequisite.** Before creating task state, record `df -Pk` for worktree, temporary area and existing store filesystems. Floor is **5,000,000,000 available bytes**, without rounding up. Initial **5 GiB additional peak reservation**: 0.5 GiB runtime/package-manager acquisition, 2 GiB fresh dependencies, 1 GiB graph/build/coverage/cache plus restoration snapshots, 1.5 GiB Go/build temporary files. These are planning reservations, not measured guarantees. Check provider/archive sizes and named existing trees; include store misses, hardlink/copy behavior and concurrent use. Increase reservation if estimates exceed it; if unbounded, stop before writing. Assume no cleanup or deduplication.

Require `free >= floor + MEASURED REMAINING peak reservation` before **every phase**, including probes, lint, vet, assertions, acquisition, each install, graph, WB aggregate, coverage and cache seed/snapshot/replay. Reconcile a byte ledger per affected filesystem: current allocations, retained failure receipts, runtime/dependencies, store misses, graph/test/build artifacts, Go temporaries and concurrent use. Debit completed allocations only after measurement; retain bounded reservations for work still pending. Missing measurements or unbounded growth stop the lane. Blanket `peak_bytes=0` is forbidden; zero needs explicit measured evidence that no additional allocation remains on that filesystem. Check the updated remaining reservation after phases and monitor floor/reserved headroom during long phases, including all WB children. Below 5 GB stop artifact creation immediately, report and stop later phases. No deletion is authorized. Original author-time free space was about 6.4 GB; that initial 5 GiB reservation did not fit. R3's read-only `df -Pk` snapshot was 9,460,220 KiB available; it is not an execution permit or measured future peak.

Only after that gate, create or reuse ignored task state in the implementing worktree; preserve all failed-attempt evidence and use unique attempt ids for new receipts:

```sh
# Subshell rooted at the implementing worktree; no unguarded set -e.
repo=$(pwd -P)
task_state="$repo/node_modules/.cache/validation-prerequisites"
mkdir -p "$task_state/pnpm" "$task_state/cache" "$task_state/tmp"
export PNPM_HOME="$task_state/pnpm"
export XDG_CACHE_HOME="$task_state/cache"
export TMPDIR="$task_state/tmp"
export npm_config_store_dir=/home/ai/.local/share/pnpm/store
export NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=true
```

Keep HOME, `XDG_DATA_HOME`, `XDG_STATE_HOME` and global config unchanged. The store override is process-scoped and inherited by WB, separate from task-owned runtime/cache. `pnpm --dir <dir> store path` must resolve frontend to **`/home/ai/.local/share/pnpm/store/v11`** with declared pnpm **12.18.0**, landings to **`/home/ai/.local/share/pnpm/store/v10`** with pnpm **10.31.0**. Compare populated `.modules.yaml` before installs, including integration. Unexpected identity stops work; never reinstall a populated tree against a new store.

If acquisition is necessary, through the runner below acquire once at repo cwd: `pnpm --dir landings --use-node-version=22.23.4 exec node --version`. Then export `PATH="$PNPM_HOME/nodejs/22.23.4/bin:$PATH"`. Record Node realpath/SHA256 and pnpm entry points; require exact `v22.23.4` and task-owned executable before installs or receipt reuse.

When installs are necessary, run governed **`pnpm install --frozen-lockfile` in frontend then landings**, with per-install capacity/store checks. Acquisition or either install failure stops all baseline/graph/implementation work. Check unchanged manifest/lock hashes and installed versions afterward. No symlinked dependencies.

After successful installs, require the same runtime identity through **both** `pnpm --dir frontend exec node -p 'JSON.stringify({version:process.version,executable:process.execPath})'` and the equivalent landings command, without the acquisition flag. Record resolved pnpm versions again before any baseline/graph probe.

For actual script identity, the private driver creates a task-state Node `--require` preload: log gate/attempt id, pid/ppid, argv, version, executable realpath, **binary SHA256** and cwd; fail unless identity matches the recorded Node. Realpath/hash/log-write failures must fail closed and latch; never fall back silently or swallow append errors. Apply through process-scoped `NODE_OPTIONS` to landings' existing `pnpm run astro --version` and later `pnpm run build` inside WB. Preserve/log any existing NODE_OPTIONS deliberately. Frontend has no scripts; verify its exec and actual WB Nx/Vitest processes. Validate per-gate records for the actual expected children/cwd and hashes, including Astro and the assembler; merely creating `preload.js` or a log is insufficient. No manifest script is added. Do not assume `/usr/bin` prepending or add a speculative prepend override; diagnose any observed mismatch first. Root's existing acquisition/identity receipts record unpacked Node SHA256 `94efd062ed066c1a0b332e18249859c905e920eeada5df55d24c99b919629a90`, distinct from the archive checksum; recheck bytes before reuse.

### Task 2: Baseline and effective targets

**Status:** planning
**Depends-On:** 1

The original successful prerequisite installs and separate missing-executor baseline receipts remain evidence for their exact inputs; do not reproduce the known failures again without changed baseline inputs. After the approved correction, save fresh `pnpm exec nx show project <name> --json` for both libraries under the verified runtime. No baseline full suite/build.

Implement the four-file conversion. Save fresh effective JSON for both libraries: real `eslint .`/`vitest run`, project cwd, complete preserved inputs, both aliases, no leaked `tsConfig` CLI option, and distinct `{workspaceRoot}/coverage/libs/extensions/calendarius/{runtime,ui}` outputs. Build stays `@nx/angular:package`, production default. Resolve project Vite configs through the installed provider from frontend and project cwd; require identical absolute cache/coverage paths and unchanged selection/setup.

Record shared/project config SHA256 with every fresh graph. Prove **task hash sensitivity**, not just source hashes: a private probe uses installed `createTaskGraph(projectGraph, extraTargetDependencies, projectNames, targets, configuration, overrides)`, `createTaskHasher(projectGraph, nxJson)` and `hashTask(task, taskGraph, env, cwd)`. In fresh processes hash both libraries' `test` and `vite:test`; make a temporary comment-only shared-base edit, require all four hashes to change, restore exact bytes and require original hashes/outputs again. Keep dependencies/env constant. An interface mismatch stops for a sourced probe revision, not a speculative bypass.

The preserved attempt already proved four-task hash sensitivity for base SHA256 `5714bfa7d88b82a9ff97ac8df7751adcd4576e129a42dfa09c071580547fe1b3`. Retain that receipt; refresh the bounded probe for the corrected base bytes, initializing `createProjectGraphAsync({ exitOnError: true })` in each fresh process before hashing. **Restore exact original bytes in `finally`, including on nonzero probe, assertion, exception or interruption; verify the restoration hash before returning any verdict.** Latch and stop if restoration cannot be verified. The current private probe restores only on the success path and is not reusable unchanged.

Add a bounded resolver/transform probe before the full test gate, using the same installed Vite client environment/config as happy-dom. Record `resolve.tsconfigPaths === true`, absence of the inert plugin, and resolution of both workspace aliases to their existing `src/index.ts` paths from real importers. Require Analog's per-library include to match its absolute `src` tree from frontend and project cwd. Transform `provide-calendarius.ts`, `testing/test-utils.ts` and the four parse-failed page files through that environment; require JavaScript and source maps pointing to original source, and parse the emitted code with the installed parser. Capture transform errors directly, without Vitest's swallowing fallback. Close/reap probe servers/children. These probes establish configuration behavior only; full suites and meaningful coverage remain mandatory.

### Task 3: Verification and handoff

**Status:** planning
**Depends-On:** 2

Use a private driver, not a shipping script. Record per invocation cwd, shell-escaped argv (or lossless argv array), source head/diff digest, environment/runtime/store identity, every status and full static task log. The previous illustrative shell runner is superseded by this mandatory contract; its `capacity 0` and continuation after failed gates are not authorized for the retry.

1. **Before launch:** check the persistent latch and Task 1 floor plus measured remaining peak on every affected filesystem, before creating phase artifacts. Use `wb run --` with explicit cwd. Handle statuses explicitly (no unguarded `set -e`, no pipeline masking). Historical expected failures require both nonzero and exact diagnostic; any mismatch fails closed.
2. **Owned process lifetime:** start each phase in an isolated process group/session and retain its PGID and owned descendant identities while the wrapper lives. Monitor the group and tracked descendants independently of `proc.poll()`/leader liveness, including children reparented or in another group. On capacity danger/error/interruption, latch first, TERM owned groups/descendants, then KILL survivors after bounded grace **even if the wrapper already exited**. Do not recompute PGID from a dead leader or signal unrelated/reused PIDs. Confirm no live owned descendant survives; inability to establish cessation is a failed lane, not success.
3. **Monitor receipt:** sample during the entire owned lifetime, preserve timestamped per-filesystem minima and reservation ledger, then join the monitor before final status acceptance. `watchdog.stop()` without `join()` and immediately ending monitoring on wrapper exit are insufficient. Record breaches/termination even when the command's exit code is zero. A final free-space snapshot cannot prove the minimum stayed above the floor.
4. **Statuses and latch:** persist every phase/subcheck result and aggregate in `finally`, including exception, timeout and skipped/refused states. Check returned verdicts **and** exit codes; require all selected mandatory ids and identity/capacity checks. A failed required gate latches and refuses every later phase, across driver instances and nested WB children; required skips fail aggregate. Do not read stale coverage after failed tests. Preserve the original failed receipt/latch bytes. Rearm only in a separately recorded approved attempt after the exact corrected cause and private guard corrections are established under the newly approved scope; identify old failure, correction diff/hash and new attempt id. Never clear a latch merely to continue later phases. No reset occurs in this author session.
5. **Private guards:** task-owned PATH wrappers for `pnpm`, `node` and `go` forward unchanged argv to recorded absolute real executables, validate identity and measured capacity before/after children, retain status and latch any required failure. The current wrappers only check a sentinel then `exec`; they do not yet satisfy this contract. Actual preload records must satisfy Task 1, with log failures fatal. Include WB's internal children: installed `VerifyWithOptions` continues after failed installs. A wrapper bypass via an absolute executable must still be covered by the outer driver/monitor/preload.

Root identified the gaps in the preserved driver/preload, wrappers and hash probe; the original author has **not** independently proved them fixed. Before artifact gates, independently inspect corrected private files and capture bounded fault receipts: wrapper exits while a descendant survives/ignores TERM; floor/reservation breach and KILL after leader exit; monitor join/minimum retention; failed identity-log append; failed phase followed by another driver/guard refusing to launch; failed modified-hash probe restoring exact bytes. Use harmless owned children and injected capacity readings, not real disk exhaustion. These are private verification-infrastructure checks, not extra product tests or suite reruns. A simple cooperative parent/child TERM proof from the first attempt does not cover these cases. Preserve corrected private files/hashes and receipts for independent code review.

| Order / cwd | Governed argv or assertions | Evidence / dependency |
| --- | --- | --- |
| 1 / frontend | Retain the original successful full uncached lint receipt; lint changed `vite.config.base.ts` with the existing ESLint config and repeat library lint only if its relevant inputs changed. Then `node node_modules/nx/dist/bin/nx.js run-many --target=test --all --skip-nx-cache --output-style=static`; after passing tests/coverage use the same argv with `--target=build` | Shared base correction affects **both** test tasks, so one new full uncached two-project run is necessary, including failed runtime; no preliminary focused suite/full rerun loop. Collect both actual task logs/statuses. Build once, retaining Angular production defaults. No test/build was performed by the R3 author. |
| 2 / repo | `env COVERAGE_PATH="$repo/frontend/coverage" COVERAGE_MINIMUM_PERCENT=25 bash /home/ai/projects/sneat-co/cicd/actions/check-lcov-coverage/check.sh`; `node frontend/tools/peer-range-guard/check.mjs` | After passing suites, require both fresh nonempty coverage-summary.json/LCOV pairs, positive instrumented lines and per-suite floors, plus completeness checks below. Record cicd head and shared script SHA256. Peer guard remains required. |
| 3 / landings | `pnpm run build`; then `cmp app-shell/index.html dist/index.html`; `test -s dist/landing.html`; `cmp public/_redirects dist/_redirects` | One complete build/assembly, not Astro alone; assertions depend on success. |
| 4 / backend | `go vet ./...`; `go test -count=1 -coverprofile=cover.out ./...`; `awk 'NR>1 && $NF==0 {print; bad=1} END{exit bad}' cover.out`; `go build ./...` | Fresh nonempty profile; one instrumented suite preserves existing 100% statement policy. No redundant plain local test. |
| 5 / frontend | Cache experiment below | Requires fresh graph and passing full suites. |
| 6 / repo | `git diff --check`, manifest/lock hash comparison, scope and 7/62 inventory checks | Any failure invalidates verdict; retain full logs/status aggregate. |

**Meaningful coverage acceptance:** fail on any `Failed to parse … Excluding it from coverage` or transform failure, even with exit 0 or percentages above floors. Reconcile coverage JSON/LCOV with the preserved `src/**/*.ts` include and unchanged four exclusions; explicitly account for files with no emitted executable statements, without new exclusions. Require original-source mappings and nonempty instrumented statement/line entries for all six previously omitted runtime files: `lib/provide-calendarius.ts`, `lib/testing/test-utils.ts`, and `lib/pages/{calendar/calendar,new-happening/new-happening,payment-offer/payment-offer,happening/happening}-page.component.ts`. Untested executable source must remain in the denominator with zero execution where appropriate. Check UI completeness too. Retain floors **18/19/0/9**, shared **25%**, all reporters and 69 unchanged specs. Neither missing reports nor source inspection can pass this gate. If native paths/AOT include still fail, latch, preserve the full diagnostic and return for a new sourced scope/plan review before touching any other file/dependency.

**One bounded cache-restoration experiment:** use a new empty task-owned `NX_CACHE_DIRECTORY`, with supported `NX_SKIP_REMOTE_CACHE=true`; ensure `NX_SKIP_NX_CACHE`/`NX_DISABLE_NX_CACHE` are absent for this experiment. Keep source/env/`CI` constant. Seed once with `pnpm exec nx run-many -t vite:test --projects=ext-calendarius-runtime,ext-calendarius-ui --output-style=static`, caching enabled. This necessary extra two-project seed also exercises the alias; do not add separate full uncached test/alias runs. Record task hashes and file SHA256 manifests of **both** coverage folders. Move only those generated folders to unique task-owned snapshots; verify original paths absent. Repeat identical argv once; require exactly **2 LOCAL hits** in actual task/cache receipts, no new Vitest execution (prove process/child records; replayed terminal text can contain historical Vitest output), both folders restored and byte-identical file manifests. A miss fails the experiment, not permission for repeated seeds. Snapshots stay in peak budget. Skip-cache runs cannot seed this proof. No duplicate standalone full builds/lint/landing runs.

Do not add a redundant local `wb check`: on this main-based tree its SpecScore stage would fail for missing config. The **required final WB aggregate** is the integration retry below on the combined tree with existing config. Its full checks remain mandatory; it is a separate integration gate, not a waiver or a locally passing receipt. Local receipts and independent code review authorize assembly, while Complete remains blocked on the final aggregate and combined lint.

Independent code reviewers receive exact implementation head/diff, corrected private infrastructure and complete raw receipts; changed source invalidates approval. Root/self summaries are not code acceptance. After code approval Root integrates through WB and retains its **real final WB aggregate** receipt. Handoff includes **absolute** task-state and Node paths/hashes, pnpm/store/cache/tmp identities, driver/preload/guards and capacity minima/remaining-peak ledger. In the integration session recreate Task 1 exports using recorded absolute paths, repeat capacity/store/exec/script checks, then use:

```sh
# Set these path/options variables from the handoff receipt.
# absolute_node_bin must equal $absolute_task_state/pnpm/nodejs/22.23.4/bin.
env PATH="$absolute_guard_bin:$absolute_node_bin:$PATH" \
  PNPM_HOME="$absolute_task_state/pnpm" \
  XDG_CACHE_HOME="$absolute_task_state/cache" TMPDIR="$absolute_task_state/tmp" \
  npm_config_store_dir=/home/ai/.local/share/pnpm/store \
  NODE_OPTIONS="$recorded_node_options" \
  NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=true \
  wb integration merge sneat-co/calendarius integration/cm-peer-groups \
  --worktree /home/ai/projects/.worktrees/cm-peer-groups/github.com/sneat-co/calendarius
```

`absolute_guard_bin` is the recorded task-owned guard directory; its Node guard forwards to the recorded runtime. Apply the driver/runtime preload to this retry too, parse every WB child result/status and preserve full command/cwd logs. Missing optional scripts stay explicit skips. No redownload just because cwd changed; native Node must revert to `22.23.2` after leaving the subshell. This plan-authoring session runs no integration and edits no other worktree.

## Documentation and stage gates

After integration add only a `plans/` row linking `plans/README.md` to existing `spec/README.md` Contents, preserving group-source features/ideas. Never replace that index with a main-based copy. Inspected SpecScore source supports local plans lint without `plans_repo`; no speculative config edit.

Run **`specscore spec lint --no-telemetry --project .` on the combined integration tree**, its unchanged strict anchor checker, document-link and whitespace checks. Diagnose real failures; do not weaken the checker or pad sources. Raw reports are `.txt` data so historical installed-package URI strings are not active Markdown links.

Keep plan/index stages honest: Draft/planning now. Round2 approval remains historical approval of `8c1dc83086b321e782cec9149a71dc1b01aa19a1`; it does not approve R3's resolver/compilation expansion or corrected private verification contract. Root must obtain fresh blind independent Astra and Gemini plan verdicts on the exact published R3 head and its substantive source evidence before dispatching implementation or rearming the live attempt. No reviews are invoked by this author. Record implementation/verification only after receipts, and Complete only after independent code review, successful final WB integration aggregate and combined SpecScore/document checks. Pending product gates remain pending.

## Author checks and open work

R3 (2026-11-10) read both review rounds, the approved plan, preserved failure/aggregate logs, actual UI task output, installed Nx/Vite/Vitest/Analog sources and private driver/preload/guards/hash probe. Used existing CodeGrapher status/query/node with inline source; no reindex or dependency execution. Confirmed four current configs match baseline, preserved evidence hashes and original review bytes; checked documentation links/anchors, scope, archive round trips and whitespace. See [actual checks and limitations](reviews/round3/README.md#author-checks-and-limits). The earlier SpecScore invocation failed before lint for absent `specscore.yaml`; R3 does not fake or repeat a combined-tree lint here. No installs, acquisition, suite/build/cache runs, config/private-runner implementation, models/reviews/delegation/contacts, latch/stash changes, commits, pushes or PRs occurred in R3. Earlier successful prerequisite/lint/probe evidence and the failed runtime test remain historical execution evidence, not R3 author execution.

## Open Questions

No unbounded implementation choice is delegated: the exact supported correction is above. Its runtime/coverage sufficiency remains unproved; any residual failure stops for sourced scope review. Fresh capacity/remaining-peak and corrected-runner proofs are mandatory. R4 source amendment is approved by Astra (0B/0M/0m); execution rearm and guard repin, corrected implementation and its affected verification, independent code review, final WB aggregate and combined documentation lint remain pending.

---
*This document follows the https://specscore.md/plan-specification*

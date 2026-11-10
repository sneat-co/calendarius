---
format: https://specscore.md/plan-specification
---

# Validation prerequisite reviews

Review evidence for the [prerequisite plan](../README.md). Round2 approved the original plan; the first implementation failed the full frontend test gate. Root will publish the Round3 revision and obtain fresh blind Astra and Gemini plan reviews before any renewed implementation. No R3 review is commissioned or performed in this author session; Claude/Fable remain forbidden.

## Rounds

| Round | Reviewed head | Verdicts | Current disposition |
| --- | --- | --- | --- |
| [Round1](round1/README.md) | `6b59ddcd074902dd8542bc30a2266fad757e26c8` | Astra: REVISE, 1 blocker / 2 majors / 1 minor. Gemini: FAIL, 3 blockers / 3 majors / 2 minors. | Plan revised; superseded by Round2. |
| [Round2](round2/README.md) | `8c1dc83086b321e782cec9149a71dc1b01aa19a1` | Astra: APPROVE, 0 blockers / 0 majors / 0 minors. Gemini: APPROVE, 0 blockers / 0 majors / 0 minors. | Original plan approved. First implementation failed; four configs independently backed up and shelved. Original reports remain unchanged. |
| [Round3](round3/README.md) | Authoring baseline `8c1dc83086b321e782cec9149a71dc1b01aa19a1`; revised publication head pending Root | Not reviewed; no approval claimed. | Docs-only failed-gate diagnosis, precise same-file correction and strengthened private verification requirements. New exact-head dual plan approval required. |
| [Round4](#round4-source-amendment-disposition) | Baseline HEAD `bb07e118005f732a484127305ff8e778dc49d804` | Astra: APPROVE, 0 blockers / 0 majors / 0 minors (amendment plan `4b9db30956a8e4416c163f966c11dfd7be17d6606c3c2e3eceea75bc10004e9a`, review `809be38b379456a864e4b4138b9be71cca624cba415fad31137843bed869569f`). | Source and probe amendment approved; execution rearm and executable guard expansion explicitly blocked pending separate declarative contract repin. |

## Round1 dispositions

Read both complete raw reports and private Root `cal-quality-plan-r1-combined-verification.md` before revision. Root's source verification accepts the union below, with the stated qualifications. The combined report initially said Gemini was pending; its final section records Gemini terminal. Both round1 reviews are finished.

| Finding | Disposition in revised plan |
| --- | --- |
| Astra B1; Gemini B1 capacity | Accepted: byte-based 5 GB floor, explicit peak ledger before acquisition, checks before/between artifact phases, long-phase monitoring and immediate stop. Initial 5 GiB reservation did not fit author-time capacity; a fresh preflight is mandatory and no cleanup is authorized within this bounded author task. |
| Gemini B1 store identity | Accepted: process-scoped existing store base, frontend v11 / landings v10 checks against `.modules.yaml`, separated task-owned runtime/cache, same identity on integration. Decline automatic deletion of caches: cleanup is outside authorization. |
| Gemini B2 runtime/handoff | Accepted: exact official Node 22.23.4, exec identity in both projects, preload identity in actual script paths, absolute runtime/guard prefix for WB integration. Decline treating `/usr/bin` prepend as established or adding speculative prepend settings; installed pnpm source makes this conditional. |
| Astra M2; Gemini B3/m2 runner/order | Accepted: successful frozen installs before baseline/graph probes; explicit cwd/governed argv/log/status/aggregate, exact expected-failure capture, dependency stops and independent gate continuation. |
| Astra M1; Gemini M1 cache inputs | Accepted: preserve rich inferred lint/test inputs, use supported `"..."` spread for additive shared-base inputs, verify fresh graph/task hashes and actual restoration of both coverage folders. Decline Gemini's unconditional no-new-defaults prescription: shared base is missing from inference inputs/cache hashing. |
| Gemini M2 duplicated full runs | Accepted as cost repair: one local full uncached gate per target; one necessary two-project cache-enabled seed and one hit replay also exercise alias; final WB integration aggregate remains mandatory. No redundant local WB aggregate. |
| Gemini M2 second plugin registration | Declined as correctness defect: installed options-hashed registrations support both names. Explicitly choose two registrations to preserve existing `vite:test` compatibility; acknowledge cold inference cost. No implementer choice/no-op alias. |
| Gemini M3 root index | Accepted: after integration append only plans row to existing root Contents, preserving group-source features/ideas. Decline speculative `plans_repo` change: SpecScore source tests local plans lint without a route. |
| Gemini M3 status claim | Decline unsupported assertion that Draft/planning alone fails lint. Keep honest stages; no pending work marked Complete. Actual combined-tree lint is still required. |
| Gemini m1 metadata | Accepted: explicitly delete both obsolete lint/test blocks and executor-only options, require inferred real targets and distinct outputs; no arbitrary metadata. |
| Astra m1 redirects | Accepted: content `cmp public/_redirects dist/_redirects`, alongside shell/landing assembly checks. |
| Cost/path tips | Accepted: reuse one absolute runtime; `relative`/`join` within the original shared config file; one local instrumented Go suite, retaining 100% policy and final WB gate. |

## Source verification for this revision

Only named source targets/providers and private reports were inspected; no fleet implementation scan or runtime execution. Provider paths below are literal provenance, not documentation links to untracked packages.

- Named integration provider root: `/home/ai/projects/.worktrees/cm-peer-groups/github.com/sneat-co/calendarius/frontend/node_modules`. Nx `dist/src/project-graph/utils/project-configuration/utils.js` exports `NX_SPREAD_TOKEN = '...'`; `mergeArrayValue` replaces arrays without it. ESLint `dist/src/plugins/plugin.js:buildEslintTargets` supplies configs, tsconfig chains, rule files, external dependency and output-file metadata.
- `@nx/vitest/dist/src/plugins/plugin.js`: options hash keys inference caches; `calculateHashesForCreateNodes` covers project roots, lock and tsconfig chains, not shared `vite.config.base.ts`. `testTarget` supplies project cwd, `vitest run`, rich inputs and outputs. `withSetupFileInputs` retains setup inputs; `normalizeOutputPath` normalizes absolute coverage folders. Nx `plugin-cache-utils.js:loadFromDisk` and graph code honor `NX_CACHE_PROJECT_GRAPH=false`.
- Nx installed declarations: `tasks-runner/create-task-graph.d.ts:createTaskGraph`, `hasher/create-task-hasher.d.ts:createTaskHasher`, `hasher/task-hasher.d.ts:hashTask(task, taskGraph, env, cwd)`. These support the planned fresh-process hash probe; no probe ran. `utils/command-line-utils.js` recognizes `NX_SKIP_REMOTE_CACHE=true`.
- Installed pnpm `/home/ai/.local/lib/node_modules/pnpm/dist/pnpm.cjs`: `addEnv` recognizes npm_config overrides; `getStorePath` appends the manager's store version to an explicit base; `getNodeBinDir`/`getNodeDir` use exact release and PNPM_HOME/nodejs paths. Lifecycle `shouldPrependCurrentNodeDirToPATH` returns false for unset/false, so speculative `/usr/bin` behavior is not proven. Named integration `.modules.yaml` files record frontend pnpm12.18.0 store v11 and landings pnpm10.31.0 store v10.
- Tracked [base config](../../../../frontend/vite.config.base.ts), [Nx config](../../../../frontend/nx.json), [CI](../../../../.github/workflows/ci.yml) and [landing assembler](../../../../landings/scripts/assemble-app.mjs) confirm paths, inventory/threshold contract and required outputs. Existing coverage `all` is obsolete in Vitest 5; explicit include must remain. No threshold/instrumentation reduction is authorized.
- WB `/home/ai/projects/sneat-dev/wb/internal/quality/verify.go`: `nodeCheckCommand` uses uncached local Nx; `commandEnv` inherits task environment after sanitation. `VerifyWithOptions` does **not** stop after failed installs, so the planned private guards must latch dependency failures. `verifySpecWithMetadata` invokes lint for this local spec tree: a local aggregate would hit the known missing-config failure. Keep final aggregate on the combined integration tree, without bypass flags.
- SpecScore `/home/ai/projects/specscore/specscore-cli/internal/cli/spec_lint_plan_route_test.go:TestSpecLint_NoRouteConfigured_KeepsLocalPlansDefault` verifies local plans are linted without plans_repo. Failed integration's tracked `spec/README.md` has features/ideas only; `specscore.yaml` documents plans_repo as required for Plan commands, not this lint. No config change is warranted by these findings.
- Capacity observation: `df -Pk` showed 6,216,632 KiB available at the observation; `du -sk` showed frontend dependencies 1,197,216 KiB and landings 376,460 KiB. These are snapshots, not execution permission or guaranteed peak estimates. Root's official-release availability JSON records the checksum quoted by the plan. Independent network recheck failed (web unavailable; curl DNS failure); release acquisition remains untested.

## Historical Round2 validation and pending stages

At Round2 authoring, archived bytes, document links/anchors and whitespace were checked without relaxing Root's strict checker. SpecScore failed **before lint** for missing `specscore.yaml`. Runtime acquisition, installs and execution were then pending. Subsequent receipts establish completed prerequisite installs/lint/probes and an actual failed full test gate; [Round3 evidence](round3/README.md) supersedes those pending-execution statements. R2 raw reports remain verbatim historical records.

Original dual plan approval completed at `8c1dc83086b321e782cec9149a71dc1b01aa19a1` with 0B/0M/0m. Full test gate failure is not completion. Root's stash `af00727a545b56bcd91b88cb16b8d0e1e1746d29` and independent private backup preserve the four attempted configs; current configs equal baseline. R3 approval, corrected private runner/guards, implementation, meaningful affected verification, independent code review and all combined integration gates remain outstanding. Root/self summaries cannot accept code.

## Round4 source amendment disposition

On 2026-11-10, an actual Task 2 probe execution under R4 private infrastructure revealed a failure in `vite:import-analysis` when resolving the UI alias from `src/lib/testing/test-utils.ts`, even though `src/lib/provide-calendarius.ts` resolved both aliases and emitted valid JavaScript. Sol's source-backed diagnosis (`sol-cal-alias-failure-diagnosis.out`) established:

- Automatic tsconfig discovery in installed Rolldown 1.2.16 / Oxc 11.24.3 evaluates project ownership using `files`, `include`, `exclude`, and referenced projects; it does not infer membership by tracing spec imports.
- `tsconfig.lib.json` explicitly excludes `src/lib/testing/**/*`.
- `tsconfig.spec.json` included specs, tests, declarations, and setup, but omitted ordinary testing helpers (`src/lib/testing/**/*`).
- Analog 2.9.6 appends its include pattern directly to compiler roots, allowing `test-utils.ts` to emit code while native alias discovery found no owning project for the importer.
- The justified shipping source amendment adds `"src/lib/testing/**/*.ts"` immediately after `"src/**/*.spec.ts"` in `frontend/libs/extensions/calendarius/runtime/tsconfig.spec.json`, assigning test helpers to the referenced spec project while preserving the library exclusion and all other options.
- The private direct transform probe in `node_modules/.cache/validation-prerequisites/attempts/r3-20261110-133000/direct_transform_probe.mjs` was amended to add transport option `ws: false` to Vite server options (avoiding WebSocket listener collisions) and to loop both alias resolution checks across both real importers (`provide-calendarius.ts` and `test-utils.ts`), preserving existing receipt keys consumed by Task 2.

Astra independently reviewed and approved the amendment (`cal-quality-r4-source-amendment-astra.out`) with **0 blockers / 0 majors / 0 minors**:
- Reviewed plan SHA256: `4b9db30956a8e4416c163f966c11dfd7be17d6606c3c2e3eceea75bc10004e9a`
- Reviewed review SHA256: `809be38b379456a864e4b4138b9be71cca624cba415fad31137843bed869569f`
- Reviewed snapshot SHA256: `162d79529176bcb962069de45a00c8238ff8ab64a9745190c4bd1f03fe9fb029`

**Mandatory stop condition:** Approval authorizes only the exact source and probe patch. Execution rearm and executable guard expansion remain explicitly unauthorized. Current `driver.py:1001` accepts only four hard-coded modified paths/hashes; admitting the fifth config and documentation requires a separately reviewed declarative source-contract repin prepared by Root. All runtime gates, coverage floors (18/19/0/9), 25% aggregate, Go 100%, and cache restoration remain strictly pending.

## R10 native ProjectGraph coordination amendment

Actual R9 Task2 proved the existing CalendarTab alias and the Week/Weekday interfaces through the proper UI Analog AOT context, parsed empty JavaScript and exact original-source maps. The full 69-file / 261-test uncached gate and coverage reconciliation passed. The subsequent production build failed before Angular compilation: the UI executor reported `[readCachedProjectGraph] ERROR: No cached ProjectGraph is available`; runtime build did not run. These results do not establish a full build or completed validation.

The installed Nx 24.0.5 provider is `/home/ai/projects/.worktrees/cm-calendarius-quality/github.com/sneat-co/calendarius/frontend/node_modules/nx`. Its `dist/src/command-line/run-many/run-many.js:runMany` creates the graph in the parent. `dist/src/project-graph/project-graph.js:buildProjectGraphAndSourceMapsWithoutDaemon` suppresses both file-map reuse and `writeCache` when `NX_CACHE_PROJECT_GRAPH=false`. The native executor child (`dist/bin/run-executor.js`) calls `dist/src/command-line/run/run.js:run`, which synchronously calls `readCachedProjectGraph` before executor initialization. `dist/src/project-graph/nx-deps-cache.js` reads the persisted graph without bypassing that read for the false flag. `dist/src/utils/cache-directory.js` normally places this coordination metadata in the frontend workspace's `.nx/workspace-data`, separately from task-result cache outputs.

The bounded amendment uses the same reusable profile everywhere: `NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=true`. Full test/build task results remain uncached via `--skip-nx-cache`; the one two-project seed/replay, both importers, six original runtime transforms, three exact zero-statement proofs, all coverage/source requirements and byte-based capacity checks remain unchanged. No source/runtime config, dependencies, selections, floor or guard algorithm changes are authorized. The private driver defaults and frozen-parent environment descriptor must explicitly agree on the new graph flag, and only these three documentation hashes are mechanically repinned inside the existing eight-path source contract. Native graph/plugin persistence is now permitted, so correctness remains contingent on fresh actual effective-target checks and four-task hash mutation/restoration, proper AOT/maps and every remaining gate under the reviewed profile. Bind the existing native selectors `NX_FORCE_REUSE_CACHED_GRAPH`, `NX_WORKSPACE_DATA_DIRECTORY`, deprecated `NX_PROJECT_GRAPH_CACHE_DIRECTORY` and `NX_WORKSPACE_ROOT_PATH` as unset in the same identity/child-environment contract; no force reuse or alternate graph/root location is permitted. Preserve the failed namespace and require independent review and explicit Root acceptance before renewed execution.

## Open Questions

The proposed correction's runtime sufficiency remains to be demonstrated under the new approved scope; residual failures must stop for a further sourced revision. Capacity, runtime/store identity, failure latch and independent acceptance gates remain mandatory.

---
*This document follows the https://specscore.md/plan-specification*

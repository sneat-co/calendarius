---
format: https://specscore.md/plan-specification
---

# Round3 failed-gate revision evidence

**Date:** 2026-11-10. **Author:** Sol. **State:** Draft, not independently reviewed or approved. Authoring HEAD is `8c1dc83086b321e782cec9149a71dc1b01aa19a1`; Root will publish the revised documentation head and obtain fresh blind Astra and Gemini plan reviews. No models, reviews, delegation, contacts or implementation were invoked here. Claude/Fable remain forbidden.

The [plan](../../README.md) retains all original gates. [Round2](../round2/README.md) independently approved the original exact head with 0B/0M/0m; its raw reports and already-dirty review documents are preserved. This revision expands settings within the original shared config and corrects the private verification contract. Historical approval does not authorize the expanded scope. Independent code review follows any approved implementation; Root/self summaries cannot accept code.

## Actual failed attempt

Gemini3.8 attempted the four prescribed config changes after Round2 approval. The private task-state root is `/home/ai/projects/.worktrees/cm-calendarius-quality/github.com/sneat-co/calendarius/node_modules/.cache/validation-prerequisites`. It contains successful frozen-install receipts, baseline missing-executor diagnostics, fresh effective targets/path probes, lint status and task hashes. These are retained for their exact attempted inputs; they do not prove runtime/coverage or later gates.

The aggregate command was governed `node frontend/node_modules/nx/dist/bin/nx.js run-many --target=test --all --skip-nx-cache` from frontend using task-owned Node 22.23.4 (absolute argv/cwd in preserved `gate1_test.meta`). It started at epoch `1794314863.5527`, ended at `1794314931.7164629` and returned **1**. Nx reported **2 tasks: 1 succeeded, 1 failed**, with runtime failed. Its stdout omitted underlying runtime details and explicitly requested `--output-style=static`. Root copied the actual runtime task output verbatim before shelving.

| Evidence read | Actual finding | Limit |
| --- | --- | --- |
| Task-state `gate1_lint.log` / `.meta` | `status=0`; two meaningful uncached lint tasks succeeded | Reuse unchanged relevant inputs; lint the changed shared config and rerun affected lint only when relevant inputs change. |
| [Runtime task output](runtime-test-failure.log.gz) | 5 failed / 2 passed files (7); 14 passed tests. Every failed component suite reports unresolved `@sneat/extension-calendarius-ui` | Five suites failed before collecting tests. Not a passing runtime gate. |
| [Full aggregate stdout](gate1_test.log.gz) and [exact metadata](gate1_test.meta.gz) | Exit 1, uncached test gate failure | No Angular build, landings, Go or cache-restoration pass may be inferred. |
| [Actual UI task output](ui-test.log.gz) | 62 passed files, 236 passed tests; no coverage parse-exclusion diagnostic. Statements 31.21% (1512/4844), branches 43.16% (1016/2354), functions 39.56% (364/920), lines 34.21% (1369/4001) | Successful UI task in a failed aggregate. Shared config changes affect UI, so it must pass again with corrected bytes. This is not final aggregate coverage proof. |
| Preserved `task_hash_sensitivity_proof.json` | All four `test` / `vite:test` hashes changed and restored for shared-base SHA256 `5714bfa7d88b82a9ff97ac8df7751adcd4576e129a42dfa09c071580547fe1b3` | Valid bounded input proof for those bytes; no cached task or artifact-restoration experiment passed. |

UI raw output was read from `/home/ai/.nx/3f3f653ccff21cd7/cache/terminalOutputs/17055039388226991613`; it is historical uncached execution output, not a cache-hit claim. At R3 inspection the UI coverage summary existed and matched those totals; runtime's summary was absent. Runtime output identifies six files excluded after TypeScript parse failures:

| Runtime source relative to `src/` | Raw diagnostic example |
| --- | --- |
| `lib/provide-calendarius.ts` | `Expected function body` at typed `provideCalendarius(): Provider[]` |
| `lib/pages/new-happening/new-happening-page.component.ts` | Expected semicolon at typed field |
| `lib/pages/calendar/calendar-page.component.ts` | TypeScript modifiers/types rejected (12 parser errors) |
| `lib/testing/test-utils.ts` | TypeScript syntax rejected |
| `lib/pages/payment-offer/payment-offer-page.component.ts` | Type alias rejected |
| `lib/pages/happening/happening-page.component.ts` | `public` modifier rejected |

The `.gz` files are binary archives of exact original bytes, including ANSI sequences and CRLF where present; no report text was trimmed or rewritten for whitespace checks. [Evidence manifest](evidence.json) records original bytes/SHA256, archive hashes, source hashes and preservation identities. Gzip decompression must reproduce the originals exactly. External reports remain Root-owned and unchanged.

## Preservation and shelving

Root's read-only private evidence directory is `/home/ai/.wb/reports/cm-peer-groups-park/cal-quality-first-config-attempt-preserved/`. Its `manifest.json` records `2026-11-10T12:51:31.802440+00:00`, original head, four exact config copies/hashes and patch SHA256 `4d2901f32715f380a2209be10d1812d2815e874a71bb2a17c25957a5253f6502`. Root independently copied source bytes/hashes, then atomically stashed only the four shipping configs as `af00727a545b56bcd91b88cb16b8d0e1e1746d29`. The stash and independent backup retain the failed attempt.

Author independently compared all four current config bytes with `git show HEAD:<path>`: each equals the `8c1dc83086b321e782cec9149a71dc1b01aa19a1` baseline. No shipping config, stash or latch was changed. The live and preserved `STOP_LATCH` remain active; the preserved latch says `Gate gate1_test failed with exit code 1`. All private evidence and pre-existing raw Round1/2 review bytes are hash-checked unchanged. The changed parent review log clarifies current stage without rewriting historical raw reports or Round2's archive README.

## Source diagnosis

Sources below are **installed in this checkout**, read without executing dependencies. Prefix each package-relative path with `frontend/node_modules/`. Exact SHA256 values are in [evidence.json](evidence.json). Version package manifests report Nx 24.0.5, Vite 8.3.6, Vitest / coverage-v8 5.1.0 and Analog 2.9.6. Untracked dependency paths are literal provenance, not Markdown links to synthetic tracked sources.

| Source and line | Source behavior and implication |
| --- | --- |
| `@nx/vite/dist/plugins/nx-tsconfig-paths.plugin.js:5–14` | The export is explicitly an inert stub; `nxViteTsPaths()` only warns and returns `{ name: 'nx-vite-ts-paths' }`. It has no resolver. Keeping its call cannot resolve workspace paths. |
| `vite/dist/node/index.d.ts:2650–2659`; `dist/node/chunks/node.js:29170–29208` | `resolve.tsconfigPaths?: boolean` is supported, default false, and passed to the native resolver. Installed code at `37598–37599` recommends `resolve.tsconfigPaths: true` in place of third-party path plugins. |
| [TypeScript paths](../../../../../frontend/tsconfig.base.json), [Angular tsconfig](../../../../../frontend/tsconfig.angular.json), [runtime spec config](../../../../../frontend/libs/extensions/calendarius/runtime/tsconfig.spec.json), [UI spec config](../../../../../frontend/libs/extensions/calendarius/ui/tsconfig.spec.json) | Both library config chains extend frontend's base. It maps the UI and runtime aliases to their existing workspace `src/index.ts` files. Spec configs start with specs/declarations and setup, not all runtime source. A resolver fix does not broaden compiler root files. |
| `vitest/dist/chunks/cli-api.COfZo8lK.js:7340–7382` | `transformFile` uses the project's Vite environment unless the module runner is disabled. `createUncoveredFileTransformer` uses **client** for happy-dom, tries matching projects/root and catches transform errors. Node type stripping is for a different runner path; changing isolation/runner is not the repair. |
| `@vitest/coverage-v8/dist/provider.js:76–80,121–160,225–240` | Explicit `coverage.include` adds untested files. `getSources` catches a rejected transform and reads the original file if code is absent. `remapCoverage` calls `parseAstAsync(result.code)`, catches parse errors, logs `Excluding it from coverage` and returns an empty map. The saved stack is this remap path; its raw TS is consistent with fallback after a rejected transform, whose hidden exception is not logged. This is not an intentional exclusion. |
| `@analogjs/vite-plugin-angular/src/lib/angular-vite-plugin.js:202–217,585–597` | With the normal compilation path Analog sets Vite Oxc to `config.oxc ?? false` (and analogous esbuild behavior); no base override exists. On a file absent from its emitted Angular program, the transform returns without code, warning only for Angular decorators. With no fallback transformer, TypeScript may remain raw or fail import analysis. |
| Same Analog source `:113–116,964–1001,1040,1095–1106`; `angular-vite-plugin.d.ts:14–28` | Output is looked up by normalized filename; root names begin with `readConfiguration(tsconfig).rootNames`. The supported `include?: string[]` option means additional compilation files. Include results are merged into root names; `jit: false` still creates an `NgtscProgram`. |
| Same Analog source `:713–724` | `findIncludes` normalizes `workspaceRoot`, concatenates `${workspaceRoot}${glob}`, then globs absolute files. Thus `workspaceRoot: dirname`, `include: ['/src/**/*.ts']` precisely anchors each library's source independently of process cwd. |

**Relationship between errors:** the five failed suites identify the missing alias resolver directly; their page/test-utils import failures can also reject coverage transforms, which Vitest then hides behind raw-source parse errors. Separately, the untested [provider](../../../../../frontend/libs/extensions/calendarius/runtime/src/lib/provide-calendarius.ts) has executable code and types but no spec import into its source/barrel chain; CodeGrapher confirms its only indexed import is the runtime public barrel. The spec config's narrow roots plus Analog's source behavior expose an independent coverage transformation gap for untested source outside that program. This is a source-based inference about the program gap, not a new runtime reproduction or a captured hidden exception for each file. The provider itself imports the UI alias too, so both mechanisms can affect it. The saved output cannot distinguish every swallowed transform error. Claiming that path resolution alone has proved all coverage fixed would exceed the evidence.

No external dependency defect or need to upgrade/patch dependencies has been established. V8's error-swallowing behavior explains the misleading exclusion symptoms; the supported resolver and compiler-include settings address the identified config gaps. Their sufficiency must be demonstrated by direct transforms and actual full affected suites/coverage under identical installed versions. Any remaining error stops for a sourced scope revision, before any additional shipping file/dependency change or implementation review.

## Exact proposed correction and unchanged policies

The [plan's file table](../../README.md#file-scope-and-effective-configuration) still names only four shipping files. Retain the original `nx.json` inference/alias/input changes, both project target-block deletions and shared path anchoring / obsolete `coverage.all` removal. Add only these settings within the same shared [base config](../../../../../frontend/vite.config.base.ts):

```ts
// Remove nxViteTsPaths import and its plugins entry.
resolve: {
  tsconfigPaths: true,
  // Existing dedupe and alias settings remain.
},
plugins: [
  angular({
    jit: false,
    tsconfig: './tsconfig.spec.json',
    workspaceRoot: dirname,
    include: ['/src/**/*.ts'],
  }),
],
```

This is a reviewable plan excerpt, not implemented code. Analog include widens **compilation** to the already-selected source universe; it does not widen test selection or exclude untested source. Keep all 69 unit files (7 runtime / 62 UI), 2 Playwright specs, AOT, setup, isolated threads, happy-dom, dependency inlining, test/coverage globs, five coverage reporters, suite floors **18/19/0/9**, shared CI **25%**, Go **100%**, real lint and Angular production packaging. No tests are deleted/skipped, no threshold/exclusion/dependency change, blanket Oxc fallback, fast compilation, JIT or runner weakening is authorized. No tsconfig or package/lock edit is proposed. Unchanged manifest/store/runtime proof can be retained; final WB's prescribed checks still run.

## Private verification requirements found by Root

These are requirements for a later approved attempt, not author-verified fixes. The preserved `driver.py` already has a during-run floor watchdog and preload; saying they are missing would be inaccurate. Their current behavior is insufficient:

| Read-only source | Specific gap | Required correction / independent proof |
| --- | --- | --- |
| Preserved `driver.py:64–75,178–189` | Monitor stops at leader exit, KILL depends on `proc.poll()`, and cleanup is leader-dependent; `watchdog.stop()` is never joined | Track owned group/descendants independently, TERM/KILL survivors after wrapper exit, verify cessation, join before accepting results and retain timestamped minima. Fault proof must cover early leader exit and a descendant ignoring TERM. |
| Preserved `driver.py:40–49,66,216`; task-state phase scripts use many `peak_bytes=0` calls | During-run/post checks are floor-only; no complete measured remaining-peak ledger | Before every phase and between phases enforce floor plus measured remaining peak across worktree/tmp/store; preserve ledger and observations. Zero requires measurement, not a default. Monitoring must protect remaining headroom too. |
| Task-state `guards/bin/{pnpm,node,go}` | Each checks latch then `exec`s a real executable; it does not enforce capacity, capture child status or latch its failures | Correct wrappers and outer monitor must protect internal WB children, with unchanged argv and actual child status. Preserve bytes/hash and verify independent refusal after failure. |
| Preserved `preload.js:8–11,25–30` | Realpath errors fall back; append errors are silently swallowed; no executable hash is recorded | Fail closed on identity/log failures. Record gate id, pid/ppid, version, realpath, binary hash, cwd and argv for actual gate children; validate those receipts, not file existence. |
| Preserved `driver.py:292–298`; task-state `run_gate1.py` and `run_gate2_to_6.py` | A final checker exists but invocation alone does not establish all statuses; early exits can omit final phase ledger | Check every returned result/exit and mandatory subcheck; persist receipts/aggregate in `finally` on every exit. Required skips fail. Persistent latch prevents later phases across processes and wrappers. |
| Task-state `phase4_task_hasher.py:38–73` | Modified probe can exit or assert before the success-path restoration | Put exact-byte restore and hash verification in `finally`, fault-prove restoration after a failed probe, and latch if restoration fails. |

Do not remove the current latch. A later approved attempt must retain the failed receipt/latch unchanged and explicitly record exact corrected cause/config hash, guard corrections, approved scope and rearm/attempt identity before rerunning the failed gate. A generic reset to continue phase 2 is forbidden. The original cooperative child-control receipt proves only that its particular parent/child terminated on TERM; it does not prove these corrected requirements. Independent inspection and cheap owned-child/injected-capacity fault receipts must precede artifact gates. No real disk exhaustion or broad process killing is authorized.

## Verification selection and independent gates

Retain successful acquisition/frozen installs, meaningful lint and earlier bounded probes with their exact hashes and limitations. Recheck identity/store/capacity before reuse. Only rerun lint with changed relevant inputs: changed shared-base lint is necessary; unchanged library lint is not repeated gratuitously. Shared Vite settings affect both libraries, so the retry requires one full uncached `test --all --skip-nx-cache --output-style=static`, with actual task logs, all 69 specs and meaningful coverage. Before it, the bounded direct resolver/transform probe in Task 2 must expose errors without V8's catch/fallback. Fresh graph/path/hash checks use corrected bytes and finally restoration.

Coverage must not drop any of the six files above. Require original-source mappings and executable statement/line entries, zero execution for genuinely untested statements, and reconcile the preserved coverage universe including UI. Any parse-exclusion diagnostic fails even with a zero process status. Both fresh coverage-summary/LCOV pairs, suite floors and positive instrumented line totals must pass. The source diagnosis alone cannot satisfy coverage.

Then retain every normal gate: one Angular production build; shared LCOV 25% aggregate and peer guard; one Go instrumented coverage run plus vet/build and 100% check; complete Astro build **and** assembler with shell/home and redirect content comparisons; one two-project cache-enabled `vite:test` seed/replay with actual **2 LOCAL** hits, no new Vitest execution and byte-identical restoration of both absent coverage directories. Cached terminal text can contain old Vitest logs; use child/process receipts to establish no execution. No duplicate suite-seed loops. Preserve absolute runtime/store/cache/tmp/guard identities and capacity minima, per-phase statuses and aggregate.

Independent code review must examine the exact implementation diff and full raw receipts, including private verification aids. After approval Root alone performs integration and the **real final WB aggregate plus combined SpecScore/document lint**. This main-based author lane has no `specscore.yaml`; no local imitation, source-only success, Root/self summary or passing earlier task can waive that combined gate. Plan/task status remains Draft/planning; no Complete claim is made.

## Author checks and limits

R3 author checks are documentation/source checks only: existing CodeGrapher status/query/node with inline source; baseline byte comparison for four configs; hash preservation of private directory/live latch and all pre-existing raw review docs; deterministic gzip round trips against original runtime/aggregate/UI logs; source citation/path/line bounds and relative documentation links; unchanged Root strict anchor checker; whitespace, doc-only scope and policy assertions. Exact check outcomes are recorded with the handoff. Root owns publication and new reviews after this session stops.

**Actual results:** the native documentation checker passed preservation hashes for **24 pre-existing files**, all **4** archive round trips, all four config/baseline comparisons, installed-source receipt hashes and stash presence; **36** relative documentation links resolved. New/changed text passed whitespace checks and `git diff --check`; the pre-existing Round2 `astra.txt` EOF without a newline was detected and preserved byte-for-byte. Root's unchanged `/home/ai/.wb/reports/cm-peer-groups-park/anchors.py` returned **`broken: 0`**. Scope contained only plan/review documents and raw archives (plus unchanged pre-existing Round2 docs). Draft/planning, correction/policy/gate assertions and **7/62** source inventory passed. `specscore.yaml` absence was verified; no full/combined SpecScore lint is claimed or rerun here.

No installs, acquisition, Vite/Nx graph execution, direct transform probes, suites/builds/cache experiments, private-runner fixes, dependency upgrades, contacts/reviews/delegation, latch/stash changes, commits, pushes or PRs ran in R3. No execution uses another checkout's node_modules. Source support and historical passing receipts do not prove the corrected runtime/coverage, monitor/guard behavior, integration or combined SpecScore result. Those remain explicit pending evidence.

## Open Questions

No implementer choice is left open. Runtime sufficiency of the exact correction and safe private verification remain to be established after new independent plan approval. Any residual failure must latch and return for sourced review before expanding scope.

---
*This document follows the https://specscore.md/plan-specification*

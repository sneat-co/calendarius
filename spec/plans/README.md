---
format: https://specscore.md/plans-index-specification
---

# Plans

| Plan | Status | Source | Date | Owner |
| --- | --- | --- | --- | --- |
| [validation-prerequisites](validation-prerequisites/README.md) | Draft | none | 2026-11-10 | Sol |

Round2 independently approved head `8c1dc83086b321e782cec9149a71dc1b01aa19a1`; its first implementation failed the full frontend test gate. Round3 identified Vite alias and Analog include config requirements. Round4 incorporates the source-backed test helper project membership diagnosis: `frontend/libs/extensions/calendarius/runtime/tsconfig.spec.json` includes `"src/lib/testing/**/*.ts"`, and probe server adds `ws: false` while verifying both workspace aliases across both real importers (`provide-calendarius.ts` and `test-utils.ts`). Astra independently approved the R4 amendment (0B/0M/0m; plan SHA256 `4b9db30956a8e4416c163f966c11dfd7be17d6606c3c2e3eceea75bc10004e9a`, review SHA256 `809be38b379456a864e4b4138b9be71cca624cba415fad31137843bed869569f`). Execution rearm remains strictly blocked until Root prepares and reviews a declarative source-contract repin. [Review evidence and dispositions](validation-prerequisites/reviews/README.md) retain all rounds. After independent code approval and integration, append a plans row to the existing root specification Contents without replacing group-source entries; the final real WB aggregate and combined SpecScore lint remain mandatory.

R10 amends the validation profile to `NX_DAEMON=false NX_CACHE_PROJECT_GRAPH=true`: native Nx graph metadata must reach the Angular package executor child. Actual R9 Task2 proved all three declaration-only AOT emissions/maps, and all 69 files / 261 tests plus coverage reconciliation passed; production build then failed before Angular compilation because no graph was persisted. Task-result cache bypass, exact source/hash restoration, all floors and the one cache seed/replay remain unchanged. Fresh execution under the amended profile remains unproven; retained earlier passes confer no new gate credit.

## Open Questions

None at this time.

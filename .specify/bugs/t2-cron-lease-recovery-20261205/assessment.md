# T2 cron lease recovery assessment

## Verdict

Verified on clean `6a9f637844b039150179c6722019255c920d354e`: seven selected top-level tests, 16 failing parent/subtest events and one package failure. Every started test terminated. No patch, panic, race or default model request was present. Evidence: workspace `internal-docs/t2-acceptance-20261205/user-cron-recovery-red-152831.{json,log,patch}` and `user-cron-recovery-red-audit.json`. Log SHA256: `94e67ddee7d647bff22af60ebfed1a4c4e1eb07570ed1f0cc485064763e34add`.

## Root causes

1. Scanner selection uses `started_at`; execution and claims use token leases. Legacy running rows without `started_at` are selected but cannot be claimed. Valid leases must remain authoritative even when `started_at` is old.
2. `RunBatch` replaces every source lookup error with a missing-source message, losing SQLSTATE 40001. Deleted-source batches return before claiming or finishing and repeatedly occupy the first recovery page.
3. Source locking excludes soft-deleted rows. Orphan cleanup needs a tenant-bound claim and token-fenced terminal write without ingestion or a missing source summary update.
4. `ResumeBatches` reports success after all execution errors, including failed persistence. Durable failed crawl outcomes must be distinguished from errors leaving work recoverable.
5. Restart readiness blocks in an update callback inside the outer claim transaction, before commit. The fixture also expires `started_at` instead of the current lease.
6. The persistent-queue fixture requires execution while the same source already has active work. Separate the active source and retain explicit same-source blocking coverage. Orphan completion takeover must replace `lease_token`, rather than treating `started_at` as the current fence.

## Files likely to change

- `user-server/internal/aiagent/knowledge/repository/kb_crawler_jobs.go`
- `user-server/internal/aiagent/knowledge/service/kb_crawler.go`
- `user-server/internal/pkg/cron/kb_crawler_recovery_test.go`
- `user-server/internal/aiagent/knowledge/repository/kb_crawler_jobs_test.go`, only if coverage cannot be expressed through the existing synthetic PostgreSQL fixture.

The scanner and old repository entry points were inspected; no change outside this list is currently needed.

## Repair hypothesis and regression

Use a lease-aware recovery predicate, with `COALESCE(started_at, created_at)` only when no lease exists. Preserve source-before-batch locking for live sources. Claim missing/deleted-source work without crawling, then condition its failure write on tenant, running status, token and unexpired lease. Preserve transient source/finish errors. Resume should continue after durable failed outcomes and report persistence failures.

Cover valid old-start leases, expired fresh-start leases, legacy null starts, same-source serialization, soft/hard-deleted orphan progress, two-worker claims, token takeover during finalization, transient errors and child-process termination after a committed claim. Retain tenant and bounded cleanup-context assertions.

Use the isolated runner and resource gate for the targeted set, full cron package, affected crawler service/repository/controller tests, vet and repeated race checks. Independently review, commit locally, validate the then-current main combination, integrate serially and run actual-main regression before closing this module. No push, deployment, production write or credential/configuration change is authorized.

## Workflow availability

`docs/standards/SPEC-KIT-WORKFLOW.md` was read. Its referenced `.specify/extensions/bug/commands/speckit.bug.*.md` command bodies are absent from this checkout and the available workspace/configuration search. Follow the documented assess/fix/test boundaries directly.

## Additional verified causes

Repeated race execution exposed a separate migration fixture defect: `NewTestDB` only registered the legacy batch model, leaving page records and the migrated batch schema between iterations. The second and third executions failed with SQLSTATE 23505 on `uidx_crawl_page`. Resetting the two owned test tables through the existing `testutil.ResetSchema` restores both the old migration starting point and empty page data; the three-repeat regression passed.

Independent review identified two concurrency gaps in the first repair. A competing worker could advance a selected batch before the executor reread, making a benign stale selection abort unrelated due-source scans. A physically missing source had no row to lock, allowing recreation after the absence check but before finalization. Deterministic regressions reproduced all five parent/subtest failures in `user-cron-concurrency-review-red-154935`, with complete terminal events and stable source. Error classification now preserves the public text while identifying contention, and the orphan terminal UPDATE checks live-source absence in the same SQL statement as the token/lease fence.

The final four-file source patch is `5de0dfc6f0f7596a6b94cc676bee8686b6b2ca130d8b7cdd05742119dfd91c2c` against `6a9f637844b039150179c6722019255c920d354e`. Both new regressions passed; complete cron, affected crawler tests, vet, repeated race and build passed with matching source. Independent follow-up review reported 0 Critical / 0 Important / 0 Minor. Local commit, latest-main combination validation and actual-main regression remain separate acceptance steps.

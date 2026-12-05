# Bug Verification Preparation: Lead notification correlation

- **Slug**: lead-notification-correlation-20261205
- **Prepared**: 2026-12-05
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial — static preparation only; runtime tests not run and production source unchanged

## Summary

The source defect is identified and the regression source is authored before implementation. The parent's resource gate prohibits Go build/test/vet and other heavy work in this child session. No failing assertion, passing regression, compilation success, saved test-database row, or online repair has been observed.

## Checks Performed

| Check | Command / Action | Result | Notes |
| --- | --- | --- | --- |
| Supplied evidence | Parsed the complete provided T7 JSON locally | inspected | HTTP 200/code 0 recorded for delivery, clues, and notifications; no new network call |
| Root-cause trace | Read sender, business notifier, service, model, repository, and existing tests | inspected | Sender drops the identifiers; the existing downstream path passes metadata through |
| Test source formatting | `gofmt -d user-server/internal/service/lead_notify_correlation_test.go` | pass, formatting only | Exit 0, empty output; no compilation |
| Production source preservation | Compare bytes with `git show HEAD:user-server/internal/service/lead_notify.go` | pass, byte comparison only | `Production source unchanged: True` |
| New-file whitespace and scope | `git diff --no-index --check -- /dev/null <exact-file>` for each of the four new files; file/scope inspection | pass, static only | All four files present, zero whitespace diagnostics; tracked changes empty, only the owned test is visibly untracked, three reports explicitly confirmed ignored |
| RED | Command below | not-run | Parent resource slot required |
| Implementation / GREEN | Minimal source change and same command | not-run | Observed RED required first |
| Database round trip | Focused full-new-test command below | not-run | Dedicated local PostgreSQL and approved credentials required |
| Related regressions | Related command below | not-run | Parent schedules the same resource slot |
| Graphify refresh | Repository rebuild | not-run | Heavy/outside owned output paths; parent owns integration |
| Browser / production / real outbound | No actions | not-run | Excluded from this child's authorization |

## Exact Parent Commands — Not Executed Here

Run from:

`/Users/xiaofang/worktrees/hivemtk-lead-notification-correlation-wt/user-server`

First RED command, selecting only the database-free sender contract test:

```sh
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestDefaultLeadNotifySenderCorrelationMetadata$' -count=1 -timeout=5m -v
```

Expected assertion on the unchanged baseline, **not observed output**:

```text
notification correlation metadata is not valid JSON: unexpected end of JSON input; metadata=""
```

The test contains five subcases. The same real sender is called in each; no metadata implementation exists in the notifier recorder. First observe a behavioral assertion failure before editing `lead_notify.go`. If the command fails to compile, runs no matching tests, times out, or fails in setup, correct the test/setup within the authorized scope and rerun RED; do not count that failure as reproduction.

After the minimal implementation, rerun that exact command for GREEN. Then run all six new test functions, including persistence:

```sh
CI=1 GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestDefaultLeadNotifySenderCorrelation' -count=1 -timeout=5m -v
```

The related regression selection also includes existing lead notification enqueue/delivery/durable/route semantics and business-notifier tests:

```sh
CI=1 GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestDefaultLeadNotifySenderCorrelation|TestLeadNotify|TestT05_LeadNotify|TestNotifyBusiness)' -count=1 -timeout=10m -v
```

`-run` limits execution, not compilation of the service package and all its test files. `-p 1` and `GOMAXPROCS=2` constrain different forms of compiler/runtime concurrency; they do not replace the parent's machine-wide resource scheduling. No custom cache, dependency installation, or toolchain download was attempted in this child session.

## Dependencies and Safety Boundaries

- Existing module dependencies and the repository's Go toolchain; new imports are standard-library packages plus existing model/tenant/testutil/repository packages.
- The persistence test uses `testutil.NewTestDB` with only `Notification` and `LeadNotifyOutbox`. It creates/reloads synthetic rows in a process-slot test database; there is no production migration or historical update.
- Approved test database configuration must already be supplied by the parent. `POSTGRES_TEST_DSN` can provide the dedicated connection, or use the existing `POSTGRES_TEST_HOST`, `POSTGRES_TEST_PORT`, `POSTGRES_TEST_USER`, and `POSTGRES_TEST_PASSWORD` variables. The helper also accepts its existing password fallback, but this task does not read or expose credential values.
- The helper validates base database `user_db_test`, loopback host, and the dedicated fast instance port (8217 by default, or the declared `USER_POSTGRES_TEST_HOST_PORT`). It rejects production/other database names, `PGSERVICE`/`PGSERVICEFILE`, unsupported endpoints, and missing credentials before connecting. Do not work around these gates or use the business database.
- `CI=1` is local to the proposed command and makes an unreachable database fail instead of silently skip. A skipped or setup-failed persistence test is not verification.
- Every new test installs/restores the global notifier and the external dispatch hook. The real hook is replaced with a synchronous in-memory recorder, so tests do not call Telegram, Feishu, or another real messaging endpoint. The persistence test also restores tenant mode through cleanup.
- No `t.Parallel` is used because these seams are process globals. The existing service `TestMain` remains unchanged.

## Test Inventory

| Function | Boundary |
| --- | --- |
| `TestDefaultLeadNotifySenderCorrelationMetadata` | Exact four keys/types/version; clue/event identity; JSON escaping; uint64 precision; empty legacy IDs; unchanged model fields and intent; one successful hook call |
| `TestDefaultLeadNotifySenderCorrelationMetadataPersists` | Real saved outbox → sender → notification service/repository → notification list, including tenant and zero platform source ID |
| `TestDefaultLeadNotifySenderCorrelationWriteFailure` | One failed `Create`, exact `站内通知写入失败`, no hook dispatch |
| `TestDefaultLeadNotifySenderCorrelationUnavailableNotifier` | Exact `站内通知写入失败` and no hook dispatch when no notifier is installed |
| `TestDefaultLeadNotifySenderCorrelationInvalidRecipient` | Six invalid-recipient inputs; exact `站内通知收件人非法`; no creation or dispatch |
| `TestDefaultLeadNotifySenderCorrelationNilIntent` | Exact `nil notification intent`; no creation or dispatch |

## Output Excerpts

Actual lightweight output:

```text
Production source unchanged: True
Production source SHA256: 5dd2a5c2831e388353b78e2b5f69f5943ccca9728a36bba30cba0e4a1ff54c30
gofmt check: exit=0, diff_bytes=0, stderr_bytes=0
Tracked paths changed: []
Visible untracked paths: ['user-server/internal/service/lead_notify_correlation_test.go']
New test source: six top-level test functions; no parallel test calls or explanatory comments
Supplied evidence delivery {'status': 200, 'code': 0, 'returned': 3}
Supplied evidence clues {'status': 200, 'code': 0, 'total': 21, 'returned': 21}
Supplied evidence notifications {'status': 200, 'code': 0, 'total': 54, 'returned': 20}
Returned notifications all metadata absent: True
Returned notifications all local with source_msg_id 0: True
```

No Go test output exists for this task yet.

Each new-file whitespace comparison returned exit 1 with zero diagnostic bytes: with `--no-index`, the new file differs from `/dev/null`. The first verification wrapper incorrectly required exit 0 and stopped on the first file despite empty diagnostics. Only that read-only wrapper was corrected to distinguish an added-file difference from a whitespace/error diagnostic, then all four exact files and the remaining scope checks were checked successfully. No source change or suppressed diagnostic was used to obtain that result.

## Residual Risks

- Tests have not been compiled or executed. The database safety/setup path and callbacks have only been inspected; neither database readiness nor runtime fixture compatibility is verified.
- The additive proposal covers future notifications. Existing empty metadata remains unchanged, including all timing/content candidates in the supplied evidence.
- The new persistence regression stops at the repository list path. Worker/delivery state-machine regression coverage is selected from existing tests; browser/HTTP/production association requires the parent's separate verification.
- The source contract stores `outbox_id` as the model's uint64 JSON number inside a JSON string. Any future JavaScript consumer requiring integer precision beyond 2^53 must use an appropriate parser or a separately versioned representation; no current UI consumer is added here.
- Reports are ignored locally and must be explicitly preserved by the parent at integration. No shared Git configuration was changed and no file was staged.

## Recommendation

Hold implementation until the parent grants the resource slot and observes the expected metadata assertion RED. Then apply the bounded producer change, obtain GREEN and real database/related-regression results, and let the parent handle integration and controlled online acceptance. Do not close T7 or mark this bug fixed based on preparation/static checks.

## Parent verification update — 2026-12-05

**Current result: candidate verified; integration and online acceptance remain open.** The unexecuted commands and risks above record the original preparation stage and are superseded for local execution by the following observed results.

| Check | Observed result | Evidence in outer `internal-docs/t2-acceptance-20261205/` |
| --- | --- | --- |
| RED on unchanged producer | Exit 1; all five metadata subcases failed, plus their parent test; no skipped tests | `lead-correlation-red-20261205-191342-191343.json` |
| New regressions, including persisted metadata | Six top-level tests and 17 passing events; exit 0; zero failures/skips | `lead-correlation-green-20261205-2007-verification.json` |
| Related sender/outbox/notification selection | Three packages, 45 top-level tests and 67 passing events; exit 0; zero failures/skips | Same GREEN verification record |
| Build and vet | Both exit 0 for service/repository/controller/router | Same GREEN verification record and referenced stage logs |
| Static gates | API contract strict, layer boundary, tenant-context writes, seam guard, async global reads, test nil dereferences, and text encoding all exit 0; gofmt and diff checks also pass | `lead-correlation-static-20261205-2011-verification.json` |
| Independent review | No critical or important finding on the exact verified files; no reviewer test rerun | Same static verification record |
| Candidate commit | `ff657782a0d8dd793bbca34bcba7534a408714eb`; clean after the two-file implementation commit | `lead-correlation-candidate-commit-20261205-2012.json` |

The controlled runner invoked actual Go tests with `-count=1 -p 1 -timeout 600s -json`, loopback-only network access, and the dedicated PostgreSQL test database. Source inputs were stable across execution. The verified producer SHA256 is `9c57aa351fac415a3685d1458df85e775317ed3de506b7213b746ebfe40d83f1`; the regression SHA256 is `56d039ccb7ed29a909fa2838b609bd8f6e06363f3c8b27146a32aa4fd8ee7bc5`. Both were rechecked before this report update.

This evidence does not prove a live outbound send, a full HTTP/browser journey, a historical-notification backfill, or a natural production chain after deployment. Those boundaries remain in the original audit checklist. No real message, production business write, or MSG-01 replay was performed for this verification.

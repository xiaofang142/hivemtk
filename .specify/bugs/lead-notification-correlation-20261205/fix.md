# Bug Fix Preparation: Lead notification correlation

- **Slug**: lead-notification-correlation-20261205
- **Prepared**: 2026-12-05
- **Assessment**: ./assessment.md
- **Status**: Production fix not applied; parent-controlled RED is pending

## Summary

The assessment and six focused regression test functions are prepared. `user-server/internal/service/lead_notify.go` remains byte-for-byte identical to the assigned baseline. There is no observed RED, implementation, GREEN, or production-resolution claim.

## Changes

| File | Change | Notes |
| --- | --- | --- |
| `user-server/internal/service/lead_notify_correlation_test.go` | Added test preparation | Five metadata subcases, a real database round trip, and write-failure/unavailable-notifier/invalid-recipient/nil-intent controls |
| `.specify/bugs/lead-notification-correlation-20261205/assessment.md` | Added assessment | Root cause, evidence limits, metadata contract, ownership, and execution gates |
| `.specify/bugs/lead-notification-correlation-20261205/fix.md` | Added preparation report | Explicitly records that no production fix has been applied |
| `.specify/bugs/lead-notification-correlation-20261205/test.md` | Added verification handoff | Unexecuted RED/GREEN commands, dependencies, and lightweight check results |

## Proposed Production Change After RED

Change only the existing `in_app` branch in `defaultLeadNotifySender.Send`:

1. Add the standard-library `encoding/json` import.
2. Keep nil-intent and recipient validation in their current order and preserve their exact errors.
3. Marshal an explicit typed value containing `schema_version="hivemtk.lead_notify.v1"`, `outbox_id=item.ID`, `clue_id=item.ClueID`, and `event_id=item.EventID`. Do not serialize the full intent, convert the ID through floating point, or add `omitempty` to the identifiers.
4. On a marshal error, return the existing `站内通知写入失败` error. The selected string/uint64 fields are JSON-encodable, so this is a defensive branch rather than a newly expected failure mode.
5. Add `Metadata: string(encoded)` to the existing notification literal. Keep every existing literal field and the `NotifyBusiness` call unchanged.

Do not alter `processClaimed`, recipient selection, route resolution, external channels, persistence models, migrations, delivery state, retry behavior, idempotency, or historical rows. Do not add production test seams or substitute a test-only sender for the default sender under test.

## Tests Added

All functions are in `user-server/internal/service/lead_notify_correlation_test.go`:

- `TestDefaultLeadNotifySenderCorrelationMetadata`
- `TestDefaultLeadNotifySenderCorrelationMetadataPersists`
- `TestDefaultLeadNotifySenderCorrelationWriteFailure`
- `TestDefaultLeadNotifySenderCorrelationUnavailableNotifier`
- `TestDefaultLeadNotifySenderCorrelationInvalidRecipient`
- `TestDefaultLeadNotifySenderCorrelationNilIntent`

The metadata test asserts the literal version and exact four-key contract independently of future production constants. It covers distinct event/clue identifiers, an already-resolved upstream fallback, escaped strings, IDs above JavaScript's exact integer range, the full uint64 boundary, and legacy empty identifiers without imposing a new sender validation rule.

The persistence test saves and reloads an outbox row, calls the real default sender through `NotifyBusiness`, `NotificationService.Create`, and `NotificationRepository.Create`, then reads the notification through `NotificationRepository.List`. It checks metadata from the saved row, tenant context, unchanged presentation/type/source/recipient, database identity/timestamps, zero `SourceMsgID`, and the local hook recorder. It does not claim to exercise the worker/delivery audit state machine or the HTTP/browser layer.

## Local Verification

- `gofmt -d user-server/internal/service/lead_notify_correlation_test.go` returned no formatting diff.
- A byte comparison against `git show HEAD:user-server/internal/service/lead_notify.go` reported `Production source unchanged: True`.
- Baseline/current production source SHA256: `5dd2a5c2831e388353b78e2b5f69f5943ccca9728a36bba30cba0e4a1ff54c30`.
- The complete new test file was read back and manually reviewed. No test compilation or execution has occurred.
- Exact new-file whitespace checks found no diagnostics for all four added files. File-presence/ownership checks confirmed no tracked changes, only the owned test visibly untracked, and all three reports locally ignored. The `--no-index` exit-code handling correction is recorded in `test.md`; these remain static checks only.

## Deviations from Assessment

No remediation deviation. This report deliberately stops at preparation because the parent requires an observed RED before any production edit. It is not a completed fix report.

## Follow-ups and Ownership

1. Parent grants the Go resource slot and runs the exact RED command in `test.md` against the unchanged production source. An environment/compiler failure is not RED evidence.
2. After the expected metadata assertion failure is observed, apply the minimal change above within the owned production file.
3. Parent runs GREEN and the related sender/outbox/business-notification regressions with the dedicated test database available.
4. Parent owns any graphify refresh: a graph rebuild can write outside this task's file allowlist and was not run under the current no-heavy-command gate.
5. Parent reviews and explicitly stages the exact test/source/report paths. `.specify/` is locally ignored, so these reports require explicit force-add if they are to be committed; do not change shared excludes.
6. Parent owns the sole task ledger, commit, integration, push/deploy, browser checks, and any future online evidence. No child commit or external write was performed.

There are no registered extension hooks in the inspected product configuration; this worktree has no `.specify/extensions.yml`. No extension action is pending.

## Parent execution update — 2026-12-05

**Current candidate status: applied and locally verified.** The preparation statements above describe the child handoff before execution. The parent subsequently observed the expected empty-metadata assertion failure, applied the proposed bounded producer change, and committed the implementation and regression source as `ff657782a0d8dd793bbca34bcba7534a408714eb`.

The `in_app` branch now serializes exactly `schema_version`, `outbox_id`, `clue_id`, and `event_id` into `Notification.Metadata`. The version is `hivemtk.lead_notify.v1`. Existing recipient validation, notification fields, external-channel branches, delivery state, retries, and historical records are unchanged. No historical correlation was invented or backfilled.

The parent executed all six new top-level tests, producing 17 passing test events, and the related selection across service/repository/controller produced 45 passing top-level tests and 67 passing events. Both selections had zero failures and zero skips. Build and vet passed for service, repository, controller, and router. Seven selected static gates, gofmt, and the whitespace check passed. Independent read-only review found no critical or important issue on the exact production and test hashes; the reviewer did not rerun the tests.

Evidence is retained in the outer workspace `internal-docs/t2-acceptance-20261205/`: `lead-correlation-red-20261205-191342-191343.json`, `lead-correlation-green-20261205-2007-verification.json`, `lead-correlation-static-20261205-2011-verification.json`, and `lead-correlation-candidate-commit-20261205-2012.json`. Before this report update, the parent rechecked that both source files still matched the recorded verified hashes.

The database round trip used the dedicated local test instance; external dispatch was replaced with a local recorder. These results establish the candidate producer/persistence contract. Latest-main combination, actual-main regression, deployment, and natural message-to-notification evidence remain separate gates in the existing T2/T7 task. MSG-01's returned integration window permits the parent to continue; its completed production operations remain sealed.

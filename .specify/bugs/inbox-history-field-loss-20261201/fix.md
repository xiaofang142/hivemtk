# Bug Fix: Inbox projection and history envelope field loss

- **Slug**: inbox-history-field-loss-20261201 (resolved from conversation context)
- **Date**: 2026-12-01
- **Assessment**: ./assessment.md
- **Status**: applied; release verification pending

## Changes

- `inbox_t10.go` preserves boolean bridge markers and legacy string markers in the inbox projection. Missing, null and unsupported values retain the previous empty-string default.
- `inbox_ingress_persist.go` retains normalized occurrence time and supplied client sequence, conversation key and reply edges when persisting history. Optional time/sequence values remain NULL when absent.
- `inbox_t10_test.go` covers true, false, legacy strings, missing/null/unsupported markers and JSON serialization.
- `inbox_ingress_history_envelope_test.go` covers the complete ordering/reply envelope, timestamp-derived occurrence time and unknown-time preservation using the real PostgreSQL test harness.

## Root Cause

The inbox mapping asserted that `extra.bridge` was a string although the gateway produces booleans. The history MessageHub mapping omitted fields that were already present on normalized events and on the persistence model. Both failures occurred at service mappings, so no schema or producer change was required.

## Validation So Far

The new regression tests failed before the source changes: boolean bridge values became an empty string and supplied history ordering/reply fields were absent. After the changes, the new tests and existing history direction, echo-deduplication, status and avatar regressions passed (`go test ./internal/service/ -run 'TestInboxT10HubProjection|TestPersistBridgeHistory_' -count=1 -v`, exit 0).

Build, layer boundaries, architecture, GORM-only, goroutine, lint and vet checks passed. The first full-suite run was terminated by the execution tool's 120-second timeout; a replacement run has an explicit longer timeout. The global audit reported 17 documentation links whose targets are not tracked; those paths are outside this fix. Final results will be recorded in `test.md`.

## Deviations

None. Changes are confined to the assessment's four Go files and required bug-workflow artifacts. No database history rewrite, new dependency, schema change, bridge edit or change to delivery/AI semantics is included.

## Follow-ups

- Complete the full-suite and clean-clone release gate, then record actual production revision, checksums, rollback point and health in the operations ledger.
- Check fresh production history for retained occurrence time when natural traffic arrives. Existing rows are not rewritten.
- Upstream scan timestamps, missing media URLs and occurrence-ID instability require their own source evidence; preserving fields cannot supply missing platform facts.

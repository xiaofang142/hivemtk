# Bug Test: Inbox projection and history envelope field loss

- **Slug**: inbox-history-field-loss-20261201
- **Date**: 2026-12-02 (UTC+08:00)
- **Assessment**: ./assessment.md
- **Fix record**: ./fix.md
- **Candidate**: `f2259cc806429f8fe52776d2966ff955369fd99c`
- **Verdict**: focused regressions pass; full release verification fails; deployment blocked

## Final scope and provenance

The candidate was committed and pushed to `gitee-upstream/master` and `upstream/master`. Verification used a clean clone of that exact commit, without parallel uncommitted changes. Subsequent commits on the shared master branch are not covered by these results.

The final commit contains six Go files and the original assessment/fix records:

| File under `user-server/internal/service/` | Final change |
| --- | --- |
| `inbox_t10.go` | Preserve boolean and legacy string `extra.bridge` values in the inbox projection; retain the existing empty-string default for missing, null or unsupported values. |
| `inbox_t10_test.go` | Test true/false values, legacy strings, missing/null/unsupported values and JSON round trips. |
| `inbox_ingress_persist.go` | Remove the explanatory comment added during this work. The history field mapping itself had already entered commit `3b8356683b272abadf25c3522c2c04ce70d8818c`. |
| `inbox_ingress_history_envelope_test.go` | Verify supplied ordering/reply fields, occurrence time derived from a supplied timestamp, and absent occurrence time when upstream supplied none. |
| `lead_history_scope_test.go` | Correct stale group-history expectations: group messages do not enter lead analysis; account, conversation and tenant isolation remain covered. |
| `webhook_batchc_tiktok_test.go` | Use direct-message fixtures for Douyin/TikTok platform-isolation and deduplication checks; explicitly check that stored group messages do not enqueue lead analysis. |

The last two files extend the four-file scope in the original assessment/fix records. Their original failures were reproduced on clean committed baseline `d870f8ad2` before those test-only corrections. No production group gate was relaxed. The original records are retained as written; their earlier dirty-worktree validation results do not supersede the clean-commit results below.

## Test environment

- Candidate clone: `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/msg/deploy-history-fields-20261201-2323`.
- Real PostgreSQL test service: `POSTGRES_TEST_HOST=127.0.0.1`, `POSTGRES_TEST_PORT=8217`; password supplied privately from the product environment and not recorded here.
- `EMBEDDING_ALLOW_FALLBACK=true`, `GOFLAGS=-p=1`; database suites ran sequentially.
- Candidate worktree was clean at the final focused test run.

## Focused regression results

Executed from the candidate's `user-server/` directory:

```sh
go test ./internal/channelgw ./internal/service \
  -run 'TestHistoryToEvent|TestLeadHistory_ProcessAccountDebounce|TestDispatchDouyin_LeadRowKeepsPlatform|TestInboxT10HubProjection|TestPersistBridgeHistory_' \
  -count=1 -v -timeout=180s
```

**Result: exit 0.** The run passed history item identity/extra conversion, avatar propagation/clamping, history occurrence/reply envelope preservation, unknown-time preservation, status/direction corrections, direction-conflict handling, occurrence-suffixed deduplication and echo protection, boolean bridge projection, and the two corrected lead-mining tests.

Evidence: `history-field-loss-clean-targeted.log` and `history-field-loss-clean-targeted.json` in the evidence directory below. Earlier RED/GREEN evidence for the new field regressions is recorded in `fix.md`; this final clean-clone run confirms the committed implementation.

## Complete suite and static checks

`make test-go` on the exact candidate completed at 2026-12-02 00:42:18+08:00 with **exit 2**, not a timeout. It ran `go test ./... -count=1 -p 1 -timeout 1800s` after the database authentication gate.

The completed log contains **58 top-level failing tests** across four packages:

| Package | Result |
| --- | --- |
| `internal/channelgw` | FAIL, 41.175s |
| `internal/controller` | FAIL, 127.840s |
| `internal/repository` | FAIL, 29.554s |
| `internal/service` | FAIL, 519.796s |

This count is extracted from unindented `--- FAIL:` records; nested subtests are not counted again. The full failure inventory retains test names, log line numbers and assertions.

| Check on the candidate | Exit | Result |
| --- | --- | --- |
| `go build ./...` | 0 | Pass |
| Layer boundary check | 0 | Pass; 1,849 non-test files, no cross-layer violations |
| Architecture script | 0 | Pass with existing interface-pattern warnings |
| GORM-only check | 0 | Pass |
| Naked-goroutine check | 0 | Pass |
| `make vet` | 0 | Pass |
| `make audit` | 2 | Fail: 17 documentation links, including 16 in `specs/README.md` and one `../ui-inventory/` link in `user-web/docs/dev/DEVELOPMENT.md`; neither file is changed by this repair |
| `make lint` | 2 | Fail: the three baseline issues listed below |

Lint reports `SA9003` at `internal/service/chat_visitor.go:796:3`, unused `onConnectInflight` at `internal/websocket/hub.go:53:2`, and unused `(*Client).sendWithTimeout` at `internal/websocket/hub.go:101:18`. A separate clean clone of the candidate's parent, `14298a557610dde460a3b68041f0303f0ef0efe5`, reproduces exactly those three errors (`make lint`, exit 2). These files are unchanged by the candidate and have parallel uncommitted work in the shared checkout.

The script-level architecture pass does not erase the failing `TestArchServiceNoNewGormDB` unit guard: that test identifies a database handle in `outbound_bridge_authorizer.go` absent from its allowed snapshot.

## Baseline comparison for suite failures

Eight representative failing tests were rerun, unchanged, on clean parent commit `14298a557610dde460a3b68041f0303f0ef0efe5`:

```sh
go test ./internal/channelgw ./internal/controller ./internal/repository ./internal/service \
  -run '^(TestCS06_PipelineCrossTenantNegative_TenantBIsolated|TestBulkResetGroup|TestM01_WechatInboundMediaKeepsTypeAndReference|TestFindDeliverableWebEmbedSession_RequiresSessionAndAccount|TestArchServiceNoNewGormDB|TestInboxIngress_HandleIngressMessage_TriggersAITrigger|TestInboundVoiceMessageTriggersAIWithNormalizedTag|TestM01_DingTalkMediaIsStoredAndBackfilled)$' \
  -count=1 -timeout=180s
```

**Result: exit 1; all eight fail on the parent as well.**

| Representative failure | Observed boundary |
| --- | --- |
| `TestCS06_PipelineCrossTenantNegative_TenantBIsolated` | Expected AI output does not arrive. |
| `TestBulkResetGroup` | Fixture writes `online_grace_window=5`, below the current minimum of 10. |
| `TestM01_WechatInboundMediaKeepsTypeAndReference` | Expected inbound media hub rows are absent. |
| `TestFindDeliverableWebEmbedSession_RequiresSessionAndAccount` | A missing conversation key falls back to another session instead of returning not found. |
| `TestArchServiceNoNewGormDB` | Service-layer database-handle guard fails. |
| `TestInboxIngress_HandleIngressMessage_TriggersAITrigger` | Missing sender identity becomes unknown and the direction guard prevents AI triggering. |
| `TestInboundVoiceMessageTriggersAIWithNormalizedTag` | Existing expectation conflicts with the committed non-text AI gate. |
| `TestM01_DingTalkMediaIsStoredAndBackfilled` | Media placeholder filtering prevents the expected persistence/backfill path. |

The complete candidate suite also contains other direction/AI expectations and media persistence/backfill failures. Only the eight selected cases were reproduced on the parent; this report does not claim that all 58 failures were independently reproduced there. Some expectations conflict with deliberate recent gates, while other assertions identify missing persistence or isolation behavior; they cannot all be dismissed as stale tests. Several affected files have parallel in-progress changes. This repair neither incorporates those uncommitted changes nor alters their assertions or production gates to obtain a passing release.

## Production read-back and release decision

At **2026-12-02 00:46:18+08:00**, independent SSH read-back still showed:

- `vcs.revision=3b8356683b272abadf25c3522c2c04ce70d8818c`, `vcs.modified=false`.
- Binary SHA-256: `60331dcb4d83a7a19fbbdd1f8b2e2b2efef44620a1651fafe7d3fd90cb6ab7a6`.
- Container `mtk-user-server`: running; started `2026-12-01T15:29:26.066972879Z`; image `sha256:e2cf95e679cd2e63967527fe1d5fe9217ae541401df045942df633e40e2494a5`.
- Internal health returned `code=0, data.status=ok`.
- Public health from the local machine returned HTTP 200, `ssl_verify_result=0`, `code=0, data.status=ok`. The same public URL requested from the production machine failed curl certificate validation with exit 60, `Certificate key usage inadequate for attempted operation`. These are distinct observations; no insecure retry was used and cross-environment TLS verification is not considered uniformly passing.

A read-only transaction at **2026-12-02 00:46:56+08:00**, covering rows created since `2026-12-01 23:29:26+08`, found 146 `personal_wx` and 95 `qq` messages. Every row had occurrence time, client sequence and a nonempty conversation key. There were **zero pure bridge-history rows** in that window, so these realtime messages do not validate the deployed history mapping on new natural history traffic.

**Release remains blocked.** Candidate `f2259cc80` has not been deployed. No `--skip-tests` bypass, production SQL mutation, external message, new rollback point, or replacement production binary was performed in this verification round. History sender/direction and recheck isolation fixes were already live in earlier releases, and the history envelope mapping is already present in live `3b8356683`; the boolean bridge projection repair remains pending release.

The required graphify rebuild was attempted and failed with `ModuleNotFoundError: graphify`; no dependency installation or unrelated graph tooling change was made.

## Evidence

Evidence directory: `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/msg/`.

- `history-field-loss-clean-full.log`: completed full candidate suite.
- `history-field-loss-clean-failure-inventory.json`: all 58 top-level failures and assertions.
- `history-field-loss-clean-targeted.log` / `.json`: final focused run on the clean candidate.
- `history-field-loss-clean-checks.json` and `history-field-loss-clean-{build,layer,architecture,gorm,goroutine,audit,lint,vet}.log`: individual static-check results.
- `history-field-loss-clean-lint-baseline.log` / `.json`: parent-commit lint reproduction.
- `history-field-loss-baseline-journey-failures.log` / `.json`: eight parent-commit test failures.
- `history-field-loss-baseline-failures.log`: earlier clean-baseline reproduction of the two corrected group-test expectations.
- `history-field-loss-final-production-field-check.log`: final read-only production field counts and absence of new bridge history.

## Remaining acceptance conditions

1. Obtain a clean committed release candidate with the full business suite and required release checks passing; rerun checks against that exact revision. Parallel work is not covered by the present candidate's results.
2. Recheck production and remote ancestry before normal chain A deployment to avoid overwriting a newer release; preserve the normal test gate and record actual deployed revision, binary checksum, rollback reference and health afterward.
3. Validate ordering/reply fields on fresh natural bridge-history traffic when it exists. Do not rewrite existing rows or invent upstream timestamps, media URLs, identities or occurrence numbers.

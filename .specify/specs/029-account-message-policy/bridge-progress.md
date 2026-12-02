# 029 Bridge progress

Date: 2026-12-02. Authorized changes: `user-web/bridge/**` and this document. The delegated T013–T016 implementation and local Bridge gates are complete. Parent acceptance of the combined Bridge/server v4 chain remains open; this is not a feature-wide or production acceptance claim. `tasks.md` remains under parent ownership.

## Implemented scope

| Task | Local result |
| --- | --- |
| T013 | Complete-claim ACK, scope/fence isolation, storage failure/recovery, concurrent delivery, and account-change regressions implemented and passing. |
| T014 | Durable per-message records, single-use commit permission, immutable terminal ACK envelopes, and conservative restart recovery implemented. |
| T015 | Late completion, cancelled waits, queue isolation, single native click, and Unicode byte-boundary regressions implemented and passing. |
| T016 | Cancellation and account/conversation checks propagated through orchestration, adapter queues, typing, media, follow actions, and submission hooks; local test/lint/build gates passed. |

The four concurrent dirty files were not edited or staged: `src/core/uplink.js`, `test/uplink-durable-outbox.test.js`, `test/uplink-reject-abandon.test.js`, and `release/RELEASE_NOTES.md`. The full Bridge gate covers the current shared working tree, including those parent-owned changes. Go, SPA, SageX, selectors, publication, and final feature accounting were not changed by this delegated work.

## Current v4 contract

The earlier v3 proposal is superseded. Read-only verification confirms the commit route is registered in `user-server/internal/router/router.go:743`:

`POST /api/channelbus/outbox/commit?channel=<platform>&account_id=<platform-account>&tenant_code=<tenant>`

Requests use the existing identify-code authentication headers. The body is `{v:4,tenant_id,platform,account_id,msg_id,conversation_id,claimed_at,push_attempts}`. Every identity/fence field is required; attempts must be positive safe integers. Bridge keeps the exact RFC3339Nano string and the original database conversation even when `receiver_id` changes the UI destination to a member DM.

Permission requires HTTP success and `{code:0,data:{granted:true}}`. The request is never automatically retried. Missing, denied, malformed, lost, timed-out, or cancelled permission responses do not authorize a submission. Background relay allowlisting includes the commit endpoint. GET requests advertise `v=4`; incomplete claims cannot fall back to legacy sending or ACK formats.

Read-only inspection of `internal/dto/bridge_outbound.go`, `internal/controller/bridge_outbound.go`, `internal/service/inbox_outbound_commit.go`, `internal/repository/message_hub_outbound_commit.go`, and `internal/bridge/handler_http.go` confirms:

- Commit validates tenant/platform/account/message/original-conversation/claim/attempt and performs an atomic current, unexpired `inflight → committing` transition. An already committing claim does not receive another permit.
- ACK requires `v:4` and complete `items`; legacy top-level IDs, fences, and status are rejected. Delivered requires committing; failed/unknown may settle a current inflight or committing claim within its applicable lease.
- First terminal ACK results use `acked`, `failed`, or `unknown`; retries may use `duplicate`, with `terminal_status` identifying the server's terminal state. Incompatible claims or states return `stale_claim`.
- Expired committing rows are converted to unknown by the reclaim path, while normal claiming selects pending rows and reclaims only expired inflight rows. Committing/unknown cannot become a fresh automatic send.

These are source-level contract observations, not proof that a running server, extension, database, and third-party UI satisfy the contract together.

## Durable delivery and cancellation

Storage keys include normalized server, tenant code, channel, account, tenant ID, message ID, and original conversation. Each record preserves its complete claim. Phases are `prepared`, `permit-requested`, `commit-attempted`, and `terminal`.

Intent is persisted before permission; the attempted irreversible submission is persisted before the channel hook can click or press Enter. `beforeCommit` is single-use. Storage errors prevent unsafe progress. Recovery maps interrupted prepared records to failed, and interrupted permit-requested/commit-attempted records to unknown. Terminal recovery resends only the original ACK and error; it never repeats the UI action. Settled tombstones do not expire or get evicted by the former TTL/capacity rules. Storage exhaustion fails closed instead of deleting replay protection.

ACK settlement requires exactly one response item matching the message and original conversation. Any supplied identity/fence fields must match. Delivered expects `acked`; failed and unknown expect their respective status. `duplicate` is accepted unless a supplied terminal status conflicts. Missing, ambiguous, stale, or conflicting responses leave the original record unsettled without resending the UI action.

AbortSignal and identity checks cover queued operations, conversation opening/stabilization, rate waits, typing, media waits, follow actions, and permit/submission boundaries. Stop, unload, account drift, or bridge-config changes invalidate old work. Cancelled configuration/storage/lock waits return without releasing a queued successor ahead of the existing holder. Old capability responses cannot re-enable follow permission after cleanup or a newer config generation.

Hidden pages continue polling and processing because background operation is an existing Bridge requirement. Visibility recovery may request a compensating tick; hidden alone is not an identity or cancellation event.

`enhancedClick` invokes one native click and propagates exceptions. Media exceptions/timeouts do not automatically trigger text fallback; an explicit unknown adapter result remains unknown and is not retried even when it also reports rate limiting. Successful follow results, including already-followed results, require the current claim's permit. Conversation assertions must explicitly return true. Unicode budgeting operates on UTF-8 bytes and complete code points, replaces lone surrogates, and applies the existing control-character policy before budgeting.

## Commits and regression evidence

All listed commits were selective; none included the four preserved dirty files.

| Commit | Verified segment |
| --- | --- |
| `81abc4eee` | Unicode-safe outbound byte budgeting; 23 focused tests passed after eight new cases initially failed. |
| `c442b1099` | Abortable DOM waits and one native click; 119 focused tests passed. |
| `c30d33cdf` | Adapter queues and account cancellation; 28 tests passed after six regressions initially failed. |
| `4d90698f8` | Durable scoped claim/terminal storage and regressions. |
| `37f29e109` | v4 permit/ACK transport and relay boundary. |
| `ff38e6624` | Durable downlink orchestration and recovery. |
| `3b4ab71bd` | Nine text hooks, shared submission fence, media/follow cancellation; 140 focused tests passed. |
| `6b29f17cc` | Lifecycle cancellation and matching terminal ACK settlement; 43 focused tests passed. |
| `e7339c69e` | Complete v4 HTTP/auth/tenant/echo fixtures; 58 tests passed. |
| `f9047020c` | Durable ACK recovery and identity isolation; 45 tests passed. |
| `3928d0a45` | Cross-tab locks, durable tombstones, and original DM ACK claims; 35 tests passed. |
| `9d9f4ab26` | Unfenced already-followed success rejected, timeout/not-found/follow regressions; 45 tests passed after the follow bypass failed. |
| `8534f9a80` | Cancel stalled waits, keep hidden polling active, and fence capability generations; 48 tests passed after seven regressions initially failed. |
| `4754d77cb` | Static typing assertions migrated to shared submission fence; 74 related tests passed. |
| `c325e018c` | Preserve explicit adapter unknown and stop rate retries; 63 related tests passed after two new cases failed. |

The first convergence run had 18 failed files and 84 failed tests. Old fixtures still depended on removed in-memory caches, legacy ACK fallback, unfenced successful sends, TTL eviction, and automatic retries. Those local fixtures were migrated to the new safety contract rather than restoring the unsafe paths. A later run had only five stale static assertions; these were migrated to the shared submission fence. The final self-review exposed the explicit unknown-result propagation defect and verified its fix with a red/green regression before rerunning all gates.

## Final local gates

Run from `hivemtk-user/user-web/bridge` on 2026-12-02 after `c325e018c`, using installed Vitest **4.1.11**:

| Command | Result |
| --- | --- |
| `npm run test -- --reporter=dot` | Exit 0; **113 files passed; 1476 tests passed, 7 skipped, 1483 total**; start 13:01:18, duration 31.38s. |
| `npm run lint` | Exit 0; **0 errors, 5 warnings** under the existing max-warnings=80 gate. |
| `npm run build` | Exit 0; all configured entry bundles and popup built to the local `dist` directory. |
| Targeted ESLint on each changed segment | Passed with `--max-warnings=0`. |
| Targeted `git diff --check` before segment commits | Passed. |

The five full-lint warnings are unused `log` bindings in untouched `src/channels/{douyin_shop,kuaishou_shop,shopee,taobao,walmart_us}.js`. They are not a zero-warning result and those unrelated skeleton files were not changed.

Final logs are in `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/`:

- `029-full-final-test.log`, `029-full-final-lint.log`, `029-full-final-build.log`.
- Regression evidence: `029-follow-already-red.log`, `029-follow-timeouts-green.log`, `029-wait-generation-red.log`, `029-wait-generation-green.log`, `029-unknown-result-red.log`, `029-unknown-result-green.log`.
- Migration evidence: `029-fixtures-http.log`, `029-fixtures-durable.log`, `029-fixtures-tombstones.log`, `029-typing-contract-green.log`.

## Unaccepted boundaries and limitations

- The seven skipped cases are the existing server-dependent `test/p3h-e2e.test.js` cases. They do not provide v4 runtime integration evidence, and skips are not counted as passing acceptance. The existing suite still uses the earlier P3-H protocol shape; combined v4 acceptance requires the parent's isolated server/database fixtures.
- No running Bridge/server v4 fault-injection acceptance was performed for two independent clients, lost permit responses, committing lease expiry, restart recovery against a real database, or live UI account changes. Local tests cover these boundaries with controlled storage/transport/DOM substitutes. Parent Go gates and feature-wide convergence are not claimed here.
- No browser automation, real customer message, push, publication, extension installation, or reload was performed. A local build is not a release. No end-to-end exactly-once guarantee is claimed for third-party UIs.
- An independent reviewer dispatch was attempted but rejected with `Subagent depth limit reached (1)` because this is already a delegated session. Self-review was completed; independent review remains a parent acceptance step.
- The required graph refresh command was attempted and failed with `ModuleNotFoundError: No module named 'graphify'`. `graphify-out/GRAPH_REPORT.md` and `graphify-out/wiki/index.md` are absent. No package was installed and no graph refresh is claimed.

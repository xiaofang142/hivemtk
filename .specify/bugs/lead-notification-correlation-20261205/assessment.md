# Bug Assessment: Lead delivery lacks a durable notification correlation

- **Slug**: lead-notification-correlation-20261205
- **Created**: 2026-12-05
- **Source**: Parent T7 assignment and supplied read-only evidence, `internal-docs/t2-acceptance-20261205/online-t7-stable-correlation-2026-12-05T09-42-21-211Z.json` in the outer workspace
- **Verdict**: valid
- **Severity**: medium
- **Stage**: Source assessment; regression execution and implementation await the parent's Go resource slot and observed RED

## Report (summarized)

T7 can associate delivery rows with clues, but cannot associate those deliveries with saved in-app notifications using a durable key. Timestamp and content candidates are insufficient evidence of an exact association.

The supplied evidence was captured on December 5, 2026 at 09:42:23 UTC. It records three successful `in_app` deliveries with outbox IDs 1–3. Their clue identifiers occur among the 21 visible clues. The notification query reports 54 matching notifications, returns 20, and shows empty metadata, `source=local`, and `source_msg_id=0` for those returned rows. Notifications 9900, 3837, and 3834 remain timing/content candidates only. This assessment does not extend the sample to all 54 rows or claim a runtime deployment SHA.

## Symptom

`defaultLeadNotifySender.Send` receives durable outbox, clue, and event identifiers, but constructs a notification without them. The saved notification therefore cannot be joined to its outbox or delivery audit through a stable identifier supplied by this producer.

## Reproduction

1. Install a local recording notifier and replace the lead-mining external dispatch hook with a local recorder; do not invoke the real outbound hook.
2. Call the real default sender with a valid `in_app` intent containing distinct outbox, clue, and event identifiers.
3. Inspect the notification passed to `Create`: the baseline sender leaves `Metadata` empty.
4. In the database regression, persist an intent in the dedicated test PostgreSQL instance, reload it, send through `NotificationService.Create` and the real notification repository, and read the saved notification through the repository list path.
5. Assert the four-field metadata contract below. Baseline failure is expected but has not yet been executed or observed.

No production write, real message, browser action, or database probe is authorized for this child task. The parent owns the resource slot, RED/GREEN execution, and online acceptance.

## Suspected Code Paths

- `user-server/internal/service/lead_notify.go:notifyOwner` constructs outbox rows with `TenantID`, `ClueID`, `EventID`, recipient, route, and idempotency identifiers. The normal event fallback occurs before this boundary.
- `user-server/internal/service/lead_notify.go:defaultLeadNotifySender.Send` validates the recipient and transfers title/content/link/type/source/level, but omits correlation metadata.
- `user-server/internal/service/notify_business.go:NotifyBusiness` passes the notification to `GlobalNotifier().Create` and invokes the external hook only after successful creation; it does not add metadata.
- `user-server/internal/service/notification.go:NotificationService.Create` applies type/timestamp defaults and forwards the notification to its repository without removing metadata.
- `user-server/internal/repository/notification.go:NotificationRepository.Create` persists the supplied model; `List` reads complete notification models, including metadata.
- `user-server/internal/model/notification.go:Notification` already has a text-backed `Metadata` field. `SourceMsgID` belongs to platform-mirror identity and its partial unique index.
- `user-server/internal/model/lead_notify.go:LeadNotifyDelivery` already stores `OutboxID`, `ClueID`, and `EventID`, so adding a separate delivery-side `notification_id` is unnecessary for this scope.
- `user-server/internal/service/lead_mining_notify_external.go:findRecentLeadMiningClueForNotification` uses name/recent-clue heuristics. It does not establish or persist an exact notification-to-outbox association and is outside the owned edit scope.

## Root Cause Hypothesis

Confidence: high for the inspected baseline. The producer loses the association when it converts a `LeadNotifyOutbox` into a `Notification`. Downstream creation/persistence already supports arbitrary metadata, but has no outbox reference from which to reconstruct these identifiers. Source inspection and the supplied production sample agree; no runtime regression has been executed yet. The baseline omission is not a UI count, funnel, routing, retry, or delivery-state defect.

## Proposed Remediation

**Preferred**: After the parent observes the expected RED, serialize an explicit four-field payload with `encoding/json` inside the existing `in_app` branch, after the existing recipient validation. Assign its JSON to the new notification's existing `Metadata` field. Use typed fields rather than marshaling the complete intent:

| Key | JSON value | Source |
| --- | --- | --- |
| `schema_version` | `"hivemtk.lead_notify.v1"` | Fixed contract version |
| `outbox_id` | Unsigned integer | `item.ID`, without conversion through floating point or a narrower integer |
| `clue_id` | String | `item.ClueID`, unchanged |
| `event_id` | String | `item.EventID`, unchanged |

The schema version follows the repository's versioned event-payload convention; JSON encoding follows existing notification metadata producers. Tenant identity remains the notification row/context and the tenant-scoped outbox; it is not duplicated in the payload. Recipient, customer, title, content, route, account, claim, mask policy, and idempotency values are excluded from metadata.

Do not validate, normalize, invent, or backfill missing IDs at the sender boundary. The normal upstream event fallback remains authoritative. Existing direct callers with empty legacy identifiers must retain their existing success/failure behavior. A marshal error branch can return the existing `站内通知写入失败` sender error; the proposed fixed string/uint64 fields have no unsupported JSON value types.

**Alternatives rejected**:

- Putting the outbox ID in `SourceMsgID` would mix platform identity with local notifications and affect the partial unique constraint.
- Adding a delivery-side notification ID requires a broader model/schema and sender-result change despite an existing metadata extension point.
- Parsing title/content or matching creation times preserves ambiguity and couples correlation to presentation.

**Owned files**:

- `user-server/internal/service/lead_notify.go` — production edit remains blocked until observed RED.
- `user-server/internal/service/lead_notify_correlation_test.go` — new focused regressions authored before implementation.
- `.specify/bugs/lead-notification-correlation-20261205/assessment.md`
- `.specify/bugs/lead-notification-correlation-20261205/fix.md`
- `.specify/bugs/lead-notification-correlation-20261205/test.md`

**Tests to add**:

- Exact metadata keys/version/identifier values, distinct event/clue IDs, JSON escaping, and uint64 precision at the sender boundary.
- Saved metadata after a real test-database round trip through the notification service/repository.
- Unchanged visible notification fields, local source, zero `SourceMsgID`, recipient trimming, intent contents, and successful external-hook invocation through a local recorder.
- Unchanged write-failure, unavailable-notifier, invalid-recipient, and nil-intent behavior, including no successful external dispatch on failure.

## Risks & Considerations

- Medium severity reflects a durable audit/acceptance gap; the supplied data does not prove lost deliveries, misdelivery, or duplicate sends.
- This is additive metadata for new notifications. There is no migration, historical update, unique index, backfill, or idempotency redesign.
- Existing notification source/type/content/link/recipient and retry/failure semantics must remain unchanged. External-channel branches and `processClaimed` stay untouched.
- Test fixtures must restore both process-local notifier/hook values and tenant mode; tests must not call `t.Parallel` while manipulating those globals.
- A skipped database regression, compilation error, resource failure, or test-database configuration failure does not count as the expected RED or GREEN.
- `.specify/` is ignored by the shared local Git exclude. Reports exist only in this worktree unless the parent explicitly force-adds these three exact files; this task does not change shared excludes.

## Open Questions and Remaining Gates

No additional product decision is needed for the proposed scope. Execution gates remain: parent resource allocation, an observed metadata assertion failure on unchanged production code, minimal implementation review, GREEN plus focused existing regressions, and the parent's controlled online acceptance. Historical notifications remain without correlation metadata and must not be represented as repaired by an additive producer change.

## Ownership and Baseline

- Worktree: `/Users/xiaofang/worktrees/hivemtk-lead-notification-correlation-wt`
- Branch: `fix/lead-notification-correlation-20261205`
- Base: `807b72859fe8a9d2e2af8d49ef6ed8d07b358b24` from `master`
- Parent owns the sole task ledger, scheduling, browser verification, integration, commits, push, and deployment.
- This child does not spawn other agents, poll processes/sessions/worktrees/locks, alter shared configuration/credentials, or write to `master`.
- The product checkout's `.specify/extensions.yml` contains no extension hooks; this worktree has no extensions configuration. No hook command is pending.

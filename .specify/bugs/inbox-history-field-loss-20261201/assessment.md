# Bug Assessment: Inbox projection and history envelope field loss

- **Slug**: inbox-history-field-loss-20261201 (generated for autonomous execution)
- **Created**: 2026-12-01T22:50:00+08:00
- **Source**: Production field audit under the user's message-journey repair request
- **Verdict**: valid
- **Severity**: medium

## Report (summarized)

The user requested analysis of production messages and every field along the message journey, followed by repairs and evidence-based optimization.

## Symptom

The inbox projection emits an empty string for a boolean `extra.bridge` marker. History persistence discards normalized occurrence time and supplied ordering/reply metadata, although live persistence retains them.

## Reproduction

1. Project a MessageHub with `Extra["bridge"] = true`; the current DTO contains `bridge: ""`.
2. Persist a verified customer history event with supplied OccurredAt, ClientSeq, ConversationKey, ReplyToEventID and ReplyToSeq; read the resulting MessageHub.
3. Observe missing occurrence/sequence/reply fields. Production history row 163191, created on 2026-12-01 at 22:34:30+08:00, has a timestamp but NULL occurred_at, despite normalization deriving OccurredAt from Timestamp.

## Suspected Code Paths

- `user-server/internal/service/inbox_t10.go:inboxHubToMessage` accepts only string bridge markers; current gateway protocol writes bool true.
- `user-server/internal/service/inbox_ingress_persist.go:persistHistoryMessage` omits the normalized natural-order envelope present in live persistence.
- `user-server/internal/service/inbound_contract.go:NormalizeInboundContract` derives missing OccurredAt from an existing Timestamp.

## Root Cause Hypothesis

Confidence: high. The fields exist on the event and model but are lost at two service mappings. Production last-day bridge markers are boolean across Douyin, Xiaohongshu, personal WeChat and QQ. The fresh Xiaohongshu row confirms the temporal omission independently of historic data.

## Proposed Remediation

Preserve native bool bridge markers while retaining existing string markers and the empty-string default for absent/unsupported values. In history persistence, copy supplied occurrence time, client sequence, stable conversation key and reply edges. Leave unknown optional values absent; retain existing SentAt, status, direction, echo checks, AI behavior and no-SSE history contract.

**Files likely to change**:

- `user-server/internal/service/inbox_t10.go`
- `user-server/internal/service/inbox_t10_test.go`
- `user-server/internal/service/inbox_ingress_persist.go`
- `user-server/internal/service/inbox_ingress_history_envelope_test.go` (new)

**Tests to add**:

- Boolean true/false and legacy string bridge markers survive DTO JSON serialization; absent and unsupported values retain the old default.
- History persistence retains explicitly supplied occurrence/sequence/conversation/reply fields.
- Timestamp-only history retains normalized OccurredAt; absent optional metadata remains absent.

## Risks & Considerations

- Boolean bridge values become visible as booleans; legacy string callers remain compatible. No inbox UI consumer of this marker was found in the targeted consumer search.
- Preserving occurrence time restores intended natural ordering; it does not prove that an upstream scan timestamp is the actual platform message time.
- No schema migration or historical data rewrite is required. Existing parallel-session files, bridge implementation, IsAIReply semantics and media extraction are outside this repair.

## Open Questions

- Actual platform occurrence times and SageX media URLs require upstream evidence; they must not be fabricated from missing fields.

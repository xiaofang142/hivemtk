# 供应链智能体 Implementation Plan

> **Execution rule:** implementation is authorized and underway. The feature-local `.specify/supply-chain-agent/tasks.md` is the single implementation checklist; execute its D01–D12 tasks in order, test-first.

**Goal:** Deliver the documented supply-chain workflow from durable message intake through authorized facts, matching, safe notifications, employee/CRM/assistant journeys and synthetic runtime acceptance.

**Architecture:** Extend the existing HiveMtk Go API and Vue admin SPA using the established five-layer backend and existing tenant, MessageHub, CRM, personnel and transport foundations. Persist sourced facts, revisions, matches, contribution and notification state in tenant-scoped records; apply same-tenant match scope granted by an authenticated tenant administrator and object/source authorization before candidate ranking, then reauthorize every read/send. Keep the feature default-off until its security, synthetic acceptance and release gates pass.

**Tech Stack:** Go, GORM, PostgreSQL migrations, existing channel/assistant/notification adapters; Vue 3, Element Plus, Vite, JavaScript and existing i18n/onboarding.

**Execution status:** Implementation is underway from this plan. Specification: `.specify/supply-chain-agent/spec.md`. SDD plan: `.specify/supply-chain-agent/plan.md`. Research: `.specify/supply-chain-agent/research.md`. Canonical task checklist: `.specify/supply-chain-agent/tasks.md`. Formal requirements: `docs/供应链智能体/`. Planning artifacts do not prove implementation, gate, test, or release completion.

## Binding scope

Implement D01–D12 and FR-001–FR-018/SC-001–SC-008 from the feature spec and formal documents. Required behavior includes:

- Verified live-source attribution and durable/idempotent task acceptance; duplicate, retryable and rejected outcomes remain distinct.
- Multiple buyer and seller facts per customer, revisions, field-level evidence, corrections, negation, resolved/friend/agent distinction, structured price/time and media-pending recovery.
- Same-tenant match scope explicitly granted/revoked by an authenticated current tenant administrator; hard constraints and current object/source permissions filter candidates before any external ranking or LLM context.
- Current database state overrides stale indexes; unknown criteria stay pending; compatibility/fit precedes comparable price; canonical recommendations re-evaluate when facts or permissions change.
- Separate buyer/seller contribution deduplication independent of recipients, delivery, read/open or employee action.
- Exactly one authorization-notification group per channel account, serving both account match authorization and account notice recipients; no separate recipient map.
- Full two-sided notice/detail only for an employee in both involved account groups with current access to both customer objects and every source. One-sided group members receive a safe task without opposite-side names, content, counts or existence signals.
- Snapshot group/member/identity versions for evidence and recheck tenant, membership, object/source access, content version and idempotency immediately before sending and on every later open.
- Keep pending, attempted, delivered, read, opened, employee action and unknown separate. An unknown send outcome is never automatically replayed; ambiguous deliveries require explicit reconciliation.
- Personnel Management is the source of Feishu, WeCom and Telegram identities. Missing group or identity is an explicit configuration error.
- Same current facts across CRM, customer 360, communications, search and read-only assistant tools, with current per-object/source authorization at each read; assistant cannot write facts or send messages.
- Auditable source-to-task-to-fact-to-recommendation-to-notification-to-employee timeline with sensitive denied content excluded.
- Default-off staged enable/disable, synthetic-only full acceptance and a reversible release.

Out of scope: contracts, payment, fulfillment, automatic customer outreach/closing, new CRM/message/customer stores, real customer/history fixtures, real recipient notifications, or bridge extension changes.

## Non-negotiable gates

1. **GATE-01 baseline/ownership:** latest verified base, exact files/interfaces, actual database/environment identity, owner and shared-resource ownership recorded.
2. **GATE-02 tenant-admin scope and permissions:** service-verified current tenant-admin grant/revocation authority, account-group model and current object/source ACL. Tenant and actor come from authenticated server context; every account is checked against that tenant. Administrator capability grants matching scope only and never implies item/source read access.
3. **GATE-03 domain contract:** DTOs, states, error classes, source identity, evidence semantics, material changes, pair/contribution key and notification view-model contract frozen.
4. **GATE-04 data/migration:** tenant-qualified constraints, unique keys, revisions/leases, migration order/idempotency, reconciliation, index rebuild and rollback verified on a scoped synthetic test database.
5. **GATE-05 ingress/facts:** source persists independently of model; atomic task enqueue or durable reconciliation loses no inbound source; extracted facts and failures are traceable.
6. **GATE-06 matching/contribution:** current authorization filters precede ranker inputs; hard constraints, fit/price ordering, bilateral canonical pair, contribution idempotency and revocation recomputation pass.
7. **GATE-07 notification/read/employee:** group snapshots and current rechecks, three channel identities, safe payload, unknown terminal state, detail ACL, action and audit trace pass.
8. **GATE-08 synthetic chain/release:** all formal required cases have fresh run records, every defect is closed/retested, performance baseline and rollback are recorded, and the release tree matches the validated tree.

No gate may be skipped. A failed, blocked or unrun case remains so; no adjacent static check, screenshot or older commit substitutes for its evidence.

## Ordered work plan

### Phase D01 — baseline, authorization decision and frozen contract

- Re-fetch `upstream` and `gitee-upstream`, confirm current main and inspect all candidate file ownership; preserve other worktrees.
- Re-audit current message persistence, account/employee identity, permission enforcement, assistant tool injection, notification adapters, migration history and test data targets.
- Freeze the current tenant-admin permission check, authenticated tenant/actor source, same-tenant account validation, grant/revoke audit fields and account-group version behavior. The repository baseline contains no supply-chain authorization endpoint; do not infer one from generic menu or read permissions.
- Freeze domain state/error/DTO/source/evidence/pair/contribution/notification semantics, material-change table and deterministic fixtures.
- Record measured current baseline, synthetic workload and target before any enablement.
- **Stop rule:** authorization fails closed unless the service verifies a current tenant administrator, persisted grant/version and current account-group binding; do not enable cross-account matching before those checks and object/source ACLs are wired and tested.

### Phase D02 — tenant-safe records and migration

- Define the persistent domain records: channel binding/config, authorization-notification group and versioned members, verified match-scope grant/revoke audit, extraction task and lease, buyer/seller fact and revisions, field evidence, source association, recommendation/re-evaluation history, role contribution, notification/group recipient/outbox state, employee action and linked trace.
- Enforce same-tenant foreign keys and tenant-qualified uniqueness for source task, fact revision, canonical recommendation, role contribution and notification idempotency.
- Verify current registered migration head before selecting the next version; research found v3.165.0 as of baseline. Follow repository Go migration conventions, test fresh/upgraded schemas and non-destructive rollback/forward repair.
- Build tests before migration logic for duplicate, cross-tenant rejection, concurrent revision/pair/contribution and preserved historical data.

### Phase D03 — durable intake and default-off configuration

- Use the persisted inbound MessageHub as source. The current `afterInboundCreate` callback is already used by agent-quality receipts; preserve it and prove a composed callback inside the same transaction, or implement a tenant-scoped recovery scan with bounded cursor, restart and no-loss tests.
- Only a verified persisted row can be acknowledged as accepted. Nil DB/repository results fail closed; duplicates map to their existing task; model response never controls source acceptance.
- Add tenant/actor-derived configuration endpoints and default-off worker gating. Keep history/backfill distinct unless a specifically approved source policy is frozen.
- Add account-group CRUD/member validation in the same account authorization-notification model. Never derive group membership from owners, employee preferences or generic account grants.

### Phase D04 — multi-item extraction and facts

- Implement strict structured multi-fact extraction with per-field original evidence and stable customer/fact/revision identity.
- Implement buyer/seller coexistence, state machine, manual locks, material-change handling, attribution (customer vs friend/agent), negative/resolved facts, price/time/units, media pending and retry/review.
- Keep model/content/media failure, permission rejection, no intent, no match and storage failure distinct and observable.
- Validate with synthetic advertising and tutoring scenarios and negative/adversarial inputs.

### Phase D05 — current-scope matching

- Add a shared server-side scope evaluator and a database-backed candidate selection seam that eliminates unauthorized tenant/account/item/source rows before any external ranker/LLM call.
- Treat absent, malformed, revoked or unverified match grant as no eligible cross-account candidates. Ensure no count/existence side channel.
- Apply deterministic hard constraints before fit grouping and comparable-price ranking. Unknown hard constraints remain pending; stale index entries cannot override current DB state.
- Persist canonical recommendation and re-evaluation history; invalidate on source, item or scope shrink; boundedly recompute when scope expands without repeating historical first notices.

### Phase D06 — contribution, notification and employee workflow

- Persist exactly one buyer contribution and one seller contribution per canonical recommendation, independent of trigger direction, retries, members, receipt, read/open/action.
- Freeze involved account groups/recipient identity versions in separately keyed account events. Before send, recheck tenant/group membership and each object/source ACL.
- Build a bilateral payload only for the intersection of both groups and current rights. Build one-sided safe payload with no opposite-side identity, content, number of candidates or disclosure by error/timing.
- Resolve channel identities from Personnel Management and fail configuration for missing identities/empty groups.
- Distinguish send attempts, definitive not-sent, delivered, read, opened, employee action and unknown. Unknown is terminal to automatic retry; require explicit reconciliation.
- Add immutable template revisions, typed required variables and sensitive-field allow-list, plus employee actions with actor/reason/time/state and full audit linkage.

### Phase D07 — scoped APIs and cross-surface facts

- Add controllers/routes through Router→Controller→Service→Repository→Model; no direct controller DB access and no business logic in Router.
- Provide scoped configuration, item/revision/evidence, search/recommendation, task and read-only trace APIs; preserve existing API response envelope/error code/i18n conventions.
- Integrate customer 360, CRM search, communication/history and notification detail through one current fact service. Every source fetch reauthorizes; restricted status/counts must not reveal hidden pairs.
- Ensure trace observation reads cannot claim/consume an outbox job.

### Phase D08 — admin configuration UI

- Add agent and account configuration pages/routes and menus, capability permission resources, default-off/invalid state, group membership selection, scope review, bindings and safe previews.
- Add all supported locale resources and follow the required three-layer onboarding (`useOnboarding.ts`, page tour registry and translated entry/step strings).
- Client cannot self-issue match authority, inject tenant, widen account scope or set recipient list outside the per-account group contract.

### Phase D09 — customer/employee UI

- Add separate buyer/seller fact panels and states to customer detail, search and communication context, plus authorized recommendation detail and employee action timeline.
- Filter and reauthorize on backend for each data request; UI restriction is not a security boundary.
- Preserve the notification center’s read/open/action distinction. Render an explicit safe restricted state without hidden source/customer metadata.

### Phase D10 — assistant

- Register read-only supply-chain query tools on the real assistant entry path and ensure trusted server request context supplies tenant and actor identity.
- Enforce authorization in domain services for every search result and original source; tool arguments cannot set tenant, employee, group or match scope.
- Test prompt injection, unauthorized IDs, revocation between retrieval and response, missing actor context, and prove reads cannot mutate facts/contributions or send.

### Phase D11 — isolated synthetic full-chain tests

- Identify and record the exact test DB instance/name and isolated synthetic tenant/accounts before writes; verify controlled notification interception before dispatch.
- Run every required AD/TU/G/UI/AS/XAC/NT/EMP/OBS/AUD/SRC/JRN scenario in `docs/供应链智能体/模拟验收.md`, each with unique `run_id`, expected/actual, tested SHA/tree, schema/config/model/template/fixture versions, original evidence, failure/root cause/fix/retest and cleanup scope.
- Exercise message source→task→facts/revisions→authorized candidate set→recommendation→two account-group events→recipient-specific content→employee read/action→audit timeline.
- Include tenant breach, missing/revoked administrator grant, changed group binding, source deleted/revoked, stale index, late/duplicate messages, worker restart, lease contention, empty group/identity, unknown receipt, permission change pre-send/open, count and error side channels, prompt injection and rollbacks.
- Keep all actual external sends blocked/intercepted; do not use real account groups or live customer messages.

### Phase D12 — audit, integration, safe release and runtime optimization

- Perform whole-branch code review against every FR and accepted test; resolve critical/important issues test-first and retest.
- Run layered checks according to changed paths, including full required repository `make audit`, `make lint`, `make vet`, `make test-go`, `go build ./...`, frontend lint/test and `scripts/api_verify_full.py` when applicable. One heavyweight Go command at a time, check for other session jobs first.
- Verify final candidate SHA/tree, D11 records, measured performance target, default-off configuration and rollback before any rollout.
- Before irreversible production API deployment issue the required concise impact notice, then run only `deploy/deploy-api.sh`; never use an alternate deployment route. Confirm deployed revision, container and public health using current deployment evidence; do not send real business messages or notify real customers.
- Run only safe synthetic validation in production if an isolated test tenant/controlled recipient sink is available and verified. Otherwise, production end-to-end acceptance remains blocked; report exactly what was and was not exercised.
- Update `docs/operations/PROD_TOPOLOGY_CHANGES.md` only with facts observed from the actual release. If any post-release defect is found, fix with TDD, rerun affected acceptance and redeploy by the official chain if needed.

## Future source and test ownership map

These are implementation targets to validate against the repository at D01, not files created by this plan:

| Concern | Expected future paths |
|---|---|
| Domain records/migration | `user-server/internal/model/supply_chain_*.go`; `user-server/internal/migration/migrations/v3_166_0_supply_chain.go` and matching test, only after verifying migration head/pattern |
| Persistence | `user-server/internal/repository/supply_chain_*.go` plus tenant, unique-key and transaction tests |
| Business services | `user-server/internal/service/supply_chain_*.go` and focused service tests for extraction, authorization, matching, notification and trace |
| API and assembly | `user-server/internal/controller/supply_chain_*.go`; `user-server/internal/router/supply_chain_routes.go` and router/API contract tests |
| Web | `user-web/src/api/supplyChain.js`; `user-web/src/router/modules/supplyChain.js`; `user-web/src/views/supplyChain/`; `user-web/src/i18n/supplyChainMessages.js` and supported locale catalogues; onboarding composable/tour entries |
| Synthetic acceptance | Existing formal fixture and run-record concepts in `docs/供应链智能体/模拟验收.md`; add test fixtures under established `user-server` test conventions only after reviewing those conventions |
| Operational evidence | `docs/operations/PROD_TOPOLOGY_CHANGES.md`, only after actual validated production change |

## Verification commands and expected outcomes

Run commands from the directories indicated by existing project standards. Commands below are planned gates, not results from this planning-only task.

```bash
# Fast source and architecture checks after Go changes
cd user-server
git -C .. diff --name-only -- '*.go' | sed 's#^user-server/##' | while IFS= read -r file; do
  [ -z "$file" ] || gofmt -l "$file"
done
GOMAXPROCS=2 go test -p 1 ./internal/...
GOMAXPROCS=2 go vet -p 1 ./internal/...
GOMAXPROCS=2 go build -p 1 ./internal/...

# API verification when backend contract/routes change
cd ..
python3 scripts/api_verify_full.py
python3 scripts/check-layer-boundary.py

# SPA checks when user-web changes
cd user-web
npm run lint:check
npm run test

# Final repository acceptance (one heavyweight Go job at a time)
cd ..
make audit
make lint
make vet
make test-go
cd user-server
GOMAXPROCS=2 go build -p 1 ./...
```

Expected results: `gofmt -l` prints no file names; each Go test/vet/build and API/layer check exits zero; frontend lint/test report zero failures; final repository gates exit zero. Acceptance also requires case-level run records tied to the exact candidate SHA and dependency/config/model/database identities. A missing DB secret, skipped integration test, unavailable test sink, unwired tenant-admin authorization, stale candidate or partial case is not a pass. Product/browser validation follows current test standards; any UI browser work must first load `browser-debug-rule` and use explicit single-element interactions only.

## Completion definition

The project is complete only when all FRs, D01–D12 task cards and required acceptance scenarios are mapped to real implementation and fresh passing evidence; all eight gates applicable to release pass; no critical or important review findings remain; the tested tree is the deployed tree; production topology record and health evidence are current; synthetic full-chain operation and measured performance target pass; and no real customer/recipient data was touched. If tenant-admin authorization, account-group membership, object/source ACL, or another safety prerequisite is not wired and verified, the safe fail-closed implementation may be delivered, but cross-account release and full acceptance must be reported as blocked rather than complete.

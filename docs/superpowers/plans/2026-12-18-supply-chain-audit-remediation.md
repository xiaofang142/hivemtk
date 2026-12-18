# Supply Chain Audit Remediation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Correct the confirmed supply-chain search contract gaps and then close the remaining audited defects with scoped regressions and evidence, without changing production state before GATE-08.

**Architecture:** Each confirmed defect is handled as a separate assess→fix→test unit on `fix/supply-chain-audit-remediation`. Search predicates must run after current object/source permissions are established and before role-specific totals and page slicing; indexed text is a retrieval aid and never an authorization proof. Every result reports actual retrieval coverage. Other findings (reranker ordering, extraction context, revision evidence, delivery concurrency, migration compatibility and assistant coverage) remain separate until reproduced and assessed.

**Tech Stack:** Go, Gin, GORM, PostgreSQL, Vue 3, Element Plus, Vitest, vue-i18n.

---

## Baseline and safety

- Implement from verified commit `b0fbb7b79cc9044e264ffb97796a9e66554ad434` in the isolated worktree only.
- Keep the shared `master` checkout and other worktrees untouched. Integrate only after the single master integrator hands off a clean, current tree.
- Use only the dedicated local `user_db_test` configuration for DB tests; never substitute production credentials. If unavailable, record the blocked test and exact recovery condition.
- No real customer notification, historical event replay, production outbox claim probe, feature enablement or release. Online acceptance stays blocked until a valid deployed SHA, controlled synthetic recipient, and GATE-08 evidence exist.
- The checkout lacks the referenced spec-kit bug command files and constitution. Follow the available assess→fix→test file boundaries directly and record the missing workflow assets.
- Do not add explanatory comments. Names and structure must make changed behavior clear. After product code edits rebuild graphify from this worktree root.

## Task 1: Establish current audit record and worktree plan

**Files:**
- Modify: `/Users/xiaofang/Documents/www/go/hivemtk/.planning/2026-12-18-supply-chain-audit/task_plan.md`
- Modify: `/Users/xiaofang/Documents/www/go/hivemtk/.planning/2026-12-18-supply-chain-audit/findings.md`
- Modify: `/Users/xiaofang/Documents/www/go/hivemtk/.planning/2026-12-18-supply-chain-audit/progress.md`
- Modify: `/Users/xiaofang/Documents/www/go/hivemtk/.planning/2026-12-18-supply-chain-audit/acceptance_matrix.md`
- Create: `docs/superpowers/plans/2026-12-18-supply-chain-audit-remediation.md`

- [x] Record baseline `b0fbb7b` and distinguish historical audit evidence from remaining findings.
- [ ] List every remaining finding with owner SHA, evidence type, precise next reproduction, and affected requirement/acceptance IDs.
- [ ] Record that all online acceptance IDs remain unexecuted and GATE-08 remains closed.

## Task 2: Implement scoped keyword and structured search filters

**Assessment:** `.specify/bugs/supply-chain-search-filters/assessment.md`

**Files permitted by assessment:**
- Modify: `user-server/internal/controller/supply_chain_query.go`
- Test: `user-server/internal/controller/supply_chain_query_test.go`
- Modify: `user-server/internal/router/supply_chain_query_routes.go`
- Modify: `user-server/internal/repository/supply_chain_query_data.go`
- Test: `user-server/internal/repository/supply_chain_query_data_test.go`
- Modify: `user-server/internal/service/supply_chain_query_service.go`
- Modify: `user-server/internal/service/supply_chain_query_visibility.go`
- Test: `user-server/internal/service/supply_chain_query_visibility_test.go`
- Modify: `user-web/src/components/SupplyChainSearchPanel.vue`
- Modify: `user-web/src/views/supplyChain/SupplyChainWorkspace.vue`
- Test: `user-web/tests/unit/supply_chain_entries.test.js`
- Test: `user-web/tests/unit/supply_chain_workspace.test.js`
- Modify: `user-web/src/i18n/locales/supplyChain.zh.json`
- Modify: `user-web/src/i18n/locales/supplyChain.en.json`

- [x] Write controller tests proving keyword/specification/price/location/validity/search-mode input is normalized and invalid numeric/date ranges fail before executor invocation.
- [x] Run the controller test and observe the expected RED result.
- [x] Write service tests with authorized and unauthorized rows proving predicates run after ACL projection and before totals/pagination.
- [x] Run service tests and observe the expected RED result.
- [x] Write repository tests for current item projection fields and tenant/account constraints; run only against the guarded dedicated `user_db_test` database.
- [x] Run repository regression and observe expected compile/setup REDs, correct the test to use the public provider and guarded DB fixture, then observe the genuine amount-mapping RED.
- [x] Implement a typed search-filter contract through controller, route, service, and repository metadata mapping; retain tenant/account/role/status/history scoping in the repository, then apply predicates to the full current-revision rows only after account/customer/source ACL proofs. Do not use the asynchronous projection table as a candidate gate until freshness and completeness are proven.
- [x] Apply the final field predicates only to projected ACL-authorized records before computing role-specific item/customer counts and page slices.
- [x] Define truthful search mode and coverage: accept only `keyword_structured`; reject semantic/hybrid modes without a configured and tested provider; report keyword/structured-only coverage and preserve truncation.
- [x] Update both search surfaces and library behavior to send filters, preserve coverage/truncation, show independent buyer/seller pagination, and add structured price, location and validity labels in Chinese and English.
- [x] Replace tests that assert current-page local filtering with tests proving server-side query parameters, independent page requests and visible coverage.
- [x] Run focused Go controller/service and guarded dedicated local repository tests.
- [x] Run focused frontend Vitest files, changed-file lint and i18n checks.
- [x] Run layer-boundary check. API strict check ran and exposed two pre-existing unmatched configuration calls outside this assessment; a separate bug batch is required.
- [ ] Rebuild graphify and inspect completion output. Blocked after a recorded 600-second full-repository NetworkX centrality timeout with no outputs; no supported incremental scope exists in installed API.
- [x] Record validation and semantic-provider limitation in the search test record; Graphify and API strict blockers are explicit.
- [x] Commit the locally verified search-filter source, tests and implementation plan as one targeted Conventional Commit; Graphify and baseline API-contract blockers remain documented and do not count as passed gates.

## Task 3: Preserve match fit and comparable-price ordering after reranking

**Assessment:** `.specify/bugs/supply-chain-reranker-order/assessment.md`

**Files:**
- Modify/test: `user-server/internal/service/supply_chain_match_worker.go`
- Test: `user-server/internal/service/supply_chain_match_worker_test.go`
- Test record: `.specify/bugs/supply-chain-reranker-order/test.md`

- [x] Add direct adversarial unit coverage for exact/partial/pending order, buyer cost order, seller within-budget order, tie-breaking, and persisted/trigger identity validation.
- [x] Run regressions and observe RED for external-rank priority reversal and trigger identity mismatch.
- [x] Apply external rank only after fit class, comparable-price priority within role/currency/unit/billing-basis dimensions, and deterministic first-seen ordering between incomparable dimensions.
- [x] Run direct reranker regressions and DB-backed match-worker tests sequentially under the one-heavy-test-slot limit.
- [x] Record final reranker and worker test evidence. Graphify remains blocked by the recorded full-repository timeout.
- [x] Commit only the verified reranker worker, tests and plan update as a targeted Conventional Commit; the Graphify blocker remains explicit.

## Task 4: Freeze authorized multi-message extraction context and coverage

**Assessment:** `.specify/bugs/supply-chain-extraction-context/assessment.md`

**Files:**
- Modify: `user-server/internal/model/supply_chain.go`
- Modify: `user-server/internal/repository/message_hub_customer.go`
- Modify: `user-server/internal/repository/supply_chain_task_worker.go`
- Modify: `user-server/internal/repository/supply_chain_draft_persistence.go`
- Modify: `user-server/internal/service/supply_chain_task_worker.go`
- Modify: `user-server/internal/service/supply_chain_extraction_model.go`
- Modify: `user-server/internal/service/supply_chain_extraction.go`
- Modify: `user-server/internal/service/supply_chain_draft_persistence.go`
- Modify/register migration: `user-server/internal/migration/migrations/v3_175_0_supply_chain_extraction_context.go`, `initial_schema.go`
- Test: the corresponding repository, service, migration and synthetic acceptance tests listed in `.specify/bugs/supply-chain-extraction-context/assessment.md`.
- Test record: `.specify/bugs/supply-chain-extraction-context/test.md`

- [x] Trace the safe history query, ingress temporal anchor, source account/conversation/sender constraints and context-freeze persistence boundary.
- [x] Define and freeze a snapshot contract recording selected source IDs/hashes, range, ordering, coverage and truncation under the task lease without allowing historical re-ingress.
- [x] Add failing tests for multi-turn correction/context and visible incomplete coverage before source edits.
- [x] Implement only after the precise migration/repository files are listed in assessment.
- [x] Verify revocation and source permission changes fail closed at extraction and publication boundaries.
- [x] Run focused worker and guarded migration tests and complete the Task 4 architecture cleanup; the global architecture ratchet still reports three unrelated service files.
- [x] Run the final Task 4 build and focused package checks; the broader package run remains blocked by the unrelated service ratchet failures.
- [ ] Rebuild graphify; blocked in this environment because the required `graphify` Python module is unavailable (`ModuleNotFoundError`), with the prior 600-second NetworkX timeout also recorded.

## Task 5: Resolve current-versus-historical evidence semantics

**Assessment:** `.specify/bugs/supply-chain-query-evidence-revision/assessment.md`

**Files:**
- Test: `user-server/internal/repository/supply_chain_query_data_test.go`
- Test: assistant provider tests identified by assessment.
- Modify only confirmed query/assistant repository and projection files.
- Test record: `.specify/bugs/supply-chain-query-evidence-revision/test.md`

- [ ] Map evidence revision lifecycle to requirements for current item view, explicit history view, and source-level ACL.
- [ ] Add a multi-revision fixture with a quote changed or withdrawn between revisions and verify exact expected visibility.
- [ ] Observe the guarded DB regression fail before implementing any correction.
- [ ] Keep historical evidence available only through explicit historical behavior if that is required by the source contract; never mix it into a current revision without clear revision attribution.
- [ ] Run repository and assistant tests, rebuild graphify, and commit only after verification.

## Task 6: Audit assistant coverage and candidate truncation

**Assessment:** `.specify/bugs/supply-chain-assistant-coverage/assessment.md`

**Files:**
- Focused assistant tool/provider tests and only the provider/serializer/prompt files named in assessment.
- Test record: `.specify/bugs/supply-chain-assistant-coverage/test.md`

- [ ] Trace provider result coverage through the registered tool serializer to the user-visible assistant response.
- [ ] Test a result outside the previous cap and verify it is returned or an explicit incomplete-coverage message is returned.
- [ ] Test tenant/account/customer ACL filtering before any external rerank or model prompt.
- [ ] Fix only reproduced truncation or disclosure defects; run focused tests, rebuild graphify, and commit this unit.

## Task 7: Verify delivery concurrency and migration safety

**Assessments:**
- `.specify/bugs/supply-chain-outbox-concurrency/assessment.md`
- `.specify/bugs/supply-chain-migration-compatibility/assessment.md`

**Files:** only transport/claim/repository/test or migration/test files explicitly listed by each assessment.

- [ ] Prove whether concurrent dispatchers can send the same pending outbox row more than once before state CAS; use a controlled transport stub and concurrency test without external sends.
- [ ] If a duplicate-send window reproduces, add a claim/lease or equivalent idempotent send guard with expiry/recovery test before code change.
- [ ] Run migrations twice and upgrade representative prior schema/data in the dedicated local DB, checking constraints and existing rows.
- [ ] Never run migration validation on production. If the dedicated DB is unavailable, record the guard and exact blocked command.
- [ ] Rebuild graphify and commit each independently verified fix.

## Task 8: Final validation and integration handoff

- [ ] Recheck current main owner, HEAD, dirty status and active jobs before integration.
- [ ] Run all applicable focused suites; run broader user-server and user-web checks only if test standard impact analysis requires them and the heavy slot is free.
- [ ] Run `python3 scripts/check-layer-boundary.py`, applicable API/i18n/lint/test/build checks and graphify on final product source.
- [ ] Complete UI verification with `browser-debug-rule` and ego-lite, one explicit element at a time, only after a valid local app and safe synthetic identity exist.
- [ ] Keep production online cases blocked unless deployed SHA includes fixes, controlled synthetic recipient/channel is verified, and all GATE-08 evidence is recorded.
- [ ] Update acceptance matrix per case; distinguish static review, test source, executed local test, and online evidence.
- [ ] Deliver validated branch/commit range and exact merge prerequisites to the single master integrator; integrate with fast-forward only after clean stable master handoff.

## Coverage review

- Search requirements R04/R13, Q04/Q05/Q08, D05/D09 and UI-05/UI-06 are covered by Task 2. Search mode must expose truthful coverage; semantic retrieval remains a separate validated provider concern if no compatible existing service is available.
- Ranking requirement R05 and GATE-06 are covered by Task 3.
- Context requirements R02/R03, D04 and AD-02/TU-02/G04/G12 are covered by Task 4.
- Current evidence revision behavior is covered by Task 5.
- Assistant R14/D10 and AS-01..04/G04 coverage behavior is covered by Task 6.
- Delivery GATE-07 and NT/JRN cases plus migration compatibility are covered by Task 7.
- Online synthetic acceptance, UI evidence, GATE-08 and safe integration are covered by Task 8; no static or local test is represented as online pass.

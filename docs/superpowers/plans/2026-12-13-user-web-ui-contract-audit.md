# 用户端 Web UI 契约审查实施计划

> **For agentic workers:** Execute this plan inline with `superpowers:executing-plans`; complete each checklist item in order and review evidence before changing product behavior.

**Goal:** Independently audit all 297 tracked user-web Vue components against current routing, state, API, backend and runtime consumers; record each component and fix only source-proven UI-contract defects.

**Architecture:** Use a path-complete component ledger as the audit index. For every control, trace the source value through event handling, request serialization, backend validation/storage and runtime consumers; for read-only pages, trace route/callers, permission/state, rendered output and user feedback. Implement corrections in isolated, test-first batches, retaining persisted compatibility fields unless a separate audit proves removal safe.

**Tech Stack:** Vue 3, Element Plus, Vitest/Vue Test Utils, Vite, Go/Gin backend, repository frontend/backend standards.

---

### Task 1: Freeze the inventory and audit ledger

**Files:**
- Create: `docs/verification/ui-contract-audit/2026-12-13-ledger.md`
- Update: `.planning/2026-12-13-user-web-ui-contract-audit/task_plan.md`
- Update: `.planning/2026-12-13-user-web-ui-contract-audit/findings.md`
- Update: `.planning/2026-12-13-user-web-ui-contract-audit/progress.md`

- [ ] Generate one row for each path returned by `git ls-files 'user-web/src/*.vue'`; verify the count is 297 and there are no duplicate or missing paths.
- [ ] Include columns for component type/route/callers, visible surface/actions, state/permission source, request/response, backend/runtime consumer, validation/error feedback, i18n/tour, current-source evidence, opposing evidence/impact, disposition, tests and status.
- [ ] Record inventory command, baseline commit and the explicit rule that a blank evidence cell means unreviewed rather than passed.
- [ ] Re-run `git diff --check` and `python3 scripts/check-md-links-offline.py .` from the repository root.

### Task 2: Verify routing, navigation and permissions

**Files:**
- Audit: `user-web/src/router/index.js`, `user-web/src/router/modules/*.js`, `user-web/src/utils/menuNavigation.js`, `user-web/src/stores/permission.js`, `user-web/src/layout/Layout.vue`, `user-web/tests/unit/menuRegistry_routes.test.js`, `user-web/tests/unit/router_*.test.js`
- Cross-check: `user-server/internal/router/menu_routes.go`, `user-server/internal/controller/menu.go`, permission and menu services/repositories.
- Update: corresponding ledger rows and findings.

- [ ] Build the current route-to-module-to-component mapping, including aliases, redirects, detail/action routes and the `/system/` lazy-load branch.
- [ ] Trace menu entries from authorized backend tree through frontend display projection, and verify server authorization remains authoritative.
- [ ] Confirm each apparent unused route-loader array against all reads/writes and route tests before considering removal.
- [ ] Run the affected router/menu Vitest files; only make a code change after a focused failing test demonstrates a mismatch.

### Task 3: Audit system and administration controls

**Files:**
- Audit all `user-web/src/views/system/*.vue` pages and their `user-web/src/api/*` dependencies.
- Cross-check: `user-server/internal/router`, `internal/controller`, `internal/service`, `internal/repository`, `internal/model`, runtime call sites and relevant Go tests.
- Update: corresponding ledger rows and findings.

- [ ] For each visible field, button and switch, trace loaded value, local state, submitted payload, endpoint, server validation/persistence, runtime read and displayed success/failure.
- [ ] Verify configuration precedence and “no consumer” claims across executable code, parameter metadata, environment variables and dynamic registries before classifying a control as dormant.
- [ ] Reproduce LTC full-document preservation, system-config load-failure protection, feature-flag filter semantics and other source-proven candidates in focused tests before any implementation.
- [ ] Keep stored fields when only the UI exposure/write is invalid; do not add new backend business semantics without a separate decision.
- [ ] Run the narrow Vitest and Go packages associated with each correction, then targeted ESLint for changed frontend files.

### Task 4: Audit CRM, customer and sales flows

**Files:**
- Audit: `user-web/src/views/{crm,customer360,customerEvent,customerImportJob,customerJourney,customerSession,clue,leads,followups,objection,confidence,conversionFunnel,orderDraft,salesWorkbench,SalesCockpit,analytics,reports}/**.vue` and imported shared components/APIs.
- Cross-check: matching API modules, router modules, stores/composables and `user-server` handlers/services/runtime consumers.
- Update: corresponding ledger rows and findings.

- [ ] Trace each page’s main list/detail/edit/action path, query filters, pagination, empty/loading/error states and permission gates.
- [ ] For persisted edits, confirm request field names and server validation against the rendered form and result feedback.
- [ ] Record component-specific evidence and mark unobservable external behavior as blocked with the missing contract named.
- [ ] Add a focused regression test before each behavior correction; run relevant Vitest and Go tests.

### Task 5: Audit channels, inbox and outreach

**Files:**
- Audit: `user-web/src/views/{channels,chat,chatChannel,inbox,messageHub,messageJourney,email,sms,telegram,whatsapp,whatsappBot,whatsappCloud,wecomAccount,qq,feishu,dingtalkApp,businessAccountAuth,platformAccount,reachPipeline,marketingFlow,workflowOrchestrator,approvalTask}/**.vue` and imported shared components/APIs.
- Cross-check: matching API modules, channel adapters, router/controllers/services and runtime delivery/permission paths.
- Update: corresponding ledger rows and findings.

- [ ] Trace list/detail/edit/send/test/retry actions to the actual backend/adapter and verify user feedback reflects persistence or delivery rather than request acceptance alone.
- [ ] Verify credential masking, scope/tenant ownership, cloud/local mode compatibility, asynchronous job status and failure paths against current DTOs and services.
- [ ] Do not send messages, change live credentials or invoke production integrations during audit.
- [ ] Test any correction with isolated fixtures/mocks and relevant backend unit tests.

### Task 6: Audit AI, knowledge, content and extension-market flows

**Files:**
- Audit: `user-web/src/views/{aiAgent,aiInsightDraft,aiProductivity,dialogueMemory,faq,feedbackLoop,humanize,intentRecognition,kb,knowledge,knowledgeBase,KnowledgeWorkspace,llmRouting,mcp,persona,sopAgent,sopTemplate,unknownQuestion,assetBundle,assetMarket,moduleMarket,templateMarket,scriptTemplate,livecode,community}/**.vue` and imported shared components/APIs.
- Cross-check: API modules, feature gates, server controllers/services/runtime selection, authorization and external integration contracts visible in source.
- Update: corresponding ledger rows and findings.

- [ ] Trace configuration and content objects through save/publish/install/evaluate flows, including validation, versioning and result state.
- [ ] Verify global feature toggles against runtime consumers separately from object-level settings.
- [ ] Keep unsupported third-party behavior explicitly blocked rather than inferred.
- [ ] Add and run focused tests for any confirmed UI-contract correction.

### Task 7: Audit remaining pages, shared components and embedded surfaces

**Files:**
- Audit every remaining `user-web/src/views/**/*.vue`, all `user-web/src/components/**/*.vue`, `user-web/src/layout/**/*.vue` and `user-web/src/App.vue` not already covered.
- Cross-check: all callers/import sites, props/emits, router/menu state, API modules and shared styles affecting behavior.
- Update: remaining ledger rows and findings.

- [ ] Enumerate uncovered paths mechanically and compare with the ledger; every path must be reviewed or explicitly blocked.
- [ ] For shared components, review each call-site context that changes visibility, permissions, values or event handling.
- [ ] For embedded/public pages, trace the actual embedding or public route contract and avoid assuming an authenticated admin context.
- [ ] Run targeted tests/lint for any affected shared behavior.

### Task 8: Verify onboarding tours, translations and route alignment

**Files:**
- Audit: `user-web/src/config/onboarding/pageTours.ts`, `user-web/src/composables/useOnboarding.ts`, tour consumers in layout/components, locale files, and `user-web/tests/unit/onboarding_*.test.js`.
- Cross-check every selector against its current route component/template and every key against all shipped locales.
- Update: tour-related ledger rows and findings.

- [ ] Match route/name registrations to router definitions and redirect destinations.
- [ ] Match each tour selector to the current component’s rendered selector source; dynamic Element Plus selectors that cannot be proven statically remain unverified until actual DOM evidence is collected.
- [ ] Check locale-key parity and page-tour condition/visibility logic.
- [ ] Add focused tests for proven route/selector mismatch and run all onboarding Vitest tests.

### Task 9: Close the audit and run final verification

**Files:**
- Update: `docs/verification/ui-contract-audit/2026-12-13-ledger.md`, `docs/verification/ui-contract-audit/2026-12-13-summary.md`, `.planning/2026-12-13-user-web-ui-contract-audit/{task_plan,findings,progress}.md`
- Product files: only those changed by individually verified correction batches.

- [ ] Compare ledger component paths and count against `git ls-files 'user-web/src/*.vue'`; require exactly 297 unique rows and no blank audit status.
- [ ] Run affected targeted suites and then `cd user-web && npm run test`, `npm run lint:check`, and `npm run build`; run applicable Go tests for changed backend packages.
- [ ] Run `git diff --check`, the offline Markdown link checker, and `python3 -c "from graphify.watch import _rebuild_code; from pathlib import Path; _rebuild_code(Path('.'))"` after code changes.
- [ ] Record tested tree/commit, exact commands, results, and any external blockers; do not claim browser verification without compliant interaction evidence.
- [ ] Stage and commit only the verified task files; exclude `user-web/node_modules` and all other-worktree work.

# Tasks: Scope SupplyChain Workers by Tenant

**Input**: `specs/024-supply-chain-tenant-scope/spec.md` and `plan.md`

**Prerequisites**: Approved tenant allowlist behavior; plan and spec present

## Phase 1: Configuration Parsing

- [x] T001 Add table-driven failing tests for valid singleton/list parsing, numeric ordering, duplicate normalization, empty tokens, whitespace, signs, zero, overflow, wildcard and non-decimal values in `user-server/internal/app/supply_chain_worker_wiring_test.go`.
- [x] T002 Run `GOMAXPROCS=2 go test -p 1 ./internal/app -run '^TestParseSupplyChainWorkerTenantIDs$' -count=1` and verify parser cases fail for the expected missing parser.
- [x] T003 Implement `parseSupplyChainWorkerTenantIDs` in `user-server/internal/app/supply_chain_worker_wiring.go`; parse only positive decimal IDs within the repository tenant ID range, deduplicate and sort numerically.
- [x] T004 Rerun the parser test and verify all valid and invalid cases pass.

## Phase 2: Runtime Fail-Closed and Tenant Isolation

- [x] T005 Add failing startup/config tests in `user-server/internal/app/supply_chain_worker_wiring_test.go` showing all-off remains disabled, while any enabled worker with missing or invalid tenant IDs does not start.
- [x] T006 Run the focused startup/config test and verify the missing/invalid-scope assertions fail before implementation.
- [x] T007 Add a testable tenant iteration seam to `SupplyChainWorkerRuntime` and a cycle callback test proving only the normalized configured IDs receive exact tenant contexts, in numeric order, without a database/global tenant query; do not claim direct per-stage database instrumentation.
- [x] T008 Run the focused runtime scope test and verify the missing iteration seam causes the expected failure before implementation.
- [x] T009 Implement fail-closed allowlist validation in `InitSupplyChainWorkerRuntime` and replace global tenant discovery in `runOnce` with deterministic iteration over the validated allowlist in `user-server/internal/app/supply_chain_worker_wiring.go`.
- [x] T010 Run all focused worker wiring tests, including existing default-off and sender channel allowlist tests.

## Phase 3: Deployment Contract and Final Validation

- [x] T011 Document `SUPPLY_CHAIN_WORKER_TENANT_IDS`, its positive decimal CSV syntax, duplicate normalization, invalid-value fail-closed behavior, and independence from sender channel/account/recipient gates in `docs/DEPLOYMENT_GUIDE.md`.
- [x] T012 Run `gofmt` on changed Go files, `git diff --check`, focused `internal/app` tests, and the relevant environment documentation/static checks.
- [x] T013 Run `GOMAXPROCS=2 make vet` and `GOMAXPROCS=2 make test-go` against the dedicated `mtk-postgres-test` database after checking Go build resource availability.
- [x] T014 Review exact changed paths and commit only verified feature files; do not push or deploy until the official release gates are satisfied.

## Acceptance

- With all workers disabled, no runtime starts regardless of allowlist.
- Any worker enabled with missing or invalid tenant scope results in no worker runtime.
- Valid duplicates are normalized; configured tenants execute once in numeric order.
- A run configured for tenant18 invokes the existing tenant-cycle orchestration only for tenant18 under tenant18 context and does not globally discover tenant IDs; each stage continues receiving that scoped context through the existing orchestrator.
- Existing sender channel allowlists and per-recipient authorization remain independent and unchanged.
- No Personal WeChat outbound or generic bridge outbox claim/replay behavior is added.

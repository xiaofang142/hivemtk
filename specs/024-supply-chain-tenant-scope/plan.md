# SupplyChain Worker Tenant Scope Implementation Plan

> **For agentic workers:** Use this plan task-by-task with test-first changes and frequent verification.

**Goal:** Require an explicit tenant allowlist for enabled SupplyChain workers and ensure every worker stage processes only those tenant IDs.

**Architecture:** Parse and validate a process-level tenant allowlist before worker construction. The runtime iterates the normalized allowlist directly instead of discovering tenants globally; each stage receives the existing tenant-scoped context. Keep the independent sender-channel allowlist and dispatch authorization checks unchanged.

**Tech Stack:** Go, GORM, PostgreSQL, existing SupplyChain worker services and Go tests.

---

## Scope and files

- Modify `user-server/internal/app/supply_chain_worker_wiring.go` to parse the tenant allowlist, refuse worker startup when any worker is enabled without a valid allowlist, and iterate only normalized IDs.
- Modify `user-server/internal/app/supply_chain_worker_wiring_test.go` with parser, fail-closed startup, and deterministic tenant-cycle tests using existing fixtures/fakes.
- Modify `docs/DEPLOYMENT_GUIDE.md` to document `SUPPLY_CHAIN_WORKER_TENANT_IDS`, its syntax, fail-closed behavior, and interaction with existing independent worker/sender switches.
- Modify `.specify` feature documents only in `specs/024-supply-chain-tenant-scope/`; do not change `.specify/feature.json`.

## Technical decisions

- Empty or invalid scope while all workers are off preserves the default-off runtime.
- If extraction, matching, or outbox processing is requested, an absent or invalid allowlist prevents runtime construction and logs only a sanitized diagnostic.
- Parse positive base-10 tenant IDs bounded by the database tenant ID type; reject empty tokens, signs, whitespace inside tokens, zero, overflow, non-decimal characters and `*`. Remove duplicate valid IDs and sort ascending numerically.
- `runOnce` iterates only configured IDs. It does not query a global tenant list. For each ID it creates the existing tenant context and runs the existing tenant stages in order.
- Do not change Personal WeChat ingress/outbound, generic bridge outbox, sender channels, recipient authorization, or database schema.
- No new endpoint or tenant configuration write is part of this feature.

## Constitution check

- Five-layer boundaries: app wiring remains composition/orchestration; no SQL or controller behavior added.
- Tenant isolation: missing/invalid scope fails closed; every execution stage gets a tenant context.
- Test-first: add RED cases before production changes, then run focused app tests and relevant integration tests against the dedicated test database.
- Documentation: deployment environment contract is updated in the same change.
- Release: run required quality gates and official API release chain only after all gates pass; never use `--force` or skip tests.

## Implementation sequence

1. Add failing table-driven parser tests for valid singleton/list, numeric ordering, deduplication, empty tokens, malformed values, zero, overflow and wildcard.
2. Add failing runtime tests proving default-off remains unchanged and an enabled worker with absent/invalid tenant scope is not constructed.
3. Add a normalized multi-tenant runtime test proving only allowlisted IDs reach the tenant-cycle entry point with matching tenant contexts; inspect the runtime to verify it no longer performs global tenant discovery. The existing `runTenant` orchestration continues to pass that context to each stage; this test does not independently instrument their database calls.
4. Implement parsing and fail-closed runtime setup with minimal changes.
5. Replace global tenant discovery in `runOnce` with iteration over the validated allowlist, preserving cancellation checks and existing per-tenant context creation.
6. Run focused app tests, then relevant service/repository tests, then full Go suite and vet using the dedicated test DB and resource policy.
7. Update the deployment guide, run documentation/static checks, inspect exact diff and commit only the feature files.

## Acceptance evidence

- Parser tests pass for every acceptance and edge case in the spec.
- Runtime cycle test shows only normalized allowlisted IDs reach the tenant-cycle entry point with matching tenant contexts; `runOnce` contains no global tenant discovery query. Existing stage APIs retain tenant-scoped contexts and authorization checks, but this test does not instrument each stage's database calls.
- Existing worker default-off and sender allowlist tests remain green.
- Full Go suite and vet pass before any push/deploy attempt.
- No production worker flag or tenant configuration is changed as part of implementation.

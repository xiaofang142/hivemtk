# Feature Specification: Scope SupplyChain Workers by Tenant

**Feature Branch**: `024-supply-chain-tenant-scope`

**Created**: 2026-12-20

**Status**: Draft

**Input**: User description: Restrict SupplyChain worker processing and outbound delivery to an explicitly selected tenant for the tenant18 ad/tutoring acceptance.

## User Scenarios & Testing

### User Story 1 - Restrict background processing (Priority: P1)

An operator enables SupplyChain workers for an explicitly configured tenant set so only those tenants’ extraction, projection, match, and outbound delivery state is processed.

**Why this priority**: Worker activation currently discovers all tenants that have SupplyChain tasks, which can cause side effects outside the acceptance scope.

**Independent Test**: Configure an allowlist, run one worker cycle with an instrumented tenant-cycle callback, and verify only normalized allowlisted IDs are passed with matching tenant contexts. Verify the runtime does not enumerate tenant IDs globally.

**Acceptance Scenarios**:

1. **Given** workers are disabled, **When** the runtime starts, **Then** it performs no SupplyChain work regardless of tenant configuration.
2. **Given** processing is enabled for tenant 18 only, **When** a worker cycle runs, **Then** extraction, projection, matching, and outbox dispatch are invoked only with tenant 18 scope.
3. **Given** tenant 18 is the only configured scope, **When** a worker cycle runs, **Then** no other tenant ID is passed to the tenant-cycle entry point.

### User Story 2 - Fail closed on invalid scope (Priority: P1)

An operator receives a clear disabled state when worker processing is requested without a valid tenant scope.

**Why this priority**: Missing or malformed scope must never silently widen a tenant-scoped acceptance to all tenants.

**Independent Test**: Configure worker enablement with missing, empty, zero, malformed, overflow, wildcard, or empty-token scope values and verify the runtime does not start; configure duplicate valid IDs and verify normalized processing order.

**Acceptance Scenarios**:

1. **Given** any worker processing switch is enabled, **When** tenant scope is missing, empty, zero, malformed, or wildcard, **Then** the runtime remains disabled and emits a diagnostic.
2. **Given** scope contains valid positive tenant identifiers, **When** the runtime processes a cycle, **Then** it processes each configured tenant once in deterministic order.
3. **Given** tenant scope contains duplicate valid identifiers, **When** configuration is parsed, **Then** duplicates are removed and IDs are sorted numerically before processing.

## Edge Cases

- Empty tenant scope while all workers are disabled preserves the default-off behavior.
- Empty tenant scope while any worker is enabled keeps all workers disabled.
- Tenant identifier zero, integer overflow, non-decimal tokens, wildcard, and empty tokens invalidate the entire configured scope. Duplicate valid identifiers are removed and numerically sorted.
- A tenant with no task or delivery rows is processed as an empty scoped cycle without enumerating other tenants.
- Context cancellation stops the current cycle before later tenants are processed.

## Requirements

### Functional Requirements

- **FR-001**: Worker processing MUST remain disabled by default.
- **FR-002**: An enabled worker runtime MUST require an explicit, valid tenant allowlist.
- **FR-003**: The runtime MUST process only tenant identifiers present in the allowlist and MUST NOT discover or iterate unlisted tenant identifiers.
- **FR-004**: Extraction, projection, matching, and outbox dispatch MUST all receive a tenant-scoped context for each allowed tenant.
- **FR-005**: Missing or invalid tenant scope MUST fail closed without starting worker processing.
- **FR-006**: Tenant allowlist parsing MUST accept only positive decimal identifiers, reject zero/overflow/non-decimal/wildcard/empty entries, and deduplicate valid identifiers into numeric ascending order.
- **FR-007**: Outbound sender channel allowlists and existing tenant/account/recipient authorization checks MUST remain required and independent of the tenant allowlist.
- **FR-008**: This feature MUST NOT change message ingress behavior, invoke Personal WeChat outbound, or claim/replay generic bridge outbox entries.
- **FR-009**: Worker logs MUST report disabled/invalid scope without exposing credentials, recipient identities, or message content.

### Key Entities

- **Worker tenant allowlist**: Process configuration naming tenants whose SupplyChain work may be processed by this runtime.
- **Tenant-scoped worker cycle**: One cycle of extraction, projection, match, and outbox processing bound to a single allowed tenant.

## Success Criteria

### Measurable Outcomes

- **SC-001**: With tenant 18 configured, the runtime invokes the tenant-cycle entry point only for tenant 18 and binds its context to tenant 18; the runtime performs no global tenant discovery query.
- **SC-002**: Every invalid or absent allowlist combined with an enabled worker switch results in zero worker cycles.
- **SC-003**: Existing default-off behavior and outbound sender channel allowlisting remain unchanged.
- **SC-004**: Tests prove that an unlisted tenant ID is never passed to the tenant-cycle entry point. Existing stage APIs retain their tenant-scoped input and authorization checks; this feature test does not independently instrument database access inside each stage.

## Assumptions

- Tenant scope is process configuration and is independent from the existing channel sender allowlist.
- Multiple tenant identifiers may be supported for normal deployments, while tenant18 acceptance configures only tenant18.
- This feature constrains background SupplyChain workers; it does not alter authenticated inbound gateway behavior.
- Production activation remains an operator-controlled release step after the API candidate passes required quality and deployment gates.

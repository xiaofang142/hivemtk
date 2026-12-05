# T2 cron lease recovery repair

## Source and scope

Base: `6a9f637844b039150179c6722019255c920d354e`. The reviewed four-file binary diff SHA256 is `5de0dfc6f0f7596a6b94cc676bee8686b6b2ca130d8b7cdd05742119dfd91c2c`. Changes are limited to the crawler jobs repository, crawler service, cron recovery tests and crawler jobs migration test.

## Repair

- Recovery selection, execution and claims use the same lease rule. A future lease wins over an old start time; only NULL leases use the legacy start/creation timestamp fallback.
- Deleted or missing sources use a separate orphan claim and terminal path. Tenant, status, exact token and unexpired lease are mandatory. Finalization also checks live-source absence in its UPDATE, without modifying source summaries or ingesting content.
- Source query and terminal-write errors preserve their identities. Resume distinguishes durable failed crawls from persistence errors. A stale selection advanced by another worker is benign contention, with the existing public status message retained.
- Live-source locking, tenant isolation, same-source serialization and ordinary ingestion fences retain their existing checks. Network work remains outside claim transactions.
- Restart readiness follows a committed claim; the parent verifies the visible lease before terminating its own child. Takeover fixtures replace the token. Legacy migration tests recreate their owned starting schema and page table each iteration.

## Review and acceptance boundary

The initial review's two Important concurrency findings were reproduced, fixed and re-reviewed. Final review: 0 Critical / 0 Important / 0 Minor. Five targeted regression events, 93 full-cron events, 56 affected crawler events and 300 three-round race events passed with zero skips. Vet and affected-package build exited 0. Complete saved-log and exact-test-set audits passed.

This report records the reviewed branch repair. It does not declare latest-main combination or actual-main regression complete. No push, deployment, external delivery, production write or shared configuration/credential change is part of this repair.

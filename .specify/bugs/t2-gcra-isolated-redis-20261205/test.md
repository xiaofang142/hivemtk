# Dedicated Redis fixture verification

Baseline: `c0ac0c36a1a73ff545993ce15ec88a98f1924cbd`. Source: `user-server/internal/service/reach_gcra_limiter_test.go` only.

Preflight verified the hardcoded endpoint mismatch in source. No baseline behavior test was run against the other owner's Redis. The first owned-fixture attempt was rejected by sandbox syntax before Go started; it contributes no source pass or failure.

The repaired sandbox was exercised before Go: the owned dynamic loopback endpoint connected; shared 6379 and 8203 were denied with EPERM before connection. The dedicated Redis container, owner label, run identity and published port were checked at each launch. Authentication is synthetic and the fixture is exclusive to this acceptance run.

Branch verification completed on the baseline plus source patch SHA256 `2980767f634cc0132296c9d1dbf20c069581bb8a92b2ea67be54d4cfae1c4394`: five real Redis GCRA cases and one existing AST fixture-safety case passed; cache coverage passed 72 top-level cases and six subtest events, 78 events total; build and vet exited 0; three GCRA race rounds passed 18 events. There were no skips or failures. Full saved-log and exact source-derived test-set audits passed, including each round and every started test's terminal event. Every stage retained stable source identity, the original resource gate, private cache, local toolchain, environment scrub and allowlisted database identity.

Independent read-only review found 0 Critical, 0 Important and 0 Minor issues. Diff, gofmt, layer boundaries, architecture, naked-goroutine and GORM checks passed. Four unchanged architecture advisories have explicit prior manual classifications whose file hashes are revalidated for this patch; no gate was suppressed.

Evidence is in `internal-docs/t2-acceptance-20261205/` at the workspace root: `user-gcra-fixture-branch-stages-audit.json`, `user-gcra-fixture-branch-exact-audit.json`, `user-gcra-fixture-branch-static.json`, `user-gcra-fixture-independent-review.json`, and the per-stage Redis launch receipts. The new actual-master delta is reviewed separately before integration. Local commit, combined-source validation and actual-master regression follow this branch report; the external module-closure receipt is authoritative for their final results. Full-product and platform acceptance are separate subsequent phases. A blocked stage never counts as a pass.

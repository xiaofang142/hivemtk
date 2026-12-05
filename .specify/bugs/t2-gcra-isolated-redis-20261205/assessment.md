# T2 GCRA dedicated Redis fixture assessment

Baseline `c0ac0c36a1a73ff545993ce15ec88a98f1924cbd`; branch `test/t2-gcra-isolated-redis-20261205`. Owned source: `user-server/internal/service/reach_gcra_limiter_test.go`. Production code is unchanged.

Full-product preflight found another owner's Redis published on localhost 6379. GCRA tests hardcode that address, ignoring the dedicated endpoint used by cache tests. Cache integration tests execute `FLUSHDB` on DB15, so a new full run cannot use or modify the existing instance. This is a newly discovered fixture isolation gap, not a replay of a closed module.

The test fixture now requires `REDIS_TEST_ADDR`, accepts `REDIS_TEST_PASSWORD`, and fails when an explicitly configured endpoint is unavailable. Missing configuration skips without accessing a default server. The five existing GCRA behavior tests remain unchanged and must run against an owned authenticated Redis.

An external wrapper validates container ID, owner label, published loopback port and Redis run ID, then injects only the owned endpoint and synthetic authentication after the original runner's credential scrub. Its child sandbox additionally denies shared Redis ports. Original runner, native resource gate, local toolchain, private cache and database safeguards remain unchanged. A first sandbox parse rejection occurred before Go and is not a source test result.

Acceptance requires real GCRA and cache behavior coverage on the owned fixture, checked logs and exact test counts, applicable build/vet and race checks, independent review, a scoped local commit, reviewed current-master integration and actual-master regression. Full-product and platform Go validation remain pending. No push, deployment, external sending, production or shared configuration/credential write is authorized.

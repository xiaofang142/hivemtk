# T2 cron lease recovery validation

## Identity and isolation

Validated base: `6a9f637844b039150179c6722019255c920d354e`. Validated source patch SHA256: `5de0dfc6f0f7596a6b94cc676bee8686b6b2ca130d8b7cdd05742119dfd91c2c`. Evidence resides in workspace `internal-docs/t2-acceptance-20261205/`; metadata preserves source before/after, complete logs, patch, runner and sandbox hashes. All listed final stages kept source stable.

Execution used the original build-budget gate, private cache, installed local Go toolchain, GOMAXPROCS=2, package parallelism 1, loopback sandbox and a child environment stripped of real credentials and inherited proxies. Database access was limited to the allowlisted dedicated test database and per-test synthetic FA12 schemas. Credentials were read only into child memory and redacted from saved output.

## Executed evidence

| Stage | Saved metadata stem | Result |
|---|---|---|
| Original clean-source reproduction | `user-cron-recovery-red-152831` | 16 failing parent/subtest events plus one package failure |
| Added lease boundaries | `user-cron-lease-regression-red-153532` | 12 fail, 1 pass; establishes pre-repair behavior |
| Review concurrency reproduction | `user-cron-concurrency-review-red-154935` | 5 fail, no skips |
| Both concurrency regressions after repair | `user-cron-concurrency-review-green-155158` | 5 pass, no skips |
| Complete cron package | `user-cron-reviewed-full-package-155242` | 93 pass, no skips |
| Crawler repository/service/controller | `user-cron-reviewed-crawler-dependents-155253` | 56 pass, no skips |
| Four affected packages, vet | `user-cron-reviewed-affected-vet-155301` | Exit 0 |
| Four affected packages, race, count=3 | `user-cron-reviewed-recovery-race-155305` | 300 pass, no skips |
| Four affected packages, build | `user-cron-reviewed-affected-build-155428` | Exit 0, no diagnostics |

The earlier repeated migration failure was a real fixture failure, retained in `user-cron-pre-fixture-race-failure-audit.json`. It was not counted as a successful phase. The existing schema-reset helper fixed the residue; a three-repeat migration check passed before the final reviewed race run, which also executes that migration test three times.

## Audit and remaining scope

`user-cron-reviewed-branch-stages-audit.json` and `user-cron-reviewed-branch-coverage-audit.json` passed: every started test has its terminal event; expected test sets and repeated occurrences match; no failure, build failure, data-race or default model-request markers remain. Expected panic-recovery output is accepted only under its named passing test. Independent review has no remaining findings.

The saved build log contains only the budget gate's RUN line; exit 0 and stable source establish this build result without replay. These are branch results. Latest-main combination validation and actual-main regression must precede module closure. Product-wide acceptance, email fixtures, platform acceptance and final fixed-source graph remain T2 work. Real-model gaps recorded by earlier modules remain uncovered; these local crawler fixtures make no real-model acceptance claim.

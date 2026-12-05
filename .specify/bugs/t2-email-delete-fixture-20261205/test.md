# T2 email deletion fixture validation

## Fixed input

Baseline `c6010905e287a5cc9cecc2fedaad942a652e961f`; corrected source patch `1a5cb25b83558a700dfd95c260a13ac5ff166a88363fe379d719eba696c510ef`. Evidence is stored in workspace `internal-docs/t2-acceptance-20261205/`.

| Stage | Current evidence | Result |
|---|---|---|
| Strict stale-ID regression | `user-email-delete-strict-red-162122.json`, `user-email-delete-strict-red-audit.json` | One expected failure, zero skips; insertion affected one row and saved ID differed from requested ID |
| Saved-ID deletion | `user-email-delete-saved-id-green-162313.json`, `user-email-delete-saved-id-green-audit.json` | One pass, zero skips; full log and exact source identity verified |
| EmailList service | `user-email-branch-service-162529.json` | 25 passing test events, zero skips |
| EmailList repository | `user-email-branch-repository-162536.json` | 22 passing events: 12 top-level tests and 10 subtests, zero skips |
| EmailList controller | `user-email-branch-controller-162538.json` | 18 passing test events, zero skips |
| Affected vet and build | `user-email-branch-vet-162550.json`, `user-email-branch-build-162553.json` | Both exit 0 |
| Complete logs and exact test sets | `user-email-branch-stages-audit.json`, `user-email-branch-coverage-audit.json` | Both passed; all started tests terminated with passing results and expected occurrence counts |
| Independent review | `user-email-review.md` | 0 Critical, 0 Important, 0 Minor |
| Earlier race startup attempts | `user-email-branch-race-162721.json`, `user-email-branch-race-after-reports-163301.json` | Blocked before Go by original heavy-slot gate; no test outcome |
| Three-round race | `user-email-branch-race-staged-163449.json` | 195 passing events, zero skips; source stable |
| Race complete logs and exact occurrences | `user-email-branch-race-stages-audit.json`, `user-email-branch-race-coverage-audit.json` | Both passed; all 55 selected top-level tests and their subtests executed three times and terminated with passing results |

The controller checks include stub routes; they are HTTP-contract coverage and do not substitute for the service/repository database assertions. The exact source audit covers every selected top-level test and repository subtest, not just aggregate counts. Full saved logs contain no unexpected panic, build failure, data-race or default-model request/error markers.

## Isolation and pending work

Tests used the existing isolated runner, local Go 1.27.4, private cache, original resource gate, scrubbed inherited credentials/proxies, loopback sandbox and allowlisted dedicated product test database. Test selection was limited to EmailList paths; immediate-send SMTP tests were excluded. No production source or environment, shared configuration or credentials changed; no external sending, push or deployment occurred.

Branch execution, full-log, exact-set, three-round race, static and independent-review gates are complete on the stated source patch. Report-only updates preserve that source identity. A local commit, reviewed current-master combination, local integration and actual-master regression are still required before email-module closure. T2 remains open; T3 has not started.

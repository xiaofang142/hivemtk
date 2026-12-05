# Bug Verification: Notification count scopes

- **Slug**: notification-count-scopes-20261205
- **Tested**: 2026-12-05
- **Assessment**: `assessment.md`
- **Fix**: `fix.md`
- **Result**: partial
- **Verified scope**: local frontend regression and static checks
- **Source baseline**: `807b72859fe8a9d2e2af8d49ef6ed8d07b358b24`
- **Tested candidate tree**: `bde662883f3c83aa901bef5b16c8793a64e8c16d`
- **Branch**: `fix/notification-count-scopes-20261205`
- **Committed candidate**: `1ef6cde76473bff8e0d29c5724f71930e77dec00`; commit tree matches the tested candidate tree; tracked worktree clean after commit

## Summary

The automated equivalent reproduces the source defect before the patch and passes after it. The original global count collapse and false page-count fallback no longer occur in mounted component tests. All 27 selected tests pass with zero skipped cases. Production/browser acceptance and final combined gates were intentionally not run by this child; this is not a claim of production resolution.

## Checks Performed

Commands below ran in `user-web/` except Git commands, which ran from the task worktree root.

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| RED reproduction | `npm run test -- tests/unit/notification_count_scopes.test.js --maxWorkers=1 --no-file-parallelism` | expected fail, exit 1 | 9 failed, 7 passed; count collapsed 9491 to 0 rather than 9490 |
| GREEN reproduction | same command after fix | pass, exit 0 | 16 passed, 0 failed, 0 skipped |
| Related regression | `npm run test -- tests/unit/notification_count_scopes.test.js tests/unit/locale_catalog_contract.test.js --maxWorkers=1 --no-file-parallelism` | pass, exit 0 | 27 passed, 0 failed, 0 skipped; 2 files; 8.60 seconds |
| Scoped ESLint | `npm exec --no -- eslint src/views/Notifications.vue tests/unit/notification_count_scopes.test.js --max-warnings=0` | pass, exit 0 | No errors or warnings after correcting an initial empty-catch diagnostic |
| JavaScript syntax | `node --check tests/unit/notification_count_scopes.test.js` | pass | No diagnostics |
| Locale/CSS static assertions | inline Node assertions parsing resources/labels and comparing the scoped style block against the baseline via `git show` | pass | Both locale JSON files valid/nonempty; one registered bundle; existing CSS byte-for-byte unchanged |
| Staged whitespace | `git diff --cached --check` | pass | No diagnostics |
| Diff/readback | Full modified component/test and staged source/locale diff inspected | pass | Exactly five intended tracked files; API/backend/layout/CSS unchanged |
| Production reproduction after fix | Browser / online write | skipped | Child explicitly forbidden browser and production writes; parent owns online acceptance |
| Full SPA suite/lint/build | Final combined gates | skipped | Parent schedules final acceptance; child limited to lightweight scoped tests/static checks |
| Go/API/DB gates | Go/build/vet/test and real API verification | not-run | No backend/API contract edits; explicitly prohibited for this child |
| Graphify rebuild | Full graph regeneration | skipped | Parent owns heavy scheduling; child source-only scope |
| Independent review/integration | Parent-coordinated review and main update | not-run | Handoff candidate only; no main update, push or deployment |

## Output Excerpts

RED:

```text
Expected: "9490"
Received: "0"
Expected: "—"
Received: "2"
Tests 9 failed | 7 passed (16)
```

GREEN and related regression:

```text
Test Files 2 passed (2)
Tests 27 passed (27)
PASS: existing CSS unchanged; count locale registry/JSON values valid.
```

## Residual Risks

- The count remains an endpoint snapshot; independent concurrent readers/new notifications can change server totals between requests.
- Global read-all intentionally remains unfiltered and was exercised only against local mocks.
- The backend row-state/read-receipt filtering observation recorded in assessment is outside this patch and has not been independently reproduced as a separate bug.
- Existing dependencies were reused without installation; Node v24.22.2, npm 11.19.1 and installed Vitest v4.1.12. Task-local dependency links retain local cache directories.
- `.specify/` reports remain ignored local artifacts, not force-added to Git.

## Recommendation

Send the tested five-file candidate to the parent's independent review and combination queue. Parent performs the applicable final SPA gates and browser checks before accepting the overall T4–T13 item. Do not describe this patch as deployed or production-fixed.

## Parent verification update — 2026-12-05

The parent completed the local follow-ups described in `fix.md`: request-race RED/GREEN, nine-locale orphan cleanup, independent review, real-component synthetic browser checks, and the isolated complete build of `3e794347f52d7430c43ad17f1a11d0daaa77a340`. The final locale selection passed seven files and 58 tests, with zero failures or pending cases; coverage and encoding gates passed. Cleanup review reported critical 0, important 0, minor 0. The latest English browser snapshot and the prior interaction journal contain zero production requests and no browser errors.

The build record confirms exit 0, unchanged original candidate, 703 hashed artifacts, no missing entry assets, generated service worker, and `buildId=3e794347f-1796475082591`. It also records the 6,240-key warn-only unused-locale report. This complete build does not establish a complete test-suite or full-lint result.

Authoritative records are outer `internal-docs/t2-acceptance-20261205/notification-locale-orphan-20261205-200350-verification.json`, `notification-locale-cleanup-independent-review-20261205.json`, `notification-candidate-browser-20261205-verification.json`, `notification-candidate-browser-20261205-latest-locale.json`, and `notification-full-frontend-build-20261205-verification.json`. Candidate verification is complete for those recorded checks; main combination, main regression, deployed-route evidence, and the overall audit remain open. No production read-all, real message, or MSG-01 replay was performed.

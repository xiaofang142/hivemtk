# Bug Fix: Notification count scopes

- **Slug**: notification-count-scopes-20261205
- **Fixed**: 2026-12-05
- **Assessment**: `assessment.md`
- **Status**: applied locally; not integrated or deployed
- **Baseline**: `807b72859fe8a9d2e2af8d49ef6ed8d07b358b24`

## Summary

The four cards identify filtered-result total, all unread, current-page information and current-page warnings. Page-derived statistics no longer write global unread. Unknown/failed/invalid unread-count responses display an em dash with a localized unavailable title. A successful unread-to-read transition decrements a known global count once without going below zero; an unknown global count stays unknown. Read-all retains its unfiltered endpoint and confirmed-success zero state.

## Changes

| File | Change | Notes |
|------|--------|-------|
| `user-web/src/views/Notifications.vue` | modified | Separate global unread from computeStats; explicit card labels; preserve existing layout/CSS and APIs |
| `user-web/tests/unit/notification_count_scopes.test.js` | added | 16 mounted-component regression cases with API-boundary mocks and existing settle helper |
| `user-web/src/i18n/resources.json` | modified | Register the existing assembler's notificationCounts bundle |
| `user-web/src/i18n/locales/notificationCounts.zh.json` | added | Five Chinese count-scope/unavailable labels |
| `user-web/src/i18n/locales/notificationCounts.en.json` | added | Five English labels; other configured locales inherit existing Chinese fallback |

## Tests Added or Updated

- Scope labels and distinct 9679/9491/page-type values.
- Single-row read updates 9491 to 9490; reopening does not write/decrement again.
- Initially read rows, failed single reads and failed read-all preserve prior unread state.
- Read filter and pagination affect filtered total/page types while global unread remains independent.
- Missing, null, negative and string count responses show unavailable; count refresh failure clears the previous snapshot.
- Unknown global unread stays unknown on a single read; visible unread rows retain read-all availability.
- Read-all with a read-status filter uses no filter arguments and sets global zero on success.
- Zero is accepted and never decremented below zero.
- English card rendering and bundle availability in all nine configured locales.

## Local Verification

- RED: `npm run test -- tests/unit/notification_count_scopes.test.js --maxWorkers=1 --no-file-parallelism` → exit 1, 9 failed / 7 passed. Baseline row-read result was `0` instead of `9490`; failed count displayed `2` instead of `—`; labels were generic.
- GREEN: the same command → exit 0, 16 passed / 0 failed / 0 skipped.
- Combined: `npm run test -- tests/unit/notification_count_scopes.test.js tests/unit/locale_catalog_contract.test.js --maxWorkers=1 --no-file-parallelism` → exit 0, 27 passed / 0 failed / 0 skipped, 2 files, 8.60 seconds.
- `npm exec --no -- eslint src/views/Notifications.vue tests/unit/notification_count_scopes.test.js --max-warnings=0` → exit 0, no diagnostics. The initial empty-catch lint error was corrected with an explicit unknown-state assignment before the passing rerun.
- Runtime: Node `v24.22.2`, npm `11.19.1`, installed Vitest `v4.1.12`. Existing dependencies are linked into this task's own node_modules, with hidden cache directories kept local; no install or shared configuration edits.
- No browser, Go, product build, network API verification, push, deployment, production mutation or outbound message was executed. Remote checks used read-only ls-remote; shared refs/configuration were not fetched or changed.

## Deviations from Assessment

None. Locale registration and the two small bundle files are the declared narrow locale expansion; no frontend helper, API module, backend file, existing ledger or large base locale file changed. No spec-kit extensions.yml exists in the task checkout, so no stage hooks were registered.

## Follow-ups

Parent retains independent review, final combined test/lint/build scheduling and browser acceptance. Graphify regeneration is deferred to the parent because this child is explicitly restricted to lightweight frontend checks and scoped source changes. The backend receipt/read-filter observation in the assessment is unverified as a separate defect and remains outside this patch. This report does not assert production resolution.

## Parent update — 2026-12-05

The candidate progressed through the separately recorded request-race correction to `3e794347f52d7430c43ad17f1a11d0daaa77a340`. The original child-stage statements above remain historical. The parent also removed the now-unused top-level `总消息` entry from nine base locale files. Coverage and encoding gates passed without changing their baselines; seven selected test files passed all 58 cases with no failures or pending cases. Independent review of that cleanup found zero critical, important, or minor issues.

The real component, Element Plus, and actual locale resources were checked in ego-browser with synthetic loopback APIs. Evidence covers separate count scopes, repeated viewing, pagination, filtering, a 503 unread-count failure and recovery, empty results, and synthetic global read-all. Production API requests were zero. A final read-only English check on the latest candidate displayed 54 matching notifications, zero global unread, 20 information items on the page, and zero warnings. The synthetic read-all action was not repeated.

An exact-SHA detached build worktree executed the actual `npm run build`, including prebuild, locale generation, the normal Vite configuration, version generation, and PWA output. Exit code was zero; 703 artifacts were recorded, entry assets were present, and `buildId` was `3e794347f-1796475082591`. The original candidate remained unchanged. The build retained the repository's warn-only unused-locale report of 6,240 keys; this is not a zero-warning or full-lint claim.

Evidence resides in outer `internal-docs/t2-acceptance-20261205/`: `notification-locale-orphan-20261205-200350-verification.json`, `notification-locale-cleanup-independent-review-20261205.json`, `notification-candidate-browser-20261205-verification.json`, `notification-candidate-browser-20261205-latest-locale.json`, and `notification-full-frontend-build-20261205-verification.json`. The browser work remains component/synthetic acceptance, not backend, full-route, or deployed-candidate acceptance. MSG-01 returned the integration window to T2; its production operations remain sealed. Latest-main combination, actual-main regression, complete frontend gates, and applicable publication remain open in the existing checklist.

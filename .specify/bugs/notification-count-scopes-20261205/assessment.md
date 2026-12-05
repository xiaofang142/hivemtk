# Bug Assessment: Notification count scopes

- **Slug**: notification-count-scopes-20261205
- **Created**: 2026-12-05
- **Source**: parent session assignment and production evidence supplied in the assignment
- **Verdict**: valid
- **Severity**: medium
- **Owner**: notification-count child; parent owns integration, ledger, browser verification and heavy gates
- **Baseline**: clean master `807b72859fe8a9d2e2af8d49ef6ed8d07b358b24`; both official remote master refs matched via read-only `git ls-remote`
- **Isolation**: `fix/notification-count-scopes-20261205`, `/Users/xiaofang/worktrees/hivemtk-notification-counts-wt`

## Report

The parent observed 9679 unfiltered notifications and 9491 unread. With the read-status filter selected, the list total became 187 while unread remained 9491 and the page type cards showed information 1, warning 0. Parent evidence: workspace-root `internal-docs/t2-acceptance-20261205/online-notifications-read-filter-ready.snapshot.txt`; screenshot `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/hivemtk-online-notifications-read-filter-20261205.png`. This child has not opened or mutated production.

## Symptom

Cards conceal different data scopes. Reading one unread notification resets the global unread count to the number of unread rows on the current page, then subtracts one again. A failed unread-count request also leaves a page count presented as global unread.

## Reproduction

1. Mount Notifications with a mocked paginated list containing two unread rows, filtered total 9679 and unread-count 9491.
2. Activate the first row's View button with markRead mocked to succeed.
3. Expect global unread 9490; baseline computes current-page unread after mutation, then subtracts again.
4. Reject unread-count on load or refresh; expect unavailable global unread rather than a page count or a fabricated zero.
5. Change read-status and page using component inputs; verify explicit filtered-total/page-type labels and independent global unread.

## Suspected Code Paths

- `user-web/src/views/Notifications.vue`: stat labels, loadList, computeStats, onView, onMarkAllRead.
- `user-web/src/api/notification.js`: list accepts filters; unreadCount and markAllRead accept no filters.
- `user-server/internal/controller/notification.go`: list emits list/total/page/size; unread-count emits count; read-all emits marked.
- `user-server/internal/service/notification.go`: unread and read-all span the current user's eligible platform and local notifications.
- `user-server/internal/repository/notification.go`: total is counted after list filters and before pagination.

## Root Cause Hypothesis

High confidence: computeStats assigns both list-derived statistics and global unread, so an independent unread endpoint is only temporarily authoritative. onView invokes computeStats after changing is_read and subtracts again. The same page-derived assignment acts as an incorrect fallback when unread-count fails. Generic labels hide the independent scopes.

## Proposed Remediation

Keep the four-card layout and existing API calls. Label total as matching results, unread as all unread, and type counts as current-page information/warnings. Limit computeStats to total and page type counts. Represent unread as unknown until a valid global count arrives, and reset it to unknown when a count refresh fails. A confirmed unread-to-read transition decrements a known global count once, bounded at zero; an initially read row does not write. Preserve the global read-all endpoint and set global unread to zero only on success. When global unread is unavailable, a visible unread row may still enable the existing read-all action.

**Files likely to change**:

- `user-web/src/views/Notifications.vue`
- `user-web/tests/unit/notification_count_scopes.test.js`
- `user-web/src/i18n/resources.json`
- `user-web/src/i18n/locales/notificationCounts.zh.json`
- `user-web/src/i18n/locales/notificationCounts.en.json`
- This bug directory's `fix.md` and `test.md`.

The locale expansion uses the existing resource-bundle assembler: Chinese and English copy, Chinese fallback for other configured locales. No large base locale files, runtime configuration, dependency manifests or API modules change.

**Tests to add or update**:

- Global unread greater than one page decreases by exactly one after a successful row read; reopening does not decrement again.
- Initially read rows and rejected writes leave the count unchanged.
- Read-status filtering and pagination keep total, page type counts and global unread separate; card labels expose those scopes.
- Failed or invalid unread-count responses display unavailable rather than page-derived counts, including a failed refresh after prior success.
- Unknown unread remains unknown after a row read; visible unread rows retain the global read-all action.
- Read-all remains global with filters active; success sets zero and failure preserves the prior visible state.
- Locale registration resolves the new labels in English/Chinese and all configured fallback locales.

## Risks & Considerations

- No backend aggregates exist in the list response; do not fetch all pages or invent them.
- The existing backend read-status query uses notification row state before service receipt hydration; per-user platform filtering semantics are outside this frontend-only task and require parent triage if independently reproduced.
- Global unread is a snapshot; unrelated concurrent readers/new notifications remain outside this bounded correction.
- Preserve existing filters, detail links, type definitions, CSS, four-card layout and global read-all semantics.
- This task forbids browser work, Go/build/heavy gates, push/deploy, production writes, credentials and shared configuration changes. Parent must run final combined acceptance.
- `.specify/` is ignored by common Git excludes; keep reports local without forced staging.

## Open Questions

None blocking this bounded frontend correction.

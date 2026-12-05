# T2 email deletion fixture correction

## Identity and scope

Branch `fix/email-list-delete-fixture-20261205`, baseline `c6010905e287a5cc9cecc2fedaad942a652e961f`. The only source change is `user-server/internal/email/service/email_list_test.go`; its binary patch SHA256 is `1a5cb25b83558a700dfd95c260a13ac5ff166a88363fe379d719eba696c510ef` and file SHA256 is `c2f0d5367e699f8a2fb610de4edce22afe3b6dc01f04be2becd93f01405ddce1`.

## Correction

The test now uses the ID populated by `EmailList.BeforeCreate` instead of a caller ID that the hook replaces. Fixture creation must succeed with one affected row and a nonzero saved ID; the pre-deletion query must succeed and find exactly one live row. Setup or lookup failures stop the test instead of skipping deletion assertions.

Deletion must hide the row from normal queries while preserving an unscoped row with a valid deletion timestamp. Repeated deletion and deletion of a fresh missing ID must return an error matching `gorm.ErrRecordNotFound`. This distinguishes successful soft deletion from no-op deletion, failed queries and hard deletion.

The production model hook, service, repository, tenant handling and shared test infrastructure are unchanged. The obsolete skip explanation was removed from the modified test; unrelated tests and comments were preserved.

## Review and remaining gates

Independent read-only review of this exact patch reported 0 Critical, 0 Important and 0 Minor findings. Saved ordinary branch logs and exact test-set audits passed. Three-round race completed with 195 passing events, zero skips and passing full-log and exact-occurrence audits on the unchanged source patch. Local commit, current-master combination and actual-master regression remain pending at this report revision; this is not a module-closure claim.

# T2 email deletion fixture assessment

## Scope and evidence

Baseline: `c6010905e287a5cc9cecc2fedaad942a652e961f`, branch `fix/email-list-delete-fixture-20261205`. The owned source file is `user-server/internal/email/service/email_list_test.go`; no production interface or model change is proposed.

The historical full-suite record contains no email failure. It records `TestEmailListService_DeleteEmailList` skipping at line 324 with a claim that mandatory fields prevented fixture insertion. A strict assertion retaining the stale caller ID subsequently failed once after a successful one-row insert; the requested and saved IDs differed. The saved-ID correction passed once. Full saved-log audits verified both outcomes on their exact patches. Earlier startup resource blocks are neither source failures nor passes.

## Verified source discrepancy

`model.EmailList.BeforeCreate` assigns a new UUID to `EmailList.ID` unconditionally. The deletion test assigns a caller UUID, ignores the create result, and queries that original UUID instead of the model's saved ID. The test can therefore skip while its fixture exists. The supplied subject, sender and recipient satisfy the declared required fields; the skip message does not establish a constraint error.

`EmailListService.DeleteEmailList` delegates to the repository. The repository uses native GORM soft deletion and returns `gorm.ErrRecordNotFound` when zero rows are affected. The fixture must exercise that contract using the ID returned on the saved model.

## Repair hypothesis and acceptance

The corrected test uses the saved ID and checks fixture insertion, a nonzero generated ID and one live row before deletion. It verifies absence from normal queries, preservation through an unscoped query with a deletion timestamp, and `gorm.ErrRecordNotFound` on repeated and missing-row deletion. The production UUID hook and repository behavior are unchanged. The reviewed source patch is `1a5cb25b83558a700dfd95c260a13ac5ff166a88363fe379d719eba696c510ef`.

The ordinary branch checks completed with 25 service, 22 repository and 18 controller test events passing, zero skips, and affected build/vet exit 0. Complete-log and exact-source test-set audits passed. Independent read-only review reported 0 Critical, 0 Important and 0 Minor findings. After earlier startup blocks, three-round race executed with 195 passing events and zero skips; complete-log and exact-source occurrence audits verified all 55 selected top-level tests and their subtests across three rounds. The source patch remained unchanged. Local commit, reviewed current-master combination, integration and actual-master regression remain required before module closure.

## Isolation

Use the existing Go resource gate, private cache, local toolchain, cleared inherited credentials/proxies, loopback sandbox and allowlisted dedicated test database. Do not run immediate-send email tests: they launch delivery goroutines and can reach the SMTP dialer. No push, deployment, external sending, production write, shared configuration or credential change is authorized. Closed cron and other completed modules are not rerun. T2 remains open and T3 has not started.

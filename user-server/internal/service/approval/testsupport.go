package approval

import (
	"time"

	"hivemtk-user/internal/repository"
)

func (s *ApprovalRequestService) RepoForTest() repository.ApprovalRequestRepository { return s.repo }

func LoadNowFnForTest() func() time.Time { return loadApprovalNowFn() }

func StoreNowFnForTest(fn func() time.Time) {
	approvalSeamMu.Lock()
	approvalNowFn = fn
	approvalSeamMu.Unlock()
}

func LoadResumeTokFnForTest() func() (string, error) { return loadApprovalResumeTokFn() }

func StoreResumeTokFnForTest(fn func() (string, error)) {
	approvalSeamMu.Lock()
	approvalResumeTokFn = fn
	approvalSeamMu.Unlock()
}

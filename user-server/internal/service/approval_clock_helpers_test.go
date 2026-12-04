package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service/approval"
)

type recordingPolicy struct {
	allow  bool
	reason string
	calls  int
	seen   []approval.ApprovalSubmitInput
}

func (p *recordingPolicy) AutoApproves(_ context.Context, in approval.ApprovalSubmitInput) (bool, string) {
	p.calls++
	p.seen = append(p.seen, in)
	return p.allow, p.reason
}

func seedOnModeTenantEnv(t *testing.T, ids []uint) {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	tenant.SetActiveTenantLoader(func(ctx context.Context) ([]uint, error) { return ids, nil })
	t.Cleanup(func() {
		tenant.SetActiveTenantLoader(nil)
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
}

func freezeApprovalClock(t *testing.T, at time.Time) func(time.Duration) {
	t.Helper()
	current := at
	previous := approval.LoadNowFnForTest()
	approval.StoreNowFnForTest(func() time.Time { return current })
	t.Cleanup(func() { approval.StoreNowFnForTest(previous) })
	return func(d time.Duration) { current = current.Add(d) }
}

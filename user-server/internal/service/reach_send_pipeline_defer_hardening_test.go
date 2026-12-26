package service

// reach_send_pipeline_defer_hardening_test.go S098 F-S098-01 / F-S098-07 回归：
//
//   - quiet hours 整条停用（reach.quiet_hours_disabled=true ⇒ cfg.QuietHoursEnabled=false）时，
//     合规判定的 Deferred 只能立即发送，不能塞进未启动的全局队列再回执 Deferred=true；
//   - 命中静默窗口却没有可用派发器时必须明确失败（fail-closed），既不能静默丢消息，
//     也不能绕过静默守卫直接发；
//   - D04 同意暂停复用同一套入队口径；
//   - 进程内延迟队列在多租户模式下必须拒绝无租户 ctx，并在重发时绑定入队时的租户。

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

type pausedConsentChecker struct {
	until time.Time
}

func (p pausedConsentChecker) CheckSendConsent(_ context.Context, _, _, _ string) ConsentDecision {
	until := p.until
	return ConsentDecision{Status: ConsentStatusPaused, PausedUntil: &until, Reason: ConsentReasonPaused}
}

// 未启动队列且没有配置 deferrer 时，记录型适配器必须收不到消息。
func TestSendPipeline_ComplianceDeferredWhenQuietHoursDisabledSendsImmediately(t *testing.T) {
	adapter := newSuccessAdapter("msg")
	ev := &recordingComplianceEvaluator{decision: ComplianceDecision{
		Allowed: true, Deferred: true, SendAt: time.Now().Add(4 * time.Hour), Reason: ComplianceReasonQuietHours, Region: "US",
	}}
	cfg := DefaultSendPipelineConfig(adapter)
	cfg.CompliancePolicy = ev
	// QuietHoursEnabled 保持默认 false：等价 reach.quiet_hours_disabled=true 的装配。
	cfg.QuietHoursDeferrer = nil // 旧实现在这个组合下回退到从未 Start 的全局队列

	resp := NewSendPipeline(cfg).Send(context.Background(), &ReachSendRequest{
		GroupCode: "email",
		Channel:   "email", RecipientID: "a@b.com", CustomerID: "c1", Content: "hello",
	})
	if !resp.Success {
		t.Fatalf("静默窗停用时合规延后应改为立即发送，实际失败: %s", resp.Error)
	}
	if resp.Deferred {
		t.Fatal("静默窗停用时不许回执 deferred（旧实现 ack 后消息永不派发）")
	}
	if got := adapter.Count(context.Background()); got != 1 {
		t.Fatalf("应真实调用一次渠道适配器，实际 %d 次", got)
	}
	step := findStepResult(resp, SendStepCompliancePolicy)
	if step == nil || !step.Success || !step.Skipped {
		t.Fatalf("合规步骤应记 skipped/success（放行），实际 %+v", step)
	}
}

// 命中静默窗口但队列不可用：必须失败，不许当没命中而直接发送。
func TestSendPipeline_QuietHoursWithoutDispatcherFailsClosed(t *testing.T) {
	adapter := newSuccessAdapter("msg")
	cfg := DefaultSendPipelineConfig(adapter)
	cfg.QuietHoursEnabled = true
	cfg.QuietHoursDeferrer = nil // 且全局队列未 Start
	cfg.QuietHoursClock = func() time.Time { return cstTime(23, 0) }

	resp := NewSendPipeline(cfg).Send(context.Background(), &ReachSendRequest{
		GroupCode: "email",
		Channel:   "email", RecipientID: "a@b.com", CustomerID: "c1", Content: "hello",
	})
	if resp.Success || resp.Deferred {
		t.Fatalf("无可用派发器时必须明确失败，实际 success=%v deferred=%v", resp.Success, resp.Deferred)
	}
	if !strings.Contains(resp.Error, ErrSendQuietHoursUnavailable.Error()) {
		t.Fatalf("错误应指明静默窗延迟不可用，实际 %q", resp.Error)
	}
	if got := adapter.Count(context.Background()); got != 0 {
		t.Fatalf("失败路径不得调用渠道适配器，实际 %d 次", got)
	}
}

// 合规延后 + 静默窗启用但无派发器：同样必须失败（原先回退到未启动队列 → 假成功）。
func TestSendPipeline_ComplianceDeferredWithoutDispatcherFailsClosed(t *testing.T) {
	adapter := newSuccessAdapter("msg")
	ev := &recordingComplianceEvaluator{decision: ComplianceDecision{
		Allowed: true, Deferred: true, SendAt: time.Now().Add(time.Hour), Reason: ComplianceReasonQuietHours,
	}}
	cfg := DefaultSendPipelineConfig(adapter)
	cfg.CompliancePolicy = ev
	cfg.QuietHoursEnabled = true
	cfg.QuietHoursDeferrer = nil
	cfg.QuietHoursClock = func() time.Time { return cstTime(12, 0) } // 避开 R-4，单测 E1

	resp := NewSendPipeline(cfg).Send(context.Background(), &ReachSendRequest{
		GroupCode: "email",
		Channel:   "email", RecipientID: "a@b.com", CustomerID: "c1", Content: "hello",
	})
	if resp.Success || resp.Deferred {
		t.Fatalf("合规延后无派发器时必须失败，实际 success=%v deferred=%v", resp.Success, resp.Deferred)
	}
	if !strings.Contains(resp.Error, ErrSendComplianceDenied.Error()) {
		t.Fatalf("错误串应指明合规步骤失败，实际 %q", resp.Error)
	}
	if got := adapter.Count(context.Background()); got != 0 {
		t.Fatalf("失败路径不得调用渠道适配器，实际 %d 次", got)
	}
}

// D04 同意暂停：有已启动的队列时正常延后（装配层在 quiet hours 停用时也必须装它）。
func TestSendPipeline_ConsentPausedDefersThroughStartedQueue(t *testing.T) {
	adapter := newSuccessAdapter("msg")
	q := NewMemoryQuietHoursQueue()
	startCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// 到期时间设在未来，派发协程不会在断言前消费掉这条。
	q.Start(startCtx, NewSendPipeline(DefaultSendPipelineConfig(newSuccessAdapter("drain"))))

	cfg := DefaultSendPipelineConfig(adapter)
	cfg.ConsentChecker = pausedConsentChecker{until: time.Now().Add(24 * time.Hour)}
	cfg.QuietHoursDeferrer = q // QuietHoursEnabled=false：只有同意暂停会用到队列

	resp := NewSendPipeline(cfg).Send(context.Background(), &ReachSendRequest{
		GroupCode: "email",
		Channel:   "email", RecipientID: "a@b.com", CustomerID: "c1", Content: "hello",
	})
	if !resp.Success || !resp.Deferred {
		t.Fatalf("同意暂停应延后成功，实际 success=%v deferred=%v err=%q", resp.Success, resp.Deferred, resp.Error)
	}
	if got := q.Len(); got != 1 {
		t.Fatalf("队列应有 1 条待发，实际 %d", got)
	}
	if got := adapter.Count(context.Background()); got != 0 {
		t.Fatalf("延后期间不得发送，实际 %d 次", got)
	}
}

// 多租户模式下 ctx 未绑定租户：进程内队列必须拒绝入队（否则重发丢审计归属）。
func TestMemoryQuietHoursQueue_DeferRequiresTenantInOnMode(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	q := NewMemoryQuietHoursQueue()
	err := q.Defer(context.Background(), &ReachSendRequest{GroupCode: "email", Channel: "email", RecipientID: "a@b.com"}, time.Now())
	if err == nil {
		t.Fatal("on 模式下无租户 ctx 必须拒绝入队")
	}
	if got := q.Len(); got != 0 {
		t.Fatalf("拒绝后队列应为空，实际 %d", got)
	}
}

type tenantCapturePipeline struct {
	got chan uint
}

func (p *tenantCapturePipeline) Send(ctx context.Context, _ *ReachSendRequest) *SendResponse {
	tid, _ := tenant.FromContext(ctx)
	select {
	case p.got <- tid:
	default:
	}
	return &SendResponse{Success: true}
}

// 重发 ctx 必须绑定入队时的租户，而不是启动协程的进程级 ctx。
func TestMemoryQuietHoursQueue_DispatchBindsOriginatingTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	q := NewMemoryQuietHoursQueue()
	p := &tenantCapturePipeline{got: make(chan uint, 1)}
	startCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	q.Start(startCtx, p)

	if err := q.Defer(tenant.WithTenantID(context.Background(), 2002),
		&ReachSendRequest{GroupCode: "email", Channel: "email", RecipientID: "a@b.com"}, time.Now()); err != nil {
		t.Fatalf("Defer: %v", err)
	}
	select {
	case tid := <-p.got:
		if tid != 2002 {
			t.Fatalf("重发 ctx 租户 = %d，want 2002", tid)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("到期项未被派发（队列可能没有消费协程）")
	}
}

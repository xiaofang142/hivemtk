package service

// session_chain_csat_tenant_test.go F-S100-02 回归：
// 关闭会话时异步下发的 CSAT 必须携带 session 行自身的租户绑定。
// 修复前 goroutine 用 context.WithTimeout(context.Background(), ...) 调 Trigger，
// on 模式下隔离 callback fail-closed，自动 CSAT 从不落库。
// 动态用例用纯内存替身捕获 Trigger 收到的 ctx，全程不连库。

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
)

type csatCall struct {
	ctx         context.Context
	sessionID   string
	triggeredBy string
}

// csatCtxRecorder 是 sessionCSATTrigger 的纯内存替身：只记下 Trigger 收到的实参。
type csatCtxRecorder struct {
	mu    sync.Mutex
	calls []csatCall
	seen  chan struct{}
}

func newCSATCtxRecorder() *csatCtxRecorder {
	return &csatCtxRecorder{seen: make(chan struct{}, 16)}
}

func (r *csatCtxRecorder) Trigger(ctx context.Context, sessionID, triggeredBy string) (*model.CSATSurvey, error) {
	r.mu.Lock()
	r.calls = append(r.calls, csatCall{ctx: ctx, sessionID: sessionID, triggeredBy: triggeredBy})
	r.mu.Unlock()
	select {
	case r.seen <- struct{}{}:
	default:
	}
	return nil, nil
}

func (r *csatCtxRecorder) snapshot() []csatCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]csatCall(nil), r.calls...)
}

func (r *csatCtxRecorder) waitCall(t *testing.T) {
	t.Helper()
	select {
	case <-r.seen:
	case <-time.After(2 * time.Second):
		t.Fatal("等待 TriggerCSATOnClose 的异步 Trigger 超时")
	}
}

func setCSATTenantModeForTest(t *testing.T, mode tenant.Mode) {
	t.Helper()
	prev := tenant.CurrentMode()
	tenant.SetMode(mode)
	t.Cleanup(func() { tenant.SetMode(prev) })
}

// on 模式：session.TenantID=7 ⇒ 异步 Trigger 的 ctx 必须绑到 7，且不继承 SystemScope。
func TestTriggerCSATOnClose_BindsSessionTenant(t *testing.T) {
	setCSATTenantModeForTest(t, tenant.ModeOn)
	rec := newCSATCtxRecorder()
	svc := &SessionChainService{csat: rec}

	svc.TriggerCSATOnClose(&model.CustomerSession{TenantID: 7, SessionID: "sess-csat-tenant-7"})
	rec.waitCall(t)

	calls := rec.snapshot()
	if len(calls) != 1 {
		t.Fatalf("Trigger 调用次数 = %d, want 1", len(calls))
	}
	got := calls[0]
	tid, ok := tenant.FromContext(got.ctx)
	if !ok || tid != 7 {
		t.Fatalf("异步 ctx 租户 = (%d,%v), want (7,true)", tid, ok)
	}
	if tenant.IsSystemScope(got.ctx) {
		t.Error("OnlyTenant 必须剥掉 SystemScope，否则隔离 callback 会放行跨租户查询并跳过 tenant_id 填充")
	}
	if got.sessionID != "sess-csat-tenant-7" || got.triggeredBy != "auto" {
		t.Errorf("Trigger(sessionID=%q, by=%q), want (sess-csat-tenant-7, auto)", got.sessionID, got.triggeredBy)
	}
	deadline, has := got.ctx.Deadline()
	if !has {
		t.Error("异步 ctx 必须带超时（防止 fire-and-forget 永久占用连接）")
	} else if remain := time.Until(deadline); remain <= 0 || remain > utils.RagMetricsTimeout {
		t.Errorf("ctx 剩余超时 = %v，超出 [0,%v]", remain, utils.RagMetricsTimeout)
	}
}

// on 模式：TenantID 缺失必须 fail-closed —— 连 goroutine 都不该派发。
func TestTriggerCSATOnClose_ZeroTenantOnModeSkips(t *testing.T) {
	setCSATTenantModeForTest(t, tenant.ModeOn)
	rec := newCSATCtxRecorder()
	svc := &SessionChainService{csat: rec}

	svc.TriggerCSATOnClose(&model.CustomerSession{SessionID: "sess-csat-no-tenant"})

	// 修复后守卫是同步的，根本不会派发；若有回归，替身会在 goroutine 里立刻被调用。
	select {
	case <-rec.seen:
		t.Fatal("on 模式下 TenantID=0 的会话不得派发异步 CSAT（ctx 无租户会被隔离 callback fail-closed）")
	case <-time.After(250 * time.Millisecond):
	}
	if got := len(rec.snapshot()); got != 0 {
		t.Fatalf("Trigger 调用次数 = %d, want 0", got)
	}
}

// off 模式：TenantID=0 时显式绑定默认租户，保持单机行为不变。
func TestTriggerCSATOnClose_ZeroTenantOffModeUsesDefaultTenant(t *testing.T) {
	setCSATTenantModeForTest(t, tenant.ModeOff)
	rec := newCSATCtxRecorder()
	svc := &SessionChainService{csat: rec}

	svc.TriggerCSATOnClose(&model.CustomerSession{SessionID: "sess-csat-off-mode"})
	rec.waitCall(t)

	calls := rec.snapshot()
	if len(calls) != 1 {
		t.Fatalf("Trigger 调用次数 = %d, want 1", len(calls))
	}
	tid, ok := tenant.FromContext(calls[0].ctx)
	if !ok || tid != tenant.DefaultTenantID {
		t.Fatalf("off 模式异步 ctx 租户 = (%d,%v), want (%d,true)", tid, ok, tenant.DefaultTenantID)
	}
}

// 静态判据：动态用例证明"当前能跑通"，这一条钉住形状本身——有人把绑定改回
// 裸 Background 或把构造挪进 goroutine 时，即使替身没覆盖到也会红。
func TestSessionChainCSAT_TenantBindingStatic(t *testing.T) {
	const path = "session_chain.go"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	code := goCodeOnly(t, path, raw) // 注释里允许解释"为什么不能用裸 Background"
	const signature = "func (s *SessionChainService) TriggerCSATOnClose("
	start := strings.Index(code, signature)
	if start < 0 {
		t.Fatalf("%s 中找不到 TriggerCSATOnClose（签名变更需同步本判据）", path)
	}
	rest := code[start:]
	end := strings.Index(rest, "\n}")
	if end < 0 {
		t.Fatal("找不到 TriggerCSATOnClose 函数结尾")
	}
	body := rest[:end]

	if !strings.Contains(body, "tenantID := session.TenantID") {
		t.Error("租户必须取自 session 行本身（回调点已无请求 ctx 可用）")
	}
	if !strings.Contains(body, "tenant.IsMultiTenant()") {
		t.Error("on 模式下 TenantID=0 必须 fail-closed（不派发 goroutine）")
	}
	if !strings.Contains(body, "tenant.OnlyTenant(") {
		t.Error("异步 ctx 必须经 tenant.OnlyTenant 绑定 session 租户")
	}
	if strings.Contains(body, "context.WithTimeout(context.Background()") {
		t.Error("禁止裸 context.WithTimeout(context.Background(), ...)：on 模式隔离 callback 会 fail-closed")
	}
	if !strings.Contains(body, "tenant.OnlyTenant(context.Background(), tenantID)") {
		t.Error("OnlyTenant 必须以 session 的 tenantID 绑定")
	}
	if !strings.Contains(body, "context.WithTimeout(baseCtx, utils.RagMetricsTimeout)") {
		t.Error("超时必须派生自已绑定租户的 baseCtx")
	}
	// 保持既有 db 全局句柄竞态探针（TestSessionChainCSATResolvesDBHandleSynchronously）成立。
	csatPos := strings.Index(body, "NewCSATService()")
	goPos := strings.Index(body, "go func()")
	if csatPos < 0 || goPos < 0 || csatPos > goPos {
		t.Error("CSATService 构造必须留在 goroutine 之外（db 全局句柄竞态）")
	}
}

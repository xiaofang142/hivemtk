package service

// recovery_queue_worker_tenant_test.go S098 F-S098-02 回归：
//
// worker 由装配层用 context.Background() 启动，没有任何租户绑定。修复前 RunOnce 直接
// 用这个 ctx 调 ListReadyForAttempt；TENANT_MODE=on 时隔离 callback 对未绑定 ctx
// fail-closed，每轮都是 ListError、一条也领不到——消费者在租户模式下恒零发送。
// 本文件用「模拟隔离 callback」的仓库替身钉住：取数与逐条处理都必须带租户 ctx，
// 且只处理活跃租户的行（另一租户的行不得被碰到）。

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// tenantAwareRecoveryRepo 模拟 GORM 租户隔离 callback 的 fail-closed 语义：
// 未绑定租户的查询直接报错；已绑定时只返回该租户的行。
type tenantAwareRecoveryRepo struct {
	*mockRecoveryRepo
}

func (m *tenantAwareRecoveryRepo) tenantOf(ctx context.Context) (uint, error) {
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID, nil
	}
	if tid, ok := tenant.FromContext(ctx); ok {
		return tid, nil
	}
	if tenant.IsSystemScope(ctx) {
		return 0, nil // 豁免：跨租户可见（本测试不用，写明语义）
	}
	return 0, errors.New("[tenant] 表 recovery_queue 需要租户上下文但 ctx 未绑定")
}

func (m *tenantAwareRecoveryRepo) ListReadyForAttempt(ctx context.Context, now time.Time, limit int) ([]*model.RecoveryQueue, error) {
	tid, err := m.tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	all, err := m.mockRecoveryRepo.ListReadyForAttempt(ctx, now, limit)
	if err != nil {
		return nil, err
	}
	if tid == 0 {
		return all, nil
	}
	out := make([]*model.RecoveryQueue, 0, len(all))
	for _, item := range all {
		if item.TenantID == tid {
			out = append(out, item)
		}
	}
	return out, nil
}

func (m *tenantAwareRecoveryRepo) MarkAttemptAndStage(ctx context.Context, id uint64, channel, result string, nextAt *time.Time, stage string) error {
	if _, err := m.tenantOf(ctx); err != nil {
		return err
	}
	return m.mockRecoveryRepo.MarkAttemptAndStage(ctx, id, channel, result, nextAt, stage)
}

func (m *tenantAwareRecoveryRepo) DeferAttempt(ctx context.Context, id uint64, next time.Time) error {
	if _, err := m.tenantOf(ctx); err != nil {
		return err
	}
	return m.mockRecoveryRepo.DeferAttempt(ctx, id, next)
}

type tenantRecordingReach struct {
	tenants []uint
}

func (f *tenantRecordingReach) ReachByCustomer(ctx context.Context, _ *ProactiveReachRequest) (*ProactiveReachResponse, error) {
	tid, _ := tenant.FromContext(ctx)
	f.tenants = append(f.tenants, tid)
	return &ProactiveReachResponse{MessageID: "msg-tenant", Channel: "sms", Status: "sent"}, nil
}

func TestRecoveryQueueWorker_RunOnceFansOutByTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	tenant.SetActiveTenantLoader(func(context.Context) ([]uint, error) { return []uint{2002}, nil })
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(prev)
	})

	base := newMockRecoveryRepo()
	repo := &tenantAwareRecoveryRepo{mockRecoveryRepo: base}
	queue := NewRecoveryQueueServiceWithRepo(repo)
	ctx := context.Background()

	mine, err := queue.Enqueue(tenant.WithTenantID(ctx, 2002), &RecoveryEnqueueInput{CustomerID: "cust-tenant-2002", Content: "文案"})
	if err != nil {
		t.Fatalf("入队: %v", err)
	}
	mine.TenantID = 2002
	other, err := queue.Enqueue(tenant.WithTenantID(ctx, 2001), &RecoveryEnqueueInput{CustomerID: "cust-tenant-2001", Content: "文案"})
	if err != nil {
		t.Fatalf("入队: %v", err)
	}
	other.TenantID = 2001

	reach := &tenantRecordingReach{}
	w, _ := newTestRecoveryWorker(RecoveryWorkerModeEnforce, queue, reach)

	report, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatalf("租户扇出后不应整轮失败: %v（ListError=%s）", err, report.ListError)
	}
	if report.ListError != "" {
		t.Fatalf("租户模式下列表不应报错: %s", report.ListError)
	}
	if report.Sent != 1 {
		t.Fatalf("应只发送活跃租户(2002)的 1 条，实际 %+v", report)
	}
	if len(reach.tenants) != 1 || reach.tenants[0] != 2002 {
		t.Fatalf("外发 ctx 租户 = %v，want [2002]", reach.tenants)
	}
	if mine.Attempts != 1 {
		t.Errorf("本租户行应记一次尝试，实际 %d", mine.Attempts)
	}
	if other.Attempts != 0 || other.Stage != model.RecoveryStageQueued {
		t.Errorf("非活跃租户的行不得被碰: attempts=%d stage=%s", other.Attempts, other.Stage)
	}
}

// TestRecoveryQueueWorkerRunOnceUsesFanout 是 F-S098-02 的可回滚静态判据：
// 动态用例证明"当前能跑通"，这一条钉住"取数路径仍是按租户扇出"——有人把
// tenant.Fanout 改回拿外层 ctx 直查时，即使本地内存底座的动态用例没覆盖到，
// 这一条也会红。
func TestRecoveryQueueWorkerRunOnceUsesFanout(t *testing.T) {
	const path = "recovery_queue_worker.go"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	// 文件头的说明段就写着 tenant.Fanout / ListReadyForAttempt，必须用剥掉注释
	// 的代码文本判定，否则"解释了为什么修"反而会误通过。
	code := goCodeOnly(t, path, raw)
	const signature = "func (w *RecoveryQueueWorker) RunOnce("
	start := strings.Index(code, signature)
	if start < 0 {
		t.Fatalf("%s 中找不到 RunOnce（签名变更时需同步本判据）", path)
	}
	body := code[start:]
	end := strings.Index(body, "\n}")
	if end < 0 {
		t.Fatal("找不到 RunOnce 函数结尾")
	}
	body = body[:end]

	if !strings.Contains(body, "tenant.Fanout(") {
		t.Error("RunOnce 必须经 tenant.Fanout 逐租户取数（on 模式外层 ctx 无租户绑定会 fail-closed）")
	}
	if strings.Contains(body, "w.queue.ListReadyForAttempt(ctx") {
		t.Error("RunOnce 不得直接用外层 ctx 调用 ListReadyForAttempt；应经 fanout 回调的 tctx")
	}
}

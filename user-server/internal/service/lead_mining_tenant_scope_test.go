package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
)

type tenantScopeCfgRepo struct {
	seenTenant uint
	seenBound  bool
	calls      int
}

func (f *tenantScopeCfgRepo) GetSingleton(ctx context.Context) (*model.LeadMiningConfig, error) {
	f.calls++
	f.seenTenant, f.seenBound = tenant.FromContext(ctx)
	return &model.LeadMiningConfig{ID: 1, MinIntentScore: 50, Enabled: true}, nil
}

func (f *tenantScopeCfgRepo) GetByScope(ctx context.Context, scope string, scopeID uint) (*model.LeadMiningRule, error) {
	f.calls++
	f.seenTenant, f.seenBound = tenant.FromContext(ctx)
	return &model.LeadMiningRule{Scope: scope, ScopeID: scopeID, Enabled: true}, nil
}

func (f *tenantScopeCfgRepo) Save(context.Context, *model.LeadMiningConfig) error { return nil }

func TestLeadMiningWorker_BindsTenantFromPersistedMessage(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	cfgRepo := &tenantScopeCfgRepo{}
	judge := &fakeJudge{resp: &LeadJudgement{IsLead: false, IntentScore: 10, Reason: "no demand"}}
	svc, database, ctx := newLeadProcessFixture(t, nil, judge)
	svc.cfgRepo = cfgRepo
	svc.configResolver = NewLeadMiningConfigResolverWithDeps(cfgRepo, svc.configResolver.agent)
	first := persistLeadProcessMessage(t, svc, ctx, "sender-scope-1", "我想了解一下报价", 1)
	second := persistLeadProcessMessage(t, svc, ctx, "sender-scope-1", "请提供资料", 2)
	workerCtx, cancel := context.WithCancel(context.Background())
	svc.cancel = cancel
	svc.queue = make(chan *model.MessageHub, 2)
	svc.wg.Add(1)
	utils.SafeGo(workerCtx, "lead-tenant-scope-worker", svc.worker)
	defer svc.Stop()
	forged := *first
	forged.TenantID, forged.AccountID, forged.Content = 42, "forged-account", "伪造队列内容"
	svc.queue <- &forged
	svc.queue <- second
	deadline := time.Now().Add(3 * time.Second)
	for {
		var completed int64
		if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&completed).Error; err != nil {
			t.Fatal(err)
		}
		if completed == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker 未根据持久化消息建立租户并完成周期")
		}
		time.Sleep(10 * time.Millisecond)
	}
	svc.Stop()

	if cfgRepo.calls == 0 {
		t.Fatal("配置仓储未被调用：线索发掘在读配置前就返回了")
	}
	if !cfgRepo.seenBound {
		t.Fatalf("读配置时 ctx 未绑定租户（隔离守卫会 fail-closed 拒绝，线索发掘整条链路静默不跑）")
	}
	if cfgRepo.seenTenant != 7 || judge.calls != 1 {
		t.Fatalf("worker 必须按数据库归属建立租户并执行一次判定：tenant=%d judge=%d", cfgRepo.seenTenant, judge.calls)
	}
}

func TestLeadMiningProcess_NoTenantKeepsFailClosed(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	cfgRepo := &tenantScopeCfgRepo{}
	svc, database, ctx := newLeadProcessFixture(t, nil, &fakeJudge{resp: &LeadJudgement{IntentScore: 10}})
	svc.cfgRepo = cfgRepo
	hub := persistLeadProcessMessage(t, svc, ctx, "sender-scope-2", "我想了解一下报价", 1)
	svc.process(context.Background(), hub, true)
	missingTenant := *hub
	missingTenant.TenantID = 0
	svc.process(ctx, &missingTenant, true)
	svc.process(tenant.OnlyTenant(context.Background(), 42), hub, true)

	if cfgRepo.calls != 0 {
		t.Fatalf("缺少 tenant_id 的消息必须在配置读取前拒绝，实际调用 %d 次", cfgRepo.calls)
	}
	if cfgRepo.seenBound {
		t.Fatalf("无 tenant_id 的消息不得被绑到任何租户，实际绑到 %d", cfgRepo.seenTenant)
	}
	var receipts int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("无租户或跨租户消息不得建立持久化回执：count=%d err=%v", receipts, err)
	}
}

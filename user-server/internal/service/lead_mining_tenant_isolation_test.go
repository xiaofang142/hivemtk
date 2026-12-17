package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func cloneLeadMiningConfig(cfg *model.LeadMiningConfig) *model.LeadMiningConfig {
	if cfg == nil {
		return nil
	}
	cloned := *cfg
	cloned.Keywords = append(model.JSONStrings(nil), cfg.Keywords...)
	cloned.Tags = append(model.JSONStrings(nil), cfg.Tags...)
	cloned.Channels = append(model.JSONStrings(nil), cfg.Channels...)
	return &cloned
}

type leadMiningTenantConfigRepo struct {
	configs map[uint]*model.LeadMiningConfig
	calls   map[uint]int
}

func (r *leadMiningTenantConfigRepo) GetSingleton(ctx context.Context) (*model.LeadMiningConfig, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok {
		return nil, lmErrNotFound
	}
	r.calls[tenantID]++
	return cloneLeadMiningConfig(r.configs[tenantID]), nil
}

func (r *leadMiningTenantConfigRepo) Save(context.Context, *model.LeadMiningConfig) error { return nil }

type leadMiningTenantCustomerRepo struct {
	repository.CustomerRepository
	byTenant map[uint]*fakeCustRepo
	seen     []uint
}

func (r *leadMiningTenantCustomerRepo) scoped(ctx context.Context) (uint, *fakeCustRepo) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok {
		r.seen = append(r.seen, 0)
		return 0, nil
	}
	r.seen = append(r.seen, tenantID)
	if r.byTenant[tenantID] == nil {
		r.byTenant[tenantID] = newFakeCustRepo()
	}
	return tenantID, r.byTenant[tenantID]
}

func (r *leadMiningTenantCustomerRepo) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (r *leadMiningTenantCustomerRepo) GetByUnifiedID(ctx context.Context, id string) (*model.Customer, error) {
	_, repo := r.scoped(ctx)
	if repo == nil {
		return nil, lmErrNotFound
	}
	return repo.GetByUnifiedID(ctx, id)
}

func (r *leadMiningTenantCustomerRepo) Create(ctx context.Context, customer *model.Customer) error {
	tenantID, repo := r.scoped(ctx)
	if repo == nil {
		return lmErrNotFound
	}
	customer.TenantID = tenantID
	return repo.Create(ctx, customer)
}

type leadMiningTenantClueRepo struct {
	repository.ClueRepository
	byTenant map[uint]*fakeClueRepo
	seen     []uint
}

func (r *leadMiningTenantClueRepo) scoped(ctx context.Context) (uint, *fakeClueRepo) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok {
		r.seen = append(r.seen, 0)
		return 0, nil
	}
	r.seen = append(r.seen, tenantID)
	if r.byTenant[tenantID] == nil {
		r.byTenant[tenantID] = newFakeClueRepo()
	}
	return tenantID, r.byTenant[tenantID]
}

func (r *leadMiningTenantClueRepo) FindByTypeAndAccount(ctx context.Context, clueType int64, account string) (*model.Clue, error) {
	_, repo := r.scoped(ctx)
	if repo == nil {
		return nil, lmErrNotFound
	}
	return repo.FindByTypeAndAccount(ctx, clueType, account)
}

func (r *leadMiningTenantClueRepo) Create(ctx context.Context, clue *model.Clue) error {
	tenantID, repo := r.scoped(ctx)
	if repo == nil {
		return lmErrNotFound
	}
	clue.TenantID = tenantID
	return repo.Create(ctx, clue)
}

type leadMiningTenantJudge struct {
	calls   int
	isLead  bool
	configs []*model.LeadMiningConfig
}

func (j *leadMiningTenantJudge) Judge(_ context.Context, cfg *model.LeadMiningConfig, _ []llm.ChatMessage) (*LeadJudgement, error) {
	j.calls++
	j.configs = append(j.configs, cloneLeadMiningConfig(cfg))
	return &LeadJudgement{IsLead: j.isLead, IntentScore: cfg.MinIntentScore, Summary: "tenant scoped", Confidence: 0.9, Reason: "按当前租户配置评估客户的报价采购需求"}, nil
}

func newTenantScopedLeadMiningService(repo *leadMiningTenantConfigRepo, judge LLMJudge) *Service {
	return newTenantScopedLeadMiningServiceWithRepos(
		repo,
		judge,
		&leadMiningTenantCustomerRepo{byTenant: make(map[uint]*fakeCustRepo)},
		&leadMiningTenantClueRepo{byTenant: make(map[uint]*fakeClueRepo)},
	)
}

func newTenantScopedLeadMiningServiceWithRepos(repo *leadMiningTenantConfigRepo, judge LLMJudge, customerRepo repository.CustomerRepository, clueRepo repository.ClueRepository) *Service {
	return &Service{
		judge:    judge,
		custRepo: customerRepo,
		clueRepo: clueRepo,
		cfgRepo:  repo,
		ruleTargetFor: func(context.Context, *model.MessageHub) LeadRuleTarget {
			return LeadRuleTarget{ChannelAccountID: 1, ChannelID: 1}
		},
		ruleService: NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
			"account": {Scope: "account", Enabled: true, Keywords: model.JSONStrings{"A", "B"}},
		}}),
		hitsProvider: func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
			return []model.LeadMiningHit{{Type: "keyword", Complete: true}}, nil
		},
	}
}

func TestLeadMiningTenant_DurableCyclesIgnoreLegacyConfigAndRemainIsolated(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	repo := &leadMiningTenantConfigRepo{
		configs: map[uint]*model.LeadMiningConfig{
			41: {TenantID: 41, Enabled: true, MinIntentScore: 31},
			42: {TenantID: 42, Enabled: true, MinIntentScore: 82},
		},
		calls: make(map[uint]int),
	}
	judge := &leadMiningTenantJudge{isLead: true}
	customerRepo := &leadMiningTenantCustomerRepo{byTenant: make(map[uint]*fakeCustRepo)}
	clueRepo := &leadMiningTenantClueRepo{byTenant: make(map[uint]*fakeClueRepo)}
	svc := newTenantScopedLeadMiningServiceWithRepos(repo, judge, customerRepo, clueRepo)
	fixture, database, _ := newLeadProcessFixture(t, nil, judge)
	svc.cycleRepo, svc.hubRepo, svc.notifier = fixture.cycleRepo, fixture.hubRepo, fixture.notifier
	svc.configResolver = NewLeadMiningConfigResolverWithDeps(svc.ruleService.repo,
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}})
	svc.messageGate = &AccountMessageGate{resolve: func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		tenantID, _ := tenant.FromContext(ctx)
		if (tenantID != 41 && tenantID != 42) || scope.AccountID != "41" || scope.Namespace != AccountNamespacePlatform {
			return nil, ErrChannelIdentityInvalid
		}
		return &model.ChannelAccount{ID: 91, TenantID: tenantID, ChannelID: 3, Status: 1,
			PrivateLeadEnabled: true, PrivateLeadMessageThreshold: 2, GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}, nil
	}}
	for _, tenantID := range []uint{41, 42} {
		ctx := tenant.OnlyTenant(context.Background(), tenantID)
		first := persistLeadProcessMessage(t, svc, ctx, "shared-sender", "咨询报价", 1)
		second := persistLeadProcessMessage(t, svc, ctx, "shared-sender", "确认购买", 2)
		svc.process(ctx, first)
		svc.process(ctx, second)
		svc.process(ctx, first, true)
		svc.process(ctx, second, true)
		var receipts []model.LeadAnalysisReceipt
		if err := database.WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&receipts).Error; err != nil || len(receipts) != 2 {
			t.Fatalf("每个租户应独立接收两条回执：tenant=%d receipts=%+v err=%v", tenantID, receipts, err)
		}
		for _, receipt := range receipts {
			if receipt.TenantID != tenantID || receipt.State != "consumed" {
				t.Fatalf("回执必须仅由所属租户消费：%+v", receipt)
			}
		}
	}

	if len(repo.calls) != 0 {
		t.Fatalf("新周期不得读取旧单例，实际 %v", repo.calls)
	}
	if judge.calls != 2 {
		t.Fatalf("相同外部身份的不同租户应各完成一个周期且重复回执不得重判，实际 %d 次", judge.calls)
	}
	if len(judge.configs) != 2 || judge.configs[0].MinIntentScore != 0 || judge.configs[1].MinIntentScore != 0 {
		t.Fatalf("两个租户均应执行不含阈值的配置，实际 %+v", judge.configs)
	}
	if len(customerRepo.seen) < 4 || len(clueRepo.seen) < 4 {
		t.Fatalf("A/B 周期都应触达客户/线索仓储，客户=%v 线索=%v", customerRepo.seen, clueRepo.seen)
	}
	for _, scopedReads := range [][]uint{customerRepo.seen, clueRepo.seen} {
		counts := make(map[uint]int)
		for _, tenantID := range scopedReads {
			counts[tenantID]++
		}
		if counts[41] == 0 || counts[42] == 0 || counts[41] != counts[42] || len(counts) != 2 {
			t.Fatalf("客户与线索读写必须始终带所属租户且两租户均衡，作用域记录=%v", scopedReads)
		}
	}
	for tenantID, repo := range customerRepo.byTenant {
		for _, customer := range repo.byID {
			if customer.TenantID != tenantID {
				t.Fatalf("客户归属错误: map tenant=%d row tenant=%d", tenantID, customer.TenantID)
			}
		}
	}
	for tenantID, repo := range clueRepo.byTenant {
		for _, clue := range repo.byID {
			if clue.TenantID != tenantID {
				t.Fatalf("线索归属错误: map tenant=%d row tenant=%d", tenantID, clue.TenantID)
			}
		}
	}
}

func TestLeadMiningTenant_StatusKeepsLegacyConfigUnloaded(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	repo := &leadMiningTenantConfigRepo{
		configs: map[uint]*model.LeadMiningConfig{
			51: {TenantID: 51, Enabled: true, MinIntentScore: 30},
			52: {TenantID: 52, Enabled: true, MinIntentScore: 80},
		},
		calls: make(map[uint]int),
	}
	judge := &leadMiningTenantJudge{}
	svc := newTenantScopedLeadMiningService(repo, judge)
	previousSingleton := singleton
	singleton = svc
	t.Cleanup(func() { singleton = previousSingleton })
	status := GetStatus()
	want := map[string]any{
		"running":          true,
		"workers":          svc.workers,
		"queue_depth":      0,
		"recent_processed": 0,
		"cfg_loaded":       false,
	}
	if len(status) != len(want) {
		t.Fatalf("运行状态必须保留既有响应字段：%+v", status)
	}
	for key, value := range want {
		if got, ok := status[key]; !ok || got != value {
			t.Fatalf("运行状态字段 %s：期望=%v，实际=%v", key, value, got)
		}
	}
	if len(repo.calls) != 0 || judge.calls != 0 {
		t.Fatalf("读取状态不得加载旧租户配置或触发判定：配置读取=%v，判定=%d", repo.calls, judge.calls)
	}
}

func TestLeadMiningTenant_MissingTenantRejectedBeforeConfigRead(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	repo := &leadMiningTenantConfigRepo{
		configs: make(map[uint]*model.LeadMiningConfig),
		calls:   make(map[uint]int),
	}
	judge := &leadMiningTenantJudge{}
	svc := newTenantScopedLeadMiningService(repo, judge)

	svc.process(context.Background(), sampleHub("douyin", "unknown-sender", "无租户消息"))

	if len(repo.calls) != 0 || judge.calls != 0 {
		t.Fatalf("缺少租户归属必须在读取配置和调用 Judge 前拒绝，配置读取=%v Judge=%d", repo.calls, judge.calls)
	}
}

func TestLeadMiningTenant_CrossTenantContextCannotRegisterReceipts(t *testing.T) {
	judge := &fakeJudge{resp: &LeadJudgement{IsLead: false, IntentScore: 10, Confidence: 0.9, Reason: "本次咨询尚未达到有效线索标准"}}
	svc, database, ctx := newLeadProcessFixture(t, &model.LeadMiningConfig{MinIntentScore: 50}, judge)
	first := persistLeadProcessMessage(t, svc, ctx, "same-sender", "咨询报价", 1)
	second := persistLeadProcessMessage(t, svc, ctx, "same-sender", "确认采购", 2)
	wrongContext := tenant.OnlyTenant(context.Background(), 8)
	for _, hub := range []*model.MessageHub{first, second} {
		svc.process(wrongContext, hub, true)
		svc.process(context.Background(), hub, true)
	}
	var receipts int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Count(&receipts).Error; err != nil || receipts != 0 || judge.calls != 0 {
		t.Fatalf("缺失或跨租户上下文不得登记回执或判定：receipts=%d judge=%d err=%v", receipts, judge.calls, err)
	}
	svc.process(ctx, first)
	svc.process(ctx, second)
	if judge.calls != 1 {
		t.Fatalf("同一持久化消息在正确租户下应正常完成周期，实际 %d", judge.calls)
	}
	var completed int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&completed).Error; err != nil || completed != 1 {
		t.Fatalf("正确租户的有效判定必须完成持久化周期：completed=%d err=%v", completed, err)
	}
}

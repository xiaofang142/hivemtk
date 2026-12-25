package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type fakeCustRepo struct {
	mu    sync.Mutex
	byID  map[string]*model.Customer
	byUID map[string]*model.Customer
	seq   int
}

func newFakeCustRepo() *fakeCustRepo {
	return &fakeCustRepo{byID: map[string]*model.Customer{}, byUID: map[string]*model.Customer{}}
}

func (f *fakeCustRepo) Create(_ context.Context, c *model.Customer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	c.ID = "cust-" + lmItoa(f.seq)
	f.byID[c.ID] = c
	if c.UnifiedID != "" {
		f.byUID[c.UnifiedID] = c
	}
	return nil
}
func (f *fakeCustRepo) GetByID(_ context.Context, id string) (*model.Customer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID[id], nil
}
func (f *fakeCustRepo) GetByUnifiedID(_ context.Context, uid string) (*model.Customer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byUID[uid], nil
}
func (f *fakeCustRepo) Update(_ context.Context, c *model.Customer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID[c.ID] = c
	if c.UnifiedID != "" {
		f.byUID[c.UnifiedID] = c
	}
	return nil
}
func (f *fakeCustRepo) GetByPhone(context.Context, string) (*model.Customer, error) { return nil, nil }
func (f *fakeCustRepo) GetByEmail(context.Context, string) (*model.Customer, error) { return nil, nil }
func (f *fakeCustRepo) GetByWechatOpenID(context.Context, string) (*model.Customer, error) {
	return nil, nil
}
func (f *fakeCustRepo) GetByDouyinOpenID(context.Context, string) (*model.Customer, error) {
	return nil, nil
}
func (f *fakeCustRepo) GetByXiaohongshuID(context.Context, string) (*model.Customer, error) {
	return nil, nil
}
func (f *fakeCustRepo) Delete(context.Context, string) error { return nil }
func (f *fakeCustRepo) List(context.Context, int, int, string) ([]*model.Customer, int64, error) {
	return nil, 0, nil
}
func (f *fakeCustRepo) ListKeyset(context.Context, string, int, string) ([]*model.Customer, int64, string, error) {
	return nil, 0, "", nil
}
func (f *fakeCustRepo) FindByIdentity(context.Context, string, string, string, string, string) (*model.Customer, error) {
	return nil, nil
}
func (f *fakeCustRepo) FindByIdentityAll(context.Context, string, string, string, string, string) ([]*model.Customer, error) {
	return nil, nil
}
func (f *fakeCustRepo) ReassignSessionOneID(context.Context, string, string) error {
	return nil
}
func (f *fakeCustRepo) ReassignOneID(context.Context, string, string, string) error { return nil }
func (f *fakeCustRepo) ReassignDNCOneID(context.Context, string, string) error      { return nil }
func (f *fakeCustRepo) CountNotEmpty(context.Context, string) (int64, error)        { return 0, nil }
func (f *fakeCustRepo) CountMultiIdentity(context.Context) (int64, error)           { return 0, nil }
func (f *fakeCustRepo) ListByIDs(context.Context, []string) (map[string]*model.Customer, error) {
	return nil, nil
}
func (f *fakeCustRepo) SearchByFilter(context.Context, repository.CustomerSearchFilter) ([]*model.Customer, int64, error) {
	return nil, 0, nil
}
func (f *fakeCustRepo) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (f *fakeCustRepo) LockMergeCustomers(context.Context, string, string) (*model.Customer, *model.Customer, error) {
	return nil, nil, lmErrNotFound
}
func (f *fakeCustRepo) LinkConsentIdentities(context.Context, string, string) error {
	return lmErrNotFound
}

type fakeClueRepo struct {
	mu         sync.Mutex
	byID       map[string]*model.Clue
	byTypeAcct map[string]*model.Clue
	seq        int
	createCnt  int
	updateCnt  int
}

func newFakeClueRepo() *fakeClueRepo {
	return &fakeClueRepo{byID: map[string]*model.Clue{}, byTypeAcct: map[string]*model.Clue{}}
}

func (f *fakeClueRepo) Create(_ context.Context, c *model.Clue) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := lmItoa(int(c.Type)) + ":" + c.Account
	if _, ok := f.byTypeAcct[key]; ok {
		return lmErrDuplicate
	}
	f.seq++
	c.ID = "clue-" + lmItoa(f.seq)
	f.byID[c.ID] = c
	f.byTypeAcct[key] = c
	f.createCnt++
	return nil
}

func (f *fakeClueRepo) GetByIDs(_ context.Context, ids []string) ([]*model.Clue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*model.Clue, 0, len(ids))
	for _, id := range ids {
		if c, ok := f.byID[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeClueRepo) GetByID(_ context.Context, id string) (*model.Clue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID[id], nil
}
func (f *fakeClueRepo) FindByTypeAndAccount(_ context.Context, t int64, acct string) (*model.Clue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byTypeAcct[lmItoa(int(t))+":"+acct], nil
}
func (f *fakeClueRepo) UpdateByID(_ context.Context, id string, _ map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.byID[id]; !ok {
		return lmErrNotFound
	}
	f.updateCnt++
	return nil
}
func (f *fakeClueRepo) ExistsByTypeAndAccount(_ context.Context, t int64, acct string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.byTypeAcct[lmItoa(int(t))+":"+acct]
	return ok, nil
}
func (f *fakeClueRepo) GetClueList(context.Context, int, int) ([]*model.Clue, int64, error) {
	return nil, 0, nil
}
func (f *fakeClueRepo) ListByAccount(context.Context, string, int, int) ([]*model.Clue, int64, error) {
	return nil, 0, nil
}
func (f *fakeClueRepo) Delete(context.Context, string) error { return nil }
func (f *fakeClueRepo) GetClueStatistics(context.Context) ([]map[string]any, error) {
	return nil, nil
}
func (f *fakeClueRepo) GetClueStatisticsWithRange(context.Context, int64, int64) ([]map[string]any, error) {
	return nil, nil
}
func (f *fakeClueRepo) GetClueStatisticsFiltered(context.Context, int64, int64, []string) ([]map[string]any, error) {
	return nil, nil
}
func (f *fakeClueRepo) GetLeadMiningStats(context.Context) (map[string]any, error) {
	return map[string]any{"total": 0, "by_lead_role": []map[string]any{}, "by_status": []map[string]any{}, "by_channel": []map[string]any{}, "by_conversation": []map[string]any{}}, nil
}
func (f *fakeClueRepo) GetLeadMiningStatsWithRange(context.Context, int64, int64) (map[string]any, error) {
	return map[string]any{"total": 0, "by_lead_role": []map[string]any{}, "by_status": []map[string]any{}, "by_channel": []map[string]any{}, "by_conversation": []map[string]any{}}, nil
}
func (f *fakeClueRepo) GetLeadMiningStatsScoped(context.Context, []string) (map[string]any, error) {
	return map[string]any{"total": 0, "by_lead_role": []map[string]any{}, "by_status": []map[string]any{}, "by_channel": []map[string]any{}, "by_conversation": []map[string]any{}}, nil
}
func (f *fakeClueRepo) GetLeadMiningStatsScopedWithRange(context.Context, int64, int64, []string) (map[string]any, error) {
	return map[string]any{"total": 0, "by_lead_role": []map[string]any{}, "by_status": []map[string]any{}, "by_channel": []map[string]any{}, "by_conversation": []map[string]any{}}, nil
}
func (f *fakeClueRepo) GetClueAllList(context.Context, int64) ([]*model.Clue, int64, error) {
	return nil, 0, nil
}
func (f *fakeClueRepo) ListByAccounts(context.Context, []string) ([]*model.Clue, error) {
	return nil, nil
}
func (f *fakeClueRepo) BatchUpdateInTx(context.Context, []string, map[string]any) (int, error) {
	return 0, nil
}
func (f *fakeClueRepo) BatchCreateWithDedup(context.Context, []*model.Clue) (int64, int64, error) {
	return 0, 0, nil
}
func (f *fakeClueRepo) GetWhatsappClues(context.Context) ([]*model.Clue, int64, error) {
	return nil, 0, nil
}
func (f *fakeClueRepo) ListWithQuery(context.Context, repository.ClueQuery, int, int) ([]*model.Clue, int64, error) {
	return nil, 0, nil
}
func (f *fakeClueRepo) CountWithQuery(context.Context, repository.ClueQuery) (int64, error) {
	return 0, nil
}

type fakeCfgRepo struct {
	cfg *model.LeadMiningConfig
}

func (f *fakeCfgRepo) GetSingleton(context.Context) (*model.LeadMiningConfig, error) {
	if f.cfg == nil {
		return &model.LeadMiningConfig{ID: 1, MinIntentScore: 50}, nil
	}
	return f.cfg, nil
}
func (f *fakeCfgRepo) Save(context.Context, *model.LeadMiningConfig) error { return nil }

type fakeJudge struct {
	calls int
	resp  *LeadJudgement
	err   error
}

func (f *fakeJudge) Judge(context.Context, *model.LeadMiningConfig, []llm.ChatMessage) (*LeadJudgement, error) {
	f.calls++
	return f.resp, f.err
}

func lmItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

var (
	lmErrDuplicate = &lmRepoError{"重复数据"}
	lmErrNotFound  = &lmRepoError{"not found"}
)

type lmRepoError struct{ msg string }

func (e *lmRepoError) Error() string { return e.msg }

func cannedHistory() func(context.Context, *model.MessageHub) []llm.ChatMessage {
	return func(_ context.Context, _ *model.MessageHub) []llm.ChatMessage {
		return []llm.ChatMessage{
			{Role: "user", Content: "你好，在吗？"},
			{Role: "user", Content: "我想了解一下你们的产品和报价"},
		}
	}
}

func newTestService(t *testing.T, cfg *model.LeadMiningConfig, j *fakeJudge) *Service {
	t.Helper()
	svc, _, _ := newLeadProcessFixture(t, cfg, j)
	return svc
}

type leadProcessNotifier struct {
	repo *repository.LeadNotifyRepository
}

func (n *leadProcessNotifier) NotifyOwner(context.Context, ArchiveClueInput, string) error {
	return fmt.Errorf("不应内联发送线索通知")
}

func (n *leadProcessNotifier) EnqueueOwner(ctx context.Context, in ArchiveClueInput, customerID string) error {
	tenantID, _ := tenant.FromContext(ctx)
	_, err := n.repo.Enqueue(ctx, &model.LeadNotifyOutbox{TenantID: tenantID, ClueID: in.ClueID,
		EventID: in.ClueID, CustomerID: customerID, GroupCode: model.LeadNotifyChannelInApp,
		Recipient: "42", AccountID: 91, IdempotencyKey: "test-cycle:" + in.ClueID})
	return err
}

func newLeadProcessFixture(t *testing.T, cfg *model.LeadMiningConfig, judge LLMJudge) (*Service, *gorm.DB, context.Context) {
	t.Helper()
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{},
		&model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{},
		&model.LeadMiningJudgement{}, &model.LeadNotifyOutbox{})
	svc := &Service{
		channelResolver: NewChannelAccountResolverWithRepos(nil, nil),
		judge:           judge,
		cycleRepo:       repository.NewLeadAnalysisCycleRepositoryWithDB(database),
		hubRepo:         repository.NewMessageHubRepositoryWithDB(database),
		hitsProvider: func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
			return []model.LeadMiningHit{{ID: 1, Type: "keyword", Complete: true}}, nil
		},
		custRepo: newFakeCustRepo(),
		clueRepo: newFakeClueRepo(),
		cfgRepo:  &fakeCfgRepo{cfg: cfg},
		notifier: &leadProcessNotifier{repo: repository.NewLeadNotifyRepository(database)},
		messageGate: &AccountMessageGate{resolve: func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
			tenantID, _ := tenant.FromContext(ctx)
			if tenantID != 7 || scope.Namespace != AccountNamespacePlatform || scope.AccountID != "41" {
				return nil, ErrChannelIdentityInvalid
			}
			return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1,
				PrivateLeadEnabled: true, GroupLeadEnabled: true,
				PrivateLeadMessageThreshold: 2, GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}, nil
		}},
		ruleService: NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
			"account": {Scope: "account", ScopeID: 91, Enabled: true, Keywords: model.JSONStrings{"购买", "报价"}},
		}}),
	}
	svc.configResolver = NewLeadMiningConfigResolverWithDeps(svc.ruleService.repo,
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}})
	return svc, database, tenant.OnlyTenant(context.Background(), 7)
}

func persistLeadProcessMessage(t *testing.T, svc *Service, ctx context.Context, sender, content string, sequence int) *model.MessageHub {
	t.Helper()
	hub := sampleHub("qq", sender, content)
	hub.ID = 0
	hub.TenantID, _ = tenant.FromContext(ctx)
	hub.AccountID, hub.MsgID = "41", fmt.Sprintf("process-%d-%s-%d", hub.TenantID, sender, sequence)
	hub.MsgType, hub.Visibility, hub.SentAt = "text", "public", time.Now()
	hub.Extra = model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": "91"}
	if err := svc.hubRepo.Create(ctx, hub); err != nil {
		t.Fatalf("持久化规范账号消息失败：%v", err)
	}
	return hub
}

func restartLeadProcessFixture(svc *Service, database *gorm.DB) *Service {
	return &Service{
		judge:           svc.judge,
		custRepo:        svc.custRepo,
		clueRepo:        svc.clueRepo,
		cfgRepo:         svc.cfgRepo,
		hubRepo:         repository.NewMessageHubRepositoryWithDB(database),
		cycleRepo:       repository.NewLeadAnalysisCycleRepositoryWithDB(database),
		channelResolver: svc.channelResolver,
		messageGate:     svc.messageGate,
		ruleService:     svc.ruleService,
		ruleTargetFor:   svc.ruleTargetFor,
		configResolver:  svc.configResolver,
		hitsProvider:    svc.hitsProvider,
		notifier:        svc.notifier,
	}
}

func sampleHub(platform, senderID, content string) *model.MessageHub {
	return &model.MessageHub{
		ID:             1,
		GroupCode:      platform,
		AccountID:      "test-account",
		SenderID:       senderID,
		SenderName:     "张三",
		Direction:      "inbound",
		Content:        content,
		ConversationID: "conv-" + senderID,
	}
}

func TestMergeTags(t *testing.T) {
	got := mergeTags([]string{"A", "B"}, []string{"b", "C", ""})
	want := []string{"A", "B", "C"}
	if len(got) != len(want) {
		t.Fatalf("mergeTags=%v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("mergeTags[%d]=%s want %s", i, got[i], want[i])
		}
	}
}

func TestBuildSystemPrompt(t *testing.T) {
	cfg := &model.LeadMiningConfig{
		Keywords:    []string{"购买", "代理"},
		Tags:        []string{"高意向"},
		Requirement: "客户明确表达购买意向",
	}
	p := buildSystemPrompt(cfg)
	for _, need := range []string{"购买", "代理", "高意向", "客户明确表达购买意向"} {
		if !strings.Contains(p, need) {
			t.Fatalf("系统提示词缺少 %q", need)
		}
	}
}

func TestProcess_LeadDetected(t *testing.T) {
	cfg := &model.LeadMiningConfig{
		Enabled:        true,
		Keywords:       []string{"购买"},
		Tags:           []string{"高意向"},
		MinIntentScore: 50,
	}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 80, MatchedTags: []string{"AI兴趣"}, Confidence: 0.9, Reason: "客户了解产品并明确表达购买意向"}}
	s, database, ctx := newLeadProcessFixture(t, cfg, j)
	fcr := s.custRepo.(*fakeCustRepo)
	fkr := s.clueRepo.(*fakeClueRepo)

	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u1", "我想了解产品", 1))
	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u1", "我想购买", 2))

	if j.calls != 1 {
		t.Fatalf("期望判定 1 次，实际 %d", j.calls)
	}
	var c *model.Customer
	for _, candidate := range fcr.byUID {
		if normalizeServiceGroupCode(candidate.SourceChannel) == normalizeServiceGroupCode("qq") && candidate.SourceAccountID == "41" {
			c = candidate
			break
		}
	}
	if c == nil {
		t.Fatal("未创建/解析客户")
	}
	var tags []string
	_ = json.Unmarshal([]byte(c.Tags), &tags)
	if lmContains(tags, "高意向") || !lmContains(tags, "AI兴趣") {
		t.Fatalf("客户标签不正确: %v", tags)
	}
	var clue *model.Clue
	for _, candidate := range fkr.byTypeAcct {
		clue = candidate
	}
	if clue == nil {
		t.Fatal("未写入线索库存")
	}
	if clue.Type != ClueTypeLeadMining {
		t.Fatalf("通用 LLM 发掘路径线索类型应为 ClueTypeLeadMining(8), 实际 %d", clue.Type)
	}
	if clue.IntentScore != 80 || clue.SourceID != "lead_mining" {
		t.Fatalf("线索字段异常: %+v", clue)
	}
	if fkr.createCnt != 1 {
		t.Fatalf("期望 Create 1 次，实际 %d", fkr.createCnt)
	}
	var notifications int64
	if err := database.WithContext(ctx).Model(&model.LeadNotifyOutbox{}).Count(&notifications).Error; err != nil || notifications != 1 {
		t.Fatalf("线索必须产生一条持久化通知：count=%d err=%v", notifications, err)
	}
}

func TestProcess_LowScoreStillNotifies(t *testing.T) {
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 90}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 49, Confidence: 0.9, Reason: "仅了解产品，购买意向尚不明确"}}
	s, database, ctx := newLeadProcessFixture(t, cfg, j)
	fkr := s.clueRepo.(*fakeClueRepo)

	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u2", "了解产品", 1))
	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u2", "随便聊聊", 2))

	if j.calls != 1 || fkr.createCnt != 1 {
		t.Fatalf("判定为线索就应入库，实际 Create %d", fkr.createCnt)
	}
	for _, clue := range fkr.byID {
		if clue.Status != "new" {
			t.Fatalf("分数的用途已取消，判定为线索即 new，实际 %s", clue.Status)
		}
	}
	var completed int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&completed).Error; err != nil || completed != 1 {
		t.Fatalf("低分判定必须成功完成周期而非因格式无效中止：completed=%d err=%v", completed, err)
	}
}

func TestProcess_NotLead(t *testing.T) {
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: false, IntentScore: 10, Confidence: 0.95, Reason: "会话仅有问候，没有采购需求"}}
	s, database, ctx := newLeadProcessFixture(t, cfg, j)
	fkr := s.clueRepo.(*fakeClueRepo)

	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u3", "早上好", 1))
	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u3", "你好", 2))

	if j.calls != 1 || fkr.createCnt != 0 {
		t.Fatalf("非线索不应写线索，实际 Create %d", fkr.createCnt)
	}
	var completed int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&completed).Error; err != nil || completed != 1 {
		t.Fatalf("非线索判定必须成功完成周期而非因格式无效中止：completed=%d err=%v", completed, err)
	}
}

func TestProcess_NoAccountOrChannelRuleFailsClosed(t *testing.T) {
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 90, Confidence: 0.95, Reason: "客户明确要求购买并询价"}}
	s, database, ctx := newLeadProcessFixture(t, cfg, j)
	s.ruleService = NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{}})

	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u4", "我想购买", 1))
	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u4", "请报价", 2))

	if j.calls != 0 {
		t.Fatalf("缺失账号/渠道规则不应触发判定，实际判定 %d 次", j.calls)
	}
	var receipts int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("无规则不得接收分析回执：count=%d err=%v", receipts, err)
	}
}

func TestProcess_DisabledRuleFailsClosed(t *testing.T) {
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 90, Confidence: 0.95, Reason: "客户明确要求购买并询价"}}
	s, _, ctx := newLeadProcessFixture(t, cfg, j)
	s.ruleService = NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
		"account": {Scope: "account", Enabled: false},
	}})

	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u5", "我想购买", 1))
	s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u5", "请报价", 2))

	if j.calls != 0 {
		t.Fatalf("规则关闭不应触发判定，实际 %d", j.calls)
	}
}

func TestProcess_DuplicateReceiptSurvivesServiceRestart(t *testing.T) {
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 80, Confidence: 0.9, Reason: "客户明确表达购买意向"}}
	s, database, ctx := newLeadProcessFixture(t, cfg, j)
	fkr := s.clueRepo.(*fakeClueRepo)

	first := persistLeadProcessMessage(t, s, ctx, "u6", "在吗", 1)
	second := persistLeadProcessMessage(t, s, ctx, "u6", "我想购买", 2)
	s.process(ctx, first)
	s.process(ctx, first, true)
	if j.calls != 0 {
		t.Fatalf("重复消息和 force 均不得绕过两条消息阈值，实际 %d", j.calls)
	}
	s.process(ctx, second)
	restarted := restartLeadProcessFixture(s, database)
	restarted.process(ctx, first, true)
	restarted.process(ctx, second, true)

	if j.calls != 1 {
		t.Fatalf("重启后重复回执应只判定 1 次，实际 %d", j.calls)
	}
	if fkr.createCnt != 1 {
		t.Fatalf("重复回执应只写 1 条线索，实际 %d", fkr.createCnt)
	}
	var receipts []model.LeadAnalysisReceipt
	if err := database.WithContext(ctx).Order("hub_id").Find(&receipts).Error; err != nil || len(receipts) != 2 {
		t.Fatalf("两条持久化消息应恰好产生两条回执：%+v err=%v", receipts, err)
	}
	for _, receipt := range receipts {
		if receipt.State != "consumed" {
			t.Fatalf("完成周期的回执应精确消费：%+v", receipt)
		}
	}
}

func TestProcess_DedupAcrossDurableCycles(t *testing.T) {
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	j := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 80, Confidence: 0.9, Reason: "客户持续询价并确认采购"}}
	s, database, ctx := newLeadProcessFixture(t, cfg, j)
	fkr := s.clueRepo.(*fakeClueRepo)

	for i, content := range []string{"第一次咨询", "请报价", "第二次咨询", "确认采购"} {
		s.process(ctx, persistLeadProcessMessage(t, s, ctx, "u7", content, i+1))
	}

	if j.calls != 2 {
		t.Fatalf("连续两个持久化周期应判定 2 次，实际 %d", j.calls)
	}
	if fkr.createCnt != 1 {
		t.Fatalf("同账号线索应只 Create 1 次（其余 Update），实际 %d", fkr.createCnt)
	}
	if fkr.updateCnt != 1 {
		t.Fatalf("第二次应走 UpdateByID，实际 %d", fkr.updateCnt)
	}
	var cycles int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&cycles).Error; err != nil || cycles != 2 {
		t.Fatalf("两次判定均应完成持久化周期：count=%d err=%v", cycles, err)
	}
}

func TestProcess_IncompleteEvidenceBlocksLeadSideEffects(t *testing.T) {
	for _, tc := range []struct {
		name string
		hits []model.LeadMiningHit
		err  error
	}{
		{name: "no_hits"},
		{name: "incomplete", hits: []model.LeadMiningHit{{Type: "keyword"}}},
		{name: "degraded", hits: []model.LeadMiningHit{{Type: "keyword", Complete: true, Degraded: true}}},
		{name: "provider_error", err: &lmRepoError{"detector unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50, Tags: []string{"高意向"}}
			judge := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 90, Confidence: 0.95, Reason: "客户明确表达报价采购需求"}}
			svc, database, ctx := newLeadProcessFixture(t, cfg, judge)
			svc.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
				return tc.hits, tc.err
			}
			svc.process(ctx, persistLeadProcessMessage(t, svc, ctx, "evidence-user", "请报价", 1))
			svc.process(ctx, persistLeadProcessMessage(t, svc, ctx, "evidence-user", "我想购买", 2))
			customers := svc.custRepo.(*fakeCustRepo)
			clues := svc.clueRepo.(*fakeClueRepo)
			if judge.calls != 0 || len(customers.byID) != 0 || clues.createCnt != 0 || clues.updateCnt != 0 {
				t.Fatalf("证据不全必须在模型和业务副作用前拒绝：judge=%d customers=%d create=%d update=%d", judge.calls, len(customers.byID), clues.createCnt, clues.updateCnt)
			}
			var receipts []model.LeadAnalysisReceipt
			if err := database.WithContext(ctx).Find(&receipts).Error; err != nil || len(receipts) != 2 {
				t.Fatalf("证据失败必须保留两条冻结回执：%+v err=%v", receipts, err)
			}
			for _, receipt := range receipts {
				if receipt.State != "frozen" {
					t.Fatalf("证据失败不得消费回执：%+v", receipt)
				}
			}
		})
	}
}

func lmContains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

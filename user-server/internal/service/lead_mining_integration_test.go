package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func seedHub(platform, sender, name, content string, idx int) model.MessageHub {
	return model.MessageHub{
		TenantID:       tenant.DefaultTenantID,
		MsgID:          fmt.Sprintf("seed-%s-%d", sender, idx),
		Platform:       platform,
		AccountID:      "integration-account",
		SenderID:       sender,
		SenderName:     name,
		Direction:      "inbound",
		MsgType:        "text",
		Content:        content,
		ConversationID: "conv-" + sender,
		SentAt:         time.Now().Add(-time.Duration(10-idx) * time.Minute),
		Visibility:     "public",
		Extra:          model.JSONMap{"account_namespace": AccountNamespaceChannel, "analysis_eligible": true, "analysis_account_id": "91"},
	}
}

func newLeadIntegrationDB(t *testing.T, platform string) *gorm.DB {
	t.Helper()
	setupLeadHistoryTest(t)
	database := testutil.NewTestDB(t, &model.LeadMiningConfig{}, &model.MessageHub{},
		&model.Customer{}, &model.Clue{}, &model.LeadMiningJudgement{}, &model.LeadMiningHit{},
		&model.LeadMiningRule{}, &model.Channel{}, &model.ChannelAccount{}, &model.ConversationContext{},
		&model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadNotifyOutbox{})
	if err := database.Exec("CREATE UNIQUE INDEX IF NOT EXISTS uq_conv_ctx_tenant_account_conv ON conversation_contexts (tenant_id, channel_account_id, external_conversation_id)").Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	channel := model.Channel{TenantID: tenant.DefaultTenantID, Code: platform, Type: platform, Name: platform, Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{ID: 91, TenantID: tenant.DefaultTenantID, ChannelID: channel.ID, Name: "integration-account", Status: 1, DataScope: "{}",
		PrivateLeadEnabled: true, GroupLeadEnabled: true, PrivateLeadMessageThreshold: 2, GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	svc := &Service{channelResolver: NewChannelResolverWithRepos(repository.NewChannelAccountRepositoryWithDB(database), repository.NewChannelRepositoryWithDB(database))}
	hub := seedHub(platform, "fixture-peer", "夹具", "消息", 1)
	if scope, err := svc.historyScope(ctx, &hub); err != nil || scope == nil || scope.accountID != account.ID || scope.channelID != channel.ID || scope.channelID == 0 {
		t.Fatalf("集成账号必须自证到真实账号：%+v err=%v", scope, err)
	}
	return database
}

func leadIntegrationResolver(database *gorm.DB) *ChannelResolver {
	return NewChannelResolverWithRepos(repository.NewChannelAccountRepositoryWithDB(database), repository.NewChannelRepositoryWithDB(database))
}

func integrationRuleService(keywords model.JSONStrings) *LeadRuleService {
	return NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
		"account": {Scope: "account", Enabled: true, Keywords: keywords},
		"channel": {Scope: "channel", Enabled: true, Keywords: keywords},
	}})
}

func configureLeadIntegrationCycle(svc *Service, database *gorm.DB) {
	svc.cycleRepo = repository.NewLeadAnalysisCycleRepositoryWithDB(database)
	svc.messageGate = NewAccountMessageGate()
	svc.notifier = &leadProcessNotifier{repo: repository.NewLeadNotifyRepository(database)}
	svc.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
		return []model.LeadMiningHit{{Type: "keyword", Complete: true}}, nil
	}
	svc.configResolver = NewLeadMiningConfigResolverWithDeps(svc.ruleService.repo,
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}})
}

func TestLeadMining_Integration_FullPipeline(t *testing.T) {
	database := newLeadIntegrationDB(t, "telegram")
	db.SetTestDB(database)

	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	cfgRepo := repository.NewLeadMiningConfigRepository()

	cfg := &model.LeadMiningConfig{
		Enabled:        true,
		Keywords:       model.JSONStrings{"购买", "代理", "报价", "合作"},
		Tags:           model.JSONStrings{"高意向", "待跟进"},
		Channels:       model.JSONStrings{},
		Requirement:    "客户明确表达购买意向或咨询代理/报价，即视为线索",
		MinIntentScore: 50,
	}
	if err := cfgRepo.Save(ctx, cfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}
	got, err := cfgRepo.GetSingleton(ctx)
	if err != nil || got == nil || !got.Enabled {
		t.Fatalf("配置未正确落库: err=%v got=%+v", err, got)
	}
	if len(got.Keywords) != 4 {
		t.Fatalf("配置关键词未持久化: %v", got.Keywords)
	}

	sender := "integration_lead_001"
	cleanupLeadMiningData(t, database, sender)
	msgs := []model.MessageHub{
		seedHub("telegram", sender, "王经理", "你好，在吗", 1),
		seedHub("telegram", sender, "王经理", "我想了解一下你们的产品报价", 2),
		seedHub("telegram", sender, "王经理", "如果合适我想做区域代理", 3),
		seedHub("telegram", sender, "王经理", "大概预算 5 万左右", 4),
	}
	for i := range msgs {
		if err := database.Create(&msgs[i]).Error; err != nil {
			t.Fatalf("构造消息失败: %v", err)
		}
	}
	out := seedHub("telegram", sender, "王经理", "好的，我给您发资料", 5)
	out.Direction = "outbound"
	if err := database.Create(&out).Error; err != nil {
		t.Fatalf("构造出站消息失败: %v", err)
	}

	judge := &fakeJudge{resp: &LeadJudgement{
		IsLead:          true,
		IntentScore:     85,
		MatchedKeywords: []string{"报价", "代理"},
		MatchedTags:     []string{"高意向", "待跟进", "AI兴趣"},
		Summary:         "王经理咨询产品报价并表达区域代理意向，预算约5万",
		Confidence:      0.95,
		Reason:          "客户询价、表达区域代理意向并提供预算，采购需求明确",
	}}
	hubRepo := repository.NewMessageHubRepository()
	repository.SetMessageHubRepoDB(hubRepo, database)
	s := &Service{
		judge:           judge,
		channelResolver: leadIntegrationResolver(database),
		custRepo:        repository.NewCustomerRepository(),
		clueRepo:        repository.NewClueRepositoryWithDB(database),
		cfgRepo:         cfgRepo,
		hubRepo:         hubRepo,
		ruleService:     integrationRuleService(cfg.Keywords),
	}
	configureLeadIntegrationCycle(s, database)

	last := msgs[len(msgs)-1]
	for i := range msgs {
		s.process(ctx, &msgs[i])
	}

	var clue model.Clue
	if err := database.WithContext(ctx).Where("type = ? AND source_account_id = ?", ClueTypeLeadMining, "integration-account").First(&clue).Error; err != nil {
		t.Fatalf("未写入线索库存: %v", err)
	}
	if clue.IntentScore != 85 {
		t.Fatalf("线索意向分异常: %d", clue.IntentScore)
	}
	if clue.SourceID != "lead_mining" {
		t.Fatalf("线索来源异常: %s", clue.SourceID)
	}
	if clue.IsOpportunity != 1 {
		t.Fatalf("高意向(>=70)应标记商机，实际 %d", clue.IsOpportunity)
	}
	if clue.OneID == "" {
		t.Fatalf("线索 OneID 不应为空")
	}

	var cust model.Customer
	if err := database.Where("unified_id = ?", clue.OneID).First(&cust).Error; err != nil {
		t.Fatalf("未创建客户: %v", err)
	}
	if cust.UnifiedID != clue.OneID {
		t.Fatalf("线索与客户 OneID 不一致: clue=%s cust=%s", clue.OneID, cust.UnifiedID)
	}
	var tags []string
	_ = json.Unmarshal([]byte(cust.Tags), &tags)
	if !containsTag(tags, "高意向") || !containsTag(tags, "待跟进") || !containsTag(tags, "AI兴趣") {
		t.Fatalf("客户标签缺失，实际: %v", tags)
	}

	s.process(ctx, &last)
	var cnt int64
	if err := database.WithContext(ctx).Model(&model.Clue{}).Where("type = ? AND source_account_id = ?", ClueTypeLeadMining, "integration-account").Count(&cnt).Error; err != nil {
		t.Fatal(err)
	}
	if cnt != 1 {
		t.Fatalf("去重失败：同账号线索应只有 1 条，实际 %d", cnt)
	}
	if judge.calls != 2 {
		t.Fatalf("四条消息应完成两个周期且重复回执不得重判，实际 %d", judge.calls)
	}
	if err := database.WithContext(ctx).Model(&model.LeadNotifyOutbox{}).Count(&cnt).Error; err != nil || cnt != 1 {
		t.Fatalf("跨周期同一线索应只入队一次通知：count=%d err=%v", cnt, err)
	}
}

func TestLeadMining_Integration_NotLead(t *testing.T) {
	database := newLeadIntegrationDB(t, "telegram")
	db.SetTestDB(database)

	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	cfgRepo := repository.NewLeadMiningConfigRepository()
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	if err := cfgRepo.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	sender := "integration_chat_002"
	cleanupLeadMiningData(t, database, sender)
	messages := []model.MessageHub{seedHub("telegram", sender, "小李", "早上好", 1), seedHub("telegram", sender, "小李", "今天天气真不错", 2)}
	if err := database.WithContext(ctx).Create(&messages).Error; err != nil {
		t.Fatal(err)
	}

	judge := &fakeJudge{resp: &LeadJudgement{IsLead: false, IntentScore: 10, Confidence: 0.95, Reason: "会话仅有问候和天气闲聊，没有采购需求"}}
	s := &Service{
		judge:           judge,
		channelResolver: leadIntegrationResolver(database),
		custRepo:        repository.NewCustomerRepository(),
		clueRepo:        repository.NewClueRepositoryWithDB(database),
		cfgRepo:         cfgRepo,
		hubRepo:         repository.NewMessageHubRepositoryWithDB(database),
		ruleService:     integrationRuleService(nil),
	}
	configureLeadIntegrationCycle(s, database)
	for i := range messages {
		s.process(ctx, &messages[i])
	}
	if judge.calls != 1 {
		t.Fatalf("非线索分支必须真实执行判定，实际 %d 次", judge.calls)
	}

	var cnt int64
	if err := database.WithContext(ctx).Model(&model.Clue{}).Where("type = ?", ClueTypeLeadMining).Count(&cnt).Error; err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Fatalf("非线索不应写库，实际 %d 条", cnt)
	}
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&cnt).Error; err != nil || cnt != 1 {
		t.Fatalf("非线索也必须完成真实持久化周期：completed=%d err=%v", cnt, err)
	}
}

func TestLeadMining_Integration_AsyncEnqueue(t *testing.T) {
	database := newLeadIntegrationDB(t, "telegram")
	db.SetTestDB(database)

	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	cfgRepo := repository.NewLeadMiningConfigRepository()
	cfg := &model.LeadMiningConfig{Enabled: true, Tags: model.JSONStrings{"高意向"}, MinIntentScore: 50}
	if err := cfgRepo.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	sender := "integration_async_003"
	cleanupLeadMiningData(t, database, sender)
	messages := []model.MessageHub{seedHub("telegram", sender, "赵总", "咨询产品", 1), seedHub("telegram", sender, "赵总", "我想购买你们的企业版", 2)}
	if err := database.WithContext(ctx).Create(&messages).Error; err != nil {
		t.Fatal(err)
	}

	judge := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 75, MatchedTags: []string{"AI兴趣"}, Confidence: 0.9, Reason: "客户咨询产品后明确要求购买企业版"}}
	ctxCancel, cancel := context.WithCancel(context.Background())
	hubRepo := repository.NewMessageHubRepository()
	repository.SetMessageHubRepoDB(hubRepo, database)
	s := &Service{
		queue:           make(chan *model.MessageHub, 16),
		workers:         1,
		judge:           judge,
		channelResolver: leadIntegrationResolver(database),
		custRepo:        repository.NewCustomerRepository(),
		clueRepo:        repository.NewClueRepositoryWithDB(database),
		cfgRepo:         cfgRepo,
		hubRepo:         hubRepo,
		ruleService:     integrationRuleService(nil),
		cancel:          cancel,
	}
	configureLeadIntegrationCycle(s, database)
	s.wg.Add(1)
	utils.SafeGo(ctxCancel, "lead-integration-worker", s.worker)
	defer s.Stop()

	for i := range messages {
		s.Enqueue(&messages[i])
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		var cnt int64
		if err := database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "completed").Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("异步 worker 未在 3s 内将线索落地到真实 DB")
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.Stop()
	if judge.calls != 1 {
		t.Fatalf("异步路径应判定 1 次，实际 %d", judge.calls)
	}
}

func TestLeadMining_Integration_FailedModelRetainsFrozenCycle(t *testing.T) {
	database := newLeadIntegrationDB(t, "telegram")
	db.SetTestDB(database)

	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	cfgRepo := repository.NewLeadMiningConfigRepository()
	cfg := &model.LeadMiningConfig{Enabled: true, MinIntentScore: 50}
	if err := cfgRepo.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	sender := "integration_deb_004"
	cleanupLeadMiningData(t, database, sender)
	messages := make([]model.MessageHub, 3)
	for i := 1; i <= 3; i++ {
		m := seedHub("telegram", sender, "钱总", fmt.Sprintf("消息%d：我想咨询代理", i), i)
		if err := database.WithContext(ctx).Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		messages[i-1] = m
	}

	judge := &fakeJudge{resp: &LeadJudgement{IsLead: true, IntentScore: 80, Confidence: 0.9, Reason: "客户明确咨询代理合作"}, err: errors.New("模型暂不可用")}
	hubRepo := repository.NewMessageHubRepository()
	repository.SetMessageHubRepoDB(hubRepo, database)
	s := &Service{
		judge:           judge,
		channelResolver: leadIntegrationResolver(database),
		custRepo:        repository.NewCustomerRepository(),
		clueRepo:        repository.NewClueRepositoryWithDB(database),
		cfgRepo:         cfgRepo,
		hubRepo:         hubRepo,
		ruleService:     integrationRuleService(nil),
	}
	configureLeadIntegrationCycle(s, database)
	s.process(ctx, &messages[0])
	s.process(ctx, &messages[1])
	if judge.calls != 1 {
		t.Fatalf("达到阈值必须真实调用模型，实际 %d", judge.calls)
	}
	var frozen model.LeadAnalysisCycle
	if err := database.WithContext(ctx).First(&frozen).Error; err != nil || frozen.Status != "running" || len(frozen.MessageIDs) != 2 {
		t.Fatalf("模型失败必须保留原始冻结周期：%+v err=%v", frozen, err)
	}
	judge.err = nil
	if err := database.WithContext(ctx).Model(&frozen).Update("due_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	restarted := restartLeadProcessFixture(s, database)
	restarted.process(ctx, &messages[2])
	var recovered model.LeadAnalysisCycle
	if err := database.WithContext(ctx).First(&recovered, "cycle_id = ?", frozen.CycleID).Error; err != nil || recovered.Status != "completed" || recovered.SnapshotJSON != frozen.SnapshotJSON {
		t.Fatalf("重启后必须完成同一冻结快照：%+v err=%v", recovered, err)
	}
	var receipt model.LeadAnalysisReceipt
	if err := database.WithContext(ctx).First(&receipt, "hub_id = ?", messages[2].ID).Error; err != nil || receipt.State != "pending" {
		t.Fatalf("重试期间新消息必须留待下个周期：%+v err=%v", receipt, err)
	}
	if judge.calls != 2 {
		t.Fatalf("失败周期应只重试一次，实际 %d", judge.calls)
	}
}

func containsTag(tags []string, v string) bool {
	for _, x := range tags {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(v)) {
			return true
		}
	}
	return false
}

func cleanupLeadMiningData(t *testing.T, database *gorm.DB, senders ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, s := range senders {
			account := "telegram:" + s
			database.Where("type = ? AND account = ?", ClueTypeLeadMining, account).Delete(&model.Clue{})
			database.Where("source_account_id = ?", s).Delete(&model.Customer{})
			database.Where("sender_id = ?", s).Delete(&model.MessageHub{})
			accountD := "douyin:" + s
			database.Where("type = ? AND account = ?", ClueTypeLeadMining, accountD).Delete(&model.Clue{})
			database.Where("source_account_id = ?", s).Delete(&model.Customer{})
		}
		database.Delete(&model.LeadMiningConfig{})
	})
}

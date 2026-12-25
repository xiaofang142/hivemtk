package channelgw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

const (
	cg06Channel       = "douyin"
	cg06TenantA       = uint(601)
	cg06TenantB       = uint(602)
	cg06FixtureTenant = uint(501)
	cg06AccountA1     = "1"
	cg06AccountB1     = "2"
	cg06ConvA         = "cs06-conv-a1-001"
	cg06ConvB         = "cs06-conv-b1-001"
	cg06CustA         = "cs06-openid-a-001"
	cg06CustB         = "cs06-openid-b-001"

	cg06Question = "你们的标准版套餐多少钱？"
	cg06Answer   = "CS06-FAQ-A：标准版 1999 元/年，含全部基础功能。"

	cg06OppID = "opp_cs06_quote"
	cg06OneID = "douyin:" + cg06CustA

	cg06TemplateKey  = service.QuoteTemplateKVPrefix + "std_annual"
	cg06TemplateJSON = `{"name":"标准版年费","currency":"CNY","valid_days":30,"lines":[` +
		`{"product_id":"p_seat","title":"标准版席位","quantity":10,"unit_price":199.00,"discount_percent":10},` +
		`{"product_id":"p_impl","title":"实施服务","quantity":1,"unit_price":8000.00,"discount_percent":5}]}`
)

type cg06LTCGate struct{}

func (cg06LTCGate) Config(context.Context) *service.LTCConfig {
	return &service.LTCConfig{
		Enabled:       true,
		StagesEnabled: service.LTCStages{}.With(service.LTCStageQuote),
		Thresholds:    service.DefaultLTCConfig().Thresholds,
	}
}

type cg06Cfg map[string]string

func (c cg06Cfg) Get(_ context.Context, key string) (string, error) { return c[key], nil }

var cg06ClockBase = time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

func cg06WaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	var delayed []model.DelayedOutboundReply
	if err := db.GetDB().Model(&model.DelayedOutboundReply{}).Find(&delayed).Error; err == nil {
		for _, r := range delayed {
			t.Logf("[probe] delayed_outbound_reply: kind=%s status=%s platform=%s conv=%s content=%.40s send_at=%s",
				r.Kind, r.Status, r.GroupCode, r.ConversationID, r.Content, r.SendAt.Format("15:04:05"))
		}
	}
	var hubs []model.MessageHub
	if err := db.GetDB().Where("direction = 'outbound'").Find(&hubs).Error; err == nil {
		for _, r := range hubs {
			t.Logf("[probe] message_hub outbound: status=%s platform=%s conv=%s content=%.40s", r.Status, r.GroupCode, r.ConversationID, r.Content)
		}
	}
	var traces []model.MessageTrace
	if err := db.GetDB().Order("id asc").Limit(30).Find(&traces).Error; err == nil {
		for _, r := range traces {
			t.Logf("[probe] trace: conv=%s node=%s status=%s turn=%s", r.ConversationID, r.Node, r.Status, r.TurnID)
		}
	}
	t.Logf("[probe] llm_calls=%d", atomic.LoadInt32(&cg06LLMCalls))
	t.Fatalf("等待超时: %s", what)
}

type cg06AIDrainScope struct {
	ctx       context.Context
	platform  string
	accountID string
}

type cg06AIDrain struct {
	mu     sync.Mutex
	inner  service.AITrigger
	active map[string]cg06AIDrainScope
}

func newCG06AIDrain(inner service.AITrigger) *cg06AIDrain {
	return &cg06AIDrain{inner: inner, active: make(map[string]cg06AIDrainScope)}
}

func (d *cg06AIDrain) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...service.TriggerInboundOption) {
	if conversationID != "" {
		d.mu.Lock()
		d.active[conversationID] = cg06AIDrainScope{ctx: ctx, platform: channel, accountID: accountID}
		d.mu.Unlock()
	}
	d.inner.TriggerInboundAI(ctx, channel, accountID, conversationID, customerID, content, eventID, opts...)
}

func (d *cg06AIDrain) Wait(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		d.mu.Lock()
		scopes := make(map[string]cg06AIDrainScope, len(d.active))
		for conv, scope := range d.active {
			scopes[conv] = scope
		}
		d.mu.Unlock()
		allClear := true
		for conv, scope := range scopes {
			key := service.InboxAIProcessingKeyForConversation(scope.ctx, conv, repository.MessageHubConversationScope{GroupCode: scope.platform, AccountID: scope.accountID})
			exists, err := cache.GetGlobalCache().Exists(scope.ctx, key)
			if err != nil {
				t.Fatalf("读取 AI 处理标记失败 conv=%s: %v", conv, err)
			}
			if exists {
				allClear = false
				break
			}
		}
		if allClear {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("等待 AI 异步腿收尾超时")
}

func cg06WaitForAIResult(t *testing.T, d *gorm.DB, conv string) {
	t.Helper()
	cg06WaitFor(t, "AI 安全出口落库 conv="+conv, func() bool {
		var n int64
		if err := d.Model(&model.MessageTrace{}).Where("conversation_id = ? AND node = ?", conv, tracing.NodeAIResult).Count(&n).Error; err != nil {
			t.Fatalf("读 ai_result 节点失败: %v", err)
		}
		return n > 0
	})
}

var cg06LLMCalls int32

func cg06NewLLM(t *testing.T) *llm.Dispatcher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&cg06LLMCalls, 1)
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		var prompt strings.Builder
		for _, m := range req.Messages {
			prompt.WriteString(m.Content)
		}
		out := "您好，我是 AI 智能助手，很高兴为您服务。"
		if strings.Contains(prompt.String(), "1999") {
			out = cg06Answer
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": out}},
			},
		})
	}))
	t.Cleanup(srv.Close)
	disp := llm.NewDispatcher(llm.NewLLMService())
	disp.AddProvider(llm.ProviderConfig{
		Name: "fake-cs06", APIKey: "test", BaseURL: srv.URL,
		APIType: "openai", Model: "fake", Enabled: true, AllowPrivateBaseURL: true,
	})
	for _, sc := range []llm.DispatchScenario{
		llm.ScenarioSOPReply, llm.ScenarioObjection, llm.ScenarioFriendlyChat,
		llm.ScenarioIntentRecognize, llm.ScenarioHighQuality, llm.ScenarioLowCost,
		llm.ScenarioLongSummary,
	} {
		disp.SetRoute(llm.ScenarioRoute{Scenario: sc, Provider: "fake-cs06", Fallbacks: []string{"fake-cs06"}})
	}
	return disp
}

func cg06SeedCanonicalAccounts(t *testing.T, d *gorm.DB, tenantID uint, accountIDs ...string) uint {
	t.Helper()
	ctx := tenant.WithSystemScope(context.Background())
	channel := &model.ChannelGroup{TenantID: 0, Name: cg06Channel, Code: channelgroup.LegacyChannelGroupCode(cg06Channel), Enabled: true}
	if err := d.WithContext(ctx).Create(channel).Error; err != nil {
		t.Fatalf("灌 canonical 渠道分组失败: %v", err)
	}
	for _, rawID := range accountIDs {
		id, err := strconv.ParseUint(rawID, 10, 32)
		if err != nil || id == 0 {
			t.Fatalf("CS06 canonical 账号 ID 必须为正数，实际 %q", rawID)
		}
		account := &model.ChannelAccount{
			TenantID: tenantID, ID: uint(id), GroupCode: channelgroup.LegacyChannelGroupCode(cg06Channel),
			Name: "cs06-account-" + rawID, IdentifyCode: fmt.Sprintf("cs06-identify-%d-%s", tenantID, rawID),
			Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
		}
		if err := d.WithContext(ctx).Create(account).Error; err != nil {
			t.Fatalf("灌 canonical 账号 %s 失败: %v", rawID, err)
		}
	}
	return channel.ID
}

func cg06SeedAgentAndBinding(t *testing.T, db *gorm.DB, ctx context.Context, agentID uint, accountID string) {
	t.Helper()
	agent := &model.AIAgent{
		ID: agentID, AgentCode: fmt.Sprintf("cs06-agent-%d", agentID), Name: "CS06 主链路智能体",
		AgentType: "sales", AgentMode: "passive", Persona: "电商客服",
		Status: 1, EnableRAG: cg06BoolPtr(true), ConfidenceThreshold: 0.7,
	}
	if err := db.WithContext(ctx).Create(agent).Error; err != nil {
		t.Fatalf("灌智能体行失败: %v", err)
	}
	binding := &model.ChannelAgentBinding{
		GroupCode: "douyin", AccountID: accountID, AgentID: agentID,
		IsPrimary: cg06BoolPtr(true), Enabled: cg06BoolPtr(true),
	}
	if err := db.WithContext(ctx).Create(binding).Error; err != nil {
		t.Fatalf("灌渠道绑定失败: %v", err)
	}
	updated := db.WithContext(ctx).Model(&model.ChannelAccount{}).
		Where("id = ? AND status = ?", accountID, 1).
		Updates(map[string]any{"auto_reply_agent_id": agentID, "group_reply_enabled": true, "private_reply_enabled": true, "private_reply_message_threshold": 1})
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("配置账号回复策略应更新1行，实际 rows=%d err=%v", updated.RowsAffected, updated.Error)
	}
}

func cg06BoolPtr(b bool) *bool { return &b }

func cg06SeedFAQ(t *testing.T, db *gorm.DB, ctx context.Context, agentID uint, question, answer string) model.FAQEntry {
	t.Helper()
	row := model.FAQEntry{
		Question: question, Answer: answer,
		Keywords:   []string{"套餐"},
		Confidence: 0.9, AgentID: cg06UintPtr(agentID), Enabled: cg06BoolPtr(true),
	}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		t.Fatalf("灌 FAQ 行失败: %v", err)
	}
	return row
}

func cg06UintPtr(u uint) *uint { return &u }

func cg06Frame(eventID, conv, sender, accountID, content string) *IngestMessage {
	return &IngestMessage{
		EventID:        eventID,
		Channel:        cg06Channel,
		AccountID:      accountID,
		ConversationID: conv,
		SenderID:       sender,
		ReceiverID:     accountID,
		SenderType:     "customer",
		MsgType:        "text",
		Content:        content,
		Timestamp:      time.Now().UnixMilli(),
	}
}

func cg06Setup(t *testing.T, intent service.IntentRecognizerInterface) (IngressPipeline, *service.WebhookService, *service.InboxIngressService, *gorm.DB, *cg06AIDrain) {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	previousEdition := edition.Current()
	edition.ResetForTest(edition.TypeCustom)
	t.Cleanup(func() { edition.ResetForTest(previousEdition) })
	database := inboundfixture.NewTestDB(t,
		&model.InboxConversation{},
		&model.WebhookEvent{}, &model.IntegrationAccount{}, &model.DelayedOutboundReply{},
		&model.CustomerSession{}, &model.SessionMessage{}, &model.AISuggestion{},
		&model.AgentStatus{}, &model.Customer{},
		&model.MessageTrace{},
		&model.AIAgent{}, &model.ChannelAgentBinding{}, &model.FAQEntry{},
		&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
	)
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	ingress := service.NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	service.SetBridgeChannels([]string{cg06Channel})
	t.Cleanup(func() { service.SetBridgeChannels(Default.Names()) })
	service.SetGlobalInboxIngressService(ingress)
	t.Cleanup(func() { service.SetGlobalInboxIngressService(nil) })

	engine := service.NewSalesEngine(cg06NewLLM(t), intent,
		cg06Memory{}, cg06SOP{}, cg06RAGNone{},
		cg06Script{}, cg06CustLookup{})
	engine.SetFAQService(service.NewFAQService())
	orch := service.NewSmartCSOrchestrator(engine, &service.OrchestratorConfig{
		ConfidenceThreshold: 0.7, EnableAutoReply: true, MaxAIConsecutive: 10,
	}, nil)
	orch.SetIdentityService(service.NewCustomerIdentityService())

	ws := service.NewWebhookService()
	t.Cleanup(func() { ws.Stop(context.Background()) })
	ws.SetSalesEngine(context.Background(), engine)
	ws.SetSmartOrchestrator(context.Background(), orch)
	drain := newCG06AIDrain(ws)
	ingress.SetAITrigger(drain)
	t.Cleanup(func() { drain.Wait(t) })
	ws.SetIngressSvc(ingress)
	ws.SetAgentBindingService(context.Background(), service.NewChannelAgentBindingServiceWithRepos(
		repository.NewChannelAgentBindingRepositoryWithDB(database),
		repository.NewAIAgentRepositoryWithDB(database),
		service.NewAIAgentServiceWithRepo(repository.NewAIAgentRepositoryWithDB(database)),
	))

	fixtureDB := database.WithContext(tenant.OnlyTenant(context.Background(), cg06FixtureTenant))
	return NewPipeline(ingress), ws, ingress, fixtureDB, drain
}

func cg06HubRowsByConv(t *testing.T, d *gorm.DB, conv string) []*model.MessageHub {
	t.Helper()
	var rows []*model.MessageHub
	if err := d.Where("conversation_id = ?", conv).Order("id asc").Find(&rows).Error; err != nil {
		t.Fatalf("读会话 %s 的 message_hub 行失败: %v", conv, err)
	}
	return rows
}

func cg06OutboundRows(t *testing.T, d *gorm.DB, conv string) []*model.MessageHub {
	t.Helper()
	var rows []*model.MessageHub
	if err := d.Where("conversation_id = ? AND direction = ?", conv, "outbound").Order("id asc").Find(&rows).Error; err != nil {
		t.Fatalf("读出站行失败: %v", err)
	}
	return rows
}

func TestCS06_PipelineSampleA_KnowledgeHit_FullChainWithTraceReconciliation(t *testing.T) {
	p, _, ingress, d, drain := cg06Setup(t, cg06Intent{})
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), cg06FixtureTenant), cg06Channel, cg06AccountA1)
	cg06SeedCanonicalAccounts(t, d, cg06FixtureTenant, cg06AccountA1)

	cg06SeedAgentAndBinding(t, d, ctx, 6101, cg06AccountA1)
	cg06SeedFAQ(t, d, ctx, 6101, cg06Question, cg06Answer)

	res, err := p.IngestBatch(ctx, []*model.MessageEvent{cg06Frame("cs06-evt-a-0001", cg06ConvA, cg06CustA, cg06AccountA1, cg06Question).ToEvent("ws")})
	if err != nil {
		t.Fatalf("样本①入站失败: %v", err)
	}
	if len(res.PerEvent) != 1 || res.PerEvent[0] == nil || !res.PerEvent[0].Accepted || !res.PerEvent[0].QueuedForAI {
		t.Fatalf("样本①入站应 accepted+queued: %+v", res.PerEvent)
	}

	cg06WaitFor(t, "样本① AI 腿出站落库", func() bool {
		return len(cg06OutboundRows(t, d, cg06ConvA)) == 1
	})
	cg06WaitForAIResult(t, d, cg06ConvA)
	drain.Wait(t)

	var cust model.Customer
	if err := d.Where("douyin_open_id = ?", cg06CustA).First(&cust).Error; err != nil {
		t.Fatalf("douyin open_id 未建客户档案（身份格断裂）: %v", err)
	}
	var sess model.CustomerSession
	if err := d.Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(cg06Channel), cg06AccountA1).First(&sess).Error; err != nil {
		t.Fatalf("客户会话未落库: %v", err)
	}
	if sess.OneID != cg06CustA {
		t.Errorf("会话 OneID 派生 = %q，期望 open_id 本体（webhook 路径）", sess.OneID)
	}
	if sess.UserID != cg06CustA {
		t.Errorf("会话 UserID（客户侧关联键）= %q，期望 open_id", sess.UserID)
	}

	out := cg06OutboundRows(t, d, cg06ConvA)
	reply := out[0]
	if !strings.Contains(reply.Content, "CS06-FAQ-A") {
		t.Errorf("回复未携带真库 FAQ 标准答案（知识来源断裂）: %q", reply.Content)
	}

	if reply.Status != "pending" {
		t.Errorf("出站行状态 = %q，期望 pending", reply.Status)
	}
	if !reply.IsAIReply {
		t.Error("出站行应标 IsAIReply=true")
	}
	if reply.SenderID != cg06AccountA1 {
		t.Errorf("bridge 单一 sender：SenderID=%q 期望 ≡ accountID", reply.SenderID)
	}
	if ht, _ := reply.Extra["handler_type"].(string); ht != "ai" {
		t.Errorf("出站行 handler_type = %v，期望 ai", reply.Extra["handler_type"])
	}

	rows := cg06HubRowsByConv(t, d, cg06ConvA)
	if len(rows) != 2 {
		t.Fatalf("会话应恰 2 行（1 入 1 出），实际 %d", len(rows))
	}
	var inboundRow, outboundRow *model.MessageHub
	for _, r := range rows {
		if r.Direction == "inbound" && inboundRow == nil {
			inboundRow = r
		}
		if r.Direction == "outbound" {
			outboundRow = r
		}
	}
	if inboundRow == nil || outboundRow == nil {
		t.Fatalf("入站/出站行缺失: %+v", rows)
	}
	if inboundRow.TraceID == "" || inboundRow.TraceID != outboundRow.TraceID {
		t.Errorf("inbound/outbound trace_id 应相等且非空（轮次级串联）: in=%q out=%q",
			inboundRow.TraceID, outboundRow.TraceID)
	}
	if inboundRow.SenderID != cg06CustA || outboundRow.ReceiverID != cg06CustA {
		t.Errorf("关联键：入站 sender 与出站 receiver 应同一客户，实际 in=%q out=%q",
			inboundRow.SenderID, outboundRow.ReceiverID)
	}

	cg06WaitFor(t, "message_trace 三节点落库", func() bool {
		var n int64
		d.Model(&model.MessageTrace{}).Where("conversation_id = ?", cg06ConvA).Count(&n)
		return n >= 3
	})
	var nodes []model.MessageTrace
	if err := d.Where("conversation_id = ?", cg06ConvA).Order("node_order asc").Find(&nodes).Error; err != nil {
		t.Fatalf("读 message_trace 失败: %v", err)
	}
	seen := map[string]string{}
	for _, tr := range nodes {
		seen[tr.Node] = tr.TraceID
	}
	for _, want := range []string{"ingest", "ai_dispatch", "outbound_enqueue"} {
		tid, ok := seen[want]
		if !ok {
			t.Errorf("message_trace 缺 %s 节点（生命周期断链），实际节点: %v", want, nodeNames(nodes))
			continue
		}
		if tid != inboundRow.TraceID {
			t.Errorf("节点 %s 的 trace_id=%s 与入站行 trace_id=%s 不一致", want, tid, inboundRow.TraceID)
		}
	}

	var userMsgs, aiMsgs int64
	d.Model(&model.SessionMessage{}).Where("session_id = ? AND sender_type = ?", sess.SessionID, "user").Count(&userMsgs)
	d.Model(&model.SessionMessage{}).Where("session_id = ? AND sender_type = ?", sess.SessionID, "ai").Count(&aiMsgs)
	if userMsgs != 1 || aiMsgs != 1 {
		t.Errorf("session_messages 应 user=1 ai=1，实际 user=%d ai=%d", userMsgs, aiMsgs)
	}
	var suggestions int64
	d.Model(&model.AISuggestion{}).Where("session_id = ?", sess.SessionID).Count(&suggestions)
	if suggestions != 1 {
		t.Errorf("ai_suggestions 应 1 条，实际 %d", suggestions)
	}

	claimed, err := p.ClaimOutbound(ctx, cg06Channel, cg06AccountA1, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领应恰 1 条，实际 %d (err=%v)", len(claimed), err)
	}
	if claimed[0].Status != "inflight" || claimed[0].ClaimedAt == nil {
		t.Errorf("认领行应 inflight 且带 claimed_at 租约: %+v", claimed[0])
	}
	item := deliveredOutboundClaim(t, claimed[0])
	if err := ingress.CommitOutboundClaim(ctx, cg06Channel, cg06AccountA1, item.BridgeOutboundClaim); err != nil {
		t.Fatalf("当前租约须获得唯一提交许可: %v", err)
	}
	acked, err := ingress.AckOutboundClaims(ctx, cg06Channel, cg06AccountA1, []dto.BridgeOutboundAckItem{item})
	if err != nil || acked.AffectedCount != 1 {
		t.Fatalf("首次 ack 应翻转 1 行，实际 result=%+v err=%v", acked, err)
	}
	re, err := ingress.AckOutboundClaims(ctx, cg06Channel, cg06AccountA1, []dto.BridgeOutboundAckItem{item})
	if err != nil {
		t.Fatalf("重复 ack 失败: %v", err)
	}
	if re.Items[0].Status != model.BridgeAckStatusDuplicate {
		t.Errorf("重复 ack 应归 duplicate（重复送达=0 的对账依据），实际 %s", re.Items[0].Status)
	}
	again, err := p.ClaimOutbound(ctx, cg06Channel, cg06AccountA1, 10)
	if err != nil || len(again) != 0 {
		t.Errorf("delivered 后不得再被认领（重复送达=0），实际 %d 条 err=%v", len(again), err)
	}
}

func nodeNames(nodes []model.MessageTrace) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.Node)
	}
	return out
}

type cg06Intent struct{}

func (cg06Intent) Recognize(context.Context, string, string, string) (*dto.RecognizeResult, error) {
	return &dto.RecognizeResult{IntentType: service.IntentPriceInquiry, IntentName: "价格咨询", Confidence: 0.92}, nil
}

type cg06LowIntent struct{}

func (cg06LowIntent) Recognize(context.Context, string, string, string) (*dto.RecognizeResult, error) {
	return &dto.RecognizeResult{IntentType: service.IntentPriceInquiry, IntentName: "价格咨询", Confidence: 0.30}, nil
}

type cg06Memory struct{}

func (cg06Memory) AppendMessage(context.Context, string, string, dto.Message) error { return nil }
func (cg06Memory) GetOrCreateMemory(context.Context, string, string) (*model.DialogueMemory, error) {
	return &model.DialogueMemory{}, nil
}

type cg06SOP struct{}

func (cg06SOP) MatchByIntent(context.Context, string) ([]model.SOPAgent, error) { return nil, nil }

type cg06RAGNone struct{}

func (cg06RAGNone) Search(context.Context, string, int) ([]service.RAGChunk, error) { return nil, nil }

type cg06Script struct{}

func (cg06Script) MatchScript(context.Context, string, string) (*dto.ScriptTemplate, error) {
	return nil, nil
}

type cg06CustLookup struct{}

func (cg06CustLookup) GetByOneID(context.Context, string) (*model.Customer, error) { return nil, nil }
func (cg06CustLookup) GetByID(context.Context, string) (*model.Customer, error)    { return nil, nil }

type cg06Reader struct {
	repo repository.ApprovalRequestRepository
}

func (r cg06Reader) GetPendingBySubject(ctx context.Context, st, sid, pk string) (*model.ApprovalRequest, error) {
	return r.repo.GetPendingBySubject(ctx, st, sid, pk)
}

type cg06Events struct {
	repo repository.SalesEventRepository
}

func (e cg06Events) Create(ctx context.Context, ev *model.SalesEvent) error {
	return e.repo.Create(ctx, ev)
}

type cg06Scripts struct{}

func (cg06Scripts) ActiveQuoteScript(context.Context, uint, string) (service.QuoteScript, error) {
	return service.QuoteScript{ScriptID: 77, Version: 3, Bucket: "A", Content: "这是第三版生效话术"}, nil
}

func cg06SeedOpp(t *testing.T, d *gorm.DB, id, oneID string) {
	t.Helper()
	repo := repository.NewOpportunityRepositoryWithDB(d)
	row := &model.Opportunity{
		ID: id, Code: "OPP-CS06-" + id, CustomerID: "cus_cs06", OneID: oneID,
		Stage: model.OpportunityStageProposal, Status: model.OpportunityStatusOpen,
		Amount: 1000, Currency: model.OpportunityCurrencyDefault, OwnerUserID: "sales_cs06",
		CreatedAt: cg06ClockBase, UpdatedAt: cg06ClockBase,
	}
	if err := repo.Insert(context.Background(), row); err != nil {
		t.Fatalf("造商机行失败: %v", err)
	}
}

func TestCS06_PipelineSampleB_LowConfidence_HandoffNoticeNotModelReply(t *testing.T) {
	p, _, _, d, drain := cg06Setup(t, cg06LowIntent{})
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), cg06FixtureTenant), cg06Channel, cg06AccountA1)
	cg06SeedCanonicalAccounts(t, d, cg06FixtureTenant, cg06AccountA1, cg06AccountB1)

	cg06SeedAgentAndBinding(t, d, ctx, 6102, cg06AccountA1)

	const (
		evt   = "cs06-evt-a-0002"
		conv  = "cs06-conv-a1-002"
		cust  = "cs06-openid-a-002"
		qLow  = "这个能不能再便宜一点？"
		convB = "cs06-conv-b1-002"
	)

	if _, err := p.IngestBatch(ctx, []*model.MessageEvent{cg06Frame(evt, conv, cust, cg06AccountA1, qLow).ToEvent("ws")}); err != nil {
		t.Fatalf("样本②入站失败: %v", err)
	}
	cg06WaitFor(t, "样本② 转接公告落库", func() bool {
		return len(cg06OutboundRows(t, d, conv)) == 1
	})
	cg06WaitForAIResult(t, d, conv)
	drain.Wait(t)

	var sess model.CustomerSession
	if err := d.Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(cg06Channel), cg06AccountA1).First(&sess).Error; err != nil {
		t.Fatalf("会话未落库: %v", err)
	}
	if sess.Status != model.SessionStatusWaiting {
		t.Errorf("会话状态 = %q，期望 waiting", sess.Status)
	}
	if sess.HandlerType != model.HandlerTypeHuman {
		t.Errorf("处理方 = %q，期望 human", sess.HandlerType)
	}
	if !strings.Contains(sess.HandoffReason, "置信度不足") {
		t.Errorf("转人工原因应说明置信度不足，实际 %q", sess.HandoffReason)
	}

	var sysMsgs int64
	d.Model(&model.SessionMessage{}).Where("session_id = ? AND sender_type = ?", sess.SessionID, "system").Count(&sysMsgs)
	if sysMsgs != 1 {
		t.Errorf("转人工系统消息应 1 条，实际 %d", sysMsgs)
	}

	out := cg06OutboundRows(t, d, conv)
	if len(out) != 1 {
		t.Fatalf("低置信转人工后应恰 1 条出站行（转接公告），实际 %d", len(out))
	}
	if ht, _ := out[0].Extra["handler_type"].(string); ht != "human" {
		t.Errorf("公告行 handler_type = %v，期望 human（公告与 AI 应答分开计的凭据）", out[0].Extra["handler_type"])
	}
	if strings.Contains(out[0].Content, "AI 智能助手") {
		t.Errorf("模型文案泄漏进低置信轮次: %q", out[0].Content)
	}

	llmCallsBeforeB := atomic.LoadInt32(&cg06LLMCalls)
	if _, err := p.IngestBatch(ctx, []*model.MessageEvent{cg06Frame("cs06-evt-b-0002", convB, cg06CustB, cg06AccountB1, qLow).ToEvent("ws")}); err != nil {
		t.Fatalf("B 会话入站失败: %v", err)
	}
	var rowB model.MessageHub
	if err := d.Where("conversation_id = ? AND direction = ?", convB, "inbound").First(&rowB).Error; err != nil {
		t.Fatalf("B 入站行缺失: %v", err)
	}
	var nA int64
	d.Model(&model.MessageHub{}).Where("conversation_id = ? AND direction = ?", conv, "inbound").Count(&nA)
	if nA != 1 {
		t.Errorf("A 会话入站行应仍恰 1（B 同内容不得并入 A 会话），实际 %d", nA)
	}
	drain.Wait(t)
	if atomic.LoadInt32(&cg06LLMCalls) != llmCallsBeforeB {
		t.Fatal("未绑定账号不得继承其他账号的模型调用")
	}
	if outB := cg06OutboundRows(t, d, convB); len(outB) != 0 {
		t.Fatalf("未绑定账号不得产生出站行，实际 %d", len(outB))
	}
}

func TestCS06_PipelineSampleC_QuoteApprovalRejected_ZeroSenderCalls(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Opportunity{}, &model.Quote{}, &model.QuoteLineItem{},
		&model.ScriptLibrary{}, &model.ScriptVersion{},
		&model.ApprovalRequest{}, &model.SalesEvent{},
		&model.MessageHub{},
	)
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })
	ctx := tenant.WithTenantID(context.Background(), 501)
	service.SetBridgeChannels([]string{cg06Channel})
	t.Cleanup(func() { service.SetBridgeChannels(Default.Names()) })
	service.SetGlobalInboxIngressService(service.NewInboxIngressService())
	t.Cleanup(func() { service.SetGlobalInboxIngressService(nil) })

	cg06SeedOpp(t, database, cg06OppID, cg06OneID)
	quoteRepo := repository.NewQuoteRepositoryWithDB(database)
	cfg := cg06Cfg{cg06TemplateKey: cg06TemplateJSON, service.QuoteScriptIDKVKey: "77"}
	generator := service.NewQuoteService(
		quoteRepo,
		repository.NewOpportunityRepositoryWithDB(database),
		cg06LTCGate{},
	)
	generator.SetClock(func() time.Time { return cg06ClockBase })
	generator.SetConfigStore(cfg)
	generator.SetScriptSource(cg06Scripts{})
	view, err := generator.Generate(ctx, service.QuoteGenerateInput{
		OpportunityID: cg06OppID, OneID: cg06OneID, TemplateCode: "std_annual",
	})
	if err != nil {
		t.Fatalf("造草稿失败: %v", err)
	}
	if view.Status != model.QuoteStatusDraft {
		t.Fatalf("生成腿交出来的不是草稿: %s", view.Status)
	}

	reach := service.NewProactiveReachService(
		repository.NewProactiveReachRepository(database),
		repository.NewCustomerDoNotContactRepository(database),
		nil,
	)
	appro := service.NewApprovalRequestService(repository.NewApprovalRequestRepositoryWithDB(database), nil)
	send := service.NewQuoteSendService(
		quoteRepo,
		repository.NewOpportunityRepositoryWithDB(database),
		appro,
		cg06Reader{repo: repository.NewApprovalRequestRepositoryWithDB(database)},
		reach,
		cg06Events{repo: repository.NewSalesEventRepositoryWithDB(database)},
		cfg,
		cg06Scripts{},
		cg06LTCGate{},
	)
	send.SetClock(func() time.Time { return cg06ClockBase })

	first, err := send.Send(ctx, service.QuoteSendInput{QuoteRowID: view.ID, Operator: "sales_cs06"})
	if err != nil {
		t.Fatalf("首次发送失败: %v", err)
	}
	if first.Disposition != service.QuoteSendAwaiting {
		t.Fatalf("首次发送处置 = %q，期望 awaiting", first.Disposition)
	}
	var outbound int64
	database.Model(&model.MessageHub{}).Where("direction = ?", "outbound").Count(&outbound)
	if outbound != 0 {
		t.Fatalf("审批未裁决前已产生外发行 %d 条（审批门失效）", outbound)
	}

	if _, err := appro.Decide(ctx, first.ApprovalID, service.ApprovalReject, "boss_cs06", "折扣超出权限，不能这么报"); err != nil {
		t.Fatalf("拒绝裁决失败: %v", err)
	}

	res, err := send.Send(ctx, service.QuoteSendInput{QuoteRowID: view.ID, ApprovalID: first.ApprovalID, Operator: "sales_cs06"})
	if err != nil {
		t.Fatalf("被拒应带处置返回而非故障: %v", err)
	}
	if res.Disposition != service.QuoteSendRejected {
		t.Errorf("处置 = %q，期望 rejected", res.Disposition)
	}

	var appr model.ApprovalRequest
	if err := database.First(&appr, "id = ?", first.ApprovalID).Error; err != nil {
		t.Fatalf("审批行不可查: %v", err)
	}
	if appr.Status != model.ApprovalStatusRejected {
		t.Errorf("审批行状态 = %q，期望 rejected", appr.Status)
	}
	if !strings.Contains(appr.DecisionNote, "不能这么报") {
		t.Errorf("拒绝原因应可查（DecisionNote），实际 %q", appr.DecisionNote)
	}
	var row model.Quote
	if err := database.First(&row, "id = ?", view.ID).Error; err != nil {
		t.Fatalf("报价行不可查: %v", err)
	}
	if row.Status != model.QuoteStatusDraft {
		t.Errorf("被拒报价应留在草稿，实际 %s", row.Status)
	}
	database.Model(&model.MessageHub{}).Where("direction = ?", "outbound").Count(&outbound)
	if outbound != 0 {
		t.Errorf("样本③不应产生任何外发行，实际 %d", outbound)
	}
}

func TestCS06_PipelineReplayAndSendFailure_Negatives(t *testing.T) {
	p, _, _, d, drain := cg06Setup(t, cg06Intent{})
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), cg06FixtureTenant), cg06Channel, cg06AccountA1)
	failAccount := "999999"
	cg06SeedCanonicalAccounts(t, d, cg06FixtureTenant, cg06AccountA1, cg06AccountB1, failAccount)
	cg06SeedAgentAndBinding(t, d, ctx, 6103, cg06AccountA1)

	const (
		evt     = "cs06-evt-replay"
		convR   = "cs06-conv-replay"
		custR   = "cs06-openid-replay"
		qReplay = "CS06重放负例专用：查物流"
	)
	cg06SeedFAQ(t, d, ctx, 6103, qReplay, "CS06-FAQ-REPLAY：重放样本标准答案。")
	frame := cg06Frame(evt, convR, custR, cg06AccountA1, qReplay)
	first, err := p.IngestBatch(ctx, []*model.MessageEvent{frame.ToEvent("ws")})
	if err != nil {
		t.Fatalf("首帧失败: %v", err)
	}
	if len(first.PerEvent) != 1 || !first.PerEvent[0].QueuedForAI {
		t.Fatalf("首帧应 queued_for_ai: %+v", first.PerEvent)
	}
	cg06WaitFor(t, "重放样本首帧出站落库", func() bool {
		return len(cg06OutboundRows(t, d, convR)) == 1
	})
	cg06WaitForAIResult(t, d, convR)
	drain.Wait(t)

	replay, err := p.IngestBatch(ctx, []*model.MessageEvent{frame.ToEvent("ws")})
	if err != nil {
		t.Fatalf("重放帧失败: %v", err)
	}
	r := replay.PerEvent[0]
	if !r.Accepted || r.QueuedForAI || replay.TriggeredAI {
		t.Errorf("重放帧应 accepted=true 且不触 AI: queued=%v triggered=%v", r.QueuedForAI, replay.TriggeredAI)
	}
	if !IsDuplicateReason(r.Reason) {
		t.Errorf("重放 reason %q 不在服务端明确重复结论词表", r.Reason)
	}
	var n int64
	d.Model(&model.MessageHub{}).Where("msg_id = ?", evt).Count(&n)
	if n != 1 {
		t.Errorf("同 msg_id 库内行应仍 1 条，实际 %d", n)
	}

	const (
		evtF  = "cs06-evt-fail"
		convF = "cs06-conv-fail"
		custF = "cs06-openid-fail"
	)
	failCtx := ctx
	if err := capregistry.AuthorizeBridgeSubmission(failCtx, cg06Channel, failAccount, "text", time.Now()); err == nil {
		t.Fatal("出站授权负例必须保留其他账号的精确能力绑定")
	}
	cg06SeedAgentAndBinding(t, d, ctx, 6104, failAccount)
	llmCallsBeforeFailure := atomic.LoadInt32(&cg06LLMCalls)
	if _, err := p.IngestBatch(failCtx, []*model.MessageEvent{cg06Frame(evtF, convF, custF, failAccount, "物流多久到").ToEvent("ws")}); err != nil {
		t.Fatalf("失败负例入站失败: %v", err)
	}
	cg06WaitFor(t, "出站授权负例仍应触达模型", func() bool {
		return atomic.LoadInt32(&cg06LLMCalls) > llmCallsBeforeFailure
	})
	drain.Wait(t)
	if atomic.LoadInt32(&cg06LLMCalls) <= llmCallsBeforeFailure {
		t.Fatal("出站授权负例必须经过模型生成，不能在 AI 入口提前跳过")
	}
	d.Model(&model.MessageHub{}).Where("conversation_id = ? AND direction = ?", convF, "outbound").Count(&n)
	if n != 0 {
		t.Errorf("账号能力绑定冲突应零 outbox（E3 fail-closed），实际 %d 条", n)
	}
}

func TestCS06_PipelineCrossTenantNegative_TenantBIsolated(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	p, _, ingress, d, drain := cg06Setup(t, cg06Intent{})

	ctxA := tenant.WithTenantID(context.Background(), cg06TenantA)
	ctxB := tenant.WithTenantID(context.Background(), cg06TenantB)
	_ = cg06SeedCanonicalAccounts(t, d, cg06TenantA, cg06AccountA1)
	bID, err := strconv.ParseUint(cg06AccountB1, 10, 32)
	if err != nil || bID == 0 {
		t.Fatalf("CS06 B canonical 账号 ID 非法: %q", cg06AccountB1)
	}
	accountB := &model.ChannelAccount{
		TenantID: cg06TenantB, ID: uint(bID), GroupCode: channelgroup.LegacyChannelGroupCode(cg06Channel),
		Name: "cs06-account-b", IdentifyCode: "cs06-identify-602-b",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := d.WithContext(tenant.WithSystemScope(context.Background())).Create(accountB).Error; err != nil {
		t.Fatalf("灌 B canonical 账号失败: %v", err)
	}

	llmCallsBeforeIngress := atomic.LoadInt32(&cg06LLMCalls)
	if _, err := p.IngestBatch(ctxA, []*model.MessageEvent{cg06Frame("cs06-evt-a-xt", cg06ConvA, cg06CustA, cg06AccountA1, cg06Question).ToEvent("ws")}); err != nil {
		t.Fatalf("A 入站失败: %v", err)
	}
	if _, err := p.IngestBatch(ctxB, []*model.MessageEvent{cg06Frame("cs06-evt-b-xt", cg06ConvB, cg06CustB, cg06AccountB1, cg06Question).ToEvent("ws")}); err != nil {
		t.Fatalf("B 入站失败: %v", err)
	}
	var rowA, rowB model.MessageHub
	if err := d.WithContext(ctxA).Where("msg_id = ?", "cs06-evt-a-xt").First(&rowA).Error; err != nil {
		t.Fatalf("读 A 入站行失败: %v", err)
	}
	if err := d.WithContext(ctxB).Where("msg_id = ?", "cs06-evt-b-xt").First(&rowB).Error; err != nil {
		t.Fatalf("读 B 入站行失败: %v", err)
	}
	if rowA.TenantID != cg06TenantA || rowB.TenantID != cg06TenantB {
		t.Errorf("入站行 tenant_id 应各归其主: A=%d B=%d", rowA.TenantID, rowB.TenantID)
	}
	drain.Wait(t)
	if atomic.LoadInt32(&cg06LLMCalls) != llmCallsBeforeIngress {
		t.Fatal("未启用账号回复策略时不得执行模型")
	}
	for _, ctx := range []context.Context{ctxA, ctxB} {
		var generated int64
		if err := d.WithContext(ctx).Model(&model.MessageHub{}).Where("direction = ?", "outbound").Count(&generated).Error; err != nil {
			t.Fatalf("读取策略拒绝后的出站行失败: %v", err)
		}
		if generated != 0 {
			t.Fatalf("策略未启用时出站行应为零，实际 %d", generated)
		}
	}

	ctxA = localBridgeSubmitContext(t, ctxA, cg06Channel, cg06AccountA1)
	if err := service.DeliverBridgeOutbound(ctxA, cg06Channel, cg06AccountA1, cg06ConvA, "text", cg06Answer, "cs06-evt-a-xt-out"); err != nil {
		t.Fatalf("A 获准外发失败: %v", err)
	}
	requireBareBridgeOutboundUnclaimed(t, ctxA, p, ingress, cg06Channel, cg06AccountA1)
	msgID := seedClaimableHumanReply(t, ctxA, ingress, model.MessageHub{
		GroupCode: cg06Channel, AccountID: cg06AccountA1, ConversationID: cg06ConvA,
		ReceiverID: cg06CustA, Content: cg06Answer,
	})
	for _, accountID := range []string{cg06AccountB1, cg06AccountA1} {
		claimCtx := localBridgeSubmitContext(t, ctxB, cg06Channel, accountID)
		claimedB, err := p.ClaimOutbound(claimCtx, cg06Channel, accountID, 10)
		if err != nil || len(claimedB) != 0 {
			t.Fatalf("租户 B 使用账号 %s 不得认领租户 A 的回复，实际 %d 条，错误 %v", accountID, len(claimedB), err)
		}
	}
	claimedA, err := p.ClaimOutbound(ctxA, cg06Channel, cg06AccountA1, 10)
	if err != nil || len(claimedA) != 1 || claimedA[0].TenantID != cg06TenantA || claimedA[0].MsgID != msgID {
		t.Fatalf("租户 A 应仅认领自己的可信回复 %s，实际 %+v，错误 %v", msgID, claimedA, err)
	}
	item := deliveredOutboundClaim(t, claimedA[0])
	if err := ingress.CommitOutboundClaim(ctxA, cg06Channel, cg06AccountA1, item.BridgeOutboundClaim); err != nil {
		t.Fatalf("租户 A 提交认领失败，错误 %v", err)
	}
	items := []dto.BridgeOutboundAckItem{item}
	if _, err := ingress.AckOutboundClaims(ctxB, cg06Channel, cg06AccountA1, items); !errors.Is(err, service.ErrOutboundClaimInvalid) {
		t.Fatalf("租户 B 不得确认租户 A 的租约，实际错误 %v", err)
	}
	acked, err := ingress.AckOutboundClaims(ctxA, cg06Channel, cg06AccountA1, items)
	if err != nil || acked.AffectedCount != 1 || acked.AckedItemsCount != 1 {
		t.Fatalf("租户 A 应确认自己的唯一回复，实际 %+v，错误 %v", acked, err)
	}

	if err := service.DeliverBridgeOutbound(context.Background(), cg06Channel, cg06AccountA1, cg06ConvA, "text", "无租户上下文的消息", "cs06-evt-notenant"); err == nil {
		t.Fatal("无租户 ctx 的外发应被隔离守卫拒绝")
	}
	var outB int64
	if err := d.WithContext(ctxB).Model(&model.MessageHub{}).Where("direction = ?", "outbound").Count(&outB).Error; err != nil {
		t.Fatalf("查询租户 B 出站行失败，错误 %v", err)
	}
	if outB != 0 {
		t.Errorf("B 租户出站行应 0 条，实际 %d", outB)
	}
}

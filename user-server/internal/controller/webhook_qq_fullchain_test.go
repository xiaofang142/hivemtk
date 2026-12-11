package controller

// QQ 渠道全链路模拟测试（controller 包版本）：
// 复用生产 WebhookController.RegisterRoutes（含 extractHeaders 白名单取头），
// 修复 P0-1 后作为回归保护（service 包内测试无法 import controller——循环依赖）。

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/channelbot/qq"
	// QQ 出站走 bridge outbox：channelgw 的 init 会把 OutboundPath=bridge_outbox
	// 的能力集合装配给 service，缺这个 import 出站会被判「不支持该渠道」。
	_ "hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/featureflag"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// withLayer1FlagForQQ 开启 FF_LAYER1（controller 包内独立实现）
func withLayer1FlagForQQ(t *testing.T, val string) {
	t.Helper()
	prev, hadPrev := os.LookupEnv("FF_LAYER1")
	if val == "" {
		_ = os.Unsetenv("FF_LAYER1")
	} else {
		_ = os.Setenv("FF_LAYER1", val)
	}
	featureflag.DefaultManager().ReloadAll()
	t.Cleanup(func() {
		if hadPrev {
			_ = os.Setenv("FF_LAYER1", prev)
		} else {
			_ = os.Unsetenv("FF_LAYER1")
		}
		featureflag.DefaultManager().ReloadAll()
	})
}

type simSentMessage struct {
	GroupOpenID string
	UserOpenID  string
	Content     string
	MsgID       string // 被动回复关联的原消息 ID（空=主动消息）
	MsgSeq      int
	AuthHeader  string
	ReceivedAt  time.Time
}

// SimQQPlatform 内存模拟 QQ 开放平台
//
// 职责：
//  1. 持有 BotSecret，用真实 Ed25519 派生密钥为推送事件签名（模拟官方签名算法）
//  2. 记录机器人发出的消息（供协议字段断言）
//  3. PushGroupAtMessage 产出可投递的 webhook 请求（模拟群 @机器人 事件）
type SimQQPlatform struct {
	t            *testing.T
	Secret       string
	IdentifyCode string
	mu           sync.Mutex
	SentMsgs     []simSentMessage
	tokenServed  int
}

func NewSimQQPlatform(t *testing.T, secret string) *SimQQPlatform {
	return &SimQQPlatform{t: t, Secret: secret}
}

// sign 模拟官方签名：timestamp + body
func (s *SimQQPlatform) sign(timestamp string, body []byte) string {
	priv := qq.DerivePrivateKey(s.Secret)
	return hex.EncodeToString(ed25519.Sign(priv, append([]byte(timestamp), body...)))
}

// webhookHeaders 产出官方推送应带的请求头
func (s *SimQQPlatform) webhookHeaders(timestamp string, body []byte) map[string]string {
	return map[string]string{
		"Content-Type":          "application/json",
		"X-Signature-Ed25519":   s.sign(timestamp, body),
		"X-Signature-Timestamp": timestamp,
		"X-Bot-Appid":           "sim-appid",
		"User-Agent":            "QQBot-Callback",
	}
}

// GroupAtMessageBody 构造群 @机器人 事件 body
func (s *SimQQPlatform) GroupAtMessageBody(eventID, groupOpenID, memberOpenID, content string) []byte {
	d := map[string]any{
		"id":           eventID,
		"group_openid": groupOpenID,
		"content":      content,
		"author":       map[string]any{"member_openid": memberOpenID},
		"timestamp":    time.Now().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(map[string]any{
		"id": "evt-" + eventID,
		"op": 0,
		"t":  qq.EventGroupAtMessage,
		"s":  time.Now().UnixNano(),
		"d":  d,
	})
	return raw
}

// C2CAtMessageBody 构造单聊事件 body
func (s *SimQQPlatform) C2CAtMessageBody(eventID, userOpenID, content string) []byte {
	raw, _ := json.Marshal(map[string]any{
		"id": "evt-" + eventID,
		"op": 0,
		"t":  qq.EventC2CMessage,
		"d": map[string]any{
			"id":          eventID,
			"user_openid": userOpenID,
			"content":     content,
			"timestamp":   time.Now().Format(time.RFC3339),
		},
	})
	return raw
}

// Op13Body 构造回调地址验证 body
func (s *SimQQPlatform) Op13Body(plainToken string) []byte {
	raw, _ := json.Marshal(map[string]any{
		"op":          qq.CallbackOpVerify,
		"plain_token": plainToken,
		"event_ts":    fmt.Sprintf("%d", time.Now().Unix()),
	})
	return raw
}

// StartSimBotAPI 启动模拟机器人 API（/app/getAppAccessToken + /v2/groups|users/*/messages），
// 返回 base URL（供 qq.Client WithBaseURL 指向）。
func (s *SimQQPlatform) StartSimBotAPI() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/app/getAppAccessToken", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		s.tokenServed++
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "SIM-TOKEN-" + fmt.Sprint(s.tokenServed), "expires_in": "7200"})
	})
	mux.HandleFunc("/v2/groups/", func(w http.ResponseWriter, r *http.Request) {
		openid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v2/groups/"), "/messages")
		s.recordOutbound(r, func(m *simSentMessage) { m.GroupOpenID = openid })
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"msg_id": "sim-out-" + fmt.Sprint(time.Now().UnixNano())}})
	})
	mux.HandleFunc("/v2/users/", func(w http.ResponseWriter, r *http.Request) {
		openid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v2/users/"), "/messages")
		s.recordOutbound(r, func(m *simSentMessage) { m.UserOpenID = openid })
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"msg_id": "sim-out-" + fmt.Sprint(time.Now().UnixNano())}})
	})
	return httptest.NewServer(mux)
}

func (s *SimQQPlatform) recordOutbound(r *http.Request, fill func(*simSentMessage)) {
	var body struct {
		Content string `json:"content"`
		MsgID   string `json:"msg_id"`
		MsgSeq  int    `json:"msg_seq"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	m := simSentMessage{
		Content:    body.Content,
		MsgID:      body.MsgID,
		MsgSeq:     body.MsgSeq,
		AuthHeader: r.Header.Get("Authorization"),
		ReceivedAt: time.Now(),
	}
	fill(&m)
	s.mu.Lock()
	s.SentMsgs = append(s.SentMsgs, m)
	s.mu.Unlock()
}

func (s *SimQQPlatform) SentCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.SentMsgs)
}

func (s *SimQQPlatform) LastSent() simSentMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.SentMsgs) == 0 {
		return simSentMessage{}
	}
	return s.SentMsgs[len(s.SentMsgs)-1]
}

// PostWebhook 把事件投递到被测 gin 引擎（模拟官方 HTTP 推送行为）
func (s *SimQQPlatform) PostWebhook(engine *gin.Engine, accountID string, body []byte) (*httptest.ResponseRecorder, map[string]any) {
	s.t.Helper()
	ts := fmt.Sprintf("%d", time.Now().Unix())
	req := httptest.NewRequest(http.MethodPost, "/api/webhook/qq/"+accountID, bytes.NewReader(body))
	for k, v := range s.webhookHeaders(ts, body) {
		req.Header.Set(k, v)
	}
	req.Header.Set("X-Channel-Identify-Code", s.IdentifyCode)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	var resp map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	}
	return rec, resp
}

// ---------------------------------------------------------------------------
// 局部装配：真实 gin 入口 + 真实 webhook 服务 + FAQ 模拟 AI（免 router.Setup 全局副作用）
// ---------------------------------------------------------------------------

type qqFullchainEnv struct {
	db        *gorm.DB
	engine    *gin.Engine
	platform  *SimQQPlatform
	botAPI    *httptest.Server
	webhook   *service.WebhookService
	accountID string
	secret    string
}

// qqBridgeAuthorizerFixture 让 QQ 出站通过 bridge 能力授权。
//
// QQ 改走 bridge outbox 后，出站要过 authorizeBridgeReplySubmit 的精确能力格校验；
// 全链路用例关心的是「入站→判定→出站入队」这条链是否贯通，不是授权策略本身，
// 因此装配与其它桥接渠道用例相同的本地授权适配器（只放行已登记格）。
func qqBridgeAuthorizerFixture(t *testing.T) {
	t.Helper()
	prior := service.GlobalInboxIngressService()
	allow := func(context.Context, string, string, string, time.Time) error { return nil }
	service.SetGlobalInboxIngressService(service.NewInboxIngressService(allow))
	t.Cleanup(func() { service.SetGlobalInboxIngressService(prior) })
}

func setupQQFullchain(t *testing.T) *qqFullchainEnv {
	t.Helper()
	useWebhookCustomEdition(t)
	t.Setenv("CAPABILITY_PROOF_FAKE", "1")
	t.Setenv("CAPABILITY_PROOF_FAKE_PROVENANCE", "fake-verifier")
	// 禁用 AI 回复静默时段(23:00-7:00 延迟队列会拦截出站,干扰测试断言)
	t.Cleanup(service.DisableAIQuietHoursForTest(true)) // 异步回复完成前保留测试装配，结束时恢复。

	database := testutil.NewTestDB(t,
		&model.Channel{},
		&model.ChannelAccount{},
		&model.PlatformChannelAccount{},
		&model.QQAccount{},
		&model.MessageHub{},
		&model.DelayedOutboundReply{},
		&model.InboxConversation{},
		&model.WebhookEvent{},
		&model.IntegrationAccount{},
		&model.CustomerSession{},
		&model.SessionMessage{},
		&model.AgentStatus{},
		&model.AISuggestion{},
		&model.FAQEntry{},
		&model.SOPTemplate{},
		&model.Customer{},
		&model.AIAgent{},
		&model.ChannelAgentBinding{},
		&model.FeedbackRecordORM{},
		&model.ReplyMessageScope{},
		&model.ChannelRouteRule{},
		&model.ReplyMessageReceipt{},
		&model.CapabilitySourceBinding{},
		&model.CapabilityEvidence{},
		&model.MerchantConnection{},
		&model.ReplyMessageBatch{},
	)
	qqBridgeAuthorizerFixture(t)
	// orchestrator 内部 repositories 在构造时捕获全局 DB（_db.GetDB()），
	// 必须先 SetTestDB 再 NewSmartCSOrchestrator / NewWebhookService。
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })

	secret := "sim-qq-bot-secret"
	platform := NewSimQQPlatform(t, secret)
	botAPI := platform.StartSimBotAPI()
	t.Cleanup(botAPI.Close)
	// 出站模拟：QQIntegrationService 经 channelbot.qq_api_base_url 指向模拟平台
	// （QQ_API_BASE_URL env 已退役 B13，测试走装配口）
	t.Cleanup(service.QQAPIBaseURLOverrideForTest(botAPI.URL))

	// 种子 QQ 账号（webhook 验签 secret = 模拟平台 BotSecret）
	acc := &model.QQAccount{
		AccountName: "全链路模拟号", AppID: "sim-appid", AppSecret: "sim-app-secret",
		WebhookSecret: secret, Status: 1, AIAgentEnabled: true,
	}
	if err := database.Create(acc).Error; err != nil {
		t.Fatalf("seed qq account: %v", err)
	}
	definition, found := capregistry.FindCellDefinition("qq", "CN", "message.text.send", capregistry.ModeBridge)
	if !found {
		t.Fatalf("qq bridge cell definition not found")
	}
	expires := time.Now().Add(time.Hour)
	conn := &model.MerchantConnection{
		TenantID: tenant.DefaultTenantID, Provider: "qq", ShopID: "qq-fullchain-shop",
		Version: 1, CredentialVersion: 1, ConsentVersion: 1, CredentialContract: "qq-bot-api-v1",
		Scopes: definition.RequiredScopes, ExpiresAt: &expires,
	}
	if err := database.Create(conn).Error; err != nil {
		t.Fatalf("seed merchant connection: %v", err)
	}
	capBinding := &model.CapabilitySourceBinding{
		TenantID: tenant.DefaultTenantID, Source: "bridge", Product: "qq",
		ResourceID: strconv.FormatUint(uint64(acc.ID), 10), ShopID: conn.ShopID, Region: "CN",
		ConnectionID: conn.ID, ConsentVersion: 1,
	}
	if err := database.Create(capBinding).Error; err != nil {
		t.Fatalf("seed capability binding: %v", err)
	}
	evidence := &model.CapabilityEvidence{
		TenantID: tenant.DefaultTenantID, ShopID: conn.ShopID, Product: "qq", Region: "CN",
		Action: "message.text.send", Carrier: capregistry.ModeBridge, ConnectionID: conn.ID,
		ConnectionVersion: 1, CredentialVersion: 1, ConsentVersion: 1,
		ContractVersion: definition.ContractVersion, DocumentationVersion: definition.DocumentationVersion,
		Scopes: definition.RequiredScopes, ExpiresAt: expires,
		Documentation: true, Implementation: true, Provenance: "fake-verifier",
		RuntimeProofRef: "qq-fullchain-fake-proof", Simulated: false,
	}
	if err := database.Create(evidence).Error; err != nil {
		t.Fatalf("seed capability evidence: %v", err)
	}
	if err := database.Model(evidence).UpdateColumn("simulated", false).Error; err != nil {
		t.Fatalf("force evidence simulated false: %v", err)
	}
	identity := seedWebhookIdentifyAccount(t, database, "qq", acc.ID)
	platform.IdentifyCode = identity.IdentifyCode

	// SOP 模板模拟 AI：LayerRouter SOP 分支 SkipLLM（无需 LLM 的官方零依赖旁路）。
	// 触发条件：AgentID>0 + Intent(价格咨询) + 高置信 SOP 模板 → 模板渲染即回复。
	// 前置：seed AI 智能体 + 渠道绑定（loadAgentForChannel → req.AgentID）。
	enabled := true
	agent := model.AIAgent{
		AgentCode: "sim_agent", Name: "模拟销售智能体", AgentType: "sales",
		Persona: "你是 QQ 群里的销售助手", Status: 1,
	}
	if err := database.Create(&agent).Error; err != nil {
		t.Fatalf("seed ai agent: %v", err)
	}
	policyContext := edition.WithContext(tenant.WithTenantID(context.Background(), acc.TenantID), edition.TypeCustom)
	canonicalAccount, err := repository.NewPlatformChannelAccountRepositoryWithDB(database).
		Resolve(policyContext, "qq", fmt.Sprintf("%d", acc.ID))
	if err != nil || canonicalAccount == nil {
		t.Fatalf("resolve canonical qq account: account=%v err=%v", canonicalAccount, err)
	}
	policyUpdate := database.WithContext(policyContext).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ? AND status = ?", acc.TenantID, canonicalAccount.ID, 1).
		Updates(map[string]any{"auto_reply_agent_id": agent.ID, "group_reply_enabled": true, "private_reply_enabled": true, "group_reply_message_threshold": 1, "private_reply_message_threshold": 1})
	if policyUpdate.Error != nil || policyUpdate.RowsAffected != 1 {
		t.Fatalf("enable canonical qq replies: rows=%d err=%v", policyUpdate.RowsAffected, policyUpdate.Error)
	}
	for _, isGroup := range []bool{false, true} {
		decision, err := service.NewAccountMessageGate().Decide(tenant.WithTenantID(context.Background(), identity.TenantID), service.AccountMessageScope{
			Namespace: service.AccountNamespacePlatform, Platform: "qq", AccountID: fmt.Sprint(acc.ID), CanonicalAccountID: identity.ID, IsGroup: isGroup,
		}, service.AccountMessageReply)
		if err != nil || !decision.Enabled || decision.AgentID != agent.ID {
			t.Fatalf("QQ reply policy fixture: group=%t decision=%+v err=%v", isGroup, decision, err)
		}
	}
	binding := model.ChannelAgentBinding{
		ChannelType: "qq", AccountID: fmt.Sprintf("%d", acc.ID), AgentID: agent.ID,
		IsPrimary: boolPtr(true), Enabled: boolPtr(true),
	}
	if err := database.Create(&binding).Error; err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	agentID := agent.ID
	sopTpl := model.SOPTemplate{
		Name: "价格咨询模拟", Intent: service.IntentPriceInquiry, Stage: "",
		Template:   "我们的旗舰套餐是 999 元/月，企业版可议价。",
		Confidence: 0.9, AgentID: &agentID, Enabled: &enabled,
	}
	if err := database.Create(&sopTpl).Error; err != nil {
		t.Fatalf("seed sop: %v", err)
	}

	// 引擎装配：dispatcher=nil（SOP 命中即回，不触 LLM）；intent=nil 走 fallback(unknown)
	// → SOP 分支要求 Intent != unknown，故注入规则意图识别 mock。
	engine := service.NewSalesEngine(nil, &simIntentRecognizer{}, nil, nil, nil, nil, nil)
	withLayer1FlagForQQ(t, "1")
	lr := service.NewLayerRouter(nil, repository.NewSOPTemplateRepository(database), nil, nil, service.NewSOPTemplateService())
	engine.SetLayerRouter(context.Background(), lr)
	orch := service.NewSmartCSOrchestrator(engine, service.DefaultOrchestratorConfig(), nil)
	// 群回复硬门要求 audience 已验证的不可变上下文快照；注入与生产同构的
	// 消息历史读取器，否则群消息会以 group_context_unverified 静默放弃。
	orch.SetContextBuilder(service.NewConversationContextBuilder(
		service.NewMessageHistoryReader(
			repository.NewMessageHubRepositoryWithDB(database),
			repository.NewSessionMessageRepositoryWithDB(database),
		),
	))

	// webhook 服务 + AI 注入
	// 生产装配（router.go:348,466-467）：bridgeIngressSvc 是独立 ingress，
	// 其 aiTrigger = webhookSvc（AITrigger 接口），webhookSvc.ingressSvc = bridgeIngressSvc。
	// 测试复刻该接线：入站消息 → dispatchQQ → webhookSvc.ingressSvc(=bridge ingress)
	// → persist → triggerAIForEvent → aiTrigger(=webhookSvc).TriggerInboundAI → AI。
	webhookSvc := service.NewWebhookService()
	bridgeIngress := service.NewInboxIngressService()
	bridgeIngress.SetAITrigger(webhookSvc)
	bridgeIngress.SetInboxService(service.NewInboxService())
	webhookSvc.SetIngressSvc(bridgeIngress)
	webhookSvc.SetSalesEngine(context.Background(), engine)
	webhookSvc.SetSmartOrchestrator(context.Background(), orch)
	// 渠道绑定智能体：与生产装配同口径，显式注入测试 DB
	webhookSvc.SetAgentBindingService(context.Background(), service.NewChannelAgentBindingServiceWithRepos(
		repository.NewChannelAgentBindingRepositoryWithDB(database),
		repository.NewAIAgentRepositoryWithDB(database),
		service.NewAIAgentServiceWithRepo(repository.NewAIAgentRepositoryWithDB(database)),
	))

	// 真 gin 入口：复用生产 WebhookController.RegisterRoutes（含 extractHeaders 白名单、
	// Op13 短路、响应码映射），确保 controller 层取头逻辑被真实覆盖（P0-1 回归保护）。
	gin.SetMode(gin.TestMode)
	g := gin.New()
	ctrl := NewWebhookController(webhookSvc)
	ctrl.RegisterRoutes(g)

	return &qqFullchainEnv{
		db: database, engine: g, platform: platform, botAPI: botAPI,
		webhook: webhookSvc, accountID: fmt.Sprintf("%d", acc.ID), secret: secret,
	}
}

// simIntentRecognizer 意图识别模拟信号：把含"价格"的消息识别为价格咨询，
// 其余为 greeting（保证 SOP 分支 Intent != unknown 可命中）。
type simIntentRecognizer struct{}

func (m *simIntentRecognizer) Recognize(_ context.Context, _, _, text string) (*dto.RecognizeResult, error) {
	if strings.Contains(text, "价格") {
		return &dto.RecognizeResult{IntentType: service.IntentPriceInquiry, Confidence: 0.9, Method: "sim"}, nil
	}
	return &dto.RecognizeResult{IntentType: service.IntentGreeting, Confidence: 0.6, Method: "sim"}, nil
}

// waitCond 轮询等待异步条件（AI 出站是异步 goroutine）
func waitCond(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout waiting: %s", msg)
}

// ---------------------------------------------------------------------------
// 用例 1：正向全链路 — 群 @机器人 → 识别码绑定 → 中台 → AI(FAQ SkipLLM) → 出站到模拟平台
// ---------------------------------------------------------------------------

func TestQQFullchain_GroupAtMessage_SignToReply(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	body := env.platform.GroupAtMessageBody("m-full-1", "G0SIMGRP", "M0USER1", "价格是多少")
	rec, resp := env.platform.PostWebhook(env.engine, env.accountID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook HTTP status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if resp["accepted"] != true {
		t.Fatalf("expected accepted=true, got %v", resp)
	}

	// 1) message_hub 落库（幂等键 = qq_evt_evt-m-full-1：协议层 qq_evt_ + 平台事件 id evt-m-full-1）
	var hub model.MessageHub
	waitCond(t, 10*time.Second, func() bool {
		return env.db.Where("platform = ? AND msg_id = ?", "qq", "qq_evt_evt-m-full-1").First(&hub).Error == nil
	}, "message_hub should persist qq inbound message")
	if !hub.IsGroup || hub.GroupID != "G0SIMGRP" || hub.SenderID != "M0USER1" {
		t.Errorf("hub fields mismatch: %+v", hub)
	}

	// 2) inbox 会话建立
	var convCount int64
	env.db.Model(&model.InboxConversation{}).Where("platform = ?", "qq").Count(&convCount)
	if convCount != 1 {
		t.Errorf("expected 1 qq inbox conversation, got %d", convCount)
	}

	// 3) AI 异步处理 → FAQ SkipLLM 回复 → 出站写入 outbound 行（SageX/伴生按 outbox 轮询取走）
	waitCond(t, 30*time.Second, func() bool {
		var n int64
		env.db.Model(&model.MessageHub{}).Where("platform = ? AND direction = ?", "qq", "outbound").Count(&n)
		return n > 0
	}, "outbound reply should enqueue for bridge poller")
	// 4) 出站回复落 message_hub
	var outHub model.MessageHub
	waitCond(t, 10*time.Second, func() bool {
		return env.db.Where("platform = ? AND direction = ?", "qq", "outbound").First(&outHub).Error == nil
	}, "outbound reply should persist to message_hub")
}

// ---------------------------------------------------------------------------
// 用例 2：单聊全链路
// ---------------------------------------------------------------------------

func TestQQFullchain_C2CMessage_Reply(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	body := env.platform.C2CAtMessageBody("m-c2c-1", "C0SIMUSER", "价格是多少")
	rec, resp := env.platform.PostWebhook(env.engine, env.accountID, body)
	if rec.Code != http.StatusOK || resp["accepted"] != true {
		t.Fatalf("webhook rejected: status=%d body=%s", rec.Code, rec.Body.String())
	}

	waitCond(t, 30*time.Second, func() bool {
		var n int64
		env.db.Model(&model.MessageHub{}).Where("platform = ? AND direction = ?", "qq", "outbound").Count(&n)
		return n > 0
	}, "c2c reply should enqueue for bridge poller")

	var hub model.MessageHub
	if err := env.db.Where("platform = ? AND msg_id = ?", "qq", "qq_evt_evt-m-c2c-1").First(&hub).Error; err != nil {
		t.Fatalf("c2c hub row: %v", err)
	}
	if hub.IsGroup {
		t.Error("c2c message should not be group")
	}
}

// ---------------------------------------------------------------------------
// 用例 3：识别码缺失/未知/错账号即拒绝，provider 签名不能替代身份
// ---------------------------------------------------------------------------

func TestQQFullchain_IdentifyCodeRejected(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	body := env.platform.GroupAtMessageBody("m-bad-1", "G0X", "M0X", "价格是多少")

	cases := []struct {
		name    string
		account string
		code    string
		status  int
	}{
		{"missing", env.accountID, "", http.StatusUnauthorized},
		{"unknown", env.accountID, "cid_unknown", http.StatusNotFound},
		{"wrong_account", "999999", env.platform.IdentifyCode, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := fmt.Sprintf("%d", time.Now().Unix())
			req := httptest.NewRequest(http.MethodPost, "/api/webhook/qq/"+tc.account, bytes.NewReader(body))
			for k, v := range env.platform.webhookHeaders(ts, body) {
				req.Header.Set(k, v)
			}
			req.Header.Set("X-Channel-Identify-Code", tc.code)
			rec := httptest.NewRecorder()
			env.engine.ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"accepted":false`) {
				t.Fatalf("expected %d, got %d body=%s", tc.status, rec.Code, rec.Body.String())
			}
			assertWebhookStoresEmpty(t, env.db)
			if env.platform.SentCount() != 0 {
				t.Fatalf("身份拒绝不得触发 AI 回复，got %d", env.platform.SentCount())
			}
		})
	}
}

func TestQQFullchain_IdentifyCodeAcceptsWithoutProviderSignature(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())
	if err := env.db.Model(&model.QQAccount{}).Where("id = ?", env.accountID).Update("ai_agent_enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	for i, headers := range []map[string]string{
		nil,
		{"X-Signature-Ed25519": "invalid", "X-Signature-Timestamp": "1"},
		{"X-Signature-Ed25519": "zz-not-hex"},
	} {
		body := env.platform.C2CAtMessageBody(fmt.Sprintf("m-unsigned-%d", i), "C0UNSIGNED", fmt.Sprintf("unsigned-%d", i))
		req := httptest.NewRequest(http.MethodPost, "/api/webhook/qq/"+env.accountID, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Channel-Identify-Code", env.platform.IdentifyCode)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		env.engine.ServeHTTP(rec, req)
		eventID := assertWebhookAccepted(t, rec)
		waitWebhookEventProcessed(t, env.db, eventID)
	}
	var hubCount int64
	if err := env.db.Model(&model.MessageHub{}).Where("platform = ? AND direction = ?", "qq", "inbound").Count(&hubCount).Error; err != nil {
		t.Fatal(err)
	}
	if hubCount != 3 {
		t.Fatalf("有效身份的三条消息应落库，实际 %d 条", hubCount)
	}
}

// ---------------------------------------------------------------------------
// 用例 4：重放幂等 — 同一事件二次推送不重复落库、不重复回复
// ---------------------------------------------------------------------------

func TestQQFullchain_ReplayIdempotent(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	body := env.platform.GroupAtMessageBody("m-replay-1", "G0RP", "M0RP", "价格是多少")
	rec1, _ := env.platform.PostWebhook(env.engine, env.accountID, body)
	rec2, _ := env.platform.PostWebhook(env.engine, env.accountID, body)
	if rec1.Code != http.StatusOK || rec2.Code != http.StatusOK {
		t.Fatalf("both pushes should HTTP 200, got %d %d", rec1.Code, rec2.Code)
	}
	{
		var resp map[string]any
		_ = json.Unmarshal(rec2.Body.Bytes(), &resp)
		if resp["duplicate"] != true {
			t.Errorf("second push should be marked duplicate, got %v (body=%s)", resp["duplicate"], rec2.Body.String())
		}
	}

	outboundCount := func() int64 {
		var n int64
		env.db.Model(&model.MessageHub{}).Where("platform = ? AND direction = ?", "qq", "outbound").Count(&n)
		return n
	}
	waitCond(t, 30*time.Second, func() bool { return outboundCount() > 0 }, "first push should reply")
	time.Sleep(500 * time.Millisecond) // 给可能的重复回复留窗口
	var hubCount int64
	env.db.Model(&model.MessageHub{}).Where("platform = ? AND direction = ?", "qq", "inbound").Count(&hubCount)
	if hubCount != 1 {
		t.Errorf("replay must not duplicate inbound, got %d", hubCount)
	}
	if got := outboundCount(); got != 1 {
		t.Errorf("replay must not duplicate AI reply, got %d outbound", got)
	}
}

// ---------------------------------------------------------------------------
// 用例 5：Op13 回调地址验证 — 签名可回验
// ---------------------------------------------------------------------------

func TestQQFullchain_Op13Challenge(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	body := env.platform.Op13Body("sim-plain-token")
	for _, tc := range []struct {
		account, code string
		status        int
	}{
		{env.accountID, "", http.StatusUnauthorized},
		{env.accountID, "cid_unknown", http.StatusNotFound},
		{"999999", env.platform.IdentifyCode, http.StatusNotFound},
	} {
		rec := postWebhookHeaders(t, env.engine, "/api/webhook/qq/"+tc.account, body,
			map[string]string{"X-Channel-Identify-Code": tc.code})
		if rec.Code != tc.status || strings.Contains(rec.Body.String(), "sim-plain-token") || strings.Contains(rec.Body.String(), `"signature"`) {
			t.Fatalf("op13 身份失败不得回 token 或签名，got %d %s", rec.Code, rec.Body.String())
		}
		assertWebhookStoresEmpty(t, env.db)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/webhook/qq/"+env.accountID, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", env.platform.IdentifyCode)
	rec := httptest.NewRecorder()
	env.engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("op13 should 200, got %d", rec.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("op13 response json: %v", err)
	}
	if resp["plain_token"] != "sim-plain-token" {
		t.Errorf("plain_token mismatch: %v", resp["plain_token"])
	}
	sig, _ := resp["signature"].(string)
	if len(sig) != 128 {
		t.Fatalf("signature hex len = %d, want 128", len(sig))
	}
	// 回验：用模拟平台的派生公钥验证
	pub := qq.DerivePrivateKey(env.secret).Public().(ed25519.PublicKey)
	raw, _ := hex.DecodeString(sig)
	eventTS := ""
	_ = json.Unmarshal(body, &map[string]any{})
	var op13 struct {
		EventTS string `json:"event_ts"`
	}
	_ = json.Unmarshal(body, &op13)
	eventTS = op13.EventTS
	if !ed25519.Verify(pub, []byte(eventTS+"sim-plain-token"), raw) {
		t.Error("op13 signature should verify against derived public key")
	}
	assertWebhookStoresEmpty(t, env.db)
}

// ---------------------------------------------------------------------------
// 用例 6：msg_seq 递增 — 同一 msg_id 多次被动回复 seq 单调
// ---------------------------------------------------------------------------

func TestQQFullchain_MsgSeqMonotonic(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	integration := service.NewQQIntegrationService()
	if seq := integration.NextMsgSeq("seq-msg"); seq != 1 {
		t.Errorf("first seq = %d", seq)
	}
	if seq := integration.NextMsgSeq("seq-msg"); seq != 2 {
		t.Errorf("second seq = %d", seq)
	}
	if seq := integration.NextMsgSeq("seq-msg-2"); seq != 1 {
		t.Errorf("new msg seq = %d", seq)
	}
}

// ---------------------------------------------------------------------------
// 用例 7：AI 开关关闭 — 消息落库但不触发 AI、不出站
// ---------------------------------------------------------------------------

func TestQQFullchain_AIDisabled_NoOutbound(t *testing.T) {
	env := setupQQFullchain(t)
	defer env.webhook.Stop(context.Background())

	// 关闭 AI 开关
	env.db.Model(&model.QQAccount{}).Where("id = ?", env.accountID).Update("ai_agent_enabled", false)

	body := env.platform.GroupAtMessageBody("m-noai-1", "G0NOAI", "M0NOAI", "价格是多少")
	rec, resp := env.platform.PostWebhook(env.engine, env.accountID, body)
	if rec.Code != http.StatusOK || resp["accepted"] != true {
		t.Fatalf("webhook should still accept, got %d", rec.Code)
	}

	var hub model.MessageHub
	waitCond(t, 10*time.Second, func() bool {
		return env.db.Where("platform = ? AND msg_id = ?", "qq", "qq_evt_evt-m-noai-1").First(&hub).Error == nil
	}, "message should persist even with AI disabled")

	time.Sleep(1 * time.Second)
	if env.platform.SentCount() != 0 {
		t.Errorf("AI disabled should not produce outbound, got %d", env.platform.SentCount())
	}
	var outCount int64
	env.db.Model(&model.MessageHub{}).Where("platform = ? AND direction = ?", "qq", "outbound").Count(&outCount)
	if outCount != 0 {
		t.Errorf("AI disabled should not persist outbound, got %d", outCount)
	}
}

// ---------------------------------------------------------------------------
// 用例 8：中台白名单 — "qq" 必须是合法平台（白名单接线的回归守卫）
// ---------------------------------------------------------------------------

func TestQQFullchain_PlatformWhitelist(t *testing.T) {
	if !service.ValidPlatform("qq") {
		t.Fatal("qq should be a valid platform in messageHubPlatforms")
	}
	if service.NormalizeChannelType("qq") != string(model.ChannelTypeQQ) {
		t.Errorf("NormalizeChannelType(qq) = %q", service.NormalizeChannelType("qq"))
	}
	_ = featureflag.Get("layer1") // 引用防 import 裁剪
}

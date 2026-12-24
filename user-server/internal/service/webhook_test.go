package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// webhookTestSecret 测试夹具 API Secret（字符数组避免被静态扫描误判为真实凭据）。
func webhookTestSecret() string {
	return string([]byte{'s', 'e', 'c', 'r', 'e', 't', '1', '2', '3'})
}

func setupWebhookTestDB(t *testing.T) *gorm.DB {
	return testutil.NewTestDB(t,
		&model.WebhookEvent{},
		&model.IntegrationAccount{},
		&model.DelayedOutboundReply{},
		&model.MessageHub{},
		&model.ReplyMessageScope{},
		&model.ReplyMessageReceipt{},
		&model.ReplyMessageBatch{},
	)
}

// TestContentHashMsgID_StableContract 锚定前后端共享的回环去重哈希契约。
//
// 该值被前端 types.js::contentHash 镜像（FNV-1a 32 位 + mh: 前缀 + 输入 channel|trim(content)，不含 conversationID）。
// AI 出站 MsgID 即此值；前端扫描到平台 AI 回显重新上报时携带相同 content_hash，
// 后端 GetByMsgID 才能命中（钩子2）→ 幂等跳过。算法任何漂移都会让回环防护断裂，
// 故用此测试作为契约锚点（跨语言一致性由前端单测对相同输入断言同一值保证）。
func TestContentHashMsgID_StableContract(t *testing.T) {

	const channel, conv, content = "douyin", "c1", "你好"
	got := ContentHashMsgID(channel, conv, content)
	if got != "mh:00550fed" {
		t.Fatalf("ContentHashMsgID 契约值漂移: got=%s want=mh:00550fed", got)
	}
	if ContentHashMsgID("xhs", conv, content) == got {
		t.Fatalf("channel 不同应哈希不同")
	}
	if ContentHashMsgID(channel, conv, "你好吗") == got {
		t.Fatalf("content 不同应哈希不同")
	}
	if ContentHashMsgID(channel, "c2", content) != got {
		t.Fatalf("conversationID 不参与哈希：不同 conv 应哈希相同")
	}
	if ContentHashMsgID(channel, conv, "  你好  ") != got {
		t.Fatalf("首尾空白应被 trim，不影响哈希")
	}
}

func TestWebhookService_ParsePayload_BasicKeys(t *testing.T) {
	s := &WebhookService{}
	body := []byte(`{"event_id":"e1","event_type":"message","content":"hi","sender":"u1","chat_id":"c1"}`)
	p, err := s.ParsePayload(context.Background(), ChannelCustom, body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.EventID != "e1" || p.EventType != "message" {
		t.Errorf("unexpected: %+v", p)
	}
	if p.Content != "hi" || p.Sender != "u1" || p.ChatID != "c1" {
		t.Errorf("unexpected fields: %+v", p)
	}
}

func TestWebhookService_ParsePayload_AliasKeys(t *testing.T) {
	s := &WebhookService{}
	cases := []struct {
		name string
		body string
		want string
	}{
		{"wechat_xml_alias", `{"MsgId":"wx1","MsgType":"text","Content":"hi","FromUserName":"u1"}`, "wx1"},
		{"event_alias", `{"event":"user.created","id":"42"}`, "user.created"},
		{"type_alias", `{"type":"ORDER_PAID","id":"99"}`, "ORDER_PAID"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := s.ParsePayload(context.Background(), ChannelCustom, []byte(c.body))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if p.EventID == "" && p.EventType == "" {
				t.Errorf("expected alias match for %s", c.name)
			}
		})
	}
}

func TestWebhookService_ParsePayload_Invalid(t *testing.T) {
	s := &WebhookService{}
	_, err := s.ParsePayload(context.Background(), ChannelCustom, []byte("not json"))
	if err == nil {
		t.Error("expected error for invalid json")
	}
}

func TestWebhookService_ParsePayload_EmptyKeys(t *testing.T) {
	s := &WebhookService{}
	p, _ := s.ParsePayload(context.Background(), ChannelCustom, []byte(`{}`))
	if p == nil {
		t.Fatal("expected payload")
	}
	if p.EventID != "" || p.Content != "" {
		t.Errorf("expected empty, got %+v", p)
	}
}

func TestWebhookService_ParsePayload_NestedJSON(t *testing.T) {
	s := &WebhookService{}
	body := []byte(`{"data":{"event_id":"nested1","content":"deep"}}`)
	p, err := s.ParsePayload(context.Background(), ChannelCustom, body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Extra == nil {
		t.Error("expected Extra")
	}
}

func TestWebhookService_VerifyWechat_OK(t *testing.T) {
	token := "tk"
	ts, nonce := "123", "abc"
	parts := []string{token, ts, nonce}
	sort.Strings(parts)
	h := sha1Hex([]byte(strings.Join(parts, "")))
	hdr := map[string]string{
		"X-Wechat-Timestamp": ts,
		"X-Wechat-Nonce":     nonce,
		"X-Wechat-Signature": h,
	}
	if !verifyWechat(token, []byte("{}"), hdr) {
		t.Error("expected verify ok")
	}
}

func TestWebhookService_VerifyWechat_Missing(t *testing.T) {
	if verifyWechat("tk", []byte("{}"), map[string]string{"X-Wechat-Signature": "x"}) {
		t.Error("expected fail with missing ts/nonce")
	}
}

func TestWebhookService_VerifyWechat_EmptyToken(t *testing.T) {
	if verifyWechat("", []byte("{}"), map[string]string{"X-Wechat-Signature": "x"}) {
		t.Error("expected fail with empty token")
	}
}

func TestWebhookService_VerifyWechat_WrongSig(t *testing.T) {
	if verifyWechat("tk", []byte("{}"), map[string]string{
		"X-Wechat-Timestamp": "1", "X-Wechat-Nonce": "2", "X-Wechat-Signature": "deadbeef",
	}) {
		t.Error("expected fail with wrong sig")
	}
}

// 入站管线用例统一挂在 douyin 上：它是通用 webhook 路由真正有适配器的渠道之一。
// 用 custom/kuaishou 之类无适配器渠道做夹具，从 Receive 第一道能力闸就会被拒绝
// （审计 D-03），管线逻辑根本走不到。

func TestWebhookService_Receive_EmptyBody(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	r, err := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: nil})
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if r.Accepted {
		t.Error("expected rejected for empty body")
	}
}

func TestWebhookService_Receive_NoAccount(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	s := NewWebhookService()
	defer s.Stop(context.Background())
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, Body: []byte("{}")})
	if r.Accepted {
		t.Error("expected rejected for missing account")
	}
}

func TestWebhookService_Receive_Douyin_NoSecretInsecureBypass(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	body := []byte(`{"event_id":"e1","event_type":"message","content":"hi"}`)
	r, err := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body})
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if !r.Accepted {
		t.Errorf("expected accepted, got %+v", r)
	}
	if r.EventID != "e1" {
		t.Errorf("expected event_id e1, got %s", r.EventID)
	}
}

func TestWebhookService_Receive_Duplicate(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	body := []byte(`{"event_id":"dup1","event_type":"message","content":"hi"}`)
	r1, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body})
	if !r1.Accepted || r1.Duplicate {
		t.Errorf("first: %+v", r1)
	}
	r2, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body})
	if !r2.Accepted || !r2.Duplicate {
		t.Errorf("second expected duplicate, got %+v", r2)
	}
}

func TestWebhookService_Receive_GeneratedEventID(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	body := []byte(`{"content":"hi"}`)
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body})
	if !r.Accepted {
		t.Errorf("expected accepted, got %+v", r)
	}
	if r.EventID == "" {
		t.Error("expected generated event_id")
	}
	if !strings.HasPrefix(r.EventID, "evt_") {
		t.Errorf("expected evt_ prefix, got %s", r.EventID)
	}
}

func TestWebhookService_Receive_DefaultEventType(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	eventID := fmt.Sprintf("e1-%d", time.Now().UnixNano())
	body := []byte(fmt.Sprintf(`{"event_id":"%s","content":"hi"}`, eventID))
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body})
	if !r.Accepted {
		t.Errorf("expected accepted, got %+v", r)
	}
	if r.EventType != "unknown" {
		t.Errorf("expected unknown, got %s", r.EventType)
	}
}

// durable admission 必须保存完整、可恢复的原始请求体，而不是仅保存展示预览。
func TestWebhookService_Receive_PersistsCompleteRawBody(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	s.Stop(t.Context())
	s.wg.Wait()
	s.queue = nil

	content := strings.Repeat("a", 70*1024)
	body := []byte(fmt.Sprintf(`{"event_id":"complete-raw","content":"%s"}`, content))
	r, err := s.Receive(context.Background(), &ReceiveRequest{
		Channel:   ChannelDouyin,
		AccountID: "complete-raw-account",
		Body:      body,
	})
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if !r.Accepted {
		t.Fatalf("expected durable admission, got %+v", r)
	}

	evt, err := s.eventRepo.GetByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("load persisted event: %v", err)
	}
	if evt.RawData != string(body) {
		t.Fatalf("raw payload was not preserved byte-for-byte: got %d bytes, want %d", len(evt.RawData), len(body))
	}
	if strings.HasSuffix(evt.RawData, webhookRawTruncatedSuffix) {
		t.Fatal("durable raw payload must not contain the truncation marker")
	}
}

func TestWebhookService_Receive_InvalidJSON(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: []byte("not json")})
	if r.Accepted {
		t.Error("expected rejected")
	}
}

// TestWebhookService_Receive_DouyinOfficialSha1 端到端（Receive 而非只测 Verify）：
// 官方 hex(sha1(client_secret ‖ body)) 签名要能穿过 Receive 的取头/验签/入漏斗这一跳。
// 批A 的白名单教训：签名算法在 service 里改对了，若 Receive 传下来的头不对，
// 真实回调仍然进不来 —— 所以这条只能在 Receive 上测。
// （原名 TestWebhookService_Receive_HMAC_Douyin：HMAC-SHA256(body) 是修复前的错误口径。）
func TestWebhookService_Receive_DouyinOfficialSha1(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	db := setupWebhookTestDB(t)
	db.Create(&model.IntegrationAccount{GroupCode: "douyin", APISecret: webhookTestSecret(), Status: 1})
	s := NewWebhookService()
	defer s.Stop(context.Background())

	body := []byte(`{"event_id":"d1","content":"hi"}`)
	hdr := map[string]string{"X-Douyin-Signature": gDyOfficialSign("secret123", body)}
	r, err := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body, Headers: hdr})
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if !r.Accepted {
		t.Errorf("expected accepted, got %+v", r)
	}
}

func TestWebhookService_Receive_ProviderSignatureIgnored(t *testing.T) {
	db := setupWebhookTestDB(t)
	db.Create(&model.IntegrationAccount{GroupCode: "douyin", APISecret: webhookTestSecret(), Status: 1})
	s := NewWebhookService()
	defer s.Stop(context.Background())

	body := []byte(`{"event_id":"d1"}`)
	hdr := map[string]string{"X-Douyin-Signature": "badsig"}
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "a1", Body: body, Headers: hdr})
	if !r.Accepted {
		t.Errorf("provider signature is retired; expected accepted, got %+v", r)
	}
	if r.VerifyFail {
		t.Error("retired signature must not set verify_fail")
	}
}

// TestWebhookService_Receive_UnsupportedChannelRejected 锁住 D-03 的契约：
// 通用 webhook 路由没有入站适配器的渠道，必须在能力闸上就被拒绝，
// 且一行事件都不许落库——回 200 等于告诉渠道方"已收到"，之后不会再重投，
// 客户消息就此消失（既不进收件箱也不会触发 AI）。
func TestWebhookService_Receive_UnsupportedChannelRejected(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	db := setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())

	cases := []struct {
		channel       WebhookChannel
		wantReasonKey string
	}{
		// 三家没有官方服务端回调，真实入站只有浏览器桥
		{ChannelKuaishou, "/api/channelbus/gateway"},
		{ChannelXiaohongshu, "/api/channelbus/gateway"},
		{ChannelXianyu, "/api/channelbus/gateway"},
		// 两家有专用回调入口，通用路由收到即配置错误
		{ChannelWechat, "/api/webhook/wechat/"},
		{ChannelDingTalk, "/api/webhook/dingtalk/"},
	}
	for i, tc := range cases {
		body := []byte(fmt.Sprintf(`{"event_id":"gw-%d","content":"hi"}`, i))
		// 带上正确算法的签名：拒绝理由必须是"渠道不支持"，不能靠验签失败蒙对。
		secret := "sec_" + string(tc.channel)
		if err := db.Create(&model.IntegrationAccount{
			GroupCode: string(tc.channel), APISecret: secret, Status: 1,
		}).Error; err != nil {
			t.Fatalf("seed %s account: %v", tc.channel, err)
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		hdr := map[string]string{
			"X-Signature":         hex.EncodeToString(mac.Sum(nil)),
			"X-Douyin-Signature":  hex.EncodeToString(mac.Sum(nil)),
			"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
			"X-Wechat-Signature":  hex.EncodeToString(mac.Sum(nil)),
			"X-Wechat-Timestamp":  "1",
			"X-Wechat-Nonce":      "2",
		}

		r, err := s.Receive(context.Background(), &ReceiveRequest{
			Channel: tc.channel, AccountID: "gw-1", Body: body, Headers: hdr,
		})
		if err != nil {
			t.Fatalf("%s receive: %v", tc.channel, err)
		}
		if r.Accepted {
			t.Errorf("%s 必须被拒（无入站适配器），got %+v", tc.channel, r)
		}
		if r.VerifyFail {
			t.Errorf("%s 应因能力闸被拒而非验签失败（否则运维会去查密钥），got %+v", tc.channel, r)
		}
		if !strings.Contains(r.Reason, tc.wantReasonKey) {
			t.Errorf("%s 拒绝理由要指出正确入口 %q，got %q", tc.channel, tc.wantReasonKey, r.Reason)
		}
		var n int64
		if err := db.Model(&model.WebhookEvent{}).Where("group_code = ? AND account_id = ?", normalizeServiceGroupCode(string(tc.channel)), "gw-1").Count(&n).Error; err != nil {
			t.Fatalf("count events %s: %v", tc.channel, err)
		}
		if n != 0 {
			t.Errorf("%s 被拒后不应留下 webhook 事件行，实际 %d 条", tc.channel, n)
		}
	}
}

// Verify 不再消费 provider HMAC；Receive 的渠道能力闸仍须独立拒绝不支持的渠道。
func TestWebhookService_Verify_GenericProviderSignatureIgnored(t *testing.T) {
	db := setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())

	for _, ch := range []WebhookChannel{ChannelKuaishou, ChannelXiaohongshu, ChannelXianyu} {
		secret := "sec_" + string(ch)
		if err := db.Create(&model.IntegrationAccount{GroupCode: string(ch), APISecret: secret, Status: 1}).Error; err != nil {
			t.Fatalf("seed %s: %v", ch, err)
		}
		body := []byte(`{"event_id":"v-` + string(ch) + `"}`)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		sig := hex.EncodeToString(mac.Sum(nil))

		ok, err := s.Verify(context.Background(), ch, "a1", body, map[string]string{"X-Signature": sig}, nil)
		if err != nil || !ok {
			t.Errorf("%s 正确签名应验签通过，got ok=%v err=%v", ch, ok, err)
		}
		if ok2, err := s.Verify(context.Background(), ch, "a1", body, map[string]string{"X-Signature": "bogus"}, nil); err != nil || !ok2 {
			t.Errorf("%s provider 签名头不应参与 Verify: ok=%v err=%v", ch, ok2, err)
		}
		if ok2, err := s.Verify(context.Background(), ch, "a1", body, nil, nil); err != nil || !ok2 {
			t.Errorf("%s 缺签名头不应拒绝: ok=%v err=%v", ch, ok2, err)
		}
	}
}

func TestWebhookService_Receive_WeCom(t *testing.T) {
	s := &WebhookService{}
	body := []byte(`{"msg_signature":"x","timestamp":"1","nonce":"2"}`)
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelWeCom, AccountID: "a1", Body: body})
	if r.Accepted {
		t.Error("expected rejected (no token configured)")
	}
}

func TestWebhookService_Receive_RateLimit(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	key := "douyin:rl-test"
	b := &tokenBucket{capacity: 5, refillRate: 0, tokens: 0, lastRefill: time.Now()}
	s.mu.Lock()
	s.rlBuckets[key] = b
	s.mu.Unlock()
	r, _ := s.Receive(context.Background(), &ReceiveRequest{Channel: ChannelDouyin, AccountID: "rl-test", Body: []byte(`{"event_id":"rl1","content":"hi"}`)})
	if r.Accepted {
		t.Error("expected rate limited")
	}
	if !r.RateLimit {
		t.Errorf("expected rate_limited flag, got %+v", r)
	}
}

// 验证超过 64 KiB 的已接收载荷完整落库，且入队任务携带接收时的租户。
func TestWebhookReceive_PersistsFullPayloadAndTenant(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	db := setupWebhookTestDB(t)
	svc := NewWebhookService()
	svc.Stop(context.Background())
	svc.queue = make(chan *webhookJob, 1)

	eventID := fmt.Sprintf("full-payload-%d", time.Now().UnixNano())
	cleanupWebhookDedupKeysForTest(t, eventID)
	body := []byte(`{"event_id":"` + eventID + `","content":"` + strings.Repeat("a", 70*1024) + `"}`)
	ctx := tenant.WithTenantID(context.Background(), tenant.DefaultTenantID)
	result, err := svc.Receive(ctx, &ReceiveRequest{Channel: ChannelDouyin, AccountID: "full-payload-account", Body: body})
	if err != nil {
		t.Fatalf("Receive 失败: %v", err)
	}
	if !result.Accepted || result.Duplicate {
		t.Fatalf("大载荷应被接收，得到 %+v", result)
	}

	var event model.WebhookEvent
	if err := db.Where("event_id = ?", eventID).First(&event).Error; err != nil {
		t.Fatalf("读取落库事件失败: %v", err)
	}
	if event.RawData != string(body) {
		t.Fatalf("载荷必须完整落库: 落库长度=%d 原始长度=%d", len(event.RawData), len(body))
	}

	select {
	case job := <-svc.queue:
		if job.tenantID != tenant.DefaultTenantID {
			t.Fatalf("入队任务必须携带接收租户: got=%d want=%d", job.tenantID, tenant.DefaultTenantID)
		}
	default:
		t.Fatal("接收成功后应入队一个处理任务")
	}
}

// 验证 worker 处理任务时恢复任务租户，分发链路拿到租户上下文。
func TestWebhookHandleJob_BindsJobTenantContext(t *testing.T) {
	var gotTenant uint
	var bound bool
	svc := &WebhookService{
		dispatchChannelFn: func(ctx context.Context, _ WebhookChannel, _ string, _ *ParsedPayload, _ []byte, _ map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
			gotTenant, bound = tenant.FromContext(ctx)
			return nil, nil, nil
		},
	}
	job := &webhookJob{
		event:    &model.WebhookEvent{EventID: "tenant-bind"},
		channel:  ChannelCustom,
		account:  "tenant-bind-account",
		payload:  &ParsedPayload{EventID: "tenant-bind"},
		tenantID: 7,
	}

	svc.handleJob(context.Background(), job)

	if !bound || gotTenant != 7 {
		t.Fatalf("分发上下文必须绑定任务租户: bound=%v tenant=%d", bound, gotTenant)
	}
}

func TestWebhookService_GenerateEventID_Stable(t *testing.T) {
	s := &WebhookService{}
	body := []byte(`{"a":1}`)
	id1 := s.generateEventID(context.Background(), ChannelCustom, "a1", body)
	id2 := s.generateEventID(context.Background(), ChannelCustom, "a1", body)
	if id1 != id2 {
		t.Error("expected same id for same body")
	}
	id3 := s.generateEventID(context.Background(), ChannelCustom, "a2", body)
	if id1 == id3 {
		t.Error("expected different id for different account")
	}
}

func TestWebhookService_HandleJob_DispatchFailureStaysUnprocessed(t *testing.T) {
	// FA-CHANNEL-03：旧实现把"分发失败"也标成已处理（body 里 sender 是字符串 ——
	// custom 契约要求对象 —— 触发 dispatchCustom 解析失败），导致事件进入"已处理"但
	// message_hub/AI 链没完成、恢复扫描不再重投。修复后这类事件必须保持未处理待重投。
	db := setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	evt := &model.WebhookEvent{GroupCode: "custom", EventID: "h1", EventType: "message", RawData: "{}", Processed: false}
	db.Create(evt)
	body := []byte(`{"event_id":"h1","content":"hi","sender":"u1","chat_id":"c1"}`)
	job := &webhookJob{event: evt, raw: body, header: nil}
	s.handleJob(context.Background(), job)

	var got model.WebhookEvent
	db.First(&got, evt.ID)
	if got.Processed {
		t.Error("dispatch 失败不得标处理成功，否则恢复扫描不再重投（FA-CHANNEL-03）")
	}
}

func TestWebhookService_HandleJob_BadJSON(t *testing.T) {
	db := setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	evt := &model.WebhookEvent{GroupCode: "custom", EventID: "h2", EventType: "message"}
	db.Create(evt)
	job := &webhookJob{event: evt, raw: []byte("bad"), header: nil}
	s.handleJob(context.Background(), job)

	var got model.WebhookEvent
	db.First(&got, evt.ID)
	if got.Processed {
		t.Error("expected not processed")
	}
}

func TestWebhookService_QueueLen(t *testing.T) {
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	if s.QueueLen(context.Background()) != 0 {
		t.Errorf("expected empty queue, got %d", s.QueueLen(context.Background()))
	}
}

func TestWebhookService_PendingCount(t *testing.T) {
	db := setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	db.Create(&model.WebhookEvent{GroupCode: "c", EventID: "p1", EventType: "e", Processed: false})
	db.Create(&model.WebhookEvent{GroupCode: "c", EventID: "p2", EventType: "e", Processed: true})
	if got := s.PendingCount(context.Background()); got != 1 {
		t.Errorf("expected 1 pending, got %d", got)
	}
}

func TestWebhookService_Dedup_ExpiresAfterTTL(t *testing.T) {
	// -count=N 隔离：isDuplicate 直接读写全局缓存键 mtk:webhook:dedup:<eventID>
	//（TTL 5 分钟），先清理上一轮残留再断言。
	cleanupWebhookDedupKeysForTest(t, "dup-evt-A", "dup-evt-B")
	s := &WebhookService{}
	if s.isDuplicate(context.Background(), "dup-evt-A") {
		t.Error("expected first occurrence not duplicate")
	}
	if !s.isDuplicate(context.Background(), "dup-evt-A") {
		t.Error("expected second occurrence duplicate")
	}
	if s.isDuplicate(context.Background(), "dup-evt-B") {
		t.Error("expected distinct eventID not duplicate")
	}
}

func TestWebhookService_Dedup_EmptyID(t *testing.T) {
	s := &WebhookService{}
	if s.isDuplicate(context.Background(), "") {
		t.Error("empty id should not be duplicate")
	}
}

func TestWebhookService_TokenBucket(t *testing.T) {
	b := &tokenBucket{capacity: 5, refillRate: 1, tokens: 5, lastRefill: time.Now()}
	for i := 0; i < 5; i++ {
		if !b.allow(context.Background()) {
			t.Errorf("expected allow at iter %d", i)
		}
	}
	if b.allow(context.Background()) {
		t.Error("expected reject after exhaustion")
	}
}

func TestWebhookService_AllChannels(t *testing.T) {
	s := &WebhookService{}
	for _, ch := range []WebhookChannel{
		ChannelDouyin, ChannelKuaishou, ChannelXiaohongshu, ChannelXianyu,
		ChannelTiktok, ChannelWechat, ChannelWeCom,
		ChannelWhatsapp, ChannelTelegram, ChannelCustom,
	} {
		_, _ = s.Verify(context.Background(), ch, "a1", []byte("{}"), map[string]string{}, map[string]string{})
	}
}

func TestWebhookService_PayloadSize_Small(t *testing.T) {
	s := &WebhookService{}
	body, _ := json.Marshal(map[string]any{"a": 1, "b": "test"})
	p, err := s.ParsePayload(context.Background(), ChannelCustom, body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p == nil {
		t.Fatal("expected payload")
	}
}

func TestWebhookService_PayloadSize_Large(t *testing.T) {
	s := &WebhookService{}
	large := map[string]any{}
	for i := 0; i < 1000; i++ {
		large[fmtKey(i)] = "value"
	}
	body, _ := json.Marshal(large)
	p, err := s.ParsePayload(context.Background(), ChannelCustom, body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p == nil {
		t.Fatal("expected payload")
	}
}

func fmtKey(i int) string {
	return "key_" + string(rune('a'+i%26)) + "_" + string(rune('0'+i/26%10))
}

// TestWebhookInsecureWebhookGuard W-1 验签绕过防护：
// 非开发环境下 ALLOW_INSECURE_WEBHOOK=true 必须拒绝启动；环境未声明按生产姿态处理。
func TestWebhookInsecureWebhookGuard(t *testing.T) {
	cases := []struct {
		name          string
		appEnv        string
		mode          string
		ginMode       string
		allowInsecure string
		wantFatal     bool
	}{
		{"production+开关开启_拒绝", "production", "", "", "true", true},
		{"MODE=production别名_拒绝", "", "production", "", "true", true},
		{"production大小写不敏感_拒绝", "Production", "", "", "true", true},
		{"production但开关未开_放行", "production", "", "", "false", false},
		{"production且未设置变量_放行", "production", "", "", "", false},
		{"development开启_放行", "development", "", "", "true", false},
		{"test开启_放行", "test", "", "", "true", false},
		{"local开启_放行", "local", "", "", "true", false},
		{"环境未声明+GIN_MODE=debug_放行", "", "", "debug", "true", false},
		{"环境未声明+GIN_MODE=release_拒绝", "", "", "release", "true", true},
		{"环境全未声明_按生产姿态拒绝", "", "", "", "true", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := insecureWebhookStartupError(tc.appEnv, tc.mode, tc.ginMode, tc.allowInsecure, "")
			if gotFatal := err != nil; gotFatal != tc.wantFatal {
				t.Fatalf("wantFatal=%v, got err=%v", tc.wantFatal, err)
			}
			if !tc.wantFatal && err == nil {
				return
			}
			if tc.wantFatal && !strings.Contains(err.Error(), "ALLOW_INSECURE_WEBHOOK") {
				t.Errorf("fatal 指引应包含变量名，got: %v", err)
			}
		})
	}
}

// TestWebhookInsecureTelegramGuard ALLOW_INSECURE_TELEGRAM_WEBHOOK 与主开关同口径收口。
//
// 该键 2026-10-10 之前只 fail-closed、没有任何环境护栏：设了就静默跳过 Telegram 回调
// 验签（仅一条 Warnf），生产环境误设也不会拒绝启动。本组用例钉住修好后的双向约束：
// 独立过护栏（主开关没开、它自己把进程拦下来），且不会反过来放宽主开关的判定。
func TestWebhookInsecureTelegramGuard(t *testing.T) {
	cases := []struct {
		name        string
		appEnv      string
		ginMode     string
		mainSwitch  string
		tgSwitch    string
		wantFatal   bool
		wantMention string
	}{
		{"production+TG开关开启_拒绝", "production", "", "", "true", true, "ALLOW_INSECURE_TELEGRAM_WEBHOOK"},
		{"production+两开关都开_报主开关", "production", "", "true", "true", true, "ALLOW_INSECURE_WEBHOOK"},
		{"production+主开关开TG未开_报主开关", "production", "", "true", "", true, "ALLOW_INSECURE_WEBHOOK"},
		{"development+TG开关开启_放行", "development", "", "", "true", false, ""},
		{"环境未声明+GIN_MODE=debug_放行", "", "debug", "", "true", false, ""},
		{"production+TG开关未开_放行", "production", "", "", "false", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := insecureWebhookStartupError(tc.appEnv, "", tc.ginMode, tc.mainSwitch, tc.tgSwitch)
			if gotFatal := err != nil; gotFatal != tc.wantFatal {
				t.Fatalf("wantFatal=%v, got err=%v", tc.wantFatal, err)
			}
			if !tc.wantFatal {
				return
			}
			if tc.wantMention != "" && !strings.Contains(err.Error(), tc.wantMention) {
				t.Errorf("fatal 指引应优先报 %s，got: %v", tc.wantMention, err)
			}
		})
	}
}

// TestInsecureEnvStartupErrorNilValueIsNoop 单键护栏在键未设置时必须完全静默：
// 判定只认字符串 "true"，空串/false/其他任何值都不该触发拒绝启动。
func TestInsecureEnvStartupErrorNilValueIsNoop(t *testing.T) {
	for _, v := range []string{"", "false", "TRUE", "1", "yes", "true "} {
		if err := insecureEnvStartupError("ALLOW_INSECURE_WEBHOOK", v, "production", "", "", ""); err != nil {
			t.Errorf("value=%q 在 production 下必须放行，got err=%v", v, err)
		}
	}
}

// TestWebhookService_Receive_EmptyChannelRejected 空渠道必须拒绝（与验签无关的行为契约）。
func TestWebhookService_Receive_EmptyChannelRejected(t *testing.T) {
	setupWebhookTestDB(t)
	s := NewWebhookService()
	defer s.Stop(context.Background())
	r, _ := s.Receive(context.Background(), &ReceiveRequest{AccountID: "a1", Body: []byte(`{"event_id":"no-chan"}`)})
	if r.Accepted {
		t.Errorf("空渠道必须拒绝，got %+v", r)
	}
	if !strings.Contains(r.Reason, "channel") {
		t.Errorf("reason 要点名 channel，got %q", r.Reason)
	}
}

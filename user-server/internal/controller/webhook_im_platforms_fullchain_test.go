package controller

// 025 平台批全链路模拟验收（真实识别码身份 + httptest 平台模拟）。
//
// 覆盖：custom / slack / onebot / wecombot / wecomcs 五个渠道的
// 「HTTP 路由 → 识别码绑定 → 解析 → 入队 → dispatch → message_hub」链路。
// Slack challenge 的专用验签与企微密文解密单独保留。
// 真实账号项（T707/T806/T904）仍需在有号环境按 tasks.md 补跑。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecombot"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type imPlatformEnv struct {
	g   *gin.Engine
	svc *service.WebhookService
	db  *gorm.DB
}

func newIMPlatformEnv(t *testing.T) *imPlatformEnv {
	t.Helper()
	useWebhookCustomEdition(t)
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "")
	database := testutil.NewTestDB(t,
		&model.ChannelGroup{},
		&model.ChannelAccount{},
		&model.ChannelRouteRule{},
		&model.DelayedOutboundReply{},
		&model.PlatformChannelAccount{},
		&model.WebhookEvent{},
		&model.MessageHub{},
		&model.ReplyMessageScope{},
		&model.ReplyMessageReceipt{},
		&model.ReplyMessageBatch{},
		&model.InboxConversation{},
		&model.IntegrationAccount{},
		&model.CustomerSession{},
		&model.SessionMessage{},
		&model.AgentStatus{},
		&model.AISuggestion{},
		&model.FAQEntry{},
		&model.SOPTemplate{},
		&model.Customer{},
		&model.FeedbackRecordORM{},
		&model.AIAgent{},
		&model.ChannelAgentBinding{},
		&model.ChannelEventAudit{},
		&model.AdapterAccount{},
		&model.AdapterAccount{},
		&model.AdapterAccount{},
		&model.AdapterAccount{},
		&model.AdapterAccount{},
		&model.AgentQualityPolicy{},
		&model.AgentQualityReceipt{},
		&model.ReplyDispatchDecision{},
		&model.ReplyGroupGrant{},
	)
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })

	svc := service.NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	gin.SetMode(gin.TestMode)
	g := gin.New()
	NewWebhookController(svc).RegisterRoutes(g)
	return &imPlatformEnv{g: g, svc: svc, db: database}
}

func (e *imPlatformEnv) post(t *testing.T, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.g.ServeHTTP(rec, req)
	return rec
}

func (e *imPlatformEnv) waitHub(t *testing.T, channel, content string) *model.MessageHub {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		var hub model.MessageHub
		err := e.db.Where("group_code = ? AND content = ?", channelgroup.LegacyChannelGroupCode(channel), content).First(&hub).Error
		if err == nil {
			return &hub
		}
		time.Sleep(80 * time.Millisecond)
	}
	t.Fatalf("等待 %s message_hub（content=%q）超时", channel, content)
	return nil
}

func (e *imPlatformEnv) countHub(t *testing.T, channel, content string) int64 {
	t.Helper()
	var n int64
	if err := e.db.Model(&model.MessageHub{}).Where("group_code = ? AND content = ?", channelgroup.LegacyChannelGroupCode(channel), content).Count(&n).Error; err != nil {
		t.Fatalf("count hub: %v", err)
	}
	return n
}

// ── custom ─────────────────────────────────────────────────────────────

func TestCustomFullChain(t *testing.T) {
	e := newIMPlatformEnv(t)
	acc := &model.AdapterAccount{AccountName: "custom-sim", Secret: "cus" + "tom" + "-secret", CallbackURL: "https://example.com/cb", Status: 1}
	if err := e.db.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	identity := seedWebhookIdentifyAccount(t, e.db, "custom", acc.ID)
	body := []byte(`{"event_id":"ce1","channel_msg_id":"cm1","conversation_id":"conv-1","sender":{"id":"u1","name":"张三"},"msg_type":"text","content":"custom-hi","timestamp":1700000000,"is_group":false}`)
	path := webhookIdentifyPath("custom", identity)

	// 缺码请求必须 401；拒绝不再归因于普通 provider 签名。
	if rec := e.post(t, fmt.Sprintf("/api/webhook/custom/%d", acc.ID), body, nil); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"accepted":false`) {
		t.Fatalf("缺识别码应 401，got %d %s", rec.Code, rec.Body.String())
	}
	assertWebhookStoresEmpty(t, e.db)

	assertWebhookAccepted(t, e.post(t, path, body, nil))
	e.waitHub(t, model.ChannelCustom, "custom-hi")
	waitWebhookEventProcessed(t, e.db, "ce1")

	// 同 event_id 重投：幂等，不产生第二行。
	replay := e.post(t, path, body, map[string]string{"X-Hive-Signature": "t=1,v1=invalid"})
	assertWebhookAccepted(t, replay)
	if !strings.Contains(replay.Body.String(), `"duplicate":true`) {
		t.Fatalf("同 event_id 重投应返回 duplicate=true，got %s", replay.Body.String())
	}
	if n := e.countHub(t, model.ChannelCustom, "custom-hi"); n != 1 {
		t.Fatalf("同 event_id 重投应幂等，message_hub=%d", n)
	}
}

// ── Slack ─────────────────────────────────────────────────────────────

func slackHeaders(secret string, body []byte) map[string]string {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + ts + ":" + string(body)))
	return map[string]string{
		"X-Slack-Request-Timestamp": ts,
		"X-Slack-Signature":         "v0=" + hex.EncodeToString(mac.Sum(nil)),
	}
}

func TestSlackFullChain(t *testing.T) {
	e := newIMPlatformEnv(t)
	acc := &model.AdapterAccount{AccountName: "slack-sim", TeamID: "T1", BotToken: "xoxb-sim", SigningSecret: "slack-secret", Status: 1}
	if err := e.db.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	identity := seedWebhookIdentifyAccount(t, e.db, "slack", acc.ID)
	path := webhookIdentifyPath("slack", identity)

	// url_verification 先校验识别码，再执行当前仍保留的专用验签。
	challenge := []byte(`{"type":"url_verification","challenge":"chal-1"}`)
	for _, headers := range []map[string]string{nil, slackHeaders("wrong-secret", challenge)} {
		rec := e.post(t, path, challenge, headers)
		if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "chal-1") {
			t.Fatalf("Slack challenge 缺签/错签应 401 且不回显，got %d %s", rec.Code, rec.Body.String())
		}
		assertWebhookStoresEmpty(t, e.db)
	}
	withoutIdentity := e.post(t, fmt.Sprintf("/api/webhook/slack/%d", acc.ID), challenge, slackHeaders("slack-secret", challenge))
	if withoutIdentity.Code != http.StatusUnauthorized || strings.Contains(withoutIdentity.Body.String(), "chal-1") {
		t.Fatalf("正确 challenge 签名不能替代识别码，got %d %s", withoutIdentity.Code, withoutIdentity.Body.String())
	}
	rec := e.post(t, path, challenge, slackHeaders("slack-secret", challenge))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"challenge":"chal-1"}` {
		t.Fatalf("url_verification 应回 challenge，got %d %s", rec.Code, rec.Body.String())
	}
	assertWebhookStoresEmpty(t, e.db)

	body := []byte(fmt.Sprintf(`{"type":"event_callback","event_id":"Ev-sim-1","team_id":%q,"event":{"type":"message","user":"U1","text":"slack-hi","channel":"C1","ts":"1700000000.0001","channel_type":"im"}}`, acc.TeamID))
	assertWebhookAccepted(t, e.post(t, path, body, nil))
	e.waitHub(t, model.ChannelSlack, "slack-hi")

	// 机器人自身消息必须忽略（不落库）。
	bot := []byte(fmt.Sprintf(`{"type":"event_callback","event_id":"Ev-sim-2","team_id":%q,"event":{"type":"message","bot_id":"B1","text":"slack-bot","channel":"C1","ts":"1700000000.0002"}}`, acc.TeamID))
	eventID := assertWebhookAccepted(t, e.post(t, path, bot, map[string]string{"X-Slack-Signature": "invalid"}))
	waitWebhookEventProcessed(t, e.db, eventID)
	if n := e.countHub(t, model.ChannelSlack, "slack-bot"); n != 0 {
		t.Fatalf("bot 自身消息不应落库，got %d", n)
	}
}

// ── OneBot ────────────────────────────────────────────────────────────

func TestOneBotFullChain(t *testing.T) {
	e := newIMPlatformEnv(t)
	acc := &model.AdapterAccount{AccountName: "onebot-sim", SelfID: "10001", AccessToken: "ob-token", Status: 1}
	if err := e.db.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	identity := seedWebhookIdentifyAccount(t, e.db, "onebot", acc.ID)
	path := webhookIdentifyPath("onebot", identity)
	body := []byte(`{"time":1700000000,"self_id":10001,"post_type":"message","message_type":"group","message_id":88,"group_id":777,"user_id":42,"message":[{"type":"text","data":{"text":"onebot-hi"}}],"sender":{"nickname":"张三"}}`)

	if rec := e.post(t, fmt.Sprintf("/api/webhook/onebot/%d", acc.ID), body, map[string]string{"Authorization": "Bearer ob-token"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("provider token 不能替代识别码，got %d %s", rec.Code, rec.Body.String())
	}
	assertWebhookStoresEmpty(t, e.db)
	assertWebhookAccepted(t, e.post(t, path, body, nil))
	hub := e.waitHub(t, model.ChannelOneBot, "onebot-hi")
	if !hub.IsGroup || hub.GroupID != "777" || hub.SenderID != "42" {
		t.Fatalf("OneBot hub 映射错误: %+v", hub)
	}

	// 撤回 notice → message.deleted，不产生 hub 消息行。
	recall := []byte(`{"time":1700000001,"self_id":10001,"post_type":"notice","notice_type":"group_recall","group_id":777,"user_id":42,"operator_id":42}`)
	eventID := assertWebhookAccepted(t, e.post(t, path, recall, map[string]string{"Authorization": "Bearer invalid"}))
	waitWebhookEventProcessed(t, e.db, eventID)
	var audits int64
	if err := e.db.Model(&model.ChannelEventAudit{}).Where("group_code = ? AND event_type = ?", "onebot", model.EventTypeMessageDeleted).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits == 0 {
		t.Fatal("撤回事件应留 channel_event_audits 证据")
	}
}

// ── 企微智能机器人 ─────────────────────────────────────────────────────

func TestWeCombBotFullChain(t *testing.T) {
	e := newIMPlatformEnv(t)
	rawKey := make([]byte, 32)
	for i := range rawKey {
		rawKey[i] = byte(i + 3)
	}
	key := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	acc := &model.AdapterAccount{AccountName: "wecombot-sim", Token: "wb-t" + "oken", AESKey: key, WebhookURL: "https://example.com/hook", Status: 1}
	if err := e.db.Create(acc).Error; err != nil {
		t.Fatal(err)
	}
	identity := seedWebhookIdentifyAccount(t, e.db, "wecombot", acc.ID)
	plain := []byte(`{"msgtype":"text","msgid":"wm1","chatid":"chat-1","from":{"userid":"u1","name":"李四"},"text":{"content":"wecombot-hi"},"create_time":1700000000}`)
	cipher, err := wecombot.Encrypt(key, "corp", plain)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"encrypt": cipher})
	ts, nonce := strconv.FormatInt(time.Now().Unix(), 10), "9"
	parts := []string{"wb-token", ts, nonce, cipher}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	path := webhookIdentifyPath("wecombot", identity) + fmt.Sprintf("&msg_signature=%s&timestamp=%s&nonce=%s",
		hex.EncodeToString(sum[:]), ts, nonce)

	assertWebhookAccepted(t, e.post(t, path, body, nil))
	e.waitHub(t, model.ChannelWeCombBot, "wecombot-hi")
}

func TestWeComCSFullChain(t *testing.T) {
	e := newIMPlatformEnv(t)
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"tok","expires_in":7200}`)
		case "/cgi-bin/kf/account/list":
			fmt.Fprint(w, `{"errcode":0,"account_list":[{"open_kfid":"kf1","name":"售后"}]}`)
		case "/cgi-bin/kf/sync_msg":
			var req wecomcs.SyncMsgReq
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token != "notice-token" || req.OpenKfID != "kf1" {
				t.Error("拉取未使用对应的临时令牌和客服号")
			}
			fmt.Fprint(w, `{"errcode":0,"next_cursor":"c2","has_more":0,"msg_list":[{"msgid":"m-cs-1","open_kfid":"kf1","external_userid":"u1","send_time":1700000000,"origin":3,"msgtype":"text","text":{"content":"wecomcs-hi"}},{"msgid":"m-cs-2","open_kfid":"kf1","external_userid":"u1","origin":5,"msgtype":"text","text":{"content":"service-echo"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	service.SetWeComCSAccountClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	t.Cleanup(func() { service.SetWeComCSAccountClientFactoryForTest(nil) })
	e.svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	if err := e.db.Create(&model.AdapterAccount{TenantID: 7, AccountName: "previous", CorpID: "corp", OpenKfID: "previous"}).Error; err != nil {
		t.Fatal(err)
	}
	input := service.WeComCSAccountInput{AccountName: "wecomcs-sim", CorpID: "corp", Secret: "sec", OpenKfID: "kf1", CallbackToken: "cs-sim", EncodingAESKey: base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32))}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	e.g.POST("/api/wecom/cs-accounts", NewWeComCSAccountController(service.NewWeComCSAccountService()).Create)
	request := httptest.NewRequest(http.MethodPost, "/api/wecom/cs-accounts", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	ctx := edition.WithContext(tenant.WithTenantID(request.Context(), 7), edition.TypeCustom)
	response := httptest.NewRecorder()
	e.g.ServeHTTP(response, request.WithContext(ctx))
	var created struct {
		Account service.WeComCSAccountView `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || response.Code != http.StatusOK {
		t.Fatalf("创建客服账号失败，状态 %d，错误 %v", response.Code, err)
	}
	acc := &model.AdapterAccount{ID: created.Account.ID}
	base := created.Account.CallbackPath
	if acc.ID == 0 || created.Account.ChannelAccountID == 0 || acc.ID == created.Account.ChannelAccountID || base == "" {
		t.Fatal("必须使用不同的客服和渠道账号 ID 及建号返回的回调路径")
	}
	signed := func(plain, corp string) (string, []byte) {
		t.Helper()
		cipher, err := wecombot.Encrypt(input.EncodingAESKey, corp, []byte(plain))
		if err != nil {
			t.Fatal(err)
		}
		ts, nonce := strconv.FormatInt(time.Now().Unix(), 10), "7"
		parts := []string{input.CallbackToken, ts, nonce, cipher}
		sort.Strings(parts)
		sum := sha1.Sum([]byte(strings.Join(parts, "")))
		path := fmt.Sprintf("%s&msg_signature=%x&timestamp=%s&nonce=%s", base, sum, ts, nonce)
		return path, []byte(`<xml><Encrypt><![CDATA[` + cipher + `]]></Encrypt></xml>`)
	}
	challenge, encrypted := signed("challenge%42", input.CorpID)
	challenge += "&echostr=" + url.QueryEscape(service.ParseWeComCSEnvelope(encrypted).Encrypt)
	rec := httptest.NewRecorder()
	e.g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, challenge, nil))
	if rec.Code != 200 || rec.Body.String() != "challenge%42" {
		t.Errorf("GET 回调握手未返回明文，状态 %d", rec.Code)
	}
	event := `<xml><ToUserName>corp</ToUserName><MsgType>event</MsgType><Event>kf_msg_or_event</Event><Token>notice-token</Token><OpenKfId>kf1</OpenKfId></xml>`
	path, body := signed(event, input.CorpID)
	wrongCorp, wrongBody := signed(event, "other")
	wrongKf, wrongKfBody := signed(strings.Replace(event, "kf1", "kf2", 1), input.CorpID)

	for _, invalid := range []struct {
		path string
		body []byte
	}{{base, body}, {wrongCorp, wrongBody}, {wrongKf, wrongKfBody}} {
		if got := e.post(t, invalid.path, invalid.body, nil); got.Code != 401 {
			t.Errorf("拒绝错误的企业、客服或签名，实际 %d", got.Code)
		}
	}
	assertWebhookStoresEmpty(t, e.db)
	for range 2 {
		if got := e.post(t, path, body, nil); got.Code != 200 || got.Body.String() != "success" {
			t.Fatalf("POST %d %s", got.Code, got.Body.String())
		}
	}
	var stored model.WebhookEvent
	if err := e.db.First(&stored).Error; err != nil || stored.TenantID != 7 || strings.Contains(stored.RawData, "notice-token") {
		t.Fatalf("回调密文落库错误，租户 %d，错误 %v", stored.TenantID, err)
	}
	hub := e.waitHub(t, model.ChannelWeComCS, "wecomcs-hi")
	if hub.TenantID != 7 || hub.AccountID != fmt.Sprint(acc.ID) || hub.ConversationID != "u1" || hub.IsGroup {
		t.Fatalf("客服私聊路由错误 %v", hub.ID)
	}
	waitWebhookEventProcessed(t, e.db, stored.EventID)
	if err := e.db.First(acc, acc.ID).Error; err != nil || acc.SyncCursor != "c2" || acc.CursorUpdated == nil {
		t.Fatalf("游标未落库 %v", err)
	}
	if e.countHub(t, model.ChannelWeComCS, "service-echo") != 0 || e.countHub(t, model.ChannelWeComCS, "wecomcs-hi") != 1 {
		t.Fatal("客服回声或重复入站")
	}
}

package controller

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecombot"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const gateRejectMarker = "通用 webhook"

func newWebhookRouteEnv(t *testing.T) (*gin.Engine, *service.WebhookService, *gorm.DB) {
	t.Helper()
	useWebhookCustomEdition(t)
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "")
	database := inboundfixture.NewTestDB(t,
		&model.WebhookEvent{},
		&model.InboxConversation{},
		&model.IntegrationAccount{},
		&model.DingTalkAppAccount{},
		&model.WhatsAppCloudAccount{},
		&model.SlackAccount{},
		&model.WeComAccount{},
		&model.WeComCSAccount{},
		&model.WeCombBotAccount{},
	)
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })

	webhookSvc := service.NewWebhookService()
	t.Cleanup(func() { webhookSvc.Stop(context.Background()) })

	gin.SetMode(gin.TestMode)
	g := gin.New()
	ctrl := NewWebhookController(webhookSvc)
	ctrl.SetDingTalkAppService(service.NewDingTalkAppService(webhookSvc))
	ctrl.RegisterRoutes(g)
	return g, webhookSvc, database
}

func postWebhook(t *testing.T, g *gin.Engine, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	return rec
}

func TestWebhookRoute_NoAdapterChannelsGet400WithGuidance(t *testing.T) {
	g, _, db := newWebhookRouteEnv(t)

	cases := []struct {
		channel  string
		wantHint string
	}{
		{"kuaishou", "/api/channelbus/gateway"},
		{"xiaohongshu", "/api/channelbus/gateway"},
		{"xianyu", "/api/channelbus/gateway"},
	}
	for i, tc := range cases {
		identity := seedWebhookIdentifyAccount(t, db, tc.channel, uint(i+11))
		path := webhookIdentifyPath(tc.channel, identity)
		rec := postWebhook(t, g, path, []byte(`{"event_id":"d03-http","content":"客户消息"}`))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s 应 400，got %d body=%s", path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.wantHint) {
			t.Errorf("%s 拒绝理由要指向 %q，got %s", path, tc.wantHint, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"accepted":false`) {
			t.Errorf("%s 响应要显式标出未受理，got %s", path, rec.Body.String())
		}
		var n int64
		if err := db.Model(&model.WebhookEvent{}).Where("raw_data LIKE ?", "%d03-http%").Count(&n).Error; err != nil {
			t.Fatalf("count events %s: %v", path, err)
		}
		if n != 0 {
			t.Errorf("%s 被拒后不应留下事件行，实际 %d 条", path, n)
		}
	}
}

func TestWebhookRoute_AdaptedChannelsNotCaughtByGate(t *testing.T) {
	g, svc, database := newWebhookRouteEnv(t)
	var pulls atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"d03-token","expires_in":7200}`)
		case "/cgi-bin/kf/sync_msg":
			pulls.Add(1)
			var request wecomcs.SyncMsgReq
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.OpenKfID != "d03-kf" || request.Token != "d03-notice" {
				t.Error("微信客服探针必须使用对应客服号和通知令牌")
			}
			fmt.Fprint(w, `{"errcode":0,"next_cursor":"d03-cursor","has_more":0,"msg_list":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(platform.Close)
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client {
		return wecomcs.NewClient(core.WithBaseURL(platform.URL))
	})

	for i, ch := range []string{"wecom", "whatsapp", "telegram", "qq", "feishu", "douyin", "tiktok",
		"wecomcs", "onebot", "slack", "wecombot", "custom"} {
		identity := seedWebhookIdentifyAccount(t, database, ch, uint(i+21))
		path := webhookIdentifyPath(ch, identity)
		body := []byte(fmt.Sprintf(`{"event_id":"d03-ok-%s","event_type":"identity_probe","post_type":"meta_event"}`, ch))
		accountDB := database.WithContext(tenant.WithTenantID(context.Background(), identity.TenantID))
		switch ch {
		case "wecom", "wecomcs":
			key := base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32))
			plain := fmt.Sprintf(`<xml><ToUserName>d03-corp</ToUserName><AgentID>42</AgentID><FromUserName>member42</FromUserName><CreateTime>%d</CreateTime><MsgType>event</MsgType><Event>identity_probe</Event></xml>`, time.Now().Unix())
			if ch == "wecom" {
				account := &model.WeComAccount{ID: identity.ID, TenantID: identity.TenantID, CorpID: "d03-corp", CorpSecret: "d03-secret", AgentID: 42, CallbackToken: "d03-callback", EncodingAESKey: key, WebhookEnabled: true, Status: 1}
				if err := accountDB.Create(account).Error; err != nil {
					t.Fatalf("创建企微应用回调夹具失败: %v", err)
				}
			} else {
				account := &model.WeComCSAccount{ID: identity.ID, TenantID: identity.TenantID, AccountName: "d03-wecomcs", CorpID: "d03-corp", Secret: "d03-secret", OpenKfID: "d03-kf", Token: "d03-callback", AESKey: key, Status: 1}
				if err := accountDB.Create(account).Error; err != nil {
					t.Fatalf("创建微信客服回调夹具失败: %v", err)
				}
				plain = `<xml><ToUserName>d03-corp</ToUserName><MsgType>event</MsgType><Event>kf_msg_or_event</Event><Token>d03-notice</Token><OpenKfId>d03-kf</OpenKfId></xml>`
			}
			ciphertext, err := wecombot.Encrypt(key, "d03-corp", []byte(plain))
			if err != nil {
				t.Fatal(err)
			}
			body = []byte(`<xml><Encrypt><![CDATA[` + ciphertext + `]]></Encrypt></xml>`)
			unsigned := postWebhook(t, g, path, body)
			if unsigned.Code != http.StatusUnauthorized {
				t.Fatalf("渠道 %s 缺少签名必须拒绝，实际 %d %s", ch, unsigned.Code, unsigned.Body.String())
			}
			timestamp, nonce := strconv.FormatInt(time.Now().Unix(), 10), "d03-nonce"
			invalid := postWebhook(t, g, path+"&timestamp="+timestamp+"&nonce="+nonce+"&msg_signature=invalid", body)
			if invalid.Code != http.StatusUnauthorized {
				t.Fatalf("渠道 %s 错误签名必须拒绝，实际 %d %s", ch, invalid.Code, invalid.Body.String())
			}
			var rejectedEvents int64
			if err := accountDB.Model(&model.WebhookEvent{}).Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(ch), strconv.FormatUint(uint64(identity.ID), 10)).Count(&rejectedEvents).Error; err != nil || rejectedEvents != 0 {
				t.Fatalf("渠道 %s 无效回调不得留下事件，实际 %d，错误 %v", ch, rejectedEvents, err)
			}
			parts := []string{"d03-callback", timestamp, nonce, ciphertext}
			sort.Strings(parts)
			path += fmt.Sprintf("&timestamp=%s&nonce=%s&msg_signature=%x", timestamp, nonce, sha1.Sum([]byte(strings.Join(parts, ""))))
		case "whatsapp":
			account := &model.WhatsAppCloudAccount{
				ID: identity.ID, TenantID: identity.TenantID, AccountName: "d03-whatsapp",
				PhoneNumberID: "106000000000021", WhatsAppBusinessID: "100000000000021",
				AccessToken: "d03-wa-token", Status: 1,
			}
			if err := accountDB.Create(account).Error; err != nil {
				t.Fatalf("创建 WhatsApp 目标号码夹具失败: %v", err)
			}
			body = []byte(fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":%q,"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":%q}}}]}]}`,
				account.WhatsAppBusinessID, account.PhoneNumberID))
		case "slack":
			account := &model.SlackAccount{
				ID: identity.ID, TenantID: identity.TenantID, AccountName: "d03-slack", TeamID: "T-D03", Status: 1,
			}
			if err := accountDB.Create(account).Error; err != nil {
				t.Fatalf("创建 Slack workspace 夹具失败: %v", err)
			}
			body = []byte(fmt.Sprintf(`{"type":"event_callback","event_id":"d03-ok-slack","team_id":%q,"event":{"type":"identity_probe"}}`, account.TeamID))
		}
		rec := postWebhook(t, g, path, body)
		if ch == "wecom" || ch == "wecomcs" {
			if rec.Code != http.StatusOK || rec.Body.String() != "success" {
				t.Fatalf("渠道 %s 的有效加密回调必须实际受理，实际 %d %s", ch, rec.Code, rec.Body.String())
			}
			var event model.WebhookEvent
			if err := accountDB.Where("group_code = ? AND account_id = ?", channelgroup.LegacyChannelGroupCode(ch), strconv.FormatUint(uint64(identity.ID), 10)).Take(&event).Error; err != nil || event.EventID == "" {
				t.Fatalf("渠道 %s 受理后必须留下事件，错误 %v", ch, err)
			}
			waitWebhookEventProcessed(t, database, event.EventID)
			if ch == "wecomcs" && pulls.Load() != 1 {
				t.Fatalf("微信客服通知必须实际拉取一次，实际 %d 次", pulls.Load())
			}
			continue
		}
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"accepted":true`) {
			t.Errorf("渠道 %s 有入站适配器且身份有效，应实际受理：%d %s", ch, rec.Code, rec.Body.String())
		}
	}
}

func TestWebhookRoute_RejectsCrossAccountPayload(t *testing.T) {
	for _, channel := range []string{"whatsapp", "slack"} {
		t.Run(channel, func(t *testing.T) {
			g, _, database := newWebhookRouteEnv(t)
			identity := seedWebhookIdentifyAccount(t, database, channel, 41)
			accountDB := database.WithContext(tenant.WithTenantID(context.Background(), identity.TenantID))
			otherIdentity := &model.ChannelAccount{
				ID: 42, TenantID: identity.TenantID, GroupCode: channelgroup.LegacyChannelGroupCode(channel), Name: channel + " 另一回调账号",
				DataScope: "{}", IdentifyCode: "cid_d03_other_" + channel, Status: 1,
			}
			if err := accountDB.Create(otherIdentity).Error; err != nil {
				t.Fatalf("创建另一账号识别码失败: %v", err)
			}
			var body []byte
			var wantReason string
			switch channel {
			case "whatsapp":
				accounts := []model.WhatsAppCloudAccount{
					{ID: identity.ID, TenantID: identity.TenantID, AccountName: "d03-wa-a", PhoneNumberID: "106000000000041", WhatsAppBusinessID: "100000000000041", AccessToken: "d03-wa-a-token", Status: 1},
					{ID: otherIdentity.ID, TenantID: otherIdentity.TenantID, AccountName: "d03-wa-b", PhoneNumberID: "106000000000042", WhatsAppBusinessID: "100000000000041", AccessToken: "d03-wa-b-token", Status: 1},
				}
				if err := accountDB.Create(&accounts).Error; err != nil {
					t.Fatalf("创建两个真实 WhatsApp 账号失败: %v", err)
				}
				body = []byte(fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":%q,"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":%q},"messages":[{"from":"5511","id":"wamid.d03-cross-account","timestamp":"1700000000","type":"text","text":{"body":"拒绝跨账号消息"}}]}}]}]}`,
					accounts[1].WhatsAppBusinessID, accounts[1].PhoneNumberID))
				wantReason = "account binding: whatsapp phone_number_id does not match callback account"
			case "slack":
				accounts := []model.SlackAccount{
					{ID: identity.ID, TenantID: identity.TenantID, AccountName: "d03-slack-a", TeamID: "T-D03-A", Status: 1},
					{ID: otherIdentity.ID, TenantID: otherIdentity.TenantID, AccountName: "d03-slack-b", TeamID: "T-D03-B", Status: 1},
				}
				if err := accountDB.Create(&accounts).Error; err != nil {
					t.Fatalf("创建两个真实 Slack 账号失败: %v", err)
				}
				body = []byte(fmt.Sprintf(`{"type":"event_callback","event_id":"d03-cross-account-slack","team_id":%q,"event":{"type":"message","user":"U1","text":"拒绝跨账号消息","channel":"C1","ts":"1700000000.0042","channel_type":"im"}}`, accounts[1].TeamID))
				wantReason = "account binding: slack team_id does not match callback account"
			}
			rec := postWebhook(t, g, webhookIdentifyPath(channel, identity), body)
			var result struct {
				Accepted bool   `json:"accepted"`
				Reason   string `json:"reason"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusBadRequest || result.Accepted || result.Reason != wantReason {
				t.Fatalf("有效身份下跨账号载荷必须在绑定处拒绝，got %d %s，解析错误 %v", rec.Code, rec.Body.String(), err)
			}
			assertWebhookStoresEmpty(t, database)
		})
	}
}

func TestWebhookRoute_DingTalkStaticRouteBeatsGenericWildcard(t *testing.T) {
	g, _, _ := newWebhookRouteEnv(t)

	rec := postWebhook(t, g, "/api/webhook/dingtalk/1", []byte(`{"msgtype":"text"}`))
	if strings.Contains(rec.Body.String(), gateRejectMarker) {
		t.Fatalf("钉钉专用路由被通用通配截走了：响应来自能力闸而不是 DingTalkReceive → %d %s", rec.Code, rec.Body.String())
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "account not found") {
		t.Errorf("应命中 DingTalkAppService 的账号查询分支，got %d %s", rec.Code, rec.Body.String())
	}
}

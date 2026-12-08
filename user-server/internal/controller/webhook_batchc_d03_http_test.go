package controller

// 审计 D-03 的 HTTP 层收口。service 包内的用例只能证明 Receive 会拒，
// 这里补上真正对外的那一段：路由是否存在、状态码是不是 400、有没有把"下一步该用哪个入口"
// 带给渠道方；顺带坐实一件读码定不了的事——/api/webhook/dingtalk/:account_id 与
// 通用通配 /:channel/:account_id 在同一棵路由树上共存，谁拿到请求由静态段优先级决定。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// gateRejectMarker 通用路由能力闸的拒绝文案指纹。
const gateRejectMarker = "通用 webhook"

func newWebhookRouteEnv(t *testing.T) (*gin.Engine, *service.WebhookService, *gorm.DB) {
	t.Helper()
	useWebhookCustomEdition(t)
	// 不依赖退役验签豁免；真实身份必须由 channels/channel_accounts 提供。
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "")
	database := testutil.NewTestDB(t,
		&model.Channel{},
		&model.ChannelAccount{},
		&model.PlatformChannelAccount{},
		&model.WebhookEvent{},
		&model.MessageHub{},
		&model.InboxConversation{},
		&model.IntegrationAccount{},
		&model.DingTalkAppAccount{},
		&model.WhatsAppCloudAccount{},
		&model.SlackAccount{},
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

// TestWebhookRoute_NoAdapterChannelsGet400WithGuidance 无适配器渠道必须 400 且给出正确入口。
// 状态码是这里唯一的对外契约：回 200 就等于告诉渠道方"推送成功、不必重投"，
// 而消息既没进收件箱也不会被回复（这正是 D-03 的现场）。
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

// TestWebhookRoute_AdaptedChannelsNotCaughtByGate 反向闸：有适配器的渠道不能被能力闸一起拒了。
// 带有效识别码时必须实际受理非消息事件，不能用缺码 401 假证明能力闸放行。
func TestWebhookRoute_AdaptedChannelsNotCaughtByGate(t *testing.T) {
	g, _, database := newWebhookRouteEnv(t)

	for i, ch := range []string{"wecom", "whatsapp", "telegram", "qq", "feishu", "douyin", "tiktok",
		"wecomcs", "onebot", "slack", "wecombot", "custom"} {
		identity := seedWebhookIdentifyAccount(t, database, ch, uint(i+21))
		body := []byte(fmt.Sprintf(`{"event_id":"d03-ok-%s","event_type":"identity_probe","post_type":"meta_event"}`, ch))
		accountDB := database.WithContext(tenant.WithTenantID(context.Background(), identity.TenantID))
		switch ch {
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
		rec := postWebhook(t, g, webhookIdentifyPath(ch, identity), body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"accepted":true`) {
			t.Errorf("渠道 %s 有入站适配器且身份有效，应实际受理：%d %s", ch, rec.Code, rec.Body.String())
		}
	}
}

// TestWebhookRoute_RejectsCrossAccountPayload 有效识别码不能接收另一个真实账号的载荷。
// 必须在事件写入/排队前拒绝，不能靠异步派发失败或退役签名检查挡住串账号。
func TestWebhookRoute_RejectsCrossAccountPayload(t *testing.T) {
	for _, channel := range []string{"whatsapp", "slack"} {
		t.Run(channel, func(t *testing.T) {
			g, _, database := newWebhookRouteEnv(t)
			identity := seedWebhookIdentifyAccount(t, database, channel, 41)
			accountDB := database.WithContext(tenant.WithTenantID(context.Background(), identity.TenantID))
			otherIdentity := &model.ChannelAccount{
				ID: 42, TenantID: identity.TenantID, ChannelID: identity.ChannelID, Name: channel + " 另一回调账号",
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

// TestWebhookRoute_DingTalkStaticRouteBeatsGenericWildcard 证明钉钉专用回调没被通用通配截走：
// RegisterRoutes 里 `/:channel/:account_id` 先注册，`/dingtalk/:account_id` 后注册，
// 谁赢取决于 gin 的静态段优先级。若通用路由赢了，钉钉入站会整渠道被能力闸拒（400 + 指路文案）。
func TestWebhookRoute_DingTalkStaticRouteBeatsGenericWildcard(t *testing.T) {
	g, _, _ := newWebhookRouteEnv(t)

	rec := postWebhook(t, g, "/api/webhook/dingtalk/1", []byte(`{"msgtype":"text"}`))
	if strings.Contains(rec.Body.String(), gateRejectMarker) {
		t.Fatalf("钉钉专用路由被通用通配截走了：响应来自能力闸而不是 DingTalkReceive → %d %s", rec.Code, rec.Body.String())
	}
	// 账号未创建，专用 service 必须明确报 account not found；通用入口的缺码 401 不能假通过。
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "account not found") {
		t.Errorf("应命中 DingTalkAppService 的账号查询分支，got %d %s", rec.Code, rec.Body.String())
	}
}

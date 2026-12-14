package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLeadNotifySenderOptionsRouteRequiresAdminAndReturnsMinimalOptions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousTestMode := middleware.IsTestMode
	middleware.IsTestMode = false
	t.Cleanup(func() { middleware.IsTestMode = previousTestMode })
	previousTenantMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousTenantMode) })
	database := testutil.NewTestDB(t,
		&model.WeComAccount{}, &model.FeishuAccount{}, &model.TelegramAccount{},
		&model.LeadMiningNotifyRoute{}, &model.LeadNotifyOutbox{}, &model.LeadNotifyDelivery{},
	)
	accounts := []any{
		&model.WeComAccount{TenantID: 1, ID: 52, CorpID: "corp-private", CorpSecret: "wecom-secret", AgentID: 9, Status: 1},
		&model.FeishuAccount{TenantID: 1, ID: 65, AccountName: "线索飞书", AppID: "app-id", AppSecret: "feishu-secret", Status: 1},
		&model.TelegramAccount{TenantID: 1, ID: 72, AccountName: "线索 Telegram", BotToken: "telegram-secret", Status: 1},
	}
	for _, account := range accounts {
		if err := database.Create(account).Error; err != nil {
			t.Fatalf("创建发送应用失败：%v", err)
		}
	}

	admin := gin.New()
	setupLeadRoutes(admin.Group("/api", leadRouteRole("admin")))
	nonAdmin := gin.New()
	setupLeadRoutes(nonAdmin.Group("/api", leadRouteRole("user")))

	for _, scenario := range []struct {
		channel string
		want    string
	}{
		{channel: "wecom", want: `[{"id":52,"name":"corp-private / 应用 9"}]`},
		{channel: "feishu", want: `[{"id":65,"name":"线索飞书"}]`},
		{channel: "telegram", want: `[{"id":72,"name":"线索 Telegram"}]`},
	} {
		t.Run(scenario.channel, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/manage/leads/notify-senders?channel="+scenario.channel, nil)
			request = request.WithContext(tenant.WithTenantID(request.Context(), 1))
			recorder := httptest.NewRecorder()
			admin.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Fatalf("查询 %s 发送应用失败：status=%d body=%s", scenario.channel, recorder.Code, recorder.Body.String())
			}
			var envelope struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("响应无法解析：%v，body=%s", err, recorder.Body.String())
			}
			if envelope.Code != 0 || string(envelope.Data) != scenario.want {
				t.Fatalf("响应必须只有 id/name 选项数组，期望 %s，实际 code=%d data=%s", scenario.want, envelope.Code, envelope.Data)
			}
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/api/manage/leads/notify-senders?channel=wecom", nil)
	recorder := httptest.NewRecorder()
	nonAdmin.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("非管理员读取发送应用必须被拒绝，期望 403，实际 %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestLeadNotifySenderOptionsRouteRejectsUnsupportedChannel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousTestMode := middleware.IsTestMode
	middleware.IsTestMode = false
	t.Cleanup(func() { middleware.IsTestMode = previousTestMode })
	previousTenantMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previousTenantMode) })
	testutil.NewTestDB(t,
		&model.WeComAccount{}, &model.FeishuAccount{}, &model.TelegramAccount{},
		&model.LeadMiningNotifyRoute{}, &model.LeadNotifyOutbox{}, &model.LeadNotifyDelivery{},
	)
	router := gin.New()
	setupLeadRoutes(router.Group("/api", leadRouteRole("admin")))

	request := httptest.NewRequest(http.MethodGet, "/api/manage/leads/notify-senders?channel=in_app", nil)
	request = request.WithContext(tenant.WithTenantID(request.Context(), 1))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("不支持的渠道应返回 400，实际 %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func leadRouteRole(role string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Set("role", role)
		ctx.Next()
	}
}

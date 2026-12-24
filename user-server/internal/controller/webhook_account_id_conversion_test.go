package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// TestWebhookCallbackAccountIDConversion 验证方案 B 的核心：回调路径里的数字是
// **平台表主键**，而识别码解析出的是 channel_accounts.id，两者不同也必须都能认。
//
// 这是线上实测暴露的真实场景：telegram_accounts.id=9 的识别码属于
// channel_accounts.id=6，旧逻辑拿 9 与 6 直接比较，必然判成「识别码与路径账号冲突」，
// 该账号从识别码强制化起再没收到过一条消息（message_hub 里 293 条止于 11-17）。
func TestWebhookCallbackAccountIDConversion(t *testing.T) {
	useWebhookCustomEdition(t)
	database := testutil.NewTestDB(t,
		&model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
	)
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	channel := model.Channel{TenantID: 1, Code: "telegram", Name: "Telegram", Type: "group", Enabled: true}
	if err := system.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	// 故意让两套 ID 不同：渠道账号 6 ↔ 平台账号 9
	account := model.ChannelAccount{
		ID: 6, TenantID: 1, GroupCode: "telegram", Name: "错位号",
		DataScope: "{}", IdentifyCode: "cid_offset_case", Status: 1,
	}
	if err := system.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if err := system.Create(&model.PlatformChannelAccount{
		TenantID: 1, GroupCode: "telegram", PlatformAccountID: 9, ChannelAccountID: 6,
	}).Error; err != nil {
		t.Fatal(err)
	}

	svc := service.NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewWebhookController(svc).RegisterRoutes(engine)

	bind := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, nil)
		engine.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	// 路径写平台账号 ID（渠道专用页生成的回调地址就是这种）
	code, body := bind("/api/webhook/telegram/9?identify_code=" + url.QueryEscape(account.IdentifyCode))
	if code == http.StatusNotFound && containsAny(body, "identify code/account mismatch") {
		t.Fatalf("路径为平台账号 ID 时必须被接受，实际被拒: %d %s", code, body)
	}
	// 身份校验通过后，空 body 会被业务层拒成 400 "empty body" —— 那证明已经过了
	// basedCallbackTenant（身份闸只会回 401/404）。断言"没被身份闸拦下"才是本用例的判据。
	if containsAny(body, "identify code", "未关联平台账号", "unknown identify code") {
		t.Fatalf("路径为平台账号 ID 时不应被身份闸拦下，got %d %s", code, body)
	}
	if !containsAny(body, "empty body") {
		t.Fatalf("应走到业务层并因空 body 拒绝，got %d %s", code, body)
	}

	// 路径写渠道账号 ID（渠道账号页生成的回调地址）也应通过
	code, body = bind("/api/webhook/telegram/6?identify_code=" + url.QueryEscape(account.IdentifyCode))
	if containsAny(body, "identify code/account mismatch") {
		t.Fatalf("路径为渠道账号 ID 时也必须被接受，got %d %s", code, body)
	}

	// 完全无关的第三个数字必须拒绝
	code, body = bind("/api/webhook/telegram/777?identify_code=" + url.QueryEscape(account.IdentifyCode))
	if !containsAny(body, "identify code/account mismatch") {
		t.Fatalf("路径账号与识别码不符时必须 404，got %d %s", code, body)
	}

	// 没有映射行时必须明确拒绝，而不是拿同号账号顶替
	if err := system.Where("group_code = ? AND platform_account_id = ?", "telegram", 9).
		Delete(&model.PlatformChannelAccount{}).Error; err != nil {
		t.Fatal(err)
	}
	_, body = bind("/api/webhook/telegram/9?identify_code=" + url.QueryEscape(account.IdentifyCode))
	if !containsAny(body, "未关联平台账号") {
		t.Fatalf("缺映射时必须报「未关联平台账号」，got %s", body)
	}
}

// TestWebhookCallbackPlatformIDsStayDistinct 证明换算结果真的是平台账号 ID，
// 而不是把 channel_accounts.id 原样返回（后者正是待修的老行为）。
func TestWebhookCallbackPlatformIDsStayDistinct(t *testing.T) {
	useWebhookCustomEdition(t)
	database := testutil.NewTestDB(t,
		&model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
	)
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	channel := model.Channel{TenantID: 1, Code: "feishu", Name: "飞书", Type: "group", Enabled: true}
	if err := system.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{
		ID: 31, TenantID: 1, GroupCode: "feishu", Name: "飞书错位",
		DataScope: "{}", IdentifyCode: "cid_feishu_offset", Status: 1,
	}
	if err := system.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if err := system.Create(&model.PlatformChannelAccount{
		TenantID: 1, GroupCode: "feishu", PlatformAccountID: 77, ChannelAccountID: 31,
	}).Error; err != nil {
		t.Fatal(err)
	}

	svc := service.NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })

	ctx := tenant.WithTenantID(context.Background(), 1)
	got, err := svc.CallbackAccountID(ctx, service.ChannelFeishu, 31)
	if err != nil {
		t.Fatalf("换算失败: %v", err)
	}
	if got != 77 {
		t.Fatalf("必须换算成平台账号 77，实际 %d（直接用 31 就是老 bug）", got)
	}

	// 桥接渠道不换算：抖音的 account_id 本来就是 channel_accounts.id
	bridgeGot, err := svc.CallbackAccountID(ctx, service.WebhookChannel("douyin"), 31)
	if err != nil {
		t.Fatalf("桥接渠道换算不应报错: %v", err)
	}
	if bridgeGot != 31 {
		t.Fatalf("桥接渠道必须原样返回，实际 %d", bridgeGot)
	}
}

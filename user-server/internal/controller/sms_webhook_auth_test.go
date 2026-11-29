package controller

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	smssvc "hivemtk-user/internal/service/sms"

	"github.com/gin-gonic/gin"
)

// F-S032-01 / F-S032-02 回归：短信公开 webhook 必须验签，且租户归属必须
// 落在签名覆盖范围内。旧实现两个入口都能被匿名调用方写入任意租户。

func isolateSMSWebhookEnv(t *testing.T) {
	t.Helper()
	t.Setenv(smsDeliveryWebhookSecretEnv, "")
	t.Setenv(smsInboundWebhookSecretEnv, "")
	t.Setenv(legacyEmailWebhookSecretEnv, "")
	t.Setenv("APP_ENV", "production")
	t.Setenv("HIVEMTK_ENV", "")
	t.Setenv("GIN_MODE", "release")
}

func postSMSWebhook(t *testing.T, router *gin.Engine, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func signedSMSHeader(secret, tenantCode, body string) string {
	return "sha256=" + smsWebhookSignature(secret, tenantCode, []byte(body))
}

func TestVerifySMSWebhookSignature(t *testing.T) {
	const secret = "sms-webhook-test-secret"
	const tenantCode = "alpha"
	body := []byte(`{"messageId":"m-1","phone":"13800138000","status":"DELIVERED"}`)
	good := smsWebhookSignature(secret, tenantCode, body)

	cases := []struct {
		name      string
		secret    string
		tenant    string
		body      []byte
		signature string
		want      bool
	}{
		{name: "correct hex", secret: secret, tenant: tenantCode, body: body, signature: good, want: true},
		{name: "correct sha256 prefix", secret: secret, tenant: tenantCode, body: body, signature: "sha256=" + good, want: true},
		{name: "correct uppercase hex", secret: secret, tenant: tenantCode, body: body, signature: strings.ToUpper(good), want: true},
		{name: "wrong secret", secret: "other-secret", tenant: tenantCode, body: body, signature: good, want: false},
		{name: "tampered body", secret: secret, tenant: tenantCode, body: []byte(`{"messageId":"m-2"}`), signature: good, want: false},
		{name: "foreign tenant", secret: secret, tenant: "beta", body: body, signature: good, want: false},
		{name: "missing signature", secret: secret, tenant: tenantCode, body: body, signature: "", want: false},
		{name: "malformed hex", secret: secret, tenant: tenantCode, body: body, signature: "not-hex", want: false},
		{name: "empty secret", secret: "", tenant: tenantCode, body: body, signature: good, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := verifySMSWebhookSignature(tc.secret, tc.tenant, tc.body, tc.signature); got != tc.want {
				t.Fatalf("verifySMSWebhookSignature()=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestSmsDeliveryWebhook_FailClosedWhenSecretUnset(t *testing.T) {
	isolateSMSWebhookEnv(t)

	ctrl := NewSmsDeliveryTrackerController(nil)
	router := gin.New()
	router.POST("/sms/delivery/webhook", ctrl.Webhook)

	w := postSMSWebhook(t, router, "/sms/delivery/webhook",
		`{"messageId":"m-1","phone":"13800138000","status":"DELIVERED"}`, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("生产环境未配置 SMS_DELIVERY_WEBHOOK_SECRET 应 503，实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "未配置共享密钥") {
		t.Fatalf("应明确是本侧未配置：%s", w.Body.String())
	}
}

func TestSmsDeliveryWebhook_RejectsUnsignedAndWrongSignature(t *testing.T) {
	isolateSMSWebhookEnv(t)
	const secret = "delivery-secret"
	t.Setenv(smsDeliveryWebhookSecretEnv, secret)

	ctrl := NewSmsDeliveryTrackerController(nil)
	router := gin.New()
	router.POST("/sms/delivery/webhook", ctrl.Webhook)
	body := `{"messageId":"m-1","phone":"13800138000","status":"DELIVERED"}`

	unsigned := postSMSWebhook(t, router, "/sms/delivery/webhook", body, nil)
	if unsigned.Code != http.StatusUnauthorized {
		t.Fatalf("未签名请求应 401，实际 %d：%s", unsigned.Code, unsigned.Body.String())
	}

	wrong := postSMSWebhook(t, router, "/sms/delivery/webhook", body,
		map[string]string{smsWebhookSignatureHeader: signedSMSHeader("wrong-secret", "", body)})
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("错误签名应 401，实际 %d：%s", wrong.Code, wrong.Body.String())
	}
}

func TestSmsDeliveryWebhook_TenantCodeIsSigned(t *testing.T) {
	isolateSMSWebhookEnv(t)
	const secret = "delivery-secret"
	t.Setenv(smsDeliveryWebhookSecretEnv, secret)

	ctrl := NewSmsDeliveryTrackerController(nil)
	router := gin.New()
	router.POST("/sms/delivery/webhook", ctrl.Webhook)
	body := `{"messageId":"m-1","phone":"13800138000","status":"DELIVERED"}`

	// 为租户 alpha 签的报文，换 ?tenant_code=beta 重放必须失败。
	header := signedSMSHeader(secret, "alpha", body)
	foreign := postSMSWebhook(t, router, "/sms/delivery/webhook?tenant_code=beta", body,
		map[string]string{smsWebhookSignatureHeader: header})
	if foreign.Code != http.StatusUnauthorized {
		t.Fatalf("跨租户重放应 401（租户短码必须进签名），实际 %d：%s", foreign.Code, foreign.Body.String())
	}

	// 签名与租户一致时通过鉴权；服务未初始化 ⇒ 503，证明没有停在 401。
	same := postSMSWebhook(t, router, "/sms/delivery/webhook?tenant_code=alpha", body,
		map[string]string{smsWebhookSignatureHeader: header})
	if same.Code != http.StatusServiceUnavailable || !strings.Contains(same.Body.String(), "服务未初始化") {
		t.Fatalf("正确签名应越过验签（到服务层 503），实际 %d：%s", same.Code, same.Body.String())
	}
}

func TestSmsDeliveryWebhook_DevEnvironmentAllowsUnsetSecret(t *testing.T) {
	isolateSMSWebhookEnv(t)
	t.Setenv("APP_ENV", "development")

	ctrl := NewSmsDeliveryTrackerController(nil)
	router := gin.New()
	router.POST("/sms/delivery/webhook", ctrl.Webhook)

	w := postSMSWebhook(t, router, "/sms/delivery/webhook",
		`{"messageId":"m-1","phone":"13800138000","status":"DELIVERED"}`, nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "服务未初始化") {
		t.Fatalf("显式开发环境未配置密钥应放行到服务层（503），实际 %d：%s", w.Code, w.Body.String())
	}
}

func TestSmsInboundWebhook_RejectsUnsignedAndWrongSignature(t *testing.T) {
	isolateSMSWebhookEnv(t)
	const secret = "inbound-secret"
	t.Setenv(smsInboundWebhookSecretEnv, secret)

	database := testutil.NewTestDB(t, &model.SmsUnsubscribe{})
	svc := smssvc.NewSmsUnsubscribeService(repository.NewSmsUnsubscribeRepository(database))
	ctrl := NewSmsUnsubscribeController(svc)
	router := gin.New()
	router.POST("/sms/webhook/inbound", ctrl.InboundSmsWebhook)
	body := `{"phone":"13800138001","content":"TD"}`

	unsigned := postSMSWebhook(t, router, "/sms/webhook/inbound", body, nil)
	if unsigned.Code != http.StatusUnauthorized {
		t.Fatalf("未签名请求应 401，实际 %d：%s", unsigned.Code, unsigned.Body.String())
	}

	wrong := postSMSWebhook(t, router, "/sms/webhook/inbound", body,
		map[string]string{smsWebhookSignatureHeader: signedSMSHeader("wrong-secret", "", body)})
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("错误签名应 401，实际 %d：%s", wrong.Code, wrong.Body.String())
	}

	var count int64
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SmsUnsubscribe{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("验签失败不得产生任何写入，实际 %d 行", count)
	}
}

func TestSmsInboundWebhook_SignedTenantOnly(t *testing.T) {
	isolateSMSWebhookEnv(t)
	const secret = "inbound-secret"
	t.Setenv(smsInboundWebhookSecretEnv, secret)

	prevMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prevMode) })

	database := testutil.NewTestDB(t, &model.Tenant{}, &model.SmsUnsubscribe{})
	alpha := &model.Tenant{Code: "alpha", Name: "租户 A"}
	beta := &model.Tenant{Code: "beta", Name: "租户 B"}
	if err := database.Create(alpha).Error; err != nil {
		t.Fatalf("create tenant alpha: %v", err)
	}
	if err := database.Create(beta).Error; err != nil {
		t.Fatalf("create tenant beta: %v", err)
	}

	svc := smssvc.NewSmsUnsubscribeService(repository.NewSmsUnsubscribeRepository(database))
	ctrl := NewSmsUnsubscribeController(svc)
	router := gin.New()
	router.POST("/sms/webhook/inbound", ctrl.InboundSmsWebhook)

	body := `{"phone":"13800138002","content":"TD","tenant_code":"beta"}`
	alphaSigned := signedSMSHeader(secret, "alpha", body)

	// 为 alpha 签的报文换成 beta 的 tenant_code：签名失效，零写入。
	foreign := postSMSWebhook(t, router, "/sms/webhook/inbound?tenant_code=beta", body,
		map[string]string{smsWebhookSignatureHeader: alphaSigned})
	if foreign.Code != http.StatusUnauthorized {
		t.Fatalf("跨租户重放应 401，实际 %d：%s", foreign.Code, foreign.Body.String())
	}
	var count int64
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.SmsUnsubscribe{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("跨租户重放不得写入，实际 %d 行", count)
	}

	// 正确签名：写入 alpha；body 里的 tenant_code=beta 不得被信任。
	ok := postSMSWebhook(t, router, "/sms/webhook/inbound?tenant_code=alpha", body,
		map[string]string{smsWebhookSignatureHeader: alphaSigned})
	if ok.Code != http.StatusOK {
		t.Fatalf("正确签名应 200，实际 %d：%s", ok.Code, ok.Body.String())
	}
	var row model.SmsUnsubscribe
	if err := database.WithContext(tenant.WithTenantID(context.Background(), alpha.ID)).Where("phone = ?", "13800138002").First(&row).Error; err != nil {
		t.Fatalf("查询退订记录: %v", err)
	}
	if row.TenantID != alpha.ID {
		t.Fatalf("租户归属应由签名覆盖的 tenant_code 决定（alpha=%d），实际 %d（body tenant_code 被信任了？）",
			alpha.ID, row.TenantID)
	}
}

func TestSmsInboundWebhook_LegacySharedSecretSingleTenant(t *testing.T) {
	isolateSMSWebhookEnv(t)
	t.Setenv(smsInboundWebhookSecretEnv, "")
	t.Setenv(legacyEmailWebhookSecretEnv, "legacy-secret")

	database := testutil.NewTestDB(t, &model.SmsUnsubscribe{})
	svc := smssvc.NewSmsUnsubscribeService(repository.NewSmsUnsubscribeRepository(database))
	ctrl := NewSmsUnsubscribeController(svc)
	router := gin.New()
	router.POST("/sms/webhook/inbound", ctrl.InboundSmsWebhook)

	wrong := postSMSWebhook(t, router, "/sms/webhook/inbound", `{invalid`,
		map[string]string{"X-Webhook-Secret": "wrong"})
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("旧共享口令错误应 401，实际 %d：%s", wrong.Code, wrong.Body.String())
	}

	// 正确口令 + 非法 JSON ⇒ 400（越过鉴权、停在绑定），证明兼容路径仍可用。
	ok := postSMSWebhook(t, router, "/sms/webhook/inbound", `{invalid`,
		map[string]string{"X-Webhook-Secret": "legacy-secret"})
	if ok.Code != http.StatusBadRequest {
		t.Fatalf("正确旧共享口令应到绑定阶段 400，实际 %d：%s", ok.Code, ok.Body.String())
	}
}

func TestExportUnsubscribes_NeutralizesCSVFormula(t *testing.T) {
	isolateSMSWebhookEnv(t)

	database := testutil.NewTestDB(t, &model.SmsUnsubscribe{})
	rows := []model.SmsUnsubscribe{
		{Phone: "=1+1", Reason: "+cmd|' /C calc'!A0", SourceMessageID: "@SUM(1,1)", KeywordMatched: "TD"},
		{Phone: "13800138003", Reason: "-2+3", SourceMessageID: "\tTD", KeywordMatched: "TD"},
		{Phone: "13800138004", Reason: "正常退订", SourceMessageID: "msg-4", KeywordMatched: "TD"},
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatalf("seed unsubscribes: %v", err)
	}

	svc := smssvc.NewSmsUnsubscribeService(repository.NewSmsUnsubscribeRepository(database))
	ctrl := NewSmsUnsubscribeController(svc)
	router := gin.New()
	router.GET("/sms/unsubscribe/export", ctrl.ExportUnsubscribes)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sms/unsubscribe/export", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("export 应 200，实际 %d：%s", w.Code, w.Body.String())
	}

	raw := w.Body.Bytes()
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("解析导出 CSV: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("want 4 行（表头+3 条），got %d: %v", len(records), records)
	}

	byPhone := map[string][]string{}
	for _, rec := range records[1:] {
		byPhone[rec[0]] = rec
	}
	first, ok := byPhone["'=1+1"]
	if !ok {
		t.Fatalf("phone 单元格未被中和，导出内容：%v", records[1:])
	}
	if first[1] != "'+cmd|' /C calc'!A0" {
		t.Errorf("reason 未被中和：%q", first[1])
	}
	if first[3] != "'@SUM(1,1)" {
		t.Errorf("source_message_id 未被中和：%q", first[3])
	}
	second, ok := byPhone["13800138003"]
	if !ok {
		t.Fatalf("第二行缺失：%v", records[1:])
	}
	if second[1] != "'-2+3" || second[3] != "'\tTD" {
		t.Errorf("minus/tab 前缀未中和：reason=%q source=%q", second[1], second[3])
	}
	if third, ok := byPhone["13800138004"]; !ok || third[1] != "正常退订" {
		t.Errorf("普通文本不应被改写：%v", third)
	}
}

func TestSanitizeCSVField(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"13800138000": "13800138000",
		"=1+1":        "'=1+1",
		"+1":          "'+1",
		"-1":          "'-1",
		"@x":          "'@x",
		"\tx":         "'\tx",
		"\rx":         "'\rx",
	}
	for in, want := range cases {
		if got := sanitizeCSVField(in); got != want {
			t.Errorf("sanitizeCSVField(%q)=%q, want %q", in, got, want)
		}
	}
}

func TestSmsInboundWebhook_MultiTenantRejectsLegacySecret(t *testing.T) {
	isolateSMSWebhookEnv(t)
	t.Setenv(smsInboundWebhookSecretEnv, "")
	t.Setenv(legacyEmailWebhookSecretEnv, "legacy-secret")

	prevMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prevMode) })

	ctrl := NewSmsUnsubscribeController(nil)
	router := gin.New()
	router.POST("/sms/webhook/inbound", ctrl.InboundSmsWebhook)

	w := postSMSWebhook(t, router, "/sms/webhook/inbound", `{"phone":"13800138005","content":"TD"}`,
		map[string]string{"X-Webhook-Secret": "legacy-secret"})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("多租户模式只认专用 HMAC 密钥，旧共享口令应 503，实际 %d：%s", w.Code, w.Body.String())
	}
}

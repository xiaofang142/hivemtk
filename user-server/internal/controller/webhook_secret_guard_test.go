package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	emailsvc "hivemtk-user/internal/service/email"
	smssvc "hivemtk-user/internal/service/sms"

	"github.com/gin-gonic/gin"
)

// F-S029-01 回归：公开邮件/短信 webhook 的共享密钥必须 fail-closed。
//
// 旧缺陷：EMAIL_WEBHOOK_SECRET 为空时 verifyWebhookSharedSecret 直接返回 true，
// 默认部署（.env 里没有该变量）等于允许匿名写入打开/退订/DNC 数据。本文件把
// 「未配置 ⇒ 503（非开发环境）」与「配了但对不上 ⇒ 401」「配对了 ⇒ 放行」三种
// 结果都钉住，防止有人把 fail-open 当兼容性改回去。

// isolateWebhookSecretEnv 固定环境判定：APP_ENV=production 优先于
// HIVEMTK_ENV/GIN_MODE，确保用例不受本机 .env / shell 环境影响。
func isolateWebhookSecretEnv(t *testing.T) {
	t.Helper()
	t.Setenv(emailWebhookSecretEnv, "")
	// F-S032 并行车道给上行短信加了专用 HMAC 密钥；本文件的短信用例刻意走
	// 「未配专用密钥 ⇒ 旧 EMAIL_WEBHOOK_SECRET 共享口令」的兼容分支，先清掉它。
	t.Setenv("SMS_INBOUND_WEBHOOK_SECRET", "")
	t.Setenv("APP_ENV", "production")
	t.Setenv("HIVEMTK_ENV", "")
	t.Setenv("GIN_MODE", "release")
}

func doWebhook(t *testing.T, router *gin.Engine, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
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

func TestCheckWebhookSharedSecret_UnsetFailsClosedOutsideDevelopment(t *testing.T) {
	isolateWebhookSecretEnv(t)

	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/email/track/webhook/postmark", nil)

	if got := checkWebhookSharedSecret(ctx); got != webhookSecretUnset {
		t.Fatalf("未配置密钥且非开发环境应返回 unset，实际 %v ⇒ webhook 回到了 fail-open", got)
	}
}

func TestCheckWebhookSharedSecret_UnsetAllowedOnlyInExplicitDevelopment(t *testing.T) {
	isolateWebhookSecretEnv(t)
	t.Setenv("APP_ENV", "development")

	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/email/track/webhook/postmark", nil)

	if got := checkWebhookSharedSecret(ctx); got != webhookSecretOK {
		t.Fatalf("显式开发环境未配置密钥应放行（本地联调），实际 %v", got)
	}
}

func TestCheckWebhookSharedSecret_Compare(t *testing.T) {
	isolateWebhookSecretEnv(t)
	t.Setenv(emailWebhookSecretEnv, "s3cret-shared-value")

	cases := []struct {
		name   string
		header string
		want   webhookSecretCheck
	}{
		{name: "missing header", header: "", want: webhookSecretMismatch},
		{name: "wrong secret", header: "not-the-secret", want: webhookSecretMismatch},
		{name: "prefix of secret", header: "s3cret", want: webhookSecretMismatch},
		{name: "correct secret", header: "s3cret-shared-value", want: webhookSecretOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/api/email/track/webhook/postmark", nil)
			if tc.header != "" {
				ctx.Request.Header.Set("X-Webhook-Secret", tc.header)
			}
			if got := checkWebhookSharedSecret(ctx); got != tc.want {
				t.Fatalf("header=%q: got %v want %v", tc.header, got, tc.want)
			}
		})
	}
}

func TestEmailWebhookHandlers_FailClosedWhenSecretUnset(t *testing.T) {
	isolateWebhookSecretEnv(t)

	ctrl := NewEmailOpenTrackerController(emailsvc.NewEmailOpenTrackerService(nil, nil))
	router := gin.New()
	router.POST("/postmark", ctrl.PostmarkWebhook)
	router.POST("/sendcloud", ctrl.SendCloudWebhook)

	for _, path := range []string{"/postmark", "/sendcloud"} {
		w := doWebhook(t, router, path, nil, `{"Recipient":"victim@example.com","RecordType":"hardbounce"}`)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s 未配置密钥应 503，实际 %d：%s", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "未配置共享密钥") {
			t.Errorf("%s 应说明是本侧未配置（区别于 401 凭据错误）：%s", path, w.Body.String())
		}
	}
}

func TestEmailWebhookHandlers_RejectWrongSecret(t *testing.T) {
	isolateWebhookSecretEnv(t)
	t.Setenv(emailWebhookSecretEnv, "right-secret")

	ctrl := NewEmailOpenTrackerController(emailsvc.NewEmailOpenTrackerService(nil, nil))
	router := gin.New()
	router.POST("/postmark", ctrl.PostmarkWebhook)
	router.POST("/sendcloud", ctrl.SendCloudWebhook)

	headers := map[string]string{"X-Webhook-Secret": "wrong-secret"}
	for _, path := range []string{"/postmark", "/sendcloud"} {
		w := doWebhook(t, router, path, headers, `{}`)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s 密钥错误应 401，实际 %d：%s", path, w.Code, w.Body.String())
		}
	}
}

func TestEmailWebhookHandlers_AcceptCorrectSecret(t *testing.T) {
	isolateWebhookSecretEnv(t)
	t.Setenv(emailWebhookSecretEnv, "right-secret")

	ctrl := NewEmailOpenTrackerController(emailsvc.NewEmailOpenTrackerService(nil, nil))
	router := gin.New()
	router.POST("/postmark", ctrl.PostmarkWebhook)
	router.POST("/sendcloud", ctrl.SendCloudWebhook)

	headers := map[string]string{"X-Webhook-Secret": "right-secret"}
	for _, path := range []string{"/postmark", "/sendcloud"} {
		// 非法 JSON：通过鉴权后应在绑定阶段 400，借此证明"没有停在 401/503"。
		w := doWebhook(t, router, path, headers, `{invalid`)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 正确密钥应通过鉴权并到绑定阶段（400），实际 %d：%s", path, w.Code, w.Body.String())
		}
	}
}

func TestSmsInboundWebhook_FailClosedWhenSecretUnset(t *testing.T) {
	isolateWebhookSecretEnv(t)

	ctrl := NewSmsUnsubscribeController(smssvc.NewSmsUnsubscribeService(nil))
	router := gin.New()
	router.POST("/inbound", ctrl.InboundSmsWebhook)

	w := doWebhook(t, router, "/inbound", nil, `{"phone":"13800138000","content":"TD"}`)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("未配置密钥应 503，实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "未配置共享密钥") {
		t.Errorf("应说明是本侧未配置：%s", w.Body.String())
	}
}

func TestSmsInboundWebhook_RejectWrongAndAcceptCorrectSecret(t *testing.T) {
	isolateWebhookSecretEnv(t)
	t.Setenv(emailWebhookSecretEnv, "right-secret")

	ctrl := NewSmsUnsubscribeController(smssvc.NewSmsUnsubscribeService(nil))
	router := gin.New()
	router.POST("/inbound", ctrl.InboundSmsWebhook)

	wrong := doWebhook(t, router, "/inbound", map[string]string{"X-Webhook-Secret": "wrong"},
		`{"phone":"13800138000","content":"TD"}`)
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("密钥错误应 401，实际 %d：%s", wrong.Code, wrong.Body.String())
	}

	// 正确密钥 + 非法 JSON ⇒ 400（绑定失败），证明已越过鉴权且未触达 service。
	ok := doWebhook(t, router, "/inbound", map[string]string{"X-Webhook-Secret": "right-secret"}, `{invalid`)
	if ok.Code != http.StatusBadRequest {
		t.Fatalf("正确密钥应通过鉴权并到绑定阶段（400），实际 %d：%s", ok.Code, ok.Body.String())
	}
}

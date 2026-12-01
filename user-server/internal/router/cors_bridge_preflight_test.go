package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
)

// /api/channelbus/* 使用渠道识别码而非用户 Authorization 认身份，而浏览器发 X-Channel-Identify-Code 头
// 之前必须先过预检。预检响应里没有这枚头，请求在预检阶段就被浏览器拦下，调用方拿到的报错与
// 「凭证不对」长得完全不同，会被当成服务端故障。这条契约只有浏览器能观察到，所以钉在装配层。

// preflight 是一次预检的读数：状态码、按逗号拆开并去空白的允许头集合、来源回显与 Vary。
type preflight struct {
	code             int
	allowHeaders     map[string]bool
	allowOrigin      string
	allowCredentials string
	vary             string
}

// optionsProbe 打一枚不带任何凭证的预检请求。
func optionsProbe(t *testing.T, r *gin.Engine, target, origin, method string) preflight {
	t.Helper()
	req := httptest.NewRequest(http.MethodOptions, target, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Access-Control-Request-Method", method)
	req.Header.Set("Access-Control-Request-Headers", "Content-Type,X-Channel-Identify-Code")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	raw := w.Header().Get("Access-Control-Allow-Headers")
	if raw == "" {
		t.Fatalf("预检响应没写 Access-Control-Allow-Headers（状态码 %d），后面的成员断言将无牙", w.Code)
	}
	set := map[string]bool{}
	for _, h := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(h); s != "" {
			set[s] = true
		}
	}
	return preflight{
		code:             w.Code,
		allowHeaders:     set,
		allowOrigin:      w.Header().Get("Access-Control-Allow-Origin"),
		allowCredentials: w.Header().Get("Access-Control-Allow-Credentials"),
		vary:             strings.Join(w.Header().Values("Vary"), ","),
	}
}

func setupWithBridgeRoutes(t *testing.T) *gin.Engine {
	t.Helper()
	database := testutil.NewTestDB(t)
	dbutil.SetTestDB(database)
	t.Cleanup(func() { dbutil.SetTestDB(nil) })

	gin.SetMode(gin.TestMode)
	r := gin.New()
	Setup(r, database)

	registered := false
	for _, ri := range r.Routes() {
		if ri.Method == http.MethodGet && ri.Path == "/api/channelbus/outbox" {
			registered = true
			break
		}
	}
	if !registered {
		t.Fatal("GET /api/channelbus/outbox 未注册，靶子失效（桥接路由整组没挂上，换真实存在的口再来）")
	}
	return r
}

// TestCorsPreflightAdvertisesIdentifyCodeHeader 预检必须把 X-Channel-Identify-Code 列进允许头，
// 同时保留 JSON 与用户 JWT 的允许头；桥接出站现使用 HTTP 轮询。
func TestCorsPreflightAdvertisesIdentifyCodeHeader(t *testing.T) {
	r := setupWithBridgeRoutes(t)

	pf := optionsProbe(t, r, "http://localhost:8204/api/channelbus/outbox", "http://other.example", http.MethodGet)
	if pf.code != http.StatusNoContent {
		t.Errorf("预检返回 %d，期望 204 ⇒ CORS 层没有在鉴权前接住 OPTIONS", pf.code)
	}
	for _, want := range []string{"X-Channel-Identify-Code", "Content-Type", "Authorization"} {
		if !pf.allowHeaders[want] {
			t.Errorf("允许头里没有 %s，浏览器会在预检阶段拦掉带这枚头的请求", want)
		}
	}
	// 反向对账：成员判定不是「整串里含子串」，否则随便一个更长的名字也能把它判绿。
	if pf.allowHeaders["X-Channel-Identify-Code-Not-Advertised"] {
		t.Errorf("允许头集合里出现了没登记的哨兵头，拆开后的成员判定已经不可信")
	}
}

// TestCorsPreflightAdvertisesWidgetHeaders 前台聊天窗的身份与 JSON 请求头必须在允许头里：
// /api/chat/public/* 用 X-Channel-Identify-Code 认账号、用 X-Chat-Visitor-Id 与 token 校验会话归属。
// 仓库自带的 iframe 窗与 API 同源、走不到预检，所以这格在现网
// 不会红；它守的是 ADR-011 §6.2 那种「接入方自建前端 + CORS_ALLOW_ORIGINS_USER 放行来源」
// 的部署——那种页面一旦放行来源却漏登记允许头，请求死在预检，而调用方读到的形态像服务端故障。
// 反向那腿同样要紧：机器侧凭证/签名头不许被顺手加进来，否则等于把它们的可达面摊给
// 任意被放行的浏览器来源。
func TestCorsPreflightAdvertisesWidgetHeaders(t *testing.T) {
	r := setupWithBridgeRoutes(t)

	pf := optionsProbe(t, r, "http://localhost:8204/api/chat/public/sessions", "http://console.example", http.MethodPost)
	if pf.code != http.StatusNoContent {
		t.Fatalf("预检返回 %d，期望 204", pf.code)
	}
	for _, want := range []string{"X-Channel-Identify-Code", "X-Chat-Visitor-Id", "X-Chat-Visitor-Token", "Content-Type"} {
		if !pf.allowHeaders[want] {
			t.Errorf("允许头里没有 %s，跨源的聊天窗调用会在预检阶段被浏览器拦掉", want)
		}
	}
	// 这些只该出现在「预检答不答复」之外的机器侧：加进允许头没有任何浏览器调用方需要它，
	// 只会扩大凭证的可达面。
	for _, mustNot := range []string{"X-Knowledge-Token", "X-Ingress-Secret", "X-Webhook-Secret", "X-API-KEY"} {
		if pf.allowHeaders[mustNot] {
			t.Errorf("允许头里出现了机器侧凭证头 %s，它没有浏览器调用方，不该被登记", mustNot)
		}
	}
}

// TestCorsPreflightAnswersBeforeAuth 管理台口（auth 组）的预检同样不得要求凭证：
// 浏览器按规范发预检时不会带 Authorization / Cookie，若这层漏到鉴权中间件后面，
// 管理台一整个跨源场景都会以 401 形态死在预检上。
func TestCorsPreflightAnswersBeforeAuth(t *testing.T) {
	r := setupWithBridgeRoutes(t)

	req := httptest.NewRequest(http.MethodOptions, "http://localhost:8204/api/menus", nil)
	req.Header.Set("Origin", "http://other.example")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", "X-Channel-Identify-Code")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code == http.StatusUnauthorized || w.Code == http.StatusForbidden {
		t.Errorf("不带凭证的预检被打到 %d ⇒ 预检没在鉴权之前接住", w.Code)
	}
	if w.Code != http.StatusNoContent {
		t.Errorf("预检返回 %d，期望 204", w.Code)
	}
}

// TestCorsPreflightEchoesAllowlistedOrigin 列入白名单的网页来源要被回显 Allow-Origin、带 Vary，
// 且允许头里必须有 X-Channel-Identify-Code——只回显来源却漏了这枚头，浏览器照样把请求拦在预检。
// 来源白名单是 init 时读 env 的包级变量，这里就地换掉并在 Cleanup 里成对还原。
func TestCorsPreflightEchoesAllowlistedOrigin(t *testing.T) {
	r := setupWithBridgeRoutes(t)

	const listed = "http://console.example"
	before := allowedCORSOrigins
	allowedCORSOrigins = []string{listed}
	t.Cleanup(func() { allowedCORSOrigins = before })

	pf := optionsProbe(t, r, "http://localhost:8204/api/channelbus/outbox", listed, http.MethodGet)
	if pf.code != http.StatusNoContent {
		t.Fatalf("白名单来源的预检返回 %d，期望 204", pf.code)
	}
	if pf.allowOrigin != listed {
		t.Errorf("白名单来源 %q 未被回显（实际 %q）", listed, pf.allowOrigin)
	}
	if pf.allowCredentials != "true" {
		t.Errorf("白名单来源未允许携带凭据（实际 %q）", pf.allowCredentials)
	}
	if !strings.Contains(pf.vary, "Origin") {
		t.Errorf("回显了来源却没带 Vary: Origin（实际 %q），共享缓存会把一个来源的响应发给别的来源", pf.vary)
	}
	if !pf.allowHeaders["X-Channel-Identify-Code"] {
		t.Error("已放行来源却没允许 X-Channel-Identify-Code，带凭证头的请求仍会被浏览器拦在预检")
	}

	// 没列进来的来源不得回显：否则「任意来源 + 允许自定义凭证头」等于把桥接口开放给任何网页。
	// 这一腿也自证上面那枚夹具真参与了判定——同一个口，列进去的回显、没列进去的不回显。
	unlisted := optionsProbe(t, r, "http://localhost:8204/api/channelbus/outbox", "http://not-allowlisted.example", http.MethodGet)
	if unlisted.allowOrigin != "" || unlisted.allowCredentials != "" {
		t.Errorf("未列入白名单的来源被允许：origin=%q credentials=%q", unlisted.allowOrigin, unlisted.allowCredentials)
	}
}

// 当前 gateway/outbox 没有旧 SSE 的同源来源回显特例，仍以来源白名单决定 CORS 回显。
// 同源访问本身不依赖 CORS；空白名单不应因此放行其他网页来源。
func TestCorsPollingPreflightRequiresAllowlistedOrigin(t *testing.T) {
	r := setupWithBridgeRoutes(t)

	before := allowedCORSOrigins
	t.Cleanup(func() { allowedCORSOrigins = before })

	const origin = "http://localhost:8204"
	for _, tc := range []struct {
		path   string
		method string
	}{
		{path: "/api/channelbus/outbox", method: http.MethodGet},
		{path: "/api/channelbus/gateway", method: http.MethodPost},
	} {
		t.Run(tc.path, func(t *testing.T) {
			allowedCORSOrigins = nil
			pf := optionsProbe(t, r, origin+tc.path, origin, tc.method)
			if pf.code != http.StatusNoContent || pf.allowOrigin != "" || pf.allowCredentials != "" {
				t.Errorf("空白名单应只答复预检而不回显来源：status=%d origin=%q credentials=%q", pf.code, pf.allowOrigin, pf.allowCredentials)
			}
			allowedCORSOrigins = []string{origin}
			pf = optionsProbe(t, r, origin+tc.path, origin, tc.method)
			if pf.code != http.StatusNoContent || pf.allowOrigin != origin || pf.allowCredentials != "true" {
				t.Errorf("登记来源后应答复预检并允许凭据：status=%d origin=%q credentials=%q", pf.code, pf.allowOrigin, pf.allowCredentials)
			}
		})
	}
}

// 扩展来源必须逐字命中专用白名单，空配置、其他扩展及相似前缀均拒绝回显。
func TestCorsExtensionPreflightRequiresAllowlist(t *testing.T) {
	r := setupWithBridgeRoutes(t)
	const extension = "chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, tc := range []struct {
		name   string
		listed string
		origin string
		allow  bool
	}{
		{name: "空配置", origin: extension},
		{name: "其他扩展", listed: "chrome-extension://bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", origin: extension},
		{name: "精确登记", listed: extension, origin: extension, allow: true},
		{name: "相似前缀", listed: extension, origin: extension + "evil"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CORS_ALLOWED_EXTENSIONS", tc.listed)
			pf := optionsProbe(t, r, "http://localhost:8204/api/channelbus/outbox", tc.origin, http.MethodGet)
			if pf.code != http.StatusNoContent {
				t.Fatalf("扩展预检回 HTTP %d，期望 204", pf.code)
			}
			if tc.allow {
				if pf.allowOrigin != tc.origin || pf.allowCredentials != "true" || !strings.Contains(pf.vary, "Origin") {
					t.Errorf("登记扩展缺少来源/凭据/Vary 回显：%+v", pf)
				}
			} else if pf.allowOrigin != "" || pf.allowCredentials != "" {
				t.Errorf("未登记扩展被允许：origin=%q credentials=%q", pf.allowOrigin, pf.allowCredentials)
			}
		})
	}
}

// CORS 只解决浏览器来源可读性，预检通过不能替代实际请求的识别码鉴权。
func TestCorsAllowlistedOriginDoesNotBypassIdentity(t *testing.T) {
	r := setupWithBridgeRoutes(t)
	const origin = "http://console.example"
	before := allowedCORSOrigins
	allowedCORSOrigins = []string{origin}
	t.Cleanup(func() { allowedCORSOrigins = before })
	pf := optionsProbe(t, r, "http://localhost:8204/api/chat/public/sessions/active", origin, http.MethodGet)
	if pf.code != http.StatusNoContent || pf.allowOrigin != origin {
		t.Fatalf("正控制预检未通过：status=%d origin=%q", pf.code, pf.allowOrigin)
	}
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8204/api/chat/public/sessions/active", nil)
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Chat-Visitor-Id", "v_cors_without_identity")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("白名单来源无识别码回 HTTP %d，期望 401: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != origin {
		t.Errorf("实际请求未经过白名单 CORS 层：origin=%q", got)
	}
}

package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// stubIdentifyResolver 是识别码解析器的测试替身。
type stubIdentifyResolver struct {
	acc *ChannelAccountView
	err error
	got string // 记录收到的识别码，供断言来源优先级
}

func (s *stubIdentifyResolver) ResolveChannelAccountByIdentifyCode(_ context.Context, code string) (*ChannelAccountView, error) {
	s.got = code
	return s.acc, s.err
}

func newIdentifyTestRouter(r IdentifyCodeResolver) *gin.Engine {
	gin.SetMode(gin.TestMode)
	SetIdentifyCodeResolver(r)
	e := gin.New()
	e.Use(IdentifyCodeResolve())
	e.GET("/probe", func(c *gin.Context) {
		acc, _ := c.Get("channel_account")
		c.JSON(http.StatusOK, gin.H{"account_id": c.GetUint("channel_account_id"), "got": acc != nil})
	})
	e.POST("/probe", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{}) })
	e.GET("/channel/:identify_code/info", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{}) })
	return e
}

func activeAccount() *ChannelAccountView {
	return &ChannelAccountView{AccountID: 42, ChannelID: 101, ChatChannelID: "display-uuid", TenantID: 1, IdentifyCode: "cwc_ok", Active: true}
}

// TestIdentifyCodeResolve_RejectsMissing 无识别码必须 401，且**不得回落 default 渠道**。
// 回落会把「配置漏了」伪装成「用了别人的渠道」，比报错更危险。
func TestIdentifyCodeResolve_RejectsMissing(t *testing.T) {
	stub := &stubIdentifyResolver{acc: activeAccount()}
	r := newIdentifyTestRouter(stub)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("无识别码应 401，实际 %d（回落 default 会让漏配静默生效）", w.Code)
	}
	if stub.got != "" {
		t.Errorf("无识别码时不该调用解析器，实际收到 %q", stub.got)
	}
	if !strings.Contains(w.Body.String(), "缺少渠道识别码") {
		t.Errorf("错误信息应指明缺失的凭证，实际: %s", w.Body.String())
	}
}

// TestIdentifyCodeResolve_RejectsInvalid 无效识别码 401。
func TestIdentifyCodeResolve_RejectsInvalid(t *testing.T) {
	stub := &stubIdentifyResolver{err: errors.New("not found")}
	r := newIdentifyTestRouter(stub)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("X-Channel-Identify-Code", "cwc_bad")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("无效识别码应 401，实际 %d", w.Code)
	}
}

// TestIdentifyCodeResolve_RejectsDisabled 停用渠道 403（不是 401，语义不同）。
func TestIdentifyCodeResolve_RejectsDisabled(t *testing.T) {
	stub := &stubIdentifyResolver{acc: &ChannelAccountView{AccountID: 42, ChannelID: 42, TenantID: 1, Active: false}}
	r := newIdentifyTestRouter(stub)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("X-Channel-Identify-Code", "cwc_ok")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("停用渠道应 403，实际 %d", w.Code)
	}
}

func TestIdentifyCodeResolve_UsesDisplayIdentity(t *testing.T) {
	stub := &stubIdentifyResolver{acc: activeAccount()}
	r := newIdentifyTestRouter(stub)
	r.GET("/display", func(c *gin.Context) { c.String(http.StatusOK, GetChatChannelID(c)) })
	req := httptest.NewRequest(http.MethodGet, "/display", nil)
	req.Header.Set("X-Channel-Identify-Code", "cwc_ok")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != "display-uuid" {
		t.Fatalf("展示身份与渠道主键混用: %d %s", w.Code, w.Body.String())
	}
	stub.acc.ChatChannelID = ""
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("未绑定展示配置应拒绝: %d %s", w.Code, w.Body.String())
	}
}

// TestIdentifyCodeResolve_SourcePriority 识别码来源优先级：头 > query > path > body。
// 固定优先级而不是「合并猜测」——多个槽位给出不同值时，猜错就是身份串号。
func TestIdentifyCodeResolve_SourcePriority(t *testing.T) {
	cases := []struct {
		name   string
		method string
		target string
		header string
		body   string
		want   string
	}{
		{"头优先于 query", http.MethodGet, "/probe?identify_code=from_query", "from_header", "", "from_header"},
		{"query 优先于 path", http.MethodGet, "/channel/from_path/info?identify_code=from_query", "", "", "from_query"},
		{"无头无 query 用 path", http.MethodGet, "/channel/cwc_path/info", "", "", "cwc_path"},
		{"body 兜底", http.MethodPost, "/probe", "", `{"identify_code":"cwc_body"}`, "cwc_body"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stub := &stubIdentifyResolver{acc: activeAccount()}
			r := newIdentifyTestRouter(stub)

			var body *strings.Reader
			if c.body != "" {
				body = strings.NewReader(c.body)
			} else {
				body = strings.NewReader("")
			}
			req := httptest.NewRequest(c.method, c.target, body)
			if c.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if c.header != "" {
				req.Header.Set("X-Channel-Identify-Code", c.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("应放行，实际 %d: %s", w.Code, w.Body.String())
			}
			if stub.got != c.want {
				t.Errorf("识别码来源 = %q, want %q", stub.got, c.want)
			}
		})
	}
}

// TestIdentifyCodeResolve_BodyPreservedForDownstream body 被读过之后必须原样还原，
// 否则下游 controller 的 ShouldBindJSON 会读到空 body。
func TestIdentifyCodeResolve_BodyPreservedForDownstream(t *testing.T) {
	stub := &stubIdentifyResolver{acc: activeAccount()}
	gin.SetMode(gin.TestMode)
	SetIdentifyCodeResolver(stub)
	e := gin.New()
	e.Use(IdentifyCodeResolve())

	var seen string
	e.POST("/probe", func(c *gin.Context) {
		var in struct {
			IdentifyCode string `json:"identify_code"`
			Content      string `json:"content"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"err": err.Error()})
			return
		}
		seen = in.Content
		c.JSON(http.StatusOK, gin.H{})
	})

	payload := `{"identify_code":"cwc_x","content":"正文必须完整"}`
	req := httptest.NewRequest(http.MethodPost, "/probe", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("下游解析 body 失败（body 未还原）：%d %s", w.Code, w.Body.String())
	}
	if seen != "正文必须完整" {
		t.Errorf("下游读到 content = %q，body 被中间件读坏", seen)
	}
}

// TestIdentifyCodeResolve_NoAppKeyFallback 明确的回归断言：AppKey 头不再被接受。
// 这是「不允许其他任何识别逻辑」的可执行判据。
func TestIdentifyCodeResolve_NoAppKeyFallback(t *testing.T) {
	stub := &stubIdentifyResolver{acc: activeAccount()}
	r := newIdentifyTestRouter(stub)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("X-Chat-App-Key", "ak_legacy_key") // 旧凭证
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("AppKey 仍被接受（%d），与「只用识别码」的要求冲突", w.Code)
	}
	if stub.got != "" {
		t.Errorf("AppKey 不该被当作识别码传给解析器，实际 %q", stub.got)
	}
}

// TestIdentifyCodeResolve_NoChannelIDFallback channel_id 槽位同样不再接受。
func TestIdentifyCodeResolve_NoChannelIDFallback(t *testing.T) {
	stub := &stubIdentifyResolver{acc: activeAccount()}
	r := newIdentifyTestRouter(stub)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe?channel_id=somedefault", nil)
	req.Header.Set("X-Chat-Channel-Id", "somedefault")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("channel_id 槽位仍被接受（%d），属于第二套识别逻辑", w.Code)
	}
}

// TestGetChatChannelID_AcceptsBothTypes 中间件写 uint、历史代码写 string，
// 两种都必须能读出来。只认 string 曾让访客链拿到空串（类型断言静默失败，
// 会话建到空渠道）。
func TestGetChatChannelID_AcceptsBothTypes(t *testing.T) {
	cases := []struct {
		name string
		val  any
		want string
	}{
		{"uint（IdentifyCodeResolve 写入）", uint(42), "42"},
		{"string（历史写入）", "cid-abc", "cid-abc"},
		{"uint64", uint64(43), "43"},
		{"int", 44, "44"},
		{"零值 int 视为空", 0, ""},
		{"string 空串", "", ""},
		{"未设置", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			c2, _ := gin.CreateTestContext(httptest.NewRecorder())
			if c.val != nil {
				c2.Set("chat_channel_id", c.val)
			}
			if got := GetChatChannelID(c2); got != c.want {
				t.Errorf("GetChatChannelID(%v) = %q, want %q", c.val, got, c.want)
			}
		})
	}
}

func TestIdentifyCodeResolve_DisplayConfigErrorsAreDistinct(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		code    int
		message string
	}{
		{"missing", ErrChannelDisplayConfigMissing, http.StatusForbidden, "账号未关联有效展示配置"},
		{"ambiguous", ErrChannelDisplayConfigAmbiguous, http.StatusConflict, "账号关联的展示配置不唯一"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newIdentifyTestRouter(&stubIdentifyResolver{err: tc.err})
			req := httptest.NewRequest(http.MethodGet, "/probe", nil)
			req.Header.Set("X-Channel-Identify-Code", "cwc_ok")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.message) {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.code, tc.message)
			}
		})
	}
}

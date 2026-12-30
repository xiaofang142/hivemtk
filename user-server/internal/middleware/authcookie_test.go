package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/utils"

	"github.com/gin-gonic/gin"
)

func newCookieAuthRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ping", JWTAuthMiddleware(), func(c *gin.Context) {
		uid, _ := c.Get("user_id")
		c.JSON(http.StatusOK, gin.H{"user_id": uid})
	})
	return r
}

func TestJWTAuthMiddleware_DuplicateCookiesSelectValidNewest(t *testing.T) {
	prev := IsTestMode
	IsTestMode = false
	defer func() { IsTestMode = prev }()

	r := newCookieAuthRouter()
	now := time.Now()
	expired := signTokenWithIat(t, 910101, "admin", now.Add(-48*time.Hour))
	valid := signTokenWithIat(t, 910102, "admin", now.Add(-time.Minute))

	t.Run("expired first then valid second", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Add("Cookie", AuthCookieName+"="+expired+"; "+AuthCookieName+"="+valid)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("有效 Cookie 必须通过认证，实际 %d %s", w.Code, w.Body.String())
		}
		if body := w.Body.String(); body != `{"user_id":910102}` {
			t.Fatalf("应使用未过期的有效 Cookie，实际 %s", body)
		}
	})

	t.Run("newer valid token wins", func(t *testing.T) {
		older := signTokenWithIat(t, 910103, "admin", now.Add(-2*time.Hour))
		newer := signTokenWithIat(t, 910104, "admin", now.Add(-time.Second))
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Add("Cookie", AuthCookieName+"="+older+"; "+AuthCookieName+"="+newer)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("两个有效 Cookie 应通过认证，实际 %d %s", w.Code, w.Body.String())
		}
		if body := w.Body.String(); body != `{"user_id":910104}` {
			t.Fatalf("应选择签发时间更新的令牌，实际 %s", body)
		}
	})

	t.Run("blacklisted newest skipped", func(t *testing.T) {
		older := signTokenWithIat(t, 910105, "admin", now.Add(-2*time.Hour))
		revoked := signTokenWithIat(t, 910106, "admin", now.Add(-time.Second))
		utils.BlacklistJWT(revoked)
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Add("Cookie", AuthCookieName+"="+revoked+"; "+AuthCookieName+"="+older)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("黑名单令牌应被跳过而回落到有效令牌，实际 %d %s", w.Code, w.Body.String())
		}
		if body := w.Body.String(); body != `{"user_id":910105}` {
			t.Fatalf("应选择未吊销的令牌，实际 %s", body)
		}
	})

	t.Run("only expired cookies rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Add("Cookie", AuthCookieName+"="+expired+"; "+AuthCookieName+"="+expired)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("全部过期 Cookie 必须 401，实际 %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("authorization header takes precedence", func(t *testing.T) {
		headerToken := signTokenWithIat(t, 910107, "admin", now.Add(-time.Minute))
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Set("Authorization", "Bearer "+headerToken)
		req.Header.Add("Cookie", AuthCookieName+"="+valid)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Authorization 头应通过认证，实际 %d %s", w.Code, w.Body.String())
		}
		if body := w.Body.String(); body != `{"user_id":910107}` {
			t.Fatalf("Authorization 头优先于 Cookie，实际 %s", body)
		}
	})
}

func TestAuthCookieTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Add("Cookie", AuthCookieName+"=one; other=x; "+AuthCookieName+"=two; "+AuthCookieName+"=")
	c.Request = req
	tokens := AuthCookieTokens(c)
	if len(tokens) != 2 || tokens[0] != "one" || tokens[1] != "two" {
		t.Fatalf("应返回全部非空认证 Cookie，实际 %v", tokens)
	}
}

func newAuthCookieTestContext(target, host string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, target, nil)
	if host != "" {
		req.Host = host
	}
	c.Request = req
	return c, w
}

func TestAuthCookie_SetSingleContract(t *testing.T) {
	cases := []struct {
		name       string
		secureEnv  string
		wantSecure bool
		wantHeader string
	}{
		{
			name:       "insecure",
			secureEnv:  "",
			wantSecure: false,
			wantHeader: AuthCookieName + "=token-value; Path=/; Max-Age=86400; HttpOnly; SameSite=Strict",
		},
		{
			name:       "secure",
			secureEnv:  "1",
			wantSecure: true,
			wantHeader: AuthCookieName + "=token-value; Path=/; Max-Age=86400; HttpOnly; Secure; SameSite=Strict",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AUTH_COOKIE_SECURE", tc.secureEnv)
			c, w := newAuthCookieTestContext("https://www.example.com/api/auth/login", "www.example.com")
			SetAuthCookie(c, "token-value")
			headers := w.Header().Values("Set-Cookie")
			if len(headers) != 1 {
				t.Fatalf("登录只应写入一个认证 Cookie，实际 %d 个: %v", len(headers), headers)
			}
			if headers[0] != tc.wantHeader {
				t.Fatalf("单 Cookie 契约不一致，期望 %q，实际 %q", tc.wantHeader, headers[0])
			}
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("应解析出一个 Cookie，实际 %d", len(cookies))
			}
			cookie := cookies[0]
			if cookie.Name != AuthCookieName || cookie.Value != "token-value" || cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != authCookieMaxAge || !cookie.HttpOnly || cookie.Secure != tc.wantSecure || cookie.SameSite != http.SameSiteStrictMode {
				t.Fatalf("登录 Cookie 属性异常: %+v", cookie)
			}
		})
	}
}

func TestAuthCookie_ClearRemovesPathAndDomainVariants(t *testing.T) {
	t.Setenv("AUTH_COOKIE_SECURE", "1")
	c, w := newAuthCookieTestContext("https://www.example.com/api/auth/logout", "www.example.com:8443")
	ClearAuthCookie(c)
	cookies := w.Result().Cookies()
	wantPaths := []string{"/", "/api", "/api/", "/api/auth", "/api/auth/", "/api/auth/logout"}
	wantDomains := []string{"", "www.example.com", "example.com"}
	got := map[string]bool{}
	for _, cookie := range cookies {
		if cookie.Name != AuthCookieName {
			t.Fatalf("清理响应不得写入其他 Cookie，实际 %q", cookie.Name)
		}
		if cookie.Value != "" || cookie.MaxAge != -1 || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
			t.Fatalf("清理 Cookie 属性应与登录 Cookie 一致: %+v", cookie)
		}
		if cookie.Domain == "com" {
			t.Fatalf("不得清理公共后缀域 Cookie: %+v", cookie)
		}
		key := cookie.Domain + "|" + cookie.Path
		if got[key] {
			t.Fatalf("清理 Cookie 重复: %s", key)
		}
		got[key] = true
	}
	if len(cookies) != len(wantPaths)*len(wantDomains) {
		t.Fatalf("清理 Cookie 数量应为 %d，实际 %d: %v", len(wantPaths)*len(wantDomains), len(cookies), got)
	}
	for _, domain := range wantDomains {
		for _, path := range wantPaths {
			key := domain + "|" + path
			if !got[key] {
				t.Fatalf("缺少清理 Cookie %s，实际 %v", key, got)
			}
		}
	}
}

func TestAuthCookie_ClearDomainSafety(t *testing.T) {
	t.Setenv("AUTH_COOKIE_SECURE", "")
	cases := []struct {
		name        string
		host        string
		wantDomains []string
	}{
		{"localhost with port", "localhost:8080", []string{""}},
		{"localhost subdomain", "app.localhost:8080", []string{""}},
		{"ipv4 with port", "127.0.0.1:8080", []string{""}},
		{"ipv6 with port", "[::1]:8080", []string{""}},
		{"host with port", "shop.example.com:8443", []string{"", "shop.example.com", "example.com"}},
		{"nested subdomain", "a.b.example.com", []string{"", "a.b.example.com", "b.example.com", "example.com"}},
		{"public suffix parent", "app.example.co.uk", []string{"", "app.example.co.uk", "example.co.uk"}},
		{"single label", "intranet", []string{""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newAuthCookieTestContext("https://"+tc.host+"/api/auth/logout", tc.host)
			ClearAuthCookie(c)
			cookies := w.Result().Cookies()
			gotDomains := map[string]bool{}
			for _, cookie := range cookies {
				if cookie.Name != AuthCookieName {
					t.Fatalf("清理响应不得写入其他 Cookie，实际 %q", cookie.Name)
				}
				if cookie.Value != "" || cookie.MaxAge != -1 || !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
					t.Fatalf("清理 Cookie 属性异常: %+v", cookie)
				}
				gotDomains[cookie.Domain] = true
			}
			if len(gotDomains) != len(tc.wantDomains) {
				t.Fatalf("清理 Domain 变体数量不符，期望 %v，实际 %v", tc.wantDomains, gotDomains)
			}
			for _, domain := range tc.wantDomains {
				if !gotDomains[domain] {
					t.Fatalf("缺少清理 Domain 变体 %q，实际 %v", domain, gotDomains)
				}
			}
		})
	}
}

func TestAuthCookie_ClearRootRequestOnlyClearsRootPath(t *testing.T) {
	t.Setenv("AUTH_COOKIE_SECURE", "")
	c, w := newAuthCookieTestContext("http://localhost:3000/", "localhost:3000")
	ClearAuthCookie(c)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("根路径且无域变体时只应清理一个 Cookie，实际 %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != AuthCookieName || cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != -1 || !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("根路径清理 Cookie 属性异常: %+v", cookie)
	}
}

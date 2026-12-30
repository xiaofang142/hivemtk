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

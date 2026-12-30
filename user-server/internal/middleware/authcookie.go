package middleware

// HttpOnly 认证 Cookie（2026-11-17 审计 P2-7 收口）。
//
// 背景：四个前端一直把 JWT 存 localStorage，任意 XSS 即可窃取 24h 令牌。
// 缓解面已有（全站 DOMPurify、CSP 无 unsafe-eval、URL 传 token 面本轮清零），
// 但持久化面只有 HttpOnly Cookie 能真正关死：JS 读不到，XSS 只能"借用会话"，
// 不能偷走令牌离线重放。
//
// 口径：
//   - 双通道兼容：Authorization 头优先（桥接扩展/脚本客户端不动的唯一原因），
//     缺头时回落 Cookie——同源 Web 端在无头场景（刷新页面后内存令牌丢失）由
//     Cookie 无感续期，脚本客户端不感知。
//   - SameSite=Strict：API 与前端同源部署（反代同域），Strict 不影响同源请求；
//     跨站请求一律不携带，CSRF 面同步收窄。
//   - Secure：默认 false——生产链路是 FRP/反代 TLS 卸载（后端 HTTP，Request.TLS
//     恒为 nil），写死 true 会直接断掉生产登录。需要端到端 HTTPS 的部署显式设
//     AUTH_COOKIE_SECURE=1。
//   - Max-Age 与 JWT TTL 对齐（86400，代码常量，无 env 开关——见 jwt.go 头注）。
//   - 值为完整 JWT，进出都走 ParseToken/黑名单/吊销水位线，与头通道同一套校验，
//     不新增信任面。

import (
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/utils"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/publicsuffix"
)

// AuthCookieName 认证 Cookie 名。改名=全站登出，轻易别动。
const AuthCookieName = "hmtk_token"

// authCookieMaxAge 与 JWT 有效期（jwt.go 的 24h 硬编码）保持一致：86400 秒。
const authCookieMaxAge = 86400

func authCookieSecure() bool {
	return os.Getenv("AUTH_COOKIE_SECURE") == "1"
}

// SetAuthCookie 登录/换发成功后写入 HttpOnly 会话 Cookie。
func SetAuthCookie(c *gin.Context, token string) {
	http.SetCookie(c.Writer, newAuthCookie(token, "/", "", authCookieMaxAge))
}

// ClearAuthCookie 登出时撤销 Cookie（MaxAge=-1 即删除）。
func ClearAuthCookie(c *gin.Context) {
	if c == nil || c.Writer == nil {
		return
	}
	requestPath := ""
	requestHost := ""
	if c.Request != nil {
		if c.Request.URL != nil {
			requestPath = c.Request.URL.EscapedPath()
			requestHost = c.Request.URL.Host
		}
		if c.Request.Host != "" {
			requestHost = c.Request.Host
		}
	}
	paths := authCookieClearPaths(requestPath)
	domains := authCookieClearDomains(requestHost)
	for _, path := range paths {
		for _, domain := range domains {
			http.SetCookie(c.Writer, newAuthCookie("", path, domain, -1))
		}
	}
}

func newAuthCookie(value, path, domain string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     AuthCookieName,
		Value:    value,
		Path:     path,
		Domain:   domain,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   authCookieSecure(),
		SameSite: http.SameSiteStrictMode,
	}
}

func authCookieClearPaths(requestPath string) []string {
	paths := []string{"/"}
	seen := map[string]bool{"/": true}
	addPath := func(path string) {
		if !validAuthCookiePath(path) || seen[path] {
			return
		}
		seen[path] = true
		paths = append(paths, path)
	}
	if requestPath == "" {
		return paths
	}
	for i := 1; i < len(requestPath); i++ {
		if requestPath[i] != '/' {
			continue
		}
		prefix := requestPath[:i]
		addPath(prefix)
		addPath(prefix + "/")
	}
	addPath(requestPath)
	return paths
}

func validAuthCookiePath(path string) bool {
	if path == "" || path[0] != '/' {
		return false
	}
	for i := 0; i < len(path); i++ {
		b := path[i]
		if b < 0x20 || b > 0x7e || b == ';' {
			return false
		}
	}
	return true
}

func authCookieClearDomains(rawHost string) []string {
	domains := []string{""}
	host := normalizeRequestHost(rawHost)
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return domains
	}
	if net.ParseIP(host) != nil {
		return domains
	}
	if !validDNSHost(host) || !strings.Contains(host, ".") {
		return domains
	}
	suffix, _ := publicsuffix.PublicSuffix(host)
	suffixLabelCount := strings.Count(suffix, ".") + 1
	labels := strings.Split(host, ".")
	for i := 0; i < len(labels); i++ {
		if len(labels)-i <= suffixLabelCount {
			break
		}
		domains = append(domains, strings.Join(labels[i:], "."))
	}
	return domains
}

func normalizeRequestHost(rawHost string) string {
	host := strings.TrimSpace(rawHost)
	if host == "" {
		return ""
	}
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func validDNSHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			b := label[i]
			if (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' {
				continue
			}
			return false
		}
	}
	return true
}

// AuthCookieToken 从 Cookie 取认证令牌；无 Cookie 或值为空返回空串。
func AuthCookieToken(c *gin.Context) string {
	tokens := AuthCookieTokens(c)
	if len(tokens) == 0 {
		return ""
	}
	if len(tokens) == 1 {
		return tokens[0]
	}
	jwtUtils := utils.NewJWTUtils(utils.DefaultJWTConfig)
	bestToken := ""
	var bestIssuedAt time.Time
	for _, token := range tokens {
		claims, err := jwtUtils.ParseToken(token)
		if err != nil {
			continue
		}
		if utils.IsJWTBlacklisted(token) ||
			utils.IsTokenRevoked(c.Request.Context(), claims.UserID, claims.IssuedAt) {
			continue
		}
		issuedAt := time.Time{}
		if claims.IssuedAt != nil {
			issuedAt = claims.IssuedAt.Time
		}
		if bestToken == "" || issuedAt.After(bestIssuedAt) {
			bestToken = token
			bestIssuedAt = issuedAt
		}
	}
	if bestToken != "" {
		return bestToken
	}
	return tokens[0]
}

func AuthCookieTokens(c *gin.Context) []string {
	if c == nil || c.Request == nil {
		return nil
	}
	cookies := c.Request.Cookies()
	tokens := make([]string, 0, 1)
	for _, cookie := range cookies {
		if cookie.Name != AuthCookieName {
			continue
		}
		value := strings.TrimSpace(cookie.Value)
		if value == "" {
			continue
		}
		tokens = append(tokens, value)
	}
	return tokens
}

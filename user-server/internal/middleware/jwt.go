package middleware

import (
	"flag"
	"net/http"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// IsTestMode 由装配层/测试显式开启，生产路径永不置为 true
var IsTestMode bool

// testModeGate 判定当前进程是否为 go test 生成的测试二进制。
// 以 flag 探测替代 import "testing"：生产二进制恒为 false，
// 同时保留跨包测试二进制中命中 gate 的原有语义（testing.Testing()）。
var testModeGate = func() bool {
	return flag.Lookup("test.v") != nil
}

// JWTAuthMiddleware JWT认证中间件
func JWTAuthMiddleware() gin.HandlerFunc {
	jwtUtils := utils.NewJWTUtils(utils.DefaultJWTConfig)

	return func(c *gin.Context) {
		if IsTestMode && testModeGate() {
			c.Set("user_id", uint(1))
			c.Set("license_id", "system_admin")
			c.Set("role", "admin")
			c.Set("data_scope", "all")
			c.Next()
			return
		}
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" && c.GetHeader("Upgrade") == "websocket" {
			// 一次性 ticket 优先（2026-11-15 审计 L7）：JWT 不再出现在 URL query
			// （网关/反代 access log 会留 query 全量）。ticket 由 /api/ws/ticket
			// 经 Authorization 头铸造，60s 单次消费，身份在铸造时已验签。
			if tk := strings.TrimSpace(c.Query("ticket")); tk != "" {
				claims, ok := utils.ConsumeWSTicket(tk)
				if !ok || claims.Visitor {
					recordAuthFailure(model.SecurityAccessKindTokenInvalid, c)
					response.Error(c, http.StatusUnauthorized, "无效的认证令牌")
					c.Abort()
					return
				}
				c.Set("user_id", claims.UserID)
				c.Set("username", claims.Username)
				c.Set("role", claims.Role)
				c.Set(TenantContextKey, claims.TenantID)
				if claims.Role == "admin" {
					c.Set("license_id", "system_admin")
					c.Set("data_scope", "all")
				} else {
					if claims.DataScope != "" {
						c.Set("data_scope", claims.DataScope)
					} else {
						c.Set("data_scope", "self")
					}
				}
				c.Set("department_id", claims.DepartmentID)
				c.Set("team_id", claims.TeamID)
				c.Next()
				return
			}
			// 2026-11-17 审计 P2-8 收口：WS 不再接受 URL query 携带 JWT（网关/反代
			// access log 会留 query 全量）。前端已 ticket 化（agentSocket 无 ticket
			// 拒绝建连）；同源浏览器 WS 由 Cookie 通道兜底（下方回落适用）。
		}
		if authHeader == "" {
			// 2026-11-17 审计 P2-7：Authorization 头缺省时回落 HttpOnly Cookie
			// （同源 Web 端刷新页面后内存令牌丢失的场景由 Cookie 无感续证；
			// 桥接扩展/脚本客户端仍走头通道，不受影响）。
			if ck := AuthCookieToken(c); ck != "" {
				authHeader = "Bearer " + ck
			}
		}
		if authHeader == "" {
			recordAuthFailure(model.SecurityAccessKindTokenMissing, c)
			response.Error(c, http.StatusUnauthorized, "未提供认证令牌")
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if !(len(parts) == 2 && parts[0] == "Bearer") {
			recordAuthFailure(model.SecurityAccessKindTokenFormat, c)
			response.Error(c, http.StatusUnauthorized, "认证令牌格式错误")
			c.Abort()
			return
		}

		claims, err := jwtUtils.ParseToken(parts[1])
		if err != nil {
			logger.Warnf("JWT 校验失败: %v", err)
			recordAuthFailure(model.SecurityAccessKindTokenInvalid, c)
			response.Error(c, http.StatusUnauthorized, "无效的认证令牌")
			c.Abort()
			return
		}

		if utils.IsJWTBlacklisted(parts[1]) {
			recordAuthFailure(model.SecurityAccessKindTokenExpired, c)
			response.Error(c, http.StatusUnauthorized, "认证令牌已失效，请重新登录")
			c.Abort()
			return
		}

		// 按用户维度的即时吊销（禁用/删除/改密）：
		// 令牌签发时间早于该用户的作废水位线 ⇒ 一律拒绝，不等 24h 自然过期。
		if utils.IsTokenRevoked(c.Request.Context(), claims.UserID, claims.IssuedAt) {
			recordAuthFailure(model.SecurityAccessKindStatusChanged, c)
			response.Error(c, http.StatusUnauthorized, "账号状态已变更，请重新登录")
			c.Abort()
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)
		c.Set("role", claims.Role)
		c.Set(TenantContextKey, claims.TenantID)

		if claims.Role == "admin" {
			c.Set("license_id", "system_admin")
			c.Set("data_scope", "all")
		} else {
			if claims.DataScope != "" {
				c.Set("data_scope", claims.DataScope)
			} else {
				c.Set("data_scope", "self")
			}
		}
		c.Set("department_id", claims.DepartmentID)
		c.Set("team_id", claims.TeamID)

		c.Next()
	}
}

// AdminAuthMiddleware 管理员权限中间件
func AdminAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if IsTestMode && testModeGate() {
			c.Set("role", "admin")
			c.Next()
			return
		}
		role, exists := c.Get("role")
		if !exists {
			// 统一响应契约：前端 request.js 读 `message`，不是 `msg`。
			// 裸 c.JSON 的 msg 字段会让所有 401/403 退化成通用失败提示。
			response.Error(c, http.StatusUnauthorized, "未找到用户角色信息")
			c.Abort()
			return
		}

		if role != "admin" {
			response.Error(c, http.StatusForbidden, "权限不足，需要管理员权限")
			c.Abort()
			return
		}

		c.Next()
	}
}

// OptionalAuthMiddleware 可选认证中间件（不强制要求登录）
func OptionalAuthMiddleware() gin.HandlerFunc {
	jwtUtils := utils.NewJWTUtils(utils.DefaultJWTConfig)

	return func(c *gin.Context) {
		if IsTestMode && testModeGate() {
			c.Set("user_id", uint(1))
			c.Set("license_id", "system_admin")
			c.Next()
			return
		}
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			// 可选认证中间件同样回落 Cookie（P2-7），保持与必选通道同口径。
			if ck := AuthCookieToken(c); ck != "" {
				authHeader = "Bearer " + ck
			}
		}
		if authHeader == "" {
			c.Next()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if !(len(parts) == 2 && parts[0] == "Bearer") {
			c.Next()
			return
		}

		claims, err := jwtUtils.ParseToken(parts[1])
		if err != nil {
			c.Next()
			return
		}

		// 可选认证同样不得放行已吊销/已登出的令牌：
		// 这里不返回 401（"可选"语义下应退化为匿名），但**绝不能**把身份写进上下文，
		// 否则登出/禁用后的旧令牌仍能以下述 handler 信任的 user_id/role 继续操作。
		if utils.IsJWTBlacklisted(parts[1]) ||
			utils.IsTokenRevoked(c.Request.Context(), claims.UserID, claims.IssuedAt) {
			c.Next()
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)
		c.Set("role", claims.Role)
		c.Set(TenantContextKey, claims.TenantID)

		c.Next()
	}
}

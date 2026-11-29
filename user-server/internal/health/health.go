package health

// 健康检查控制器（基础设施路由；2026-11-05 二次审计：从 router 迁入）。
// 不 import gorm：数据库探活由装配点注入 DBProbe，controller 不持有数据库句柄。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
)

// correlationID 为一条探活失败生成 12 位关联 id（仅用于把对外文案和服务端
// 日志对上号，不含任何部署信息）。
func correlationID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "unavailable"
	}
	return hex.EncodeToString(b[:])
}

// maskedCheckError 把探活失败的内部原文留在服务端日志，对外只回固定类别 +
// 关联 id（F-S005-06）。/health 与 /readyz 通常匿名可达，驱动错误里常带
// host:port、DSN 片段、内网 DNS——原样返回等于免费给攻击者一张网络地图。
func maskedCheckError(category string, err error) string {
	if err == nil {
		return ""
	}
	ref := correlationID()
	logger.Errorf("[health] %s probe failed (ref=%s): %v", category, ref, err)
	return category + " unavailable (ref=" + ref + ")"
}

// embeddingCriticalProvider 是「embedding 探活失败是否算整体不健康」的取值口。
// SaaS 配置面改造（B14，2026-11-17）：HEALTH_EMBEDDING_CRITICAL 环境变量退役，
// 旋钮入参数中心 rag_health 组（embedding_critical）。做成 provider 而不是直接调
// config_param service：health 包刻意保持薄（见上），装配点在 internal/app。
var embeddingCriticalProvider = func() bool { return false }

// SetEmbeddingCriticalProvider 注入参数中心取值口。传 nil 是空操作而不是复位。
func SetEmbeddingCriticalProvider(fn func() bool) {
	if fn != nil {
		embeddingCriticalProvider = fn
	}
}

func embeddingCritical() bool { return embeddingCriticalProvider() }

// migrationProblem 记录启动期迁移链未完成（失败或等待超时）。
//
// 迁移失败绝不能以"健康"姿态接流量：schema 半成品时业务查询可能整类 500，
// 而 LB/K8s 只看探针。因此 Report 之后 /health 与 /readyz 一律 503，
// 直到后台补等确认迁移链真正完成（或运维修好环境后重启）。
// 存固定文案而不是原始错误：/health、/readyz 通常匿名可达，驱动错误可能带 DSN/内网地址。
var migrationProblem atomic.Pointer[string]

// ReportMigrationProblem 标记启动期迁移未完成（F-S025-06）。
// 原始 err 只进服务端日志，对外只回固定类别 + 关联 id。
func ReportMigrationProblem(err error) {
	if err == nil {
		return
	}
	ref := correlationID()
	logger.Errorf("[health] startup migration incomplete (ref=%s): %v", ref, err)
	msg := "database migration incomplete (ref=" + ref + ")"
	migrationProblem.Store(&msg)
}

// ClearMigrationProblem 迁移链最终完成后解除降级。
func ClearMigrationProblem() { migrationProblem.Store(nil) }

// MigrationProblem 返回当前降级文案；ok=false 表示迁移链已完成/未上报。
func MigrationProblem() (string, bool) {
	if p := migrationProblem.Load(); p != nil {
		return *p, true
	}
	return "", false
}

// Pinger Redis 健康检查接口（避免强制依赖 go-redis 模块）。
type Pinger interface {
	Ping(ctx context.Context) error
}

// DBProbe 数据库探活：configured=false 表示未装配；err 非空表示不可用。
type DBProbe func(ctx context.Context) (configured bool, err error)

// Handler 健康检查。
type Handler struct {
	redis Pinger
	db    DBProbe
}

func New(redis Pinger, db DBProbe) *Handler {
	return &Handler{redis: redis, db: db}
}

func inferenceStatus() string {
	f := app.GetGlobalProviderFailover()
	if f == nil {
		return "not_configured"
	}
	all := f.GetAllHealth()
	if len(all) == 0 {
		return "not_configured"
	}
	for _, h := range all {
		if h.Status == llm.ProviderStatusUp {
			return "up"
		}
	}
	return "down"
}

func embeddingStatus() (string, string) {
	svc := llm.NewEmbeddingService()
	if svc == nil {
		return "not_configured", ""
	}
	base := svc.DefaultConfig().BaseURL
	if base == "" {
		return "not_configured", ""
	}
	u, err := url.Parse(base)
	if err != nil {
		return "down", "invalid embedding base url: " + err.Error()
	}

	// 云端 https：TCP 443 握手成功 ≠ 服务可用（LB/网关收下连接但后端 5xx 时 TCP 照样通），
	// 必须做真实 HTTP GET 才能探出 5xx / 协议层故障。
	// 判定口径：拿到任意 HTTP 响应（2xx/3xx/4xx，含 401 鉴权拒绝——说明服务在响应）= up；
	// 5xx 或连接失败/超时 = down。GET 配置的 base 路径（不带 key）：
	// DashScope 无免鉴权健康路径，/compatible-mode/v1 等会回 401/404/405，均视为「可达」。
	if u.Scheme == "https" {
		return probeEmbeddingHTTP(u)
	}

	// 本地 http（如 127.0.0.1:8208 / mtk-embedding:8208）：保持历史 TCP dial 口径不变，
	// 避免本机 8208 未启动时的判定语义变化（连接被拒 → down，与改造前一致）。
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		// URL 未显式带端口时按 scheme 取默认端口（https→443、http→80），
		// 不能再硬编码 8208——否则云端 embedding URL（如 https://dashscope.aliyuncs.com/...）
		// 会被误探 8208 端口而误报 down。本地配置都带显式端口（:8208），行为不受影响。
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 2*time.Second)
	if err != nil {
		return "down", "embedding unreachable: " + err.Error()
	}
	utils.WarnErrKV("router.health.embedClose", conn.Close(),
		"host", host, "port", port)
	return "up", ""
}

// probeEmbeddingHTTP 对 https embedding base 做真实 HTTP GET 探活。
// 2xx/3xx/4xx → up（401 说明服务在响应）；5xx / 连接失败 / 超时 → down。
// 超时从 2s 放宽到 8s：公共 TEI Space（bge-m3）冷启动实测 2.4s，2s 会把
// 「服务可用但刚唤醒」误报为 down（2026-11-28 免费 API 配置实测）。
func probeEmbeddingHTTP(u *url.URL) (string, string) {
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u.String(), nil)
	if err != nil {
		return "down", "invalid embedding probe request: " + err.Error()
	}
	resp, err := client.Do(req)
	if err != nil {
		return "down", "embedding unreachable: " + err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	// 只排掉开头一段，避免把响应体攒在内存里（也别 Close 不读：连接无法复用无所谓，健康检查低频）
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= http.StatusInternalServerError {
		return "down", fmt.Sprintf("embedding http status=%d", resp.StatusCode)
	}
	return "up", ""
}

// Check 全维度健康检查：应用、数据库、Redis、推理栈 四层状态。
func tenantModeString() string {
	if tenant.IsMultiTenant() {
		return "on"
	}
	return "off"
}

func (h *Handler) Check(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	checks := gin.H{}
	overallOK := true

	dbStatus := "ok"
	dbErr := ""
	configured, probeErr := h.db(ctx)
	if !configured {
		dbStatus = "not_configured"
	} else if probeErr != nil {
		dbStatus = "down"
		dbErr = maskedCheckError("database", probeErr)
		overallOK = false
	}
	checks["database"] = gin.H{"status": dbStatus, "error": dbErr}

	// F-S025-06：启动期迁移失败/超时后，补跑完成前不得报健康。
	migrationStatus := "ok"
	migrationErr := ""
	if problem, incomplete := MigrationProblem(); incomplete {
		migrationStatus = "incomplete"
		migrationErr = problem
		overallOK = false
	}
	checks["migration"] = gin.H{"status": migrationStatus, "error": migrationErr}

	redisStatus := "not_configured"
	redisErr := ""
	if h.redis != nil {
		redisStatus = "ok"
		if err := h.redis.Ping(ctx); err != nil {
			redisStatus = "down"
			redisErr = maskedCheckError("cache", err)
			overallOK = false
		}
	}
	checks["redis"] = gin.H{"status": redisStatus, "error": redisErr}

	infStatus := inferenceStatus()
	infErr := ""
	if infStatus == "down" {
		overallOK = false
		infErr = "no healthy LLM provider"
	}
	checks["inference"] = gin.H{"status": infStatus, "error": infErr}

	embStatus, embErr := embeddingStatus()
	if embStatus == "down" && embErr != "" {
		// embeddingStatus 的原文可能含内网 host:port；对外只留固定类别 + ref。
		embErr = maskedCheckError("embedding", fmt.Errorf("%s", embErr))
	}
	checks["embedding"] = gin.H{"status": embStatus, "error": embErr}
	if embStatus == "down" && embeddingCritical() {
		overallOK = false
	}

	data := gin.H{
		"status":      "ok",
		"timestamp":   time.Now().Unix(),
		"service":     "user-server",
		"tenant_mode": tenantModeString(),
		"checks":      checks,
	}
	if !overallOK {
		data["status"] = "degraded"
		// F-S005-07：/health 是 LB/K8s 的默认探针；只改 body 不改 HTTP 状态码，
		// HTTP-only 探针永远看到"健康"。降级必须真实返回 503。
		response.Envelope(c, http.StatusServiceUnavailable, response.Response{
			Code:    50301,
			Message: "service degraded",
			Data:    data,
		})
		return
	}
	response.Success(c, data, "ok")
}

// Live 存活性检查（轻量级，不检查依赖）。
func (h *Handler) Live(c *gin.Context) {
	response.Success(c, gin.H{
		"status":    "alive",
		"timestamp": time.Now().Unix(),
	}, "ok")
}

// Ready 就绪性检查（检查依赖）。
func (h *Handler) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 1*time.Second)
	defer cancel()

	if h.db == nil {
		notReadyResponse(c, 50302, "database not initialized")
		return
	}
	configured, dbErr := h.db(ctx)
	if !configured {
		notReadyResponse(c, 50302, "database not initialized")
		return
	}
	if dbErr != nil {
		notReadyResponse(c, 50303, maskedCheckError("database", dbErr))
		return
	}
	// F-S025-06：半迁移的 schema 不接流量（只读探针 503，等后台补跑完成或运维修复）。
	if problem, incomplete := MigrationProblem(); incomplete {
		notReadyResponse(c, 50307, problem)
		return
	}
	if h.redis != nil {
		if err := h.redis.Ping(ctx); err != nil {
			notReadyResponse(c, 50304, maskedCheckError("cache", err))
			return
		}
	}
	if infStatus := inferenceStatus(); infStatus == "down" {
		notReadyResponse(c, 50305, "inference: no healthy LLM provider")
		return
	}
	if embStatus, embErr := embeddingStatus(); embStatus == "down" && embeddingCritical() {
		reason := "embedding unavailable"
		if embErr != "" {
			reason = maskedCheckError("embedding", fmt.Errorf("%s", embErr))
		}
		notReadyResponse(c, 50306, reason)
		return
	}
	response.Success(c, gin.H{
		"status":    "ready",
		"timestamp": time.Now().Unix(),
	}, "ok")
}

func notReadyResponse(c *gin.Context, code int, reason string) {
	response.Envelope(c, http.StatusServiceUnavailable, gin.H{
		"code":    code,
		"message": reason,
		"data": gin.H{
			"status": "not_ready",
			"reason": reason,
		},
	})
}

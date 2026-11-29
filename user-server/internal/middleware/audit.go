package middleware

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// AuditManager 审计管理器（封装全局状态）
type AuditManager struct {
	droppedCount atomic.Int64
	logChan      chan *AuditEntry
	initOnce     sync.Once
	ctx          context.Context
	cancel       context.CancelFunc
}

// DefaultAuditManager 默认审计管理器
var DefaultAuditManager = NewAuditManager()

// DefaultAuditFlushInterval 是参数中心 middleware.audit_flush_interval 的兜底值。
const DefaultAuditFlushInterval = 5 * time.Second

// auditFlushIntervalProvider 由 internal/app 的参数装配层注入。
// 传 nil 表示不注入（装配顺序错时不该把兜底值顶掉）。
var auditFlushIntervalProvider = func() time.Duration { return DefaultAuditFlushInterval }

// SetAuditFlushIntervalProvider 注入审计刷盘周期读取器，仅装配层调用。
func SetAuditFlushIntervalProvider(fn func() time.Duration) {
	if fn != nil {
		auditFlushIntervalProvider = fn
	}
}

// AuditFlushInterval 返回生效中的审计刷盘周期。
// 这是「审计日志从内存队列落库到 DB」的最大滞留时间，敏感操作审计要可查就得靠它兜底。
func AuditFlushInterval() time.Duration {
	d := auditFlushIntervalProvider()
	if d <= 0 {
		return DefaultAuditFlushInterval
	}
	return d
}

// NewAuditManager 创建审计管理器
func NewAuditManager() *AuditManager {
	return &AuditManager{}
}

// Init 初始化审计日志异步处理器
func (m *AuditManager) Init() {
	m.initOnce.Do(func() {
		m.logChan = make(chan *AuditEntry, 1000)
		m.ctx, m.cancel = context.WithCancel(context.Background())
		go m.processAuditLogs()
	})
}

// Stop 停止审计处理器
func (m *AuditManager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
}

// GetDroppedCount 获取降级计数
func (m *AuditManager) GetDroppedCount() int64 {
	return m.droppedCount.Load()
}

func (m *AuditManager) processAuditLogs() {
	const batchSize = 50
	flushInterval := AuditFlushInterval()

	batch := make([]*AuditEntry, 0, batchSize)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	for {
		select {
		case log, ok := <-m.logChan:
			if !ok {
				if len(batch) > 0 {
					m.saveAuditBatch(batch)
				}
				return
			}
			batch = append(batch, log)
			if len(batch) >= batchSize {
				m.saveAuditBatch(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			if len(batch) > 0 {
				m.saveAuditBatch(batch)
				batch = batch[:0]
			}
		case <-m.ctx.Done():
			return
		}
	}
}

func (m *AuditManager) saveAuditBatch(logs []*AuditEntry) {
	if len(logs) == 0 {
		return
	}

	sink := getAuditSink()
	if sink == nil {
		warnPortMissing("AuditSink")
		logger.Warnf("[audit] 丢弃 %d 条审计日志", len(logs))
		return
	}

	maxRetries := 3
	baseDelay := 100 * time.Millisecond

	for attempt := 0; attempt < maxRetries; attempt++ {
		failedLogs := make([]*AuditEntry, 0, len(logs))

		for _, entry := range logs {
			if err := sink.Save(auditEntryContext(entry), entry); err != nil {
				failedLogs = append(failedLogs, entry)
			}
		}

		if len(failedLogs) == 0 {
			return
		}

		if attempt == maxRetries-1 {
			logger.Errorf("[audit] %d 条审计日志在 %d 次重试后仍写入失败", len(failedLogs), maxRetries)
		}

		if attempt < maxRetries-1 {
			time.Sleep(baseDelay * time.Duration(1<<uint(attempt)))
			logs = failedLogs
		}
	}
}

func (m *AuditManager) saveAuditLog(entry *AuditEntry) {
	m.Init()
	select {
	case m.logChan <- entry:

	default:

		m.droppedCount.Add(1)
		if sink := getAuditSink(); sink != nil {
			if err := sink.Save(auditEntryContext(entry), entry); err != nil {
				logger.Errorf("[audit] 同步落库失败（已记入降级计数）: %v", err)
			}
		}
	}
}

// auditEntryContext 为异步/降级落库重建租户上下文：
// 队列是跨请求复用的，不能沿用入队时的 request ctx（可能已取消），
// 但租户归属必须带过去——on 模式下无租户 ctx 会被隔离 callback fail-closed。
func auditEntryContext(entry *AuditEntry) context.Context {
	if entry == nil || entry.TenantID == 0 {
		return context.Background()
	}
	return tenant.WithTenantID(context.Background(), entry.TenantID)
}

// auditTenantID 在 c.Next() 返回后读取租户绑定（TenantMiddleware 已改写 request ctx）。
func auditTenantID(c *gin.Context) uint {
	if c == nil || c.Request == nil {
		return 0
	}
	if id, ok := tenant.FromContext(c.Request.Context()); ok {
		return id
	}
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID
	}
	return 0
}

// AuditConfig 审计配置
type AuditConfig struct {
	Enabled         bool
	ExcludePaths    []string
	SensitiveFields []string
}

// DefaultAuditConfig 默认审计配置
var DefaultAuditConfig = AuditConfig{
	Enabled: true,
	ExcludePaths: []string{
		"/api/health",
		"/api/system/info",
		"/api/team/logs",
	},
	SensitiveFields: []string{
		"password",
		"old_password",
		"new_password",
		"token",
		"secret",
	},
}

// AuditMiddleware 审计日志中间件
func AuditMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !DefaultAuditConfig.Enabled {
			c.Next()
			return
		}

		path := c.Request.URL.Path
		if IsMerchantCallbackPath(path) {
			// Provider deliveries are not user actions. Their status is recorded by the callback access log.
			c.Next()
			return
		}
		for _, excludePath := range DefaultAuditConfig.ExcludePaths {
			if path == excludePath {
				c.Next()
				return
			}
		}

		startTime := time.Now()

		// MA-03：请求体只取首 auditBodyPreviewCap 做审计预览（TeeReader 不截断
		// handler 可读的完整 body）——BodyLimit 显式豁免 multipart，此前
		// io.ReadAll 会把 50MB 知识库导入整份读进内存（audit+handler 双份）。
		metadataOnly := merchantConnectionMetadataOnly(path)
		var reqPreview *cappedBufferWriter
		if !metadataOnly && c.Request.Body != nil {
			reqPreview = &cappedBufferWriter{cap: auditBodyPreviewCap}
			c.Request.Body = io.NopCloser(io.TeeReader(c.Request.Body, reqPreview))
		}

		var responseWriter *auditResponseWriter
		if !metadataOnly {
			responseWriter = &auditResponseWriter{
				ResponseWriter: c.Writer,
				body:           &cappedBufferWriter{cap: auditRespBodyCap},
			}
			c.Writer = responseWriter
		}

		c.Next()

		method := c.Request.Method
		if method != "POST" && method != "PUT" && method != "DELETE" && method != "PATCH" {
			return
		}

		userID, _ := c.Get("user_id")
		username, _ := c.Get("username")

		if userID == nil {
			return
		}

		var sanitizedRequest any
		if reqPreview != nil {
			if preview := reqPreview.Bytes(); len(preview) > 0 {
				var reqMap map[string]any
				if err := json.Unmarshal(preview, &reqMap); err == nil {
					sanitizedRequest = sanitizeMap(reqMap)
				}
			}
		}

		action := getActionFromMethod(method)
		module := getModuleFromPath(path)
		resource := getResourceFromPath(path)

		detail := map[string]any{
			"method": method,
			"path":   path,
			// N-1：query 与 api_logger 同走共享 redactQueryValues（同一键表 + 同一掩码），
			// 敏感键落 audit_logs 前脱敏，防审计侧与访问日志侧口径分化。
			"status_code": c.Writer.Status(),
			"latency":     time.Since(startTime).Milliseconds(),
		}
		if !metadataOnly {
			detail["query"] = redactQueryValues(c.Request.URL.Query())
			detail["request"] = sanitizedRequest
		}

		if !metadataOnly && c.Writer.Status() >= 400 {
			var responseBody map[string]any
			if err := json.Unmarshal(responseWriter.body.Bytes(), &responseBody); err == nil {
				// F-S037-04：错误体与请求体同一脱敏口径（键级 + 内容级），
				// 不再把 validation/error envelope 原文写进 audit_logs。
				detail["error"] = sanitizeMap(responseBody)
			}
		}

		detailJSON, _ := json.Marshal(detail)

		entry := &AuditEntry{
			TenantID:   auditTenantID(c),
			UserID:     convertToUint(userID),
			Username:   convertToString(username),
			Action:     action,
			Module:     module,
			Resource:   resource,
			ResourceID: getResourceIDFromPath(path),
			Detail:     string(detailJSON),
			IP:         c.ClientIP(),
			UserAgent:  c.Request.UserAgent(),
		}

		DefaultAuditManager.saveAuditLog(entry)
	}
}

// 审计有界常量（MA-03）：请求体预览 1MB（JSON 审计面够用，multipart 大文件
// 不整读——BodyLimit 对 multipart 豁免，此前是 audit 整读的缺口）；
// 响应缓冲 16KB 与 api_logger 同档（detail.error 仅 ≥400 消费，截断不损排障）。
const (
	auditBodyPreviewCap = 1 << 20
	auditRespBodyCap    = 16 << 10
)

type auditResponseWriter struct {
	gin.ResponseWriter
	body *cappedBufferWriter
}

func (w *auditResponseWriter) Write(b []byte) (int, error) {
	_, _ = w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

func (w *auditResponseWriter) WriteString(s string) (int, error) {
	_, _ = w.body.Write([]byte(s))
	return w.ResponseWriter.WriteString(s)
}

func sanitizeMap(m map[string]any) map[string]any {
	result := make(map[string]any, len(m))
	for k, v := range m {
		result[k] = sanitizeAuditValue(k, v)
	}
	return result
}

// sanitizeAuditValue 审计 detail 的统一脱敏（F-S037-04：与 api_logger 同口径）：
//   - 键名不区分大小写命中敏感表 ⇒ 整值替换为 apiLogRedactedMask（共享掩码）；
//   - map / []any 递归（旧实现不递归数组，{"users":[{"password":...}]} 会整段明文）；
//   - 字符串再做内容级 SanitizeString（手机号/邮箱/身份证/银行卡/长 token 段）。
func sanitizeAuditValue(field string, v any) any {
	if field != "" && isSensitiveField(field) {
		return apiLogRedactedMask
	}
	switch val := v.(type) {
	case map[string]any:
		return sanitizeMap(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = sanitizeAuditValue("", item)
		}
		return out
	case string:
		return SanitizeString(val)
	default:
		return v
	}
}

// isSensitiveField 判定审计字段名是否敏感：不区分大小写，并与 api_logger 的
// 键表（apiLogSensitiveKeys，含 phone/mobile/email 等 PII 键）取并集——
// 两套日志的脱敏键表不再各自漂移。
func isSensitiveField(field string) bool {
	lower := strings.ToLower(strings.TrimSpace(field))
	if _, ok := apiLogSensitiveKeys[lower]; ok {
		return true
	}
	for _, sensitiveField := range DefaultAuditConfig.SensitiveFields {
		if strings.EqualFold(lower, sensitiveField) {
			return true
		}
	}
	return false
}

func getActionFromMethod(method string) string {
	switch method {
	case "POST":
		return "create"
	case "PUT", "PATCH":
		return "update"
	case "DELETE":
		return "delete"
	default:
		return method
	}
}

// 操作日志的 module / resource / resource_id 都从请求路径推导，三条函数共用
// 同一份「路径段里哪一段是资源 ID」的判定，避免各自猜错。
//
// 历史缺陷（2026-11-01 API 全量回归实测）：三个函数都默认 path 形如
// /api/{module}/{resource}，直接取第 4 段当 module/resource。但仓里大量写口是
// /api/{domain}/{id}[/{action}]——POST /api/marketing-flows/5/activate、
// POST /api/message-hub/1413/read、DELETE /api/material/8cb2b6f3-… 都是这个形状。
// 于是第 4 段（数字/UUID）被当成模块名记进 operation_logs.module，
// /api/operation-logs/statistics 的 module_stats 里长出一堆 ID 键
// （实测出现 "1413"、"5"、"8cb2b6f3-ae17-…"），按模块筛日志彻底失效。
//
// 判据：第 4 段是 ID（数字/UUID/带前缀的业务 ID）⇒ module 与 resource 都回落
// 到第 3 段的域名词；否则维持「第 4 段是资源名」的既有语义。
const auditPathRootPrefix = "api"

// isAuditID 判定一个路径段是否更像「某个资源的 ID」而不是「资源名」。
func isAuditID(seg string) bool {
	if seg == "" {
		return false
	}
	if _, err := strconv.Atoi(seg); err == nil {
		return true
	}
	// UUID：8-4-4-4-12（大小写不敏感、允许无连字符 32 位纯十六进制）
	if len(seg) == 36 && strings.Count(seg, "-") == 4 {
		if _, err := uuid.Parse(seg); err == nil {
			return true
		}
	}
	if len(seg) == 32 && isHexString(seg) {
		return true
	}
	// 带前缀的业务 ID：msg_id / sess_xxx / bc_xxx / crawl_xxx 等
	for _, prefix := range []string{"msg_", "sess_", "bc_", "crawl_", "tr-", "conv-", "BATCH-", "EXT-", "mcp-", "ak_", "draft_"} {
		if strings.HasPrefix(seg, prefix) {
			return true
		}
	}
	return false
}

func isHexString(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// auditPathSegments 去掉前导 "api"（以及可选 "manage" 前缀）后的路径段。
func auditPathSegments(path string) []string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) > 0 && parts[0] == auditPathRootPrefix {
		parts = parts[1:]
	}
	return parts
}

// auditDomainAndResource 返回 (module, resource)：
//   - /api/team/users            → ("users", "users")
//   - /api/users/123            → ("users", "users")   ← 修复点：不再返回 "123"
//   - /api/marketing-flows/5/x  → ("marketing-flows", "marketing-flows")
//   - /api/manage/order-drafts  → ("order-drafts", "order-drafts")
func auditDomainAndResource(path string) (string, string) {
	parts := auditPathSegments(path)
	// 跳过 manage 段：/api/manage/xxx 的模块是 xxx
	if len(parts) > 0 && parts[0] == "manage" {
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return "unknown", "unknown"
	}
	domain := parts[0]
	if len(parts) >= 2 && !isAuditID(parts[1]) {
		return parts[1], parts[1]
	}
	return domain, domain
}

func getModuleFromPath(path string) string {
	module, _ := auditDomainAndResource(path)
	return module
}

func getResourceFromPath(path string) string {
	_, resource := auditDomainAndResource(path)
	return resource
}

// getResourceIDFromPath 取路径里第一个 ID 段（第 4 段起，或紧跟域名的 ID 段）。
func getResourceIDFromPath(path string) string {
	parts := auditPathSegments(path)
	for _, part := range parts {
		if isAuditID(part) {
			return part
		}
	}
	return ""
}

func convertToUint(v any) uint {
	switch val := v.(type) {
	case uint:
		return val
	case int:
		return uint(val)
	case int64:
		return uint(val)
	case float64:
		return uint(val)
	case string:

		if result, err := strconv.ParseUint(val, 10, 64); err == nil {
			return uint(result)
		}
		var digits []byte
		for i := 0; i < len(val); i++ {
			if val[i] >= '0' && val[i] <= '9' {
				digits = append(digits, val[i])
			}
		}
		if len(digits) > 0 {
			if result, err := strconv.ParseUint(string(digits), 10, 64); err == nil {
				return uint(result)
			}
		}
		return 0
	default:
		return 0
	}
}

func convertToString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	default:
		return ""
	}
}

// LogLogin 登录日志
func LogLogin(userID uint, username, ip, userAgent string) {
	entry := &AuditEntry{
		UserID:    userID,
		Username:  username,
		Action:    "login",
		Module:    "auth",
		Resource:  "session",
		IP:        ip,
		UserAgent: userAgent,
	}
	DefaultAuditManager.saveAuditLog(entry)
}

// LogLogout 登出日志
func LogLogout(userID uint, username, ip string) {
	entry := &AuditEntry{
		UserID:   userID,
		Username: username,
		Action:   "logout",
		Module:   "auth",
		Resource: "session",
		IP:       ip,
	}
	DefaultAuditManager.saveAuditLog(entry)
}

// LogCustom 自定义日志
func LogCustom(userID uint, username, action, module, resource, resourceID string, detail any) {
	detailJSON, _ := json.Marshal(detail)
	entry := &AuditEntry{
		UserID:     userID,
		Username:   username,
		Action:     action,
		Module:     module,
		Resource:   resource,
		ResourceID: resourceID,
		Detail:     string(detailJSON),
	}
	DefaultAuditManager.saveAuditLog(entry)
}

// DataChangeMiddleware 数据变更审计中间件
func DataChangeMiddleware(module, resource string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
	}
}

// GetAuditDroppedCount 暴露给监控/可观测层（兼容旧接口）
func GetAuditDroppedCount() int64 {
	return DefaultAuditManager.GetDroppedCount()
}

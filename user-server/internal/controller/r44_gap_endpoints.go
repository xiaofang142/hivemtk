package controller

import (
	"context"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"

	ksvc "hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/reporting"
	"hivemtk-user/internal/service"
	emailsvc "hivemtk-user/internal/service/email"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// BackupGapController backup 页面端点组
type BackupGapController struct {
	svc        *service.BackupGapService
	backupSvc  *service.BackupService
	restoreSvc *service.RestoreService
}

// NewBackupGapController 构造（backup/restore 服务由 router 注入）
func NewBackupGapController(backupSvc *service.BackupService, restoreSvc *service.RestoreService) *BackupGapController {
	return &BackupGapController{
		svc:        service.NewBackupGapServiceFromGlobal(),
		backupSvc:  backupSvc,
		restoreSvc: restoreSvc,
	}
}

// @Summary      查询备份列表（id/大小/校验和/状态）
// @Tags      backup-gap
// @Router    /api/backup/list [get]
// List GET /api/backup/list → [{id, createdAt, size, checksum, status, type, name}]（复用既有 backups 表）
func (c *BackupGapController) List(ctx *gin.Context) {
	rows, err := c.svc.ListBackups(ctx.Request.Context())
	if HandleServiceError(ctx, err) {
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{
			"id": r.ID, "name": r.Name, "type": r.Type,
			"status": r.Status, "size": r.Size, "checksum": r.Checksum, "createdAt": r.CreatedAt,
		})
	}
	response.Success(ctx, out, "ok")
}

// @Summary      查询备份统计（数量与总大小）
// @Tags      backup-gap
// @Router    /api/backup/stats [get]
// Stats GET /api/backup/stats
func (c *BackupGapController) Stats(ctx *gin.Context) {
	st, err := c.svc.Stats(ctx.Request.Context())
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, st, "ok")
}

// GetStrategy GET /api/backup/strategy
func (c *BackupGapController) GetStrategy(ctx *gin.Context) {
	response.Success(ctx, c.svc.GetStrategy(ctx.Request.Context()), "ok")
}

// @Summary      策略已保存
// @Tags      backup-gap
// @Router    /api/backup/strategy [put]
// SaveStrategy PUT /api/backup/strategy
func (c *BackupGapController) SaveStrategy(ctx *gin.Context) {
	var req service.BackupStrategy
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}
	if err := c.svc.SaveStrategy(ctx.Request.Context(), &req); HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, req, "策略已保存")
}

// @Summary      备份已启动
// @Tags      backup-gap
// @Router    /api/backup/create [post]
// Create POST /api/backup/create（复用 BackupService.CreateBackupSimple，异步执行）
func (c *BackupGapController) Create(ctx *gin.Context) {
	b, err := c.backupSvc.CreateBackupSimple(ctx.Request.Context(), 0, "manual-"+time.Now().Format("20060102150405"), "full")
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, gin.H{"id": b.ID, "status": b.Status}, "备份已启动")
}

// RagEvalGapController RAG 评测端点组
type RagEvalGapController struct {
	svc *service.RagEvalGapService
}

// NewRagEvalGapController 构造（检索端口复用既有 RagSearcher 混合检索管线）
func NewRagEvalGapController() *RagEvalGapController {
	searcher := ksvc.NewRagSearcher()
	svc := service.NewRagEvalGapServiceFromGlobal(func(ctx context.Context, productID, query string) ([]string, error) {
		chunks, err := searcher.Search(ctx, query, 5)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(chunks))
		for _, ch := range chunks {
			out = append(out, ch.Content)
		}
		return out, nil
	})
	// 上次进程的评测 goroutine 已随进程结束，残留的 running 行原地标失败，避免列表永远显示「进行中」。
	if n, err := svc.ReconcileInterrupted(context.Background()); err != nil {
		logger.Errorf("[rag-eval] 清理中断评测失败: %v", err)
	} else if n > 0 {
		logger.Infof("[rag-eval] 已把 %d 条中断的评测标记为失败", n)
	}
	return &RagEvalGapController{svc: svc}
}

// @Summary      查询最近一次 RAG 评测结果
// @Tags      rag-eval-gap
// @Router    /api/rag/eval/latest [get]
// Latest GET /api/rag/eval/latest
func (c *RagEvalGapController) Latest(ctx *gin.Context) {
	run, err := c.svc.Latest(ctx.Request.Context())
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, run, "ok")
}

// @Summary      查询 RAG 评测历史记录
// @Tags      rag-eval-gap
// @Router    /api/rag/eval/runs [get]
// Runs GET /api/rag/eval/runs?limit=20
func (c *RagEvalGapController) Runs(ctx *gin.Context) {
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	runs, err := c.svc.Runs(ctx.Request.Context(), limit)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, runs, "ok")
}

// @Summary      评测已启动（后台执行，稍后刷新查看结果）
// @Tags      rag-eval-gap
// @Router    /api/rag/eval/run [post]
// Run POST /api/rag/eval/run
func (c *RagEvalGapController) Run(ctx *gin.Context) {
	var body struct {
		ProductID string `json:"product_id"`
	}
	_ = ctx.ShouldBindJSON(&body)
	run, err := c.svc.RunAsync(ctx.Request.Context(), body.ProductID)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, run, "评测已启动（后台执行，稍后刷新查看结果）")
}

// @Summary      评估集已上传
// @Tags      rag-eval-gap
// @Router    /api/rag/eval/upload [post]
// Upload POST /api/rag/eval/upload (multipart file)
//
// 体积护栏：BodyLimit 中间件显式豁免 multipart（body_limit.go「跳过 multipart」
// 分支），本端点必须自带上限——服务层 csv.ReadAll 把请求体整读进内存，无上限时
// 认证用户可 POST 多 GB CSV 打出内存尖峰。档位对齐 egolite UploadArtifact 的
// 8MB 先例（评测集 CSV 行粒度小，8MB 远超实际量级）。
func (c *RagEvalGapController) Upload(ctx *gin.Context) {
	const maxEvalCSV = 8 << 20
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxEvalCSV+1024)
	file, header, err := ctx.Request.FormFile("file")
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "缺少 file 字段或超出 8MB 大小上限")
		return
	}
	defer func() { _ = file.Close() }()
	if header.Size > maxEvalCSV {
		response.Error(ctx, http.StatusRequestEntityTooLarge, "CSV 超过 8MB 上限")
		return
	}
	n, err := c.svc.UploadCSV(ctx.Request.Context(), file, ctx.PostForm("product_id"))
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, gin.H{"imported": n}, "评估集已上传")
}

// @Summary      baseline 必填（run id）
// @Tags      rag-eval-gap
// @Router    /api/rag/eval/diff [get]
// Diff GET /api/rag/eval/diff?baseline=N
func (c *RagEvalGapController) Diff(ctx *gin.Context) {
	bid, err := strconv.ParseUint(ctx.Query("baseline"), 10, 64)
	if err != nil || bid == 0 {
		response.Error(ctx, http.StatusBadRequest, "baseline 必填（run id）")
		return
	}
	res, err := c.svc.Diff(ctx.Request.Context(), uint(bid))
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, res, "ok")
}

// AnalyticsGapController cohort/path 端点组
type AnalyticsGapController struct {
	svc *service.CohortGapService
}

// NewAnalyticsGapController 构造
func NewAnalyticsGapController() *AnalyticsGapController {
	return &AnalyticsGapController{svc: service.NewCohortGapServiceFromGlobal()}
}

// @Summary      查询用户留存队列（cohort）分析
// @Tags      analytics-gap
// @Router    /api/analytics/cohort [get]
// Cohort GET /api/analytics/cohort?period=weekly
func (c *AnalyticsGapController) Cohort(ctx *gin.Context) {
	res, err := c.svc.Cohort(ctx.Request.Context(), 8)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, res, "ok")
}

// @Summary      查询用户行为路径分析
// @Tags      analytics-gap
// @Router    /api/analytics/path [get]
// Path GET /api/analytics/path?limit=5
func (c *AnalyticsGapController) Path(ctx *gin.Context) {
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "5"))
	res, err := c.svc.Path(ctx.Request.Context(), limit)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, res, "ok")
}

// EmailGapController 邮件送达端点组
type EmailGapController struct {
	svc *service.EmailGapService

	// /email/test-send 的可替换接缝：生产默认走 EmailService.Send 与退订名单，
	// 测试注入假实现即可断言"未退订才发、退订拒发"而不真连 SMTP / 数据库。
	testSendMail         func(ctx context.Context, to, subject, html string) (string, error)
	testSendUnsubscribed func(ctx context.Context, email string) bool
	testSendLimiter      *testSendRateLimiter
}

// maxTestSendRecipients 单次测试发送的收件人上限。
// 测试发信是连通性验证工具，不是群发通道；5 个足以覆盖"自己 + 同事 + 外部邮箱"。
const maxTestSendRecipients = 5

// testSendRateLimiter 按操作者（user_id）分桶的测试发信限流器：
// 突发 3 次、之后每分钟补 1 次，防止管理员账号被脚本化滥用为群发器。
type testSendRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rate.Limiter
}

func newTestSendRateLimiter() *testSendRateLimiter {
	return &testSendRateLimiter{buckets: make(map[string]*rate.Limiter)}
}

func (l *testSendRateLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		// 桶数量上限：键来自 user_id/ClientIP，正常规模很小；异常增长时整体重置，
		// 宁可让限流窗口短暂重开，也不让 map 无界增长。
		if len(l.buckets) >= 10000 {
			l.buckets = make(map[string]*rate.Limiter)
		}
		b = rate.NewLimiter(rate.Every(time.Minute), 3)
		l.buckets[key] = b
	}
	return b.Allow()
}

// NewEmailGapController 构造
func NewEmailGapController() *EmailGapController {
	unsub := emailsvc.NewEmailUnsubscribeService(nil)
	return &EmailGapController{
		svc:                  service.NewEmailGapServiceFromGlobal(),
		testSendUnsubscribed: unsub.IsUnsubscribed,
		testSendMail: func(ctx context.Context, to, subject, html string) (string, error) {
			svc := emailsvc.NewEmailServiceAuto(service.NewMessageHubService())
			return svc.Send(ctx, 0, to, subject, html, nil)
		},
		testSendLimiter: newTestSendRateLimiter(),
	}
}

// @Summary      查询邮件送达率统计（按天窗口）
// @Tags      email-gap
// @Router    /api/email/deliverability [get]
// Deliverability GET /api/email/deliverability?days=30
func (c *EmailGapController) Deliverability(ctx *gin.Context) {
	days, _ := strconv.Atoi(ctx.DefaultQuery("days", strconv.Itoa(reporting.DefaultWindowDays(ctx.Request.Context()))))
	st, err := c.svc.Deliverability(ctx.Request.Context(), days)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, st, "ok")
}

// @Summary      查询邮件退信原因分布
// @Tags      email-gap
// @Router    /api/email/bounces/breakdown [get]
// BounceBreakdown GET /api/email/bounces/breakdown
func (c *EmailGapController) BounceBreakdown(ctx *gin.Context) {
	days, _ := strconv.Atoi(ctx.DefaultQuery("days", strconv.Itoa(reporting.DefaultWindowDays(ctx.Request.Context()))))
	res, err := c.svc.BounceBreakdown(ctx.Request.Context(), days)
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, res, "ok")
}

// @Summary      查询发信域名信誉
// @Tags      email-gap
// @Router    /api/email/domain-reputation [get]
// DomainReputation GET /api/email/domain-reputation
func (c *EmailGapController) DomainReputation(ctx *gin.Context) {
	res, err := c.svc.DomainReputation(ctx.Request.Context())
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, res, "ok")
}

// @Summary      已暂停
// @Tags      email-gap
// @Router    /api/email/domains/{id}/suspend [post]
// SuspendDomain POST /api/email/domains/:id/suspend {domain}（Deliverability.vue 暂停按钮）
// 前端当前只传 row.id；id = 域名列表序号（1-based），按序号回查域名后写入暂停清单
func (c *EmailGapController) SuspendDomain(ctx *gin.Context) {
	var req struct {
		Domain string `json:"domain"`
	}
	_ = ctx.ShouldBindJSON(&req)
	if req.Domain == "" {
		list, err := c.svc.DomainReputation(ctx.Request.Context())
		if HandleServiceError(ctx, err) {
			return
		}
		id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
		if err != nil || id < 1 || int(id) > len(list) {
			response.Error(ctx, http.StatusBadRequest, "无效的域名 ID")
			return
		}
		req.Domain = list[id-1].Domain
	}
	if err := c.svc.SuspendEmailDomain(ctx.Request.Context(), req.Domain); err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(ctx, gin.H{"domain": req.Domain, "suspended": true}, "已暂停")
}

// @Summary POST /api/email/test-send {subject, html, to[]}
// @Tags      email-gap
// @Router    /api/email/test-send [post]
// TestSend POST /api/email/test-send {subject, html, to[]}
//
// 这是管理员连通性自测，不是群发入口：路由层 doRegAdmin + 本函数角色复核双重
// 限制；收件人 ≤5 并逐条解析去重；命中退订名单的收件人整单拒发；按操作者限流。
// 早先的实现对任意登录用户开放、无收件人上限、也不查退订名单，等于把租户 SMTP
// 域借给任何 agent 发任意 HTML（钓鱼/品牌滥用/配额耗尽）。
func (c *EmailGapController) TestSend(ctx *gin.Context) {
	// 纵深防御：路由已限管理员，但 handler 本身也拒绝非管理员，
	// 避免未来被误挂到 auth 组时静默恢复成任意用户可发。
	if role := ctx.GetString("role"); role != "admin" {
		response.Error(ctx, http.StatusForbidden, "权限不足，需要管理员权限")
		return
	}

	var req struct {
		Subject string   `json:"subject" binding:"required"`
		HTML    string   `json:"html" binding:"required"`
		To      []string `json:"to" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	recipients, ok := normalizeTestSendRecipients(req.To)
	if !ok {
		response.Error(ctx, http.StatusBadRequest,
			"收件人必须是合法邮箱且不超过 "+strconv.Itoa(maxTestSendRecipients)+" 个")
		return
	}

	// 按操作者限流（user_id 缺失时退化为 IP，仅用于测试装配缺失的防御路径）。
	actor := strconv.FormatUint(uint64(currentStaffUserID(ctx)), 10)
	if actor == "0" {
		actor = ctx.ClientIP()
	}
	if !c.testSendLimiter.Allow(actor) {
		response.Error(ctx, http.StatusTooManyRequests, "测试发信过于频繁，请稍后再试")
		return
	}

	// 发送前统一做退订检查：任一收件人已退订则整单拒发，避免"部分已发"后
	// 才发现合规拦截。查询失败按项目既有口径记日志并放行（IsUnsubscribed 的语义）。
	unsub := c.testSendUnsubscribed
	if unsub == nil {
		unsub = emailsvc.NewEmailUnsubscribeService(nil).IsUnsubscribed
	}
	for _, to := range recipients {
		if unsub(ctx.Request.Context(), to) {
			response.Error(ctx, http.StatusBadRequest, "收件人已退订，拒绝发送："+to)
			return
		}
	}

	send := c.testSendMail
	if send == nil {
		es := emailsvc.NewEmailServiceAuto(service.NewMessageHubService())
		send = func(ctx context.Context, to, subject, html string) (string, error) {
			return es.Send(ctx, 0, to, subject, html, nil)
		}
	}

	sent, failed := 0, 0
	var lastErr error
	for _, to := range recipients {
		if _, err := send(ctx.Request.Context(), to, req.Subject, req.HTML); err != nil {
			failed++
			lastErr = err
			continue
		}
		sent++
	}
	if sent == 0 && failed > 0 && lastErr != nil {
		response.Error(ctx, http.StatusServiceUnavailable, "测试发送失败（检查 SMTP 配置）: "+lastErr.Error())
		return
	}
	response.Success(ctx, gin.H{"sent": sent, "failed": failed}, "测试发送完成")
}

// normalizeTestSendRecipients 解析、校验并去重测试发信收件人。
// 返回 ok=false 表示存在非法地址或数量超限（调用方统一回 400）。
func normalizeTestSendRecipients(raw []string) ([]string, bool) {
	if len(raw) == 0 || len(raw) > maxTestSendRecipients {
		return nil, false
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" || strings.ContainsAny(item, "\r\n") {
			return nil, false
		}
		addr, err := mail.ParseAddress(item)
		if err != nil || addr.Address == "" || strings.ContainsAny(addr.Address, "\r\n") {
			return nil, false
		}
		key := strings.ToLower(addr.Address)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, addr.Address)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// @Summary      查询 RFM 用户分层矩阵
// @Tags      email-gap
// @Router    /api/user-segments/rfm [get]
// RFMMatrix GET /api/user-segments/rfm（矩阵行 [{recency, frequency, count}]）
func (c *EmailGapController) RFMMatrix(ctx *gin.Context) {
	rows, _, err := c.svc.RFMMatrix(ctx.Request.Context())
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, rows, "ok")
}

// @Summary      查询 RFM 分层汇总统计
// @Tags      email-gap
// @Router    /api/user-segments/rfm/stats [get]
// RFMMatrixStats GET /api/user-segments/rfm/stats
func (c *EmailGapController) RFMMatrixStats(ctx *gin.Context) {
	_, stats, err := c.svc.RFMMatrix(ctx.Request.Context())
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, stats, "ok")
}

// DLQBatchRetry POST /api/message-hub/dlq/batch-retry（重试全部死信）
func (c *EmailGapController) DLQBatchRetry(ctx *gin.Context) {
	n, err := c.svc.RetryDeadLetters(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"requeued": n}, "批量重试已入队")
}

// @Summary      精确匹配
// @Tags      email-gap
// @Router    /api/knowledge/playground/presets [get]
// PlaygroundPresets GET /api/knowledge/playground/presets（检索调参预设）
func (c *EmailGapController) PlaygroundPresets(ctx *gin.Context) {
	response.Success(ctx, gin.H{"list": []gin.H{
		{"name": "精确匹配", "top_k": 3, "threshold": 0.85, "rerank": true, "desc": "高阈值低召回——适合 FAQ 精准命中"},
		{"name": "均衡检索", "top_k": 5, "threshold": 0.70, "rerank": true, "desc": "默认推荐配置"},
		{"name": "广泛召回", "top_k": 10, "threshold": 0.50, "rerank": true, "desc": "低阈值高召回——适合开放探索"},
		{"name": "向量优先", "top_k": 5, "threshold": 0.65, "rerank": false, "desc": "语义相似优先，关闭重排降延迟"},
		{"name": "关键词优先", "top_k": 5, "threshold": 0.30, "rerank": true, "desc": "BM25 权重提升——适合型号/编号类查询"},
	}, "total": 5}, "ok")
}

// @Summary POST /api/clues/import/apply-suggestions
// @Tags      email-gap
// @Router    /api/clues/import/apply-suggestions [post]
func (c *EmailGapController) ClueApplySuggestions(ctx *gin.Context) {
	var req struct {
		Duplicates []struct {
			ExistingClueID int64          `json:"existingClueId"`
			Row            map[string]any `json:"row"`
		} `json:"duplicates"`
		Action string `json:"action"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}
	res, err := c.svc.ClueApplySuggestions(ctx.Request.Context(), req.Action, req.Duplicates)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"merged": res.Merged, "skipped": res.Skipped, "failed": res.Failed}, "处理完成")
}

// @Summary      已合并
// @Tags      email-gap
// @Router    /api/clues/{id}/merge [post]
// ClueMerge POST /api/clues/:id/merge {from:{...row}}
func (c *EmailGapController) ClueMerge(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的线索 ID")
		return
	}
	var req struct {
		From map[string]any `json:"from"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil || req.From == nil {
		response.Error(ctx, http.StatusBadRequest, "缺少 from 行数据")
		return
	}
	ok, err := c.svc.ClueMerge(ctx.Request.Context(), id, req.From)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"merged": ok}, "已合并")
}

// @Summary      已强制创建
// @Tags      email-gap
// @Router    /api/clues/force-create [post]
// ClueForceCreate POST /api/clues/force-create {row}
func (c *EmailGapController) ClueForceCreate(ctx *gin.Context) {
	var row map[string]any
	if err := ctx.ShouldBindJSON(&row); err != nil || row == nil {
		response.Error(ctx, http.StatusBadRequest, "缺少 row 数据")
		return
	}
	ok, err := c.svc.ClueForceCreate(ctx.Request.Context(), row)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"created": ok}, "已强制创建")
}

// @Summary      恢复将覆盖上述表现有数据（备份
// @Tags      backup-gap
// @Router    /api/backup/{id}/preview [get]
// BackupPreview GET /api/backup/:id/preview
func (c *BackupGapController) Preview(ctx *gin.Context) {
	id, ok := parseUintParam(ctx, "id")
	if !ok {
		return
	}
	b, err := c.backupSvc.GetBackupByID(ctx.Request.Context(), id)
	if HandleServiceError(ctx, err) {
		return
	}

	out, err := c.svc.PreviewTableStats(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	_ = b
	response.Success(ctx, out, "恢复将覆盖上述表现有数据（备份: "+b.BackupName+"），操作不可逆")
}

// @Summary      恢复指令已下发
// @Tags      backup-gap
// @Router    /api/backup/{id}/restore [post]
// BackupRestore POST /api/backup/:id/restore
func (c *BackupGapController) Restore(ctx *gin.Context) {
	id, ok := parseUintParam(ctx, "id")
	if !ok {
		return
	}
	rec, err := c.restoreSvc.RestoreBackup(ctx.Request.Context(), 0, &service.RestoreBackupRequest{BackupID: id})
	if HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, rec, "恢复指令已下发")
}

// @Summary      已删除
// @Tags      backup-gap
// @Router    /api/backup/{id} [delete]
// BackupDelete DELETE /api/backup/:id
func (c *BackupGapController) Delete(ctx *gin.Context) {
	id, ok := parseUintParam(ctx, "id")
	if !ok {
		return
	}
	if err := c.backupSvc.DeleteBackup(ctx.Request.Context(), id); HandleServiceError(ctx, err) {
		return
	}
	response.Success(ctx, gin.H{"deleted": true}, "已删除")
}

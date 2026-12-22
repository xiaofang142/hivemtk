package controller

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// csvSafeCell 中和 CSV 公式注入。实现已下沉到 pkg/utils（ops 导出复用同一份），
// 这里保留薄封装以稳定既有调用点。
func csvSafeCell(v string) string {
	return utils.CSVSafeCell(v)
}

// isEmptyJSONObject 判断请求体是不是空 JSON 对象（{} 或纯空白）。
// 空 body 是文档化的"按默认 90 天清理"入参，不触发未知字段守卫。
func isEmptyJSONObject(raw []byte) bool {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(raw), &m); err != nil {
		return false
	}
	return len(m) == 0
}

// OperationLogController 操作日志控制器
//
// 通过 service.OperationLogService 访问数据，遵循五层架构。
type OperationLogController struct {
	logSvc *service.OperationLogService
}

// NewOperationLogController 创建操作日志控制器实例
func NewOperationLogController() *OperationLogController {
	return &OperationLogController{
		logSvc: service.NewOperationLogService(),
	}
}

// @Summary 获取操作日志列表
// @Tags      operation-log
// @Router    /api/operation-logs [get]
// GetList 获取操作日志列表
func (c *OperationLogController) GetList(ctx *gin.Context) {
	cursor, cursorLimit, useCursor := utils.ParseCursorParams(ctx, 20)

	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "20"))

	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	if useCursor {
		pageSize = cursorLimit
	}

	filters := operationLogObjectFilters(ctx)
	username := strings.TrimSpace(ctx.Query("user"))
	if username == "" {
		username = strings.TrimSpace(ctx.Query("operator"))
	}
	if username == "" {
		username = strings.TrimSpace(ctx.Query("operator_name"))
	}
	if username != "" {
		filters["username"] = username
	}
	if userID := strings.TrimSpace(ctx.Query("user_id")); userID != "" {
		filters["user_id"] = userID
	}
	if action := ctx.Query("action"); action != "" {
		filters["action"] = action
	}
	if module := ctx.Query("module"); module != "" {
		filters["module"] = module
	}
	// start/end 是前端「增强日志」页使用的短参数名，与 start_time/end_time 同义。
	startTime := strings.TrimSpace(ctx.Query("start_time"))
	if startTime == "" {
		startTime = strings.TrimSpace(ctx.Query("start"))
	}
	if startTime != "" {
		filters["start_time"] = startTime
	}
	endTime := strings.TrimSpace(ctx.Query("end_time"))
	if endTime == "" {
		endTime = strings.TrimSpace(ctx.Query("end"))
	}
	if endTime != "" {
		filters["end_time"] = endTime
	}

	if useCursor {
		logs, total, nextCursor, err := c.logSvc.GetAllKeyset(ctx.Request.Context(), cursor, pageSize, filters)
		if err != nil {
			response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
			return
		}
		response.Success(ctx, gin.H{
			"list":        logs,
			"total":       total,
			"page_size":   pageSize,
			"next_cursor": nextCursor,
		}, "获取操作日志成功")
		return
	}

	logs, total, err := c.logSvc.GetAll(ctx.Request.Context(), page, pageSize, filters)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      logs,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取操作日志成功")
}

// @Summary 获取操作日志详情
// @Tags      operation-log
// @Router    /api/operation-logs/{id} [get]
// GetByID 获取操作日志详情
func (c *OperationLogController) GetByID(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的日志ID")
		return
	}

	log, err := c.logSvc.GetByID(ctx.Request.Context(), uint(id))
	if err != nil {
		// 只有"记录不存在"才是 404；DB 故障必须报 5xx——在审计场景里把
		// 数据库故障说成"日志不存在"等于暗示记录被删了。
		if service.IsRecordNotFound(err) {
			response.Error(ctx, http.StatusNotFound, "日志不存在")
			return
		}
		response.ErrorFromDB(ctx, err, "获取日志详情失败")
		return
	}
	if log == nil {
		response.Error(ctx, http.StatusNotFound, "日志不存在")
		return
	}

	response.Success(ctx, log, "获取日志详情成功")
}

// GetMyLogs 获取当前用户的操作日志
func (c *OperationLogController) GetMyLogs(ctx *gin.Context) {
	userID, exists := ctx.Get("user_id")
	if !exists {
		response.Error(ctx, http.StatusUnauthorized, "未找到用户信息")
		return
	}

	uid, ok := userID.(uint)
	if !ok {
		if f, ok := userID.(float64); ok {
			uid = uint(f)
		}
	}

	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(ctx.DefaultQuery("page_size", "20"))

	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	logs, total, err := c.logSvc.GetByUserID(ctx.Request.Context(), uid, page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      logs,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取操作日志成功")
}

// @Summary 获取操作日志统计
// @Tags      operation-log
// @Router    /api/operation-logs/statistics [get]
// GetStatistics 获取操作日志统计
func (c *OperationLogController) GetStatistics(ctx *gin.Context) {
	stats, err := c.logSvc.GetStatistics(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"total":        stats.Total,
		"module_stats": stats.ModuleStats,
		"action_stats": stats.ActionStats,
		"user_stats":   stats.UserStats,
	}, "获取统计信息成功")
}

// @Summary      导出操作日志(返回 CSV 文件流)
// @Tags      operation-log
// @Router    /api/operation-logs/export [get]
// ExportLogs 导出操作日志(返回 CSV 文件流)
// 支持 query: start_date, end_date, module
func (c *OperationLogController) ExportLogs(ctx *gin.Context) {
	pageSizeStr := ctx.DefaultQuery("page_size", "10000")
	pageSize, _ := strconv.Atoi(pageSizeStr)
	if pageSize <= 0 || pageSize > 50000 {
		pageSize = 10000
	}

	// 文档化过滤器必须真的生效（此前只写在注释里，导出总是全量）。
	filters := operationLogObjectFilters(ctx)
	if module := strings.TrimSpace(ctx.Query("module")); module != "" {
		filters["module"] = module
	}
	if raw := strings.TrimSpace(ctx.Query("start_date")); raw != "" {
		t, err := timeutil.ParseBusinessDate(raw)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "start_date 格式错误，需要 YYYY-MM-DD")
			return
		}
		filters["start_time"] = t
	}
	if raw := strings.TrimSpace(ctx.Query("end_date")); raw != "" {
		t, err := timeutil.ParseBusinessDate(raw)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "end_date 格式错误，需要 YYYY-MM-DD")
			return
		}
		// end_date 是包含当天：仓库按 created_at <= ? 过滤，取当天最后一纳秒。
		filters["end_time"] = t.AddDate(0, 0, 1).Add(-time.Nanosecond)
	}

	logs, err := c.logSvc.ExportAll(ctx.Request.Context(), pageSize, filters)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询日志失败，请稍后重试")
		return
	}

	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	_ = writer.Write([]string{"ID", "Module", "Action", "Username", "IP", "CreatedAt", "Resource", "ResourceID", "Detail"})
	for _, log := range logs {
		_ = writer.Write([]string{
			fmt.Sprintf("%d", log.ID),
			csvSafeCell(log.Module),
			csvSafeCell(log.Action),
			csvSafeCell(log.Username),
			csvSafeCell(log.IP),
			log.CreatedAt.Format("2006-01-02 15:04:05"),
			csvSafeCell(log.Resource), csvSafeCell(log.ResourceID), csvSafeCell(log.Detail),
		})
	}
	writer.Flush()

	filename := fmt.Sprintf("operation_logs_%s.csv", time.Now().Format("20060102_150405"))
	ctx.Header("Content-Type", "text/csv; charset=utf-8")
	ctx.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	ctx.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

func operationLogObjectFilters(ctx *gin.Context) map[string]any {
	username := strings.TrimSpace(ctx.Query("user"))
	if username == "" {
		username = strings.TrimSpace(ctx.Query("operator"))
	}
	if username == "" {
		username = strings.TrimSpace(ctx.Query("operator_name"))
	}
	return map[string]any{
		"resource":    strings.TrimSpace(ctx.Query("resource")),
		"resource_id": strings.TrimSpace(ctx.Query("resource_id")),
		"user_id":     strings.TrimSpace(ctx.Query("user_id")),
		"username":    username,
		"action":      strings.TrimSpace(ctx.Query("action")),
	}
}

// @Summary 清理指定日期之前的操作日志
// @Tags      operation-log
// @Router    /api/operation-logs/clean [post]
// CleanLogs 清理指定日期之前的操作日志
// 入参 JSON 可选: { before_date: "" } 或 { days: 90 }，缺省默认清理 90 天前
func (c *OperationLogController) CleanLogs(ctx *gin.Context) {
	// Raw 保留原始 body：破坏性接口必须能识别"参数根本没带上"的请求。
	// #825：前端曾传 { beforeDate }（camelCase），binding 只认 before_date，
	// 字段被静默忽略后回落 90 天默认窗口照删——"没报错"掩盖了参数没生效。
	raw, _ := ctx.GetRawData()
	var req struct {
		BeforeDate string `json:"before_date"`
		Days       int    `json:"days"`
	}
	// 重新填回 body 供 ShouldBindJSON 读取（GetRawData 消费过流）。
	ctx.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if err := ctx.ShouldBindJSON(&req); err != nil && err.Error() != "EOF" {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}
	// 两键全缺 = 调用方以为传了但没传对键：拒绝靠猜的默认清理。
	// 空 body（EOF/{}）维持文档化的 90 天缺省行为。
	hasKnownField := req.BeforeDate != "" || req.Days > 0
	if len(bytes.TrimSpace(raw)) > 0 && !hasKnownField && !isEmptyJSONObject(raw) {
		response.Error(ctx, http.StatusBadRequest,
			"请求参数无法识别：清理日期字段为 before_date（YYYY-MM-DD），天数板块为 days；未识别任何有效字段时拒绝执行破坏性清理")
		return
	}
	var cutoff time.Time
	if req.BeforeDate != "" {
		// 破坏性入参必须按业务时区落地：time.Parse 给 UTC 零点，在 UTC 容器上
		// 等于 CST 当天 08:00，会把用户以为「保留」的那天前 8 小时日志一并删掉。
		t, err := timeutil.ParseBusinessDate(req.BeforeDate)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "日期格式错误,需要 YYYY-MM-DD")
			return
		}
		cutoff = t
	} else if req.Days > 0 {
		cutoff = time.Now().AddDate(0, 0, -req.Days)
	} else {
		cutoff = time.Now().AddDate(0, 0, -90)
	}
	if err := c.logSvc.DeleteOldLogs(ctx.Request.Context(), cutoff); err != nil {
		response.ErrorFromDB(ctx, err, "清理失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{
		"before": cutoff.Format("2006-01-02 15:04:05"),
	}, "清理完成")
}

// DeleteLogs 批量删除操作日志
// 入参 JSON: { ids: [1, 2, 3] }
func (c *OperationLogController) DeleteLogs(ctx *gin.Context) {
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	if len(req.IDs) == 0 {
		response.Error(ctx, http.StatusBadRequest, "请选择要删除的日志")
		return
	}

	count, err := c.logSvc.DeleteByIDs(ctx.Request.Context(), req.IDs)
	if err != nil {
		response.ErrorFromDB(ctx, err, "删除失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"requested":     len(req.IDs),
		"deleted_count": count,
	}, "删除成功")
}

// @Summary      已回滚
// @Tags      operation-log
// @Router    /api/operation-logs/{id}/rollback [post]
// RollbackLog 回滚一条操作日志（Enhanced.vue 回滚按钮）
// POST /api/operation-logs/:id/rollback
func (c *OperationLogController) RollbackLog(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的日志 ID")
		return
	}
	operator := ""
	if v, ok := ctx.Get("username"); ok {
		operator, _ = v.(string)
	}
	rollbackLog, err := c.logSvc.Rollback(ctx.Request.Context(), uint(id), operator)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "回滚失败: "+err.Error())
		return
	}
	response.Success(ctx, rollbackLog, "审计快照已标记回滚（不含业务数据恢复）")
}

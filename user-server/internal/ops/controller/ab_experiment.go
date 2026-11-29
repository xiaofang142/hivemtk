package controller

import (
	"errors"
	"hivemtk-user/internal/ops/service"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ABExperimentController A/B 测试控制器
type ABExperimentController struct {
	abService *service.ABExperimentService
}

// NewABExperimentController 创建 A/B 测试控制器实例
func NewABExperimentController() *ABExperimentController {
	return &ABExperimentController{
		abService: service.NewABExperimentService(),
	}
}

// CreateExperiment 创建实验
func (c *ABExperimentController) CreateExperiment(ctx *gin.Context) {

	var req service.CreateExperimentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	// 创建人取 JWT 上下文，不取请求体：前端不会传，传了也不该被信任
	if uid, ok := ctx.Get("user_id"); ok {
		if id, ok := uid.(uint); ok {
			req.CreatedBy = id
		}
	}
	experiment, err := c.abService.CreateExperiment(ctx.Request.Context(), &req)
	if errhttp.HandleDBError(ctx, err, "创建实验") {
		return
	}

	response.Success(ctx, experiment, "创建成功")
}

// GetExperiment 获取实验详情
func (c *ABExperimentController) GetExperiment(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	experiment, err := c.abService.GetExperiment(ctx.Request.Context(), uint(id))
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.Error(ctx, http.StatusNotFound, "实验不存在")
			return
		}
		logger.Errorf("[ops] 获取实验失败 id=%d: %v", id, err)
		response.Error(ctx, http.StatusInternalServerError, "获取实验失败，请稍后重试")
		return
	}

	response.Success(ctx, experiment, "获取成功")
}

// GetExperimentList 获取实验列表
func (c *ABExperimentController) GetExperimentList(ctx *gin.Context) {
	// 查询与响应共用归一后的分页，避免仓储钳制后仍回显原始非法值。
	page, pageSize, err := utils.ParsePagination(ctx,
		utils.WithDefaultSize(10), utils.WithMaxSize(200), utils.WithAllowOverMax(true))
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}

	experiments, total, err := c.abService.GetExperimentList(ctx.Request.Context(), page, pageSize)
	if err != nil {
		logger.Errorf("[ops] 获取实验列表失败: %v", err)
		response.Error(ctx, http.StatusInternalServerError, "获取实验列表失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      experiments,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

// UpdateExperiment 更新实验
func (c *ABExperimentController) UpdateExperiment(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	var req service.CreateExperimentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	experiment, err := c.abService.UpdateExperiment(ctx.Request.Context(), uint(id), &req)
	if errhttp.HandleDBError(ctx, err, "更新实验") {
		return
	}

	response.Success(ctx, experiment, "更新成功")
}

// DeleteExperiment 删除实验
func (c *ABExperimentController) DeleteExperiment(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	err = c.abService.DeleteExperiment(ctx.Request.Context(), uint(id))
	if errors.Is(err, service.ErrExperimentNotDeletable) {
		response.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if errhttp.HandleDBError(ctx, err, "删除实验") {
		return
	}

	response.Success(ctx, nil, "删除成功")
}

// StartExperiment 启动实验
func (c *ABExperimentController) StartExperiment(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	if errhttp.HandleDBError(ctx, c.abService.StartExperiment(ctx.Request.Context(), uint(id)), "启动实验") {
		return
	}

	response.Success(ctx, nil, "启动成功")
}

// PauseExperiment 暂停实验
func (c *ABExperimentController) PauseExperiment(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	if errhttp.HandleDBError(ctx, c.abService.PauseExperiment(ctx.Request.Context(), uint(id)), "暂停实验") {
		return
	}

	response.Success(ctx, nil, "暂停成功")
}

// StopExperiment 停止实验
func (c *ABExperimentController) StopExperiment(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	if errhttp.HandleDBError(ctx, c.abService.StopExperiment(ctx.Request.Context(), uint(id)), "停止实验") {
		return
	}

	response.Success(ctx, nil, "停止成功")
}

// GetExperimentResults 获取实验结果
func (c *ABExperimentController) GetExperimentResults(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	results, err := c.abService.GetExperimentResults(ctx.Request.Context(), uint(id))
	if errhttp.HandleDBError(ctx, err, "获取实验结果") {
		return
	}

	response.Success(ctx, results, "获取成功")
}

// GetConversionEvents 获取转化事件列表
func (c *ABExperimentController) GetConversionEvents(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}

	page, pageSize, err := utils.ParsePagination(ctx,
		utils.WithDefaultSize(10), utils.WithMaxSize(200), utils.WithAllowOverMax(true))
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}

	events, total, err := c.abService.GetConversionEvents(ctx.Request.Context(), uint(id), page, pageSize)
	if errhttp.HandleDBError(ctx, err, "获取转化事件") {
		return
	}

	response.Success(ctx, gin.H{
		"list":      events,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

// GetAdvancedStats GET /api/ab-experiments/:id/stats?method=frequentist|bayesian
func (c *ABExperimentController) GetAdvancedStats(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}
	method := ctx.DefaultQuery("method", "frequentist")
	if method != "frequentist" && method != "bayesian" {
		response.Error(ctx, http.StatusBadRequest, "不支持的统计方法，仅支持 frequentist/bayesian")
		return
	}
	var out map[string]any
	switch method {
	case "bayesian":
		out, err = c.abService.GetBayesianTest(ctx.Request.Context(), uint(id))
	default:
		out, err = c.abService.GetAdvancedStats(ctx.Request.Context(), uint(id))
	}
	if errhttp.HandleDBError(ctx, err, "查询实验统计") {
		return
	}
	response.Success(ctx, out, "ok")
}

// GetExperimentDiagnostics GET /api/ab-experiments/:id/diagnostics
func (c *ABExperimentController) GetExperimentDiagnostics(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}
	out, err := c.abService.GetDiagnostics(ctx.Request.Context(), uint(id))
	if errhttp.HandleDBError(ctx, err, "查询实验诊断") {
		return
	}
	response.Success(ctx, out, "ok")
}

// GetExperimentCUPED GET /api/ab-experiments/:id/cuped
func (c *ABExperimentController) GetExperimentCUPED(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}
	out, err := c.abService.GetCUPED(ctx.Request.Context(), uint(id))
	if errhttp.HandleDBError(ctx, err, "查询 CUPED") {
		return
	}
	response.Success(ctx, out, "ok")
}

// PostSequentialTest POST /api/ab-experiments/:id/sequential-test {alpha}
func (c *ABExperimentController) PostSequentialTest(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}
	var req struct {
		Alpha float64 `json:"alpha"`
	}
	_ = ctx.ShouldBindJSON(&req)
	// alpha 是显著性水平，必须落在 (0,1)；缺省或越界时回落到 0.05，
	// 否则下游对数计算会得到 NaN/Inf 并原样返回给前端。
	if req.Alpha <= 0 || req.Alpha >= 1 {
		req.Alpha = 0.05
	}
	out, err := c.abService.GetSequentialTest(ctx.Request.Context(), uint(id), req.Alpha)
	if errhttp.HandleDBError(ctx, err, "序贯检验") {
		return
	}
	response.Success(ctx, out, "ok")
}

// PostBayesianTest POST /api/ab-experiments/:id/bayesian-test
func (c *ABExperimentController) PostBayesianTest(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}
	out, err := c.abService.GetBayesianTest(ctx.Request.Context(), uint(id))
	if errhttp.HandleDBError(ctx, err, "贝叶斯检验") {
		return
	}
	response.Success(ctx, out, "ok")
}

// GetResultsWithReach GET /api/ab-experiments/:id/results-with-reach
func (c *ABExperimentController) GetResultsWithReach(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的实验 ID")
		return
	}
	out, err := c.abService.GetResultsWithReach(ctx.Request.Context(), uint(id))
	if errhttp.HandleDBError(ctx, err, "查询触达聚合结果") {
		return
	}
	response.Success(ctx, out, "ok")
}

// requireExperimentOwnership 实验写口的行级归属校验（镜像大屏的
// requireScreenOwnership，dashboard_screen.go:92-112）：创建者或 admin/super_admin
// 才能操作；其余同租户用户一律 403。
func (c *ABExperimentController) requireExperimentOwnership(ctx *gin.Context, createdBy uint) bool {
	uidAny, _ := ctx.Get("user_id")
	uid, _ := uidAny.(uint)
	if uid == 0 {
		response.Error(ctx, http.StatusUnauthorized, "未找到用户信息")
		return false
	}
	if isDashboardAdmin(ctx) {
		return true
	}
	if createdBy != uid {
		response.Error(ctx, http.StatusForbidden, "仅创建者或管理员可操作该实验")
		return false
	}
	return true
}

// PostReachMetrics POST /api/ab-experiments/reach-metrics
// 批量上报触达指标（前端把 reach pipeline 的发送结果回灌到 AB 实验）。
//
// 服务端目前没有触达计数表/写入路径，因此本接口只做参数校验、实验存在性与
// 归属校验，然后明确返回 501。历史实现直接返回「触达指标已接收」但不落任何
// 数据（契约谎言 + 无实验归属校验），本实现不再制造成功假象。
// 写入路径落地前，调用方必须把 501 当作「未记录」处理。
func (c *ABExperimentController) PostReachMetrics(ctx *gin.Context) {
	var req struct {
		ExperimentID    uint   `json:"experiment_id"`
		Channel         string `json:"channel"`
		SentCount       int    `json:"sent_count"`
		DeliveredCount  int    `json:"delivered_count"`
		OpenCount       int    `json:"open_count"`
		ClickCount      int    `json:"click_count"`
		ConversionCount int    `json:"conversion_count"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "参数错误: "+err.Error())
		return
	}
	if req.ExperimentID == 0 {
		response.Error(ctx, http.StatusBadRequest, "experiment_id 必填")
		return
	}
	if strings.TrimSpace(req.Channel) == "" {
		response.Error(ctx, http.StatusBadRequest, "channel 必填")
		return
	}
	if req.SentCount < 0 || req.DeliveredCount < 0 || req.OpenCount < 0 ||
		req.ClickCount < 0 || req.ConversionCount < 0 {
		response.Error(ctx, http.StatusBadRequest, "触达计数不能为负数")
		return
	}

	// 先按租户作用域解析实验：不存在/跨租户 → 404；存在但非本人或管理员 → 403。
	exp, err := c.abService.GetExperiment(ctx.Request.Context(), req.ExperimentID)
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.Error(ctx, http.StatusNotFound, "实验不存在")
			return
		}
		if errhttp.HandleDBError(ctx, err, "校验实验归属") {
			return
		}
		response.Error(ctx, http.StatusInternalServerError, "校验实验归属失败，请稍后重试")
		return
	}
	if !c.requireExperimentOwnership(ctx, exp.CreatedBy) {
		return
	}

	response.Error(ctx, http.StatusNotImplemented,
		"触达指标回灌尚未实现：服务端未持久化任何数据，请勿视为已记录")
}

package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/geo/service"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// ProbeController 多引擎探针调试控制器
type ProbeController struct {
	probeSvc *service.ProbeService
}

// NewProbeController 构造探针控制器
func NewProbeController(probeSvc *service.ProbeService) *ProbeController {
	return &ProbeController{probeSvc: probeSvc}
}

// @Summary      调试单引擎探针
// @Tags      probe
// @Router    /api/geo/probe/test [post]
// TestSingle 调试单引擎探针
// POST /geo/probe/test  body: {"engine":"openai","query":"..."}
func (c *ProbeController) TestSingle(ctx *gin.Context) {
	var body struct {
		Engine string `json:"engine"`
		Query  string `json:"query"`
	}
	if !response.BindJSON(ctx, &body) {
		return
	}
	if body.Query == "" {
		response.Error(ctx, http.StatusBadRequest, "query 必填")
		return
	}
	result, err := c.probeSvc.TestSingle(ctx.Request.Context(), body.Engine, body.Query)
	if err != nil {
		// 分档（对齐 llm_error.go 的既有口径）：
		//   - engine 名不存在 → 400：这是调用方写错了参数，改参数即可。
		//   - 引擎调用失败（上游 429/5xx/超时、无可用 provider）→ 502/503：
		//     原来一律回 400 INVALID_PARAM_1001，把「上游配额超限，54 秒后重试」
		//     这种**可重试的服务端问题**报成了「你的请求参数无效」，前端因此
		//     把可重试错误当成用户输入错误，也让运维在 400 里找不见上流故障。
		if isUnknownProbeEngineErr(err) {
			response.Error(ctx, http.StatusBadRequest, err.Error())
			return
		}
		respondGeoLLMError(ctx, err, "单引擎探针")
		return
	}
	response.Success(ctx, result, "ok")
}

// isUnknownProbeEngineErr 判定「引擎名不存在」（service: `engine %s not found`）。
// 这是唯一属于调用方参数错误的探针失败；其余失败都是上游/装配问题。
func isUnknownProbeEngineErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "not found (available:")
}

// @Summary      触发所有引擎探针
// @Tags      probe
// @Router    /api/geo/probe/all [post]
// ProbeAll 触发所有引擎探针
// POST /geo/probe/all  body: {"query":"...", "rounds":1}（rounds 可选 1-5，多轮采样展示提及率）
func (c *ProbeController) ProbeAll(ctx *gin.Context) {
	var body struct {
		Query  string `json:"query"`
		Rounds int    `json:"rounds"`
	}
	if !response.BindJSON(ctx, &body) {
		return
	}
	if body.Query == "" {
		response.Error(ctx, http.StatusBadRequest, "query 必填")
		return
	}
	runs, errs, summary := c.probeSvc.ProbeAllEnginesSampled(ctx.Request.Context(), body.Query, body.Rounds)
	response.Success(ctx, gin.H{
		"runs":    runs,
		"errors":  errlistStrings(errs),
		"total":   len(runs),
		"failed":  len(errs),
		"summary": summary,
	}, "ok")
}

func errlistStrings(errs []error) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

// @Summary      已启动负面监控任务
// @Tags      probe
// @Router    /api/geo/probe/run-negative [post]
// RunNegativeMonitor 手动触发负面监控
// POST /geo/probe/run-negative
func (c *ProbeController) RunNegativeMonitor(ctx *gin.Context) {
	triggerProbeJob(ctx, service.JobNegativeMonitor, "已启动负面监控任务")
}

// @Summary      已启动 SOV 刷新任务
// @Tags      probe
// @Router    /api/geo/probe/run-sov [post]
// RunSOVRefresh 手动触发 SOV 刷新（SovBoard.vue 刷新按钮依赖）
// POST /geo/probe/run-sov
func (c *ProbeController) RunSOVRefresh(ctx *gin.Context) {
	triggerProbeJob(ctx, service.JobSOVRefresh, "已启动 SOV 刷新任务")
}

// @Summary      已启动信源同步任务
// @Tags      probe
// @Router    /api/geo/probe/run-source-sync [post]
// RunSourceSync 手动触发信源目录同步
// POST /geo/probe/run-source-sync
func (c *ProbeController) RunSourceSync(ctx *gin.Context) {
	triggerProbeJob(ctx, service.JobSourceSync, "已启动信源同步任务")
}

func triggerProbeJob(ctx *gin.Context, jobName, successMessage string) {
	outcome, err := service.GetGeoJobManager().TriggerForTenantOutcome(ctx.Request.Context(), jobName)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	switch outcome {
	case service.GeoJobTriggerStarted:
		response.Success(ctx, gin.H{"started": true}, successMessage)
	case service.GeoJobTriggerAccessDenied:
		response.Error(ctx, http.StatusForbidden, "未配置 GEO 或无主动开通记录，无法触发该任务")
	case service.GeoJobTriggerAccessCheckFailed:
		response.Error(ctx, http.StatusServiceUnavailable, "GEO 权限校验失败，请稍后重试")
	case service.GeoJobTriggerAlreadyRunning:
		response.Success(ctx, gin.H{"started": false}, "任务上一轮仍在运行，已跳过")
	case service.GeoJobTriggerLocked:
		response.Success(ctx, gin.H{"started": false}, "任务正在其他实例运行，已跳过")
	case service.GeoJobTriggerRecoveryFailed:
		response.Error(ctx, http.StatusServiceUnavailable, "回收旧运行记录失败，任务未启动")
	default:
		response.Error(ctx, http.StatusInternalServerError, "任务触发结果未知")
	}
}

// @Summary      返回当前装配的所有引擎名
// @Tags      probe
// @Router    /api/geo/probe/engines [get]
// ListAvailableEngines 返回当前装配的所有引擎名
// GET /geo/probe/engines
func (c *ProbeController) ListAvailableEngines(ctx *gin.Context) {
	engines := c.probeSvc.AvailableEngines(ctx.Request.Context())
	names := make([]string, 0, len(engines))
	for _, e := range engines {
		names = append(names, e.Name())
	}
	response.Success(ctx, names, "ok")
}

// @Summary      引擎数据来源（simulated/real/manual）
// @Tags      probe
// @Router    /api/geo/probe/engines/meta [get]
// ListEngineMeta 返回引擎名与数据来源，供前端标注“模拟/真实”。
func (c *ProbeController) ListEngineMeta(ctx *gin.Context) {
	engines := c.probeSvc.AvailableEngines(ctx.Request.Context())
	out := make([]gin.H, 0, len(engines))
	for _, e := range engines {
		out = append(out, gin.H{"name": e.Name(), "mode": service.ProbeModeOf(e)})
	}
	response.Success(ctx, out, "ok")
}

// @Summary      导入真实探针结果
// @Tags      probe
// @Router    /api/geo/probe/import [post]
// Import 人工导入第三方工具/人工复核得到的真实结果，mode 固定为 manual。
func (c *ProbeController) Import(ctx *gin.Context) {
	var body struct {
		Rows []service.ProbeImportRow `json:"rows"`
	}
	if !response.BindJSON(ctx, &body) {
		return
	}
	if len(body.Rows) == 0 {
		response.Error(ctx, http.StatusBadRequest, "rows 不能为空")
		return
	}
	if len(body.Rows) > 500 {
		response.Error(ctx, http.StatusBadRequest, "单次最多导入 500 行")
		return
	}
	created, skipped, errs := c.probeSvc.ImportRuns(ctx.Request.Context(), body.Rows)
	response.Success(ctx, gin.H{"created": created, "skipped": skipped, "errors": errs}, "导入完成")
}

// @Summary      最近探针运行记录（支持引擎过滤）
// @Tags      probe
// @Router    /api/geo/probe/runs [get]
// ListRuns 最近探针运行记录（支持引擎过滤）
// GET /geo/probe/runs?limit=20&engine=
func (c *ProbeController) ListRuns(ctx *gin.Context) {
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	engine := ctx.Query("engine")
	if engine != "" {
		list, _, err := c.probeSvc.ListRunsByEngine(ctx.Request.Context(), engine, 1, limit)
		if err != nil {
			response.ErrorFromDB(ctx, err, "查询探针记录失败")
			return
		}
		response.Success(ctx, list, "ok")
		return
	}
	list, err := c.probeSvc.ListRuns(ctx.Request.Context(), limit)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询探针记录失败")
		return
	}
	response.Success(ctx, list, "ok")
}

// SourceCatalogController 信源目录控制器
type SourceCatalogController struct {
	crawlerSvc *service.CrawlerService
}

// NewSourceCatalogController 构造信源目录控制器
func NewSourceCatalogController(crawlerSvc *service.CrawlerService) *SourceCatalogController {
	return &SourceCatalogController{crawlerSvc: crawlerSvc}
}

// @Summary      url 必填
// @Tags      source-catalog
// @Router    /api/geo/source-catalog/levels [get]
// ListLevels 根据 query 查 SOV 用 — 直接用 crawler.LookupSourceLevel
// GET /geo/source-catalog/levels?url=...
func (c *SourceCatalogController) LookupLevels(ctx *gin.Context) {
	url := ctx.Query("url")
	if url == "" {
		response.Error(ctx, http.StatusBadRequest, "url 必填")
		return
	}
	level, sc, err := c.crawlerSvc.LookupSourceLevel(ctx.Request.Context(), url)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(ctx, gin.H{"level": level, "source": sc}, "ok")
}

// EntityController 实体图谱控制器（读路径；写入由 entity_extractor 定时任务负责）
type EntityController struct {
	entitySvc *service.EntityService
	extractor *service.EntityExtractorService
}

// NewEntityController 构造实体控制器
func NewEntityController(es *service.EntityService, ex *service.EntityExtractorService) *EntityController {
	return &EntityController{entitySvc: es, extractor: ex}
}

// @Summary      查询实体列表
// @Tags      entity
// @Router    /api/geo/entity/list [get]
// ListEntities 查询实体列表
// GET /geo/entity/list?search=&type=&page=&limit=
func (c *EntityController) ListEntities(ctx *gin.Context) {
	search := ctx.Query("search")
	entityType := ctx.Query("type")
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	list, total, err := c.entitySvc.List(ctx.Request.Context(), search, entityType, page, limit)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询实体列表失败")
		return
	}
	response.Success(ctx, gin.H{"list": list, "total": total, "page": page, "page_size": limit}, "ok")
}

// @Summary      查询实体关系子图
// @Tags      entity
// @Router    /api/geo/entity/{id}/graph [get]
// GetGraph 查询实体关系子图
// GET /geo/entity/:id/graph?depth=2
func (c *EntityController) GetGraph(ctx *gin.Context) {
	id, _ := strconv.ParseUint(ctx.Param("id"), 10, 64)
	depth, _ := strconv.Atoi(ctx.DefaultQuery("depth", "2"))
	if id == 0 {
		response.Error(ctx, http.StatusBadRequest, "id 无效")
		return
	}
	rels, entities, err := c.entitySvc.Graph(ctx.Request.Context(), uint(id), depth)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询实体关系图失败")
		return
	}
	response.Success(ctx, gin.H{"entity_id": id, "depth": depth, "entities": entities, "relations": rels}, "ok")
}

// @Summary 从指定文档抽取实体
// @Tags      entity
// @Router    /api/geo/entities/extract [post]
// Extract 从指定文档抽取实体
// POST /geo/entities/extract
func (c *EntityController) Extract(ctx *gin.Context) {
	var body struct {
		DocID string `json:"doc_id" binding:"required"`
	}
	if !response.BindJSON(ctx, &body) {
		return
	}
	err := c.extractor.ExtractFromDocument(ctx.Request.Context(), body.DocID)
	if err != nil {
		// 服务层文案已自带「实体抽取失败：」前缀时不重复拼接
		msg := err.Error()
		if !strings.Contains(msg, "实体抽取失败") {
			msg = fmt.Sprintf("实体抽取失败: %v", err)
		}
		response.BusinessError(ctx, msg)
		return
	}
	response.Success(ctx, gin.H{"doc_id": body.DocID, "status": "completed"}, "实体抽取完成")
}

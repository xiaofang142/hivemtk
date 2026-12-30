package controller

import (
	"fmt"
	"net/http"

	"hivemtk-user/internal/geo/service"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// KeywordMiningController 关键词蒸馏 v2（下拉词 + 长尾组合 + 漏斗）
type KeywordMiningController struct {
	svc *service.KeywordMiningService
}

func NewKeywordMiningController(svc *service.KeywordMiningService) *KeywordMiningController {
	return &KeywordMiningController{svc: svc}
}

// @Summary POST /geo/keyword-mining/crawl-suggest
// @Tags      keyword-mining
// @Router    /api/geo/keyword-mining/crawl-suggest [post]
// CrawlSuggest POST /geo/keyword-mining/crawl-suggest
// body: {"seeds": ["CRM", "SCRM"], "engines": ["baidu","bing","google","360","sogou"]}
// 返回带 per_engine（各引擎去重前条数）与 errors（逐条抓取报错）：
// count=0 有两种意思（上游全挂 / 这词真没下拉词），只给 count 分不开。
func (c *KeywordMiningController) CrawlSuggest(ctx *gin.Context) {
	var req struct {
		Seeds   []string `json:"seeds" binding:"required"`
		Engines []string `json:"engines"`
	}
	if !response.BindJSON(ctx, &req) {
		return
	}
	// F-S045-01：种子×引擎是乘法放大的外部请求面，入口先限幅。
	// 超限直接 400（不静默截断）：调用方要明确知道自己的批次没有被完整执行。
	if len(req.Seeds) > service.MaxCrawlSuggestSeeds {
		response.Error(ctx, http.StatusBadRequest,
			fmt.Sprintf("seeds 最多 %d 个，本次 %d 个", service.MaxCrawlSuggestSeeds, len(req.Seeds)))
		return
	}
	if err := service.ValidateSuggestEngines(req.Engines); err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	outcome := c.svc.CrawlSuggest(ctx.Request.Context(), req.Seeds, req.Engines)
	saved, err := c.svc.SaveMiningResults(ctx.Request.Context(), req.Seeds, outcome.Keywords)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, "下拉词落库失败: "+err.Error())
		return
	}
	response.Success(ctx, gin.H{
		"count":      len(outcome.Keywords),
		"saved":      saved,
		"per_engine": outcome.PerEngine,
		"errors":     outcome.Errors,
		"keywords":   outcome.Keywords,
	}, "ok")
}

// @Summary POST /geo/keyword-mining/longtail
// @Tags      keyword-mining
// @Router    /api/geo/keyword-mining/longtail [post]
// CombineLongtail POST /geo/keyword-mining/longtail
// body: {"seeds": ["CRM"], "use_default_templates": true}
func (c *KeywordMiningController) CombineLongtail(ctx *gin.Context) {
	var req struct {
		Seeds           []string `json:"seeds" binding:"required"`
		UseDefaultTpls  bool     `json:"use_default_templates"`
		CustomTemplates []string `json:"custom_templates"`
	}
	if !response.BindJSON(ctx, &req) {
		return
	}
	// 缺省模板走 DB 优先字典（ActiveLongtailTemplates：缺行自动播种、故障 fail-open 回内置），
	// 保证管理员对 geo_dicts/longtail_templates 的修改在这条入口同样生效，与管线入口口径一致。
	templates := []service.LongtailTemplate{}
	if req.UseDefaultTpls || len(req.CustomTemplates) == 0 {
		templates = service.ActiveLongtailTemplates(ctx.Request.Context())
	}
	for _, t := range req.CustomTemplates {
		templates = append(templates, service.LongtailTemplate{Template: t})
	}
	results, err := c.svc.CombineLongtail(ctx.Request.Context(), req.Seeds, templates)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	saved, err := c.svc.SaveMiningResults(ctx.Request.Context(), req.Seeds, results)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, "长尾词落库失败: "+err.Error())
		return
	}
	response.Success(ctx, gin.H{"count": len(results), "saved": saved, "keywords": results}, "ok")
}

// @Summary      构建关键词挖掘漏斗
// @Tags      keyword-mining
// @Router    /api/geo/keyword-mining/funnel [get]
// BuildFunnel GET /geo/keyword-mining/funnel
func (c *KeywordMiningController) BuildFunnel(ctx *gin.Context) {
	f, err := c.svc.BuildFunnel(ctx.Request.Context())
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(ctx, f, "ok")
}

// @Summary      管线上一轮仍在运行，已跳过
// @Tags      keyword-mining
// @Router    /api/geo/keyword-mining/pipeline [post]
// TriggerPipeline POST /geo/keyword-mining/pipeline
// 异步触发关键词批量管线（4业务线×技术栈→展开→落库→有界SEO），执行历史查 /geo/jobs/runs
func (c *KeywordMiningController) TriggerPipeline(ctx *gin.Context) {
	outcome, err := service.GetGeoJobManager().TriggerForTenantOutcome(ctx.Request.Context(), service.JobKeywordPipeline)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	switch outcome {
	case service.GeoJobTriggerStarted:
		response.Success(ctx, gin.H{"started": true}, "ok")
	case service.GeoJobTriggerAccessDenied:
		response.Error(ctx, http.StatusForbidden, "未配置 GEO 或无主动开通记录，无法触发关键词管线")
	case service.GeoJobTriggerAccessCheckFailed:
		response.Error(ctx, http.StatusServiceUnavailable, "GEO 权限校验失败，请稍后重试")
	case service.GeoJobTriggerAlreadyRunning:
		response.Success(ctx, gin.H{"started": false}, "管线上一轮仍在运行，已跳过")
	case service.GeoJobTriggerLocked:
		response.Success(ctx, gin.H{"started": false}, "管线正在其他实例运行，已跳过")
	case service.GeoJobTriggerRecoveryFailed:
		response.Error(ctx, http.StatusServiceUnavailable, "回收旧运行记录失败，管线未启动")
	default:
		response.Error(ctx, http.StatusInternalServerError, "管线触发结果未知")
	}
}

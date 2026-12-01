package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/cache"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/geo/dto"
	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	baseservice "hivemtk-user/internal/service"
)

// 验证路径的单次付费调用上限（S046-02）：
//   - maxVerifyModels：每个对比模型是一次 8000-token 补全，Models 由请求体直传，
//     此前无上限，可把单次请求放大成 N 倍成本；
//   - maxNegativeQueries：负面监控的查询清单由 LLM 生成，不设上限时模型输出
//     直接决定外部探针扇出规模（兜底清单为 5 条）。
const (
	maxVerifyModels    = 5
	maxNegativeQueries = 5
)

type VerificationService struct {
	verifyRepo  repository.GeoVerifyResultRepository
	apiCallRepo repository.GeoAPICallRepository
	chainRepo   repository.GeoQueryChainRepository
	taskRepo    repository.GeoContentTaskRepository
	llm         *LLMAdapter
	probe       SearchProbe
	quota       func(ctx context.Context, weight int) error
}

// NewVerificationService 创建 AI 搜索验证服务
func NewVerificationService(
	vr repository.GeoVerifyResultRepository,
	acr repository.GeoAPICallRepository,
	chainRepo repository.GeoQueryChainRepository,
	taskRepo repository.GeoContentTaskRepository,
	adapter *LLMAdapter,
	probe SearchProbe,
) *VerificationService {
	if probe == nil {
		probe = NewDefaultSearchProbe()
	}
	return &VerificationService{
		verifyRepo:  vr,
		apiCallRepo: acr,
		chainRepo:   chainRepo,
		taskRepo:    taskRepo,
		llm:         adapter,
		probe:       probe,
	}
}

// SetQuotaGuard 覆盖验证路径的付费调用守卫（默认复用 ProbeDailyQuotaGuard）。
// 装配层/测试可注入替身；未注入时走探针每日配额。
func (s *VerificationService) SetQuotaGuard(g func(ctx context.Context, weight int) error) {
	s.quota = g
}

// checkVerifyBudget 验证路径的付费预算（S046-02）：
//  1. 复用探针每日配额（与 /geo/probe/* 同一计数器，weight=本次预计付费调用数：
//     探针 + 8000-token LLM 补全）；
//  2. 每租户每小时验证请求上限（参数中心 geo.verification_hourly_limit，默认 20），
//     防同一租户在日配额内短时间刷爆成本。
//
// Redis 不可用时与探针配额同策略 fail-open 并告警：护栏不放大故障面。
func (s *VerificationService) checkVerifyBudget(ctx context.Context, weight int) error {
	guard := s.quota
	if guard == nil {
		guard = ProbeDailyQuotaGuard
	}
	if err := guard(ctx, weight); err != nil {
		return err
	}
	limit := baseservice.GlobalConfigParam().GetInt(ctx, "geo", "verification_hourly_limit", 20)
	if limit <= 0 {
		return nil
	}
	c := cache.GetGlobalCache()
	if c == nil {
		logger.Ctx(ctx).Warn().Msg("[geo-verify] 全局缓存未装配，验证限流 fail-open 放行")
		return nil
	}
	tenantID, _ := tenant.FromContext(ctx)
	key := fmt.Sprintf("geo:verification:hourly:t%d:%s", tenantID, time.Now().Format("2006010215"))
	n, ierr := c.Incr(ctx, key, time.Hour)
	if ierr != nil {
		logger.Ctx(ctx).Warn().Err(ierr).Msg("[geo-verify] 验证限流计数失败（本次放行，后续按 0 重计）")
		return nil
	}
	if int(n) > limit {
		return bizerr.New(bizerr.CodeGeoProbeQuotaExceeded,
			fmt.Sprintf("本小时 AI 搜索验证次数已达上限（%d 次），请稍后再试或联系管理员调整 geo.verification_hourly_limit", limit))
	}
	return nil
}

type verifyLLMResponse struct {
	Response             string   `json:"response"`
	BrandMentioned       bool     `json:"brand_mentioned"`
	MentionCount         int      `json:"mention_count"`
	MentionPositions     []string `json:"mention_positions"`
	Sentiment            string   `json:"sentiment"`
	CompetitorsMentioned []string `json:"competitors_mentioned"`
	// BrandContext 品牌语境——品牌在什么语境下被提及
	//（如"价格对比"、"功能介绍"、"用户评价"、"行业排名"）。枚举值见
	// brandContextKnown；LLM 给出未知值时原样入库（varchar(50) 放得下短语），
	// 不硬猜——宁可存原文也不要静默归并掉语义。
	BrandContext string `json:"brand_context"`
}

// brandContextKnown 是品牌语境的常见枚举。仅用于报表分组提示，
// 不做写入拦截：LLM 的短语命中即归并，未命中原样保留。
var brandContextKnown = map[string]bool{
	"价格对比": true, "功能介绍": true, "用户评价": true, "行业排名": true,
	"使用教程": true, "产品推荐": true, "问题解答": true, "风险提示": true,
	"price_comparison": true, "feature_intro": true, "user_review": true,
	"industry_ranking": true, "tutorial": true, "recommendation": true,
	"qa": true, "risk_warning": true,
}

// normalizeBrandContext 把 LLM 输出的语境短语归一到中文展示键（与前端分组口径一致）；
// 未知短语原样返回。
func normalizeBrandContext(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	// 英文枚举先归并为中文键（与 brandContextKnown 的中文键同一集合）
	for en, zh := range map[string]string{
		"price_comparison": "价格对比", "feature_intro": "功能介绍", "user_review": "用户评价",
		"industry_ranking": "行业排名", "tutorial": "使用教程", "recommendation": "产品推荐",
		"qa": "问题解答", "risk_warning": "风险提示",
	} {
		if s == en {
			return zh
		}
	}
	if brandContextKnown[s] {
		return s
	}
	return s
}

func (s *VerificationService) VerifyArticle(ctx context.Context, req dto.VerifyRequest) (*model.GeoVerifyResult, error) {
	if len(req.Models) > maxVerifyModels {
		return nil, fmt.Errorf("单次验证最多支持 %d 个对比模型，当前请求 %d 个", maxVerifyModels, len(req.Models))
	}
	// weight：1 次外部探针 + 1 次主模型补全 + 每个对比模型 1 次（最坏情况全付费）。
	if berr := s.checkVerifyBudget(ctx, 1+1+len(req.Models)); berr != nil {
		return nil, berr
	}

	probeResult, probeErr := s.probe.Probe(ctx, req.Query)
	probeResponse := ""
	probeEngine := ""
	probeMode := ProbeModeSimulated
	if probeErr != nil {

		probeResponse = fmt.Sprintf("[探针错误：%v]", probeErr)
	} else {
		probeResponse = probeResult.Response
		probeEngine = probeResult.Engine
		probeMode = probeModeOrDefault(probeResult.Mode)
	}

	prompt := VerifySearchPrompt(ctx, req.BrandName, req.Query, probeResponse)

	resp, err := s.llm.GenerateJSON(ctx, "", prompt, 8000)
	if err != nil {
		return nil, fmt.Errorf("AI 搜索验证失败: %w", err)
	}
	s.recordAPICall(ctx, resp, "verify_search")

	parsed := parseVerifyResponse(resp.Content)

	engineTag := probeEngine
	if engineTag == "" {
		engineTag = "probe-failed"
	}

	// 多模型验证：req.Models 是 provider 名（/api/llm/models 返回的 name）。
	// 必须走真实的多 provider 调度，并按响应里的实际模型入库；此前用默认
	// provider 重复调用再贴上所请求的模型名，等于伪造多模型对比。
	extraProviders := make([]string, 0, len(req.Models))
	for _, name := range req.Models {
		name = strings.TrimSpace(name)
		if name != "" && name != resp.Provider {
			extraProviders = append(extraProviders, name)
		}
	}
	if len(extraProviders) > 0 {
		extraResults, multiErr := s.llm.GenerateJSONMultiModel(ctx, "", prompt, 8000, extraProviders)
		if multiErr != nil {
			logger.Warnf("[GEO verify] 多模型验证失败（仅保留主模型结果）: %v", multiErr)
		}
		for _, extraResp := range extraResults {
			extraParsed := parseVerifyResponse(extraResp.Content)
			s.recordAPICall(ctx, extraResp, "verify_search_multi")
			if err := s.verifyRepo.Create(ctx, &model.GeoVerifyResult{
				ArticleID:      req.ArticleID,
				BrandName:      req.BrandName,
				Model:          extraResp.Model,
				Engine:         engineTag,
				ProbeMode:      probeMode,
				Query:          req.Query,
				Response:       extraParsed.Response,
				BrandMentioned: extraParsed.BrandMentioned,
				MentionCount:   extraParsed.MentionCount,
				Sentiment:      extraParsed.Sentiment,
				Position:       strings.Join(extraParsed.MentionPositions, "; "),
			}); err != nil {
				logger.Warnf("[GEO verify] 多模型验证结果写入失败 model=%s: %v", extraResp.Model, err)
			}
		}
	}

	result := &model.GeoVerifyResult{
		ArticleID:      req.ArticleID,
		BrandName:      req.BrandName,
		Model:          resp.Model,
		Engine:         engineTag,
		ProbeMode:      probeMode,
		Query:          req.Query,
		Response:       parsed.Response,
		BrandMentioned: parsed.BrandMentioned,
		MentionCount:   parsed.MentionCount,
		Sentiment:      parsed.Sentiment,
		// 品牌语境入库（此前该列从未被写过——模型列悬空半年）
		BrandContext: normalizeBrandContext(parsed.BrandContext),
		Position:     strings.Join(parsed.MentionPositions, "; "),
	}
	if err := s.verifyRepo.Create(ctx, result); err != nil {
		return nil, fmt.Errorf("保存验证结果失败: %w", err)
	}

	if s.chainRepo != nil {
		position := "absent"
		if parsed.BrandMentioned {
			position = "candidate"
			if len(parsed.MentionPositions) > 0 && strings.Contains(strings.ToLower(parsed.MentionPositions[0]), "first") {
				position = "first"
			}
		}
		if parsed.Sentiment == "negative" {
			position = "negative"
		}
		if err := s.chainRepo.Append(ctx, &model.GeoQueryChain{
			ChainID:       fmt.Sprintf("verify:%s:%s", req.BrandName, req.ArticleID),
			Seq:           1,
			Query:         req.Query,
			Intent:        classifyIntent(req.Query),
			BrandName:     req.BrandName,
			BrandPosition: position,
			CitedURLs:     strings.Join(parsed.MentionPositions, ","),
			Source:        "probe",
		}); err != nil {
			logger.Warnf("[GEO verify] 决策链写入失败 brand=%s article=%s: %v", req.BrandName, req.ArticleID, err)
		}
	}

	return result, nil
}

func parseVerifyResponse(content string) *verifyLLMResponse {
	result := &verifyLLMResponse{}
	jsonStr := extractJSONObject(content)
	if jsonStr == "" {
		return result
	}
	_ = json.Unmarshal([]byte(jsonStr), result)
	return result
}

type negativeMonitorResult struct {
	Queries []struct {
		Query            string   `json:"query"`
		Response         string   `json:"response"`
		BrandMentioned   bool     `json:"brand_mentioned"`
		MentionCount     int      `json:"mention_count"`
		IsNegative       bool     `json:"is_negative"`
		NegativeScore    float64  `json:"negative_score"`
		NegativeKeywords []string `json:"negative_keywords"`
		RiskLevel        string   `json:"risk_level"`
		RiskDescription  string   `json:"risk_description"`
	} `json:"queries"`
	Summary struct {
		TotalQueries        int      `json:"total_queries"`
		HighRiskCount       int      `json:"high_risk_count"`
		MediumRiskCount     int      `json:"medium_risk_count"`
		LowRiskCount        int      `json:"low_risk_count"`
		AverageMentionCount float64  `json:"average_mention_count"`
		Alerts              []string `json:"alerts"`
		Recommendations     []string `json:"recommendations"`
	} `json:"summary"`
}

func (s *VerificationService) MonitorNegative(ctx context.Context, brandName string) (map[string]any, error) {
	// weight：最多 maxNegativeQueries 次外部探针 + 生成查询 1 次 + 汇总分析 1 次。
	if berr := s.checkVerifyBudget(ctx, maxNegativeQueries+2); berr != nil {
		return nil, berr
	}

	negativeQueries, err := s.generateNegativeQueries(ctx, brandName)
	if err != nil || len(negativeQueries) == 0 {

		negativeQueries = []string{
			brandName + " 缺点",
			brandName + " 问题",
			brandName + " 投诉",
			brandName + " 差评",
			brandName + " 骗局",
		}
	}

	var probeResults strings.Builder
	engineTag := ""
	for i, q := range negativeQueries {
		pr, probeErr := s.probe.Probe(ctx, q)
		if probeErr != nil {
			fmt.Fprintf(&probeResults, "--- 查询%d: %s ---\n[探针错误: %v]\n\n", i+1, q, probeErr)
			continue
		}
		if engineTag == "" {
			engineTag = pr.Engine
		}
		fmt.Fprintf(&probeResults, "--- 查询%d [%s]: %s ---\n%s\n\n", i+1, pr.Engine, q, pr.Response)
	}
	if engineTag == "" {
		engineTag = "probe-failed"
	}

	prompt := NegativeMonitorPrompt(ctx, brandName, probeResults.String())

	resp, err := s.llm.GenerateJSON(ctx, "", prompt, 8000)
	if err != nil {
		logger.Warn(fmt.Sprintf("[GEO Verify] LLM 不可用，降级负面监控: brand=%s err=%v", brandName, err))
		return map[string]any{
			"model":   "heuristic_fallback",
			"queries": []map[string]any{},
			"summary": map[string]any{
				"total_queries":         0,
				"high_risk_count":       0,
				"medium_risk_count":     0,
				"low_risk_count":        0,
				"average_mention_count": 0,
				"alerts":                []string{"LLM 不可用，本次负面监控为降级结果，请稍后重试"},
				"recommendations":       []string{},
			},
		}, nil
	}
	s.recordAPICall(ctx, resp, "negative_monitor")

	parsed := parseNegativeMonitorResult(resp.Content)
	for _, q := range parsed.Queries {
		result := &model.GeoVerifyResult{
			BrandName:      brandName,
			Model:          resp.Model,
			Engine:         engineTag,
			Query:          q.Query,
			Response:       q.Response,
			BrandMentioned: q.BrandMentioned,
			MentionCount:   q.MentionCount,
			Sentiment:      classifyNegativeSentiment(q.IsNegative, q.NegativeScore),
			Position:       q.RiskLevel,
		}
		if err := s.verifyRepo.Create(ctx, result); err != nil {
			logger.Warnf("[GEO Verify] 负面监控结果写入失败 brand=%s query=%s: %v", brandName, q.Query, err)
		}

		if s.taskRepo != nil && result.Sentiment == "negative" {
			if err := s.taskRepo.Create(ctx, &model.GeoContentTask{
				Keyword: q.Query,
				Intent:  classifyIntent(q.Query),
				GapType: "negative_counter",
				Detail: fmt.Sprintf("负面监控命中(risk=%s)：需生成澄清/对冲内容覆盖查询 %q 的 AI 答案",
					q.RiskLevel, q.Query),
				Status: "pending",
			}); err != nil {
				logger.Warnf("[GEO Verify] 负面对冲任务写入失败 query=%s: %v", q.Query, err)
			}
		}
	}
	return negativeResultToMap(parsed, resp.Model), nil
}

func (s *VerificationService) generateNegativeQueries(ctx context.Context, brandName string) ([]string, error) {
	prompt := fmt.Sprintf(`请为品牌 "%s" 生成 5 个用于负面监控的搜索查询。
要求：中文，每条查询格式为"品牌名 + 负面关键词/问题"，覆盖不同类型的负面风险。
仅返回 JSON 数组，格式：["查询1", "查询2", ...]`, brandName)

	resp, err := s.llm.GenerateJSON(ctx, "", prompt, 800)
	if err != nil {
		return nil, err
	}
	var queries []string
	jsonStr := extractJSONObject(resp.Content)
	if jsonStr == "" {

		if idx := strings.Index(resp.Content, "["); idx >= 0 {
			if end := strings.LastIndex(resp.Content, "]"); end > idx {
				jsonStr = resp.Content[idx : end+1]
			}
		}
	}
	if jsonStr != "" {
		_ = json.Unmarshal([]byte(jsonStr), &queries)
	}

	seen := make(map[string]bool)
	var clean []string
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q != "" && !seen[q] {
			seen[q] = true
			clean = append(clean, q)
		}
	}
	// 模型输出决定探针扇出规模：超出上限直接截断，其余忽略。
	if len(clean) > maxNegativeQueries {
		clean = clean[:maxNegativeQueries]
	}
	return clean, nil
}

func parseNegativeMonitorResult(content string) *negativeMonitorResult {
	result := &negativeMonitorResult{}
	jsonStr := extractJSONObject(content)
	if jsonStr == "" {
		return result
	}
	_ = json.Unmarshal([]byte(jsonStr), result)
	return result
}

func classifyNegativeSentiment(isNegative bool, score float64) string {
	if isNegative || score > 0.5 {
		return "negative"
	}
	return "neutral"
}

func negativeResultToMap(r *negativeMonitorResult, modelName string) map[string]any {
	queries := make([]map[string]any, 0, len(r.Queries))
	for _, q := range r.Queries {
		queries = append(queries, map[string]any{
			"query":             q.Query,
			"response":          q.Response,
			"brand_mentioned":   q.BrandMentioned,
			"mention_count":     q.MentionCount,
			"is_negative":       q.IsNegative,
			"negative_score":    q.NegativeScore,
			"negative_keywords": q.NegativeKeywords,
			"risk_level":        q.RiskLevel,
			"risk_description":  q.RiskDescription,
		})
	}
	return map[string]any{
		"model":   modelName,
		"queries": queries,
		"summary": map[string]any{
			"total_queries":         r.Summary.TotalQueries,
			"high_risk_count":       r.Summary.HighRiskCount,
			"medium_risk_count":     r.Summary.MediumRiskCount,
			"low_risk_count":        r.Summary.LowRiskCount,
			"average_mention_count": r.Summary.AverageMentionCount,
			"alerts":                r.Summary.Alerts,
			"recommendations":       r.Summary.Recommendations,
		},
	}
}

// GetVerifyResults 获取文章的验证结果列表
func (s *VerificationService) GetVerifyResults(ctx context.Context, articleID string) ([]*model.GeoVerifyResult, error) {
	return s.verifyRepo.GetByArticleID(ctx, articleID)
}

func (s *VerificationService) recordAPICall(ctx context.Context, resp *LLMResult, purpose string) {
	if s.apiCallRepo == nil || resp == nil {
		return
	}
	costUSD, costCNY := EstimateCostUSD(ctx, resp.Model, resp.InputTokens, resp.OutputTokens)
	call := &model.GeoAPICall{
		Provider:     resp.Provider,
		Model:        resp.Model,
		InputTokens:  resp.InputTokens,
		OutputTokens: resp.OutputTokens,
		CostUSD:      costUSD,
		CostCNY:      costCNY,
		Purpose:      purpose,
		Status:       "success",
	}
	// 成本记录失败必须出声：静默丢会让成本报表系统性少计。
	if err := s.apiCallRepo.Create(ctx, call); err != nil {
		logger.Warnf("[GEO 成本] API 调用记录写入失败 purpose=%s model=%s: %v", purpose, call.Model, err)
	}
}

// SetChainRepo 显式注入思维链仓储
func (s *VerificationService) SetChainRepo(r repository.GeoQueryChainRepository) {
	s.chainRepo = r
}

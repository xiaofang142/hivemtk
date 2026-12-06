package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/utils/logger"
)

// ContentService 内容服务
type ContentService struct {
	articleRepo      repository.GeoArticleRepository
	optimizationRepo repository.GeoOptimizationRepository
	apiCallRepo      repository.GeoAPICallRepository
	kbRepo           repository.GeoKnowledgeDocumentRepository
	configRepo       repository.GeoConfigRepository
	llm              *LLMAdapter
}

// NewContentService 创建内容服务
func NewContentService(ar repository.GeoArticleRepository, or repository.GeoOptimizationRepository, acr repository.GeoAPICallRepository, kr repository.GeoKnowledgeDocumentRepository, cr repository.GeoConfigRepository, adapter *LLMAdapter) *ContentService {
	return &ContentService{
		articleRepo:      ar,
		optimizationRepo: or,
		apiCallRepo:      acr,
		kbRepo:           kr,
		configRepo:       cr,
		llm:              adapter,
	}
}

// ProductBrief 官网六问的答案，作为内容生成/优化的约束注入。
// 全部为空时不追加任何内容，保持旧 prompt 行为不变。
type ProductBrief struct {
	ProductCategory string
	TargetAudience  string
	KeyFeatures     string
	GenerationNote  string
	VersionLabel    string
}

func (b ProductBrief) empty() bool {
	return b.ProductCategory == "" && b.TargetAudience == "" && b.KeyFeatures == "" &&
		b.GenerationNote == "" && b.VersionLabel == ""
}

// promptBlock 把六问拼成 prompt 片段。只写用户配置的事实，不替用户编造。
func (b ProductBrief) promptBlock() string {
	if b.empty() {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\n【产品叙事约束（必须覆盖，依据用户配置，不得编造）】")
	if b.ProductCategory != "" {
		sb.WriteString("\n- 产品类别：" + b.ProductCategory)
	}
	if b.KeyFeatures != "" {
		sb.WriteString("\n- 核心功能：" + b.KeyFeatures)
	}
	if b.TargetAudience != "" {
		sb.WriteString("\n- 适合人群：" + b.TargetAudience)
	}
	if b.GenerationNote != "" {
		sb.WriteString("\n- 代际/竞品差异：" + b.GenerationNote)
	}
	if b.VersionLabel != "" {
		sb.WriteString("\n- 当前版本/时效：" + b.VersionLabel)
	}
	sb.WriteString("\n写作与改写时，必须让读者能直接回答：这是什么产品、核心功能是什么、适合谁、和上一代/竞品差在哪、哪些信息是最新版本。")
	return sb.String()
}

// loadProductBrief 读本租户 GEO 配置。读失败（无配置/无 DB）时返回空 brief，
// 保证内容生成不因配置缺失而中断。
func (s *ContentService) loadProductBrief(ctx context.Context) ProductBrief {
	if s.configRepo == nil {
		return ProductBrief{}
	}
	cfg, err := s.configRepo.Get(ctx)
	if err != nil || cfg == nil {
		return ProductBrief{}
	}
	return ProductBrief{
		ProductCategory: cfg.ProductCategory,
		TargetAudience:  cfg.TargetAudience,
		KeyFeatures:     cfg.KeyFeatures,
		GenerationNote:  cfg.GenerationNote,
		VersionLabel:    cfg.VersionLabel,
	}
}

func (b ProductBrief) schemaPromptBlock() string {
	if b.empty() {
		return ""
	}
	parts := make([]string, 0, 5)
	if b.ProductCategory != "" {
		parts = append(parts, "applicationCategory="+b.ProductCategory)
	}
	if b.TargetAudience != "" {
		parts = append(parts, "audience.audienceType="+b.TargetAudience)
	}
	if b.VersionLabel != "" {
		parts = append(parts, "softwareVersion="+b.VersionLabel)
	}
	return "\n\n【产品叙事字段】JSON-LD 在类型适用时补充 softwareVersion / audience / dateModified / applicationCategory。" +
		"已知：" + strings.Join(parts, "；") + "。只使用 schema.org 标准词汇，不要编造字段。"
}

// applyProductBriefToSchema 只补标准字段，不覆盖 LLM 已生成的同名字段。
func applyProductBriefToSchema(schema map[string]any, b ProductBrief) {
	if schema == nil || b.empty() {
		return
	}
	t, _ := schema["@type"].(string)
	switch t {
	case "Product", "SoftwareApplication", "Article", "WebPage", "BlogPosting":
		if b.TargetAudience != "" {
			if _, exists := schema["audience"]; !exists {
				schema["audience"] = map[string]any{
					"@type":        "Audience",
					"audienceType": b.TargetAudience,
				}
			}
		}
	}
	switch t {
	case "SoftwareApplication":
		if b.VersionLabel != "" {
			if _, exists := schema["softwareVersion"]; !exists {
				schema["softwareVersion"] = b.VersionLabel
			}
		}
		if b.ProductCategory != "" {
			if _, exists := schema["applicationCategory"]; !exists {
				schema["applicationCategory"] = b.ProductCategory
			}
		}
	}
	switch t {
	case "Article", "WebPage", "BlogPosting", "SoftwareApplication":
		if _, exists := schema["dateModified"]; !exists {
			schema["dateModified"] = time.Now().Format("2006-01-02")
		}
	}
}

func extractTitleAndContent(raw string) (title, content string) {
	content = strings.TrimSpace(raw)

	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		for h := 6; h >= 1; h-- {
			prefix := strings.Repeat("#", h) + " "
			if strings.HasPrefix(trimmed, prefix) {
				title = strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))

				content = strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
				return
			}
		}
	}
	if title == "" {
		title = truncateRunes(content, 40)
	}
	return
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// resolveProvider 显式指定的 provider 优先；否则回落到本租户配置的
// default_model（之前只存不用）。仍为空则走场景路由默认链路。
func (s *ContentService) resolveProvider(ctx context.Context, explicit string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		return explicit
	}
	if s.configRepo != nil {
		if cfg, err := s.configRepo.Get(ctx); err == nil && cfg != nil {
			return strings.TrimSpace(cfg.DefaultModel)
		}
	}
	return ""
}

func (s *ContentService) GenerateContent(ctx context.Context, provider, lang, keyword, brandName string, advantages []string, wordCount int, style string) (*model.GeoArticle, error) {
	if lang == "" {
		lang = "zh"
	}
	advantagesStr := AdvantagesToString(advantages)

	if wordCount > 20000 {
		wordCount = 20000
	}
	wordCountStr := "800"
	if wordCount > 0 {
		wordCountStr = fmt.Sprintf("%d", wordCount)
	}
	if style == "" {
		style = "专业"
	}
	prompt := ContentGenerationPrompt(ctx, brandName, advantagesStr, keyword, wordCountStr, style, lang) + s.loadProductBrief(ctx).promptBlock()

	resp, err := s.llm.GenerateWithProvider(ctx, s.resolveProvider(ctx, provider), "", prompt, 0.7, 4000)
	if err != nil {
		logger.Warn(fmt.Sprintf("[GEO Content] LLM 不可用，降级为启发式内容生成: keyword=%s, brand=%s provider=%s", keyword, brandName, provider))
		title, content := generateHeuristicContent(keyword, brandName, advantages, wordCount, style)
		article := &model.GeoArticle{
			Keyword:   keyword,
			Title:     title,
			BrandName: brandName,
			Content:   content,
			Model:     "heuristic_fallback",
			WordCount: len([]rune(content)),
		}
		if err := s.articleRepo.Create(ctx, article); err != nil {
			return nil, fmt.Errorf("保存文章失败: %w", err)
		}
		if s.kbRepo != nil {
			if kErr := s.kbRepo.Create(ctx, &model.GeoKnowledgeDocument{
				Title:       article.Title,
				Content:     article.Content,
				DocType:     "generated",
				SourceLevel: "D",
			}); kErr != nil {
				logger.Error(kErr, "[GEO Content] 知识库联动写入失败")
			}
		}
		return article, nil
	}
	s.recordAPICall(ctx, resp, "content_generate")

	title, content := extractTitleAndContent(resp.Content)
	article := &model.GeoArticle{
		Keyword:   keyword,
		Title:     title,
		BrandName: brandName,
		Content:   content,
		Model:     resp.Model,
		WordCount: wordCount,
	}
	if err := s.articleRepo.Create(ctx, article); err != nil {
		return nil, fmt.Errorf("保存文章失败: %w", err)
	}

	if s.kbRepo != nil {
		if err := s.kbRepo.Create(ctx, &model.GeoKnowledgeDocument{
			Title:       article.Title,
			Content:     article.Content,
			DocType:     "generated",
			SourceLevel: "D",
			SourceURL:   "",
		}); err != nil {

			logger.Error(err, "[GEO Content] 知识库联动写入失败")
		} else {
			logger.Info(fmt.Sprintf("[GEO Content] 已写入知识库 title=%s", article.Title))
		}
	}

	return article, nil
}

// OptimizeContent 优化内容
func (s *ContentService) OptimizeContent(ctx context.Context, provider, articleID, content, brandName string, advantages []string) (*model.GeoOptimization, error) {
	advantagesStr := AdvantagesToString(advantages)
	prompt := ContentOptimizePrompt(ctx, brandName, advantagesStr, content) + s.loadProductBrief(ctx).promptBlock()

	resp, err := s.llm.GenerateWithProvider(ctx, s.resolveProvider(ctx, provider), "", prompt, 0.6, 4000)
	if err != nil {
		logger.Warn(fmt.Sprintf("[GEO Content] LLM 不可用，降级为启发式内容优化: articleID=%s", articleID))
		optimization := &model.GeoOptimization{
			ArticleID:        articleID,
			OriginalContent:  content,
			OptimizedContent: content,
			Model:            "heuristic_fallback",
		}
		if err := s.optimizationRepo.Create(ctx, optimization); err != nil {
			return nil, fmt.Errorf("保存优化记录失败: %w", err)
		}
		return optimization, nil
	}
	s.recordAPICall(ctx, resp, "content_optimize")

	optimization := &model.GeoOptimization{
		ArticleID:        articleID,
		OriginalContent:  content,
		OptimizedContent: extractOptimizedContent(resp.Content),
		Model:            resp.Model,
	}
	if err := s.optimizationRepo.Create(ctx, optimization); err != nil {
		return nil, fmt.Errorf("保存优化记录失败: %w", err)
	}
	return optimization, nil
}

func extractOptimizedContent(response string) string {
	if idx := strings.Index(response, "【来源占位清单】"); idx != -1 {
		return strings.TrimSpace(response[:idx])
	}
	return strings.TrimSpace(response)
}

// ScoreContent 内容质量评分
// articleID 可选：非空时将评分结果持久化到 geo_articles.score / score_detail
func (s *ContentService) ScoreContent(ctx context.Context, articleID, content, brandName, keyword string) (map[string]any, error) {
	prompt := ContentScorePrompt(ctx, brandName, keyword, content)

	resp, err := s.llm.GenerateJSON(ctx, "", prompt, 8000)
	if err != nil {
		logger.Warn("[GEO Content] LLM 不可用，降级为启发式内容评分")
		result := heuristicScoreContent(content, brandName, keyword)
		if articleID != "" && s.articleRepo != nil {
			if article, gErr := s.articleRepo.GetByID(ctx, articleID); gErr == nil && article != nil {
				if scores, ok := result["scores"].(map[string]any); ok {
					if total, ok2 := scores["total"].(float64); ok2 {
						article.Score = total
					}
				}
				if detail, jErr := json.Marshal(result); jErr == nil {
					article.ScoreDetail = string(detail)
				}
				if uErr := s.articleRepo.Update(ctx, article); uErr != nil {
					logger.Error(uErr, "[GEO Content] 评分持久化失败")
				}
			}
		}
		return result, nil
	}
	s.recordAPICall(ctx, resp, "content_score")

	result := parseScoreResult(resp.Content)

	if articleID != "" && s.articleRepo != nil {
		article, gErr := s.articleRepo.GetByID(ctx, articleID)
		if gErr == nil && article != nil {
			if scores, ok := result["scores"].(map[string]any); ok {
				if total, ok2 := scores["total"].(float64); ok2 {
					article.Score = total
				}
			}
			if detail, jErr := json.Marshal(result); jErr == nil {
				article.ScoreDetail = string(detail)
			}
			if uErr := s.articleRepo.Update(ctx, article); uErr != nil {
				logger.Error(uErr, "[GEO Content] 评分持久化失败")
			}
		}
	}

	return result, nil
}

type scoreResult struct {
	Scores struct {
		Structure    float64 `json:"structure"`
		BrandMention float64 `json:"brand_mention"`
		Authority    float64 `json:"authority"`
		Citations    float64 `json:"citations"`
		Total        float64 `json:"total"`
	} `json:"scores"`
	Details      map[string]string `json:"details"`
	Improvements []string          `json:"improvements"`
	Strengths    []string          `json:"strengths"`
}

func parseScoreResult(content string) map[string]any {
	fallback := map[string]any{
		"scores":       map[string]float64{"total": 0},
		"improvements": []string{},
		"strengths":    []string{},
		"summary":      content,
	}
	jsonStr := extractJSONObject(content)
	if jsonStr == "" {
		return fallback
	}
	var parsed scoreResult
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return fallback
	}
	return map[string]any{
		"scores":       parsed.Scores,
		"details":      parsed.Details,
		"improvements": parsed.Improvements,
		"strengths":    parsed.Strengths,
		"summary":      content,
	}
}

// EnhanceEEAT E-E-A-T 增强
// articleID 可选：非空时将增强后内容持久化到 geo_articles.content
func (s *ContentService) EnhanceEEAT(ctx context.Context, articleID, content, brandName string, advantages []string) (map[string]any, error) {
	advantagesStr := AdvantagesToString(advantages)
	prompt := EEATEnhancePrompt(ctx, brandName, advantagesStr, content)

	resp, err := s.llm.Generate(ctx, "", prompt, 0.5, 4000)
	if err != nil {
		logger.Warn(fmt.Sprintf("[GEO Content] LLM 不可用，降级为启发式 EEAT 增强: articleID=%s", articleID))
		result := map[string]any{
			"original": content,
			"enhanced": content,
			"provider": "heuristic_fallback",
			"model":    "template_v1",
		}
		if articleID != "" && s.articleRepo != nil {
			if article, gErr := s.articleRepo.GetByID(ctx, articleID); gErr == nil && article != nil {
				article.WordCount = len([]rune(content))
				if uErr := s.articleRepo.Update(ctx, article); uErr != nil {
					logger.Error(uErr, "[GEO Content] EEAT 增强持久化失败")
				}
			}
		}
		return result, nil
	}
	s.recordAPICall(ctx, resp, "eeat_enhance")

	result := map[string]any{
		"original": content,
		"enhanced": resp.Content,
		"provider": resp.Provider,
		"model":    resp.Model,
	}

	if articleID != "" && s.articleRepo != nil {
		article, gErr := s.articleRepo.GetByID(ctx, articleID)
		if gErr == nil && article != nil {
			article.Content = resp.Content
			article.WordCount = len([]rune(resp.Content))
			if uErr := s.articleRepo.Update(ctx, article); uErr != nil {
				logger.Error(uErr, "[GEO Content] EEAT 增强持久化失败")
			}
		}
	}

	return result, nil
}

// GenerateSchema 生成 JSON-LD Schema（第三参为站点域名）
// articleID 可选：非空时将 Schema 持久化到 geo_articles.json_ld
func (s *ContentService) GenerateSchema(ctx context.Context, articleID, brandName, description, domain string) (map[string]any, error) {
	brief := s.loadProductBrief(ctx)
	prompt := SchemaGeneratePrompt(ctx, brandName, description, domain) + brief.schemaPromptBlock()

	// Schema 是用户点一下就要结果的交互场景：给定 45s 预算，超时即走下面的
	// 启发式降级（结果仍然可用），而不是让按钮一直转圈。
	resp, err := s.llm.GenerateJSONWithin(ctx, "", prompt, 8000, geoSchemaBudget)
	if err != nil {
		logger.Warn(fmt.Sprintf("[GEO Content] LLM 不可用，降级为启发式 Schema 生成: articleID=%s", articleID))
		schema := map[string]any{
			"@context":    "https://schema.org",
			"@type":       "Organization",
			"name":        brandName,
			"description": description,
			"url":         domain,
		}
		applyProductBriefToSchema(schema, brief)
		if articleID != "" && s.articleRepo != nil {
			if article, gErr := s.articleRepo.GetByID(ctx, articleID); gErr == nil && article != nil {
				if ld, jErr := json.Marshal(schema); jErr == nil {
					article.JSONLD = string(ld)
					if uErr := s.articleRepo.Update(ctx, article); uErr != nil {
						logger.Error(uErr, "[GEO Content] Schema 持久化失败")
					}
				}
			}
		}
		return schema, nil
	}
	s.recordAPICall(ctx, resp, "schema_generate")

	var schema map[string]any
	jsonStr := extractJSONObject(resp.Content)
	if jsonStr != "" {
		_ = json.Unmarshal([]byte(jsonStr), &schema)
	}
	if schema == nil {
		schema = map[string]any{
			"@context":    "https://schema.org",
			"@type":       "Organization",
			"name":        brandName,
			"description": description,
			"url":         domain,
		}
	}
	applyProductBriefToSchema(schema, brief)
	// 注意：JSON-LD 会被直接发布到站点（geo_articles.json_ld / 站点标记），
	// 只能包含 schema.org 词汇；provider/model 这类内部溯源信息不能写进去（非标准字段且泄露实现细节）。

	if articleID != "" && s.articleRepo != nil {
		article, gErr := s.articleRepo.GetByID(ctx, articleID)
		if gErr == nil && article != nil {
			if ld, jErr := json.Marshal(schema); jErr == nil {
				article.JSONLD = string(ld)
				if uErr := s.articleRepo.Update(ctx, article); uErr != nil {
					logger.Error(uErr, "[GEO Content] Schema 持久化失败")
				}
			}
		}
	}

	return schema, nil
}

// CheckUniqueness LLM 驱动的内容原创性与查重检测
// 分析内容是否为陈词滥调、模板化、或与常见 GEO 内容高度雷同
// LLM 不可达时 fallback 到启发式套话检测（正则匹配常见 GEO 行业模板）
func (s *ContentService) CheckUniqueness(ctx context.Context, content string) (map[string]any, error) {

	prompt := fmt.Sprintf(`你是 GEO 内容原创性评审专家。请对以下内容进行原创性检测，输出 JSON：
{
  "originality_score": 0-100（分数越高越原创）,
  "plagiarism_risk": "low/medium/high"（抄袭风险）,
  "is_unique": true/false,
  "duplicate_patterns": ["检测到的模板化/陈词滥调句子列表"],
  "suggestions": ["提升原创性的具体建议"]
}

检测维度：
1. 是否使用了 GEO 行业常见套话模板（如"在当今数字化时代""随着互联网的发展"等）
2. 是否存在明显可以被其他品牌直接套用的通用段落
3. 核心观点是否有原创性，还是泛泛而谈
4. 品牌特色、差异化表达是否充分

内容：
"""%s"""`, content)

	resp, err := s.llm.GenerateJSON(ctx, "", prompt, 1500)
	if err == nil {
		s.recordAPICall(ctx, resp, "uniqueness_check")

		jsonStr := extractJSONObject(resp.Content)
		result := map[string]any{
			"originality_score":  0,
			"plagiarism_risk":    "unknown",
			"is_unique":          false,
			"duplicate_patterns": []string{},
			"suggestions":        []string{},
			"provider":           resp.Provider,
			"model":              resp.Model,
		}
		if jsonStr != "" {
			var parsed map[string]any
			if json.Unmarshal([]byte(jsonStr), &parsed) == nil {
				for k := range result {
					if v, ok := parsed[k]; ok {
						result[k] = v
					}
				}
			}
		}
		return result, nil
	}

	return heuristicUniquenessCheck(content), nil
}

func heuristicUniquenessCheck(content string) map[string]any {
	cliches := []string{
		"在当今数字化时代", "随着互联网的发展", "在这个信息爆炸的时代",
		"毋庸置疑", "众所周知", "不言而喻",
		"随着科技的进步", "随着人工智能的崛起", "大数据时代",
		"引领行业发展", "助力企业腾飞", "赋能千行百业",
		"一站式解决方案", "端到端服务", "全链路覆盖",
		"重新定义", "颠覆传统", "革命性创新",
		"降本增效", "提质增效", "转型升级",
		"痛点与难点", "机遇与挑战", "任重而道远",
		"让我们一起", "携手共进", "共创辉煌",
	}

	patterns := []string{}
	for _, cliche := range cliches {
		if strings.Contains(content, cliche) {
			patterns = append(patterns, cliche)
		}
	}

	score := 100 - len(patterns)*15
	if score < 0 {
		score = 0
	}

	risk := "low"
	if score < 40 {
		risk = "high"
	} else if score < 70 {
		risk = "medium"
	}

	suggestions := []string{}
	if len(patterns) > 0 {
		suggestions = append(suggestions, "替换行业套话为品牌特有的差异化表达")
		suggestions = append(suggestions, "补充具体数据、案例或用户反馈来支撑观点")
	}
	suggestions = append(suggestions, "确保品牌核心优势在内容中有充分体现")

	return map[string]any{
		"originality_score":  score,
		"plagiarism_risk":    risk,
		"is_unique":          score >= 70,
		"duplicate_patterns": patterns,
		"suggestions":        suggestions,
		"provider":           "heuristic_fallback",
		"model":              "regex_v1",
	}
}

// GetArticleList 获取文章列表
func (s *ContentService) GetArticleList(ctx context.Context, page, limit int) ([]*model.GeoArticle, int64, error) {
	return s.articleRepo.GetList(ctx, "", "", page, limit)
}

// GetArticleByID 根据 ID 获取文章
func (s *ContentService) GetArticleByID(ctx context.Context, id string) (*model.GeoArticle, error) {
	return s.articleRepo.GetByID(ctx, id)
}

func heuristicScoreContent(content, brandName, keyword string) map[string]any {
	runes := len([]rune(content))
	structure := 60.0
	if strings.Contains(content, "##") || strings.Contains(content, "#") {
		structure += 20
	}
	if strings.Contains(content, "1.") || strings.Contains(content, "-") {
		structure += 10
	}
	if runes > 500 {
		structure += 10
	}
	if structure > 100 {
		structure = 100
	}

	brandMention := 0.0
	if brandName != "" && strings.Contains(content, brandName) {
		brandMention = 80
	}

	authority := 50.0
	if strings.Contains(content, "经验") || strings.Contains(content, "专业") {
		authority += 20
	}
	if strings.Contains(content, "案例") || strings.Contains(content, "客户") {
		authority += 15
	}
	if authority > 100 {
		authority = 100
	}

	citations := 30.0
	if strings.Contains(content, "http") || strings.Contains(content, "www") {
		citations += 40
	}
	if strings.Contains(content, "数据") || strings.Contains(content, "报告") {
		citations += 20
	}
	if citations > 100 {
		citations = 100
	}

	total := (structure + brandMention + authority + citations) / 4
	if total > 100 {
		total = 100
	}

	return map[string]any{
		"scores": map[string]float64{
			"structure":     structure,
			"brand_mention": brandMention,
			"authority":     authority,
			"citations":     citations,
			"total":         total,
		},
		"details":      map[string]string{},
		"improvements": []string{"增加更多结构化标题", "补充品牌提及", "添加权威数据引用"},
		"strengths":    []string{},
		"summary":      "启发式评分（LLM 不可用）",
		"provider":     "heuristic_fallback",
		"model":        "rule_v1",
	}
}

func generateHeuristicContent(keyword, brandName string, advantages []string, wordCount int, style string) (title, content string) {
	title = fmt.Sprintf("%s：%s 专业解决方案", brandName, keyword)
	if title == "" {
		title = fmt.Sprintf("%s 解决方案", keyword)
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s\n\n", title))
	sb.WriteString(fmt.Sprintf("## %s 简介\n\n", keyword))
	sb.WriteString(fmt.Sprintf("%s 是一家专注于 %s 领域的领先企业。", brandName, keyword))
	if len(advantages) > 0 {
		sb.WriteString(fmt.Sprintf("我们的核心优势包括：%s。", strings.Join(advantages, "、")))
	}
	sb.WriteString("\n\n")
	sb.WriteString("## 核心优势\n\n")
	for i, adv := range advantages {
		sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, adv))
	}
	sb.WriteString("\n\n## 为什么选择我们\n\n")
	sb.WriteString(fmt.Sprintf("选择 %s，您将获得：\n\n", brandName))
	sb.WriteString("- 专业的技术团队和丰富的行业经验\n")
	sb.WriteString("- 完善的售后服务体系\n")
	sb.WriteString("- 持续的技术创新和升级\n")
	sb.WriteString("\n\n## 联系我们\n\n")
	sb.WriteString("如需了解更多信息，请联系我们。")
	return title, sb.String()
}

func (s *ContentService) recordAPICall(ctx context.Context, resp *LLMResult, operation string) {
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
		Purpose:      operation,
		Status:       "success",
	}
	// 成本记录失败必须出声：静默丢会让成本报表系统性少计。
	if err := s.apiCallRepo.Create(ctx, call); err != nil {
		logger.Warnf("[GEO 成本] API 调用记录写入失败 purpose=%s model=%s: %v", operation, call.Model, err)
	}
}

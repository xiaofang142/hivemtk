package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/reporting"

	"gorm.io/gorm"
)

type GeoDecisionAnalyticsService struct {
	verifyRepo  repository.GeoVerifyResultRepository
	probeRepo   repository.GeoProbeRunRepository
	configRepo  repository.GeoConfigRepository
	taskRepo    repository.GeoContentTaskRepository
	chainRepo   repository.GeoQueryChainRepository
	crawler     repository.GeoCrawlerVisitRepository
	llm         *LLMAdapter
	apiCallRepo repository.GeoAPICallRepository
}

func NewGeoDecisionAnalyticsService(
	vr repository.GeoVerifyResultRepository,
	pr repository.GeoProbeRunRepository,
	cfgr repository.GeoConfigRepository,
	tr repository.GeoContentTaskRepository,
	cr repository.GeoQueryChainRepository,
	crawler repository.GeoCrawlerVisitRepository,
	llmAdapter *LLMAdapter,
	apiCallRepo repository.GeoAPICallRepository,
) *GeoDecisionAnalyticsService {
	return &GeoDecisionAnalyticsService{
		verifyRepo: vr, probeRepo: pr, configRepo: cfgr,
		taskRepo: tr, chainRepo: cr, crawler: crawler,
		llm: llmAdapter, apiCallRepo: apiCallRepo,
	}
}

type SOVEntry struct {
	Brand        string  `json:"brand"`
	IsOwn        bool    `json:"is_own"`
	Mentions     int64   `json:"mentions"`
	TotalMention int64   `json:"total_mentions_all_brands"`
	SOV          float64 `json:"sov_percent"`
	AvgSentiment string  `json:"avg_sentiment"`
}

func (s *GeoDecisionAnalyticsService) GetShareOfVoice(ctx context.Context, intent string) ([]SOVEntry, error) {
	return s.GetShareOfVoiceBetween(ctx, intent, time.Time{}, time.Time{})
}

func (s *GeoDecisionAnalyticsService) GetShareOfVoiceDays(ctx context.Context, intent string, days int) ([]SOVEntry, error) {
	var since, until time.Time
	if days > 0 {
		until = time.Now()
		since = until.AddDate(0, 0, -days)
	}
	return s.GetShareOfVoiceBetween(ctx, intent, since, until)
}

func (s *GeoDecisionAnalyticsService) GetShareOfVoiceBetween(ctx context.Context, intent string, since, until time.Time) ([]SOVEntry, error) {

	brandList := []string{}
	ownBrand := ""
	if s.configRepo != nil {
		cfg, err := s.configRepo.Get(ctx)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if err == nil && cfg != nil {
			ownBrand = strings.TrimSpace(cfg.BrandName)
			seenBrands := make(map[string]bool)
			if ownBrand != "" {
				brandList = append(brandList, ownBrand)
				seenBrands[strings.ToLower(ownBrand)] = true
			}
			if cp := strings.TrimSpace(cfg.Competitors); cp != "" {
				for _, c := range strings.Split(cp, "、") {
					c = strings.TrimSpace(c)
					brandKey := strings.ToLower(c)
					if brandKey != "" && !seenBrands[brandKey] {
						brandList = append(brandList, c)
						seenBrands[brandKey] = true
					}
				}
			}
		}
	}

	if len(brandList) == 0 {
		return []SOVEntry{}, nil
	}

	var probeRuns []*model.GeoProbeRun
	if s.probeRepo != nil {
		var rows []*model.GeoProbeRun
		var err error
		if !since.IsZero() {
			rows, err = s.probeRepo.ListBetween(ctx, since, until)
		} else {
			rows, err = s.probeRepo.ListRecent(ctx, 500)
		}
		if err != nil {
			return nil, err
		}
		probeRuns = rows
	}

	type agg struct {
		count    int64
		positive int64
		negative int64
	}
	byBrand := map[string]*agg{}
	if ownBrand != "" {
		byBrand[ownBrand] = &agg{}
	}
	var total int64

	for _, run := range probeRuns {
		haystack := strings.ToLower(run.Query + " " + run.Response)
		for _, brand := range brandList {
			brandLower := strings.ToLower(brand)
			if strings.Contains(haystack, brandLower) {
				a, ok := byBrand[brand]
				if !ok {
					a = &agg{}
					byBrand[brand] = a
				}
				a.count++
				total++
				if run.Sentiment == "positive" {
					a.positive++
				} else if run.Sentiment == "negative" {
					a.negative++
				}
			}
		}
	}

	out := make([]SOVEntry, 0, len(byBrand))
	for brand, a := range byBrand {
		sentiment := "neutral"
		if a.positive > a.negative {
			sentiment = "positive"
		} else if a.negative > a.positive {
			sentiment = "negative"
		}
		out = append(out, SOVEntry{
			Brand: brand, IsOwn: brand == ownBrand, Mentions: a.count, TotalMention: total,
			SOV: safeDivF(a.count, total) * 100, AvgSentiment: sentiment,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SOV != out[j].SOV {
			return out[i].SOV > out[j].SOV
		}
		return out[i].Brand < out[j].Brand
	})
	return out, nil
}

func safeDivF(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

type ContentFormatAttributionRow struct {
	Intent        string  `json:"intent"`
	ContentFormat string  `json:"content_format"`
	Queries       int64   `json:"queries"`
	Mentions      int64   `json:"mentions"`
	MentionRate   float64 `json:"mention_rate"`
	CitedQueries  int64   `json:"cited_queries"`
	CitationRate  float64 `json:"citation_rate"`
}

type ContentFormatAttributionReport struct {
	Days int                           `json:"days"`
	Rows []ContentFormatAttributionRow `json:"rows"`
}

func (s *GeoDecisionAnalyticsService) GetContentFormatAttribution(ctx context.Context, days int, startDate, endDate string) (*ContentFormatAttributionReport, error) {
	if days <= 0 || days > 90 {
		days = reporting.DefaultWindowDays(ctx)
	}
	if s.chainRepo == nil {
		return &ContentFormatAttributionReport{Days: days, Rows: []ContentFormatAttributionRow{}}, nil
	}
	var (
		rows []*model.GeoQueryChain
		err  error
	)
	start, startErr := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	end, endErr := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if startErr == nil && endErr == nil {
		if end.Before(start) {
			end = start
		}
		until := end.AddDate(0, 0, 1)
		rows, err = s.chainRepo.ListBetween(ctx, start, until)
		days = int(until.Sub(start).Hours() / 24)
	} else {
		rows, err = s.chainRepo.ListSince(ctx, time.Now().AddDate(0, 0, -days))
	}
	if err != nil {
		return nil, err
	}
	return BuildContentFormatAttribution(days, rows), nil
}

const ContentFormatAttributionSampleFloor = 10

func BuildContentFormatAttribution(days int, chains []*model.GeoQueryChain) *ContentFormatAttributionReport {
	ctx := context.Background()
	type agg struct {
		queries  int64
		mentions int64
		cited    int64
	}
	byIntent := map[string]*agg{}
	for _, c := range chains {
		if c == nil {
			continue
		}
		intent := c.Intent
		if strings.TrimSpace(intent) == "" {
			intent = "未分类"
		}
		a, ok := byIntent[intent]
		if !ok {
			a = &agg{}
			byIntent[intent] = a
		}
		a.queries++
		if c.BrandPosition != "" && c.BrandPosition != "absent" {
			a.mentions++
		}
		if strings.TrimSpace(c.CitedURLs) != "" {
			a.cited++
		}
	}
	order := make([]string, 0, len(byIntent))
	for k := range byIntent {
		order = append(order, k)
	}
	sort.Slice(order, func(i, j int) bool {
		if byIntent[order[i]].queries != byIntent[order[j]].queries {
			return byIntent[order[i]].queries > byIntent[order[j]].queries
		}
		return order[i] < order[j]
	})
	out := make([]ContentFormatAttributionRow, 0, len(order))
	for _, intent := range order {
		a := byIntent[intent]
		row := ContentFormatAttributionRow{
			Intent:       intent,
			Queries:      a.queries,
			Mentions:     a.mentions,
			MentionRate:  safeDivF(a.mentions, a.queries),
			CitedQueries: a.cited,
			CitationRate: safeDivF(a.cited, a.queries),
		}
		if st := GetIntentStrategy(ctx, intent); intent != "未分类" && st.Intent == intent {
			row.ContentFormat = st.ContentFormat
		}
		out = append(out, row)
	}
	return &ContentFormatAttributionReport{Days: days, Rows: out}
}

func (s *GeoDecisionAnalyticsService) selfBrandSOV(ctx context.Context) float64 {
	if s.configRepo == nil || s.probeRepo == nil {
		return 0
	}
	cfg, err := s.configRepo.Get(ctx)
	if err != nil || cfg == nil {
		return 0
	}
	brand := strings.TrimSpace(cfg.BrandName)
	if brand == "" {
		return 0
	}
	entries, err := s.GetShareOfVoiceBetween(ctx, "", time.Time{}, time.Time{})
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if e.Brand == brand {
			return e.SOV
		}
	}
	return 0
}

func (s *GeoDecisionAnalyticsService) RecordCrawlerVisit(ctx context.Context, keyword, userAgent, path, engine string) error {
	return s.crawler.Create(ctx, &model.GeoCrawlerVisit{
		Keyword: keyword, UserAgent: userAgent, Path: path, Engine: engine, Source: model.CrawlerSourceUnknown,
	})
}

type CrawlerStatsResponse struct {
	DataSource     CrawlerDataSource           `json:"data_source"`
	Summary        CrawlerStatsSummary         `json:"summary"`
	KeywordStats   []repository.KeywordStatRow `json:"keyword_stats"`
	DomainStats    []repository.DomainStatRow  `json:"domain_stats"`
	KeywordCompare []KeywordCompareRow         `json:"keyword_compare"`
	DomainCompare  []DomainCompareRow          `json:"domain_compare"`
	CoverageScore  float64                     `json:"self_site_probe_share_pct"`
}

type CrawlerDataSource struct {
	Kind                   string `json:"kind"`
	SuccessCriteria        string `json:"success_criteria"`
	ExternalCrawlVerified  bool   `json:"external_crawl_verified"`
	IndexingVerified       bool   `json:"indexing_verified"`
	UnattributedRecords    string `json:"unattributed_records"`
	WindowDays             int    `json:"window_days"`
	ConfiguredUACount      int    `json:"configured_ua_count"`
	ConfiguredEngineGroups int    `json:"configured_engine_groups"`
}

func crawlerDataSource(ctx context.Context) CrawlerDataSource {
	uas := activeCrawlerUAs(ctx)
	groups := make(map[string]bool)
	for _, ua := range uas {
		groups[extractEngineFromUA(ua)] = true
	}
	return CrawlerDataSource{
		Kind: model.CrawlerSourceActiveUAProbe, SuccessCriteria: "http_2xx_3xx",
		UnattributedRecords: "excluded", WindowDays: 30,
		ConfiguredUACount: len(uas), ConfiguredEngineGroups: len(groups),
	}
}

type CrawlerStatsSummary struct {
	TodayVisits      int64   `json:"last_24h_probes"`
	ActiveKeywords   int64   `json:"active_keywords"`
	ActiveEngines    int64   `json:"active_engines"`
	ActiveDomains    int64   `json:"active_domains"`
	ALevelCount      int64   `json:"a_level_count"`
	AvgSOV           float64 `json:"avg_sov"`
	HiveMTKVisits    int64   `json:"self_site_probes"`
	CompetitorVisits int64   `json:"competitor_probes"`
}

type KeywordCompareRow struct {
	Keyword        string `json:"keyword"`
	HiveMTKVisits  int64  `json:"probe_count"`
	HiveMTKEngines int    `json:"probed_engine_groups"`
	TotalEngines   int    `json:"configured_engine_groups"`
}

type DomainCompareRow struct {
	Domain      string  `json:"domain"`
	IsSelfSite  bool    `json:"is_self_site"`
	IsHiveMTK   bool    `json:"is_hivemtk"`
	Visits      int64   `json:"probe_count"`
	Engines     int     `json:"engines"`
	SharePct    float64 `json:"probe_share_pct"`
	SourceLevel string  `json:"source_level"`
}

func (s *GeoDecisionAnalyticsService) GetCrawlerStats(ctx context.Context) (*CrawlerStatsResponse, error) {
	var err error
	ctx, err = crawlerTenantContext(ctx)
	if err != nil {
		return nil, err
	}
	var levelMap map[string]string
	if err := DictJSON(ctx, model.DictCategorySourceLevels, "map", `{"weibanzhushou.com":"B","tanmascrm.com":"C","fengchenscrm.com":"C","hubspot.com":"A","producthunt.com":"A","techcrunch.com":"A","intercom.com":"A","baidu.com":"A","google.com":"A","bing.com":"A"}`, &levelMap); err != nil || len(levelMap) == 0 {
		levelMap = nil
	}
	keywordRows, err := s.crawler.StatsByKeyword(ctx, 30)
	if err != nil {
		return nil, fmt.Errorf("读取关键词探测统计: %w", err)
	}
	domainRows, err := s.crawler.StatsByDomain(ctx, 30, levelMap)
	if err != nil {
		return nil, fmt.Errorf("读取站点探测统计: %w", err)
	}
	totalVisits, err := s.crawler.TotalVisits(ctx, 1)
	if err != nil {
		return nil, fmt.Errorf("读取近期探测数: %w", err)
	}
	activeKws, err := s.crawler.ActiveKeywords(ctx, 30)
	if err != nil {
		return nil, fmt.Errorf("读取探测关键词数: %w", err)
	}
	activeEngines, err := s.crawler.ActiveEngines(ctx, 30)
	if err != nil {
		return nil, fmt.Errorf("读取探测分组数: %w", err)
	}
	activeDomains, err := s.crawler.ActiveDomains(ctx, 30)
	if err != nil {
		return nil, fmt.Errorf("读取探测站点数: %w", err)
	}

	var aLevelCount int64
	for _, r := range domainRows {
		if r.SourceLevel == "A" {
			aLevelCount++
		}
	}

	source := crawlerDataSource(ctx)
	kwCompare := computeKeywordCompare(keywordRows, source.ConfiguredEngineGroups)
	domainCompare, hivemtkVisits, compVisits, coverage := computeDomainCompare(domainRows)
	avgSOV := s.selfBrandSOV(ctx)

	return &CrawlerStatsResponse{
		DataSource: source,
		Summary: CrawlerStatsSummary{
			TodayVisits:      totalVisits,
			ActiveKeywords:   activeKws,
			ActiveEngines:    activeEngines,
			ActiveDomains:    activeDomains,
			ALevelCount:      aLevelCount,
			AvgSOV:           avgSOV,
			HiveMTKVisits:    hivemtkVisits,
			CompetitorVisits: compVisits,
		},
		KeywordStats:   keywordRows,
		DomainStats:    domainRows,
		KeywordCompare: kwCompare,
		DomainCompare:  domainCompare,
		CoverageScore:  coverage,
	}, nil
}

func computeKeywordCompare(keywordRows []repository.KeywordStatRow, configuredGroups int) []KeywordCompareRow {

	type key struct{ kw, engine string }
	perEngine := map[key]int64{}
	perKW := map[string]int{}
	for _, r := range keywordRows {
		perEngine[key{r.Keyword, r.Engine}] += r.VisitCount
		if perKW[r.Keyword] == 0 {
			perKW[r.Keyword] = 1
		}
	}

	out := make([]KeywordCompareRow, 0, len(perKW))
	for kw := range perKW {
		var total int64
		engines := map[string]bool{}
		for k, v := range perEngine {
			if k.kw == kw {
				total += v
				engines[k.engine] = true
			}
		}
		out = append(out, KeywordCompareRow{
			Keyword:        kw,
			HiveMTKVisits:  total,
			HiveMTKEngines: len(engines),
			TotalEngines:   configuredGroups,
		})
	}
	return out
}

func computeDomainCompare(domainRows []repository.DomainStatRow) ([]DomainCompareRow, int64, int64, float64) {
	type domAgg struct {
		visits  int64
		engines map[string]bool
		level   string
		self    bool
	}
	bucket := map[string]*domAgg{}
	for _, r := range domainRows {
		d, ok := bucket[r.Domain]
		if !ok {
			d = &domAgg{engines: map[string]bool{}, level: r.SourceLevel}
			bucket[r.Domain] = d
		}
		d.visits += r.VisitCount
		d.engines[r.Engine] = true
		d.self = d.self || r.IsSelfSite
	}

	var totalAll int64
	for _, d := range bucket {
		totalAll += d.visits
	}

	var hivemtkVisits, compVisits int64
	out := make([]DomainCompareRow, 0, len(bucket))
	for domain, d := range bucket {
		isHive := d.self
		if isHive {
			hivemtkVisits += d.visits
		} else {
			compVisits += d.visits
		}
		var share float64
		if totalAll > 0 {
			share = float64(d.visits) / float64(totalAll) * 100
		}
		out = append(out, DomainCompareRow{
			Domain:      domain,
			IsSelfSite:  isHive,
			IsHiveMTK:   isHive,
			Visits:      d.visits,
			Engines:     len(d.engines),
			SharePct:    share,
			SourceLevel: d.level,
		})
	}

	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Visits > out[i].Visits {
				out[i], out[j] = out[j], out[i]
			}
		}
	}

	var coverage float64
	if hivemtkVisits+compVisits > 0 {
		coverage = float64(hivemtkVisits) / float64(hivemtkVisits+compVisits) * 100
		if coverage > 100 {
			coverage = 100
		}
	}

	return out, hivemtkVisits, compVisits, coverage
}

type InaccurateClaim struct {
	Claim      string `json:"claim"`
	Correction string `json:"correction,omitempty"`
	Severity   string `json:"severity"`
}

func (s *GeoDecisionAnalyticsService) DetectInaccurateClaims(ctx context.Context, brandName string) ([]InaccurateClaim, error) {
	prompt := fmt.Sprintf(`你是品牌声誉审计员。请针对品牌 "%s" 进行准确性审计：
然后检查 AI 回答中是否存在以下类型的不准确陈述：
1. 功能描述与实际不符（夸大或遗漏核心能力）
2. 定价信息错误或过时
3. 与竞品的错误对比结论
4. 过时版本/特性信息

如果发现不准确内容，以 JSON 数组返回：
[{"claim":"AI 的原话","correction":"正确表述","severity":"high|medium|low"}]
如果没有发现问题返回 []`, brandName)

	resp, err := s.llm.GenerateJSON(ctx, "", prompt, 8000)
	if err != nil {
		return nil, err
	}
	s.recordAPICall(ctx, resp, "inaccurate_claim_detection")

	var claims []InaccurateClaim
	content := strings.TrimSpace(resp.Content)
	if idx := strings.Index(content, "["); idx >= 0 {
		if end := strings.LastIndex(content, "]"); end > idx {
			if uerr := json.Unmarshal([]byte(content[idx:end+1]), &claims); uerr != nil {
				claims = nil
			}
		}
	}

	for _, c := range claims {
		if c.Claim == "" {
			continue
		}
		if err := s.taskRepo.Create(ctx, &model.GeoContentTask{
			Keyword: brandName,
			Intent:  "信息",
			GapType: "negative_counter",
			Detail: fmt.Sprintf("[不准确声明|%s] AI原话:%q → 正确:%q",
				c.Severity, truncateForLog(c.Claim, 120), truncateForLog(c.Correction, 120)),
			Status: "pending",
		}); err != nil {
			logger.Warnf("[GEO 不准确声明] 对冲任务写入失败 brand=%s: %v", brandName, err)
		}
	}
	return claims, nil
}

func (s *GeoDecisionAnalyticsService) recordAPICall(ctx context.Context, resp *LLMResult, purpose string) {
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
	if err := s.apiCallRepo.Create(ctx, call); err != nil {
		logger.Warnf("[GEO 成本] API 调用记录写入失败 purpose=%s model=%s: %v", purpose, call.Model, err)
	}
}

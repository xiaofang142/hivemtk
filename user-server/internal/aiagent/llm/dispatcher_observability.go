package llm

import (
	"context"
	"hash/fnv"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	TokenSourceActual    = "act" + "ual"
	TokenSourceEstimated = "est" + "imated"
	TokenSourceMissing   = "mis" + "sing"

	ModelTypeLocal = "local"
	ModelTypeCloud = "cloud"

	SourceDispatch = "dispatch"
	SourceCache    = "cache"
	SourceFallback = "fallback"
	SourceEmpty    = "null"

	EstimatorCharWeight    = "char_weight"
	EstimatorEmptyFallback = "empty_fallback"
)

var (
	missingCounter   int64
	totalCounter     int64
	missingThreshold = int64(20)
)

func InferVendor(baseURL string) string {
	low := strings.ToLower(baseURL)
	switch {
	case strings.Contains(low, "deepseek"):
		return "deepseek"
	case strings.Contains(low, "dashscope"), strings.Contains(low, "qwen"):
		return "qwen"
	case strings.Contains(low, "openai"), strings.Contains(low, "gpt"):
		return "openai"
	case strings.Contains(low, "zhipu"), strings.Contains(low, "glm"), strings.Contains(low, "bigmodel"):
		return "zhipu"
	case strings.Contains(low, "moonshot"), strings.Contains(low, "kimi"):
		return "moonshot"
	case strings.Contains(low, "127.0.0.1"), strings.Contains(low, "localhost"), strings.Contains(low, "mtk-llm"):
		return "local"
	default:
		return "other"
	}
}

func InferModelType(baseURL string) string {
	low := strings.ToLower(baseURL)
	if low == "" || strings.Contains(low, "127.0.0.1") || strings.Contains(low, "localhost") || strings.Contains(low, "mtk-llm") {
		return ModelTypeLocal
	}
	return ModelTypeCloud
}

func InferTokenSource(totalTokens int, content string) string {
	if totalTokens > 0 {
		return TokenSourceActual
	}
	if content != "" {
		return TokenSourceEstimated
	}
	return TokenSourceMissing
}

func ClassifyEstimator(tokenSource string) string {
	switch tokenSource {
	case TokenSourceEstimated:
		return EstimatorCharWeight
	case TokenSourceMissing:
		return EstimatorEmptyFallback
	default:
		return ""
	}
}

var (
	auditDBMu sync.RWMutex
	auditDB   *gorm.DB
)

func setAuditDB(d *gorm.DB) {
	auditDBMu.Lock()
	defer auditDBMu.Unlock()
	auditDB = d
}

func getAuditDB() *gorm.DB {
	auditDBMu.RLock()
	defer auditDBMu.RUnlock()
	return auditDB
}

func AttachAuditDB(d *gorm.DB) {
	setAuditDB(d)
}

type LogEntry struct {
	TraceID          string               `json:"trace_id"`
	Scenario         DispatchScenario     `json:"scenario"`
	Provider         string               `json:"provider"`
	Model            string               `json:"model"`
	PromptTokens     int                  `json:"prompt_tokens"`
	CompletionTokens int                  `json:"completion_tokens"`
	TotalTokens      int                  `json:"total_tokens"`
	Cost             float64              `json:"cost"`
	LatencyMs        int                  `json:"latency_ms"`
	Success          bool                 `json:"success"`
	ErrorMsg         string               `json:"error_msg"`
	FailureEvidence  ModelFailureEvidence `json:"-"`
	FromCache        bool                 `json:"from_cache"`
	ModelType        string               `json:"model_type"`
	Vendor           string               `json:"vendor"`
	BaseURL          string               `json:"base_url"`
	IsFallback       bool                 `json:"is_fallback"`
	PromptCost       float64              `json:"prompt_cost"`
	CompletionCost   float64              `json:"completion_cost"`
	TokenSource      string               `json:"token_source"`
	Estimator        string               `json:"estimator"`
	Source           string               `json:"source"`
	BillingSource    string               `json:"billing_source"`
	ScenarioProvider string               `json:"scenario_provider"`
	InternalLang     string               `json:"internal_lang,omitempty"`
	TargetLang       string               `json:"target_lang,omitempty"`
	CrossLingual     bool                 `json:"cross_lingual,omitempty"`
	GlossaryVersion  string               `json:"glossary_version,omitempty"`
	CacheHit         bool                 `json:"cache_hit,omitempty"`
}

func NewLogEntry(scenario DispatchScenario, provider *ProviderConfig, model string,
	promptTokens, completionTokens, totalTokens int, cost float64, latencyMs int,
	success bool, errMsg string, fromCache, isFallback bool, traceID, content, source string) *LogEntry {

	baseURL := ""
	if provider != nil {
		baseURL = provider.BaseURL
	}
	tokenSource := InferTokenSource(totalTokens, content)
	estimator := ClassifyEstimator(tokenSource)
	modelType := InferModelType(baseURL)
	vendor := InferVendor(baseURL)

	promptCost, completionCost := splitCost(cost, promptTokens, completionTokens, totalTokens)

	if fromCache {
		source = SourceCache
	} else if isFallback {

		source = SourceFallback
	}
	billingSource := LLMProviderSourceSelf
	if provider != nil && provider.ProviderSource() == LLMProviderSourcePlatform {
		billingSource = LLMProviderSourcePlatform
	}

	return &LogEntry{
		TraceID:          traceID,
		Scenario:         scenario,
		Provider:         providerName(provider),
		Model:            model,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      totalTokens,
		Cost:             cost,
		LatencyMs:        latencyMs,
		Success:          success,
		ErrorMsg:         errMsg,
		FromCache:        fromCache,
		ModelType:        modelType,
		Vendor:           vendor,
		BaseURL:          baseURL,
		IsFallback:       isFallback,
		PromptCost:       promptCost,
		CompletionCost:   completionCost,
		TokenSource:      tokenSource,
		Estimator:        estimator,
		Source:           source,
		BillingSource:    billingSource,
		ScenarioProvider: string(scenario) + "|" + providerName(provider),
	}
}

func providerName(p *ProviderConfig) string {
	if p == nil {
		return ""
	}
	return p.Name
}

func splitCost(totalCost float64, promptTokens, completionTokens, totalTokens int) (promptCost, completionCost float64) {
	if totalTokens <= 0 {
		return totalCost, 0
	}
	ratio := float64(promptTokens) / float64(totalTokens)
	promptCost = totalCost * ratio
	completionCost = totalCost - promptCost
	return
}

func computeCost(p ProviderConfig, promptTokens, completionTokens int) (total, inputCost, outputCost float64) {
	if promptTokens <= 0 && completionTokens <= 0 {
		return 0, 0, 0
	}
	inRate := p.EffectiveInputCostPer1k()
	outRate := p.EffectiveOutputCostPer1k()
	inputCost = float64(promptTokens) / 1000.0 * inRate
	outputCost = float64(completionTokens) / 1000.0 * outRate
	return inputCost + outputCost, inputCost, outputCost
}

func LogRoutingDecision(ctx context.Context, entry *LogEntry) {
	if entry == nil {
		return
	}
	d := getAuditDB()
	if d == nil {
		updateMissingCounter(entry)
		return
	}
	row := map[string]any{
		"trace_id":          entry.TraceID,
		"scenario":          string(entry.Scenario),
		"provider":          entry.Provider,
		"model":             entry.Model,
		"prompt_tokens":     entry.PromptTokens,
		"completion_tokens": entry.CompletionTokens,
		"total_tokens":      entry.TotalTokens,
		"cost":              entry.Cost,
		"latency_ms":        entry.LatencyMs,
		"success":           entry.Success,
		"error_msg":         entry.ErrorMsg,
		"error_class":       classifyErrorClass(entry.Success, entry.ErrorMsg, entry.FailureEvidence),
		"from_cache":        entry.FromCache,
		"model_type":        entry.ModelType,
		"vendor":            entry.Vendor,
		"base_url":          entry.BaseURL,
		"is_fallback":       entry.IsFallback,
		"prompt_cost":       entry.PromptCost,
		"completion_cost":   entry.CompletionCost,
		"token_source":      entry.TokenSource,
		"estimator":         entry.Estimator,
		"source":            entry.Source,
		"billing_source":    entry.BillingSource,
		"scenario_provider": entry.ScenarioProvider,
		"internal_lang":     entry.InternalLang,
		"target_lang":       entry.TargetLang,
		"cross_lingual":     entry.CrossLingual,
		"glossary_version":  entry.GlossaryVersion,
		"cache_hit":         entry.CacheHit,
		"created_at":        time.Now(),
	}
	if tenantID, ok := tenant.FromContext(ctx); ok && tenantID > 0 {
		row["tenant_id"] = tenantID
	}
	if carrier := tracing.CarrierFromContext(ctx); carrier != nil && strings.TrimSpace(carrier.GroupCode) != "" {
		row["channel"] = strings.TrimSpace(carrier.GroupCode)
	}
	if err := d.WithContext(ctx).Table("llm_routing_logs").Create(row).Error; err != nil {
		logger.Warnf("[LLM] LogRoutingDecision write failed: %v (entry=%+v)", err, entry)
	}
	updateMissingCounter(entry)
}

var errorClassRules = []struct {
	class string
	re    *regexp.Regexp
}{
	{"auth", regexp.MustCompile(`(?i)invalid_api_key|invalid authentication|unauthorized|status=401|incorrect api key`)},
	{"rate_limit", regexp.MustCompile(`(?i)status=429|rate limit|quota|insufficient_quota`)},
	{"timeout", regexp.MustCompile(`(?i)timeout|timed out|deadline exceeded`)},
	{"upstream", regexp.MustCompile(`(?i)status=5[0-9][0-9]|connection refused|no such host|bad gateway|service unavailable`)},
}

func classifyErrorClass(success bool, errMsg string, failures ...ModelFailureEvidence) string {
	if success {
		return ""
	}
	for _, failure := range failures {
		switch failure.HTTPStatus {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "auth"
		case http.StatusTooManyRequests:
			return "rate_limit"
		case http.StatusRequestTimeout, http.StatusGatewayTimeout:
			return "timeout"
		}
		if failure.HTTPStatus >= 500 && failure.HTTPStatus <= 599 {
			return "upstream"
		}
		switch failure.Category {
		case "authentication_failed":
			return "auth"
		case "rate_limit":
			return "rate_limit"
		case "timeout", "http_timeout":
			return "timeout"
		}
	}
	for _, r := range errorClassRules {
		if r.re.MatchString(errMsg) {
			return r.class
		}
	}
	return "unknown"
}

func updateMissingCounter(entry *LogEntry) {
	if entry == nil {
		return
	}
	if entry.Source == SourceCache {
		return
	}
	total := atomic.AddInt64(&totalCounter, 1)
	if entry.TokenSource == TokenSourceMissing {
		atomic.AddInt64(&missingCounter, 1)
	}
	if total%100 == 0 {
		missing := atomic.LoadInt64(&missingCounter)
		if total > 0 {
			ratio := missing * 100 / total
			if ratio >= missingThreshold {
				logger.Errorf("[LLM] token_source=missing 占比告警: %d/%d (%d%%) >= %d%%阈值，请检查 LLM API 响应完整性",
					missing, total, ratio, missingThreshold)
			}
		}
	}
}

func GetTokenSourceStats() (total, missing int64) {
	total = atomic.LoadInt64(&totalCounter)
	missing = atomic.LoadInt64(&missingCounter)
	if total > 0 {
		return total, missing
	}
	if dbTotal, dbMissing := queryTokenSourceStatsFromDB(); dbTotal > 0 {
		return dbTotal, dbMissing
	}
	return total, missing
}

func queryTokenSourceStatsFromDB() (total, missing int64) {
	d := getAuditDB()
	if d == nil {
		return 0, 0
	}
	type row struct {
		Total   int64
		Missing int64
	}
	var r row
	err := d.WithContext(context.Background()).
		Table("llm_routing_logs").
		Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN token_source = ? THEN 1 ELSE 0 END), 0) AS missing", TokenSourceMissing).
		Where("source <> ?", SourceCache).
		Scan(&r).Error
	if err != nil {
		logger.Warnf("[LLM] GetTokenSourceStats DB fallback failed: %v", err)
		return 0, 0
	}
	return r.Total, r.Missing
}

func ResetTokenSourceStats() {
	atomic.StoreInt64(&totalCounter, 0)
	atomic.StoreInt64(&missingCounter, 0)
}

type ScenarioStat struct {
	Scenario     string  `json:"scenario"`
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	CallCount    int64   `json:"call_count"`
	SuccessCount int64   `json:"success_count"`
	FailedCount  int64   `json:"failed_count"`
	TotalTokens  int64   `json:"total_tokens"`
	TotalCost    float64 `json:"total_cost"`
	AvgLatencyMs int64   `json:"avg_latency_ms"`
	WindowLabel  string  `json:"window_label"`
}

func QueryScenarioStats(ctx context.Context, window string, limit int, enabledProviders []string) ([]ScenarioStat, error) {
	d := getAuditDB()
	if d == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 200
	}
	var since time.Time
	now := time.Now()
	switch window {
	case "today":
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "week":
		since = now.AddDate(0, 0, -7)
	case "month":
		since = timeutil.TrailingMonthStart(now)
	default:
		since = time.Time{}
	}

	q := d.WithContext(ctx).Table("llm_routing_logs").
		Select(`scenario, provider, MAX(model) AS model,
				COUNT(*) AS call_count,
				SUM(CASE WHEN success THEN 1 ELSE 0 END) AS success_count,
				SUM(CASE WHEN success THEN 0 ELSE 1 END) AS failed_count,
				COALESCE(SUM(total_tokens),0) AS total_tokens,
				COALESCE(SUM(cost),0) AS total_cost,
				COALESCE(AVG(latency_ms),0)::bigint AS avg_latency_ms`).
		Group("scenario, provider").
		Order("call_count DESC").
		Limit(limit)
	if !since.IsZero() {
		q = q.Where("created_at >= ?", since)
	}
	if len(enabledProviders) > 0 {
		q = q.Where("provider IN ?", enabledProviders)
	}
	var rows []ScenarioStat
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].WindowLabel = window
	}
	return rows, nil
}

func QueryAuditHistory(ctx context.Context, scenario string, limit int) ([]map[string]any, error) {
	d := getAuditDB()
	if d == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	q := d.WithContext(ctx).Table("llm_routing_audit").
		Order("created_at DESC").
		Limit(limit)
	if scenario != "" {
		q = q.Where("scenario = ?", scenario)
	}
	var rows []map[string]any
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func DecideCanaryRoute(route *ScenarioRoute, canaryKey string) *ScenarioRoute {
	if route == nil || route.Weight <= 0 || route.CanaryRoute == nil {
		return nil
	}
	if route.Weight >= 100 {
		return route.CanaryRoute
	}
	var bucket uint64
	if canaryKey != "" {
		h := fnv.New64a()
		_, _ = h.Write([]byte(canaryKey))
		bucket = h.Sum64() % 100
	} else {
		bucket = uint64(time.Now().UnixNano() % 100)
	}
	if bucket < uint64(route.Weight) {
		return route.CanaryRoute
	}
	return nil
}

func (d *Dispatcher) StartCacheJanitor(ctx context.Context, interval time.Duration) (stop func()) {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	ticker := time.NewTicker(interval)
	stopCh := make(chan struct{})
	var once sync.Once
	utils.SafeGo(ctx, "llm.dispatcher.cache_janitor", func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case <-ticker.C:
				d.sweepExpiredCache()
			}
		}
	})
	return func() {
		once.Do(func() {
			close(stopCh)
			ticker.Stop()
		})
	}
}

func (d *Dispatcher) sweepExpiredCache() {}

func InitGlobalDispatcherWithDB(d *Dispatcher, gormDB *gorm.DB) {
	InitGlobalDispatcher(d)
	setAuditDB(gormDB)
	if getAuditDB() == nil {
		setAuditDB(db.GetDB())
	}
	if fo := GetGlobalFailover(); fo != nil {
		fo.Start(context.Background())
	}
}

type DailyUsagePoint struct {
	StatDate     string  `json:"stat_date"`
	Scenario     string  `json:"scenario"`
	Provider     string  `json:"provider"`
	CallCount    int64   `json:"call_count"`
	FailedCount  int64   `json:"failed_count"`
	TotalTokens  int64   `json:"total_tokens"`
	TotalCost    float64 `json:"total_cost"`
	AvgLatencyMs int64   `json:"avg_latency_ms"`
}

func QueryDailyUsage(ctx context.Context, window, groupBy string, limit int) ([]DailyUsagePoint, error) {
	d := getAuditDB()
	if d == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 120
	}
	var since time.Time
	now := time.Now()
	switch window {
	case "today":
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "week":
		since = now.AddDate(0, 0, -7)
	case "month":
		since = timeutil.TrailingMonthStart(now)
	}

	selectCols := "created_at::date AS stat_date, scenario, provider"
	groupCols := "created_at::date, scenario, provider"
	switch groupBy {
	case "day":
		selectCols = "created_at::date AS stat_date"
		groupCols = "created_at::date"
	case "day_provider":
		selectCols = "created_at::date AS stat_date, provider"
		groupCols = "created_at::date, provider"
	default:
	}
	q := d.WithContext(ctx).Table("llm_routing_logs").
		Select(selectCols + `, COUNT(*) AS call_count,
				SUM(CASE WHEN success THEN 0 ELSE 1 END) AS failed_count,
				COALESCE(SUM(total_tokens),0) AS total_tokens,
				COALESCE(SUM(cost),0) AS total_cost,
				COALESCE(AVG(latency_ms),0)::bigint AS avg_latency_ms`).
		Group(groupCols).
		Order("stat_date DESC").
		Limit(limit)
	if !since.IsZero() {
		q = q.Where("created_at >= ?", since)
	}
	var rows []DailyUsagePoint
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if len(rows[i].StatDate) > 10 {
			rows[i].StatDate = rows[i].StatDate[:10]
		}
	}
	return rows, nil
}

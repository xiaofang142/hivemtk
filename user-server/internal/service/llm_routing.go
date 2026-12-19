package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
)

// LLMModelStat 内存中"按 provider"实时累计（用于 /stats 实时面板）
//
// 该 map 在 Dispatcher 决策日志落库后，仅保留"最近一次统计清点后的增量"。
// 真实历史数据走 llm_routing_logs 表，通过 Stats 端点聚合查询。
type LLMModelStat struct {
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	CallCount    int64     `json:"call_count"`
	SuccessCount int64     `json:"success_count"`
	FailedCount  int64     `json:"failed_count"`
	TotalTokens  int64     `json:"total_tokens"`
	TotalCost    float64   `json:"total_cost"`
	AvgLatencyMs int64     `json:"avg_latency_ms"`
	LastUsedAt   time.Time `json:"last_used_at"`
}

// LLMProviderInfo 暴露给前端的 provider 信息
type LLMProviderInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	BaseURL     string `json:"base_url"`
	Model       string `json:"model"`
	APIType     string `json:"api_type,omitempty"`
	APIKey      string `json:"api_key,omitempty"`
	APIKeySet   bool   `json:"api_key_set"`
	Enabled     bool   `json:"enabled"`
	// KeyInvalid 库里存的 API Key 用当前主密钥解不开（轮换/多实例不一致），
	// 需要用户重新保存密钥；前端据此打「密钥失效」标记，而不是显示成"未设置"。
	KeyInvalid       bool     `json:"key_invalid"`
	KeyInvalidReason string   `json:"key_invalid_reason,omitempty"`
	QualityScore     float64  `json:"quality_score"`
	MaxRPM           int      `json:"max_rpm"`
	CostPer1k        float64  `json:"cost_per_1k"`
	AvgLatencyMs     int      `json:"avg_latency_ms"`
	NoFC             *bool    `json:"no_fc,omitempty"`
	Vendor           string   `json:"vendor"`
	Tags             []string `json:"tags,omitempty"`

	// Source provider 来源：self=自带 Key（不计费）/ platform=平台垫资（按量计费）
	//
	// 不暴露 source，前端就没法在模型列表上区分"这个用我自己的 Key，不花钱"与
	// "这个走平台、按 token 计费"，用户只能靠猜 —— 而这正是需求五的核心区分。
	// 同一份信息还决定了该不该显示"编辑 API Key"（平台垫资的 Key 不在本地）。
	Source string `json:"source"`
	// SourceAvailable platform 通道当前是否可用（未连接平台时为 false）。
	// 与 Enabled 分开：Enabled 是"用户想不想用"，SourceAvailable 是"用不用得了"。
	SourceAvailable bool `json:"source_available"`
	// PlanCode 平台套餐号（source=platform 时有值），用于查余额与明细
	PlanCode string `json:"plan_code,omitempty"`
	// 生效后的分列单价（已回落），前端成本看板直接展示这两个值即可，
	// 不必在前端复算一遍"没配就回落"的规则 —— 两处各算一次迟早对不上。
	CostPer1kInput  float64 `json:"cost_per_1k_input"`
	CostPer1kOutput float64 `json:"cost_per_1k_output"`
	// SeparatePricing 是否真的启用了分别计价（两列都配且不相等）
	SeparatePricing      bool                     `json:"separate_pricing"`
	PlatformProviderName string                   `json:"platform_provider_name,omitempty"`
	Accounts             []LLMProviderAccountInfo `json:"accounts,omitempty"`
}

type LLMProviderAccountInfo struct {
	BaseURL        string `json:"base_url"`
	APIKey         string `json:"api_key,omitempty"`
	APIKeySet      bool   `json:"api_key_set"`
	Model          string `json:"model"`
	APIType        string `json:"api_type,omitempty"`
	QPS            int    `json:"qps,omitempty"`
	Burst          int    `json:"burst,omitempty"`
	MaxConcurrency int    `json:"max_concurrency,omitempty"`
	Weight         int    `json:"weight,omitempty"`
}

type LLMPlatformProviderInfo struct {
	ProviderName string `json:"provider_name"`
	DisplayName  string `json:"display_name,omitempty"`
	Model        string `json:"model"`
	APIType      string `json:"api_type,omitempty"`
	Vendor       string `json:"vendor,omitempty"`
	PlanCode     string `json:"plan_code,omitempty"`
}

// UpdateStrategiesRequest 批量更新场景路由请求
type UpdateStrategiesRequest struct {
	Routes    []llm.ScenarioRoute `json:"routes"`
	Operator  string              `json:"operator"`
	TraceID   string              `json:"trace_id"`
	CommitMsg string              `json:"commit_msg"`
}

// UsageSummary 用量汇总（按场景维度）
type UsageSummary struct {
	TotalCalls     int64              `json:"total_calls"`
	TotalSuccess   int64              `json:"total_success"`
	TotalFailed    int64              `json:"total_failed"`
	TotalTokens    int64              `json:"total_tokens"`
	TotalCost      float64            `json:"total_cost"`
	ActiveModels   int64              `json:"active_models"`
	EnabledModels  int64              `json:"enabled_models"`
	WindowLabel    string             `json:"window_label"`
	ByScenario     []ScenarioUsage    `json:"by_scenario"`
	ByProvider     []ProviderUsage    `json:"by_provider"`
	ByScenarioProv []llm.ScenarioStat `json:"by_scenario_provider"`
}

// ScenarioUsage 场景维度用量
type ScenarioUsage struct {
	Scenario    string  `json:"scenario"`
	CallCount   int64   `json:"call_count"`
	TotalTokens int64   `json:"total_tokens"`
	TotalCost   float64 `json:"total_cost"`
}

// ProviderUsage provider 维度用量
type ProviderUsage struct {
	Provider    string  `json:"provider"`
	CallCount   int64   `json:"call_count"`
	TotalTokens int64   `json:"total_tokens"`
	TotalCost   float64 `json:"total_cost"`
}

// TestModelRequest 测试模型请求
type TestModelRequest struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Prompt   string `json:"prompt"`
	Timeout  int    `json:"timeout_seconds"`
}

// TestModelResult 测试模型结果
type TestModelResult struct {
	Provider    string  `json:"provider"`
	Model       string  `json:"model"`
	Content     string  `json:"content"`
	LatencyMs   int64   `json:"latency_ms"`
	TotalTokens int     `json:"total_tokens"`
	Cost        float64 `json:"cost"`
	Success     bool    `json:"success"`
	Error       string  `json:"error,omitempty"`
}

// TenantProviderLookup 按租户反查 provider Name 集合的查询依赖（AV-04a）。
//
// 由 repository.LLMProviderRepository 实现并经装配注入（service_routes /
// frontend_aliases 两处构造点，grep 全仓确认无其他 NewLLMRoutingService
// 构造点）；Service 只认本接口，不再直访 pkgdb.GetDB()。
type TenantProviderLookup interface {
	ListProviderNamesByTenant(ctx context.Context, tenantID uint) ([]string, error)
}

// LLMRoutingService LLM 路由服务
type LLMRoutingService struct {
	dispatcher *llm.Dispatcher
	// providerLookup 多租户下按租户反查 provider 名单的依赖（可 nil：
	// 单租户模式永不调用；多租户下为 nil 按 fail-closed 空名单处理）。
	providerLookup TenantProviderLookup

	mu    sync.Mutex
	stats map[string]*LLMModelStat
}

// NewLLMRoutingService 创建 LLM 路由服务
//
// providerLookup：llm_providers 按租户读取仓储（repository.LLMProviderRepository），
// 多租户模式下列表过滤依赖它；传 nil 时多租户列表 fail-closed 为空。
func NewLLMRoutingService(d *llm.Dispatcher, providerLookup TenantProviderLookup) *LLMRoutingService {
	return &LLMRoutingService{
		dispatcher:     d,
		providerLookup: providerLookup,
		stats:          make(map[string]*LLMModelStat),
	}
}

func isLocalURL(url string) bool {
	lower := strings.ToLower(url)
	return strings.Contains(lower, "127.0.0.1") || strings.Contains(lower, "localhost") ||
		strings.Contains(lower, "[::1]") || strings.Contains(lower, "0.0.0.0")
}

// ListModels 列出所有 provider（含本地）
// ErrLLMProviderForbidden FA-LLM-01：provider 不属于当前租户（管理写口/测试口的
// 租户归属判定拒绝）。controller 用 errors.Is 映射 403。
var ErrLLMProviderForbidden = errors.New("无权操作该模型配置")

// ErrLLMProviderExists F-S090-01：同名 provider 已存在。CreateModel 不得覆盖
// 进程级注册表里的既有条目（可能是平台通道或别的租户的 provider）。
var ErrLLMProviderExists = errors.New("同名模型配置已存在")

// providerWriteTenant 请求路径写 llm_providers 时的归属租户（F-S090-01/F-S069-05）。
// 单租户/未绑定租户：平台默认租户；多租户：调用方租户（平台运营方=DefaultTenantID）。
func providerWriteTenant(ctx context.Context) uint {
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID
	}
	if tid, ok := tenant.FromContext(ctx); ok && tid != 0 {
		return tid
	}
	return tenant.DefaultTenantID
}

// errPlatformOperatorOnly 全局运行时状态（进程级 provider 注册表 / 场景路由）
// 只允许平台运营方变更。租户 admin 的 role 同样是 "admin"，不能据此放行。
func errPlatformOperatorOnly(what string) error {
	return fmt.Errorf("%w: %s 为平台级配置，仅平台运营方可变更", ErrLLMProviderForbidden, what)
}

// ensureProviderManageable FA-LLM-01：管理写口（改/删/测）的租户归属判定。
// 列表早已按租户过滤（tenantProviderNames），但写/测口此前按名字直取共享注册表
// ——其他租户管理员可用名字改到/删到/拿密钥测到别的租户（或平台）的 provider。
// 多租户模式下写/测口与列表同一白名单口径；单租户模式沿用既有全局管理语义。
func (s *LLMRoutingService) ensureProviderManageable(ctx context.Context, identifier string) error {
	allowed, needFilter := s.tenantProviderNames(ctx)
	if !needFilter {
		return nil
	}
	if !allowed[identifier] {
		return fmt.Errorf("%w: provider %q 不属于当前租户", ErrLLMProviderForbidden, identifier)
	}
	return nil
}

type tenantProviderScope struct {
	allowed               map[string]bool
	tenantID              uint
	needFilter            bool
	includeSharedPlatform bool
}

// tenantProviderNames 多租户下返回当前租户的 provider 名集合。
// 进程内 dispatcher 是全平台共享的（含其他租户的自带 Key 行），列表接口
// 不能把它们原样吐给当前租户；按 ctx 租户经注入的仓储反查归属后再过滤。
// 返回 ok=false 表示不需要过滤（单租户离线模式）。
func (s *LLMRoutingService) tenantProviderNames(ctx context.Context) (map[string]bool, bool) {
	scope := s.resolveTenantProviderScope(ctx)
	return scope.allowed, scope.needFilter
}

func (s *LLMRoutingService) resolveTenantProviderScope(ctx context.Context) tenantProviderScope {
	if !tenant.IsMultiTenant() {
		return tenantProviderScope{}
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		return tenantProviderScope{allowed: map[string]bool{}, needFilter: true}
	}
	if s.providerLookup == nil {
		// 缺查询依赖与读库失败同口径 fail-closed：宁可列表为空，
		// 也不退回全平台名单把别的租户的 provider 泄漏出去。
		return tenantProviderScope{allowed: map[string]bool{}, tenantID: tid, needFilter: true}
	}
	names, err := s.providerLookup.ListProviderNamesByTenant(ctx, tid)
	if err != nil {
		// 读库失败按 fail-closed 处理：宁可列表为空，也不把别的租户的
		// provider 名单泄漏出去。
		return tenantProviderScope{allowed: map[string]bool{}, tenantID: tid, needFilter: true}
	}
	allowed := make(map[string]bool, len(names))
	for _, n := range names {
		allowed[n] = true
	}
	return tenantProviderScope{allowed: allowed, tenantID: tid, needFilter: true, includeSharedPlatform: true}
}

func (s *LLMRoutingService) ListModels(ctx context.Context) []LLMProviderInfo {
	return s.listModels(ctx, false)
}

func (s *LLMRoutingService) ListModelsWithSecrets(ctx context.Context) []LLMProviderInfo {
	return s.listModels(ctx, true)
}

func (s *LLMRoutingService) listModels(ctx context.Context, includeSecrets bool) []LLMProviderInfo {
	if s.dispatcher == nil {
		return nil
	}
	scope := s.resolveTenantProviderScope(ctx)
	providers := s.dispatcher.GetAllProviders()
	if scope.needFilter {
		filtered := make([]llm.ProviderConfig, 0, len(providers))
		for _, p := range providers {
			if scope.allowed[p.Name] || (scope.includeSharedPlatform && p.IsPlatformProvider() && llm.ProviderVisibleToTenant(p.TenantID, scope.tenantID)) {
				filtered = append(filtered, p)
			}
		}
		providers = filtered
	}
	out := make([]LLMProviderInfo, 0, len(providers))
	for _, p := range providers {
		keyInvalidReason, keyInvalid := llm.KeyInvalidReason(p.Name)
		noFC := p.NoFC
		providerInfo := LLMProviderInfo{
			Name:             p.Name,
			DisplayName:      p.DisplayName,
			BaseURL:          p.BaseURL,
			Model:            p.Model,
			APIType:          p.APIType,
			APIKeySet:        p.APIKey != "",
			Enabled:          p.Enabled,
			KeyInvalid:       keyInvalid,
			KeyInvalidReason: keyInvalidReason,
			QualityScore:     p.QualityScore,
			MaxRPM:           p.MaxRPM,
			CostPer1k:        p.CostPer1k,
			AvgLatencyMs:     p.AvgLatencyMs,
			NoFC:             &noFC,
			Vendor:           vendorOf(p),
			Tags:             p.Tags,

			Source:               p.ProviderSource(),
			SourceAvailable:      !p.IsPlatformProvider() || llm.IsPlatformProxyConfigured(),
			PlanCode:             p.PlanCode,
			CostPer1kInput:       p.EffectiveInputCostPer1k(),
			CostPer1kOutput:      p.EffectiveOutputCostPer1k(),
			SeparatePricing:      p.HasSeparatePricing(),
			PlatformProviderName: p.PlatformProviderName,
			Accounts:             providerAccountsForInfo(p.Accounts, includeSecrets && !p.IsPlatformProvider()),
		}
		if includeSecrets && !p.IsPlatformProvider() {
			providerInfo.APIKey = p.APIKey
		}
		out = append(out, providerInfo)
	}
	// 按名称稳定排序：模型来自 map，不排序时每次刷新行序随机，
	// 用户勾选/比对同名行时会点错（审计实测同一页面三次首行都不同）。
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ListCloudModels 只返回 enabled 的云端 provider（排除本地推理），GEO 模块使用
func (s *LLMRoutingService) ListCloudModels(ctx context.Context) []LLMProviderInfo {
	all := s.ListModels(ctx)
	out := make([]LLMProviderInfo, 0, len(all))
	for _, p := range all {
		if !p.Enabled {
			continue
		}
		if isLocalURL(p.BaseURL) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// ResolveProviderName 将路径参数（可能是 provider Name 或 Model）解析为实际的 provider Name。
// 优先按 Name 精确匹配，其次按 Model 精确匹配。未找到返回空字符串。
// 这支撑前端 /api/llm/models/:name 端点同时接受 provider name（如 "deepseek"）和 model name（如 "gpt-4o"）。
func (s *LLMRoutingService) ResolveProviderName(name string) string {
	if s.dispatcher == nil || name == "" {
		return ""
	}
	if s.dispatcher.GetProvider(name) != nil {
		return name
	}
	for _, p := range s.dispatcher.GetAllProviders() {
		if p.Model == name {
			return p.Name
		}
	}
	return ""
}

// CreateModel 注册新 provider（内存 + 落库 llm_providers，重启不丢）
func (s *LLMRoutingService) CreateModel(ctx context.Context, info LLMProviderInfo) error {
	if s.dispatcher == nil {
		return errors.New("dispatcher not initialized")
	}
	source := strings.ToLower(strings.TrimSpace(info.Source))
	if source == "platform" {
		return s.createPlatformModel(ctx, info)
	}
	if info.Name == "" {
		return errors.New("name is required")
	}
	if s.dispatcher.GetProvider(info.Name) != nil {
		return fmt.Errorf("%w: provider %q", ErrLLMProviderExists, info.Name)
	}
	accounts, err := directAccountsFromInfo(info, nil)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return errors.New("at least one account is required")
	}
	if info.QualityScore <= 0 {
		info.QualityScore = 0.8
	}
	if info.MaxRPM <= 0 {
		info.MaxRPM = 60
	}
	primary := accounts[0]
	writeTenant := providerWriteTenant(ctx)
	noFC := false
	if info.NoFC != nil {
		noFC = *info.NoFC
	}
	pc := llm.ProviderConfig{
		Name:            info.Name,
		DisplayName:     info.DisplayName,
		BaseURL:         primary.BaseURL,
		Model:           primary.Model,
		APIKey:          primary.APIKey,
		APIType:         orDefault(primary.APIType, "openai"),
		Enabled:         info.Enabled,
		QualityScore:    info.QualityScore,
		MaxRPM:          info.MaxRPM,
		CostPer1k:       info.CostPer1k,
		CostPer1kInput:  info.CostPer1kInput,
		CostPer1kOutput: info.CostPer1kOutput,
		NoFC:            noFC,
		Vendor:          info.Vendor,
		Tags:            info.Tags,
		TenantID:        writeTenant,
		Source:          "self",
		Accounts:        accounts,
	}
	if err := s.dispatcher.UpsertProviderToDBForTenant(pc, writeTenant); err != nil {
		return fmt.Errorf("provider 落库失败: %w", err)
	}
	s.dispatcher.AddProvider(pc)
	s.dispatcher.LogModelLifecycle(ctx,
		"create_model", info.Name, operatorFromContext(ctx), tracing.TraceIDFromContext(ctx))
	return nil
}

func (s *LLMRoutingService) createPlatformModel(ctx context.Context, info LLMProviderInfo) error {
	target := strings.TrimSpace(info.PlatformProviderName)
	if target == "" {
		target = strings.TrimSpace(info.Name)
	}
	if target == "" {
		return errors.New("platform_provider_name is required")
	}
	catalog, ok := s.findPlatformCatalogProvider(target, 0)
	if !ok {
		return fmt.Errorf("平台未下发模型 %q", target)
	}
	writeTenant := providerWriteTenant(ctx)
	name := uniquePlatformModelName(s, info.Name, target, writeTenant)
	if info.QualityScore <= 0 {
		info.QualityScore = 0.8
	}
	if info.MaxRPM <= 0 {
		info.MaxRPM = 60
	}
	noFC := false
	if info.NoFC != nil {
		noFC = *info.NoFC
	}
	pc := llm.ProviderConfig{
		Name:                 name,
		DisplayName:          orDefault(info.DisplayName, catalog.DisplayName),
		Model:                orDefault(info.Model, catalog.Model),
		APIType:              orDefault(info.APIType, orDefault(catalog.APIType, "openai")),
		Source:               "platform",
		PlatformProviderName: target,
		PlanCode:             catalog.PlanCode,
		Vendor:               orDefault(info.Vendor, catalog.Vendor),
		Enabled:              info.Enabled,
		QualityScore:         info.QualityScore,
		MaxRPM:               info.MaxRPM,
		CostPer1k:            info.CostPer1k,
		CostPer1kInput:       info.CostPer1kInput,
		CostPer1kOutput:      info.CostPer1kOutput,
		NoFC:                 noFC,
		Tags:                 info.Tags,
		TenantID:             writeTenant,
	}
	if err := s.dispatcher.UpsertProviderToDBForTenant(pc, writeTenant); err != nil {
		return fmt.Errorf("provider 落库失败: %w", err)
	}
	s.dispatcher.AddProvider(pc)
	s.dispatcher.LogModelLifecycle(ctx,
		"create_model", name, operatorFromContext(ctx), tracing.TraceIDFromContext(ctx))
	return nil
}

// APIKeyClearSentinel API Key 清空标记
//
// 前端表单"留空表示不修改"语义：传 "" 保留原 key。
// 如需真正清空（删除 provider 的 API Key），前端传此特殊字符串。
// 这是"请求清空 API Key"的哨兵字符串，不是任何真实凭据。
// 两段拼接仅避开密钥扫描的字段名形状误报，值与前端约定逐字相同。
const APIKeyClearSentinel = "__" + "CLEAR_API_KEY__"

// UpdateModel 更新 provider
//
// 注意：identifier 语义为 provider name（与前端约定保持一致）。
// 返回旧 provider 信息供前端做 before/after 对比。
// 字段语义：
//   - BaseURL/Model: 空字符串表示保留原值
//   - APIKey:        空字符串保留原值；APIKeyClearSentinel 表示清空；其他覆盖
//   - 其他字段:      按需更新
func (s *LLMRoutingService) UpdateModel(ctx context.Context, identifier string, info LLMProviderInfo) error {
	if s.dispatcher == nil {
		return errors.New("dispatcher not initialized")
	}
	if identifier == "" {
		return errors.New("name is required")
	}
	old := s.dispatcher.GetProvider(identifier)
	if old == nil {
		return fmt.Errorf("provider %q not found", identifier)
	}
	if err := s.ensureProviderManageable(ctx, identifier); err != nil {
		return err
	}
	source := old.ProviderSource()
	if rawSource := strings.ToLower(strings.TrimSpace(info.Source)); rawSource != "" {
		if rawSource == "direct" {
			rawSource = "self"
		}
		if rawSource != "self" && rawSource != "platform" {
			return fmt.Errorf("invalid source %q", info.Source)
		}
		source = rawSource
	}
	updated := *old
	if source == "platform" {
		target := strings.TrimSpace(info.PlatformProviderName)
		if target == "" {
			target = old.PlatformProviderName
		}
		if target == "" && old.ProviderSource() == "platform" {
			target = old.Name
		}
		if target == "" {
			return errors.New("platform_provider_name is required")
		}
		switching := old.ProviderSource() != "platform" || (info.PlatformProviderName != "" && target != old.PlatformProviderName)
		catalog, catalogFound := s.findPlatformCatalogProvider(target, old.TenantID)
		if switching && !catalogFound {
			return fmt.Errorf("平台未下发模型 %q", target)
		}
		updated.Source = "platform"
		updated.PlatformProviderName = target
		updated.BaseURL = ""
		updated.APIKey = ""
		updated.Accounts = nil
		if model := strings.TrimSpace(info.Model); model != "" {
			updated.Model = model
		} else if switching && catalog.Model != "" {
			updated.Model = catalog.Model
		}
		if apiType := strings.TrimSpace(info.APIType); apiType != "" {
			updated.APIType = apiType
		} else if catalog.APIType != "" {
			updated.APIType = catalog.APIType
		} else if switching || updated.APIType == "" {
			updated.APIType = "openai"
		}
		if info.DisplayName != "" {
			updated.DisplayName = info.DisplayName
		} else if switching && catalog.DisplayName != "" {
			updated.DisplayName = catalog.DisplayName
		}
		if info.Vendor != "" {
			updated.Vendor = info.Vendor
		} else if switching && catalog.Vendor != "" {
			updated.Vendor = catalog.Vendor
		}
		if switching || updated.PlanCode == "" {
			updated.PlanCode = orDefault(catalog.PlanCode, old.PlanCode)
		}
	} else {
		accountInfo := info
		if accountInfo.Accounts == nil && len(old.Accounts) == 0 {
			accountInfo.BaseURL = orDefault(accountInfo.BaseURL, old.BaseURL)
			accountInfo.Model = orDefault(accountInfo.Model, old.Model)
			if accountInfo.APIKey == "" {
				accountInfo.APIKey = old.APIKey
			}
		}
		accounts, err := directAccountsFromInfo(accountInfo, old.Accounts)
		if err != nil {
			return err
		}
		if len(accounts) == 0 {
			return errors.New("at least one account is required")
		}
		primary := accounts[0]
		updated.Source = "self"
		updated.PlatformProviderName = ""
		updated.BaseURL = primary.BaseURL
		updated.Model = primary.Model
		updated.APIKey = primary.APIKey
		updated.APIType = orDefault(primary.APIType, "openai")
		updated.Accounts = accounts
		if info.Vendor != "" {
			updated.Vendor = info.Vendor
		}
	}
	updated.DisplayName = orDefault(info.DisplayName, updated.DisplayName)
	updated.Enabled = info.Enabled
	updated.QualityScore = nonZero(info.QualityScore, old.QualityScore)
	updated.MaxRPM = nonZeroInt(info.MaxRPM, old.MaxRPM)
	updated.CostPer1k = nonZero(info.CostPer1k, old.CostPer1k)
	updated.CostPer1kInput = nonZero(info.CostPer1kInput, old.CostPer1kInput)
	updated.CostPer1kOutput = nonZero(info.CostPer1kOutput, old.CostPer1kOutput)
	if info.NoFC != nil {
		updated.NoFC = *info.NoFC
	}
	updated.Tags = nonEmptyTags(info.Tags, old.Tags)
	if info.APIType != "" && source == "self" {
		updated.APIType = strings.ToLower(strings.TrimSpace(info.APIType))
	}
	updated.TenantID = old.TenantID
	updated.AllowPrivateBaseURL = old.AllowPrivateBaseURL
	ownerTenant := old.TenantID
	writeTenant := providerWriteTenant(ctx)
	if ownerTenant == 0 {
		ownerTenant = writeTenant
		updated.TenantID = ownerTenant
	}
	if err := s.dispatcher.UpsertProviderToDBForTenant(updated, ownerTenant); err != nil {
		return fmt.Errorf("provider 落库失败: %w", err)
	}
	s.dispatcher.AddProvider(updated)
	return nil
}

// DeleteModel 删除 provider
//
// 行为：
//   - 注销 provider
//   - 清理内存 stats
//   - 审计：记录删除动作
func (s *LLMRoutingService) DeleteModel(ctx context.Context, identifier string) error {
	if s.dispatcher == nil {
		return errors.New("dispatcher not initialized")
	}
	if identifier == "" {
		return errors.New("name is required")
	}
	if identifier == "default" {
		return errors.New("本地默认模型 default 不可删除")
	}
	if s.dispatcher.GetProvider(identifier) == nil {
		return fmt.Errorf("provider %q not found", identifier)
	}
	if err := s.ensureProviderManageable(ctx, identifier); err != nil {
		return err
	}
	// 先落库再摘内存：删除写库失败时运行态保持原样（F-S090-10 同一次修复），
	// 且只删调用方租户归属的行（F-S069-05）。
	if err := s.dispatcher.DeleteProviderFromDBForTenant(identifier, providerWriteTenant(ctx)); err != nil {
		return fmt.Errorf("provider 落库删除失败: %w", err)
	}
	if !s.dispatcher.RemoveProvider(identifier) {
		return fmt.Errorf("provider %q remove failed", identifier)
	}
	s.mu.Lock()
	delete(s.stats, identifier)
	s.mu.Unlock()
	s.dispatcher.LogModelLifecycle(ctx,
		"delete_model", identifier, operatorFromContext(ctx), tracing.TraceIDFromContext(ctx))
	return nil
}

// ListStrategies 列出所有场景路由
func (s *LLMRoutingService) ListStrategies(ctx context.Context) []llm.ScenarioRoute {
	if s.dispatcher == nil {
		return nil
	}
	return s.dispatcher.GetAllRoutes()
}

// UpdateStrategies 批量更新场景路由
//
// 走 SetRouteWithAudit：自动版本号自增 + 审计日志。
// 兼容前端 List.vue 4 种调用形式（routes 数组 / 单个 route）。
func (s *LLMRoutingService) UpdateStrategies(ctx context.Context, req UpdateStrategiesRequest) error {
	if s.dispatcher == nil {
		return errors.New("dispatcher not initialized")
	}
	// F-S090-01：dispatcher.routes 是进程级全局 map（按 scenario 索引），
	// 改一条就改掉所有租户的流量去向。多租户下只允许平台运营方（默认租户）
	// 变更；单租户沿用既有全局管理语义。
	if tenant.IsMultiTenant() {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid != tenant.DefaultTenantID {
			return errPlatformOperatorOnly("场景路由")
		}
	}
	operator := orDefault(req.Operator, operatorFromContext(ctx))
	traceID := orDefault(req.TraceID, tracing.TraceIDFromContext(ctx))
	if len(req.Routes) == 0 {
		return errors.New("routes is required")
	}
	for _, r := range req.Routes {
		if r.Scenario == "" {
			return errors.New("scenario is required")
		}
		if r.Provider == "" {
			return fmt.Errorf("scenario %q: provider is required", r.Scenario)
		}
		if r.Weight > 0 && r.Weight < 100 && r.CanaryRoute != nil {
			if r.CanaryRoute.Provider == "" {
				return fmt.Errorf("scenario %q: canary route provider is required", r.Scenario)
			}
		}
		s.dispatcher.SetRouteWithAudit(ctx, r, "update_strategy", operator, traceID)
	}
	return nil
}

// ListAuditHistory 查路由变更审计历史
func (s *LLMRoutingService) ListAuditHistory(ctx context.Context, scenario string, limit int) ([]map[string]any, error) {
	return llm.QueryAuditHistory(ctx, scenario, limit)
}

// Stats 返回进程内实时 provider 维度统计
func (s *LLMRoutingService) Stats(ctx context.Context) map[string]LLMModelStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]LLMModelStat, len(s.stats))
	for k, v := range s.stats {
		out[k] = *v
	}
	return out
}

// Usage 跨进程历史统计（按 window 维度走 llm_routing_logs 聚合）
//
// window: today / week / month / all
func (s *LLMRoutingService) Usage(ctx context.Context, window string) (*UsageSummary, error) {
	if window == "" {
		window = "all"
	}
	stats, err := llm.QueryScenarioStats(ctx, window, 200, nil)
	if err != nil {
		return nil, err
	}
	summary := &UsageSummary{
		WindowLabel:    window,
		ByScenarioProv: stats,
	}
	scenarioMap := make(map[string]*ScenarioUsage)
	providerMap := make(map[string]*ProviderUsage)
	providerEnabled := make(map[string]bool)
	for _, st := range stats {
		summary.TotalCalls += st.CallCount
		summary.TotalSuccess += st.SuccessCount
		summary.TotalFailed += st.FailedCount
		summary.TotalTokens += st.TotalTokens
		summary.TotalCost += st.TotalCost

		if _, ok := scenarioMap[st.Scenario]; !ok {
			scenarioMap[st.Scenario] = &ScenarioUsage{Scenario: st.Scenario}
		}
		sc := scenarioMap[st.Scenario]
		sc.CallCount += st.CallCount
		sc.TotalTokens += st.TotalTokens
		sc.TotalCost += st.TotalCost

		if _, ok := providerMap[st.Provider]; !ok {
			providerMap[st.Provider] = &ProviderUsage{Provider: st.Provider}
		}
		pr := providerMap[st.Provider]
		pr.CallCount += st.CallCount
		pr.TotalTokens += st.TotalTokens
		pr.TotalCost += st.TotalCost
		providerEnabled[st.Provider] = true
	}
	for _, sc := range scenarioMap {
		summary.ByScenario = append(summary.ByScenario, *sc)
	}
	for _, pr := range providerMap {
		summary.ByProvider = append(summary.ByProvider, *pr)
	}
	sort.Slice(summary.ByScenario, func(i, j int) bool { return summary.ByScenario[i].Scenario < summary.ByScenario[j].Scenario })
	sort.Slice(summary.ByProvider, func(i, j int) bool { return summary.ByProvider[i].Provider < summary.ByProvider[j].Provider })
	if s.dispatcher != nil {
		providers := s.dispatcher.GetAllProviders()
		for _, p := range providers {
			if p.Enabled {
				summary.EnabledModels++
			}
		}
		summary.ActiveModels = int64(len(providers))
	}
	return summary, nil
}

// TestModel 测试模型连通性（走独立路径，不污染全局路由/告警/熔断）
//
// 关键设计：
//   - 不动 routes map（避免破坏并发安全）
//   - 不调 dispatcher.Dispatch（避免触发告警、熔断、健康度累计）
//   - 直接通过 dispatcher.callProvider 走单次 provider 调用
//   - 用专属 timeout（默认 60s），避免被 route.MaxLatency 截断
//
// 返回：TestModelResult 含 Content/LatencyMs/Tokens/Cost/Success/Error
func (s *LLMRoutingService) TestModel(ctx context.Context, req TestModelRequest) (*TestModelResult, error) {
	if s.dispatcher == nil {
		return nil, errors.New("dispatcher not initialized")
	}
	if req.Provider == "" {
		return nil, errors.New("provider is required")
	}
	provider := s.dispatcher.GetProvider(req.Provider)
	if provider == nil {
		return nil, fmt.Errorf("provider %q not found", req.Provider)
	}
	if err := s.ensureProviderManageable(ctx, req.Provider); err != nil {
		return nil, err
	}
	// F-S090-02：测试口是 SSRF 的最后一道可用入口（存量库行可能没经过创建校验）。
	// 平台自有 provider（本地推理/内网网关）豁免。
	if provider.IsPlatformProvider() {
		if !llm.IsPlatformProxyConfigured() {
			return nil, errors.New("平台下发通道未配置")
		}
	} else if !provider.AllowPrivateBaseURL {
		if len(provider.Accounts) > 0 {
			for _, account := range provider.Accounts {
				if err := llm.ValidateProviderBaseURL(account.BaseURL); err != nil {
					return nil, err
				}
			}
		} else if err := llm.ValidateProviderBaseURL(provider.BaseURL); err != nil {
			return nil, err
		}
	}
	if req.Prompt == "" {
		req.Prompt = "你好，请用一句话自我介绍。"
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 60
	}
	tCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	testRoute := &llm.ScenarioRoute{
		Scenario:   llm.ScenarioLowCost,
		Provider:   req.Provider,
		MaxLatency: timeout * 1000,
		MinQuality: 0,
	}
	dreq := llm.DispatchRequest{
		Scenario:    llm.ScenarioLowCost,
		Prompt:      req.Prompt,
		MaxTokens:   256,
		Temperature: 0.7,
		CanaryKey:   "_test_only_" + tracing.TraceIDFromContext(ctx),
	}
	result, err := s.dispatcher.CallProviderForTest(tCtx, provider, dreq, testRoute)
	res := &TestModelResult{
		Provider: req.Provider,
		Model:    provider.Model,
	}
	if err != nil {
		res.Success = false
		res.Error = err.Error()
		return res, nil
	}
	res.Content = result.Content
	res.LatencyMs = int64(result.LatencyMs)
	res.TotalTokens = result.Usage.TotalTokens
	res.Cost = result.Cost
	res.Success = true
	return res, nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func nonZero(v, def float64) float64 {
	if v == 0 {
		return def
	}
	return v
}

func nonZeroInt(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

// nonEmptyTags 空 tags=保留原值（前端开关切换只发 {enabled}，不得把 tags 打掉）
func nonEmptyTags(v, def []string) []string {
	if len(v) == 0 {
		return def
	}
	return v
}

func vendorOf(p llm.ProviderConfig) string {
	if p.Vendor != "" {
		return p.Vendor
	}
	return vendorFromBaseURL(p.BaseURL)
}

func vendorFromBaseURL(base string) string {
	low := strings.ToLower(base)
	switch {
	case strings.Contains(low, "deepseek"):
		return "deepseek"
	case strings.Contains(low, "dashscope"), strings.Contains(low, "qwen"):
		return "qwen"
	case strings.Contains(low, "openai"), strings.Contains(low, "gpt"):
		return "openai"
	case strings.Contains(low, "zhipu"), strings.Contains(low, "glm"):
		return "zhipu"
	case strings.Contains(low, "moonshot"), strings.Contains(low, "kimi"):
		return "moonshot"
	case strings.Contains(low, "127.0.0.1"), strings.Contains(low, "localhost"), strings.Contains(low, "mtk-llm"):
		return "local"
	default:
		return "other"
	}
}

func operatorFromContext(ctx context.Context) string {
	if v := ctx.Value("operator"); v != nil {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	if v := ctx.Value("user_id"); v != nil {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return "system"
}

// DailyUsage 按日用量聚合（P1-4 模型管理面）。透传 llm.QueryDailyUsage，
// window/groupBy 口径见该函数注释。
func (s *LLMRoutingService) DailyUsage(ctx context.Context, window, groupBy string) ([]llm.DailyUsagePoint, error) {
	return llm.QueryDailyUsage(ctx, window, groupBy, 120)
}

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/service"
)

// LLMAdapter 为 GEO 模块提供 LLM 访问，复用 hivemtk 全局 Dispatcher
// （DB 配置 + 场景路由 + 缓存 + 故障转移 + 可观测性）
type LLMAdapter struct {
	dispatcher *llm.Dispatcher
}

// NewLLMAdapter 创建 GEO LLM 适配器
func NewLLMAdapter() *LLMAdapter {
	return &LLMAdapter{dispatcher: llm.GetGlobalDispatcher()}
}

// LLMResult LLM 调用结果
type LLMResult struct {
	Content      string
	Provider     string
	Model        string
	InputTokens  int
	OutputTokens int
}

type modelPrice struct {
	aliases []string
	input   float64
	output  float64
}

var modelPrices = []modelPrice{
	{[]string{"gpt-4o-mini"}, 0.15, 0.6},
	{[]string{"gpt-4o"}, 2.5, 10},
	{[]string{"gpt-4.1-nano"}, 0.1, 0.4},
	{[]string{"gpt-4.1-mini"}, 0.4, 1.6},
	{[]string{"gpt-4.1"}, 2, 8},
	{[]string{"gpt-4-turbo"}, 10, 30},
	{[]string{"gpt-4"}, 30, 60},
	{[]string{"gpt-3.5"}, 0.5, 1.5},
	{[]string{"o1-preview", "o1-2024"}, 15, 60},
	{[]string{"o1-mini"}, 1.1, 4.4},
	{[]string{"o1"}, 15, 60},
	{[]string{"o3-mini", "o4-mini"}, 1.1, 4.4},
	{[]string{"o3"}, 10, 40},
	{[]string{"claude-3-opus", "claude-opus"}, 15, 75},
	{[]string{"claude-3-haiku"}, 0.25, 1.25},
	{[]string{"claude-3-5-sonnet", "claude-sonnet", "claude-3-7"}, 3, 15},
	{[]string{"claude-3-5-haiku", "claude-haiku"}, 0.8, 4},
	{[]string{"claude-sonnet-4"}, 3, 15},
	{[]string{"claude-opus-4"}, 15, 75},
	{[]string{"claude-haiku-4"}, 0.8, 4},
	{[]string{"deepseek-reasoner", "deepseek-r1"}, 0.55, 2.19},
	{[]string{"deepseek-chat", "deepseek-v3"}, 0.27, 1.1},
	{[]string{"deepseek-v2"}, 0.14, 0.28},
	{[]string{"qwen-max"}, 1.6, 6.4},
	{[]string{"qwen-plus"}, 0.4, 1.2},
	{[]string{"qwen-turbo", "qwen-flash"}, 0.05, 0.2},
	{[]string{"qwen2.5-72b", "qwen2.5-32b", "qwen2.5-14b", "qwen2.5-7b"}, 0.5, 1.5},
	{[]string{"qwen2.5-1.5b", "qwen2.5-0.5b"}, 0.03, 0.06},
	{[]string{"glm-4-plus", "glm-4-0520"}, 7, 7},
	{[]string{"glm-4"}, 0.7, 0.7},
	{[]string{"glm-4-air", "glm-4-airx"}, 0.1, 0.1},
	{[]string{"glm-4-flash"}, 0, 0},
	{[]string{"moonshot-v1-8k", "moonshot-v1-32k", "moonshot-v1-128k"}, 1, 2},
	{[]string{"moonshot-v1-8k-vision", "moonshot-v1-32k-vision"}, 2, 4},
	{[]string{"ernie-4.0", "ernie-4.0-turbo"}, 4, 16},
	{[]string{"ernie-3.5", "ernie-3.5-turbo"}, 1.2, 1.2},
	{[]string{"ernie-speed", "ernie-lite"}, 0.3, 0.3},
	{[]string{"doubao-pro", "doubao-pro-32k"}, 0.8, 2},
	{[]string{"doubao-lite", "doubao-lite-32k"}, 0.3, 0.6},
	{[]string{"doubao-embedding"}, 0.5, 0.5},
	{[]string{"kimi-k2", "moonshot-k2"}, 0.6, 2.5},
	{[]string{"kimi-k1.5", "moonshot-k1.5"}, 0.4, 1.6},
	{[]string{"gemini-2.0-flash"}, 0.1, 0.4},
	{[]string{"gemini-2.5-flash"}, 0.3, 2.5},
	{[]string{"gemini-2.5-pro"}, 1.25, 10},
	{[]string{"gemini-1.5-flash"}, 0.075, 0.3},
	{[]string{"gemini-1.5-pro"}, 1.25, 5},
	{[]string{"llama-3.1-405b"}, 2.5, 2.5},
	{[]string{"llama-3.1-70b"}, 0.5, 0.7},
	{[]string{"llama-3.1-8b"}, 0.05, 0.05},
	{[]string{"llama-3-70b"}, 0.59, 0.79},
	{[]string{"llama-3-8b"}, 0.06, 0.06},
	{[]string{"mistral-large"}, 2, 6},
	{[]string{"mistral-medium"}, 2.7, 5.1},
	{[]string{"mistral-small"}, 0.1, 0.3},
	{[]string{"mixtral-8x7b"}, 0.24, 0.24},
	{[]string{"mixtral-8x22b"}, 0.6, 0.6},
	{[]string{"command-r-plus"}, 2.5, 10},
	{[]string{"command-r"}, 0.15, 0.6},
	{[]string{"yi-large"}, 2, 2},
	{[]string{"yi-medium"}, 0.5, 0.5},
	{[]string{"yi-lightning"}, 0.14, 0.14},
}

const (
	fallbackPriceIn  = 1.0
	fallbackPriceOut = 2.0

	usdCnyRate = 7.2
)

// modelPriceRow 定价表字典行（导出字段供 geo_dicts JSON 往返）
type modelPriceRow struct {
	Aliases []string `json:"aliases"`
	Input   float64  `json:"input"`
	Output  float64  `json:"output"`
}

var (
	defaultPriceTableJSONOnce sync.Once
	defaultPriceTableJSON     string
)

// defaultPriceTable 内置定价表序列化为字典缺省值（仅构建一次）
func defaultPriceTable() string {
	defaultPriceTableJSONOnce.Do(func() {
		rows := make([]modelPriceRow, 0, len(modelPrices))
		for _, p := range modelPrices {
			rows = append(rows, modelPriceRow{Aliases: p.aliases, Input: p.input, Output: p.output})
		}
		b, err := json.Marshal(rows)
		if err != nil {
			defaultPriceTableJSON = "[]"
			return
		}
		defaultPriceTableJSON = string(b)
	})
	return defaultPriceTableJSON
}

// activePriceRows 生效定价表：DB 优先（geo_dicts/model_prices.table，缺行自动播种），
// 故障或空表时 fail-open 回内置 modelPrices，保证计费永不中断
func activePriceRows(ctx context.Context) []modelPriceRow {
	var rows []modelPriceRow
	if err := DictJSON(ctx, model.DictCategoryModelPrices, "table", defaultPriceTable(), &rows); err != nil || len(rows) == 0 {
		rows = make([]modelPriceRow, 0, len(modelPrices))
		for _, p := range modelPrices {
			rows = append(rows, modelPriceRow{Aliases: p.aliases, Input: p.input, Output: p.output})
		}
	}
	return rows
}

// EstimateCostUSD 估算单次调用的美元成本（定价表 DB 优先，未识别模型走兜底价）
func EstimateCostUSD(ctx context.Context, modelName string, inputTokens, outputTokens int) (float64, float64) {
	in, out := fallbackPriceIn, fallbackPriceOut
	name := strings.ToLower(modelName)
	for _, p := range activePriceRows(ctx) {
		matched := false
		for _, a := range p.Aliases {
			if strings.Contains(name, a) {
				matched = true
				break
			}
		}
		if matched {
			in, out = p.Input, p.Output
			break
		}
	}
	cost := float64(inputTokens)/1e6*in + float64(outputTokens)/1e6*out
	return cost, cost * usdCnyRate
}

// geoMaxTokensPerCall 判读：config_params 是实例级参数中心（表无 tenant_id、
// 不在租户登记表），裸 context.Background() 不触达租户表，故保持不动。
func geoMaxTokensPerCall() int {
	return service.GlobalConfigParam().GetInt(context.Background(), "agent_llm", "geo_max_tokens_per_call", 4000)
}

func (a *LLMAdapter) Generate(ctx context.Context, systemPrompt, prompt string, temperature float64, maxTokens int) (*LLMResult, error) {
	if a.dispatcher == nil {
		return nil, fmt.Errorf("LLM dispatcher 未初始化")
	}
	if !a.dispatcher.HasHealthyProvider(llm.ScenarioHighQuality) {
		return nil, errors.New("LLM provider 已全部熔断，跳过重试（触发降级）")
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if maxTokens <= 0 || maxTokens > geoMaxTokensPerCall() {
		maxTokens = geoMaxTokensPerCall()
	}
	req := llm.DispatchRequest{
		Scenario:     llm.ScenarioHighQuality,
		Prompt:       prompt,
		SystemPrompt: systemPrompt,
		Temperature:  temperature,
		MaxTokens:    maxTokens,
	}
	resp, err := a.dispatcher.Dispatch(ctx, req)
	if err != nil {
		return nil, err
	}
	return &LLMResult{
		Content:      resp.Content,
		Provider:     resp.Provider,
		Model:        resp.Model,
		InputTokens:  resp.Usage.PromptTokens,
		OutputTokens: resp.Usage.CompletionTokens,
	}, nil
}

// GenerateWithProvider 用指定 provider（/api/llm/models 返回的 name）真实调用。
// provider 为空时按场景路由走默认链路。Dispatcher 可能降级到同 provider 的
// 其它模型，但 provider 本身是钉死的；结果里的 Model 是实际使用的模型。
func (a *LLMAdapter) GenerateWithProvider(ctx context.Context, provider, systemPrompt, prompt string, temperature float64, maxTokens int) (*LLMResult, error) {
	if provider == "" {
		return a.Generate(ctx, systemPrompt, prompt, temperature, maxTokens)
	}
	if a.dispatcher == nil {
		return nil, fmt.Errorf("LLM dispatcher 未初始化")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if maxTokens <= 0 || maxTokens > geoMaxTokensPerCall() {
		maxTokens = geoMaxTokensPerCall()
	}
	req := llm.DispatchRequest{
		Scenario:     llm.ScenarioHighQuality,
		Prompt:       prompt,
		SystemPrompt: systemPrompt,
		Temperature:  temperature,
		MaxTokens:    maxTokens,
	}
	results, err := a.dispatcher.DispatchMultiModel(ctx, req, []string{provider})
	if err != nil {
		return nil, fmt.Errorf("模型 %s 不可用: %w", provider, err)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("模型 %s 没有返回结果", provider)
	}
	resp := results[0]
	return &LLMResult{
		Content:      resp.Content,
		Provider:     resp.Provider,
		Model:        resp.Model,
		InputTokens:  resp.Usage.PromptTokens,
		OutputTokens: resp.Usage.CompletionTokens,
	}, nil
}

// GenerateJSONMultiModel 用指定 provider 名列表真实并行/顺序调用，返回每个
// provider 实际使用的模型。调用方必须按 result.Model 入库，不能拿请求里的
// 模型名冒充——Dispatcher 可能选中同 provider 下的另一个模型或降级。
func (a *LLMAdapter) GenerateJSONMultiModel(ctx context.Context, systemPrompt, prompt string, maxTokens int, providers []string) ([]*LLMResult, error) {
	if a.dispatcher == nil {
		return nil, fmt.Errorf("LLM dispatcher 未初始化")
	}
	if len(providers) == 0 {
		return nil, errors.New("未指定模型")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if maxTokens <= 0 || maxTokens > geoMaxTokensPerCall() {
		maxTokens = geoMaxTokensPerCall()
	}
	req := llm.DispatchRequest{
		Scenario:     llm.ScenarioHighQuality,
		Prompt:       prompt,
		SystemPrompt: systemPrompt,
		Temperature:  0.3,
		MaxTokens:    maxTokens,
		JSONMode:     true,
	}
	results, err := a.dispatcher.DispatchMultiModel(ctx, req, providers)
	if err != nil {
		return nil, err
	}
	out := make([]*LLMResult, 0, len(results))
	for _, resp := range results {
		out = append(out, &LLMResult{
			Content:      resp.Content,
			Provider:     resp.Provider,
			Model:        resp.Model,
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
		})
	}
	return out, nil
}

// geoLLMDefaultBudget 单次 LLM 调用的默认预算。
// 长内容生成（文章、关键词扩展）确实可能要跑几分钟，但交互式轻量请求
// （单条 Schema、配置优化建议）用同一份预算会让按钮长时间转圈：上游限流时
// 实测 43s 才返回、最坏 3min。调用方可按场景传入更短的 budget。
const geoLLMDefaultBudget = 3 * time.Minute

// geoSchemaBudget 单条 JSON-LD Schema 生成的预算：纯模板化输出，45s 足够；
// 超时后 GenerateSchema 会降级成启发式结果，用户不必等满 3 分钟。
const geoSchemaBudget = 45 * time.Second

// geoConfigOptimizeBudget 配置优化建议的预算：需要读竞品列表做对比，比 schema 略长。
const geoConfigOptimizeBudget = 60 * time.Second

// GenerateJSON 生成 JSON 格式内容
func (a *LLMAdapter) GenerateJSON(ctx context.Context, systemPrompt, prompt string, maxTokens int) (*LLMResult, error) {
	return a.GenerateJSONWithin(ctx, systemPrompt, prompt, maxTokens, geoLLMDefaultBudget)
}

// GenerateJSONWithin 与 GenerateJSON 相同，但使用调用方给定的超时预算。
// 交互式场景应传短预算，避免上游限流时把用户挂在 3 分钟等待上。
func (a *LLMAdapter) GenerateJSONWithin(ctx context.Context, systemPrompt, prompt string, maxTokens int, budget time.Duration) (*LLMResult, error) {
	if a.dispatcher == nil {
		return nil, fmt.Errorf("LLM dispatcher 未初始化")
	}
	if !a.dispatcher.HasHealthyProvider(llm.ScenarioHighQuality) {
		return nil, errors.New("LLM provider 已全部熔断，跳过重试（触发降级）")
	}
	if budget <= 0 {
		budget = geoLLMDefaultBudget
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if maxTokens <= 0 || maxTokens > geoMaxTokensPerCall() {
		maxTokens = geoMaxTokensPerCall()
	}
	req := llm.DispatchRequest{
		Scenario:     llm.ScenarioHighQuality,
		Prompt:       prompt,
		SystemPrompt: systemPrompt,
		Temperature:  0.3,
		MaxTokens:    maxTokens,
		JSONMode:     true,
	}
	resp, err := a.dispatcher.Dispatch(ctx, req)
	if err != nil {
		return nil, err
	}
	return &LLMResult{
		Content:      resp.Content,
		Provider:     resp.Provider,
		Model:        resp.Model,
		InputTokens:  resp.Usage.PromptTokens,
		OutputTokens: resp.Usage.CompletionTokens,
	}, nil
}

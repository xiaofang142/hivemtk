package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	ragretrieval "hivemtk-user/internal/aiagent/rag/retrieval"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// rerank_config.go 全局 Rerank 提供商手动配置（管理端）
//
// 与 embedding_config.go 同构：SaaS 兼容要求 rerank API 连接信息禁止走环境变量
// （多租户各自配置、平台端在线改）。全局默认指向存参数中心 rerank.global_override，
// 整份 JSON，api_key 加密落库。

// GetRerankConfig GET /api/llm/rerank-config（api_key 脱敏返回）
func GetRerankConfig(ctx *gin.Context) {
	respondRerankConfig(ctx, llm.GetGlobalRerankOverride())
}

func GetTenantRerankConfig(ctx *gin.Context) {
	if _, ok := tenantInferenceOverrideTenantID(ctx); !ok {
		return
	}
	current, version, ok := tenantInferenceSnapshot(ctx, "rerank", llm.ParseTenantRerankOverride)
	if !ok {
		return
	}
	respondRerankConfigWithVersion(ctx, current, &version)
}

func respondRerankConfig(ctx *gin.Context, o *llm.GlobalRerankOverride) {
	respondRerankConfigWithVersion(ctx, o, nil)
}

func respondRerankConfigWithVersion(ctx *gin.Context, o *llm.GlobalRerankOverride, version *string) {
	includeKey := version == nil && ctx.Query("include_api_key") == "1"
	if o == nil {
		body := gin.H{"enabled": false, "base_url": "", "api_key_set": false, "model": "", "protocol": "", "source": "", "provider_name": "", "accounts": []interface{}{}}
		if version != nil {
			body["version"] = *version
		}
		response.Success(ctx, body, "ok")
		return
	}
	accounts := make([]gin.H, 0, len(o.Accounts))
	for _, a := range o.Accounts {
		account := gin.H{
			"base_url":        a.BaseURL,
			"model":           a.Model,
			"protocol":        a.Protocol,
			"qps":             a.QPS,
			"burst":           a.Burst,
			"max_concurrency": a.MaxConcurrency,
			"weight":          a.Weight,
			"api_key_set":     a.APIKey != "",
		}
		if includeKey {
			account["api_key"] = a.APIKey
		}
		accounts = append(accounts, account)
	}
	body := gin.H{
		"enabled":       o.Enabled,
		"base_url":      o.BaseURL,
		"model":         o.Model,
		"protocol":      o.Protocol,
		"source":        o.Source,
		"provider_name": o.ProviderName,
		"api_key_set":   o.APIKey != "",
		"accounts":      accounts,
	}
	if version != nil {
		body["version"] = *version
	}
	if includeKey {
		body["api_key"] = o.APIKey
	}
	response.Success(ctx, body, "ok")
}

// UpdateRerankConfig PUT /api/llm/rerank-config
//
// @Summary      保存全局 Rerank 提供商手动配置
// @Description  整份 JSON 落参数中心 rerank.global_override，api_key 加密后入库；保存即让本进程的读取缓存失效
// @Tags         LLM
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body   body    object  true  "enabled/base_url/api_key/model/protocol（启用时 base_url 与 model 必填；protocol 空/openai/tei/dashscope）"
// @Success      200    {object}  response.Response
// @Failure      400    {object}  response.Response  "body 形状不对，或启用时缺 base_url/model"
// @Failure      500    {object}  response.Response  "保存失败（含参数中心写口未注入）"
// @Router       /api/llm/rerank-config [put]
func UpdateRerankConfig(ctx *gin.Context) {
	updateRerankConfigWith(ctx, llm.GetGlobalRerankOverride(), nil, func(o *llm.GlobalRerankOverride, actorID uint) error {
		return llm.SetGlobalRerankOverride(o, actorID)
	}, nil)
}

func UpdateTenantRerankConfig(ctx *gin.Context) {
	tenantID, ok := tenantInferenceOverrideTenantID(ctx)
	if !ok {
		return
	}
	var validateBaseURL func(string) error
	if tenantID != tenant.DefaultTenantID {
		validateBaseURL = ragretrieval.ValidateRerankBaseURL
	}
	current, version, ok := tenantInferenceSnapshot(ctx, "rerank", llm.ParseTenantRerankOverride)
	if !ok {
		return
	}
	updateRerankConfigWith(ctx, current, &version, func(o *llm.GlobalRerankOverride, actorID uint) error {
		return llm.SetTenantRerankOverrideIfVersion(ctx.Request.Context(), o, tenantID, actorID, version)
	}, validateBaseURL)
}

func updateRerankConfigWith(ctx *gin.Context, cur *llm.GlobalRerankOverride, currentVersion *string, save func(o *llm.GlobalRerankOverride, actorID uint) error, validateBaseURL func(string) error) {
	var req struct {
		Enabled         bool                        `json:"enabled"`
		BaseURL         string                      `json:"base_url"`
		APIKey          string                      `json:"api_key"`
		Model           string                      `json:"model"`
		Protocol        string                      `json:"protocol"`
		Source          string                      `json:"source"`
		ProviderName    string                      `json:"provider_name"`
		Accounts        []llm.RerankProviderAccount `json:"accounts"`
		ExpectedVersion *string                     `json:"expected_version"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if currentVersion != nil && (req.ExpectedVersion == nil || *req.ExpectedVersion != *currentVersion) {
		inferenceWriteError(ctx, service.ErrTenantConfigParamVersionConflict)
		return
	}
	req.Protocol = strings.ToLower(strings.TrimSpace(req.Protocol))
	switch req.Protocol {
	case "", "openai", "tei", "dashscope":
	default:
		response.Error(ctx, http.StatusBadRequest, "protocol 仅支持 openai / tei / dashscope")
		return
	}
	req.Source = strings.ToLower(strings.TrimSpace(req.Source))
	switch req.Source {
	case "", "platform":
	default:
		response.Error(ctx, http.StatusBadRequest, "source 仅支持 platform（空=直连）")
		return
	}
	req.ProviderName = strings.TrimSpace(req.ProviderName)
	platformSource := req.Source == "platform"
	if platformSource && (req.ProviderName == "" || strings.TrimSpace(req.Model) == "") {
		response.Error(ctx, http.StatusBadRequest, "平台代理模式 provider_name 与 model 必填")
		return
	}
	if platformSource {
		if _, ok := llm.MatchPlatformInferenceProvider(llm.PlatformCatalogCapabilityRerank, req.ProviderName, req.Model); !ok {
			response.Error(ctx, http.StatusBadRequest, "所选平台 rerank 模型不在平台下发目录中")
			return
		}
	}
	if !platformSource {
		if req.Enabled && (strings.TrimSpace(req.BaseURL) == "" || strings.TrimSpace(req.Model) == "") {
			response.Error(ctx, http.StatusBadRequest, "启用时 base_url 与 model 必填")
			return
		}
		for i := range req.Accounts {
			account := &req.Accounts[i]
			account.BaseURL = strings.TrimSpace(account.BaseURL)
			account.Model = strings.TrimSpace(account.Model)
			account.Protocol = strings.ToLower(strings.TrimSpace(account.Protocol))
			if account.BaseURL == "" || account.Model == "" {
				response.Error(ctx, http.StatusBadRequest, "accounts["+strconv.Itoa(i)+"] 缺少 base_url 或 model")
				return
			}
			switch account.Protocol {
			case "", "openai", "tei", "dashscope":
			default:
				response.Error(ctx, http.StatusBadRequest, "accounts["+strconv.Itoa(i)+"] protocol 仅支持 openai / tei / dashscope")
				return
			}
			if validateBaseURL != nil {
				if err := validateBaseURL(account.BaseURL); err != nil {
					response.Error(ctx, http.StatusBadRequest, "accounts["+strconv.Itoa(i)+"] base_url 不合规")
					return
				}
			}
		}
		if validateBaseURL != nil && strings.TrimSpace(req.BaseURL) != "" {
			if err := validateBaseURL(req.BaseURL); err != nil {
				response.Error(ctx, http.StatusBadRequest, "base_url 不合规")
				return
			}
		}
	}
	if platformSource {
		req.APIKey = ""
		req.Accounts = nil
		req.BaseURL = ""
	} else if cur != nil {
		if req.Accounts == nil {
			req.Accounts = append([]llm.RerankProviderAccount(nil), cur.Accounts...)
		}
		req.APIKey = inheritTopLevelInferenceKey(req.APIKey, req.BaseURL, req.Model, cur.BaseURL, cur.Model, cur.APIKey)
		oldAccounts := make([]inferenceEndpointAccount, 0, len(cur.Accounts))
		for _, account := range cur.Accounts {
			oldAccounts = append(oldAccounts, inferenceEndpointAccount{baseURL: account.BaseURL, model: account.Model, apiKey: account.APIKey})
		}
		baseURLs := make([]string, len(req.Accounts))
		models := make([]string, len(req.Accounts))
		requestedKeys := make([]string, len(req.Accounts))
		for i, account := range req.Accounts {
			baseURLs[i] = account.BaseURL
			models[i] = account.Model
			requestedKeys[i] = account.APIKey
		}
		keys := preserveInferenceAccountKeys(baseURLs, models, requestedKeys, oldAccounts)
		for i := range req.Accounts {
			req.Accounts[i].APIKey = keys[i]
		}
	}
	// 操作者来自会话：参数中心的变更审计按 user_id 记，谁把重排服务指到外部端点要查得到。
	// 取不到会话不拦这次写入（装配期自检也要能写），但那条审计会记成系统来路。
	var actorID uint
	if s, ok := contextOperatorID(ctx); ok {
		if n, err := strconv.Atoi(s); err == nil {
			actorID = uint(n)
		}
	}
	if err := save(&llm.GlobalRerankOverride{
		Enabled:      req.Enabled,
		BaseURL:      req.BaseURL,
		APIKey:       req.APIKey,
		Model:        req.Model,
		Protocol:     req.Protocol,
		Source:       req.Source,
		ProviderName: req.ProviderName,
		Accounts:     req.Accounts,
	}, actorID); err != nil {
		inferenceWriteError(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"ok": true}, "已保存（本进程立即生效，其余实例最多等一个缓存周期）")
}

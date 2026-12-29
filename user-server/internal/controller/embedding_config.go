package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// embedding_config.go 全局 Embedding 提供商手动配置（管理端）
//
// 小内存服务器跑不动本地 bge-m3：把全局 embedding 指向云端 OpenAI 兼容端点
// （硅基流动 bge-m3 / 阿里 DashScope text-embedding-v3 等，均原生 1024 维），
// 在线改、免重启、免登服务器。维度硬约束 1024（pgvector 兼容），配置时选
// 非 1024 维模型会在调用侧被强制回落并告警。

// GetEmbeddingConfig GET /api/llm/embedding-config（api_key 脱敏返回）
func GetEmbeddingConfig(ctx *gin.Context) {
	respondEmbeddingConfig(ctx, llm.GetGlobalEmbeddingOverride())
}

func GetTenantEmbeddingConfig(ctx *gin.Context) {
	if _, ok := tenantInferenceOverrideTenantID(ctx); !ok {
		return
	}
	current, version, ok := tenantInferenceSnapshot(ctx, "embedding", llm.ParseTenantEmbeddingOverride)
	if !ok {
		return
	}
	respondEmbeddingConfigWithVersion(ctx, current, &version)
}

func respondEmbeddingConfig(ctx *gin.Context, o *llm.GlobalEmbeddingOverride) {
	respondEmbeddingConfigWithVersion(ctx, o, nil)
}

func respondEmbeddingConfigWithVersion(ctx *gin.Context, o *llm.GlobalEmbeddingOverride, version *string) {
	includeKey := version == nil && ctx.Query("include_api_key") == "1"
	if o == nil {
		body := gin.H{"enabled": false, "base_url": "", "api_key_set": false, "model": "", "protocol": "", "dimensions": 0, "source": "", "provider_name": "", "accounts": []interface{}{}}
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
			"dimensions":      a.Dimensions,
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
		"dimensions":    o.Dimensions,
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

func tenantInferenceOverrideTenantID(ctx *gin.Context) (uint, bool) {
	tenantID, ok := tenant.FromContext(ctx.Request.Context())
	if !ok || tenantID == 0 || !tenant.IsMultiTenant() {
		response.Error(ctx, http.StatusForbidden, "商户自配推理配置仅在 SaaS 多租户模式下可用")
		return 0, false
	}
	return tenantID, true
}

// UpdateEmbeddingConfig PUT /api/llm/embedding-config
//
// @Summary      保存全局 Embedding 提供商手动配置
// @Description  整份 JSON 落参数中心 embedding.global_override，api_key 加密后入库；保存即让本进程的读取缓存失效
// @Tags         LLM
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body   body    object  true  "enabled/base_url/api_key/model/protocol（启用时 base_url 与 model 必填；protocol 空或 openai=OpenAI 兼容，tei=TEI 原生）"
// @Success      200    {object}  response.Response
// @Failure      400    {object}  response.Response  "body 形状不对，或启用时缺 base_url/model"
// @Failure      500    {object}  response.Response  "保存失败（含参数中心写口未注入）"
// @Router       /api/llm/embedding-config [put]
func UpdateEmbeddingConfig(ctx *gin.Context) {
	updateEmbeddingConfigWith(ctx, llm.GetGlobalEmbeddingOverride(), nil, func(o *llm.GlobalEmbeddingOverride, actorID uint) error {
		return llm.SetGlobalEmbeddingOverride(o, actorID)
	}, nil)
}

func UpdateTenantEmbeddingConfig(ctx *gin.Context) {
	tenantID, ok := tenantInferenceOverrideTenantID(ctx)
	if !ok {
		return
	}
	var validateBaseURL func(string) error
	if tenantID != tenant.DefaultTenantID {
		validateBaseURL = llm.ValidateEmbeddingBaseURL
	}
	current, version, ok := tenantInferenceSnapshot(ctx, "embedding", llm.ParseTenantEmbeddingOverride)
	if !ok {
		return
	}
	updateEmbeddingConfigWith(ctx, current, &version, func(o *llm.GlobalEmbeddingOverride, actorID uint) error {
		return llm.SetTenantEmbeddingOverrideIfVersion(ctx.Request.Context(), o, tenantID, actorID, version)
	}, validateBaseURL)
}

func updateEmbeddingConfigWith(ctx *gin.Context, cur *llm.GlobalEmbeddingOverride, currentVersion *string, save func(o *llm.GlobalEmbeddingOverride, actorID uint) error, validateBaseURL func(string) error) {
	var req struct {
		Enabled         bool                           `json:"enabled"`
		BaseURL         string                         `json:"base_url"`
		APIKey          string                         `json:"api_key"`
		Model           string                         `json:"model"`
		Protocol        string                         `json:"protocol"`
		Dimensions      int                            `json:"dimensions"`
		Source          string                         `json:"source"`
		ProviderName    string                         `json:"provider_name"`
		Accounts        []llm.EmbeddingProviderAccount `json:"accounts"`
		ExpectedVersion *string                        `json:"expected_version"`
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
	case "", "openai", "tei":
	default:
		response.Error(ctx, http.StatusBadRequest, "protocol 仅支持 openai 或 tei")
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
	if req.Dimensions != 0 && req.Dimensions != 1024 {
		response.Error(ctx, http.StatusBadRequest, "dimensions 仅支持 0（不发送）或 1024（pgvector 兼容）")
		return
	}
	if platformSource && (req.ProviderName == "" || strings.TrimSpace(req.Model) == "") {
		response.Error(ctx, http.StatusBadRequest, "平台代理模式 provider_name 与 model 必填")
		return
	}
	if platformSource {
		if _, ok := llm.MatchPlatformInferenceProvider(llm.PlatformCatalogCapabilityEmbedding, req.ProviderName, req.Model); !ok {
			response.Error(ctx, http.StatusBadRequest, "所选平台 embedding 模型不在平台下发目录中")
			return
		}
	}
	if !platformSource {
		if req.Enabled && (strings.TrimSpace(req.BaseURL) == "" || strings.TrimSpace(req.Model) == "") {
			response.Error(ctx, http.StatusBadRequest, "启用时 base_url 与 model 必填（模型需输出 1024 维向量）")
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
			case "", "openai", "tei":
			default:
				response.Error(ctx, http.StatusBadRequest, "accounts["+strconv.Itoa(i)+"] protocol 仅支持 openai 或 tei")
				return
			}
			if account.Dimensions != 0 && account.Dimensions != 1024 {
				response.Error(ctx, http.StatusBadRequest, "accounts["+strconv.Itoa(i)+"] dimensions 仅支持 0 或 1024")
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
			req.Accounts = append([]llm.EmbeddingProviderAccount(nil), cur.Accounts...)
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
	// 操作者来自会话：参数中心的变更审计按 user_id 记，谁把向量服务指到外部端点要查得到。
	// 取不到会话不拦这次写入（装配期自检也要能写），但那条审计会记成系统来路。
	var actorID uint
	if s, ok := contextOperatorID(ctx); ok {
		if n, err := strconv.Atoi(s); err == nil {
			actorID = uint(n)
		}
	}
	if err := save(&llm.GlobalEmbeddingOverride{
		Enabled:      req.Enabled,
		BaseURL:      req.BaseURL,
		APIKey:       req.APIKey,
		Model:        req.Model,
		Protocol:     req.Protocol,
		Dimensions:   req.Dimensions,
		Source:       req.Source,
		ProviderName: req.ProviderName,
		Accounts:     req.Accounts,
	}, actorID); err != nil {
		inferenceWriteError(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"ok": true}, "已保存（本进程立即生效，其余实例最多等一个缓存周期）")
}

package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	ragretrieval "hivemtk-user/internal/aiagent/rag/retrieval"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"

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
	tenantID, ok := tenantInferenceOverrideTenantID(ctx)
	if !ok {
		return
	}
	respondRerankConfig(ctx, llm.GetTenantRerankOverride(ctx.Request.Context(), tenantID))
}

func respondRerankConfig(ctx *gin.Context, o *llm.GlobalRerankOverride) {
	includeKey := ctx.Query("include_api_key") == "1"
	if o == nil {
		response.Success(ctx, gin.H{"enabled": false, "base_url": "", "api_key_set": false, "model": "", "protocol": "", "source": "", "provider_name": "", "accounts": []interface{}{}}, "ok")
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
	updateRerankConfigWith(ctx, llm.GetGlobalRerankOverride(), func(o *llm.GlobalRerankOverride, actorID uint) error {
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
	updateRerankConfigWith(ctx, llm.GetTenantRerankOverride(ctx.Request.Context(), tenantID), func(o *llm.GlobalRerankOverride, actorID uint) error {
		return llm.SetTenantRerankOverride(ctx.Request.Context(), o, tenantID, actorID)
	}, validateBaseURL)
}

func updateRerankConfigWith(ctx *gin.Context, cur *llm.GlobalRerankOverride, save func(o *llm.GlobalRerankOverride, actorID uint) error, validateBaseURL func(string) error) {
	var req struct {
		Enabled      bool                        `json:"enabled"`
		BaseURL      string                      `json:"base_url"`
		APIKey       string                      `json:"api_key"`
		Model        string                      `json:"model"`
		Protocol     string                      `json:"protocol"`
		Source       string                      `json:"source"`
		ProviderName string                      `json:"provider_name"`
		Accounts     []llm.RerankProviderAccount `json:"accounts"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid body: "+err.Error())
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
	if req.Enabled && platformSource && (req.ProviderName == "" || req.Model == "") {
		response.Error(ctx, http.StatusBadRequest, "平台代理模式启用时 provider_name 与 model 必填")
		return
	}
	if req.Enabled && platformSource {
		if _, ok := llm.MatchPlatformInferenceProvider(llm.PlatformCatalogCapabilityRerank, req.ProviderName, req.Model); !ok {
			response.Error(ctx, http.StatusBadRequest, "所选平台 rerank 模型不在平台下发目录中")
			return
		}
	}
	if req.Enabled && !platformSource && (req.BaseURL == "" || req.Model == "") {
		response.Error(ctx, http.StatusBadRequest, "启用时 base_url 与 model 必填")
		return
	}
	if validateBaseURL != nil && req.Enabled && !platformSource {
		if err := validateBaseURL(req.BaseURL); err != nil {
			response.Error(ctx, http.StatusBadRequest, "base_url 不合规")
			return
		}
		for _, account := range req.Accounts {
			if account.BaseURL == "" {
				continue
			}
			if err := validateBaseURL(account.BaseURL); err != nil {
				response.Error(ctx, http.StatusBadRequest, "base_url 不合规")
				return
			}
		}
	}
	if req.APIKey == "" && cur != nil {
		req.APIKey = cur.APIKey // 未传 key 视为沿用已存 key
	}
	if req.Accounts == nil && cur != nil {
		req.Accounts = cur.Accounts
	}
	if cur != nil {
		for i := range req.Accounts {
			if req.Accounts[i].APIKey == "" {
				if i < len(cur.Accounts) && cur.Accounts[i].BaseURL == req.Accounts[i].BaseURL && cur.Accounts[i].Model == req.Accounts[i].Model {
					req.Accounts[i].APIKey = cur.Accounts[i].APIKey
				} else {
					for _, c := range cur.Accounts {
						if c.BaseURL == req.Accounts[i].BaseURL && c.Model == req.Accounts[i].Model {
							req.Accounts[i].APIKey = c.APIKey
							break
						}
					}
				}
				if req.Accounts[i].APIKey == "" {
					req.Accounts[i].APIKey = req.APIKey
				}
			}
		}
	}
	if platformSource {
		req.APIKey = ""
		req.Accounts = nil
		req.BaseURL = ""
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
		response.ErrorFromDB(ctx, err, "保存失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"ok": true}, "已保存（本进程立即生效，其余实例最多等一个缓存周期）")
}

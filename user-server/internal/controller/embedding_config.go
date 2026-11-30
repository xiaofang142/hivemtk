package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/utils/response"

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
	o := llm.GetGlobalEmbeddingOverride()
	if o == nil {
		response.Success(ctx, gin.H{"enabled": false, "base_url": "", "api_key_set": false, "model": "", "protocol": "", "dimensions": 0}, "ok")
		return
	}
	response.Success(ctx, gin.H{
		"enabled":     o.Enabled,
		"base_url":    o.BaseURL,
		"model":       o.Model,
		"protocol":    o.Protocol,
		"dimensions":  o.Dimensions,
		"api_key_set": o.APIKey != "",
	}, "ok")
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
	var req struct {
		Enabled    bool                          `json:"enabled"`
		BaseURL    string                        `json:"base_url"`
		APIKey     string                        `json:"api_key"`
		Model      string                        `json:"model"`
		Protocol   string                        `json:"protocol"`
		Dimensions int                           `json:"dimensions"`
		Accounts   []llm.EmbeddingProviderAccount `json:"accounts"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	req.Protocol = strings.ToLower(strings.TrimSpace(req.Protocol))
	switch req.Protocol {
	case "", "openai", "tei":
	default:
		response.Error(ctx, http.StatusBadRequest, "protocol 仅支持 openai 或 tei")
		return
	}
	if req.Dimensions != 0 && req.Dimensions != 1024 {
		response.Error(ctx, http.StatusBadRequest, "dimensions 仅支持 0（不发送）或 1024（pgvector 兼容）")
		return
	}
	if req.Enabled && (req.BaseURL == "" || req.Model == "") {
		response.Error(ctx, http.StatusBadRequest, "启用时 base_url 与 model 必填（模型需输出 1024 维向量）")
		return
	}
	cur := llm.GetGlobalEmbeddingOverride()
	if req.APIKey == "" && cur != nil {
		req.APIKey = cur.APIKey // 未传 key 视为沿用已存 key
	}
	// 操作者来自会话：参数中心的变更审计按 user_id 记，谁把向量服务指到外部端点要查得到。
	// 取不到会话不拦这次写入（装配期自检也要能写），但那条审计会记成系统来路。
	var actorID uint
	if s, ok := contextOperatorID(ctx); ok {
		if n, err := strconv.Atoi(s); err == nil {
			actorID = uint(n)
		}
	}
	if err := llm.SetGlobalEmbeddingOverride(&llm.GlobalEmbeddingOverride{
		Enabled:    req.Enabled,
		BaseURL:    req.BaseURL,
		APIKey:     req.APIKey,
		Model:      req.Model,
		Protocol:   req.Protocol,
		Dimensions: req.Dimensions,
		Accounts:   req.Accounts,
	}, actorID); err != nil {
		response.ErrorFromDB(ctx, err, "保存失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"ok": true}, "已保存（本进程立即生效，其余实例最多等一个缓存周期）")
}

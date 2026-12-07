package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

// LeadMiningAgentController 「线索发现智能体」独立注册管理入口（FR-026，T047）。
// 仅解析入参、调 Service、组响应；不碰 DB、不 import repository/gorm。
type LeadMiningAgentController struct {
	svc *service.LeadMiningAgentService
}

func NewLeadMiningAgentController(svc *service.LeadMiningAgentService) *LeadMiningAgentController {
	return &LeadMiningAgentController{svc: svc}
}

// leadMiningAgentRequest 线索发现智能体入参（写在 controller 内，避免冗余 _dto.go 文件）。
//
// 关键词 / 语义关键词 / 规则描述落 lead_mining_rules 的 agent 粒度行，不落 ai_agents：
// 它们是「这个智能体怎么判线索」的规则，检测链路按 scope 直接查，与人格字段结构不同。
type leadMiningAgentRequest struct {
	ID                uint     `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Avatar            string   `json:"avatar"`
	AgentMode         string   `json:"agent_mode"`
	Persona           string   `json:"persona"`
	SystemPrompt      string   `json:"system_prompt"`
	Greeting          string   `json:"greeting"`
	LLMModel          string   `json:"llm_model"`
	Status            int      `json:"status"`
	Keywords          []string `json:"keywords"`
	SemanticKeywords  []string `json:"semantic_keywords"`
	SystemDescription string   `json:"system_description"`
	RuleEnabled       *bool    `json:"rule_enabled"`
}

// toServiceInput 把入参折成 service 的输入结构；controller 只做字段搬运。
func (r *leadMiningAgentRequest) toServiceInput() *service.LeadMiningAgentInput {
	ruleEnabled := true
	if r.RuleEnabled != nil {
		ruleEnabled = *r.RuleEnabled
	}
	return &service.LeadMiningAgentInput{
		Agent: &model.AIAgent{
			ID: r.ID, Name: r.Name, Description: r.Description, Avatar: r.Avatar,
			AgentMode: r.AgentMode, Persona: r.Persona, SystemPrompt: r.SystemPrompt,
			Greeting: r.Greeting, LLMModel: r.LLMModel, Status: r.Status,
		},
		Keywords:          r.Keywords,
		SemanticKeywords:  r.SemanticKeywords,
		SystemDescription: r.SystemDescription,
		RuleEnabled:       ruleEnabled,
	}
}

func (c *LeadMiningAgentController) List(ctx *gin.Context) {
	items, err := c.svc.List(ctx.Request.Context(), ctx.Query("keyword"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取线索发现智能体列表失败")
		return
	}
	response.Success(ctx, items, "ok")
}

func (c *LeadMiningAgentController) Get(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "智能体ID非法")
		return
	}
	a, err := c.svc.GetDetail(ctx.Request.Context(), uint(id))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取线索发现智能体失败")
		return
	}
	if a == nil {
		response.Error(ctx, http.StatusNotFound, "线索发现智能体不存在")
		return
	}
	response.Success(ctx, a, "ok")
}

func (c *LeadMiningAgentController) Create(ctx *gin.Context) {
	var req leadMiningAgentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		response.Error(ctx, http.StatusBadRequest, "名称不能为空")
		return
	}
	view, err := c.svc.Create(ctx.Request.Context(), req.toServiceInput())
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "新增线索发现智能体失败："+err.Error())
		return
	}
	response.Success(ctx, view, "ok")
}

func (c *LeadMiningAgentController) Update(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "智能体ID非法")
		return
	}
	var req leadMiningAgentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		response.Error(ctx, http.StatusBadRequest, "名称不能为空")
		return
	}
	req.ID = uint(id)
	view, err := c.svc.Update(ctx.Request.Context(), req.toServiceInput())
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "修改线索发现智能体失败："+err.Error())
		return
	}
	response.Success(ctx, view, "ok")
}

func (c *LeadMiningAgentController) Delete(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "智能体ID非法")
		return
	}
	if err := c.svc.Delete(ctx.Request.Context(), uint(id)); err != nil {
		response.ErrorFromDB(ctx, err, "删除线索发现智能体失败")
		return
	}
	response.Success(ctx, gin.H{"id": id}, "ok")
}

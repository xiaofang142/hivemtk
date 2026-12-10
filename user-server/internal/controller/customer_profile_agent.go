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

type CustomerProfileAgentController struct {
	svc *service.CustomerProfileAgentService
}

func NewCustomerProfileAgentController(svc *service.CustomerProfileAgentService) *CustomerProfileAgentController {
	return &CustomerProfileAgentController{svc: svc}
}

type customerProfileAgentRequest struct {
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
	TagPool           []string `json:"tag_pool"`
	Keywords          []string `json:"keywords"`
	SemanticKeywords  []string `json:"semantic_keywords"`
	SystemDescription string   `json:"system_description"`
	RuleEnabled       *bool    `json:"rule_enabled"`
}

func (r *customerProfileAgentRequest) toServiceInput() *service.CustomerProfileAgentInput {
	ruleEnabled := true
	if r.RuleEnabled != nil {
		ruleEnabled = *r.RuleEnabled
	}
	return &service.CustomerProfileAgentInput{
		Agent: &model.AIAgent{
			ID: r.ID, Name: r.Name, Description: r.Description, Avatar: r.Avatar,
			AgentMode: r.AgentMode, Persona: r.Persona, SystemPrompt: r.SystemPrompt,
			Greeting: r.Greeting, LLMModel: r.LLMModel, Status: r.Status,
		},
		TagPool:           r.TagPool,
		Keywords:          r.Keywords,
		SemanticKeywords:  r.SemanticKeywords,
		SystemDescription: r.SystemDescription,
		RuleEnabled:       ruleEnabled,
	}
}

func (c *CustomerProfileAgentController) List(ctx *gin.Context) {
	items, err := c.svc.List(ctx.Request.Context(), ctx.Query("keyword"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取客户画像智能体列表失败")
		return
	}
	response.Success(ctx, items, "ok")
}

func (c *CustomerProfileAgentController) Get(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "智能体ID非法")
		return
	}
	a, err := c.svc.GetDetail(ctx.Request.Context(), uint(id))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取客户画像智能体失败")
		return
	}
	if a == nil {
		response.Error(ctx, http.StatusNotFound, "客户画像智能体不存在")
		return
	}
	response.Success(ctx, a, "ok")
}

func (c *CustomerProfileAgentController) Create(ctx *gin.Context) {
	var req customerProfileAgentRequest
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
		response.Error(ctx, http.StatusBadRequest, "新增客户画像智能体失败")
		return
	}
	response.Success(ctx, view, "ok")
}

func (c *CustomerProfileAgentController) Update(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "智能体ID非法")
		return
	}
	var req customerProfileAgentRequest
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
		response.Error(ctx, http.StatusBadRequest, "修改客户画像智能体失败")
		return
	}
	response.Success(ctx, view, "ok")
}

func (c *CustomerProfileAgentController) Delete(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "智能体ID非法")
		return
	}
	if err := c.svc.Delete(ctx.Request.Context(), uint(id)); err != nil {
		response.ErrorFromDB(ctx, err, "删除客户画像智能体失败")
		return
	}
	response.Success(ctx, gin.H{"id": id}, "ok")
}

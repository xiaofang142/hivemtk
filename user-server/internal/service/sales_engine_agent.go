package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

func (e *SalesEngine) HandleWithAgent(ctx context.Context, req *SalesRequest, agentCtx *AgentContext) (*SalesResponse, error) {
	if agentCtx == nil {
		return e.Handle(ctx, req)
	}
	if req == nil {
		return nil, fmt.Errorf("request is nil")
	}
	if req.UserMessage == "" {
		return nil, fmt.Errorf("user_message is empty")
	}

	executionAgent := *agentCtx
	effectivePrompt := strings.TrimSpace(resolveAssetBundlePersona(ctx, &executionAgent, GetAssetBundleResolver()))
	if effectivePrompt == "" {
		effectivePrompt = strings.TrimSpace(executionAgent.SystemPrompt)
	}
	if effectivePrompt == "" {
		effectivePrompt = executionAgent.Persona
	}
	executionAgent.Persona = effectivePrompt
	executionAgent.SystemPrompt = effectivePrompt

	executionRequest := *req
	executionRequest.Config = dto.AgentContextToSalesEngineConfig(&executionAgent)
	executionRequest.AgentContext = &executionAgent

	return e.Handle(ctx, &executionRequest)
}

func CustomerFromAgent(c *model.Customer, agentCtx *AgentContext) string {
	if c == nil {
		return ""
	}
	name := c.UnifiedID
	if name == "" {
		name = c.Phone
	}
	if name == "" {
		name = c.Email
	}
	return name
}

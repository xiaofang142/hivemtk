package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

type PlaybookRecommenderInterface interface {
	RecommendForResponse(ctx context.Context, industry Industry, productID string, stage JourneyStage, intent string) []*PlaybookEntry
}

func renderSalesScriptSteps(scripts []map[string]interface{}) string {
	if len(scripts) == 0 {
		return ""
	}
	var b strings.Builder
	for i, st := range scripts {
		if i > 0 {
			b.WriteString("\n")
		}
		if name, ok := st["name"].(string); ok && name != "" {
			b.WriteString("【" + name + "】\n")
		}
		if content, ok := st["content"].(string); ok {
			b.WriteString(content)
		}
	}
	return b.String()
}

func (e *SalesEngine) SetPlaybook(ctx context.Context, p PlaybookRecommenderInterface) {
	e.playbook = p
}

func (e *SalesEngine) RecommendPlaybook(ctx context.Context, industry Industry, productID string, stage JourneyStage, intent string) []*PlaybookEntry {
	if e.playbook == nil {
		return nil
	}
	return e.playbook.RecommendForResponse(ctx, industry, productID, stage, intent)
}

func (e *SalesEngine) fetchPlaybookSuggestions(ctx context.Context, industry Industry, productID string, stage JourneyStage, intent string) []*PlaybookEntry {
	if e.playbook == nil {
		return nil
	}
	return e.playbook.RecommendForResponse(ctx, industry, productID, stage, intent)
}

func (e *SalesEngine) generateCandidate(
	ctx context.Context,
	req *SalesRequest,
	intent *dto.RecognizeResult,
	mem *model.DialogueMemory,
	sop *model.SOPAgent,
	stage string,
	ragChunks []RAGChunk,
	script *ScriptTemplate,
	customer *model.Customer,
) (string, *llm.DispatchResult, []model.RichCard, error) {
	pureChitchat := salesMessageIsPureChitchat(req.UserMessage, intent)
	if pureChitchat {
		req = salesRequestWithChitchatPolicy(req)
		sop = nil
		script = nil
		ragChunks = nil
		stage = ""
	}

	targetLang := e.resolveTargetLang(ctx, req.UserMessage)

	if !pureChitchat && e.layerRouter != nil {
		decision := e.layerRouter.Route(ctx, &RouteRequest{
			SessionID:   req.SessionID,
			CustomerID:  req.CustomerID,
			UserMessage: req.UserMessage,
			Intent:      intent,
			RAGChunks:   ragChunks,
			Stage:       stage,

			AgentID: agentIDFromCtx(req),
		})
		if decision != nil && decision.SkipLLM && decision.Reply != "" {

			return e.calibrate(ctx, decision.Reply, targetLang), nil, nil, nil
		}
	}

	if e.dispatcher == nil {
		return "", nil, nil, fmt.Errorf("dispatcher is nil")
	}

	agentPrompt := req.UserMessage
	prompt := e.buildPrompt(req, intent, mem, sop, stage, ragChunks, script, customer)
	scenario := llm.ScenarioSOPReply
	if intent != nil && intent.IntentType == IntentObjectionPrice {
		scenario = llm.ScenarioObjection
	} else if intent != nil && (intent.IntentType == IntentSocial || intent.IntentType == IntentGreeting) {
		scenario = llm.ScenarioFriendlyChat
	}

	if !pureChitchat && e.toolExecutor != nil {
		availableTools := e.toolExecutor.ListTools(ctx)
		if len(availableTools) > 0 {
			return e.runAgentLoop(ctx, scenario, agentPrompt, req, intent, mem, customer, availableTools, ragChunks)
		}
	}

	systemPrompt := e.plainDispatchSystemPrompt(ctx, req, targetLang, ragChunks)
	result, err := e.dispatchReply(ctx, req, salesGeneratePlainDispatchRequest(req, scenario, prompt, systemPrompt), "reply_generate",
		func(callCtx context.Context, callReq llm.DispatchRequest) (*llm.DispatchResult, error) {
			return e.dispatcher.Dispatch(callCtx, callReq)
		}, func(*llm.DispatchResult) error { return nil })
	if err != nil {
		return "", nil, nil, err
	}
	reply := strings.TrimSpace(result.Content)
	if reply == "" {
		reply = e.emptyReplyFallback()
	}
	return e.calibrate(ctx, reply, targetLang), result, nil, nil
}

package service

import (
	"context"

	"fmt"

	"time"

	agent_runtime "hivemtk-user/internal/aiagent/agent/runtime"
	"hivemtk-user/internal/aiagent/agent/tooluse"
	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"

	"hivemtk-user/internal/dto"

	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
	textutil "hivemtk-user/internal/pkg/utils/text"

	"encoding/json"
	"sort"
	"strings"
)

func SetAgentLoopMaxIterations(n int) {
	if n <= 0 {
		return
	}
	agentLoopMaxIterations = n
}

func SetAgentLoopMaxTools(n int) {
	if n <= 0 {
		return
	}
	agentLoopMaxTools = n
}

func SetAgentLoopTimeout(seconds int) {
	if seconds <= 0 {
		return
	}
	agentLoopTotalTimeout = time.Duration(seconds) * time.Second
}

func (e *SalesEngine) runAgentLoop(
	ctx context.Context,
	scenario llm.DispatchScenario,
	prompt string,
	req *SalesRequest,
	intent *dto.RecognizeResult,
	mem *model.DialogueMemory,
	customer *model.Customer,
	availableTools []AgentToolDef,
	ragChunks []RAGChunk,
) (string, *llm.DispatchResult, []model.RichCard, error) {

	targetLang := e.resolveTargetLang(ctx, req.UserMessage)

	agentIDStr := fmt.Sprintf("%d", agentIDFromCtx(req))
	allowed := agentContextToolNames(req)

	availableTools = FilterToolsByModule(ctx, availableTools)

	if len(allowed) > 0 && e.permissionChecker != nil {
		e.permissionChecker.SetAgentWhitelist(agentIDStr, allowed)
	}

	maxTools, maxIter, disabledTools := resolveAgentSettings(ctx)

	availableTools = filterDisabledTools(availableTools, disabledTools)

	availableTools = filterToolsForScenario(scenario, availableTools)

	chainFlowHint := ""
	slotGateNone := false
	var routeChainName string
	var routeBoundTools []string
	var routeCalls []agentLoopToolCallOutcome
	if e.intentChain != nil && intent != nil && intent.IntentType != "" {
		if spec, err := e.intentChain.LookupIntentChain(ctx, intent.IntentType); err == nil && spec != nil {
			routeChainName = spec.IntentCode
			routeBoundTools = make([]string, 0, len(spec.Steps))
			for _, st := range spec.Steps {
				routeBoundTools = append(routeBoundTools, st.ToolName)
			}
			defer func() {
				e.writeIntentRouteDiff(ctx, intent.IntentType, routeChainName, routeBoundTools, routeCalls)
			}()
			missing := missingRequiredSlots(spec, intent, req)
			if len(missing) > 0 {
				slotGateNone = true
				chainFlowHint = renderSlotAskHint(missing)
			} else {
				availableTools = promoteIntentChainTools(availableTools, spec)
				chainFlowHint = renderIntentChainHint(spec)
			}
		}
	}

	filteredTools := limitToolsForAgent(availableTools, maxTools, allowed)
	toolDefs := make([]llm.ToolDefinition, 0, len(filteredTools))
	for _, fn := range filteredTools {
		params := fn.Parameters
		if params == nil {
			params = map[string]any{"type": "object"}
		}
		toolDefs = append(toolDefs, llm.ToolDefinition{
			Type: "function",
			Function: llm.ToolFunctionSchema{
				Name:        fn.Name,
				Description: fn.Description,
				Parameters:  params,
			},
		})
	}
	if len(toolDefs) == 0 {

		systemPrompt := e.plainDispatchSystemPrompt(ctx, req, targetLang, ragChunks)
		result, err := e.dispatchReply(ctx, req, salesGeneratePlainDispatchRequest(req, scenario, prompt, systemPrompt), "reply_generate",
			func(callCtx context.Context, callReq llm.DispatchRequest) (*llm.DispatchResult, error) {
				return e.dispatcher.Dispatch(callCtx, callReq)
			}, func(*llm.DispatchResult) error { return nil })
		if err != nil {
			return "", nil, nil, err
		}
		content := strings.TrimSpace(result.Content)
		if content == "" {

			content = e.emptyReplyFallback()
		}
		return e.calibrate(ctx, content, targetLang), result, nil, nil
	}

	guard := newAgentLoopGuard(agentLoopTotalTimeout, agentLoopMaxTotalTokens, agentLoopMaxTotalCostUSD)

	messages := make([]llm.ChatMessage, 0, 4+maxIter*2)
	messages = append(messages, llm.ChatMessage{
		Role:    "system",
		Content: buildAgentSystemPrompt(e.personaWithLang(ctx, req.Config.Persona, targetLang), intent, mem, customer, ragChunks, guard, chainFlowHint) + channelCardPrompt(req.GroupCode),
	})
	messages = append(messages, llm.ChatMessage{
		Role:    "user",
		Content: prompt,
	})

	historyMsgs := salesGenerateHistoryMessages(req.ContextView)
	if len(historyMsgs) == 0 && e.sessionMsgRepo != nil && req.SessionID != "" {
		if hist, herr := e.sessionMsgRepo.ListRecentDescBySessionID(ctx, req.SessionID, agentLoopHistoryMaxCandidates()); herr == nil {
			hist = excludeSystemHistoryNotices(hist)
			if len(hist) > 0 && hist[0].Content == req.UserMessage {
				hist = hist[1:]
			}
			budget := agentLoopHistoryTokenBudget * (100 - agentLoopHistoryOutputReservePct) / 100
			used := 0
			keep := len(hist)
			for i, m := range hist {
				cost := textutil.EstimateTokens(m.Content) + historyMsgTokenOverhead
				if used+cost > budget {
					keep = i
					break
				}
				used += cost
			}
			hist = hist[:keep]
			if len(hist) > 0 {
				for i, j := 0, len(hist)-1; i < j; i, j = i+1, j-1 {
					hist[i], hist[j] = hist[j], hist[i]
				}
				historyMsgs = make([]llm.ChatMessage, 0, len(hist))
				for _, m := range hist {
					role := "user"
					if m.SenderType == "ai" || m.SenderType == "agent" {
						role = "assistant"
					}
					historyMsgs = append(historyMsgs, llm.ChatMessage{Role: role, Content: m.Content})
				}
			}
		}
	}
	if len(historyMsgs) > 0 {
		newMessages := make([]llm.ChatMessage, 0, len(messages)+len(historyMsgs))
		newMessages = append(newMessages, messages[0])
		newMessages = append(newMessages, historyMsgs...)
		newMessages = append(newMessages, messages[1:]...)
		messages = newMessages
	}

	agentLoopCtx, agentLoopCancel := context.WithTimeout(ctx, agentLoopTotalTimeout)
	defer agentLoopCancel()

	stopReason := stopReasonNone
	totalToolCalls := 0

	loopGuard := tooluse.NewLoopGuard(tooluse.DefaultLoopGuardConfig())
	loopTraceID := req.SessionID
	if loopTraceID == "" {
		loopTraceID = "agentloop:" + agentIDStr
	}
	defer loopGuard.FinishTrace(loopTraceID)

	writeLoopSpan := func(output any, err error) {
		sr := tooluse.StopReasonOf(err)
		innerSR := stopReason

		sp := tracing.Start(ctx, tracing.NodeAgentTurn).
			Kind("agent_turn").
			Agent(agentIDStr)
		switch {
		case innerSR != stopReasonNone && innerSR != stopReasonCompleted && innerSR != "max_iterations_exhausted":
			sp = sp.Abnormal("stop_reason=" + string(innerSR))
		case innerSR == "max_iterations_exhausted":
			sp = sp.Abnormal("stop_reason=max_iterations_exhausted")
		case sr != tooluse.StopReasonCompleted:
			sp = sp.Abnormal("stop_reason=" + string(sr))
		}
		sp.End(output, err)
	}

	defer func() {
		logger.Infof("[AgentLoop] stop_reason=%s used_tokens=%d used_cost_usd=%.4f tool_calls=%d",
			stopReason, guard.usedTokens, guard.usedCost, totalToolCalls)
	}()

	defer func() {
		agentLoopStops.WithLabel(string(stopReason)).Inc()
	}()

	var lastResult *llm.DispatchResult
	totalTokensUsed := 0
	var firstLLMError error
	curMaxTokens := req.Config.MaxTokens
	if curMaxTokens <= 0 {

		curMaxTokens = 2048
	}
	curTools := toolDefs
	lengthRetryDone := false
	perIterTimeouts := 0
	var collectedCards []model.RichCard
	for iter := 1; iter <= maxIter; iter++ {

		if iter > 1 && guard != nil {
			avgCost := guard.usedCost / float64(iter-1)
			if avgCost > 0 {
				guard.ChargeEstimated(0, avgCost)
			}
		}

		if r := guard.check(); r != stopReasonNone {
			stopReason = r
			logger.Warnf("[AgentLoop] guard tripped at iter=%d reason=%s tokens=%d cost_usd=%.4f, fallback to last content",
				iter, r, guard.usedTokens, guard.usedCost)
			break
		}

		iterCtx, iterCancel := context.WithTimeout(agentLoopCtx, agentLoopMaxPerIterTimeout)
		logger.Infof("[AgentLoop] iter=%d messages=%d tools=%d prompt_len=%d max_tokens=%d used_tokens=%d", iter, len(messages), len(curTools), len(prompt), curMaxTokens, totalTokensUsed)
		logger.Infof("[AgentLoop] prompt_preview=%s", truncate(prompt, 300))
		sessionRef, idem := salesGenerateDispatchCallContext(req, fmt.Sprintf("agentloop-%d", iter))
		agentLoopRequest := llm.DispatchRequest{
			Scenario:              scenario,
			Model:                 salesGenerateAgentModel(req),
			Prompt:                prompt,
			SystemPrompt:          e.personaWithLang(ctx, req.Config.Persona, targetLang),
			MaxTokens:             curMaxTokens,
			Temperature:           req.Config.Temperature,
			TopP:                  req.Config.TopP,
			FrequencyPenalty:      req.Config.FrequencyPenalty,
			PresencePenalty:       req.Config.PresencePenalty,
			Tools:                 curTools,
			ToolChoice:            slotToolChoice(slotGateNone),
			Messages:              messages,
			ExecutionScenarioID:   string(agentcontext.ExecutionScenarioSalesGenerate),
			LLMSessionRef:         sessionRef,
			RequestIdempotencyKey: idem,
		}
		result, err := e.dispatchReply(iterCtx, req, agentLoopRequest, "reply_generate",
			func(callCtx context.Context, callReq llm.DispatchRequest) (*llm.DispatchResult, error) {
				return e.dispatcher.Dispatch(callCtx, callReq)
			}, func(*llm.DispatchResult) error { return nil })
		iterCancel()
		if err != nil {

			if iterCtx.Err() == context.DeadlineExceeded && agentLoopCtx.Err() == nil {
				perIterTimeouts++
				if perIterTimeouts <= 1 {
					logger.Warnf("[AgentLoop] iter=%d per-iter timeout (budget=%s), retry once", iter, agentLoopMaxPerIterTimeout)
					continue
				}
				logger.Warnf("[AgentLoop] iter=%d per-iter timeout x%d, give up and fallback", iter, perIterTimeouts)
			}

			if firstLLMError == nil {
				firstLLMError = err
			}
			stopReason = stopReasonLLMError
			logger.Warnf("[AgentLoop] iter=%d LLM dispatch failed: %v, fallback to text response", iter, err)

			break
		}
		lastResult = result

		iterTokens := 0
		if result.Usage.TotalTokens > 0 {
			iterTokens = result.Usage.TotalTokens
		} else if result.TotalTokens > 0 {
			iterTokens = result.TotalTokens
		}
		totalTokensUsed += iterTokens
		guard.charge(iterTokens, result.Cost)

		if result.FinishReason == "length" && strings.TrimSpace(result.Content) != "" && !lengthRetryDone {
			lengthRetryDone = true
			if next, done := salesGenerateRetryMaxTokens(curMaxTokens, result.FinishReason, result.Content, false); !done {
				curMaxTokens = next
				logger.Warnf("[AgentLoop] iter=%d 输出被截断，加倍输出预算重试: max_tokens=%d", iter, curMaxTokens)
				continue
			}
		}

		if result.FinishReason != "tool_calls" || len(result.ToolCalls) == 0 {

			if result.FinishReason == "length" && strings.TrimSpace(result.Content) == "" && !lengthRetryDone {
				lengthRetryDone = true
				curMaxTokens = curMaxTokens * 2
				logger.Warnf("[AgentLoop] iter=%d 推理模型耗尽 token(content 为空)，重试: max_tokens=%d（保留工具）", iter, curMaxTokens)
				continue
			}

			content := strings.TrimSpace(result.Content)
			if content == "" {

				if firstLLMError == nil {
					firstLLMError = fmt.Errorf("LLM returned empty final content (finish_reason=%s)", result.FinishReason)
				}
				stopReason = stopReasonEmptyFinal
				logger.Warnf("[AgentLoop] iter=%d 最终文本回复为空(finish_reason=%s)，降级处理", iter, result.FinishReason)
				break
			}
			logger.Infof("[AgentLoop] iter=%d finish_reason=%s content_len=%d tools_called=%d",
				iter, result.FinishReason, len(content), totalToolCalls)
			stopReason = stopReasonCompleted
			finalContent := e.calibrate(ctx, content, targetLang)
			writeLoopSpan(finalContent, nil)
			return finalContent, result, collectedCards, nil
		}

		assistantMsg := llm.ChatMessage{
			Role:      "assistant",
			Content:   result.Content,
			ToolCalls: result.ToolCalls,
		}
		messages = append(messages, assistantMsg)

		toolCtx := AgentToolContext{
			AgentID:    agentIDStr,
			SessionID:  req.SessionID,
			CustomerID: req.CustomerID,
			Source:     "agent",
		}

		agentCalls := make([]AgentToolCall, 0, len(result.ToolCalls))
		for _, tc := range result.ToolCalls {
			agentCalls = append(agentCalls, AgentToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			})
		}
		toolResults := e.toolExecutor.DispatchToolCalls(ctx, agentCalls, toolCtx)
		for _, tr := range toolResults {
			if tr.Card != nil {
				collectedCards = append(collectedCards, *tr.Card)
			}
		}
		totalToolCalls += len(toolResults)

		for i, tr := range toolResults {
			name := ""
			if i < len(result.ToolCalls) {
				name = result.ToolCalls[i].Function.Name
			}
			routeCalls = append(routeCalls, agentLoopToolCallOutcome{name: name, success: tr.Success})
		}

		for i, tr := range toolResults {

			var toolName string
			if i < len(result.ToolCalls) {
				toolName = result.ToolCalls[i].Function.Name
			}
			messages = append(messages, llm.ChatMessage{
				Role:       "tool",
				ToolCallID: tr.ToolCallID,
				Name:       toolName,
				Content:    truncateToolResultForLLM(toolName, tr.Content),
			})
		}

		toolContents := make([]string, 0, len(toolResults))
		for _, tr := range toolResults {
			toolContents = append(toolContents, tr.Content)
		}
		if r := guard.ObserveState(result.Content, toolContents); r != stopReasonNone {
			stopReason = r
			logger.Warnf("[AgentLoop] state loop detected at iter=%d (identical state x%d), fallback to last content", iter, stateLoopThreshold)
			break
		}

		logger.Infof("[AgentLoop] iter=%d finish_reason=%s tool_calls=%d total_calls=%d",
			iter, result.FinishReason, len(result.ToolCalls), totalToolCalls)
	}
	if stopReason == stopReasonNone {
		stopReason = "max_iterations_exhausted"
	}
	logger.Warnf("[AgentLoop] exited: stop_reason=%s total_tool_calls=%d, has_last_result=%v, llm_error=%v",
		stopReason, totalToolCalls, lastResult != nil, firstLLMError)
	if stopReason == "max_iterations_exhausted" && lastResult != nil {
		finalContent, finalResult, finalErr := e.synthesizeAgentLoopFinalAnswer(
			agentLoopCtx, ctx, req, scenario, prompt, targetLang, messages, curMaxTokens,
		)
		if finalErr == nil {
			if content := strings.TrimSpace(finalContent); content != "" {
				logger.Infof("[AgentLoop] final synthesis after max_iterations_exhausted content_len=%d", len(content))
				stopReason = stopReasonCompleted
				writeLoopSpan(content, nil)
				return content, finalResult, collectedCards, nil
			}
		}
		logger.Warnf("[AgentLoop] final synthesis failed after max_iterations_exhausted: %v", finalErr)
		writeLoopSpan(e.emptyReplyFallback(), finalErr)
		return e.emptyReplyFallback(), lastResult, collectedCards, finalErr
	}
	if lastResult != nil {
		content := strings.TrimSpace(lastResult.Content)
		if content == "" {
			content = e.emptyReplyFallback()
		}
		writeLoopSpan(content, firstLLMError)
		return content, lastResult, collectedCards, nil
	}
	if firstLLMError != nil {

		fallback := "抱歉，AI 服务暂时不可用，请稍后再试或联系人工客服。"
		writeLoopSpan(fallback, firstLLMError)
		return fallback, nil, nil, nil
	}
	exhaustedErr := fmt.Errorf("agent loop exhausted with no final content")
	writeLoopSpan("", exhaustedErr)
	return "", nil, nil, exhaustedErr
}

func (e *SalesEngine) synthesizeAgentLoopFinalAnswer(
	loopCtx context.Context,
	parentCtx context.Context,
	req *SalesRequest,
	scenario llm.DispatchScenario,
	prompt string,
	targetLang string,
	messages []llm.ChatMessage,
	curMaxTokens int,
) (string, *llm.DispatchResult, error) {
	finalMessages := make([]llm.ChatMessage, 0, len(messages)+1)
	finalMessages = append(finalMessages, messages...)
	finalMessages = append(finalMessages, llm.ChatMessage{
		Role:    "user",
		Content: "工具调用轮次已达上限。请立即基于系统预检索知识和以上工具返回结果，直接给出面向客户的最终回复；不要再调用任何工具。信息不足时如实说明并给出下一步建议。",
	})
	finalMaxTokens := curMaxTokens
	if finalMaxTokens < 1024 {
		finalMaxTokens = 1024
	}
	sessionRef, idem := salesGenerateDispatchCallContext(req, "agentloop-final")
	dispatchReq := llm.DispatchRequest{
		Scenario:              scenario,
		Model:                 salesGenerateAgentModel(req),
		Prompt:                prompt,
		SystemPrompt:          e.personaWithLang(parentCtx, req.Config.Persona, targetLang),
		MaxTokens:             finalMaxTokens,
		Temperature:           req.Config.Temperature,
		TopP:                  req.Config.TopP,
		FrequencyPenalty:      req.Config.FrequencyPenalty,
		PresencePenalty:       req.Config.PresencePenalty,
		Messages:              finalMessages,
		ExecutionScenarioID:   string(agentcontext.ExecutionScenarioSalesGenerate),
		LLMSessionRef:         sessionRef,
		RequestIdempotencyKey: idem,
	}
	finalCtx, cancel := context.WithTimeout(loopCtx, agentLoopMaxPerIterTimeout)
	defer cancel()
	result, err := e.dispatchReply(finalCtx, req, dispatchReq, "reply_finalize",
		func(callCtx context.Context, callReq llm.DispatchRequest) (*llm.DispatchResult, error) {
			return e.dispatcher.Dispatch(callCtx, callReq)
		}, func(*llm.DispatchResult) error { return nil })
	if err != nil {
		return "", nil, err
	}
	if result == nil {
		return "", nil, fmt.Errorf("final synthesis returned nil result")
	}
	content := strings.TrimSpace(result.Content)
	if content == "" {
		return "", result, fmt.Errorf("final synthesis returned empty content (finish_reason=%s)", result.FinishReason)
	}
	return e.calibrate(parentCtx, content, targetLang), result, nil
}

type agentLoopToolCallOutcome struct {
	name    string
	success bool
}

func (e *SalesEngine) writeIntentRouteDiff(ctx context.Context, intentType, chainName string, boundTools []string, calls []agentLoopToolCallOutcome) {
	if e.intentRouteDaily == nil || chainName == "" {
		return
	}
	bound := make(map[string]struct{}, len(boundTools))
	for _, n := range boundTools {
		bound[n] = struct{}{}
	}
	row := &model.IntentRouteDaily{
		Date:       time.Now().Format("2006-01-02"),
		IntentType: intentType,
		ChainName:  chainName,
	}
	chainHit := false
	for _, c := range calls {
		row.ToolCalls++
		if c.success {
			row.ToolSuccess++
		} else {
			row.ToolFail++
		}
		if _, ok := bound[c.name]; ok {
			row.ToolHits++
			chainHit = true
		} else {
			row.ToolSkips++
		}
	}
	if chainHit {
		row.ChainHits++
	} else {
		row.ChainMisses++
	}
	if err := e.intentRouteDaily.UpsertDiff(ctx, row); err != nil {
		logger.Warnf("[AgentLoop] intent_route_daily upsert failed (fail-open): %v", err)
	}
}

func slotToolChoice(gateNone bool) string {
	if gateNone {
		return "none"
	}
	return "auto"
}

const agentLoopToolResultMaxChars = 6000

func truncateToolResultForLLM(toolName, content string) string {
	if len(content) <= agentLoopToolResultMaxChars {
		return content
	}
	runes := []rune(content)
	if len(runes) <= agentLoopToolResultMaxChars {
		return content
	}
	head := string(runes[:agentLoopToolResultMaxChars])
	return head + "\n...[结果过长已截断（完整结果在审计留痕），如需更多请缩小查询范围]"
}

func missingRequiredSlots(spec *agent_runtime.IntentChainSpec, intent *dto.RecognizeResult, req *dto.SalesRequest) []agent_runtime.IntentChainSlot {
	missing := make([]agent_runtime.IntentChainSlot, 0, 2)
	for _, sl := range spec.Slots {
		if !sl.Required {
			continue
		}
		if !slotValueAvailable(sl.SourceVar, intent, req) {
			missing = append(missing, sl)
		}
	}
	return missing
}

func slotValueAvailable(sourceVar string, intent *dto.RecognizeResult, req *dto.SalesRequest) bool {
	if val, _ := slotValueOf(sourceVar, intent, req); val != "" {
		return true
	}
	return false
}

func slotValueOf(sourceVar string, intent *dto.RecognizeResult, req *dto.SalesRequest) (string, bool) {
	if strings.HasPrefix(sourceVar, "entity.") {
		key := strings.TrimPrefix(sourceVar, "entity.")
		if intent != nil && intent.Entities != nil {
			if v, ok := intent.Entities[key]; ok {
				return fmt.Sprintf("%v", v), true
			}
		}
		return "", false
	}
	switch sourceVar {
	case "customer_id":
		return req.CustomerID, true
	case "session_id":
		return req.SessionID, true
	case "content":
		return req.UserMessage, true
	}
	return "", false
}

func renderSlotAskHint(missing []agent_runtime.IntentChainSlot) string {
	if len(missing) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\n# 本轮任务：追问缺失信息（禁止调用任何工具）\n")
	sb.WriteString("以下信息尚未收集齐全，本轮请自然地向客户追问其中第一项（一轮只追问一项），拿到后再按工具调用流执行：\n")
	for _, sl := range missing {
		sb.WriteString(fmt.Sprintf("- %s：%s\n", sl.Slot, sl.Question))
	}
	return sb.String()
}

func (e *SalesEngine) emptyReplyFallback() string {
	return "抱歉，我暂时无法处理您的请求，请稍后再试，或回复「转人工」由人工客服为您服务。"
}

func renderRAGReferenceBlock(ragChunks []RAGChunk) string {
	if len(ragChunks) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n【知识库参考】:\n")
	for i, chunk := range ragChunks {
		sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, truncate(chunk.Content, 400)))
	}
	return sb.String()
}

func (e *SalesEngine) plainDispatchSystemPrompt(ctx context.Context, req *SalesRequest, targetLang string, ragChunks []RAGChunk) string {
	return e.personaWithLang(ctx, req.Config.Persona, targetLang) + renderRAGReferenceBlock(ragChunks) + channelCardPrompt(req.GroupCode) + compactReplyPolicy
}

func buildAgentSystemPrompt(persona string, intent *dto.RecognizeResult, mem *model.DialogueMemory, customer *model.Customer, ragChunks []RAGChunk, guard *agentLoopGuard, chainFlowHint string) string {
	var sb strings.Builder
	sb.WriteString(persona)
	sb.WriteString(compactReplyPolicy)

	if customer != nil {
		name := customerNameOf(customer)
		if name != "" {
			sb.WriteString(fmt.Sprintf("\n[客户] %s", name))
		}
	}

	sb.WriteString("\n\n# 工具使用指引\n")
	sb.WriteString("- 产品推荐、清单或对比必须给出必要事实；card.show 可整理结构化事实，是否可展示由当前渠道交付能力决定，构造卡片不代表已送达。\n")

	sb.WriteString("- 系统已为你预检索相关知识库内容（见下方【知识库参考】），优先基于其回答，避免重复调用 rag.search；仅当用户问题明显超出已给范围、需要更多资料时，才调用 rag.search 补充检索。\n")

	if chainFlowHint != "" {
		sb.WriteString(chainFlowHint)
	}

	if len(ragChunks) > 0 {
		sb.WriteString(renderRAGReferenceBlock(ragChunks))
	}

	if guard != nil {
		sb.WriteString("\n\n# 系统资源预算\n")
		remainTokens := guard.RemainingTokens()
		remainCost := guard.RemainingCostUSD()
		if remainTokens >= 0 {
			sb.WriteString(fmt.Sprintf("- 剩余 token 预算: ~%d\n", remainTokens))
		}
		if remainCost >= 0 {
			sb.WriteString(fmt.Sprintf("- 剩余成本预算: $%.2f\n", remainCost))
			if remainCost < 0.10 && remainCost >= 0 {
				sb.WriteString("- ⚠️ 成本即将耗尽，请尽量用已有工具数据回答，不要再调新的 LLM\n")
			}
		}
	}

	if intent != nil && len(intent.TopKExamples) > 0 {
		sb.WriteString("\n【意图参考示例】:\n")
		for i, ex := range intent.TopKExamples {
			sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, ex))
		}
	}

	return sb.String()
}

func agentContextToolNames(req *SalesRequest) []string {
	if req == nil || req.AgentContext == nil {
		return nil
	}
	return req.AgentContext.Tools
}

func filterDisabledTools(defs []AgentToolDef, disabled []string) []AgentToolDef {
	if len(disabled) == 0 {
		return defs
	}
	blocked := make(map[string]struct{}, len(disabled))
	for _, name := range disabled {
		if name != "" {
			blocked[name] = struct{}{}
		}
	}
	if len(blocked) == 0 {
		return defs
	}
	out := make([]AgentToolDef, 0, len(defs))
	for _, d := range defs {
		if _, off := blocked[d.Name]; off {
			continue
		}
		out = append(out, d)
	}
	return out
}

func filterToolsForScenario(scenario llm.DispatchScenario, defs []AgentToolDef) []AgentToolDef {
	cats, restricted := tooluse.ScenarioAllowedCategories(string(scenario))
	if !restricted {
		return defs
	}
	allowed := make(map[tooluse.ToolCategory]bool, len(cats))
	for _, c := range cats {
		allowed[c] = true
	}
	reg := tooluse.GetGlobalRegistry()
	out := make([]AgentToolDef, 0, len(defs))
	for _, d := range defs {
		if t, err := reg.Get(d.Name); err == nil && allowed[t.Category()] {
			out = append(out, d)
		}
	}
	return out
}

func limitToolsForAgent(tools []AgentToolDef, maxTools int, allowed []string) []AgentToolDef {
	if maxTools <= 0 {
		maxTools = 18
	}

	priority := map[string]int{

		"rag.search": 1, "card.show": 2, "knowledge.feedback": 3, "knowledge.add_doc": 4, "knowledge.list_kb": 5,

		"customer.search": 6, "customer.get": 7, "customer.create": 8, "customer.update": 9,
		"customer.merge": 10, "customer.add_tag": 11, "customer.remove_tag": 12, "customer.segment": 13,

		"order.lookup": 14, "aftersale.create": 15, "aftersale.query": 16, "logistics.track": 17,

		"pm.session.open": 18, "pm.session.read": 19, "pm.message.send": 20,

		"follow_task.create": 21, "follow_task.update": 22,

		"reach.card.send": 23, "reach.sms.send": 24, "reach.web.send": 25,

		"reach.weixin.send": 26, "reach.wecom.send": 27, "reach.feishu.send": 28, "reach.dingtalk.send": 29,
		"reach.telegram.send": 30, "reach.whatsapp.send": 31, "reach.douyin.send": 32, "reach.kuaishou.send": 33,
		"reach.xhs.send": 34,

		"reach.batch": 35, "reach.schedule": 36, "reach.recall": 37, "reach.health": 38,
		"reach.history": 39, "reach.template.apply": 40, "reach.account.list": 41,
	}

	if len(allowed) > 0 {
		allowedWithCard := ensureToolInList(allowed, cardShowToolName)
		ordered := make([]AgentToolDef, 0, len(allowedWithCard))
		for _, n := range allowedWithCard {
			for _, t := range tools {
				if t.Name == n {
					ordered = append(ordered, t)
					break
				}
			}
		}
		if len(ordered) > 30 {
			return ordered[:30]
		}
		return ordered
	}

	if len(tools) <= maxTools {
		return ensureCardShowPresent(tools, tools, maxTools)
	}
	type scored struct {
		tool  AgentToolDef
		score int
	}
	scoredTools := make([]scored, 0, len(tools))
	for i, t := range tools {
		s, ok := priority[t.Name]
		if !ok {

			s = 100 + i
		}
		scoredTools = append(scoredTools, scored{tool: t, score: s})
	}
	sort.Slice(scoredTools, func(i, j int) bool {
		return scoredTools[i].score < scoredTools[j].score
	})
	result := make([]AgentToolDef, 0, maxTools)
	for i := 0; i < maxTools && i < len(scoredTools); i++ {
		result = append(result, scoredTools[i].tool)
	}
	return ensureCardShowPresent(tools, result, maxTools)
}

const cardShowToolName = "card.show"

func ensureToolInList(list []string, name string) []string {
	for _, l := range list {
		if l == name {
			return list
		}
	}
	return append(append([]string{}, list...), name)
}

func ensureCardShowPresent(all, selected []AgentToolDef, maxTools int) []AgentToolDef {
	var cardTool *AgentToolDef
	for i := range all {
		if all[i].Name == cardShowToolName {
			cardTool = &all[i]
			break
		}
	}
	if cardTool == nil {
		return selected
	}
	for _, t := range selected {
		if t.Name == cardShowToolName {
			return selected
		}
	}
	if len(selected) < maxTools {
		return append(selected, *cardTool)
	}
	res := make([]AgentToolDef, len(selected))
	copy(res, selected)
	res[len(res)-1] = *cardTool
	return res
}

func (e *SalesEngine) buildPrompt(
	req *SalesRequest,
	intent *dto.RecognizeResult,
	mem *model.DialogueMemory,
	sop *model.SOPAgent,
	stage string,
	ragChunks []RAGChunk,
	script *ScriptTemplate,
	customer *model.Customer,
) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("【客户消息】: %s\n\n", req.UserMessage))

	if req.EmotionHint != "" {
		sb.WriteString(fmt.Sprintf("【情绪应对策略】: %s\n\n", req.EmotionHint))
	}

	if customer != nil {
		name := customerNameOf(customer)
		if name != "" {
			sb.WriteString(fmt.Sprintf("【客户昵称】: %s\n", name))
		}
		if masked := maskPhoneForPrompt(customer.Phone); masked != "" {
			sb.WriteString(fmt.Sprintf("【客户手机】: %s\n", masked))
		}
	}

	if intent != nil {
		sb.WriteString(fmt.Sprintf("\n【识别意图】: %s (置信度 %.0f%%)\n",
			intent.IntentName, intent.Confidence*100))
	}

	if sop != nil {
		sb.WriteString(fmt.Sprintf("【适用 SOP】: %s\n", sop.Name))
	}
	if stage != "" && stage != "default" {
		sb.WriteString(fmt.Sprintf("【客户阶段】: %s\n", stage))
	}

	if script != nil {
		sb.WriteString(fmt.Sprintf("\n【话术参考】: %s\n", truncate(script.Content, 150)))
	}

	if mem != nil && len(mem.KeyFacts) > 0 {
		sb.WriteString("\n【关键事实】:\n")
		factsJSON, _ := json.Marshal(mem.KeyFacts)
		sb.WriteString(string(factsJSON))
		sb.WriteString("\n")
	}

	if e.sessionMsgRepo != nil && req.SessionID != "" {
		hist := e.fetchHistoryWithinTokenBudget(req.SessionID, req.UserMessage)
		if len(hist) > 0 {
			var hb strings.Builder
			hb.WriteString(fmt.Sprintf("\n【对话历史（按时间顺序，共 %d 条）】\n", len(hist)))
			for _, m := range hist {
				role := "客户"
				if m.SenderType == "ai" || m.SenderType == "agent" {
					role = "AI"
				}
				hb.WriteString(fmt.Sprintf("%s：%s\n", role, m.Content))
			}
			sb.WriteString(hb.String())
		}
	}

	if intent != nil && len(intent.TopKExamples) > 0 {
		sb.WriteString("\n【意图参考示例】:\n")
		for i, ex := range intent.TopKExamples {
			sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, ex))
		}
	}

	sb.WriteString("\n【回复要求】:\n")
	sb.WriteString("1. 基于上述信息（含对话历史）生成回复，不要编造事实\n")
	sb.WriteString(compactReplyPolicy)
	sb.WriteString("3. 语气亲切、像真人对话\n")
	sb.WriteString("4. 若客户异议，按话术/SOP 引导\n")

	return sb.String()
}

func safeID(c *model.Customer) string {
	if c == nil {
		return ""
	}
	return c.ID
}

const agentLoopHistoryTokenBudget = 4096

const agentLoopHistoryOutputReservePct = 30

const defaultAgentLoopHistoryMaxCandidates = 200

var agentLoopHistoryMaxCandidatesProvider = func() int { return defaultAgentLoopHistoryMaxCandidates }

func SetAgentLoopHistoryMaxCandidatesProvider(fn func() int) {
	if fn != nil {
		agentLoopHistoryMaxCandidatesProvider = fn
	}
}

func agentLoopHistoryMaxCandidates() int {
	if n := agentLoopHistoryMaxCandidatesProvider(); n > 0 {
		return n
	}
	return defaultAgentLoopHistoryMaxCandidates
}

const historyMsgTokenOverhead = 6

func excludeSystemHistoryNotices(hist []model.SessionMessage) []model.SessionMessage {
	out := hist[:0]
	for _, m := range hist {
		if m.SenderType == "system" {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (e *SalesEngine) fetchHistoryWithinTokenBudget(sessionID, userMessage string) []model.SessionMessage {
	if e.sessionMsgRepo == nil {
		return nil
	}
	hist, err := e.sessionMsgRepo.ListRecentDescBySessionID(context.Background(), sessionID, agentLoopHistoryMaxCandidates())
	if err != nil || len(hist) == 0 {
		return nil
	}
	hist = excludeSystemHistoryNotices(hist)
	if len(hist) == 0 {
		return nil
	}

	if hist[0].Content == userMessage {
		hist = hist[1:]
	}
	if len(hist) == 0 {
		return nil
	}

	budget := agentLoopHistoryTokenBudget * (100 - agentLoopHistoryOutputReservePct) / 100
	used := 0
	keep := 0
	for i, m := range hist {
		cost := textutil.EstimateTokens(m.Content) + historyMsgTokenOverhead
		if used+cost > budget {
			keep = i
			break
		}
		used += cost
		keep = i + 1
	}
	truncated := keep < len(hist)
	hist = hist[:keep]

	if truncated {
		for len(hist) > 0 {
			last := hist[len(hist)-1]
			if last.SenderType != "ai" && last.SenderType != "agent" {
				break
			}
			hist = hist[:len(hist)-1]
		}
	}

	for i, j := 0, len(hist)-1; i < j; i, j = i+1, j-1 {
		hist[i], hist[j] = hist[j], hist[i]
	}
	return hist
}

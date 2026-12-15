package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	textutil "hivemtk-user/internal/pkg/utils/text"
)

type leadReactDispatcherJudge struct {
	dispatcher     *llm.Dispatcher
	outcomeService *ModelDispatchOutcomeService
}

type leadReactJudgeError struct {
	err   error
	react *LeadReactOutcome
}

func (e *leadReactJudgeError) Error() string { return e.err.Error() }
func (e *leadReactJudgeError) Unwrap() error { return e.err }

func (j *leadReactDispatcherJudge) Judge(ctx context.Context, cfg *model.LeadMiningConfig, history []llm.ChatMessage) (*LeadJudgement, error) {
	return (&dispatcherJudge{}).Judge(ctx, cfg, history)
}

func (j *leadReactDispatcherJudge) JudgeWithContext(ctx context.Context, jctx *LeadJudgeContext) (*LeadJudgement, error) {
	if jctx == nil {
		return nil, errors.New("二次判断上下文为空")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, err := bindLeadReactFrozenHistory(ctx, jctx)
	if err != nil {
		return nil, err
	}
	frozen := jctx.ContextView != nil && jctx.ContextView.Provenance.SourcePolicyVersion == "lead-frozen-v1"
	var capture *LeadReactOutcome
	if hook := getLeadReactHook(); hook != nil {
		capture = &LeadReactOutcome{}
		ctx = withLeadReactOutcomeCapture(ctx, capture)
		evidence, degraded := hook(ctx, jctx)
		jctx.ReactEvidence = evidence
		jctx.ReactDegraded = degraded
		if frozen && (degraded || capture.Degraded || (capture.Status != "" && capture.Status != leadReactStatusOK)) {
			return nil, &leadReactJudgeError{err: errors.New("frozen lead ReAct evidence is incomplete or unavailable"), react: capture}
		}
	}

	dispatcher := j.dispatcher
	if dispatcher == nil {
		dispatcher = llm.GetGlobalDispatcher()
	}
	if dispatcher == nil {
		return nil, fmt.Errorf("llm dispatcher 未初始化")
	}
	messages := leadJudgeMessagesWithEvidence(jctx)
	req := leadJudgeDispatchRequest(jctx, messages)
	if frozen {
		if len(messages) != len(jctx.Messages) || req.LLMSessionRef == "" || req.RequestIdempotencyKey == "" {
			return nil, errors.New("frozen lead judge context or canonical request identity is incomplete")
		}
		for i := range messages {
			messages[i].Content = jctx.Messages[i].Content
		}
	}
	req.StrictOutput = frozen
	system := req.SystemPrompt + "\nReturn only a valid json object."
	req.SystemPrompt = ""
	req.Messages = append([]llm.ChatMessage{{Role: "system", Content: system}}, messages...)
	if jctx.AgentSnapshot != nil && jctx.AgentSnapshot.LeadAgentID > 0 {
		req.AgentID = strconv.FormatUint(uint64(jctx.AgentSnapshot.LeadAgentID), 10)
	}
	if err := validateLeadJudgeInputBudget(ctx, dispatcher, req); err != nil {
		return nil, err
	}
	var jd LeadJudgement
	result, err := dispatcher.DispatchStructured(ctx, req, &jd)
	// DispatchStructured 内部已做 extractJSON + json.Unmarshal(schema)：
	// 它返回成功时 result.Content 就是抽取后的纯 JSON，jd 也已填充。
	// 这里再拿 result.Content 走 ValidateJSONOutput 是重复校验，而且判的是
	// 同一份已规整内容之外的原始文本——会把成功结果误判成「JSON 解析失败」
	// （实测线上：模型带 markdown 代码块时全部判定失败，线索一条不出）。
	// 只保留 finish_reason/空输出这类结构化结果本身覆盖不到的检查。
	if err == nil && result != nil {
		_, err = llm.CheckGenerateResult(llm.GenerateResult{Content: result.Content, FinishReason: result.FinishReason})
	}
	if err != nil {
		if capture != nil && capture.Status != "" {
			return nil, &leadReactJudgeError{err: err, react: capture}
		}
		return nil, err
	}
	if capture != nil && capture.Status != "" {
		jd.ReactOutcome = capture
		if capture.Degraded {
			jd.Degraded = true
		}
	}
	jd.LeadRole = normalizeLeadRole(jd.LeadRole)
	if strings.TrimSpace(jd.ClueType) == "" {
		jd.ClueType = inferLeadClueType(jd.LeadRole, jd.IntentScore)
	}
	return &jd, nil
}

func validateLeadJudgeInputBudget(ctx context.Context, dispatcher *llm.Dispatcher, req llm.DispatchRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tokens := 0
	for _, message := range req.Messages {
		tokens += textutil.EstimateTokens(message.Content) + 4
	}
	tid, _ := tenant.FromContext(ctx)
	for _, provider := range dispatcher.GetProviderList() {
		if !provider.Enabled || !llm.ProviderVisibleToTenant(provider.TenantID, tid) ||
			(provider.IsPlatformProvider() && !llm.IsPlatformProxyConfigured()) {
			continue
		}
		budget, err := llm.NewContextBudget(provider, req.MaxTokens)
		if err != nil {
			return fmt.Errorf("lead judge input budget for provider %s: %w", provider.Name, err)
		}
		if tokens > budget.TotalInputBudget() {
			return fmt.Errorf("lead judge input budget exceeded for provider %s: input=%d limit=%d", provider.Name, tokens, budget.TotalInputBudget())
		}
	}
	return nil
}

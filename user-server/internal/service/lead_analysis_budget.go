package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	textutil "hivemtk-user/internal/pkg/utils/text"
	"hivemtk-user/internal/repository"
)

// errLeadAnalysisUpstreamRetryable 标记"这次没问到"而非"证据不可用"：
// 上游 LLM 限流/5xx/网络中断。周期层据此 release 并延迟重试，不把消息判死。
var errLeadAnalysisUpstreamRetryable = errors.New("lead analysis upstream temporarily unavailable")

var errLeadAnalysisBudgetExhausted = errors.New("lead analysis chunk budget exhausted")

const (
	leadAnalysisDefaultMaxChunks = 8
	leadAnalysisDefaultMaxTokens = 120000
)

type LeadAnalysisBudget struct {
	MaxInputBytes  int
	ReserveBytes   int
	MaxMessages    int
	MaxChunks      int
	MaxTotalTokens int
}

type leadAnalysisCoverage struct {
	ChunkID    string   `json:"chunk_id"`
	MessageIDs []string `json:"message_ids"`
	Digest     string   `json:"digest"`
}

type leadAnalysisNode struct {
	ID            string         `json:"id"`
	CoverageCount int            `json:"coverage_count"`
	Digest        string         `json:"coverage_digest"`
	LastMessageID string         `json:"last_message_id"`
	Judgement     *LeadJudgement `json:"derived_analysis"`
	lastMessage   DetectionMessage
	context       *LeadJudgeContext
}

func (s *Service) judgeLeadAnalysisContext(ctx context.Context, config *model.LeadMiningConfig, jctx *LeadJudgeContext, current *model.MessageHub, budget LeadAnalysisBudget) (*LeadJudgement, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.judge == nil || config == nil || jctx == nil || current == nil {
		return nil, fmt.Errorf("frozen lead analysis dependencies unavailable")
	}
	scope, _ := ctx.Value(leadHistoryScopeKey{}).(*leadHistoryScope)
	if _, err := buildLeadAnalysisReactTask(ctx, current, jctx, scope); err != nil {
		return nil, err
	}
	if err := validateLeadAnalysisContext(ctx, jctx, current); err != nil {
		return nil, err
	}
	budget, err := budget.normalized()
	if err != nil {
		return nil, err
	}
	if _, rich := s.judge.(interface {
		JudgeWithContext(context.Context, *LeadJudgeContext) (*LeadJudgement, error)
	}); !rich {
		budget.ReserveBytes += len(buildSystemPrompt(config))
		if budget.ReserveBytes >= budget.MaxInputBytes {
			return nil, fmt.Errorf("frozen lead analysis plain judge configuration exceeds input budget")
		}
	}
	chunks, err := splitLeadAnalysisContext(jctx, budget)
	if err != nil {
		return nil, err
	}
	detect := s.hitsProvider
	if detect == nil {
		detect = NewLeadDetectionService().Run
	}
	nodes := make([]leadAnalysisNode, 0, len(chunks))
	coverage := make([]leadAnalysisCoverage, 0, len(chunks))
	allHits := []model.LeadMiningHit{}
	allReactEvidence := []string{}
	usedTokens := 0
	makeChunk := leadAnalysisChunker(jctx)
	for _, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(nodes) >= budget.MaxChunks {
			return nil, fmt.Errorf("%w: completed_chunks=%d total_chunks=%d", errLeadAnalysisBudgetExhausted, len(nodes), len(chunks))
		}
		chunkTokens := leadAnalysisInputTokens(chunk)
		if usedTokens+chunkTokens > budget.MaxTotalTokens {
			return nil, fmt.Errorf("%w: used_tokens=%d chunk_tokens=%d limit=%d completed_chunks=%d", errLeadAnalysisBudgetExhausted, usedTokens, chunkTokens, budget.MaxTotalTokens, len(nodes))
		}
		usedTokens += chunkTokens
		chunk.Hits, err = detect(ctx, DetectionInput{Rule: chunk.Rule, Messages: chunk.Messages, JudgementID: jctx.JudgementID, Scope: chunk.Scope, ContextView: chunk.ContextView})
		if err != nil {
			return nil, fmt.Errorf("lead analysis chunk %s detection: %w", chunk.JudgementID, err)
		}
		if err := validateLeadAnalysisHits(chunk); err != nil {
			return nil, err
		}
		judgement, err := s.judgeLeadAnalysisChunk(ctx, config, chunk, scope, budget)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := leadAnalysisCoverage{ChunkID: chunk.JudgementID}
		parts := []string{chunk.JudgementID}
		for _, message := range chunk.Messages {
			entry.MessageIDs = append(entry.MessageIDs, message.MessageID)
			parts = append(parts, message.MessageID, message.Content)
		}
		entry.Digest = leadReactHash(parts...)
		coverage = append(coverage, entry)
		nodes = append(nodes, leadAnalysisNode{ID: chunk.JudgementID, CoverageCount: len(chunk.Messages), Digest: entry.Digest,
			LastMessageID: chunk.Messages[len(chunk.Messages)-1].MessageID, lastMessage: chunk.Messages[len(chunk.Messages)-1], Judgement: judgement, context: chunk})
		allHits = append(allHits, chunk.Hits...)
		allReactEvidence = append(allReactEvidence, chunk.ReactEvidence...)
	}
	for level := 0; len(nodes) > 1; level++ {
		next := make([]leadAnalysisNode, 0, (len(nodes)+1)/2)
		for i := 0; i < len(nodes); i += 2 {
			if i+1 == len(nodes) {
				next = append(next, nodes[i])
				continue
			}
			pair := nodes[i : i+2]
			id := fmt.Sprintf("%s:merge:%d:%d", jctx.JudgementID, level, i/2)
			tails := []DetectionMessage{pair[0].lastMessage, pair[1].lastMessage}
			if leadAnalysisInputBytes(makeChunk(tails, id))+budget.ReserveBytes > budget.MaxInputBytes {
				tails = []DetectionMessage{pair[1].lastMessage}
			}
			merged := makeChunk(tails, id)
			summary, err := json.Marshal(pair)
			if err != nil {
				return nil, err
			}
			merged.Conversation = &model.ConversationContext{Summary: string(summary)}
			digest := leadReactHash(pair[0].Digest, pair[1].Digest)
			merged.JudgementID += ":" + leadReactHash(string(summary))
			merged.ContextView.SnapshotID, merged.ContextView.Current.MessageID = merged.JudgementID, merged.JudgementID
			count := pair[0].CoverageCount + pair[1].CoverageCount
			merged.ContextView.OlderSummary = &agentcontext.MemorySummary{Summary: string(summary), Grade: agentcontext.FactDerivedSummary, SourceCursor: digest}
			merged.ContextView.Provenance.SummarySourceCursor = digest
			evidenceIDs := make(model.JSONStrings, 0, len(merged.Messages))
			for _, message := range merged.Messages {
				evidenceIDs = append(evidenceIDs, message.MessageID)
			}
			merged.Hits = []model.LeadMiningHit{{Type: "chunk_judgement", Complete: true,
				EvidenceMessageIDs: evidenceIDs,
				Payload:            model.JSONPayload{"coverage_count": count, "coverage_digest": digest, "children": []string{pair[0].ID, pair[1].ID}}}}
			merged.EvidenceScores = mergeLeadEvidenceScores(pair[0].context.EvidenceScores, pair[1].context.EvidenceScores)
			mergeTokens := leadAnalysisInputTokens(merged)
			if usedTokens+mergeTokens > budget.MaxTotalTokens {
				return nil, fmt.Errorf("%w: used_tokens=%d merge_tokens=%d limit=%d completed_chunks=%d", errLeadAnalysisBudgetExhausted, usedTokens, mergeTokens, budget.MaxTotalTokens, len(coverage))
			}
			usedTokens += mergeTokens
			judgement, err := s.judgeLeadAnalysisChunk(ctx, config, merged, scope, budget)
			if err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if floor := max(pair[0].Judgement.IntentScore, pair[1].Judgement.IntentScore); judgement.IntentScore < floor {
				judgement.IntentScore = floor
			}
			next = append(next, leadAnalysisNode{ID: merged.JudgementID, CoverageCount: count, Digest: digest,
				LastMessageID: pair[1].LastMessageID, lastMessage: pair[1].lastMessage, Judgement: judgement, context: merged})
			allReactEvidence = append(allReactEvidence, merged.ReactEvidence...)
		}
		nodes = next
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(nodes) != 1 {
		return nil, fmt.Errorf("frozen lead analysis has no complete chunk coverage")
	}
	manifest, err := json.Marshal(coverage)
	if err != nil {
		return nil, err
	}
	jctx.Hits, jctx.ReactEvidence = allHits, append(allReactEvidence, "frozen_chunk_coverage="+string(manifest))
	jctx.ReactDegraded, jctx.DetectionFailed, jctx.GroupAggregateFailed = false, false, false
	return nodes[0].Judgement, nil
}

func leadAnalysisInputBytes(jctx *LeadJudgeContext) int {
	if jctx == nil {
		return 0
	}
	messageBytes := 0
	task := LeadReactTask{IsGroup: jctx.IsGroup, GroupID: jctx.GroupID}
	if jctx.Rule != nil {
		task.RuleDescription, task.Keywords, task.SemanticKeywords = jctx.Rule.SystemDescription, jctx.Rule.Keywords, jctx.Rule.SemanticKeywords
	}
	if jctx.Conversation != nil {
		task.RuleDescription += "\n【已分析分块的推断摘要】" + jctx.Conversation.Summary
	}
	if jctx.ContextView != nil {
		task.CurrentMessage = jctx.ContextView.Current.Content
	}
	for _, message := range jctx.Messages {
		messageBytes += len(message.Content) + len(message.MessageID) + len(message.SenderID) + 80
		task.Messages = append(task.Messages, LeadReactTaskMessage{MessageID: message.MessageID, Role: message.Role, SenderID: message.SenderID, Content: message.Content})
	}
	for _, hit := range jctx.Hits {
		task.Hits = append(task.Hits, LeadReactTaskHit{Type: hit.Type, Complete: hit.Complete, Degraded: hit.Degraded, Reason: hit.Reason, EvidenceMessageIDs: hit.EvidenceMessageIDs})
	}
	contextBytes := len(BuildIntentContextBlock(jctx.ContextView))
	judgeBytes := 2*len(buildLeadJudgeSystemPrompt(jctx)) + messageBytes
	detectBytes := len(buildLeadLLMDetectPrompt(jctx.Rule)) + messageBytes + contextBytes
	reactBytes := len(buildLeadReactSystemPrompt(task, nil)) + contextBytes
	return max(judgeBytes, max(detectBytes, reactBytes))
}

func leadAnalysisInputTokens(jctx *LeadJudgeContext) int {
	if jctx == nil {
		return 0
	}
	messageTokens := 0
	task := LeadReactTask{IsGroup: jctx.IsGroup, GroupID: jctx.GroupID}
	if jctx.Rule != nil {
		task.RuleDescription, task.Keywords, task.SemanticKeywords = jctx.Rule.SystemDescription, jctx.Rule.Keywords, jctx.Rule.SemanticKeywords
	}
	if jctx.Conversation != nil {
		task.RuleDescription += "\n【已分析分块的推断摘要】" + jctx.Conversation.Summary
	}
	if jctx.ContextView != nil {
		task.CurrentMessage = jctx.ContextView.Current.Content
	}
	for _, message := range jctx.Messages {
		messageTokens += textutil.EstimateTokens(message.Content) + textutil.EstimateTokens(message.MessageID) +
			textutil.EstimateTokens(message.SenderID) + 20
		task.Messages = append(task.Messages, LeadReactTaskMessage{MessageID: message.MessageID, Role: message.Role, SenderID: message.SenderID, Content: message.Content})
	}
	for _, hit := range jctx.Hits {
		task.Hits = append(task.Hits, LeadReactTaskHit{Type: hit.Type, Complete: hit.Complete, Degraded: hit.Degraded, Reason: hit.Reason, EvidenceMessageIDs: hit.EvidenceMessageIDs})
	}
	contextTokens := textutil.EstimateTokens(BuildIntentContextBlock(jctx.ContextView))
	judgeTokens := 2*textutil.EstimateTokens(buildLeadJudgeSystemPrompt(jctx)) + messageTokens
	detectTokens := textutil.EstimateTokens(buildLeadLLMDetectPrompt(jctx.Rule)) + messageTokens + contextTokens
	reactTokens := textutil.EstimateTokens(buildLeadReactSystemPrompt(task, nil)) + contextTokens
	return max(judgeTokens, max(detectTokens, reactTokens))
}

func (b LeadAnalysisBudget) normalized() (LeadAnalysisBudget, error) {
	if b.MaxInputBytes == 0 {
		b.MaxInputBytes = 64 * 1024
	}
	if b.ReserveBytes == 0 {
		b.ReserveBytes = b.MaxInputBytes / 4
	}
	if b.MaxMessages == 0 {
		b.MaxMessages = 20
	}
	if b.MaxChunks == 0 {
		b.MaxChunks = leadAnalysisDefaultMaxChunks
	}
	if b.MaxTotalTokens == 0 {
		b.MaxTotalTokens = leadAnalysisDefaultMaxTokens
	}
	if b.MaxInputBytes < 1 || b.ReserveBytes < 0 || b.ReserveBytes >= b.MaxInputBytes || b.MaxMessages < 1 || b.MaxChunks < 1 || b.MaxTotalTokens < 1 {
		return b, fmt.Errorf("invalid frozen lead analysis input budget")
	}
	return b, nil
}

func splitLeadAnalysisContext(jctx *LeadJudgeContext, budget LeadAnalysisBudget) ([]*LeadJudgeContext, error) {
	chunks := []*LeadJudgeContext{}
	pending := []DetectionMessage{}
	makeChunk := leadAnalysisChunker(jctx)
	flush := func() {
		if len(pending) > 0 {
			chunks = append(chunks, makeChunk(pending, fmt.Sprintf("%s:source:%d", jctx.JudgementID, len(chunks))))
			pending = nil
		}
	}
	fits := func(messages []DetectionMessage) bool {
		return len(messages) <= budget.MaxMessages && leadAnalysisInputBytes(makeChunk(messages, jctx.JudgementID+":source:00000000")) <= (budget.MaxInputBytes-budget.ReserveBytes)/2
	}
	for _, message := range jctx.Messages {
		candidate := append(append([]DetectionMessage(nil), pending...), message)
		if fits(candidate) {
			pending = candidate
			continue
		}
		flush()
		if fits([]DetectionMessage{message}) {
			pending = []DetectionMessage{message}
			continue
		}
		var payload leadAnalysisMessagePayload
		if err := json.Unmarshal([]byte(message.Content), &payload); err != nil {
			return nil, fmt.Errorf("cannot fragment frozen message %s: %w", message.MessageID, err)
		}
		text := []rune(payload.Text)
		for start := 0; start < len(text); {
			low, high, kept := start+1, len(text), start
			var best DetectionMessage
			for low <= high {
				end := low + (high-low)/2
				fragment := message
				piece := payload
				piece.Text = string(text[start:end])
				encoded, err := json.Marshal(struct {
					leadAnalysisMessagePayload
					Start int `json:"fragment_start_rune"`
					End   int `json:"fragment_end_rune"`
					Total int `json:"source_text_runes"`
				}{piece, start, end, len(text)})
				if err != nil {
					return nil, err
				}
				fragment.Content = string(encoded)
				if fits([]DetectionMessage{fragment}) {
					kept, best, low = end, fragment, end+1
				} else {
					high = end - 1
				}
			}
			if kept == start {
				return nil, fmt.Errorf("frozen message %s metadata exceeds explicit context budget", message.MessageID)
			}
			pending = []DetectionMessage{best}
			flush()
			start = kept
		}
		if len(text) == 0 {
			return nil, fmt.Errorf("frozen message %s metadata exceeds explicit context budget", message.MessageID)
		}
	}
	flush()
	return chunks, nil
}

func leadAnalysisChunker(jctx *LeadJudgeContext) func([]DetectionMessage, string) *LeadJudgeContext {
	rowByID := make(map[string]model.MessageHub, len(jctx.Evidence.Messages))
	for _, row := range jctx.Evidence.Messages {
		rowByID[fmt.Sprintf("hub:%d", row.ID)] = row
	}
	return func(messages []DetectionMessage, id string) *LeadJudgeContext {
		parts := []string{id}
		for _, message := range messages {
			parts = append(parts, message.MessageID, message.Content)
		}
		id += ":" + leadReactHash(parts...)
		chunk := *jctx
		chunk.JudgementID, chunk.Messages = id, append([]DetectionMessage(nil), messages...)
		chunk.Hits, chunk.ReactEvidence, chunk.Conversation = nil, nil, nil
		chunk.GroupRoleCounts = countLeadGroupRoles(chunk.Messages, groupRolesFromConversation(jctx.Conversation))
		view := *jctx.ContextView
		scope := *jctx.Scope
		view.Scope, view.SnapshotID = scope, id
		view.Current, view.Recent, view.OlderSummary = agentcontext.ContextMessage{}, nil, nil
		view.Provenance.Included, view.Provenance.Omitted = nil, nil
		rows := []model.MessageHub{}
		seen := make(map[string]bool)
		for _, message := range messages {
			row := rowByID[message.MessageID]
			view.Recent = append(view.Recent, agentcontext.ContextMessage{MessageID: message.MessageID, Origin: agentcontext.OriginMessageHub,
				HistorySource: agentcontext.HistorySourceMessageHub, Direction: row.Direction, Role: message.Role, SenderID: message.SenderID,
				Content: message.Content, SentAt: row.SentAt, Visibility: message.Visibility, Audience: append([]string(nil), row.AudienceJSON...)})
			view.Provenance.Included = append(view.Provenance.Included, message.MessageID)
			if !seen[message.MessageID] {
				rows = append(rows, row)
				seen[message.MessageID] = true
			}
		}
		if len(view.Recent) > 0 {
			view.Current = view.Recent[len(view.Recent)-1]
			view.Current.MessageID = id
			view.Current.SourceMetadata = map[string]string{"context_role": "chunk_cursor", "source_message_id": messages[len(messages)-1].MessageID}
		}
		chunk.Scope, chunk.ContextView, chunk.Evidence = &view.Scope, &view, newLeadAnalysisEvidence(rows)
		return &chunk
	}
}

func (s *Service) judgeLeadAnalysisChunk(ctx context.Context, config *model.LeadMiningConfig, chunk *LeadJudgeContext, scope *leadHistoryScope, budget LeadAnalysisBudget) (*LeadJudgement, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if leadAnalysisInputBytes(chunk)+budget.ReserveBytes > budget.MaxInputBytes {
		return nil, fmt.Errorf("lead analysis chunk %s exceeds input budget without truncation", chunk.JudgementID)
	}
	if err := validateLeadAnalysisHits(chunk); err != nil {
		return nil, err
	}
	lastID := chunk.Messages[len(chunk.Messages)-1].MessageID
	var current *model.MessageHub
	for i := range chunk.Evidence.Messages {
		if fmt.Sprintf("hub:%d", chunk.Evidence.Messages[i].ID) == lastID {
			current = &chunk.Evidence.Messages[i]
			break
		}
	}
	if chunk.EvidenceScores == nil {
		chunk.EvidenceScores = computeLeadEvidenceScores(chunk.Rule, chunk.Messages, chunk.Hits)
	}
	task, err := buildLeadAnalysisReactTask(ctx, current, chunk, scope)
	if err != nil {
		return nil, err
	}
	if chunk.Conversation != nil {
		task.RuleDescription += "\n【已分析分块的推断摘要】" + chunk.Conversation.Summary
	}
	ctx = withLeadReactTask(ctx, task)
	var result *LeadJudgement
	if rich, ok := s.judge.(interface {
		JudgeWithContext(context.Context, *LeadJudgeContext) (*LeadJudgement, error)
	}); ok {
		result, err = rich.JudgeWithContext(ctx, chunk)
	} else {
		capture := &LeadReactOutcome{}
		if hook := getLeadReactHook(); hook != nil {
			ctx, err = bindLeadReactFrozenHistory(ctx, chunk)
			if err != nil {
				return nil, err
			}
			ctx = withLeadReactOutcomeCapture(ctx, capture)
			chunk.ReactEvidence, chunk.ReactDegraded = hook(ctx, chunk)
			if err := validateLeadAnalysisHits(chunk); err != nil {
				return nil, err
			}
			if capture.Degraded || (capture.Status != "" && capture.Status != leadReactStatusOK) {
				return nil, fmt.Errorf("lead analysis chunk %s ReAct is incomplete or degraded: status=%s reason=%s",
					chunk.JudgementID, capture.Status, capture.Reason)
			}
			if leadAnalysisInputBytes(chunk)+budget.ReserveBytes > budget.MaxInputBytes {
				return nil, fmt.Errorf("lead analysis chunk %s ReAct evidence exceeds input budget", chunk.JudgementID)
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		history := leadJudgeMessagesWithEvidence(chunk)
		history = append([]llm.ChatMessage{{Role: "system", Content: buildLeadJudgeSystemPrompt(chunk)}}, history...)
		result, err = s.judge.Judge(ctx, config, history)
		if result != nil && capture.Status != "" {
			result.ReactOutcome = capture
		}
	}
	if err != nil {
		return nil, fmt.Errorf("lead analysis chunk %s judgement: %w", chunk.JudgementID, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateLeadAnalysisHits(chunk); err != nil {
		return nil, err
	}
	if leadAnalysisInputBytes(chunk)+budget.ReserveBytes > budget.MaxInputBytes {
		return nil, fmt.Errorf("lead analysis chunk %s model evidence exceeds input budget", chunk.JudgementID)
	}
	if result == nil || result.Degraded || result.IntentScore < 0 || result.IntentScore > 100 || strings.TrimSpace(result.Reason) == "" ||
		math.IsNaN(result.Confidence) || math.IsInf(result.Confidence, 0) || result.Confidence < 0 || result.Confidence > 1 ||
		(result.ReactOutcome != nil && (result.ReactOutcome.Degraded || (result.ReactOutcome.Status != "" && result.ReactOutcome.Status != leadReactStatusOK))) {
		return nil, fmt.Errorf("lead analysis chunk %s judgement is incomplete or degraded", chunk.JudgementID)
	}
	result.EvidenceScores = chunk.EvidenceScores
	return result, nil
}

func validateLeadAnalysisHits(jctx *LeadJudgeContext) error {
	// 上游暂时不可用（限流/5xx/网络）在 hit.Payload 里带 retryable 标记：这时不是
	// "证据不完整"，而是"这次没问到"。必须上抛可重试错误，让周期 release 后重来，
	// 而不是把它折成判定失败——后者会让这条消息被判死，且周期立刻重入变成空转。
	for _, hit := range jctx.Hits {
		if retryable, _ := hit.Payload["retryable"].(bool); retryable {
			return errLeadAnalysisUpstreamRetryable
		}
	}
	if !jctx.EvidenceComplete() {
		return fmt.Errorf("frozen lead analysis detection evidence incomplete")
	}
	allowed := make(map[string]bool, len(jctx.Messages))
	for _, message := range jctx.Messages {
		allowed[message.MessageID] = true
	}
	// 任一路降级即拒绝产出可消费判定：降级意味着这一路没有真正拿到结论，
	// 用其余路的命中「凑」出一份判定就是把不完整证据当完整证据用。
	// 要让链路跑通应该修那一路上游（模型/超时），而不是放宽这道闸。
	for _, hit := range jctx.Hits {
		if !hit.Complete || hit.Degraded {
			return fmt.Errorf("frozen lead analysis detection route %s incomplete or degraded", hit.Type)
		}
		for _, id := range hit.EvidenceMessageIDs {
			if !allowed[id] {
				return fmt.Errorf("frozen lead analysis evidence references unauthorized message")
			}
		}
	}
	return nil
}

func validateLeadAnalysisContext(ctx context.Context, jctx *LeadJudgeContext, current *model.MessageHub) error {
	if jctx == nil || jctx.Scope == nil || jctx.ContextView == nil || current == nil || jctx.Evidence == nil || len(jctx.Messages) == 0 ||
		jctx.Rule == nil || !leadAnalysisIdentifier(jctx.JudgementID) || jctx.ContextView.SnapshotID != jctx.JudgementID ||
		len(jctx.ContextView.Provenance.Omitted) != 0 || !reflect.DeepEqual(*jctx.Scope, jctx.ContextView.Scope) {
		return fmt.Errorf("frozen lead analysis context is incomplete")
	}
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: jctx.ChannelAccountID, GroupCode: jctx.GroupCode, AccountID: jctx.AccountID,
		IsGroup: jctx.IsGroup, ConversationID: jctx.Scope.ConversationID, Module: "lead"}
	if identity.IsGroup {
		identity.ConversationID = jctx.Scope.GroupID
	}
	identity.Namespace, _ = current.Extra["account_namespace"].(string)
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || tid != jctx.Scope.TenantID || jctx.Scope.ChannelAccountID != jctx.ChannelAccountID ||
		jctx.Scope.GroupCode != jctx.GroupCode || jctx.Scope.IsGroup != jctx.IsGroup || jctx.GroupID != jctx.Scope.GroupID ||
		(jctx.IsGroup && jctx.Scope.ConversationID != jctx.Scope.GroupID) || jctx.Scope.StablePeerID != current.SenderID ||
		(identity.Namespace != AccountNamespaceChannel && identity.Namespace != AccountNamespacePlatform) {
		return fmt.Errorf("frozen lead analysis scope conflicts with current ownership")
	}
	derived, err := agentcontext.DeriveScopeIdentity(*jctx.Scope)
	if err != nil || derived.ScopeHash != jctx.ContextView.LLMConversation.ScopeHash || derived.LLMConversationID != jctx.ContextView.LLMConversation.ID ||
		jctx.Scope.BusLLMSessionID != derived.FallbackSessionID {
		return fmt.Errorf("frozen lead analysis canonical session is invalid")
	}
	viewByID := make(map[string]agentcontext.ContextMessage, len(jctx.Messages))
	for _, message := range append(append([]agentcontext.ContextMessage(nil), jctx.ContextView.Recent...), jctx.ContextView.Current) {
		if _, exists := viewByID[message.MessageID]; exists {
			return fmt.Errorf("frozen lead analysis contains duplicate context message")
		}
		viewByID[message.MessageID] = message
	}
	rows := make(map[string]model.MessageHub, len(jctx.Evidence.Messages))
	for _, row := range jctx.Evidence.Messages {
		id := fmt.Sprintf("hub:%d", row.ID)
		if _, exists := rows[id]; exists || row.ID == 0 || validateLeadAnalysisRow(row, tid, identity, false) != nil {
			return fmt.Errorf("frozen lead analysis source evidence is invalid")
		}
		rows[id] = row
	}
	if len(rows) != len(jctx.Messages) || len(viewByID) != len(jctx.Messages) {
		return fmt.Errorf("frozen lead analysis context coverage differs from evidence")
	}
	seen := make(map[string]bool, len(jctx.Messages))
	included := make([]string, 0, len(jctx.Messages))
	for _, message := range jctx.Messages {
		view, exists := viewByID[message.MessageID]
		row, rowExists := rows[message.MessageID]
		visibility := agentcontext.Visibility(row.Visibility)
		if visibility == agentcontext.VisibilityPrivate {
			visibility = agentcontext.VisibilityMember
		}
		role := "user"
		if row.Direction == "outbound" {
			role = "assistant"
		}
		if !exists || !rowExists || seen[message.MessageID] || view.Content != message.Content || view.SenderID != message.SenderID || view.Role != message.Role ||
			message.SenderID != row.SenderID || view.Origin != agentcontext.OriginMessageHub || view.HistorySource != agentcontext.HistorySourceMessageHub ||
			view.Visibility != visibility || message.Visibility != visibility || view.Direction != row.Direction || view.Role != role ||
			!view.SentAt.Equal(row.SentAt) || message.SentAt != row.SentAt.Unix() || view.SenderName != "" || message.SenderName != "" ||
			!reflect.DeepEqual(view.Audience, append([]string(nil), row.AudienceJSON...)) {
			return fmt.Errorf("frozen lead analysis messages differ from shared context")
		}
		metadata := map[string]string{"account_namespace": identity.Namespace, "account_id": identity.AccountID,
			"canonical_account_id": strconv.FormatUint(uint64(identity.CanonicalAccountID), 10), "source_message_id": row.MsgID}
		if !reflect.DeepEqual(view.SourceMetadata, metadata) {
			return fmt.Errorf("frozen lead analysis message provenance differs from source evidence")
		}
		var payload leadAnalysisMessagePayload
		groupName, _ := row.Extra["group_name"].(string)
		if err := json.Unmarshal([]byte(message.Content), &payload); err != nil || payload.MessageID != message.MessageID || payload.Text != row.Content ||
			payload.SentAt != row.SentAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00") ||
			payload.SourceMessageID != row.MsgID || payload.SenderID != row.SenderID || payload.Direction != row.Direction ||
			payload.LowTrustMetadata["nickname"] != row.SenderName || payload.LowTrustMetadata["group_name"] != groupName {
			return fmt.Errorf("frozen lead analysis payload differs from source evidence")
		}
		seen[message.MessageID] = true
		included = append(included, message.MessageID)
	}
	if !reflect.DeepEqual(jctx.ContextView.Provenance.Included, included) {
		return fmt.Errorf("frozen lead analysis provenance does not cover every source message")
	}
	row, exists := rows[fmt.Sprintf("hub:%d", current.ID)]
	if !exists || !reflect.DeepEqual(row, *current) || jctx.ContextView.Current.MessageID != fmt.Sprintf("hub:%d", current.ID) {
		return fmt.Errorf("frozen lead analysis current message differs from source evidence")
	}
	return nil
}

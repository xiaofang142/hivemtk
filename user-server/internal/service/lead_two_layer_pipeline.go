package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
)

func (s *Service) judgeLeadAnalysisContextTwoLayer(ctx context.Context, config *model.LeadMiningConfig, jctx *LeadJudgeContext, current *model.MessageHub, budget LeadAnalysisBudget) (*LeadJudgement, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.judge == nil || config == nil || jctx == nil || current == nil {
		return nil, fmt.Errorf("frozen lead analysis dependencies unavailable")
	}
	if err := validateLeadAnalysisContext(ctx, jctx, current); err != nil {
		return nil, err
	}
	budget, err := budget.normalized()
	if err != nil {
		return nil, err
	}
	chunks, err := splitLeadAnalysisContext(jctx, budget)
	if err != nil {
		return nil, err
	}
	scope, _ := ctx.Value(leadHistoryScopeKey{}).(*leadHistoryScope)
	nodes := make([]leadAnalysisNode, 0, len(chunks))
	coverage := make([]leadAnalysisCoverage, 0, len(chunks))
	allHits := []model.LeadMiningHit{}
	allReactEvidence := []string{}
	usedTokens := 0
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
		judgement, hits, reactEvidence, err := s.judgeLeadAnalysisChunkTwoLayer(ctx, chunk, scope, budget)
		if err != nil {
			return nil, err
		}
		if judgement == nil {
			return nil, fmt.Errorf("lead analysis chunk %s has no judgement", chunk.JudgementID)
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
			LastMessageID: chunk.Messages[len(chunk.Messages)-1].MessageID, lastMessage: chunk.Messages[len(chunk.Messages)-1],
			Judgement: judgement, context: chunk})
		allHits = append(allHits, hits...)
		allReactEvidence = append(allReactEvidence, reactEvidence...)
	}
	for level := 0; len(nodes) > 1; level++ {
		next := make([]leadAnalysisNode, 0, (len(nodes)+1)/2)
		for i := 0; i < len(nodes); i += 2 {
			if i+1 == len(nodes) {
				next = append(next, nodes[i])
				continue
			}
			pair := nodes[i : i+2]
			merged := MergeLeadJudgements([]*LeadJudgement{pair[0].Judgement, pair[1].Judgement}, []string{pair[0].ID, pair[1].ID})
			if merged == nil {
				return nil, fmt.Errorf("frozen lead analysis merge has no child judgement")
			}
			next = append(next, leadAnalysisNode{ID: fmt.Sprintf("%s:merge:%d:%d", jctx.JudgementID, level, i/2),
				CoverageCount: pair[0].CoverageCount + pair[1].CoverageCount, Digest: leadReactHash(pair[0].Digest, pair[1].Digest),
				LastMessageID: pair[1].LastMessageID, lastMessage: pair[1].lastMessage, Judgement: merged, context: pair[1].context})
		}
		nodes = next
	}
	if len(nodes) != 1 {
		return nil, fmt.Errorf("frozen lead analysis has no complete chunk coverage")
	}
	manifest, err := json.Marshal(coverage)
	if err != nil {
		return nil, err
	}
	jctx.Hits = allHits
	jctx.ReactEvidence = append(allReactEvidence, "frozen_chunk_coverage="+string(manifest))
	jctx.ReactDegraded, jctx.DetectionFailed, jctx.GroupAggregateFailed = false, false, false
	root := nodes[0].Judgement
	if root.IsLead && s.summaryGenerator != nil && leadAnalysisInputBytes(jctx)+budget.ReserveBytes <= budget.MaxInputBytes {
		summary, summaryErr := s.summaryGenerator.Summarize(ctx, jctx, root)
		if summaryErr == nil && summary != nil {
			if trimmed := strings.TrimSpace(summary.Summary); trimmed != "" {
				root.Summary = trimmed
			}
			root.MatchedKeywords = dedupeLeadNotifyWords(append(root.MatchedKeywords, summary.Keywords...))
		}
	}
	return root, nil
}

func (s *Service) judgeLeadAnalysisChunkTwoLayer(ctx context.Context, chunk *LeadJudgeContext, scope *leadHistoryScope, budget LeadAnalysisBudget) (*LeadJudgement, []model.LeadMiningHit, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	recall := RecallLeadMessages(chunk.Rule, chunk.Messages)
	hits := append([]model.LeadMiningHit(nil), recall.Hits...)
	hits = append(hits, leadVerdictHit(recall))
	chunk.Hits = hits
	if err := validateLeadAnalysisHits(chunk); err != nil {
		return nil, nil, nil, err
	}
	fallback := false
	if !recall.Matched {
		if !LeadRecallFallbackEligible(chunk.Rule, chunk.Messages) {
			return leadNonLeadJudgement("L1 未召回且未触发兜底"), hits, nil, nil
		}
		fallback = true
	}
	if leadVerdictPromptBytes(chunk, recall)+budget.ReserveBytes > budget.MaxInputBytes {
		return nil, nil, nil, fmt.Errorf("lead analysis chunk %s verdict input exceeds budget", chunk.JudgementID)
	}
	reactEvidence := []string{}
	if scope != nil {
		if hook := getLeadReactHook(); hook != nil {
			lastID := chunk.Messages[len(chunk.Messages)-1].MessageID
			var current *model.MessageHub
			for i := range chunk.Evidence.Messages {
				if fmt.Sprintf("hub:%d", chunk.Evidence.Messages[i].ID) == lastID {
					current = &chunk.Evidence.Messages[i]
					break
				}
			}
			task, err := buildLeadAnalysisReactTask(ctx, current, chunk, scope)
			if err != nil {
				return nil, nil, nil, err
			}
			reactCtx := withLeadReactTask(ctx, task)
			capture := &LeadReactOutcome{}
			reactCtx = withLeadReactOutcomeCapture(reactCtx, capture)
			chunk.ReactEvidence, chunk.ReactDegraded = hook(reactCtx, chunk)
			reactEvidence = append(reactEvidence, chunk.ReactEvidence...)
			if chunk.ReactDegraded || capture.Degraded || (capture.Status != "" && capture.Status != leadReactStatusOK) {
				return nil, nil, nil, fmt.Errorf("lead analysis chunk %s ReAct is incomplete or degraded", chunk.JudgementID)
			}
		}
	}
	judge, ok := s.judge.(LeadVerdictJudge)
	if !ok {
		return nil, nil, nil, fmt.Errorf("two-layer verdict judge unavailable")
	}
	verdict, err := judge.JudgeVerdict(ctx, chunk, recall)
	if err != nil {
		if isRetryableUpstreamError(err) {
			return nil, nil, nil, errLeadAnalysisUpstreamRetryable
		}
		return leadCandidateFallbackJudgement(recall, err), hits, reactEvidence, nil
	}
	if verdict == nil {
		return leadCandidateFallbackJudgement(recall, fmt.Errorf("verdict is empty")), hits, reactEvidence, nil
	}
	allowed := make(map[string]bool, len(chunk.Messages))
	for _, message := range chunk.Messages {
		allowed[message.MessageID] = true
	}
	normalized := normalizeLeadVerdict(*verdict, allowed)
	score := DefaultLeadScoreRubric().Score(normalized)
	judgement := LeadJudgementFromVerdict(normalized, score, recall)
	judgement.RecallFallback = fallback
	if fallback {
		judgement.Reason += " recall_fallback=true"
		judgement.MatchedKeywords = leadFallbackMatchedKeywords(judgement, chunk.Messages)
	}
	return judgement, hits, reactEvidence, nil
}

// leadFallbackMatchedKeywords 给兜底召回补出可核对的命中词。
//
// 兜底召回没有 L1 词表命中，recall.Evidence 为空，判定结果里只剩 LLM 给出的意图类型；
// 若直接落库，线索列表的「线索关键词」列恒为空，跟进人无法核对「凭什么判定」。
// 这里优先取证据消息里真实出现的信号词，取不到时退回意图类型标签，两者都代表
// 判定依据本身，不做任何推断性补充。
func leadFallbackMatchedKeywords(judgement *LeadJudgement, messages []DetectionMessage) []string {
	if judgement == nil || !judgement.IsLead {
		return judgement.MatchedKeywords
	}
	words := append([]string(nil), judgement.MatchedKeywords...)
	for _, message := range messages {
		if message.Role == "assistant" || message.Role == "self" {
			continue
		}
		text := strings.ToLower(leadEvidenceMessageText(message))
		for _, marker := range leadRecallFallbackIntentMarkers {
			if strings.Contains(text, marker) {
				words = append(words, marker)
			}
		}
	}
	if label := leadIntentTypeLabel(judgement.IntentType); label != "" {
		words = append(words, label)
	}
	return dedupeLeadNotifyWords(words)
}

func leadNonLeadJudgement(reason string) *LeadJudgement {
	return &LeadJudgement{IsLead: false, IntentScore: 0, IntentType: leadIntentTypeIrrelevant, Urgency: leadUrgencyNone,
		Summary: "未构成线索", Reason: reason, ScoreRubricVersion: leadTwoLayerRubricVersion, Confidence: 0.3}
}

func leadCandidateFallbackJudgement(recall LeadRecallResult, cause error) *LeadJudgement {
	summary := "L2 判定不可用，保留候选待人工复核"
	if len(recall.Evidence) > 0 {
		terms := make([]string, 0, len(recall.Evidence))
		for _, evidence := range recall.Evidence {
			for _, term := range []string{evidence.Keyword, evidence.Term} {
				if term = strings.TrimSpace(term); term != "" {
					terms = append(terms, term)
				}
			}
		}
		if terms = dedupeLeadNotifyWords(terms); len(terms) > 0 {
			summary = "召回命中（" + strings.Join(terms, "、") + "）但 L2 判定不可用，保留候选待人工复核"
		}
	}
	return &LeadJudgement{IsLead: true, IntentScore: leadCandidateFallbackScore, IntentType: leadIntentTypeOther,
		Urgency: leadUrgencyNone, LeadRole: "unknown", ClueType: "待分类", Summary: summary,
		MissingInfo: []string{leadMissingInfoL2Unavailable}, ScoreRubricVersion: leadTwoLayerRubricVersion,
		RecallFallback: true, Confidence: 0.3, Reason: "L2 判定失败，按候选兜底: " + cause.Error()}
}

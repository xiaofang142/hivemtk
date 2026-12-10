package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"hivemtk-user/internal/model"
)

type LeadEvidenceScores struct {
	Fit     int      `json:"fit"`
	Intent  int      `json:"intent"`
	Urgency int      `json:"urgency"`
	Sources []string `json:"sources"`
}

var leadUrgencyTerms = []string{"交期", "今天", "尽快", "急", "合同", "下单", "现货", "报价", "多少钱", "预算", "马上"}

func computeLeadEvidenceScores(rule *model.LeadMiningRule, messages []DetectionMessage, hits []model.LeadMiningHit) *LeadEvidenceScores {
	scores := &LeadEvidenceScores{}
	configured := 0
	if rule != nil {
		configured = len(normalizeLeadKeywords([]string(rule.Keywords))) + len(normalizeLeadKeywords([]string(rule.SemanticKeywords)))
	}
	keywordMatches, semanticMatches, llmScore := 0, 0, -1
	for _, hit := range hits {
		switch hit.Type {
		case "keyword":
			count := leadHitMatchCount(hit)
			keywordMatches = max(keywordMatches, count)
			scores.Sources = append(scores.Sources, fmt.Sprintf("keyword:matches=%d", count))
		case "semantic":
			count := leadHitMatchCount(hit)
			semanticMatches = max(semanticMatches, count)
			scores.Sources = append(scores.Sources, fmt.Sprintf("semantic:matches=%d", count))
		case "llm":
			if score, ok := leadHitInt(hit.Payload["score"]); ok {
				llmScore = score
				scores.Sources = append(scores.Sources, fmt.Sprintf("llm:score=%d", score))
			}
		}
	}
	axes := ClassifyLeadSemanticAxes(messages)
	intentAxes := make([]string, 0, len(axes.Intent))
	for value := range axes.Intent {
		if value != "unknown" {
			intentAxes = append(intentAxes, value)
		}
	}
	sort.Strings(intentAxes)
	if len(intentAxes) > 0 {
		scores.Sources = append(scores.Sources, "axes:intent="+strings.Join(intentAxes, ","))
	}

	scores.Fit = 50
	if configured > 0 {
		scores.Fit = 40 + 60*min(keywordMatches+semanticMatches, configured)/configured
	}
	if len(intentAxes) > 0 {
		scores.Fit += 10
	}
	scores.Fit = min(100, scores.Fit)

	axisWeight := 0
	for _, value := range intentAxes {
		switch value {
		case "demand":
			axisWeight += 30
		case "supply":
			axisWeight += 20
		case "broker":
			axisWeight += 15
		}
	}
	scores.Intent = min(100, 20*(keywordMatches+semanticMatches)+axisWeight)
	if llmScore >= 0 {
		scores.Intent = max(scores.Intent, min(100, llmScore))
	}

	seenTerms := map[string]bool{}
	for _, message := range messages {
		text := leadEvidenceMessageText(message)
		for _, term := range leadUrgencyTerms {
			if strings.Contains(text, term) {
				seenTerms[term] = true
			}
		}
	}
	urgencyTerms := make([]string, 0, len(seenTerms))
	for term := range seenTerms {
		urgencyTerms = append(urgencyTerms, term)
	}
	sort.Strings(urgencyTerms)
	scores.Urgency = min(100, 15*len(urgencyTerms))
	if len(urgencyTerms) > 0 {
		scores.Sources = append(scores.Sources, "urgency:terms="+strings.Join(urgencyTerms, ","))
	}
	scores.Sources = mergeTags(scores.Sources, nil)
	return scores
}

func (s *LeadEvidenceScores) PromptBlock() string {
	if s == nil {
		return ""
	}
	return fmt.Sprintf("【证据子分】fit=%d intent=%d urgency=%d 来源=%s\n子分为确定性证据折算，仅作辅助；与原文证据冲突时以原文为准，并在 reason 说明。\n",
		s.Fit, s.Intent, s.Urgency, strings.Join(s.Sources, "; "))
}

func mergeLeadEvidenceScores(left, right *LeadEvidenceScores) *LeadEvidenceScores {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	return &LeadEvidenceScores{Fit: max(left.Fit, right.Fit), Intent: max(left.Intent, right.Intent),
		Urgency: max(left.Urgency, right.Urgency), Sources: mergeTags(left.Sources, right.Sources)}
}

func leadHitMatchCount(hit model.LeadMiningHit) int {
	if count, ok := leadHitInt(hit.Payload["match_count"]); ok {
		return max(0, count)
	}
	return 0
}

func leadHitInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		number, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(number), true
	default:
		return 0, false
	}
}

func leadEvidenceMessageText(message DetectionMessage) string {
	var payload leadAnalysisMessagePayload
	if err := json.Unmarshal([]byte(message.Content), &payload); err == nil && payload.Text != "" {
		return payload.Text
	}
	return message.Content
}

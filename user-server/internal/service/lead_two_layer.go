package service

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
)

const leadTwoLayerRubricVersion = "lead-rubric-v2"

const (
	leadIntentTypeInquiry     = "询价"
	leadIntentTypeAppointment = "预约"
	leadIntentTypeContact     = "要联系方式"
	leadIntentTypeDeal        = "成交"
	leadIntentTypePurchase    = "采购"
	leadIntentTypeSupply      = "供货"
	leadIntentTypeCooperate   = "合作"
	leadIntentTypeConsult     = "咨询"
	leadIntentTypeIrrelevant  = "无关"
	leadIntentTypeOther       = "其他"
)

const (
	leadUrgencyHigh   = "high"
	leadUrgencyMedium = "medium"
	leadUrgencyLow    = "low"
	leadUrgencyNone   = "none"
)

const (
	leadMissingInfoEvidence      = "evidence"
	leadMissingInfoL2Unavailable = "l2_unavailable"
)

const leadCandidateFallbackScore = 40

type LeadVerdict struct {
	IsLead         bool     `json:"is_lead"`
	IntentType     string   `json:"intent_type"`
	Urgency        string   `json:"urgency"`
	Summary        string   `json:"summary"`
	EvidenceMsgIDs []string `json:"evidence_msg_ids"`
	MissingInfo    []string `json:"missing_info"`
}

type LeadScore struct {
	Value         int      `json:"value"`
	RubricVersion string   `json:"rubric_version"`
	Factors       []string `json:"factors"`
}

type LeadScoreRubric struct {
	Version            string         `json:"version"`
	IntentBase         map[string]int `json:"intent_base"`
	UrgencyBonus       map[string]int `json:"urgency_bonus"`
	NonLeadCap         int            `json:"non_lead_cap"`
	MissingEvidenceCap int            `json:"missing_evidence_cap"`
}

func DefaultLeadScoreRubric() LeadScoreRubric {
	return LeadScoreRubric{
		Version: leadTwoLayerRubricVersion,
		IntentBase: map[string]int{
			leadIntentTypeDeal:        90,
			leadIntentTypeContact:     85,
			leadIntentTypeInquiry:     80,
			leadIntentTypeAppointment: 75,
			leadIntentTypePurchase:    70,
			leadIntentTypeSupply:      65,
			leadIntentTypeCooperate:   60,
			leadIntentTypeConsult:     55,
			leadIntentTypeOther:       45,
			leadIntentTypeIrrelevant:  10,
		},
		UrgencyBonus:       map[string]int{leadUrgencyHigh: 10, leadUrgencyMedium: 5, leadUrgencyLow: 0, leadUrgencyNone: 0},
		NonLeadCap:         39,
		MissingEvidenceCap: 55,
	}
}

func (r LeadScoreRubric) Score(verdict LeadVerdict) LeadScore {
	intent := normalizeLeadVerdictIntentType(verdict.IntentType)
	urgency := normalizeLeadVerdictUrgency(verdict.Urgency)
	base, knownIntent := r.IntentBase[intent]
	if !knownIntent {
		intent, base = leadIntentTypeOther, r.IntentBase[leadIntentTypeOther]
	}
	score := base
	factors := []string{"intent_type=" + intent + " base=" + strconv.Itoa(base)}
	if verdict.IsLead {
		bonus := r.UrgencyBonus[urgency]
		score += bonus
		factors = append(factors, "urgency="+urgency+" bonus="+strconv.Itoa(bonus))
		if len(verdict.EvidenceMsgIDs) == 0 && r.MissingEvidenceCap < score {
			score = r.MissingEvidenceCap
			factors = append(factors, "missing_evidence cap="+strconv.Itoa(r.MissingEvidenceCap))
		}
	} else if score > r.NonLeadCap {
		score = r.NonLeadCap
		factors = append(factors, "non_lead cap="+strconv.Itoa(r.NonLeadCap))
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	factors = append(factors, "final="+strconv.Itoa(score))
	return LeadScore{Value: score, RubricVersion: r.Version, Factors: factors}
}

type LeadRecallEvidence struct {
	Route     string `json:"route"`
	Keyword   string `json:"keyword,omitempty"`
	Term      string `json:"term,omitempty"`
	MessageID string `json:"message_id"`
	Snippet   string `json:"snippet,omitempty"`
}

type LeadRecallResult struct {
	Matched         bool                  `json:"matched"`
	KeywordMatched  bool                  `json:"keyword_matched"`
	SemanticMatched bool                  `json:"semantic_matched"`
	Evidence        []LeadRecallEvidence  `json:"evidence"`
	Hits            []model.LeadMiningHit `json:"-"`
}

func RecallLeadMessages(rule *model.LeadMiningRule, messages []DetectionMessage) LeadRecallResult {
	result := LeadRecallResult{}
	in := DetectionInput{Rule: rule, Messages: messages}
	for _, detection := range []DetectionHit{
		NewLeadKeywordDetector().Detect(in),
		NewLeadSemanticDetector().Detect(in),
	} {
		hit := leadMiningHitFromDetection(detection)
		result.Hits = append(result.Hits, hit)
		route := strings.TrimSpace(hit.Type)
		matched, _ := hit.Payload["matched"].([]map[string]any)
		if len(hit.EvidenceMessageIDs) > 0 {
			switch route {
			case "keyword":
				result.KeywordMatched = true
			case "semantic":
				result.SemanticMatched = true
			}
		}
		for _, entry := range matched {
			evidence := LeadRecallEvidence{Route: route}
			evidence.Keyword, _ = entry["keyword"].(string)
			evidence.Term, _ = entry["term"].(string)
			evidence.MessageID, _ = entry["message_id"].(string)
			evidence.Snippet, _ = entry["snippet"].(string)
			if evidence.MessageID == "" {
				continue
			}
			result.Evidence = append(result.Evidence, evidence)
		}
	}
	result.Matched = result.KeywordMatched || result.SemanticMatched
	return result
}

func leadMiningHitFromDetection(hit DetectionHit) model.LeadMiningHit {
	payload := hit.Payload
	if payload == nil {
		payload = model.JSONPayload{}
	}
	return model.LeadMiningHit{Type: hit.Type, Payload: payload, EvidenceMessageIDs: hit.EvidenceMessageIDs,
		Complete: hit.Complete, Degraded: hit.Degraded, Reason: hit.Reason}
}

var leadRecallFallbackMarkers = []string{"?", "？", "吗", "多少钱", "怎么", "如何", "可以", "有没有", "能否", "是否"}

var leadRecallFallbackIntentMarkers = []string{
	"报名", "预约", "约个", "约时间", "面谈", "到店",
	"想买", "想找", "求购", "购买", "团购", "订购", "下单", "批发", "加盟", "代理",
	"找货源", "找厂家", "找供应商", "找渠道",
	"咨询", "报价", "询价", "预算", "价格",
	"微信", "vx", "v信", "加我", "qq", "电话", "手机号", "联系方式",
}

var (
	leadRecallContactPattern = regexp.MustCompile(`(?i)(1[3-9][0-9]{9}|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}|[0-9]{3,4}-[0-9]{7,8})`)
	leadRecallPricePattern   = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?\s*(元|块|万|千|w|k|¥|￥|\$|美元|人民币)|(预算|报价|价格)\s*[:：]?\s*[0-9]+)`)
)

func leadRecallFallbackSignal(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range leadRecallFallbackMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	for _, marker := range leadRecallFallbackIntentMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return leadRecallContactPattern.MatchString(text) || leadRecallPricePattern.MatchString(text)
}

func LeadRecallFallbackEligible(rule *model.LeadMiningRule, messages []DetectionMessage) bool {
	if !leadRecallFallbackEnabled() {
		return false
	}
	if rule == nil {
		return false
	}
	if len(normalizeLeadKeywords([]string(rule.Keywords))) == 0 && len(normalizeLeadKeywords([]string(rule.SemanticKeywords))) == 0 {
		return true
	}
	for _, message := range messages {
		if message.Role == "assistant" || message.Role == "self" {
			continue
		}
		if leadRecallFallbackSignal(leadEvidenceMessageText(message)) {
			return true
		}
	}
	return false
}

func leadRecallFallbackEnabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("LEAD_RECALL_FALLBACK")))
	return value != "0" && value != "false" && value != "off" && value != "no"
}

func leadTwoLayerPipelineEnabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("LEAD_TWO_LAYER_PIPELINE")))
	return value != "0" && value != "false" && value != "off" && value != "no"
}

func leadContextWindowRounds() int {
	rounds := 12
	if value := strings.TrimSpace(os.Getenv("LEAD_CONTEXT_WINDOW_ROUNDS")); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			rounds = parsed
		}
	}
	if rounds < 1 {
		rounds = 1
	}
	if rounds > 50 {
		rounds = 50
	}
	return rounds
}

func normalizeLeadVerdict(verdict LeadVerdict, allowed map[string]bool) LeadVerdict {
	out := LeadVerdict{
		IsLead:     verdict.IsLead,
		IntentType: normalizeLeadVerdictIntentType(verdict.IntentType),
		Urgency:    normalizeLeadVerdictUrgency(verdict.Urgency),
		Summary:    strings.TrimSpace(verdict.Summary),
	}
	if !out.IsLead {
		out.Urgency = leadUrgencyNone
	}
	seenEvidence := map[string]bool{}
	for _, id := range verdict.EvidenceMsgIDs {
		id = strings.TrimSpace(id)
		if id == "" || seenEvidence[id] || (allowed != nil && !allowed[id]) {
			continue
		}
		seenEvidence[id] = true
		out.EvidenceMsgIDs = append(out.EvidenceMsgIDs, id)
	}
	seenMissing := map[string]bool{}
	for _, item := range verdict.MissingInfo {
		item = strings.TrimSpace(item)
		if item == "" || seenMissing[item] {
			continue
		}
		seenMissing[item] = true
		out.MissingInfo = append(out.MissingInfo, item)
	}
	if out.Summary == "" {
		if out.IsLead {
			out.Summary = "线索（模型未给出摘要）"
		} else {
			out.Summary = "未构成线索"
		}
	}
	return out
}

func normalizeLeadVerdictIntentType(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "询价", "问价", "报价", "价格", "多少钱", "inquiry", "price":
		return leadIntentTypeInquiry
	case "预约", "预约到店", "约时间", "appointment", "booking":
		return leadIntentTypeAppointment
	case "要联系方式", "联系方式", "要微信", "加微信", "留电话", "contact":
		return leadIntentTypeContact
	case "成交", "下单", "已购买", "deal", "order":
		return leadIntentTypeDeal
	case "采购", "需求", "求购", "购买", "purchase", "demand":
		return leadIntentTypePurchase
	case "供货", "供应", "货源", "supply":
		return leadIntentTypeSupply
	case "合作", "代理", "渠道", "cooperation", "partner":
		return leadIntentTypeCooperate
	case "咨询", "了解", "询问", "consult", "question":
		return leadIntentTypeConsult
	case "无关", "闲聊", "irrelevant", "none", "spam":
		return leadIntentTypeIrrelevant
	case "其他", "other", "unknown", "":
		return leadIntentTypeOther
	default:
		return leadIntentTypeOther
	}
}

func leadIntentTypeLabel(intentType string) string {
	switch strings.ToLower(strings.TrimSpace(intentType)) {
	case leadIntentTypeInquiry:
		return "询价"
	case leadIntentTypeAppointment:
		return "预约"
	case leadIntentTypeContact:
		return "要联系方式"
	case leadIntentTypeDeal:
		return "成交"
	case leadIntentTypePurchase:
		return "采购"
	case leadIntentTypeSupply:
		return "找货源"
	case leadIntentTypeCooperate:
		return "谈合作"
	case leadIntentTypeConsult:
		return "咨询"
	}
	return ""
}

func normalizeLeadVerdictUrgency(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "high", "urgent", "紧急", "高":
		return leadUrgencyHigh
	case "medium", "normal", "中":
		return leadUrgencyMedium
	case "low", "低":
		return leadUrgencyLow
	case "none", "无", "":
		return leadUrgencyNone
	default:
		return leadUrgencyNone
	}
}

func leadUrgencyRank(value string) int {
	switch normalizeLeadVerdictUrgency(value) {
	case leadUrgencyHigh:
		return 3
	case leadUrgencyMedium:
		return 2
	case leadUrgencyLow:
		return 1
	default:
		return 0
	}
}

func leadRoleForIntentType(intentType string) string {
	switch normalizeLeadVerdictIntentType(intentType) {
	case leadIntentTypeInquiry, leadIntentTypeAppointment, leadIntentTypeContact, leadIntentTypeDeal, leadIntentTypePurchase:
		return "demand"
	case leadIntentTypeSupply:
		return "supply"
	case leadIntentTypeCooperate, leadIntentTypeConsult:
		return "resource"
	default:
		return "unknown"
	}
}

func LeadJudgementFromVerdict(verdict LeadVerdict, score LeadScore, recall LeadRecallResult) *LeadJudgement {
	missingInfo := append([]string(nil), verdict.MissingInfo...)
	if verdict.IsLead && len(verdict.EvidenceMsgIDs) == 0 {
		missingInfo = append(missingInfo, leadMissingInfoEvidence)
	}
	judgement := &LeadJudgement{
		IsLead:             verdict.IsLead,
		IntentScore:        score.Value,
		IntentType:         verdict.IntentType,
		Urgency:            verdict.Urgency,
		Summary:            verdict.Summary,
		MissingInfo:        dedupeLeadNotifyWords(missingInfo),
		EvidenceMsgIDs:     append(model.JSONStrings(nil), verdict.EvidenceMsgIDs...),
		ScoreRubricVersion: score.RubricVersion,
		Confidence:         leadVerdictConfidence(verdict, score.Value),
	}
	judgement.LeadRole = leadRoleForIntentType(verdict.IntentType)
	if verdict.IsLead {
		judgement.ClueType = inferLeadClueType(judgement.LeadRole, judgement.IntentScore)
	}
	judgement.RecallEvidence = append([]LeadRecallEvidence(nil), recall.Evidence...)
	for _, evidence := range recall.Evidence {
		for _, term := range []string{evidence.Keyword, evidence.Term} {
			if term = strings.TrimSpace(term); term != "" {
				judgement.MatchedKeywords = append(judgement.MatchedKeywords, term)
			}
		}
	}
	judgement.MatchedKeywords = dedupeLeadNotifyWords(judgement.MatchedKeywords)
	judgement.FollowupSuggestion = leadFollowupForMissingInfo(verdict.MissingInfo)
	judgement.Reason = leadVerdictReason(verdict, score)
	return judgement
}

func leadVerdictReason(verdict LeadVerdict, score LeadScore) string {
	parts := []string{
		"L2判定 is_lead=" + strconv.FormatBool(verdict.IsLead),
		"intent_type=" + verdict.IntentType,
		"urgency=" + verdict.Urgency,
		"rubric=" + score.RubricVersion,
		"score=" + strconv.Itoa(score.Value),
	}
	if len(score.Factors) > 0 {
		parts = append(parts, "factors=["+strings.Join(score.Factors, "; ")+"]")
	}
	if len(verdict.MissingInfo) > 0 {
		parts = append(parts, "missing_info=["+strings.Join(verdict.MissingInfo, ",")+"]")
	}
	if len(verdict.EvidenceMsgIDs) > 0 {
		parts = append(parts, "evidence=["+strings.Join(verdict.EvidenceMsgIDs, ",")+"]")
	}
	return strings.Join(parts, " ")
}

func leadVerdictConfidence(verdict LeadVerdict, score int) float64 {
	confidence := 0.3 + float64(score)/200
	if !verdict.IsLead {
		confidence = 0.3
	}
	if confidence < 0 {
		return 0
	}
	if confidence > 1 {
		return 1
	}
	return confidence
}

func leadFollowupForMissingInfo(missing []string) string {
	items := make([]string, 0, len(missing))
	for _, item := range missing {
		if item = strings.TrimSpace(item); item != "" && item != leadMissingInfoEvidence && item != leadMissingInfoL2Unavailable {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return ""
	}
	return "建议补充确认：" + strings.Join(items, "、")
}

func MergeLeadJudgements(children []*LeadJudgement, nodeIDs []string) *LeadJudgement {
	kept := make([]*LeadJudgement, 0, len(children))
	keptIDs := make([]string, 0, len(children))
	for i, child := range children {
		if child == nil {
			continue
		}
		kept = append(kept, child)
		if i < len(nodeIDs) {
			keptIDs = append(keptIDs, nodeIDs[i])
		}
	}
	if len(kept) == 0 {
		return nil
	}
	best := kept[0]
	for _, child := range kept[1:] {
		if child.IntentScore > best.IntentScore || (child.IntentScore == best.IntentScore && child.IsLead && !best.IsLead) {
			best = child
		}
	}
	merged := &LeadJudgement{
		IsLead:             best.IsLead,
		IntentScore:        best.IntentScore,
		IntentType:         best.IntentType,
		Urgency:            best.Urgency,
		LeadRole:           best.LeadRole,
		ClueType:           best.ClueType,
		Summary:            best.Summary,
		FollowupSuggestion: best.FollowupSuggestion,
		Confidence:         best.Confidence,
		ScoreRubricVersion: best.ScoreRubricVersion,
	}
	versions := map[string]bool{}
	for _, child := range kept {
		merged.IsLead = merged.IsLead || child.IsLead
		if child.IntentScore > merged.IntentScore {
			merged.IntentScore = child.IntentScore
		}
		if leadUrgencyRank(child.Urgency) > leadUrgencyRank(merged.Urgency) {
			merged.Urgency = child.Urgency
		}
		if child.Confidence > merged.Confidence {
			merged.Confidence = child.Confidence
		}
		merged.EvidenceMsgIDs = append(merged.EvidenceMsgIDs, child.EvidenceMsgIDs...)
		merged.MissingInfo = append(merged.MissingInfo, child.MissingInfo...)
		merged.MatchedKeywords = append(merged.MatchedKeywords, child.MatchedKeywords...)
		merged.RecallEvidence = append(merged.RecallEvidence, child.RecallEvidence...)
		merged.RecallFallback = merged.RecallFallback || child.RecallFallback
		merged.Degraded = merged.Degraded || child.Degraded
		if child.ScoreRubricVersion != "" {
			versions[child.ScoreRubricVersion] = true
		}
	}
	merged.EvidenceMsgIDs = dedupeJSONStrings(merged.EvidenceMsgIDs)
	merged.MissingInfo = dedupeStrings(merged.MissingInfo)
	merged.MatchedKeywords = dedupeLeadNotifyWords(merged.MatchedKeywords)
	merged.RecallEvidence = dedupeLeadRecallEvidence(merged.RecallEvidence)
	if len(versions) > 1 {
		merged.ScoreRubricVersion = merged.ScoreRubricVersion + "+mixed"
	}
	merged.Reason = "确定性归并 ids=[" + strings.Join(keptIDs, ",") + "] max_score=" + strconv.Itoa(merged.IntentScore) +
		" rubric=" + merged.ScoreRubricVersion
	return merged
}

func dedupeJSONStrings(in model.JSONStrings) model.JSONStrings {
	seen := map[string]bool{}
	out := make(model.JSONStrings, 0, len(in))
	for _, value := range in {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, value := range in {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func dedupeLeadRecallEvidence(in []LeadRecallEvidence) []LeadRecallEvidence {
	seen := map[string]bool{}
	out := make([]LeadRecallEvidence, 0, len(in))
	for _, evidence := range in {
		key := evidence.Route + "|" + evidence.MessageID + "|" + evidence.Keyword + "|" + evidence.Term
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, evidence)
	}
	return out
}

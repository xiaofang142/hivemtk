package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
)

const leadLLMDetectDefaultTimeout = 20 * time.Second

type leadLLMDetectResult struct {
	IsLead             bool     `json:"is_lead"`
	Score              int      `json:"score"`
	Role               string   `json:"role"`
	Reasons            []string `json:"reasons"`
	EvidenceMessageIDs []string `json:"evidence_message_ids"`
}

type LeadLLMDetector struct{}

func NewLeadLLMDetector() *LeadLLMDetector { return &LeadLLMDetector{} }

func (d *LeadLLMDetector) Detect(ctx context.Context, in DetectionInput) DetectionHit {
	timeout := leadLLMDetectTimeout()
	detectCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	allowedIDs := make(map[string]struct{}, len(in.Messages))
	allIDs := make(model.JSONStrings, 0, len(in.Messages))
	for _, m := range in.Messages {
		if m.MessageID != "" {
			allowedIDs[m.MessageID] = struct{}{}
			allIDs = append(allIDs, m.MessageID)
		}
	}
	hit := DetectionHit{
		Type:     "llm",
		Complete: true,
		Payload:  model.JSONPayload{"timeout_ms": timeout.Milliseconds()},
	}

	dispatcher := llm.GetGlobalDispatcher()
	if dispatcher == nil {
		hit.Complete = false
		hit.Degraded = true
		hit.Reason = "LLM dispatcher 未初始化，本次证据不完整"
		hit.Payload["error"] = hit.Reason
		hit.EvidenceMessageIDs = allIDs
		return hit
	}

	messages := BuildLeadDetectionMessages(in)
	if len(messages) == 0 {
		hit.Complete = false
		hit.Degraded = true
		hit.Reason = "当前上下文没有可证明可见的消息，LLM 检测 fail-closed"
		hit.EvidenceMessageIDs = allIDs
		return hit
	}
	req := leadDetectionDispatchRequest(in, buildLeadLLMDetectPrompt(in.Rule), messages)
	var result leadLLMDetectResult
	if _, err := dispatcher.DispatchStructured(detectCtx, req, &result); err != nil {
		if isRetryableUpstreamError(err) {
			hit.Complete = false
			hit.Degraded = false
			hit.Reason = fmt.Sprintf("LLM 上游暂时不可用（%s）: %v", timeout, err)
			hit.Payload["error"] = err.Error()
			hit.Payload["retryable"] = true
			hit.EvidenceMessageIDs = allIDs
			return hit
		}
		hit.Complete = false
		hit.Degraded = true
		hit.Reason = fmt.Sprintf("LLM 检测超时或失败（%s）: %v", timeout, err)
		hit.Payload["error"] = err.Error()
		hit.EvidenceMessageIDs = allIDs
		return hit
	}

	judged := leadLLMDetectHit(result, allowedIDs)
	for key, value := range judged.Payload {
		hit.Payload[key] = value
	}
	hit.EvidenceMessageIDs = judged.EvidenceMessageIDs
	return hit
}

func leadLLMDetectHit(result leadLLMDetectResult, allowedIDs map[string]struct{}) DetectionHit {
	hit := DetectionHit{Type: "llm", Complete: true, Payload: model.JSONPayload{}}
	ids := model.JSONStrings(validateDetectionEvidenceIDs(result.EvidenceMessageIDs, allowedIDs))
	if len(ids) == 0 {
		hit.Payload["evidence_note"] = "模型未返回可验证的证据消息ID，保留空证据"
	}
	hit.EvidenceMessageIDs = ids
	hit.Payload["is_lead"] = result.IsLead
	hit.Payload["score"] = result.Score
	hit.Payload["role"] = normalizeLeadRole(result.Role)
	hit.Payload["reasons"] = result.Reasons
	return hit
}

func buildLeadLLMDetectPrompt(rule *model.LeadMiningRule) string {
	var b strings.Builder
	b.WriteString("你是线索发掘的「单路检测」助手。请基于对话判断本轮是否构成销售线索，并给出角色分类。\n")
	if rule != nil {
		if strings.TrimSpace(rule.SystemDescription) != "" {
			b.WriteString("【规则描述】" + rule.SystemDescription + "\n")
		}
		if len(rule.Keywords) > 0 {
			b.WriteString("【关键词参考】" + strings.Join([]string(rule.Keywords), "、") + "\n")
		}
		if len(rule.SemanticKeywords) > 0 {
			b.WriteString("【语义关键词参考】" + strings.Join([]string(rule.SemanticKeywords), "、") + "\n")
		}
	}
	b.WriteString("输出严格 JSON：{\"is_lead\":bool,\"score\":0-100整数,\"role\":\"demand|supply|resource|broker|unknown\",\"reasons\":[理由],\"evidence_message_ids\":[命中的消息ID]}\n")
	b.WriteString("evidence_message_ids 只能使用输入消息上 [msg id=...] 中出现的真实 ID；禁止编造 ID。\n")
	b.WriteString("只输出 JSON，不要额外解释。")
	return b.String()
}

func isRetryableUpstreamError(err error) bool {
	if err == nil {
		return false
	}
	var rateLimited *llm.RateLimitError
	if errors.As(err, &rateLimited) {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	failure := llm.DispatchFailureEvidence(err)
	status := failure.HTTPStatus
	var httpFailure interface{ StatusCode() int }
	if status == 0 && errors.As(err, &httpFailure) {
		status = httpFailure.StatusCode()
	}
	for cause := err; status == 0 && cause != nil; cause = errors.Unwrap(cause) {
		response, matched := strings.CutPrefix(strings.ToLower(cause.Error()), "llm api error: status=")
		if !matched {
			continue
		}
		code, _, hasBody := strings.Cut(response, " body=")
		if !hasBody || len(code) != 3 {
			continue
		}
		parsed, parseErr := strconv.Atoi(code)
		if parseErr == nil && parsed >= 100 && parsed <= 599 {
			status = parsed
		}
	}
	if status != 0 {
		switch status {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		default:
			return false
		}
	}
	var dnsFailure *net.DNSError
	if errors.As(err, &dnsFailure) && dnsFailure.IsNotFound {
		return true
	}
	var networkFailure net.Error
	if errors.As(err, &networkFailure) && (networkFailure.Timeout() || networkFailure.Temporary()) {
		return true
	}
	if failure.Source != "unknown" {
		switch failure.Category {
		case "rate_limit", "timeout", "http_timeout", "cancelled":
			return true
		case "authentication_failed":
			return false
		}
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"temporarily unavailable", "connection reset", "no such host",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func leadLLMDetectTimeout() time.Duration {
	ms := leadLLMDetectDefaultTimeout.Milliseconds()
	if v := os.Getenv("LEAD_LLM_DETECT_TIMEOUT_MS"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			ms = n
		}
	}
	if ms < 500 {
		ms = 500
	}
	if ms > 60000 {
		ms = 60000
	}
	return time.Duration(ms) * time.Millisecond
}

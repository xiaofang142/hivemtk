package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
)

func TestAgentWorkFailureClassification_StructuredErrorsAndHTTPRateLimitEvidence(t *testing.T) {
	limited := &llm.RateLimitError{StatusCode: 429, RetryAfter: 45 * time.Second, Body: "upstream timeout"}
	var classifier AgentWorkFailureService = &agentWorkFailureService{}
	for _, scenario := range []struct {
		name string
		err  error
		want string
	}{
		{name: "deadline_with_chunk_identifier", err: fmt.Errorf("chunk 429abc judgement: %w", context.DeadlineExceeded), want: model.AgentFailureClassTimeout},
		{name: "deadline_over_rate_limit_text", err: fmt.Errorf("status=429 rate limit: %w", context.DeadlineExceeded), want: model.AgentFailureClassTimeout},
		{name: "network_timeout_over_rate_limit_text", err: &net.DNSError{Err: "chunk 429abc rate limit", IsTimeout: true}, want: model.AgentFailureClassTimeout},
		{name: "structured_rate_limit_over_timeout_text", err: limited, want: model.AgentFailureClassRateLimited},
		{name: "wrapped_structured_rate_limit", err: fmt.Errorf("chunk judgement: %w", limited), want: model.AgentFailureClassRateLimited},
		{name: "http_status_field", err: errors.New("LLM API error: status=429 body=quota exhausted"), want: model.AgentFailureClassRateLimited},
		{name: "http_status_with_separator", err: errors.New("upstream HTTP 429"), want: model.AgentFailureClassRateLimited},
		{name: "http_status_without_separator", err: errors.New("upstream HTTP429"), want: model.AgentFailureClassRateLimited},
		{name: "versioned_http_status", err: errors.New("HTTP/1.1 429 Too Many Requests"), want: model.AgentFailureClassRateLimited},
		{name: "status_code_field", err: errors.New("status code: 429"), want: model.AgentFailureClassRateLimited},
		{name: "too_many_requests", err: errors.New("upstream too many requests"), want: model.AgentFailureClassRateLimited},
		{name: "rate_limit_text", err: errors.New("provider rate limit reached"), want: model.AgentFailureClassRateLimited},
		{name: "rate_limit_code", err: errors.New("provider rate_limit exceeded"), want: model.AgentFailureClassRateLimited},
		{name: "random_chunk_identifier", err: errors.New("chunk 429abc judgement failed"), want: model.AgentFailureClassToolUnavailable},
		{name: "bare_number", err: errors.New("judgement 429 failed"), want: model.AgentFailureClassToolUnavailable},
		{name: "numeric_identifier", err: errors.New("judgement 14290 failed"), want: model.AgentFailureClassToolUnavailable},
		{name: "status_with_numeric_suffix", err: errors.New("status=4290"), want: model.AgentFailureClassToolUnavailable},
		{name: "status_with_identifier_suffix", err: errors.New("status=429abc"), want: model.AgentFailureClassToolUnavailable},
		{name: "http_with_identifier_suffix", err: errors.New("HTTP429abc"), want: model.AgentFailureClassToolUnavailable},
		{name: "non_http_identifier_prefix", err: errors.New("judgementhttp429"), want: model.AgentFailureClassToolUnavailable},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if got := classifyAgentToolFailure(scenario.err); got != scenario.want {
				t.Fatalf("工具失败分类应为 %s，实际为 %s：%v", scenario.want, got, scenario.err)
			}
			if got := isAgentWorkRateLimited(scenario.err); got != (scenario.want == model.AgentFailureClassRateLimited) {
				t.Fatalf("限流判定应与 %s 一致，实际为 %t：%v", scenario.want, got, scenario.err)
			}
			if got, _ := classifier.directReviewClass(scenario.err, "", "tool_failed"); got != scenario.want {
				t.Fatalf("直接复核分类应为 %s，实际为 %s：%v", scenario.want, got, scenario.err)
			}
		})
	}
	if got := extractAgentWorkRetryAfter(fmt.Errorf("wrapped: %w", limited)); got != 45*time.Second {
		t.Fatalf("结构化 RetryAfter 应保持 45s，实际为 %s", got)
	}
}

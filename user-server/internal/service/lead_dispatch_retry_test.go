package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
)

type leadHTTPStatusFailure struct {
	status int
}

func (failure *leadHTTPStatusFailure) Error() string   { return "synthetic-private-http-body" }
func (failure *leadHTTPStatusFailure) StatusCode() int { return failure.status }

type leadNetworkTimeout struct{}

func (*leadNetworkTimeout) Error() string   { return "synthetic-private-network-address" }
func (*leadNetworkTimeout) Timeout() bool   { return true }
func (*leadNetworkTimeout) Temporary() bool { return false }

func TestLeadDispatchRetry_StructuredErrorsSurviveRedaction(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		cause     error
		retryable bool
	}{
		{"unavailable", &leadHTTPStatusFailure{503}, true},
		{"bad_gateway", &leadHTTPStatusFailure{502}, true},
		{"gateway_timeout", &leadHTTPStatusFailure{504}, true},
		{"server_error", &leadHTTPStatusFailure{500}, true},
		{"request_timeout", &leadHTTPStatusFailure{408}, true},
		{"limited", &leadHTTPStatusFailure{429}, true},
		{"unauthorized", &leadHTTPStatusFailure{401}, false},
		{"forbidden", &leadHTTPStatusFailure{403}, false},
		{"bad_request", &leadHTTPStatusFailure{400}, false},
		{"not_found", &leadHTTPStatusFailure{404}, false},
		{"not_implemented", &leadHTTPStatusFailure{501}, false},
		{"network_timeout", &net.OpError{Op: "read", Net: "tcp", Err: &leadNetworkTimeout{}}, true},
		{"deadline", context.DeadlineExceeded, true},
		{"cancelled", context.Canceled, true},
		{"retry_after", &llm.RateLimitError{StatusCode: 429, RetryAfter: 17 * time.Second, Body: "synthetic-private-http-body"}, true},
		{"invalid_output", llm.ErrLLMOutputInvalid, false},
		{"unknown", errors.New("synthetic-private-unknown"), false},
		{"nil", nil, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			for _, form := range []string{"direct", "wrapped", "redacted", "wrapped_redacted"} {
				t.Run(form, func(t *testing.T) {
					failure := scenario.cause
					if failure != nil && (form == "wrapped" || form == "wrapped_redacted") {
						failure = fmt.Errorf("dispatch: %w", failure)
					}
					if form == "redacted" || form == "wrapped_redacted" {
						failure = llm.RedactModelDispatchError(failure)
						if failure != nil && strings.Contains(failure.Error(), "synthetic-private") {
							t.Fatal("脱敏错误不得带上游原文")
						}
					}
					if got := isRetryableUpstreamError(failure); got != scenario.retryable {
						t.Fatalf("结构化错误重试口径应保留：want=%t got=%t err=%v", scenario.retryable, got, failure)
					}
					if failure != nil && !errors.Is(failure, scenario.cause) {
						t.Fatal("脱敏与包装不得破坏原因链")
					}
					if limited, ok := scenario.cause.(*llm.RateLimitError); ok {
						var recovered *llm.RateLimitError
						if !errors.As(failure, &recovered) || recovered.RetryAfter != limited.RetryAfter {
							t.Fatal("限流等待时间必须通过错误链完整保留")
						}
					}
				})
			}
		})
	}
}

func TestLeadDispatchRetry_HTTPFailuresKeepTwoLayerRetryable(t *testing.T) {
	for _, status := range []int{503, 502, 504, 429, 401, 400} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
				response.Header().Set("Retry-After", "17")
				response.WriteHeader(status)
				_, _ = io.WriteString(response, "synthetic-private-http-body")
			}))
			t.Cleanup(server.Close)
			_, failure := llm.NewLLMService().GenerateWithTools(t.Context(), &llm.LLMConfig{
				BaseURL: server.URL, Model: "synthetic-model", APIKey: "synthetic-key", AllowPrivateBaseURL: true, MaxRetries: 1,
			}, "synthetic-private-prompt")
			if failure == nil || strings.Contains(failure.Error(), "synthetic-private") || llm.DispatchFailureEvidence(failure).HTTPStatus != status {
				t.Fatalf("真实 HTTP 错误应带固定状态且脱敏，status=%d err=%v", status, failure)
			}
			for _, wrapped := range []bool{false, true} {
				t.Run(fmt.Sprintf("wrapped_%t", wrapped), func(t *testing.T) {
					cause := failure
					if wrapped {
						cause = fmt.Errorf("verdict: %w", cause)
					}
					svc, _, ctx, chunk, _ := leadAnalysisBudgetFixture(t, 9)
					judge := &leadTwoLayerVerdictJudge{verdict: func(int, *LeadJudgeContext) (*LeadVerdict, error) { return nil, cause }}
					svc.judge = judge
					judgement, _, _, err := svc.judgeLeadAnalysisChunkTwoLayer(ctx, chunk, nil, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000})
					if len(judge.calls) != 1 {
						t.Fatalf("必须进入真实 L2 失败分支，calls=%d", len(judge.calls))
					}
					if status == 401 || status == 400 {
						if err != nil || judgement == nil || !judgement.Degraded || judgement.IntentScore != leadCandidateFallbackScore {
							t.Fatalf("不可重试失败应保持原候选语义，judgement=%+v err=%v", judgement, err)
						}
					} else if judgement != nil || !errors.Is(err, errLeadAnalysisUpstreamRetryable) {
						t.Fatalf("临时上游错误不得变成候选，judgement=%+v err=%v", judgement, err)
					}
				})
			}
		})
	}
}

func TestLeadDispatchRetry_DNSNotFoundPreservesChainAndTwoLayerRetry(t *testing.T) {
	missingHost := &net.DNSError{Err: "no such host", Name: "synthetic-private-host.invalid", IsNotFound: true}
	otherDNSFailure := &net.DNSError{Err: "synthetic-private-resolution-failure", Name: "synthetic-private-host.invalid"}
	permanentFailure := errors.New("synthetic-private-permanent-failure")
	permanentNetworkFailure := &net.OpError{Op: "read", Net: "tcp", Err: permanentFailure}
	for _, scenario := range []struct {
		name      string
		cause     error
		retryable bool
	}{
		{"dns_not_found", missingHost, true},
		{"other_dns", otherDNSFailure, false},
		{"permanent_network", permanentNetworkFailure, false},
		{"ordinary_permanent", permanentFailure, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			for _, form := range []string{"direct", "wrapped", "redacted", "wrapped_redacted"} {
				t.Run(form, func(t *testing.T) {
					failure := scenario.cause
					if form == "wrapped" || form == "wrapped_redacted" {
						failure = fmt.Errorf("upstream: %w", &net.OpError{Op: "dial", Net: "tcp", Err: failure})
					}
					if form == "redacted" || form == "wrapped_redacted" {
						failure = llm.RedactModelDispatchError(failure)
						if strings.Contains(failure.Error(), "synthetic-private") || strings.Contains(failure.Error(), "no such host") {
							t.Fatal("脱敏错误不得输出 DNS 主机或原始原因文本")
						}
					}
					if !errors.Is(failure, scenario.cause) {
						t.Fatal("包装与脱敏必须保留原错误匹配能力")
					}
					var recoveredDNS *net.DNSError
					originalDNS, isDNS := scenario.cause.(*net.DNSError)
					if errors.As(failure, &recoveredDNS) != isDNS || (isDNS && recoveredDNS != originalDNS) {
						t.Fatal("errors.As 必须保留原 DNS 类型及同一原因对象")
					}
					if isDNS && (recoveredDNS.Timeout() || recoveredDNS.Temporary()) {
						t.Fatal("反例必须覆盖非 timeout、非 temporary 的 DNS 错误")
					}
					var recoveredOperation *net.OpError
					if (form == "wrapped" || form == "wrapped_redacted") && !errors.As(failure, &recoveredOperation) {
						t.Fatal("包装后的 net.OpError 类型链必须保留")
					}
					if got := isRetryableUpstreamError(failure); got != scenario.retryable {
						t.Errorf("只恢复 DNS not-found 的既有重试契约，want=%t got=%t", scenario.retryable, got)
					}
					svc, _, ctx, chunk, _ := leadAnalysisBudgetFixture(t, 9)
					judge := &leadTwoLayerVerdictJudge{verdict: func(int, *LeadJudgeContext) (*LeadVerdict, error) { return nil, failure }}
					svc.judge = judge
					judgement, _, _, err := svc.judgeLeadAnalysisChunkTwoLayer(ctx, chunk, nil, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000})
					if len(judge.calls) != 1 {
						t.Fatalf("必须进入真实 L2 helper 错误分支，calls=%d", len(judge.calls))
					}
					if scenario.retryable {
						if judgement != nil || !errors.Is(err, errLeadAnalysisUpstreamRetryable) {
							t.Fatalf("DNS not-found 必须返回重试 sentinel，judgement=%+v err=%v", judgement, err)
						}
					} else if err != nil || judgement == nil || !judgement.Degraded || judgement.IntentScore != leadCandidateFallbackScore {
						t.Fatalf("其他永久错误应保留不可重试候选语义，judgement=%+v err=%v", judgement, err)
					}
				})
			}
		})
	}
}

func TestLeadDispatchRetry_LegacyHTTPStatusOverridesBodyHints(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		message   string
		retryable bool
	}{
		{"bad_request_rate_field", `LLM API error: status=400 body={"message":"invalid value for rate limit field"}`, false},
		{"bad_request_timeout_field", `LLM API error: status=400 body={"message":"invalid timeout; status=503; no such host"}`, false},
		{"unauthorized_quota", "LLM API error: status=401 body=quota unavailable", false},
		{"forbidden_retry_hint", "LLM API error: status=403 body=temporarily unavailable", false},
		{"not_found", "LLM API error: status=404 body=connection reset", false},
		{"not_implemented", "LLM API error: status=501 body=rate limit field", false},
		{"request_timeout", "LLM API error: status=408 body=synthetic-private", true},
		{"rate_limited", "LLM API error: status=429 body=synthetic-private", true},
		{"server_error", "LLM API error: status=500 body=synthetic-private", true},
		{"bad_gateway", "LLM API error: status=502 body=synthetic-private", true},
		{"unavailable", "LLM API error: status=503 body=synthetic-private", true},
		{"gateway_timeout", "LLM API error: status=504 body=synthetic-private", true},
		{"ordinary_rate_field", "invalid value for rate limit field", false},
		{"ordinary_timeout_field", "invalid timeout field", false},
		{"ordinary_status_field", "invalid status=503 field", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			original := errors.New(scenario.message)
			for _, form := range []string{"direct", "wrapped", "redacted", "wrapped_redacted"} {
				t.Run(form, func(t *testing.T) {
					failure := error(original)
					if form == "wrapped" || form == "wrapped_redacted" {
						failure = fmt.Errorf("judge: %w", failure)
					}
					if form == "redacted" || form == "wrapped_redacted" {
						failure = llm.RedactModelDispatchError(failure)
						if strings.Contains(failure.Error(), "synthetic-private") || strings.Contains(failure.Error(), "body=") {
							t.Fatal("旧错误正文不得通过脱敏错误输出")
						}
					}
					if !errors.Is(failure, original) {
						t.Fatal("旧 API 原因链必须保留")
					}
					if got := isRetryableUpstreamError(failure); got != scenario.retryable {
						t.Errorf("必须按旧 API 明确状态而非正文提示重试，want=%t got=%t", scenario.retryable, got)
					}
					svc, _, ctx, chunk, _ := leadAnalysisBudgetFixture(t, 9)
					judge := &leadTwoLayerVerdictJudge{verdict: func(int, *LeadJudgeContext) (*LeadVerdict, error) { return nil, failure }}
					svc.judge = judge
					judgement, _, _, err := svc.judgeLeadAnalysisChunkTwoLayer(ctx, chunk, nil, LeadAnalysisBudget{MaxInputBytes: 18000, ReserveBytes: 2000})
					if len(judge.calls) != 1 {
						t.Fatalf("应进入真实 L2 helper，calls=%d", len(judge.calls))
					}
					if scenario.retryable {
						if judgement != nil || !errors.Is(err, errLeadAnalysisUpstreamRetryable) {
							t.Fatalf("临时 HTTP 状态必须返回重试 sentinel，judgement=%+v err=%v", judgement, err)
						}
					} else if err != nil || judgement == nil || !judgement.Degraded || judgement.IntentScore != leadCandidateFallbackScore {
						t.Fatalf("永久错误必须保持不可重试候选语义，judgement=%+v err=%v", judgement, err)
					}
				})
			}
		})
	}
}

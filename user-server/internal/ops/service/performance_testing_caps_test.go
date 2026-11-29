// performance_testing_caps_test.go —— F-S052-03 回归：并发/时长上限与 target_url 校验。
package service

import (
	"errors"
	"strings"
	"testing"
)

func withAllowAllTargets(t *testing.T) {
	t.Helper()
	old := perfValidateTargetURL
	perfValidateTargetURL = func(string) error { return nil }
	t.Cleanup(func() { perfValidateTargetURL = old })
}

func TestNormalizePerfRequest_DefaultsAndCaps(t *testing.T) {
	withAllowAllTargets(t)

	req := TestRequest{TargetURL: "https://example.com/health"}
	if err := normalizePerfRequest(&req); err != nil {
		t.Fatalf("默认值不应报错: %v", err)
	}
	if req.Concurrency != perfDefaultConcurrency || req.DurationSec != perfDefaultDurationSec {
		t.Fatalf("默认值错误: concurrency=%d duration=%d", req.Concurrency, req.DurationSec)
	}
	if req.TestType != "stress" {
		t.Fatalf("test_type 默认值错误: %q", req.TestType)
	}

	// 1e6 并发必须在分配 channel 之前被拒绝，而不是 clamp 后静默继续。
	abuse := TestRequest{TargetURL: "https://example.com", Concurrency: 1_000_000}
	if err := normalizePerfRequest(&abuse); !errors.Is(err, ErrPerfParamInvalid) {
		t.Fatalf("concurrency=1e6 期望 ErrPerfParamInvalid，got %v", err)
	}

	abuse = TestRequest{TargetURL: "https://example.com", DurationSec: 1_000_000}
	if err := normalizePerfRequest(&abuse); !errors.Is(err, ErrPerfParamInvalid) {
		t.Fatalf("duration=1e6 期望 ErrPerfParamInvalid，got %v", err)
	}
}

func TestNormalizePerfRequest_RequiresPublicTarget(t *testing.T) {
	old := perfValidateTargetURL
	perfValidateTargetURL = func(raw string) error {
		if strings.Contains(raw, "169.254.169.254") || strings.Contains(raw, "127.0.0.1") {
			return errors.New("拒绝内网/保留地址")
		}
		return nil
	}
	t.Cleanup(func() { perfValidateTargetURL = old })

	for _, raw := range []string{"http://169.254.169.254/latest/meta-data/", "http://127.0.0.1:8205/health", "   "} {
		req := TestRequest{TargetURL: raw}
		if err := normalizePerfRequest(&req); !errors.Is(err, ErrPerfParamInvalid) {
			t.Fatalf("target_url=%q 期望 ErrPerfParamInvalid，got %v", raw, err)
		}
	}
}

// performance_testing_http_test.go —— F-S052-01/02 回归：真实探针 + 终态落库。
package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/ops/model"
	sysdb "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func newPerfTestService(t *testing.T) (*PerformanceTestService, *gorm.DB) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.PerformanceTestResult{})
	sysdb.SetTestDB(database)
	return NewPerformanceTestService(), database
}

type perfRoundTripFunc func(*http.Request) (*http.Response, error)

func (f perfRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func seedRunningPerfRecord(t *testing.T, svc *PerformanceTestService, target string) *model.PerformanceTestResult {
	t.Helper()
	record := &model.PerformanceTestResult{
		TestName:    "probe",
		TargetURL:   target,
		TestType:    "stress",
		Concurrency: 2,
		DurationSec: 1,
		Status:      "running",
	}
	if err := svc.repo.Create(context.Background(), record); err != nil {
		t.Fatalf("seed record: %v", err)
	}
	return record
}

func TestExecuteTest_RealHTTPProbe(t *testing.T) {
	svc, database := newPerfTestService(t)

	var hits int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt64(&hits, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	oldClient := perfNewHTTPClient
	perfNewHTTPClient = func() *http.Client { return srv.Client() }
	t.Cleanup(func() { perfNewHTTPClient = oldClient })

	record := seedRunningPerfRecord(t, svc, srv.URL)
	svc.executeTest(context.Background(), record.ID, TestRequest{
		TargetURL: srv.URL, Concurrency: 2, DurationSec: 1,
	})

	if atomic.LoadInt64(&hits) == 0 {
		t.Fatal("executeTest 未向 TargetURL 发起任何 HTTP 请求（仍是模拟器）")
	}
	var got model.PerformanceTestResult
	if err := database.First(&got, record.ID).Error; err != nil {
		t.Fatalf("读取结果: %v", err)
	}
	if got.Status != "completed" {
		t.Fatalf("status = %q, want completed", got.Status)
	}
	if got.TotalRequests == 0 || got.SuccessCount == 0 {
		t.Fatalf("探针结果为空: total=%d success=%d", got.TotalRequests, got.SuccessCount)
	}
	if got.CompletedAt == nil {
		t.Fatal("completed_at 未写回")
	}
}

func TestExecuteTest_TerminalWriteSurvivesCancel(t *testing.T) {
	svc, database := newPerfTestService(t)

	oldClient := perfNewHTTPClient
	perfNewHTTPClient = func() *http.Client {
		return &http.Client{Transport: perfRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("blocked by test")
		})}
	}
	t.Cleanup(func() { perfNewHTTPClient = oldClient })

	record := seedRunningPerfRecord(t, svc, "https://example.com/health")

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 进入 executeTest 前就已取消：终态仍必须落库（WithoutCancel）

	svc.executeTest(ctx, record.ID, TestRequest{
		TargetURL: "https://example.com/health", Concurrency: 1, DurationSec: 1,
	})

	var got model.PerformanceTestResult
	if err := database.First(&got, record.ID).Error; err != nil {
		t.Fatalf("读取结果: %v", err)
	}
	if got.Status == "running" {
		t.Fatal("取消后结果行仍停在 running（终态回写被 ctx 取消吞掉）")
	}
	if got.Status != "failed" {
		t.Fatalf("取消后 status = %q, want failed", got.Status)
	}
	if got.CompletedAt == nil {
		t.Fatal("取消后 completed_at 未写回")
	}
}

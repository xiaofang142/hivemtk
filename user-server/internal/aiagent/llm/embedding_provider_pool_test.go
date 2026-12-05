package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/providerpool"
)

func configureEmbeddingPoolTest(t *testing.T, accounts ...EmbeddingProviderAccount) *EmbeddingService {
	t.Helper()
	resetEmbeddingDimensionOverrideSeams(t)
	encoded, err := json.Marshal(GlobalEmbeddingOverride{Enabled: true, Accounts: accounts})
	if err != nil {
		t.Fatalf("编码验收配置失败: %v", err)
	}
	SetEmbeddingOverrideProvider(func(context.Context) string { return string(encoded) })
	return NewEmbeddingService()
}

func respondEmbeddingPoolTest(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,0]}]}`))
}

func TestEmbeddingPoolLimitsRequestsAcrossConfigReads(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		respondEmbeddingPoolTest(w)
	}))
	defer server.Close()
	service := configureEmbeddingPoolTest(t, EmbeddingProviderAccount{
		BaseURL: server.URL, Model: "pool-test", QPS: 1, Burst: 1,
	})
	for range 20 {
		if cfg := service.DefaultConfig(); cfg.BaseURL != server.URL || cfg.AllowFallback {
			t.Fatalf("配置读取丢失全局覆盖: base=%s fallback=%v", cfg.BaseURL, cfg.AllowFallback)
		}
	}
	if _, err := service.Embed(context.Background(), nil, []string{"first"}); err != nil {
		t.Fatalf("配置读取不应占用首个请求额度: %v", err)
	}
	cfg := service.DefaultConfig()
	if cfg.BaseURL != server.URL || cfg.AllowFallback {
		t.Fatalf("额度耗尽后不应回落: base=%s fallback=%v", cfg.BaseURL, cfg.AllowFallback)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := service.Embed(ctx, cfg, []string{"second"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("额度耗尽应等待至调用超时，实际错误: %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("超时等待期间不应发出第二次请求，实际请求数: %d", got)
	}
}

func TestEmbeddingPoolWaitsAcrossOnlineAndBatchLanes(t *testing.T) {
	arrivals := make(chan time.Time, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrivals <- time.Now()
		respondEmbeddingPoolTest(w)
	}))
	defer server.Close()
	service := configureEmbeddingPoolTest(t, EmbeddingProviderAccount{
		BaseURL: server.URL, Model: "pool-test", QPS: 1, Burst: 1,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	results := make(chan error, 2)
	go func() {
		_, err := service.EmbedWithLane(ctx, nil, []string{"online"}, EmbeddingLaneOnline)
		results <- err
	}()
	first := <-arrivals
	go func() {
		_, err := service.EmbedWithLane(ctx, nil, []string{"batch"}, EmbeddingLaneBatch)
		results <- err
	}()
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("等待额度后请求应成功: %v", err)
		}
	}
	if elapsed := (<-arrivals).Sub(first); elapsed < 900*time.Millisecond {
		t.Fatalf("不同车道必须共享账号额度，实际间隔: %s", elapsed)
	}
}

func TestEmbeddingPoolSelectsAvailableAccount(t *testing.T) {
	var firstRequests, secondRequests atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstRequests.Add(1)
		if r.Header.Get("Authorization") != "Bearer first-test-key" {
			t.Error("首账号鉴权头错误")
		}
		respondEmbeddingPoolTest(w)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondRequests.Add(1)
		var body embeddingRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("读取第二账号请求失败: %v", err)
		}
		if body.Model != "pool-model" || body.Dimensions != 1024 || r.Header.Get("Authorization") != "Bearer second-test-key" {
			t.Error("第二账号请求未使用对应模型、维度及鉴权")
		}
		respondEmbeddingPoolTest(w)
	}))
	defer second.Close()
	service := configureEmbeddingPoolTest(t,
		EmbeddingProviderAccount{BaseURL: first.URL, Model: "pool-model", APIKey: "first-test-key", QPS: 1, Burst: 1},
		EmbeddingProviderAccount{BaseURL: second.URL, Model: "pool-model", APIKey: "second-test-key", Dimensions: 1024, QPS: 1, Burst: 1},
	)
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_, err := service.Embed(ctx, nil, []string{"account selection"})
		cancel()
		if err != nil {
			t.Fatalf("另一个账号有额度时不应等待或失败: %v", err)
		}
	}
	if firstRequests.Load() != 1 || secondRequests.Load() != 1 {
		t.Fatalf("应使用两个账号，实际请求数: first=%d second=%d", firstRequests.Load(), secondRequests.Load())
	}
}

type embeddingDeniedAccountLimiter struct {
	attempts atomic.Int32
}

func (l *embeddingDeniedAccountLimiter) Allow(context.Context, string, providerpool.RateLimitSpec) bool {
	l.attempts.Add(1)
	return false
}

func TestEmbeddingPoolWaitRespectsRequestTimeout(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		respondEmbeddingPoolTest(w)
	}))
	defer server.Close()
	service := configureEmbeddingPoolTest(t, EmbeddingProviderAccount{BaseURL: server.URL, Model: "pool-test"})
	limiter := &embeddingDeniedAccountLimiter{}
	service.accountLimiterOnce.Do(func() { service.accountLimiter = limiter })
	cfg := service.DefaultConfig()
	cfg.RequestTimeout = 1
	if limiter.attempts.Load() != 0 || cfg.BaseURL != server.URL || cfg.AllowFallback {
		t.Fatal("无可用额度时配置读取仍应保留全局覆盖且不申请额度")
	}
	started := time.Now()
	_, err := service.Embed(context.Background(), cfg, []string{"bounded wait"})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 2*time.Second {
		t.Fatalf("等待应受请求超时限制: elapsed=%s error=%v", time.Since(started), err)
	}
	if requests.Load() != 0 || limiter.attempts.Load() < 2 {
		t.Fatalf("等待期间不得请求其他端点: requests=%d attempts=%d", requests.Load(), limiter.attempts.Load())
	}
}

func TestEmbeddingPoolCanceledWaitDoesNotSend(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		respondEmbeddingPoolTest(w)
	}))
	defer server.Close()
	service := configureEmbeddingPoolTest(t, EmbeddingProviderAccount{BaseURL: server.URL, Model: "pool-test", QPS: 1, Burst: 1})
	if _, err := service.Embed(context.Background(), nil, []string{"first"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(30*time.Millisecond, cancel)
	defer timer.Stop()
	if _, err := service.Embed(ctx, nil, []string{"canceled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消等待应保留取消错误: %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("取消等待不应发送额外请求: %d", requests.Load())
	}
}

func TestEmbeddingPoolPerKnowledgeBaseConfigRemainsIsolated(t *testing.T) {
	global := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("独立知识库不应请求全局账号")
		respondEmbeddingPoolTest(w)
	}))
	defer global.Close()
	configureEmbeddingPoolTest(t, EmbeddingProviderAccount{BaseURL: global.URL, Model: "global-model", QPS: 1, Burst: 1})
	var requests atomic.Int32
	isolated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		respondEmbeddingPoolTest(w)
	}))
	defer isolated.Close()
	cfg := &EmbeddingConfig{BaseURL: isolated.URL, Model: "isolated-model", Dimension: 1024, RequestTimeout: 1, MaxRetries: 1}
	service := NewEmbeddingServiceWithConfig(cfg)
	for range 2 {
		if _, err := service.Embed(context.Background(), nil, []string{"isolated"}); err != nil {
			t.Fatalf("独立知识库配置不应受全局账号池影响: %v", err)
		}
	}
	if service.DefaultConfig() != cfg || requests.Load() != 2 {
		t.Fatalf("独立配置应保持原样: requests=%d", requests.Load())
	}
}

func TestEmbeddingPoolUsesSelectedAccountProtocol(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respondEmbeddingPoolTest(w)
	}))
	defer first.Close()
	var secondRequests atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondRequests.Add(1)
		var body struct {
			Inputs []string `json:"inputs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/embed" || len(body.Inputs) != 1 {
			t.Errorf("第二账号应使用 TEI 协议: path=%s inputs=%v error=%v", r.URL.Path, body.Inputs, err)
		}
		w.Header().Set("Content-Type", "application/json")
		vector := make([]float32, 1024)
		vector[0] = 1
		_ = json.NewEncoder(w).Encode([][]float32{vector})
	}))
	defer second.Close()
	service := configureEmbeddingPoolTest(t,
		EmbeddingProviderAccount{BaseURL: first.URL, Model: "pool-model", QPS: 1, Burst: 1},
		EmbeddingProviderAccount{BaseURL: second.URL, Model: "pool-model", Protocol: "tei", QPS: 1, Burst: 1},
	)
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_, err := service.Embed(ctx, nil, []string{"protocol selection"})
		cancel()
		if err != nil {
			t.Fatalf("应使用所选账号的协议: %v", err)
		}
	}
	if secondRequests.Load() != 1 {
		t.Fatalf("应请求第二个 TEI 账号一次: %d", secondRequests.Load())
	}
}

type embeddingPoolRecordingTransport func(*http.Request) (*http.Response, error)

func (f embeddingPoolRecordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type embeddingAllowedAccountLimiter struct {
	attempts atomic.Int32
}

func (l *embeddingAllowedAccountLimiter) Allow(context.Context, string, providerpool.RateLimitSpec) bool {
	l.attempts.Add(1)
	return true
}

func TestEmbeddingPoolPreservesSelectedAccountLocalCandidate(t *testing.T) {
	service := configureEmbeddingPoolTest(t, EmbeddingProviderAccount{BaseURL: "http://mtk-embedding:8208/v1", Model: "pool-model"})
	limiter := &embeddingAllowedAccountLimiter{}
	service.accountLimiterOnce.Do(func() { service.accountLimiter = limiter })
	var hosts []string
	service.httpClient = &http.Client{Transport: embeddingPoolRecordingTransport(func(request *http.Request) (*http.Response, error) {
		hosts = append(hosts, request.URL.Host)
		if request.URL.Host == "mtk-embedding:8208" {
			return nil, errors.New("connection refused")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"data":[{"index":0,"embedding":[1,0]}]}`))}, nil
	})}
	cfg := service.DefaultConfig()
	cfg.MaxRetries = 1
	if _, err := service.Embed(context.Background(), cfg, []string{"local candidate"}); err != nil {
		t.Fatalf("所选本地账号不可达时应改试本地候选地址: %v", err)
	}
	if strings.Join(hosts, ",") != "mtk-embedding:8208,localhost:8208" || limiter.attempts.Load() != 2 {
		t.Fatalf("每个实际候选请求应申请一次额度: hosts=%v attempts=%d", hosts, limiter.attempts.Load())
	}
}

func TestEmbeddingPoolLocalCandidatesShareWaitBudget(t *testing.T) {
	service := configureEmbeddingPoolTest(t, EmbeddingProviderAccount{BaseURL: "http://mtk-embedding:8208/v1", Model: "pool-model"})
	limiter := &embeddingDeniedAccountLimiter{}
	service.accountLimiterOnce.Do(func() { service.accountLimiter = limiter })
	cfg := service.DefaultConfig()
	cfg.RequestTimeout = 1
	cfg.MaxRetries = 1
	started := time.Now()
	_, err := service.Embed(context.Background(), cfg, []string{"one timeout budget"})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 1800*time.Millisecond {
		t.Fatalf("候选地址不得重复启动额度等待预算: elapsed=%s error=%v", time.Since(started), err)
	}
}

func TestEmbeddingPoolRejectsMixedModelsBeforeRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		respondEmbeddingPoolTest(w)
	}))
	defer server.Close()
	service := configureEmbeddingPoolTest(t,
		EmbeddingProviderAccount{BaseURL: server.URL, Model: "first-model"},
		EmbeddingProviderAccount{BaseURL: server.URL, Model: "second-model"},
	)
	cfg := service.DefaultConfig()
	cfg.MaxRetries = 1
	_, err := service.Embed(context.Background(), cfg, []string{"consistent cache identity"})
	if err == nil || !strings.Contains(err.Error(), "模型") || requests.Load() != 0 {
		t.Fatalf("混合模型账号池应在请求前明确拒绝: requests=%d error=%v", requests.Load(), err)
	}
}

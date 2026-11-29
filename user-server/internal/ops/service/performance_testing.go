package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sysmodel "hivemtk-user/internal/model"
	"hivemtk-user/internal/ops/model"
	opsrepo "hivemtk-user/internal/ops/repository"
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

// PerformanceTestService 性能压测服务
type PerformanceTestService struct {
	repo *opsrepo.PerformanceTestRepository
}

// NewPerformanceTestService 创建压测服务
func NewPerformanceTestService() *PerformanceTestService {
	return &PerformanceTestService{repo: opsrepo.NewPerformanceTestRepository()}
}

// TestRequest 压测请求
type TestRequest struct {
	TestName    string `json:"test_name"`
	TargetURL   string `json:"target_url"`
	TestType    string `json:"test_type"`
	Concurrency int    `json:"concurrency"`
	DurationSec int    `json:"duration_sec"`
}

// ErrPerfParamInvalid 压测参数不合法（控制器据此回 400，而不是把滥用参数当服务故障）。
var ErrPerfParamInvalid = errors.New("压测参数不合法")

const (
	perfDefaultConcurrency = 10
	perfMaxConcurrency     = 500
	perfDefaultDurationSec = 30
	perfMaxDurationSec     = 600
	// perfTerminalGrace 给终态回写留出余量：SafeGoDetached 的硬超时必须晚于
	// 压测循环 deadline，否则 ctx 会先被取消，结果行永远停在 running。
	perfTerminalGrace    = 30 * time.Second
	perfMaxLatencySample = 100_000
	perfProbeTimeout     = 5 * time.Second
	perfMaxDrainBytes    = 64 << 10
)

// 测试接缝：httptest.Server 监听 127.0.0.1，而 urlguard 按设计拒绝环回地址，
// 因此单测必须能替换校验器/客户端。生产路径永远使用 urlguard 的公网校验 +
// 拨号期复校（GuardedTransport），不读取任何环境变量。
var (
	perfValidateTargetURL = urlguard.ValidatePublicHTTPURL
	perfNewHTTPClient     = func() *http.Client {
		return &http.Client{
			Timeout:   perfProbeTimeout,
			Transport: urlguard.GuardedTransport(),
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return errors.New("重定向次数过多")
				}
				// 重定向目标仍由 GuardedTransport 在拨号期复校，SSRF 防护不因跳转失效。
				return nil
			},
		}
	}
)

// normalizePerfRequest 归一化并校验压测参数。
// 缺省值保持历史行为（并发 10 / 30s），显式越界则报错：
// 一个 concurrency=1e8 的请求不能先分配 1e8 槽的 channel 再拒绝。
func normalizePerfRequest(req *TestRequest) error {
	if req.Concurrency <= 0 {
		req.Concurrency = perfDefaultConcurrency
	}
	if req.DurationSec <= 0 {
		req.DurationSec = perfDefaultDurationSec
	}
	if req.TestType == "" {
		req.TestType = "stress"
	}
	if req.Concurrency > perfMaxConcurrency {
		return fmt.Errorf("%w：concurrency 必须在 1..%d", ErrPerfParamInvalid, perfMaxConcurrency)
	}
	if req.DurationSec > perfMaxDurationSec {
		return fmt.Errorf("%w：duration_sec 必须在 1..%d", ErrPerfParamInvalid, perfMaxDurationSec)
	}
	if strings.TrimSpace(req.TargetURL) == "" {
		return fmt.Errorf("%w：target_url 必填", ErrPerfParamInvalid)
	}
	if err := perfValidateTargetURL(req.TargetURL); err != nil {
		return fmt.Errorf("%w：target_url 校验失败: %v", ErrPerfParamInvalid, err)
	}
	return nil
}

// RunTest 执行压测
//
// 这是一个真实的有界 HTTP 探针：每个 worker 对 target_url 发 GET，记录真实
// 状态码与耗时；不再生成随机延迟/错误率这样的「模拟测量值」。target_url 在
// 建记录之前通过 urlguard 校验（http/https + 公网 DNS），运行期由
// GuardedTransport 在拨号期复校。
func (s *PerformanceTestService) RunTest(ctx context.Context, req TestRequest) (*model.PerformanceTestResult, error) {
	if err := normalizePerfRequest(&req); err != nil {
		return nil, err
	}

	record := &model.PerformanceTestResult{
		TestName:    req.TestName,
		TargetURL:   req.TargetURL,
		TestType:    req.TestType,
		Concurrency: req.Concurrency,
		DurationSec: req.DurationSec,
		Status:      "running",
		StartedAt:   ptrTime(time.Now()),
	}
	if err := s.repo.Create(ctx, record); err != nil {
		return nil, err
	}

	// SafeGoDetached：压测由 API 触发的长跑任务，panic 不能击穿进程；
	// 用 Detached（WithoutCancel）而非 Background——租户 Value 必须随行，否则
	// executeTest 的终态回写在租户模式被「需要租户上下文」闸拒（结果永不落库）。
	// 硬超时 = 压测时长 + 回写余量，保证终态 UPDATE 有窗口完成。
	timeout := time.Duration(req.DurationSec)*time.Second + perfTerminalGrace
	utils.SafeGoDetached(ctx, "ops.performance_test.execute", timeout, func(dctx context.Context) {
		s.executeTest(dctx, record.ID, req)
	})

	return record, nil
}

func (s *PerformanceTestService) executeTest(ctx context.Context, recordID uint, req TestRequest) {
	var total, success, fail int64
	latencies := make([]float64, 0, 1024)
	var mu sync.Mutex

	started := time.Now()
	deadline := started.Add(time.Duration(req.DurationSec) * time.Second)
	client := perfNewHTTPClient()
	sem := make(chan struct{}, req.Concurrency)
	var wg sync.WaitGroup
	canceled := false

loop:
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			canceled = true
			break loop
		default:
		}
		// 信号量获取也必须能被 ctx 打断：并发已满时不能无限阻塞在 send 上。
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			canceled = true
			break loop
		}
		wg.Add(1)
		utils.SafeGo(ctx, "ops.performance_test.worker", func(ctx context.Context) {
			defer wg.Done()
			defer func() { <-sem }()

			reqHTTP, err := http.NewRequestWithContext(ctx, http.MethodGet, req.TargetURL, nil)
			if err != nil {
				atomic.AddInt64(&total, 1)
				atomic.AddInt64(&fail, 1)
				return
			}
			reqStart := time.Now()
			resp, err := client.Do(reqHTTP)
			latency := float64(time.Since(reqStart).Microseconds()) / 1000 // ms
			atomic.AddInt64(&total, 1)
			if err != nil {
				atomic.AddInt64(&fail, 1)
			} else {
				// 有界读空 body，避免连接无法复用；状态码 >=400 记为失败。
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, perfMaxDrainBytes))
				_ = resp.Body.Close()
				if resp.StatusCode >= http.StatusBadRequest {
					atomic.AddInt64(&fail, 1)
				} else {
					atomic.AddInt64(&success, 1)
				}
			}

			mu.Lock()
			if len(latencies) < perfMaxLatencySample {
				latencies = append(latencies, latency)
			}
			mu.Unlock()
		})
	}
	wg.Wait()

	if ctx.Err() != nil {
		canceled = true
	}

	sort.Float64s(latencies)
	p50 := percentile(latencies, 50)
	p95 := percentile(latencies, 95)
	p99 := percentile(latencies, 99)
	avg := average(latencies)
	elapsed := time.Since(started).Seconds()
	if elapsed <= 0 {
		elapsed = 1e-9
	}
	qps := float64(total) / elapsed // 实测时长，不是请求里的 duration_sec 名义值
	errRate := 0.0
	if total > 0 {
		errRate = float64(fail) / float64(total) * 100
	}

	status := "completed"
	errorMessage := ""
	if canceled {
		status = "failed"
		errorMessage = "压测被取消或超时，以下为部分样本"
	}

	updates := map[string]any{
		"status":         status,
		"total_requests": total,
		"success_count":  success,
		"error_count":    fail,
		"qps":            qps,
		"latency_p50":    p50,
		"latency_p95":    p95,
		"latency_p99":    p99,
		"latency_avg":    avg,
		"error_rate":     errRate,
		"completed_at":   time.Now(),
		"details":        sysmodel.JSONMap{"mode": "http_probe", "sampled": len(latencies)},
	}
	if errorMessage != "" {
		updates["error_message"] = errorMessage
	}

	// 终态回写必须携带租户 Value（WithoutCancel 保留 Value、去掉取消/超时），
	// 且错误不能吞：先重试一次，仍失败则尽力把行标成 failed，避免永久 running。
	writeCtx := context.WithoutCancel(ctx)
	if err := s.repo.UpdateFields(writeCtx, recordID, updates); err != nil {
		logger.Errorf("[ops] 压测结果落库失败 id=%d: %v", recordID, err)
		time.Sleep(100 * time.Millisecond)
		if err = s.repo.UpdateFields(writeCtx, recordID, updates); err != nil {
			logger.Errorf("[ops] 压测结果重试落库仍失败 id=%d: %v", recordID, err)
			if ferr := s.repo.UpdateFields(writeCtx, recordID, map[string]any{
				"status":        "failed",
				"error_message": "压测结果落库失败，请重试或联系管理员",
				"completed_at":  time.Now(),
			}); ferr != nil {
				logger.Errorf("[ops] 压测失败态回写仍失败 id=%d: %v", recordID, ferr)
			}
		}
	}
}

// GetResult 获取压测结果（ctx 必传：performance_test_results 是租户表，
// 裸 Background 会被租户闸拒成 500——2026-11-13 api_verify 实测）
func (s *PerformanceTestService) GetResult(ctx context.Context, id uint) (*model.PerformanceTestResult, error) {
	return s.repo.GetByID(ctx, id)
}

// ListResults 列出压测历史（ctx 必传，同 GetResult）
func (s *PerformanceTestService) ListResults(ctx context.Context, page, pageSize int) ([]*model.PerformanceTestResult, int64, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	if page <= 0 {
		page = 1
	}
	return s.repo.List(ctx, page, pageSize)
}

func percentile(data []float64, p int) float64 {
	if len(data) == 0 {
		return 0
	}
	idx := int(math.Ceil(float64(p)/100*float64(len(data)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(data) {
		idx = len(data) - 1
	}
	return data[idx]
}

func average(data []float64) float64 {
	if len(data) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range data {
		sum += v
	}
	return sum / float64(len(data))
}

func ptrTime(t time.Time) *time.Time { return &t }

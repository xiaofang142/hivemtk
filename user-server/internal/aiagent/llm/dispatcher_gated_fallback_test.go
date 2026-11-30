package llm

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

// dispatcher 源码读取 helper：从测试文件所在目录定位，避免依赖 go test 的工作目录。
func llmTestSourceDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller 失败，无法定位 llm 源码目录")
	}
	return filepath.Dir(file)
}

func readLLMSource(t *testing.T, name string) string {
	t.Helper()
	buf, err := os.ReadFile(filepath.Join(llmTestSourceDir(t), name))
	if err != nil {
		t.Fatalf("读取源码 %s 失败: %v", name, err)
	}
	return string(buf)
}

// funcBodyFromSource 取顶层函数（行首 func）的完整源码片段，用于静态判据。
func funcBodyFromSource(t *testing.T, src, funcName string) string {
	t.Helper()
	lines := strings.Split(src, "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "func ") && strings.Contains(line, funcName+"(") {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("源码中找不到函数 %s", funcName)
	}
	for i := start + 1; i < len(lines); i++ {
		if lines[i] == "}" {
			return strings.Join(lines[start:i+1], "\n")
		}
	}
	t.Fatalf("函数 %s 缺少结束括号", funcName)
	return ""
}

// TestGatedFallback_TenantIsolation 钉死 F-S069-03：主候选全部不可用时，
// 兜底候选仍须过租户闸门。高分的 tenant 7 provider 不能被 tenant 8 的请求选中，
// 即便它排在 fallbackCandidates 的第一位。
func TestGatedFallback_TenantIsolation(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	d := newDispatcherBase(nil)
	d.providers["high-score-tenant7"] = &ProviderConfig{
		Name: "high-score-tenant7", TenantID: 7, Enabled: true,
		QualityScore: 0.99, Source: "self", Model: "m",
	}
	d.providers["low-score-tenant8"] = &ProviderConfig{
		Name: "low-score-tenant8", TenantID: 8, Enabled: true,
		QualityScore: 0.50, Source: "self", Model: "m",
	}
	route := &ScenarioRoute{Scenario: ScenarioSOPReply}

	// 前置断言：裸排序确实把跨租户的高分候选排在第一位。
	if first := d.fallbackCandidates(route)[0]; first != "high-score-tenant7" {
		t.Fatalf("前置条件失败：期望裸候选首选 high-score-tenant7，实际 %q", first)
	}

	ctx8 := tenant.WithTenantID(context.Background(), 8)
	if got := d.pickGatedFallback(ctx8, route); got != "low-score-tenant8" {
		t.Fatalf("tenant 8 请求只能兜底到本租户 provider，实际=%q", got)
	}

	ctx7 := tenant.WithTenantID(context.Background(), 7)
	if got := d.pickGatedFallback(ctx7, route); got != "high-score-tenant7" {
		t.Fatalf("tenant 7 请求应兜底到本租户高分 provider，实际=%q", got)
	}
}

// TestGatedFallback_CircuitBreakerNotBypassed 钉死「没有主候选」不得绕过熔断：
// tenant 8 的 provider 熔断后，跨租户的 tenant 7 provider 仍不可见，兜底必须为空。
func TestGatedFallback_CircuitBreakerNotBypassed(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	previousFailover := globalFailover
	globalFailover = &ProviderFailover{
		health: map[string]*ProviderHealth{
			"low-score-tenant8": {
				ProviderName:     "low-score-tenant8",
				Status:           ProviderStatusDown,
				CircuitOpenUntil: time.Now().Add(time.Minute),
			},
		},
		config: DefaultFailoverConfig(),
	}
	t.Cleanup(func() { globalFailover = previousFailover })

	d := newDispatcherBase(nil)
	d.providers["high-score-tenant7"] = &ProviderConfig{
		Name: "high-score-tenant7", TenantID: 7, Enabled: true,
		QualityScore: 0.99, Source: "self", Model: "m",
	}
	d.providers["low-score-tenant8"] = &ProviderConfig{
		Name: "low-score-tenant8", TenantID: 8, Enabled: true,
		QualityScore: 0.50, Source: "self", Model: "m",
	}

	ctx := tenant.WithTenantID(context.Background(), 8)
	if got := d.pickGatedFallback(ctx, &ScenarioRoute{Scenario: ScenarioSOPReply}); got != "" {
		t.Fatalf("熔断后兜底必须为空（不得绕过熔断或租户闸门），实际=%q", got)
	}
}

// TestGatedFallback_SourcePinsAllGates 静态判据：动态用例可能被环境差异掩盖，
// 这里直接钉死四道闸门的实现位置与调用点，防止回退成裸 pickEnabledFallback。
func TestGatedFallback_SourcePinsAllGates(t *testing.T) {
	body := funcBodyFromSource(t, readLLMSource(t, "dispatcher_dispatch.go"), "pickGatedFallback")
	for _, gate := range []string{
		"d.fallbackCandidates(route)",
		"ProviderVisibleToTenant(",
		"IsPlatformProxyConfigured(",
		"IsCircuitOpen(",
		"allowRequest(",
	} {
		if !strings.Contains(body, gate) {
			t.Errorf("pickGatedFallback 缺少闸门调用: %s", gate)
		}
	}

	dispatcherSrc := readLLMSource(t, "dispatcher.go")
	if !strings.Contains(dispatcherSrc, "d.pickGatedFallback(ctx, activeRoute)") {
		t.Error("dispatcher.go 主链路必须调用 pickGatedFallback")
	}
	if strings.Contains(dispatcherSrc, "pickEnabledFallback(") {
		t.Error("dispatcher.go 不得回退调用裸 pickEnabledFallback")
	}
}

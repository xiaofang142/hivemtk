package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

// newQQBaseParamStub 直接构造带缓存值的 ConfigParamService（与 QQAPIBaseURLOverrideForTest
// 同样的装配形状），不调用那个 helper——它会把 validator 缝关掉，正好把这个用例想验的
// 运行期复校绕过。
func newQQBaseParamStub(base string) *ConfigParamService {
	return &ConfigParamService{
		cache:  map[string]paramEntry{"channelbot.qq_api_base_url": {value: base, expiresAt: time.Now().Add(time.Hour)}},
		loaded: map[string]bool{},
		nowFn:  time.Now,
	}
}

// TestQQAPIBaseOverrideRejectsPrivateDestination 锁住读口 fail-closed：
// 写口拦租户写，但存量覆盖行可能绕过写口落库；读口必须把私网/元数据地址挡在
// core.WithBaseURL 之前，否则一次发消息就能带着 AppSecret 打向内网。
func TestQQAPIBaseOverrideRejectsPrivateDestination(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() {
		SetGlobalForTest(nil)
		tenant.SetMode(tenant.ModeOff)
	})
	for _, base := range []string{
		"http://127.0.0.1:9",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1",
		"", // 空值照旧回官方域名
	} {
		SetGlobalForTest(newQQBaseParamStub(base))
		if got := qqAPIBaseOverride(context.Background()); got != "" {
			t.Errorf("非法/空 API 基址 %q 必须回落空串（官方域名），实际 %q", base, got)
		}
	}
}

// TestQQAPIProductionSeamsAreStrict 锁住"测试缝默认严格"：
// 上面的出站测试会把两个缝临时放宽，本用例确保生产默认值没被带软，
// 且拨号期复校 / 禁跟随重定向两道防线仍在。
func TestQQAPIProductionSeamsAreStrict(t *testing.T) {
	// 出站用例会临时替换 client 单例；这里显式用严格工厂重置后再断言，
	// 避免上一用例的 cleanup 未跑时误判，同时不伪造防线（工厂默认就是严格档）。
	origClient := qqAPIHTTPClient
	qqAPIHTTPClient = newQQAPIHTTPClient()
	t.Cleanup(func() { qqAPIHTTPClient = origClient })

	if err := validateQQAPIBaseURL("http://127.0.0.1"); err == nil {
		t.Error("默认 validator 必须拒绝私网地址（生产缝被测试改软了）")
	}
	client := qqAPIHTTPClient
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("生产 client 的 Transport 必须是 *http.Transport，实际 %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Error("生产 client 必须不设 Proxy（拨号期复校不能被代理跳板绕过）")
	}
	if err := client.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
		t.Errorf("生产 client 必须禁跟随重定向，实际 %v", err)
	}
}

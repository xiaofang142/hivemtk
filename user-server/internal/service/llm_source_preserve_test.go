package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
)

// 回归：前端"启用/停用"开关只发 {enabled}，绝不能把平台下发的 provider
// 降级成"自带 Key"。
//
// 事故链（第一版实现）：
//   UpdateModel 构造新 ProviderConfig 时没有带 Source → 落库 source 为空串
//   → ProviderSource() 判成 self
//   → 平台垫资 provider 的 Key 根本不在商户侧（平台不下发，ADR-M7）
//   → 此后每次调用必然 401，而用户做的事只是点了一下"启用"开关。
//
// 判据放在**真实的 UpdateModel** 上，而不是只测取值语义：
// 上一版的用例只验了 ProviderConfig 的字段语义，UpdateModel 里少赋一个字段
// 它照样绿 —— 而事故恰恰发生在赋值那一行。

func TestUpdateModelPreservesPlatformSource(t *testing.T) {
	d := llm.NewDispatcher(llm.NewLLMService())
	d.AddProvider(llm.ProviderConfig{
		Name: "plat", Model: "gpt-4o", DisplayName: "平台模型",
		Source: "platform", PlanCode: "P1",
		CostPer1kInput: 0.5, CostPer1kOutput: 3,
		Enabled: true, QualityScore: 0.9,
	})
	svc := &LLMRoutingService{dispatcher: d}

	// 前端只发 enabled（其余字段全是零值）
	err := svc.UpdateModel(context.Background(), "plat", LLMProviderInfo{
		Name:    "plat",
		Enabled: false,
	})
	if err != nil {
		// 落库失败（测试库未初始化）是可接受的，只要更新后的内存态已正确 ——
		// 出问题的那一行就在内存态的构造里。
		t.Logf("UpdateModel 返回（测试环境无库）：%v", err)
	}

	got := d.GetAllProviders()
	var p llm.ProviderConfig
	for _, x := range got {
		if x.Name == "plat" {
			p = x
		}
	}
	if p.Name == "" {
		t.Fatal("更新后 provider 不存在")
	}
	if !p.IsPlatformProvider() {
		t.Error("仅切 enabled 后 provider 被降级成了 self：此后每次调用必 401")
	}
	if p.PlanCode != "P1" {
		t.Errorf("套餐号丢失：%q", p.PlanCode)
	}
	if p.EffectiveInputCostPer1k() != 0.5 || p.EffectiveOutputCostPer1k() != 3 {
		t.Errorf("分列单价丢失：in=%v out=%v",
			p.EffectiveInputCostPer1k(), p.EffectiveOutputCostPer1k())
	}
	if p.Enabled {
		t.Error("enabled 未生效")
	}
}

func TestCreateModelRejectsUndeclaredPlatformSource(t *testing.T) {
	d := llm.NewDispatcher(llm.NewLLMService())
	svc := &LLMRoutingService{dispatcher: d}

	err := svc.CreateModel(context.Background(), LLMProviderInfo{
		Name:         "fake",
		Model:        "x",
		BaseURL:      "https://api.example.com",
		APIKey:       "sk-" + "fake",
		Source:       "platform",
		Enabled:      true,
		QualityScore: 0.5,
		MaxRPM:       10,
	})
	if err == nil {
		t.Fatal("未下发的 platform 来源模型必须被拒绝")
	}
	for _, p := range d.GetAllProviders() {
		if p.Name == "fake" {
			t.Fatal("拒绝后不得写入内存路由表")
		}
	}
}

func TestDirectAccountsMergeExistingKeys(t *testing.T) {
	accounts, err := directAccountsFromInfo(LLMProviderInfo{
		Accounts: []LLMProviderAccountInfo{
			{BaseURL: "https://api.example.com/v1", Model: "m1", QPS: 3, Burst: 5, MaxConcurrency: 2, Weight: 4},
			{BaseURL: "https://api2.example.com/v1", Model: "m2", APIKey: "sk-second", APIType: "openai"},
		},
	}, []llm.LLMProviderAccount{
		{BaseURL: "https://api.example.com/v1", Model: "m1", APIKey: "sk-first", APIType: "openai"},
	})
	if err != nil {
		t.Fatalf("normalize accounts: %v", err)
	}
	if len(accounts) != 2 || accounts[0].APIKey != "sk-first" || accounts[1].APIKey != "sk-second" {
		t.Fatalf("accounts mismatch: %+v", accounts)
	}
	if accounts[0].APIType != "openai" || accounts[0].QPS != 3 || accounts[0].Burst != 5 || accounts[0].MaxConcurrency != 2 || accounts[0].Weight != 4 {
		t.Fatalf("account fields mismatch: %+v", accounts[0])
	}
}

func TestNormalizeProviderAccountsOnlyInheritsSameEndpoint(t *testing.T) {
	existing := []llm.LLMProviderAccount{
		{BaseURL: "https://api.example.com/v1", Model: "m1", APIKey: "sk-first", APIType: "openai"},
	}

	accounts, err := normalizeProviderAccounts([]LLMProviderAccountInfo{
		{BaseURL: "https://api2.example.com/v1", Model: "m2"},
	}, existing)
	if err != nil {
		t.Fatalf("normalize changed endpoint: %v", err)
	}
	if accounts[0].APIKey != "" {
		t.Fatalf("changed endpoint inherited old key by index: %+v", accounts[0])
	}

	accounts, err = normalizeProviderAccounts([]LLMProviderAccountInfo{
		{BaseURL: "https://api.example.com/v1", Model: "m2"},
	}, existing)
	if err != nil {
		t.Fatalf("normalize changed model: %v", err)
	}
	if accounts[0].APIKey != "" {
		t.Fatalf("changed model inherited old key: %+v", accounts[0])
	}

	accounts, err = normalizeProviderAccounts([]LLMProviderAccountInfo{
		{BaseURL: "https://api.example.com/v1", Model: "m1"},
		{BaseURL: "https://api.example.com/v1", Model: "m1"},
	}, existing)
	if err != nil {
		t.Fatalf("normalize same endpoint: %v", err)
	}
	if accounts[0].APIKey != "sk-first" || accounts[1].APIKey != "" {
		t.Fatalf("same endpoint key should be assigned once: %+v", accounts)
	}

	accounts, err = normalizeProviderAccounts([]LLMProviderAccountInfo{
		{BaseURL: "https://api2.example.com/v1", Model: "m2"},
		{BaseURL: "https://api.example.com/v1", Model: "m1"},
	}, existing)
	if err != nil {
		t.Fatalf("normalize reordered accounts: %v", err)
	}
	if accounts[0].APIKey != "" || accounts[1].APIKey != "sk-first" {
		t.Fatalf("reordered accounts mismatch: %+v", accounts)
	}

	accounts, err = normalizeProviderAccounts([]LLMProviderAccountInfo{
		{BaseURL: "https://api.example.com/v1", Model: "m1", APIKey: APIKeyClearSentinel},
	}, existing)
	if err != nil {
		t.Fatalf("normalize clear sentinel: %v", err)
	}
	if accounts[0].APIKey != "" {
		t.Fatalf("clear sentinel did not clear key: %+v", accounts[0])
	}
}

func TestDirectAccountsLegacyEndpointChangeClearsKey(t *testing.T) {
	existing := []llm.LLMProviderAccount{
		{BaseURL: "https://api.example.com/v1", Model: "m1", APIKey: "sk-first", APIType: "openai"},
	}

	accounts, err := directAccountsFromInfo(LLMProviderInfo{
		BaseURL: "https://api2.example.com/v1",
		Model:   "m2",
		APIType: "openai",
	}, existing)
	if err != nil {
		t.Fatalf("legacy endpoint change: %v", err)
	}
	if accounts[0].BaseURL != "https://api2.example.com/v1" || accounts[0].Model != "m2" || accounts[0].APIKey != "" {
		t.Fatalf("legacy endpoint change leaked key: %+v", accounts[0])
	}

	accounts, err = directAccountsFromInfo(LLMProviderInfo{
		BaseURL: "https://api.example.com/v1",
		Model:   "m1",
		APIType: "openai",
	}, existing)
	if err != nil {
		t.Fatalf("legacy same endpoint: %v", err)
	}
	if accounts[0].APIKey != "sk-first" {
		t.Fatalf("legacy same endpoint should preserve key: %+v", accounts[0])
	}
}

func TestUpdateModelNoFCUsesPointerPresence(t *testing.T) {
	d := llm.NewDispatcher(llm.NewLLMService())
	d.AddProvider(llm.ProviderConfig{
		Name:    "plat",
		Model:   "gpt-4o",
		Source:  "platform",
		Enabled: true,
		NoFC:    true,
	})
	svc := &LLMRoutingService{dispatcher: d}
	boolean := func(value bool) *bool { return &value }

	if err := svc.UpdateModel(context.Background(), "plat", LLMProviderInfo{Enabled: true, NoFC: boolean(false)}); err != nil {
		t.Logf("UpdateModel returned without database: %v", err)
	}
	for _, provider := range d.GetAllProviders() {
		if provider.Name == "plat" && provider.NoFC {
			t.Fatalf("explicit false did not disable NoFC: %+v", provider)
		}
	}
	if err := svc.UpdateModel(context.Background(), "plat", LLMProviderInfo{Enabled: true, NoFC: boolean(true)}); err != nil {
		t.Logf("UpdateModel returned without database: %v", err)
	}
	if err := svc.UpdateModel(context.Background(), "plat", LLMProviderInfo{Enabled: true}); err != nil {
		t.Logf("UpdateModel returned without database: %v", err)
	}
	for _, provider := range d.GetAllProviders() {
		if provider.Name == "plat" && !provider.NoFC {
			t.Fatalf("omitted NoFC did not preserve old value: %+v", provider)
		}
	}
}

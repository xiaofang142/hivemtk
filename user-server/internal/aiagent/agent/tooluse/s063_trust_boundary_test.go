package tooluse

// S063 回归测试（F-S063-01/02/03/04/05）。
//
// 这些用例锁定的是"信任边界"本身，不是某次实现细节：
//   - 执行主体（user_id）只能来自服务端 ToolContext，模型参数只能重复它；
//   - 域名白名单 / 写确认只能由服务端策略收窄，不能被模型放宽；
//   - 订单/售后查询在绑定客户后不能返回他人数据（任何分支）；
//   - 高危写走审批门（WithApproval 不再是无操作包装）；
//   - 半开熔断探针被取消/超时后不会把工具永久卡在 half_open；
//   - LLM 派发的 preflight 与 Execute 使用同一套租户解析。

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/agent/portcontract"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// ---------- F-S063-01：浏览器会话工具的信任边界 ----------

func TestS063_BrowserSessionOpen_ModelUserIDMismatchRejected(t *testing.T) {
	port := &fakeSessionPort{}
	SetBrowserSessionPort(port)
	defer SetBrowserSessionPort(nil)
	tool := NewBrowserSessionOpenTool(BrowserToolDeps{})

	res, _ := tool.Execute(actorCtx(3), map[string]any{
		"user_id": 99, "domains": []any{"example.com"},
	})
	if res.Success {
		t.Fatal("模型指定的 user_id 与执行主体不一致时必须拒绝")
	}
	if port.opened != nil {
		t.Fatalf("被拒的调用不得到达浏览器端口: %+v", port.opened)
	}

	// 模型"重复"服务端主体是允许的（旧客户端兼容），但主体仍以 ctx 为准。
	res, _ = tool.Execute(actorCtx(3), map[string]any{
		"user_id": 3, "domains": []any{"example.com"},
	})
	if !res.Success || port.opened == nil || port.opened.UserID != 3 {
		t.Fatalf("重复主体应放行且端口 UserID=3: res=%+v opened=%+v", res, port.opened)
	}
}

func TestS063_BrowserSessionTools_RequireActor(t *testing.T) {
	port := &fakeSessionPort{}
	SetBrowserSessionPort(port)
	defer SetBrowserSessionPort(nil)

	// 无 ToolContext：模型自带的 user_id 不构成身份 → 全部拒绝。
	cases := []struct {
		name string
		tool Tool
		args map[string]any
	}{
		{"open", NewBrowserSessionOpenTool(BrowserToolDeps{}), map[string]any{"user_id": 7, "domains": []any{"example.com"}}},
		{"act", NewBrowserActTool(BrowserToolDeps{}), map[string]any{"user_id": 7, "session_id": 2, "ops": []any{}}},
		{"observe", NewBrowserObserveTool(BrowserToolDeps{}), map[string]any{"user_id": 7, "session_id": 2}},
		{"finish", NewBrowserSessionFinishTool(BrowserToolDeps{}), map[string]any{"user_id": 7, "session_id": 2}},
	}
	for _, c := range cases {
		res, _ := c.tool.Execute(context.Background(), c.args)
		if res.Success {
			t.Errorf("%s：无服务端执行主体却放行了模型指定的 user_id", c.name)
		}
	}
	if port.opened != nil || port.acted != nil || port.observed != nil {
		t.Fatal("无主体调用不得到达浏览器端口")
	}
}

func TestS063_BrowserSessionOpen_WildcardRequiresServerPolicy(t *testing.T) {
	port := &fakeSessionPort{}
	SetBrowserSessionPort(port)
	defer SetBrowserSessionPort(nil)
	tool := NewBrowserSessionOpenTool(BrowserToolDeps{})

	saved := GetBrowserToolPolicy()
	defer SetBrowserToolPolicy(saved)

	SetBrowserToolPolicy(BrowserToolPolicy{WriteConfirm: "require"})
	res, _ := tool.Execute(actorCtx(3), map[string]any{"domains": []any{"*"}})
	if res.Success || port.opened != nil {
		t.Fatal("服务端策略未放行任意站点时，模型不得使用 domains=[\"*\"]")
	}

	SetBrowserToolPolicy(BrowserToolPolicy{AllowWildcard: true, WriteConfirm: "require"})
	res, _ = tool.Execute(actorCtx(3), map[string]any{"domains": []any{"*"}})
	if !res.Success || port.opened == nil {
		t.Fatalf("服务端策略显式允许 \"*\" 时应放行: %+v", res)
	}
}

func TestS063_BrowserSessionOpen_DomainNarrowingOnly(t *testing.T) {
	port := &fakeSessionPort{}
	SetBrowserSessionPort(port)
	defer SetBrowserSessionPort(nil)
	tool := NewBrowserSessionOpenTool(BrowserToolDeps{})

	saved := GetBrowserToolPolicy()
	defer SetBrowserToolPolicy(saved)
	SetBrowserToolPolicy(BrowserToolPolicy{AllowedDomains: []string{"example.com"}, WriteConfirm: "require"})

	// 子域 = 收窄，允许。
	res, _ := tool.Execute(actorCtx(3), map[string]any{"domains": []any{"a.example.com"}})
	if !res.Success || port.opened == nil || len(port.opened.Policy.Domains) != 1 || port.opened.Policy.Domains[0] != "a.example.com" {
		t.Fatalf("策略内的子域应放行: res=%+v opened=%+v", res, port.opened)
	}

	// 越界域 = 扩大范围，拒绝。
	port.opened = nil
	res, _ = tool.Execute(actorCtx(3), map[string]any{"domains": []any{"evil.com"}})
	if res.Success || port.opened != nil {
		t.Fatal("策略白名单之外的域名必须拒绝")
	}
}

func TestS063_BrowserSessionOpen_ConfirmCannotBeDowngraded(t *testing.T) {
	port := &fakeSessionPort{}
	SetBrowserSessionPort(port)
	defer SetBrowserSessionPort(nil)
	tool := NewBrowserSessionOpenTool(BrowserToolDeps{})

	saved := GetBrowserToolPolicy()
	defer SetBrowserToolPolicy(saved)

	SetBrowserToolPolicy(BrowserToolPolicy{WriteConfirm: "require"})
	res, _ := tool.Execute(actorCtx(3), map[string]any{
		"domains": []any{"example.com"}, "write_confirm": "none",
	})
	if !res.Success || port.opened == nil {
		t.Fatalf("调用应成功但确认模式被夹到 require: %+v", res)
	}
	if port.opened.Policy.WriteConfirm != "require" {
		t.Fatalf("模型不得把 write_confirm 降为 none，got %q", port.opened.Policy.WriteConfirm)
	}

	// 服务端策略显式 none 时才允许 none（模型无权自行放宽）。
	SetBrowserToolPolicy(BrowserToolPolicy{WriteConfirm: "none"})
	port.opened = nil
	res, _ = tool.Execute(actorCtx(3), map[string]any{
		"domains": []any{"example.com"}, "write_confirm": "none",
	})
	if !res.Success || port.opened == nil || port.opened.Policy.WriteConfirm != "none" {
		t.Fatalf("服务端策略 none 时应允许 none: res=%+v", res)
	}
}

// ---------- F-S063-02：订单/售后查询的买家归属 ----------

type s063CustomerStore struct {
	byID map[string]*model.Customer
}

func (s *s063CustomerStore) FindByIdentity(context.Context, string, string, string, string) (*model.Customer, error) {
	return nil, errors.New("not found")
}
func (s *s063CustomerStore) GetByXiaohongshuID(context.Context, string) (*model.Customer, error) {
	return nil, errors.New("not found")
}
func (s *s063CustomerStore) GetByID(_ context.Context, id string) (*model.Customer, error) {
	if c, ok := s.byID[id]; ok {
		return c, nil
	}
	return nil, errors.New("not found")
}
func (s *s063CustomerStore) Update(context.Context, *model.Customer) error { return nil }
func (s *s063CustomerStore) SearchByFilter(context.Context, CustomerSegmentFilter) ([]*model.Customer, int64, error) {
	return nil, 0, nil
}

type s063OrderPort struct {
	byID       map[string]*portcontract.OrderView
	byCustomer []*portcontract.OrderView
}

func (p *s063OrderPort) LookupByOrderID(_ context.Context, _, orderID string) (*portcontract.OrderView, error) {
	if v, ok := p.byID[orderID]; ok {
		return v, nil
	}
	return nil, nil
}
func (p *s063OrderPort) LookupByCustomer(context.Context, string, string) ([]*portcontract.OrderView, error) {
	return p.byCustomer, nil
}

type s063AfterSalePort struct {
	views []*portcontract.AfterSaleView
}

func (p *s063AfterSalePort) Create(context.Context, *portcontract.AfterSaleRequest) (*portcontract.AfterSaleView, error) {
	return nil, nil
}
func (p *s063AfterSalePort) Query(context.Context, string, string, string) ([]*portcontract.AfterSaleView, error) {
	return p.views, nil
}

func s063BoundCtx() context.Context {
	return WithToolContext(context.Background(), &ToolContext{CustomerID: "cust-A"})
}

func s063OrderDeps(port *s063OrderPort) BusinessToolDeps {
	return BusinessToolDeps{
		Order:         port,
		CustomerStore: &s063CustomerStore{byID: map[string]*model.Customer{"cust-A": {ID: "cust-A", Name: "Alice", Phone: "13800000001"}}},
	}
}

func TestS063_OrderLookup_RejectsOtherCustomersPhone(t *testing.T) {
	port := &s063OrderPort{byCustomer: []*portcontract.OrderView{
		{OrderID: "A1", UserPhone: "13800000001", UserName: "Alice"},
		{OrderID: "B1", UserPhone: "13800000002", UserName: "Bob"},
	}}
	tool := NewOrderLookupTool(s063OrderDeps(port))

	res, _ := tool.Execute(s063BoundCtx(), map[string]any{"phone": "13800000002"})
	if !res.Success {
		t.Fatalf("拒绝不应是执行错误: %+v", res)
	}
	if data, _ := res.Data.(map[string]any); data == nil || data["count"] != 0 {
		t.Fatalf("查询他人手机号必须返回 0 行: %+v", res.Data)
	}
}

func TestS063_OrderLookup_FiltersRowsNotOwned(t *testing.T) {
	port := &s063OrderPort{byCustomer: []*portcontract.OrderView{
		{OrderID: "A1", UserPhone: "13800000001", UserName: "Alice"},
		{OrderID: "B1", UserPhone: "13800000002", UserName: "Bob"},
	}}
	tool := NewOrderLookupTool(s063OrderDeps(port))

	res, _ := tool.Execute(s063BoundCtx(), map[string]any{"phone": "13800000001"})
	if !res.Success {
		t.Fatalf("查询失败: %+v", res)
	}
	data, _ := res.Data.(map[string]any)
	orders, _ := data["orders"].([]*portcontract.OrderView)
	if data["count"] != 1 || len(orders) != 1 || orders[0].OrderID != "A1" {
		t.Fatalf("必须只返回绑定客户的订单: %+v", data)
	}
}

func TestS063_AfterSaleQuery_RejectsOtherCustomersPhone(t *testing.T) {
	port := &s063AfterSalePort{views: []*portcontract.AfterSaleView{
		{ID: 1, OrderID: "A1", CustomerPhone: "13800000001", CustomerName: "Alice"},
	}}
	deps := s063OrderDeps(&s063OrderPort{})
	deps.AfterSale = port
	tool := NewAfterSaleQueryTool(deps)

	res, _ := tool.Execute(s063BoundCtx(), map[string]any{"customer_phone": "13800000002"})
	if !res.Success {
		t.Fatalf("拒绝不应是执行错误: %+v", res)
	}
	data, _ := res.Data.(map[string]any)
	if data == nil || data["count"] != 0 {
		t.Fatalf("查询他人售后退款必须返回 0 行: %+v", res.Data)
	}
}

func TestS063_AfterSaleQuery_FiltersByOrderIDBranch(t *testing.T) {
	port := &s063AfterSalePort{views: []*portcontract.AfterSaleView{
		{ID: 1, OrderID: "B1", CustomerPhone: "13800000002", CustomerName: "Bob"},
	}}
	deps := s063OrderDeps(&s063OrderPort{})
	deps.AfterSale = port
	tool := NewAfterSaleQueryTool(deps)

	res, _ := tool.Execute(s063BoundCtx(), map[string]any{"order_id": "B1"})
	if !res.Success {
		t.Fatalf("查询失败: %+v", res)
	}
	data, _ := res.Data.(map[string]any)
	if data == nil || data["count"] != 0 {
		t.Fatalf("order_id 分支同样必须过滤他人售后单: %+v", res.Data)
	}
}

// ---------- F-S063-03：高危写审批不再是无操作包装 ----------

func s063HighWriteTool(name string) *countingTool {
	return &countingTool{BaseTool: BaseTool{NameVal: name, CategoryVal: CategoryBusiness, RiskVal: RiskHighWrite}}
}

func TestS063_WithApproval_GatesHighRiskWrite(t *testing.T) {
	tool := s063HighWriteTool("aftersale.create")
	wrapped := WithApprovalChecker(tool, denyAllApprovalChecker{})

	if !IsApprovalWrapped(wrapped) {
		t.Fatal("高危写的审批包装必须被识别为在位")
	}
	_, err := wrapped.Execute(WithToolContext(context.Background(), &ToolContext{CallerID: "op-1"}), map[string]any{})
	if !errors.Is(err, ErrApprovalDenied) {
		t.Fatalf("高危写必须走审批（旧实现从不询问），err=%v", err)
	}
	if tool.calls != 0 {
		t.Fatalf("被审批拒绝的工具不得执行，calls=%d", tool.calls)
	}

	allowed := WithApprovalChecker(tool, AllowAllChecker{})
	res, err := allowed.Execute(WithToolContext(context.Background(), &ToolContext{CallerID: "op-1"}), map[string]any{})
	if err != nil || !res.Success || tool.calls != 1 {
		t.Fatalf("已批准的高危写应执行: err=%v res=%+v calls=%d", err, res, tool.calls)
	}
}

func TestS063_WithApproval_NonGatedToolIsNotClaimedAsWrapped(t *testing.T) {
	readonly := &countingTool{BaseTool: BaseTool{NameVal: "customer.get", CategoryVal: CategoryCustomer, RiskVal: RiskReadonly}}
	wrapped := WithApproval(readonly)
	if IsApprovalWrapped(wrapped) {
		t.Fatal("不会裁决的包装不得报告为审批面在位（治理断言假绿）")
	}
}

func TestS063_ExecutorAttachesApprovalGateForHighRiskWrite(t *testing.T) {
	tool := s063HighWriteTool("order.modify_request")
	registry := NewToolRegistry()
	if err := registry.Register(tool); err != nil {
		t.Fatal(err)
	}
	exec := NewToolExecutor(registry, ToolExecutorConfig{
		ApprovalChecker: denyAllApprovalChecker{},
		DefaultTimeout:  5 * time.Second,
	})
	res := exec.Execute(WithToolContext(context.Background(), &ToolContext{CallerID: "op-1"}),
		ExecuteRequest{ToolName: tool.Name()})
	if !errors.Is(res.Err, ErrApprovalDenied) || tool.calls != 0 {
		t.Fatalf("executor 必须为高危写挂审批门: err=%v calls=%d", res.Err, tool.calls)
	}
}

func TestS063_HighRiskWrite_NoCheckerFailClosedWhenConfigured(t *testing.T) {
	saved := HighRiskWriteApprovalRequired()
	defer SetHighRiskWriteApprovalRequired(saved)
	SetGlobalApprovalChecker(nil)
	defer SetGlobalApprovalChecker(nil)
	SetHighRiskWriteApprovalRequired(true)

	tool := s063HighWriteTool("aftersale.create")
	_, err := WithApproval(tool).Execute(context.Background(), map[string]any{})
	if !errors.Is(err, ErrApprovalDenied) || tool.calls != 0 {
		t.Fatalf("配置为 fail-closed 时，未接线 checker 的高危写必须拒绝: err=%v calls=%d", err, tool.calls)
	}
}

// ---------- F-S063-04：半开探针不得把工具永久卡死 ----------

func s063TinyBreaker() *CircuitBreakerRegistry {
	return NewCircuitBreakerRegistry(CircuitBreakerConfig{
		FailureThreshold:    1,
		BaseCooldown:        time.Millisecond,
		MaxCooldown:         time.Millisecond,
		BackoffMultiplier:   1,
		HalfOpenMaxAttempts: 1,
	})
}

func TestS063_CircuitHalfOpenExhaustionReturnsToOpen(t *testing.T) {
	reg := s063TinyBreaker()
	reg.RecordFailure("t")
	time.Sleep(5 * time.Millisecond)

	if !reg.Allow("t") {
		t.Fatal("冷却后首个半开探针应放行")
	}
	if reg.Allow("t") {
		t.Fatal("探针预算已耗尽，第二个请求应被拒")
	}
	if got := reg.State("t"); got == CircuitHalfOpen {
		t.Fatalf("探针预算耗尽后仍停在 half_open（永久卡死）: %s", got)
	}
	// 有恢复路径：下一轮冷却后还能再探。
	time.Sleep(5 * time.Millisecond)
	if !reg.Allow("t") {
		t.Fatal("熔断器没有恢复路径（下一轮冷却后仍不可用）")
	}
}

func TestS063_CircuitHalfOpenCancelledProbeDoesNotWedge(t *testing.T) {
	reg := s063TinyBreaker()
	reg.RecordFailure("t")
	time.Sleep(5 * time.Millisecond)

	probe := CircuitBreakerDecorator(reg)(func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{}, context.Canceled
	})
	ctx := WithToolName(context.Background(), "t")
	if _, err := probe(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("探针错误应原样返回: %v", err)
	}
	if got := reg.State("t"); got == CircuitHalfOpen {
		t.Fatalf("被取消的半开探针把熔断器卡在 half_open: %s", got)
	}
	time.Sleep(5 * time.Millisecond)
	if !reg.Allow("t") {
		t.Fatal("取消探针之后熔断器必须还能恢复")
	}
}

// ---------- F-S063-05：preflight 与 Execute 同一套租户解析 ----------

func TestS063_PreflightUsesTenantRegistry(t *testing.T) {
	const tid = 991063
	tool := &countingTool{BaseTool: BaseTool{NameVal: "tenant.s063.echo", CategoryVal: CategoryBusiness, RiskVal: RiskReadonly}}
	if err := RegisterTenantTool(tid, tool); err != nil {
		t.Fatalf("登记租户工具失败: %v", err)
	}

	exec := NewToolExecutor(NewToolRegistry(), ToolExecutorConfig{DefaultTimeout: 5 * time.Second})
	ctx := tenant.WithTenantID(context.Background(), tid)
	results := exec.DispatchByLLMToolCall(ctx, []LLMToolCall{{
		ID:       "call-1",
		Function: LLMToolFunction{Name: tool.Name(), Arguments: `{}`},
	}}, &ToolContext{AgentID: "agent-a"})
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("租户工具经 LLM 派发必须可达（旧 preflight 只查基础注册表）: %+v", results)
	}
	if tool.calls != 1 {
		t.Fatalf("租户工具应执行一次，calls=%d", tool.calls)
	}
}

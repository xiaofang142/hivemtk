// permission_whitelist_high_risk_default_test.go T-P1-0126 / F-S064-08：
// defaultAllow 分支里注释承诺的「高危默认拒绝」判据。
//
// 这里刻意不复用真实工具名：Check 走 GetToolForTenant，测试进程里的全局注册表
// 未必装配过生产工具集（见 tool_risk_coverage_test.go 的注释）。用自声明分级的
// 假工具既能精确控制「已声明 high_write / 已声明 readonly / 未声明」三种口径，
// 也不依赖 DB 或启动装配链。
package tooluse

import (
	"context"
	"errors"
	"testing"
)

// whitelistRiskStubTool 嵌入 BaseTool 后天然实现 RiskDeclared，RiskVal 决定分级。
type whitelistRiskStubTool struct {
	BaseTool
}

func (t *whitelistRiskStubTool) Execute(ctx context.Context, args map[string]any) (ToolResult, error) {
	return SuccessResult(t.Name(), nil), nil
}

// registerWhitelistTestTool 把假工具登记到全局注册表并在用例结束时摘除，
// 避免污染测试进程内共享的 sync.Once 单例。
func registerWhitelistTestTool(t *testing.T, name string, risk ToolRiskLevel) {
	t.Helper()
	if err := RegisterGlobal(&whitelistRiskStubTool{BaseTool: BaseTool{NameVal: name, RiskVal: risk}}); err != nil {
		t.Fatalf("注册假工具 %s 失败：%v", name, err)
	}
	t.Cleanup(func() { _ = GetGlobalRegistry().Unregister(name) })
}

func TestWhitelistPermissionChecker_HighWriteDefaultDeny(t *testing.T) {
	const highTool = "whitelist.test.high.write"
	registerWhitelistTestTool(t, highTool, RiskHighWrite)
	ctx := context.Background()

	// 强制走 defaultAllow=true，确保拒绝来自新判据而不是末尾的 default-deny 分支。
	c := NewWhitelistPermissionChecker()
	c.SetDefaultAllow(true)

	// 1) 无白名单：已声明 high_write 的工具必须被默认拒绝。
	err := c.Check(ctx, highTool, &ToolContext{AgentID: "agent-x"})
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("高危工具无显式授权应返回 ErrPermissionDenied，实际 %v", err)
	}

	// 2) agent 白名单显式授权 → 放行（命中在 defaultAllow 之前）。
	c.SetAgentWhitelist("agent-x", []string{highTool})
	if err := c.Check(ctx, highTool, &ToolContext{AgentID: "agent-x"}); err != nil {
		t.Fatalf("agent 白名单显式授权后应放行：%v", err)
	}

	// 3) 全局白名单显式授权 → 放行。
	c2 := NewWhitelistPermissionChecker()
	c2.SetDefaultAllow(true)
	c2.AddGlobalWhitelist([]string{highTool})
	if err := c2.Check(ctx, highTool, &ToolContext{AgentID: "agent-x"}); err != nil {
		t.Fatalf("全局白名单显式授权后应放行：%v", err)
	}

	// 4) tc.Permissions="*" 显式授权 → 放行。
	c3 := NewWhitelistPermissionChecker()
	c3.SetDefaultAllow(true)
	if err := c3.Check(ctx, highTool, &ToolContext{AgentID: "agent-x", Permissions: []string{"*"}}); err != nil {
		t.Fatalf("Permissions=* 应放行高危工具：%v", err)
	}
}

func TestWhitelistPermissionChecker_HighWriteDefaultDeny_Boundaries(t *testing.T) {
	ctx := context.Background()

	// 只读工具：无白名单照常放行。
	const lowTool = "whitelist.test.readonly"
	registerWhitelistTestTool(t, lowTool, RiskReadonly)
	c := NewWhitelistPermissionChecker()
	c.SetDefaultAllow(true)
	if err := c.Check(ctx, lowTool, &ToolContext{AgentID: "agent-x"}); err != nil {
		t.Fatalf("只读工具应放行：%v", err)
	}

	// 未声明分级（含拼写错误）的工具：兜底虽是 high_write，但 declared=false，
	// 不能被权限层一夜全拒，fail-closed 由 admission 层负责。
	const undeclaredTool = "whitelist.test.undeclared"
	registerWhitelistTestTool(t, undeclaredTool, "")
	if err := c.Check(ctx, undeclaredTool, &ToolContext{AgentID: "agent-x"}); err != nil {
		t.Fatalf("未声明分级的工具应维持既有放行行为：%v", err)
	}

	// 注册表查不到的工具：保持放行，不在这里误伤测试/内部伪工具名。
	if err := c.Check(ctx, "whitelist.test.unknown", &ToolContext{AgentID: "agent-x"}); err != nil {
		t.Fatalf("注册表查不到的工具应放行：%v", err)
	}
}

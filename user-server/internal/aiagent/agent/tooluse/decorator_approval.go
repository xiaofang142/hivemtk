package tooluse

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
)

// ApprovalChecker 冷触达工具审批检查接口。
// accountIDorOwnerKey：调用方账号 ID / owner key（取 ToolContext.CallerID，缺省回退 AgentID）。
type ApprovalChecker interface {
	IsApproved(ctx context.Context, toolName, accountIDorOwnerKey string) bool
}

var ErrApprovalDenied = fmt.Errorf("approval denied")

var globalApprovalChecker atomic.Pointer[ApprovalChecker]

// SetGlobalApprovalChecker 设置全局审批检查器；传 nil 恢复默认放行行为。
func SetGlobalApprovalChecker(c ApprovalChecker) {
	if c == nil {
		globalApprovalChecker.Store(nil)
		return
	}
	globalApprovalChecker.Store(&c)
}

// AllowAllChecker 默认放行实现（保持现有行为不变）。
type AllowAllChecker struct{}

func (AllowAllChecker) IsApproved(ctx context.Context, toolName, accountIDorOwnerKey string) bool {
	return true
}

var coldOutreachNameSegs = map[string]bool{
	"batch":       true,
	"schedule":    true,
	"outbound":    true,
	"dm":          true,
	"lead":        true,
	"proactive":   true,
	"telegram_dm": true,
}

var coldOutreachNameSubstrs = []string{"batch_", "schedule_", "outbound_", "lead_", "proactive_", "_outreach"}

// IsColdOutreachTool 判定工具是否需要冷触达审批门（A-1）。
//
// 双重硬闸：Category 必须是 CategoryReach + 名称段命中冷触达关键词。
// 会话内回复（confidence 硬闸 + 六否决链）不触发审批——这类工具：
//   - Category 为 CategoryPrivateMessage / CategoryCustomer / CategoryKnowledge / CategoryBusiness
//   - 或 CategoryReach 但名称段仅为 recall/health/history/template/account（非外发）
//
// 命中场景示例：
//   - reach.batch, reach.schedule, reach.*.outbound → 批量/计划外发
//   - reach.telegram.dm, reach.*.lead_outreach → 冷 DM
//   - proactive_reach.* → 主动触达计划
func IsColdOutreachTool(t Tool) bool {
	if t == nil {
		return false
	}
	if t.Category() != CategoryReach {
		return false
	}
	name := strings.ToLower(t.Name())
	for _, seg := range strings.Split(name, ".") {
		if coldOutreachNameSegs[seg] {
			return true
		}
		for _, sub := range coldOutreachNameSubstrs {
			if strings.Contains(seg, sub) {
				return true
			}
		}
	}
	return false
}

type approvalTool struct {
	inner   Tool
	checker ApprovalChecker
}

// IsHighRiskWriteTool 判定工具是否声明为高危写（F-S063-03）。
//
// 用 DeclaredRisk 而非 EffectiveRisk：后者的兜底把"未声明"也读成 high_write，
// 会让所有老工具一夜之间都要求审批。只有工具自己写下的 RiskHighWrite 才进闸。
func IsHighRiskWriteTool(t Tool) bool {
	return DeclaredRisk(t) == RiskHighWrite
}

// IsApprovalGatedTool 审批门的完整判据：冷触达 **或** 高危写。
//
// 旧判据只有 IsColdOutreachTool，于是 order.modify_request / aftersale.create
// （RiskHighWrite + CategoryBusiness）被 WithApproval 包了也从不询问——
// 包装在位、闸门不落，是最糟的一种"看起来有控制"。
func IsApprovalGatedTool(t Tool) bool {
	return IsColdOutreachTool(t) || IsHighRiskWriteTool(t)
}

// highRiskApprovalRequired 是"审批检查器未接线时高危写是否 fail-closed"的**服务端策略**。
//
// 默认 false = 保持既有的分层纪律：审批层没有 checker 就没有裁决依据，
// 不凭一个空检查器把线上退款/改单全部拒掉（真正接线时由 wiring 装 checker）。
// 配好白名单后应置 true：此时"没接线"不再等于"不用审批"。
var highRiskApprovalRequired atomic.Bool

// SetHighRiskWriteApprovalRequired 设置"未接线高危写"是否 fail-closed（进程级策略）。
func SetHighRiskWriteApprovalRequired(required bool) { highRiskApprovalRequired.Store(required) }

// HighRiskWriteApprovalRequired 读取当前策略。
func HighRiskWriteApprovalRequired() bool { return highRiskApprovalRequired.Load() }

// WithApproval 用全局审批检查器包装工具。
//
// F-S063-03 起，包装对"冷触达或高危写"都会真正裁决（旧实现只对冷触达询问，
// 高危写被包了也从不检查）。全局 checker 未接线时默认放行；
// 若 SetHighRiskWriteApprovalRequired(true)，高危写改为 fail-closed。
func WithApproval(t Tool) Tool {
	if t == nil {
		return nil
	}
	return &approvalTool{inner: t}
}

// WithApprovalChecker 用指定审批检查器包装工具（优先于全局 checker）。
func WithApprovalChecker(t Tool, c ApprovalChecker) Tool {
	if t == nil {
		return nil
	}
	at := &approvalTool{inner: t}
	if c != nil {
		at.checker = c
	}
	return at
}

func (a *approvalTool) Name() string               { return a.inner.Name() }
func (a *approvalTool) Category() ToolCategory     { return a.inner.Category() }
func (a *approvalTool) Description() string        { return a.inner.Description() }
func (a *approvalTool) Parameters() ToolParameters { return a.inner.Parameters() }

// IsApprovalWrapped 报告工具是否被 WithApproval/WithApprovalChecker 包装过**且该包装会真正裁决**。
//
// §3.12 刀1 消费：连接器桥接的 RiskHighWrite 端点强制 WithApproval（沿改单先例），
// 「动态工具不得成为审批旁路」这句承诺要可断言而非口头——治理报告与桥接层测试
// 用本函数核验包装确实在工具上，而不是只看桥接器自己声称包了。
//
// F-S063-03：判据收紧为 IsApprovalGatedTool。旧实现只看类型，于是
// WithApproval(CategoryBusiness 的高危写) 让 IsApprovalWrapped 返回 true，
// 而 Execute 里根本不会询问 checker——治理断言拿到的是假绿。
func IsApprovalWrapped(t Tool) bool {
	a, ok := t.(*approvalTool)
	return ok && IsApprovalGatedTool(a.inner)
}

// RiskLevel 原样透出内层分级（含"内层没声明"）。
func (a *approvalTool) RiskLevel() ToolRiskLevel { return DeclaredRisk(a.inner) }

func (a *approvalTool) Execute(ctx context.Context, args map[string]any) (ToolResult, error) {
	if err := checkToolApproval(ctx, a.inner, a.checker, false); err != nil {
		return ErrorResult(a.inner.Name(), err), err
	}
	return a.inner.Execute(ctx, args)
}

// checkToolApproval 是两条审批形态（Tool 包装 / 装饰器链）的唯一裁决点。
//
// F-S063-03 语义：
//   - 判据 = 冷触达 或 声明的高危写；
//   - checker 显式优先，其次全局 checker；
//   - 有 checker 且拒绝：shadow 放行（无拒绝路径），否则 ErrApprovalDenied；
//   - 无 checker：冷触达保持既有 fail-open（不改变线上触达行为）；
//     高危写在服务端策略 HighRiskWriteApprovalRequired=true 时 fail-closed。默认 false，
//     因为空检查器不是"拒绝"的依据；接线方/ops 在配好白名单后应显式打开。
func checkToolApproval(ctx context.Context, t Tool, explicit ApprovalChecker, shadow bool) error {
	if t == nil || !IsApprovalGatedTool(t) {
		return nil
	}
	checker := explicit
	if checker == nil {
		if p := globalApprovalChecker.Load(); p != nil {
			checker = *p
		}
	}
	ownerKey := approvalOwnerKey(ctx)
	if checker != nil {
		if checker.IsApproved(ctx, t.Name(), ownerKey) || shadow {
			return nil
		}
		return approvalDeniedError(t, ownerKey)
	}
	if IsHighRiskWriteTool(t) && !IsColdOutreachTool(t) && HighRiskWriteApprovalRequired() {
		return fmt.Errorf("%w: tool %s (%s) is high_write —— 高危写必须审批，但当前进程未接线审批检查器；"+
			"拒绝执行（F-S063-03 fail-closed）", ErrApprovalDenied, t.Name(), t.Category())
	}
	return nil
}

// approvalDeniedError 拼一句**能照着处置**的拒绝原因。
//
// 只说 "requires cold outreach approval" 时，两种完全不同的故障长得一样：
//   - 这个账号确实没被放行（去授权即可）；
//   - 这次调用根本没带上可归属的账号（CallerID/AgentID 都空）—— 于是白名单**永远**
//     匹配不上，授权多少次都照旧被拒。
//
// 第二种的修法在调用链上游，而操作者按第一种读完会反复去点授权按钮。把实际用于匹配的
// 那个键写进错误里，两端读的是同一个数（这里传的就是 IsApproved 收到的那一份，
// 不是另算一次 —— 另算会让提示与被执行的判据在 approvalOwnerKey 改动的那天分开）。
func approvalDeniedError(t Tool, ownerKey string) error {
	if strings.TrimSpace(ownerKey) == "" {
		return fmt.Errorf("%w: tool %s (%s) requires cold outreach approval —— "+
			"本次调用没有带上可归属的账号身份（CallerID/AgentID 均为空），白名单按空键查过、无从匹配；"+
			"请先修调用方传入的上下文，再谈授权",
			ErrApprovalDenied, t.Name(), t.Category())
	}
	return fmt.Errorf("%w: tool %s (%s) requires cold outreach approval —— 白名单按 owner=%q 查过，没有有效条目",
		ErrApprovalDenied, t.Name(), t.Category(), ownerKey)
}

func approvalOwnerKey(ctx context.Context) string {
	tc := GetToolContext(ctx)
	if tc == nil {
		return ""
	}
	if tc.CallerID != "" {
		return tc.CallerID
	}
	return tc.AgentID
}

// ApprovalGateDecorator 把审批门挂到装饰器链上。
//
// 为什么不用上面的 WithApproval（Tool 包装）：那条路要在每个注册点各包一层，而它在生产里
// 一个调用点都没有（只剩测试在用）；装饰器形态只需在 executor 唯一的建链点表态一次。
// 位置因此变成显式决策：放在 permission/ratelimit/audit/feedback 之外，
// 被拒的冷触达既不消耗配额也不留下"执行过一次外发"的记录。
// 重试不在考虑范围内——ClassifyToolError 已把 TOOL_APPROVAL_DENIED 归入
// isNonRetryableError，两种包装形态都不会重试。
//
// shadow 的语义必须是结构性的：shadow=true 时**没有一条路径**会返回拒绝，
// 判定结果只经 checker 自己的 OnDecision 回调留痕（见 internal/approval）。
// 拒绝结论由 checker.IsApproved 决定，本装饰器不复制白名单逻辑。
func ApprovalGateDecorator(t Tool, checker ApprovalChecker, shadow bool) ToolDecorator {
	return func(next ToolHandler) ToolHandler {
		return func(ctx context.Context, args map[string]any) (ToolResult, error) {
			// 高危写即使外部 checker 为 nil 也要走裁决：由 checkToolApproval
			// 按全局 checker / 服务端策略决定（含 fail-closed）。
			if t == nil || !IsApprovalGatedTool(t) {
				return next(ctx, args)
			}
			// 与 approvalTool.Execute 共用同一个裁决点：两条包装形态给的拒绝必须说同一句话，
			// 否则换一条接线方式（装饰器链 ↔ Tool 包装）操作者读到的处置方向就换了。
			if err := checkToolApproval(ctx, t, checker, shadow); err != nil {
				return ErrorResult(t.Name(), err), err
			}
			return next(ctx, args)
		}
	}
}

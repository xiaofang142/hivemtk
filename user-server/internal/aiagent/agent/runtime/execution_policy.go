package agent_runtime

import (
	"context"
	"errors"

	"hivemtk-user/internal/pkg/utils/logger"
)

// ErrExecutionModeForbidden 请求要求执行模式，但服务端执行策略未开启（S062-02）。
//
// 执行模式（会调用工具、产生外部副作用）不能由请求体自证：DTO 里的 mode 只是
// "申请"，是否允许进入执行路径必须由服务端策略判定。未装配策略时默认拒绝。
var ErrExecutionModeForbidden = errors.New("execution mode is not enabled by server policy")

// ExecutionModePolicy 服务端执行策略：决定一条请求能否进入执行模式。
//
// 生产实现应绑定"该 Agent 是否启用了执行"与审批票据/风险策略；本仓库当前
// 不装配任何实现 ⇒ ExecutionModePermitted 恒 false（deny-by-default）。
type ExecutionModePolicy interface {
	ExecutionModeAllowed(ctx context.Context, payload CustomerMessagePayload) (bool, error)
}

// SetExecutionModePolicy 装配服务端执行策略（传 nil = 执行模式一律拒绝）。
func (o *CoreDataFlowOrchestrator) SetExecutionModePolicy(p ExecutionModePolicy) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.executionModePolicy = p
}

// ExecutionModePermitted 报告服务端是否允许本次请求进入执行模式。
//
// 返回 false 的三种情况：未装配策略（默认）、策略评估报错、策略明确拒绝。
// 调用方（HTTP 入口）据此在执行前返回 403，而不是让请求体决定执行与否。
func (o *CoreDataFlowOrchestrator) ExecutionModePermitted(ctx context.Context, payload CustomerMessagePayload) bool {
	o.mu.RLock()
	p := o.executionModePolicy
	o.mu.RUnlock()
	if p == nil {
		return false
	}
	allowed, err := p.ExecutionModeAllowed(ctx, payload)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[dataflow] 执行模式策略评估失败，按拒绝处理")
		return false
	}
	return allowed
}

// DenyByDefaultExecutionGate 生产默认可装配的执行闸：任何执行请求一律拒绝。
//
// 它存在的意义是"接线不缺位"：executePlan 在 gate==nil 时返回
// execution_not_configured（503，看起来像"配置未完成"），真正的安全姿态应是
// "未获授权不执行"。装配本闸后请求会走到授权判定并被明确拒绝
// （execution_not_authorized），且日志里留下是谁、哪个工具、为什么。
//
// 注意：这不是"默认放行"的反面占位符，而是本产品当前唯一正确的执行策略 ——
// 在审批/风险策略真正接入之前，执行模式必须不可用。
type DenyByDefaultExecutionGate struct {
	// Reason 拒绝原因（写日志用，不返回给客户）。
	Reason string
}

// NewDenyByDefaultExecutionGate 构造拒绝一切执行请求的闸。
func NewDenyByDefaultExecutionGate(reason string) *DenyByDefaultExecutionGate {
	if reason == "" {
		reason = "执行授权策略未配置"
	}
	return &DenyByDefaultExecutionGate{Reason: reason}
}

// Authorize 实现 ExecutionGate：恒返回 ExecutionDenied。
func (g *DenyByDefaultExecutionGate) Authorize(ctx context.Context, req ExecutionRequest) (ExecutionAuthorization, error) {
	reason := g.Reason
	if reason == "" {
		reason = "执行授权策略未配置"
	}
	tool := ""
	if req.ToolCall != nil {
		tool = req.ToolCall.ToolName
	}
	agentID := ""
	if req.AgentContext != nil {
		agentID = req.AgentContext.AgentCode
	}
	logger.Ctx(ctx).Warn().
		Str("agent", agentID).
		Str("tool", tool).
		Str("reason", reason).
		Msg("[dataflow] 执行请求被默认拒绝（deny-by-default）")
	return ExecutionDenied, nil
}

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

// DefaultMaxSubflowDepth 子流程嵌套层数的代码兜底（参数中心 workflow.max_subflow_depth 未配置时用）。
const DefaultMaxSubflowDepth = 5

var maxSubflowDepthProvider func() int

// SetMaxSubflowDepthProvider 注入子流程最大深度；传 nil 视为不注入。
func SetMaxSubflowDepthProvider(fn func() int) { maxSubflowDepthProvider = fn }

// MaxSubflowDepth 生效的子流程最大深度。非正值一律回落兜底——0 会让第一层子流程
// 就被判超限，任何含子流程的工作流全部失败。
func MaxSubflowDepth() int {
	if p := maxSubflowDepthProvider; p != nil {
		if d := p(); d > 0 {
			return d
		}
	}
	return DefaultMaxSubflowDepth
}

// TriggerNodeExecutor 触发器节点执行器
type TriggerNodeExecutor struct{}

func (e *TriggerNodeExecutor) NodeType() string { return WorkflowNodeTypeTrigger }

func (e *TriggerNodeExecutor) IsAsync() bool { return false }

func (e *TriggerNodeExecutor) Execute(ctx context.Context, wctx *WorkflowExecContext) (*WorkflowNodeExecResult, error) {
	triggeredAt := time.Now().Format(time.RFC3339)
	output := model.JSONMap{
		"_triggered_at": triggeredAt,
	}
	if wctx.Input != nil {
		for k, v := range wctx.Input {
			output[k] = v
		}
	}
	if wctx.Execution != nil && wctx.Execution.TriggerPayload != nil {
		for k, v := range wctx.Execution.TriggerPayload {
			if _, exists := output[k]; !exists {
				output[k] = v
			}
		}
	}
	return &WorkflowNodeExecResult{
		Status:      NodeStatusCompleted,
		Output:      output,
		NextNodeID:  defaultNextWorkflowNodeID(wctx),
		SideEffects: []string{WorkflowSideEffectKey(wctx, "triggered")},
	}, nil
}

// defaultNextWorkflowNodeID 返回当前节点沿默认边（label=""）的下一节点 ID；
// 无图/无边时返回空串（执行就地收口）。线性链的推进依赖它——
// 否则 trigger/action 完成后执行立即结束，边定义形同虚设（FA-01/02 运行时一致性）。
func defaultNextWorkflowNodeID(wctx *WorkflowExecContext) string {
	if wctx == nil || wctx.Graph == nil {
		return ""
	}
	if n := NextWorkflowNode(wctx.Graph, wctx.NodeID, ""); n != nil {
		return n.ID
	}
	return ""
}

// ActionNodeExecutor 动作节点执行器
type ActionNodeExecutor struct{}

func (e *ActionNodeExecutor) NodeType() string { return WorkflowNodeTypeAction }

func (e *ActionNodeExecutor) IsAsync() bool { return false }

func (e *ActionNodeExecutor) Execute(ctx context.Context, wctx *WorkflowExecContext) (*WorkflowNodeExecResult, error) {
	actionType := ""
	if wctx.NodeConfig != nil {
		if v, ok := wctx.NodeConfig["action_type"].(string); ok {
			actionType = v
		}
	}

	sideEffectKey := WorkflowSideEffectKey(wctx, "action_"+actionType)
	if HasWorkflowSideEffect(wctx, sideEffectKey) {
		// FA-WF-07：幂等重入必须沿默认边前移。旧实现返回空 NextNodeID，
		// 调度器把"已执行"当成执行完成——失败的后续节点永远等不到重试。
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"_already_executed": true},
			NextNodeID:  defaultNextWorkflowNodeID(wctx),
			SideEffects: []string{sideEffectKey},
		}, nil
	}

	switch actionType {
	case "log":
		message := ""
		if wctx.NodeConfig != nil {
			if v, ok := wctx.NodeConfig["message"].(string); ok {
				message = v
			}
		}
		logger.Ctx(ctx).Info().Str("workflow_action", "log").Str("message", message).Msg("ActionNodeExecutor: log")
		AppendWorkflowSideEffect(wctx, sideEffectKey)
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"message": message, "_action_type": "log"},
			NextNodeID:  defaultNextWorkflowNodeID(wctx),
			SideEffects: []string{sideEffectKey},
		}, nil

	case "http":
		// FA-01：真实受控出站请求（受控边界见 workflow_http_action.go）。
		return e.executeHTTPAction(ctx, wctx, sideEffectKey), nil

	case "delay":
		durationMs := 0
		if wctx.NodeConfig != nil {
			switch v := wctx.NodeConfig["duration_ms"].(type) {
			case float64:
				durationMs = int(v)
			case int:
				durationMs = v
			case string:
				_, _ = fmt.Sscanf(v, "%d", &durationMs)
			}
		}
		if durationMs > 5000 {
			durationMs = 5000
		}
		if durationMs > 0 {
			select {
			case <-time.After(time.Duration(durationMs) * time.Millisecond):
			case <-ctx.Done():
				return &WorkflowNodeExecResult{
					Status:       NodeStatusFailed,
					ErrorMessage: "delay cancelled",
					Retryable:    false,
				}, nil
			}
		}
		waitUntil := time.Now().Add(time.Duration(durationMs) * time.Millisecond)
		AppendWorkflowSideEffect(wctx, sideEffectKey)
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"duration_ms": durationMs, "_action_type": "delay"},
			NextNodeID:  defaultNextWorkflowNodeID(wctx),
			WaitUntil:   &waitUntil,
			WaitEvent:   WaitEventTimer,
			SideEffects: []string{sideEffectKey},
		}, nil

	case "browser_session":
		// 通用浏览器会话节点（2026-10-28）：一轮 ops 提交；异步派发后由
		// browser_observe / 会话轮次账本取观测。执行器经 SetWorkflowBrowserSessionRunner 注入。
		if workflowBrowserSessionRunner == nil {
			return &WorkflowNodeExecResult{
				Status:       NodeStatusFailed,
				ErrorMessage: "browser session runner not configured",
				Retryable:    false,
			}, nil
		}
		sessionID, userID := "", 0
		var ops []map[string]any
		if wctx.NodeConfig != nil {
			switch v := wctx.NodeConfig["session_id"].(type) {
			case string:
				sessionID = v
			case float64:
				sessionID = fmt.Sprintf("%d", int64(v))
			case int:
				sessionID = fmt.Sprintf("%d", v)
			}
			switch v := wctx.NodeConfig["user_id"].(type) {
			case float64:
				userID = int(v)
			case int:
				userID = v
			case string:
				_, _ = fmt.Sscanf(v, "%d", &userID)
			}
			if raw, ok := wctx.NodeConfig["ops"].([]any); ok {
				for _, it := range raw {
					if m, ok := it.(map[string]any); ok {
						ops = append(ops, m)
					}
				}
			}
		}
		if sessionID == "" || sessionID == "0" {
			return &WorkflowNodeExecResult{
				Status:       NodeStatusFailed,
				ErrorMessage: "browser_session action requires session_id in node config",
				Retryable:    false,
			}, nil
		}
		runCtx, runCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
		defer runCancel()
		out, err := workflowBrowserSessionRunner(runCtx, uint(userID), sessionID, ops)
		if err != nil {
			return &WorkflowNodeExecResult{
				Status:       NodeStatusFailed,
				ErrorMessage: fmt.Sprintf("browser session %s failed: %v", sessionID, err),
				Retryable:    true,
			}, nil
		}
		AppendWorkflowSideEffect(wctx, sideEffectKey)
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"session_id": sessionID, "result": out, "_action_type": "browser_session"},
			NextNodeID:  defaultNextWorkflowNodeID(wctx),
			SideEffects: []string{sideEffectKey},
		}, nil

	case "browser_task":
		taskID, userID := 0, 0
		if wctx.NodeConfig != nil {
			switch v := wctx.NodeConfig["task_id"].(type) {
			case float64:
				taskID = int(v)
			case int:
				taskID = v
			case string:
				_, _ = fmt.Sscanf(v, "%d", &taskID)
			}
			switch v := wctx.NodeConfig["user_id"].(type) {
			case float64:
				userID = int(v)
			case int:
				userID = v
			case string:
				_, _ = fmt.Sscanf(v, "%d", &userID)
			}
		}
		if taskID <= 0 {
			return &WorkflowNodeExecResult{
				Status:       NodeStatusFailed,
				ErrorMessage: "browser_task action requires task_id in node config",
				Retryable:    false,
			}, nil
		}
		if workflowBrowserTaskRunner == nil {
			return &WorkflowNodeExecResult{
				Status:       NodeStatusFailed,
				ErrorMessage: "browser task runner not configured",
				Retryable:    false,
			}, nil
		}
		// HTTP 触发链路的 ctx 会随响应返回而取消（dispatcher.SafeGo 不解绑），
		// 浏览器任务同步耗时数分钟，必须脱离取消链并设硬超时；WithoutCancel 保留 trace 等 Value
		runCtx, runCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
		defer runCancel()
		if err := workflowBrowserTaskRunner(runCtx, uint(taskID), uint(userID), 0); err != nil {
			return &WorkflowNodeExecResult{
				Status:       NodeStatusFailed,
				ErrorMessage: fmt.Sprintf("browser task %d failed: %v", taskID, err),
				Retryable:    true,
			}, nil
		}
		AppendWorkflowSideEffect(wctx, sideEffectKey)
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"task_id": taskID, "user_id": userID, "_action_type": "browser_task"},
			NextNodeID:  defaultNextWorkflowNodeID(wctx),
			SideEffects: []string{sideEffectKey},
		}, nil

	default:
		// FA-02：未知动作类型拒绝执行（零副作用），不再 noop 冒充完成。
		return &WorkflowNodeExecResult{
			Status:       NodeStatusFailed,
			ErrorMessage: fmt.Sprintf("unknown action_type %q (allowed: log/http/delay/browser_session/browser_task)", actionType),
			Retryable:    false,
		}, nil
	}
}

// workflowBrowserTaskRunner browser_task 动作执行注入点
// （由 router 装配层注入 TaskService.RunTaskWithRetry，避免 service → browser_automation/service 循环依赖）
var workflowBrowserTaskRunner func(ctx context.Context, taskID, userID uint, retryCount int) error

// SetWorkflowBrowserTaskRunner 注入 browser_task 动作执行函数
func SetWorkflowBrowserTaskRunner(fn func(ctx context.Context, taskID, userID uint, retryCount int) error) {
	workflowBrowserTaskRunner = fn
}

// workflowBrowserSessionRunner browser_session 动作执行注入点
var workflowBrowserSessionRunner func(ctx context.Context, userID uint, sessionID string, ops []map[string]any) (map[string]any, error)

// SetWorkflowBrowserSessionRunner 注入通用浏览器会话执行函数（一轮 ops）
func SetWorkflowBrowserSessionRunner(fn func(ctx context.Context, userID uint, sessionID string, ops []map[string]any) (map[string]any, error)) {
	workflowBrowserSessionRunner = fn
}

// ConditionNodeExecutor 条件节点执行器
type ConditionNodeExecutor struct{}

func (e *ConditionNodeExecutor) NodeType() string { return WorkflowNodeTypeCondition }

func (e *ConditionNodeExecutor) IsAsync() bool { return false }

func (e *ConditionNodeExecutor) Execute(ctx context.Context, wctx *WorkflowExecContext) (*WorkflowNodeExecResult, error) {
	rules := []model.JSONMap{}
	if wctx.NodeConfig != nil {
		if v, ok := wctx.NodeConfig["rules"].([]any); ok {
			for _, item := range v {
				if m, ok := item.(map[string]any); ok {
					rules = append(rules, m)
				}
			}
		}
	}

	sideEffectKey := WorkflowSideEffectKey(wctx, "condition")
	if HasWorkflowSideEffect(wctx, sideEffectKey) {
		// FA-WF-07：重入时沿上次落账的分支推进，不能一律走默认边——恢复若
		// 回到条件节点，必须复现原判定，而不是把执行带去另一边。新断点协议
		// 不再重入已完成节点，这里主要兜旧执行行的 last-node 断点语义。
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"_already_executed": true},
			NextNodeID:  recordedConditionNextNode(wctx),
			SideEffects: []string{sideEffectKey},
		}, nil
	}

	for _, rule := range rules {
		field := getString(rule, "field")
		op := getString(rule, "op")
		value := rule["value"]
		branch := getString(rule, "branch")

		if field == "" || op == "" {
			continue
		}

		ctxVal := wctx.Context[field]
		matched := evaluateCondition(ctxVal, op, value)
		if matched {
			nextNode := NextWorkflowNode(wctx.Graph, wctx.NodeID, branch)
			if nextNode == nil {
				logger.Ctx(ctx).Warn().
					Str("branch", branch).
					Str("node_id", wctx.NodeID).
					Msg("ConditionNodeExecutor: branch target not found in graph, falling back to default")
			} else {
				AppendWorkflowSideEffect(wctx, sideEffectKey)
				return &WorkflowNodeExecResult{
					Status:      NodeStatusCompleted,
					Output:      model.JSONMap{"matched_rule": rule, "_condition_branch": branch},
					NextNodeID:  nextNode.ID,
					SideEffects: []string{sideEffectKey},
				}, nil
			}
		}
	}

	defaultNode := NextWorkflowNode(wctx.Graph, wctx.NodeID, "")
	AppendWorkflowSideEffect(wctx, sideEffectKey)
	if defaultNode == nil {
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"matched": false, "_condition_branch": "end"},
			NextNodeID:  "_end_",
			SideEffects: []string{sideEffectKey},
		}, nil
	}
	return &WorkflowNodeExecResult{
		Status:      NodeStatusCompleted,
		Output:      model.JSONMap{"matched": false, "_condition_branch": "default"},
		NextNodeID:  defaultNode.ID,
		SideEffects: []string{sideEffectKey},
	}, nil
}

// recordedConditionNextNode 条件节点重入时的推进目标：优先取上轮落账的分支
// 标签（_condition_branch，dispatcher 合并节点输出时已写入执行上下文），其次
// 默认边。空标签按默认边处理，与首次执行的兜底口径一致。
func recordedConditionNextNode(wctx *WorkflowExecContext) string {
	if wctx == nil {
		return ""
	}
	data := wctx.Context
	if data == nil && wctx.Execution != nil {
		data = wctx.Execution.Context
	}
	branch := ""
	if data != nil {
		if v, ok := data["_condition_branch"].(string); ok {
			branch = v
		}
	}
	switch branch {
	case "", "default":
		return defaultNextWorkflowNodeID(wctx)
	case "end":
		return "_end_"
	}
	if n := NextWorkflowNode(wctx.Graph, wctx.NodeID, branch); n != nil {
		return n.ID
	}
	return defaultNextWorkflowNodeID(wctx)
}

func evaluateCondition(ctxVal any, op string, target any) bool {
	if ctxVal == nil {
		return false
	}
	switch op {
	case "eq":
		return fmt.Sprintf("%v", ctxVal) == fmt.Sprintf("%v", target)
	case "ne":
		return fmt.Sprintf("%v", ctxVal) != fmt.Sprintf("%v", target)
	case "gt":
		return compareNumber(ctxVal, target) > 0
	case "lt":
		return compareNumber(ctxVal, target) < 0
	case "contains":
		ctxStr := fmt.Sprintf("%v", ctxVal)
		targetStr := fmt.Sprintf("%v", target)
		return strings.Contains(ctxStr, targetStr)
	default:
		return false
	}
}

func compareNumber(a, b any) int {
	fa, ok1 := toFloat64(a)
	fb, ok2 := toFloat64(b)
	if !ok1 || !ok2 {
		return 0
	}
	if fa < fb {
		return -1
	}
	if fa > fb {
		return 1
	}
	return 0
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case string:
		var f float64
		_, err := fmt.Sscanf(x, "%f", &f)
		return f, err == nil
	default:
		return 0, false
	}
}

// SubflowNodeExecutor 子流程节点执行器
//
// orchestrator 由 RegisterWorkflowNodeExecutors 在装配点注入（见 workflow_node_executor.go）。
// 它是这份执行器唯一的行为分叉：nil 时只能记成"completed + 跳过原因"，
// 非 nil 才真去递归跑子工作流，所以装配点漏传不会报错、只会让执行记录说谎。
type SubflowNodeExecutor struct {
	orchestrator *WorkflowOrchestratorService
}

func NewSubflowNodeExecutor(orch *WorkflowOrchestratorService) *SubflowNodeExecutor {
	return &SubflowNodeExecutor{orchestrator: orch}
}

func (e *SubflowNodeExecutor) NodeType() string { return WorkflowNodeTypeSubflow }

func (e *SubflowNodeExecutor) IsAsync() bool { return false }

func (e *SubflowNodeExecutor) Execute(ctx context.Context, wctx *WorkflowExecContext) (*WorkflowNodeExecResult, error) {
	subWorkflowID := ""
	if wctx.NodeConfig != nil {
		if v, ok := wctx.NodeConfig["sub_workflow_id"].(string); ok {
			subWorkflowID = v
		}
	}
	if subWorkflowID == "" {
		return &WorkflowNodeExecResult{Status: NodeStatusFailed, Output: model.JSONMap{"error": "sub_workflow_id required"}}, nil
	}
	// FA-WF-05：深度元数据用稳定数值解码——TriggerPayload 经 JSONMap 落库往返后
	// 数值变 float64，此前的 int 断言失败即按 0 继续，深度上限可被"重启"绕过。
	// 非法/负值一律夹回 0（来源不可信，宁可少信）。
	depth := 0
	if wctx.Execution != nil && wctx.Execution.TriggerPayload != nil {
		depth = workflowJSONInt(wctx.Execution.TriggerPayload["_subflow_depth"])
		if depth < 0 {
			depth = 0
		}
	}
	if depth >= MaxSubflowDepth() {
		return &WorkflowNodeExecResult{Status: NodeStatusFailed, Output: model.JSONMap{"error": fmt.Sprintf("subflow max depth %d exceeded", MaxSubflowDepth())}}, nil
	}
	sideEffectKey := WorkflowSideEffectKey(wctx, "subflow:"+subWorkflowID)
	if HasWorkflowSideEffect(wctx, sideEffectKey) {
		// FA-WF-03：重放对账——占位标记 ≠ 真实子执行（创建失败/标记后崩溃会留
		// 孤儿标记，旧实现把孤儿标记当成"已执行"伪装 completed）。按父子链接
		// 统计真实子执行：有则幂等返回；零则清掉孤儿标记继续创建。
		if e.orchestrator != nil && e.orchestrator.execRepo != nil {
			n, cerr := e.orchestrator.execRepo.CountSubflowChildren(ctx, wctx.Execution.ID, wctx.NodeID, subWorkflowID)
			if cerr == nil && n == 0 {
				RemoveWorkflowSideEffect(wctx, sideEffectKey)
			} else {
				return &WorkflowNodeExecResult{
					Status:      NodeStatusCompleted,
					Output:      model.JSONMap{"_already_executed": true, "sub_workflow_id": subWorkflowID},
					NextNodeID:  defaultNextWorkflowNodeID(wctx),
					SideEffects: []string{sideEffectKey},
				}, nil
			}
		} else {
			// 无对账依赖（未装配仓储）：维持幂等返回口径，不冒充可对账。
			return &WorkflowNodeExecResult{
				Status:      NodeStatusCompleted,
				Output:      model.JSONMap{"_already_executed": true, "sub_workflow_id": subWorkflowID},
				NextNodeID:  defaultNextWorkflowNodeID(wctx),
				SideEffects: []string{sideEffectKey},
			}, nil
		}
	}
	AppendWorkflowSideEffect(wctx, sideEffectKey)
	if e.orchestrator != nil {
		payload := model.JSONMap{}
		if wctx.Execution != nil && wctx.Execution.TriggerPayload != nil {
			payload = wctx.Execution.TriggerPayload
		}
		payload["_subflow_depth"] = depth + 1
		// FA-WF-03：父子链接——子执行 TriggerPayload 落库带父执行/父节点标记，
		// 重放对账与"约定数量的子执行"断言都靠它。
		if wctx.Execution != nil {
			payload["_parent_exec_id"] = strconv.FormatUint(uint64(wctx.Execution.ID), 10)
			payload["_parent_node_id"] = wctx.NodeID
		}
		exec, err := e.orchestrator.Execute(ctx, &dto.WorkflowExecuteRequest{WorkflowID: subWorkflowID, TriggerPayload: payload})
		if err != nil {
			// 创建失败不留占位标记：否则重放会把它当"已执行"伪装完成。
			RemoveWorkflowSideEffect(wctx, sideEffectKey)
			return &WorkflowNodeExecResult{Status: NodeStatusFailed, Output: model.JSONMap{"error": err.Error(), "sub_workflow_id": subWorkflowID}}, nil
		}
		return &WorkflowNodeExecResult{
			Status:      NodeStatusCompleted,
			Output:      model.JSONMap{"sub_workflow_id": subWorkflowID, "execution_id": exec.ID, "status": exec.Status},
			NextNodeID:  defaultNextWorkflowNodeID(wctx),
			SideEffects: []string{sideEffectKey},
		}, nil
	}
	logger.Ctx(ctx).Warn().Str("sub_workflow_id", subWorkflowID).Msg("SubflowNodeExecutor: orchestrator not injected, skipping")
	return &WorkflowNodeExecResult{
		Status:      NodeStatusCompleted,
		Output:      model.JSONMap{"sub_workflow_id": subWorkflowID, "_subflow_invoked": subWorkflowID, "_skipped_reason": "orchestrator not injected"},
		NextNodeID:  defaultNextWorkflowNodeID(wctx),
		SideEffects: []string{sideEffectKey},
	}, nil
}

// ProbeMaxSubflowDepth 导出当前生效的子流程最大深度（仅供装配层测试断言读取口）。
func ProbeMaxSubflowDepth() int { return MaxSubflowDepth() }

// workflowJSONInt 稳定数值解码：int/int64/float64/json.Number 之外一律 0。
func workflowJSONInt(v any) int {
	switch d := v.(type) {
	case int:
		return d
	case int64:
		return int(d)
	case float64:
		return int(d)
	case json.Number:
		if n, err := d.Int64(); err == nil {
			return int(n)
		}
	}
	return 0
}

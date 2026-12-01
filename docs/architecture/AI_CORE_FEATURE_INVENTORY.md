# AI 运行开关索引

保留本路径供 `scripts/check-env-coverage.py` 读取。开关是否生效、默认值与作用域以实现及测试为准。
旧功能清单与完成情况快照已删除。

| 开关 | 源码 |
|---|---|
| `FF_AI` | [实现](../../user-server/internal/pkg/featureflag/flag.go) |
| `FF_AI_SAFETY_TOOL_APPROVAL_GATE` | [实现](../../user-server/internal/app/approval_wiring.go) |
| `FF_LTC_APPROVAL_GATE` | [实现](../../user-server/internal/app/approval_runtime_wiring.go) |
| `FF_LTC_APPROVAL_RESUME` | [实现](../../user-server/internal/app/human_task_sla_wiring.go) |
| `FF_LTC_CHECKPOINT` | [实现](../../user-server/internal/app/agent_checkpoint_wiring.go) |
| `FF_LTC_KB_CANARY` | [实现](../../user-server/internal/app/order_draft_wiring.go) |
| `FF_LTC_KB_CHANGE_GATE` | [实现](../../user-server/internal/app/kb_release_wiring.go) |
| `FF_LTC_ORDER_DRAFT_DB` | [实现](../../user-server/internal/app/approval_runtime_wiring.go) |
| `FF_LTC_RECOVERY_WORKER` | [实现](../../user-server/internal/app/recovery_worker_wiring.go) |
| `FF_LTC_SAGA_COMPENSATION` | [实现](../../user-server/internal/service/config_param_seeds.go) |
| `FF_TOOL_AUDIT_DB` | [实现](../../user-server/internal/app/tool_executor_wiring.go) |
| `FF_TOOL_CIRCUIT_BREAKER` | [实现](../../user-server/internal/app/tool_executor_wiring.go) |

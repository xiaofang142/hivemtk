# 工作流更新与发布的客户端修订保护

日期：2026-12-17。负责人：本后端修复会话。基线：`40b8d5536059a9b5672de77a6ecaead24771dfbb`。分支：`fix/workflow-revision-20261217`。工作树：`/Users/xiaofang/worktree/hivemtk-workflow-revision-20261217`。

本批仅认领 `user-server/internal/{controller,dto,service,repository}/workflow_orchestrator.go`、对应工作流测试及本文。前端由原作者同步；主会话统一运行 Go、DB、build、vet 并决定集成。本会话没有运行这些命令，没有生产、真实消息、历史重放、浏览器、automation、推送或部署操作。

## 根因与决策

旧更新在收到请求后读取数据库，将最新 revision 当作用户的预期，再做 CAS。两名编辑者都检查过 revision 0，B 保存到 1 后，A 的旧内容仍可按服务端新读到的 1 写入。旧发布校验读取到的定义后，只按 draft 状态转换，定义在校验与转换之间改变仍可能被发布。

现有 [WorkflowVersion 模型](../../user-server/internal/model/workflow_orchestrator.go) 的 revision 为 `int`、`not null;default:0`，创建请求不指定它，新版本从 0 开始。这里只核对了源码与模型声明，未查询任何实例的实际数据。

更新与发布均选择必填 `*int expected_revision`，区分缺失与合法的 0。未采用可选兼容：字段省略时自动采用最新 revision 会完整保留覆盖窗口，等于绕过 guard。旧调用不提供字段将明确返回 400，前后端须组合验收，不能只单独上线后端。

服务端读取仅用于租户作用域、定义与状态校验；客户端传入的 expected revision 贯穿到最终原子写，不被新读取值替代。草稿更新按 `tenant_id/id/status=draft/revision=expected` 写入；已发布和已归档的同定义元数据更新按 `tenant_id/id/status=读取状态/revision=expected` 写入，仓储不再回写 definition。发布按 `tenant_id/id/status=draft/revision=expected` 原子转换。三种成功写均令 revision 加 1；0 行为冲突，无自动重试或重新插入。

租户谓词使用仓内 `tenant.WriteTenantID(ctx)`：on 模式缺绑定拒绝写入，off 模式按已有单租户默认值处理，显式绑定始终优先。原 GORM 租户回调保留，新增谓词不依赖客户端 tenant 字段。name、description、changelog、definition 的允许更新范围沿用已有业务检查，tenant、workflow_id、version、created_by 不进入更新字段集。

路由继续由 [workflow_orchestrator_routes.go](../../user-server/internal/router/workflow_orchestrator_routes.go) 的管理员组保护更新与发布；未新增路由、放宽角色、数据 scope 或加入任何审批豁免。发布继续执行完整图、节点和动作校验；已发布或归档定义的不可变检查保留。该版本发布入口未接入独立发布审批服务，本批不增设或绕过其他审批链。

## 给前端作者的最小接口契约

| 调用 | 请求 | 结果 |
|---|---|---|
| `GET /api/workflows/versions/:id` | 不变 | 使用该画布加载时的 `revision`，不可用 `version` 或 `updated_at` 替代 |
| `PUT /api/workflows/versions/:id` | 原 name、description、definition、changelog 加 `expected_revision: 非负整数` | 成功 HTTP 200、`code:0`；revision 原子变为提交值 + 1 |
| `POST /api/workflows/versions/:id/publish` | JSON body `{"expected_revision": 非负整数}`，`Content-Type: application/json` | 成功 HTTP 200、`code:0`；仅发布已确认的 draft revision，成功后 revision + 1 |
| 缺字段、null、负数、字符串、非整数 | 不进入业务写入 | HTTP 400、既有 `INVALID_PARAM_1001` |
| 修订漂移、重复发布、发布状态不符、已发布定义改写 | 不覆盖、不发布 | HTTP 409、既有 `WORKFLOW_STATE_CONFLICT_8301` |
| 有效请求指向不存在或租户不可见的版本 | 无写入 | 沿用 HTTP 404 |

成功响应继续不返回版本对象。自动保存后发布可使用本次成功 PUT 的 expected + 1；若回读，必须核对回读的 revision 与该成功写一致后才沿用原确认。不能盲用新 GET 的最新 revision 发布，因为它可能已经属于另一编辑者。409 时保留本地编辑，重新读取并让用户确认差异，不自动换 revision 重提。网络结果不明也不能推断写成功或直接采用最新值。

前端共享调用点：

- [api/workflowOrchestrator.js](../../user-web/src/api/workflowOrchestrator.js)：`updateVersion(id, body)` 传字段；`publishVersion(id, body)` 新增请求体。
- [Editor.vue](../../user-web/src/views/workflowOrchestrator/Editor.vue)：保存用加载画布的 revision；发布用所确认内容对应的 revision；确认期间或请求期间本地画布变更继续由原作者保护。

共享脚本只报告，不覆盖：

- [test_workflow_api.sh](../../user-server/scripts/test_workflow_api.sh)：更新请求及发布请求均缺字段，适配时由主会话从合成版本的读取/成功写证据维护 revision。
- [regression/workflowOrchestrator.sh](regression/workflowOrchestrator.sh)：`case_1125_publish_missing_version_404` 要发送合法 `{"expected_revision":0}` 才能继续验证 404；空 body 现在先返回 400。

Controller 保留并更新 Swagger 工具消费的 `@Param` / `@Failure` 指令。预生成的 `user-server/docs/{docs.go,swagger.json,swagger.yaml}` 未认领且未重新生成，主集成者若发布这些文档须统一生成，不能据旧 schema 判断字段可省略。

## 回归用例与确定性交错

新增三个分层测试文件，先编写反例，再修改实现；本轮没有 Go 红绿实跑证据。

| 测试文件 | 约束 |
|---|---|
| [controller/workflow_orchestrator_revision_test.go](../../user-server/internal/controller/workflow_orchestrator_revision_test.go) | 更新/发布 missing、null、负数、类型错误返回 400；显式 0 成功；A GET 后 B 更新，A 更新或发布旧 revision 得到专用 409；合法字段的缺失目标仍是 404 |
| [service/workflow_orchestrator_revision_test.go](../../user-server/internal/service/workflow_orchestrator_revision_test.go) | Service 不允许绕过字段检查；双编辑者陈旧写/发布；成功发布递增；重复发布冲突；发布前旧修订不得用于发布后元数据更新 |
| 同一 service 文件的 `TestWorkflowRevision_AtomicWriteRejectsChangeAfterServiceRead` | GORM `Before("gorm:update")` 一次性回调固定插入 B 的成功保存，确保发生在 A service 读取之后、A SQL 之前；分别覆盖草稿更新、发布、已发布和归档元数据写，断言 A 冲突且 B 内容/状态保留；无 sleep 或概率调度 |
| [repository/workflow_orchestrator_revision_test.go](../../user-server/internal/repository/workflow_orchestrator_revision_test.go) | 三写入均拒绝其他租户、缺租户、陈旧 revision 和修订正确但状态已变更的写入；关掉租户回调后显式 tenant 条件仍挡住跨租户；成功仅递增一次，即使提交不同归属也保留 tenant/创建者；元数据写不覆盖 definition |

既有 wf07、fa08、定义校验、服务 deep 与 controller 流程测试已逐文件适配必填字段，使用创建/读取到的 revision，保留定义有效性与已发布不可变断言。

主会话在其资源槽和既有测试库配置下运行（本会话未运行）：

```sh
GOMAXPROCS=2 go test -p 1 -count=1 ./internal/dto ./internal/repository ./internal/service ./internal/controller -run 'TestWorkflowRevision'
GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service ./internal/controller -run 'TestFAWF07|TestFAWF08|TestWO_|TestWOCtrl_|TestWorkflowOrchestrator|TestValidateWorkflowDefinition|TestActionNodeExecutor_UnknownActionZeroSideEffects|TestWorkflowDispatcher_UnknownNodeTypeFailsExecution|TestTriggerAndActionAdvanceAlongDefaultEdge'
```

命令工作目录为 `user-server/`。第一条覆盖本批新回归，第二条覆盖适配调用及原定义/状态契约；之后由主会话根据最终组合完成 build、vet、Go/DB 和前后端契约验证。未运行或跳过不得记为通过。

## 本会话检查与阻断归属

已执行 `git diff --check`，无空白错误；Go 文件用 gofmt 格式化和解析。这些检查不证明类型检查、编译或运行通过。

- `gofmt -l <本批 12 个 Go 文件>`：退出 0，输出为空；`git diff --cached --check`：退出 0。
- `python3 scripts/check-md-links-offline.py .`：定向暂存后退出 0，扫描 402 份 Markdown，断链 0 处。
- `python3 scripts/check-layer-boundary.py`：退出 1，`controller/report.go` 引用 repository。
- `bash user-server/scripts/check_naked_goroutine.sh`：退出 1，`inbox_reply_message_batch.go:212`、`platform_inference_catalog.go:179` 两处裸 goroutine。
- `bash user-server/scripts/check-gorm-only.sh`：退出 0，业务包零 Raw/Exec。
- `bash scripts/check-architecture.sh`：退出 1，共 5 个错误：上述 report 跨层、`profile_report_service.go` 与 `profile_report_service_test.go` 冗余后缀、`repository/agent_quality_ingress.go` 与 `repository/profile_batch.go` 上下文抽查；另有 `service/agent_work_failure.go` 接口警告。完整输出位于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/workflow-revision-architecture-20261217.log`。
- 上述全部 8 个报错/警告文件逐字节比对 `git show 40b8d5536:<path>` 均一致，属于主组合基线，未修改。由主集成者协调对应所有者；基线门禁未消除前本批不能宣称全部门禁通过。
- Graphify 指定更新命令退出 1：`ModuleNotFoundError: No module named 'graphify'`；工作树无 graphify-out 报告，未安装依赖或生成额外图文件。解除条件是主会话环境提供既有 graphify 包后重建。
- Go/test/DB/build/vet、API/浏览器及红绿运行均为 **not-run（用户明确分工）**，本报告不据静态检查宣称运行已修复。

当前交付状态为本地候选、待主会话组合验证。主会话还须按测试规范运行 `python3 scripts/api_verify_full.py`（涉及 API/DB，本会话未运行），补齐上述运行验证与前端/共享脚本适配后决定集成；未推送、未合并、未部署。

# 管理端配置表单审计

审计日期：2026-12-14

## 范围与结论

核查渠道账号、系统用户、自动回复智能体、线索发现智能体和客户画像智能体五类配置表单。前端回归覆盖表单加载、编辑、保存和历史值保留；服务端重点检查账号输入校验与智能体配置到 LLM dispatcher 的运行时传递。

| 表单 | 审计发现与处理 | 持久化路径 |
|---|---|---|
| 渠道账号 | 隐藏数据授权编辑框，保存时保留详情中的 `data_scope`。开启策略须启用对应模块并选择有效智能体。负责人每页读取 100 项，已选但不在员工列表中的 ID 显示为禁用选项并继续保存。回复和线索发现默认每 20 条群聊消息或 2 条单聊消息触发，关闭时保留已设阈值。客户画像由新消息触发。 | 管理列表 `GET /api/channel-accounts/managed`、编辑详情 `GET /api/channel-accounts/:id`、创建 `POST /api/channel-accounts`、更新 `PUT /api/channel-accounts/:id`。 |
| 系统用户 | 创建和管理员重置密码均使用遮蔽输入，要求 8–64 位并含大小写字母和数字。服务端按字节计长，重置时在查询用户前拒绝超过 64 字节的密码。企微 userid 与飞书 open_id 继续手动输入。Telegram chat_id 可空，非空时前后端均校验非零有符号 64 位整数，覆盖创建和更新。 | 列表 `GET /api/system/users`、创建 `POST /api/system/users`、详情 `GET /api/system/users/:id`、更新 `PUT /api/system/users/:id`、管理员重置密码 `PUT /api/system/users/:id/password`。 |
| 自动回复智能体 | 模型选项来自启用的模型目录；当前配置不在目录时显示为不可选的历史值，编辑保存继续携带该值。 | 模型目录 `GET /api/llm/models`；列表 `GET /api/ai-agents`；详情 `GET /api/ai-agents/:id`；创建 `POST /api/ai-agents`；更新 `PUT /api/ai-agents/:id`。配置的模型与回复生成参数进入智能体上下文。 |
| 线索发现智能体 | 模型下拉只提供启用模型；历史模型可见但不可新选；隐藏无效的模式控件，同时保留既有 `agent_mode`、头像和问候语。 | 模型目录 `GET /api/llm/models`；列表 `GET /api/manage/lead-mining-agents`；创建 `POST /api/manage/lead-mining-agents`；更新 `PUT /api/manage/lead-mining-agents/:id`；agent snapshot 的模型传给判定与 verdict 两类 dispatcher 请求。 |
| 客户画像智能体 | 模型下拉只提供启用模型；历史模型可见但不可新选；隐藏无效的模式控件，同时保留既有 `agent_mode`、头像和问候语。 | 模型目录 `GET /api/llm/models`；列表 `GET /api/manage/customer-profile-agents`；创建 `POST /api/manage/customer-profile-agents`；更新 `PUT /api/manage/customer-profile-agents/:id`；配置模型传给画像判定及重试请求。 |

## 运行时传递核对

- `LeadJudgeContext.AgentSnapshot.Model` 经 `leadJudgeDispatchRequest` 与 `leadVerdictDispatchRequest` 进入 dispatcher 请求；请求携带配置模型时 dispatcher 按该模型优先选择候选 provider。
- `CustomerProfileService` 将 agent 配置模型放入判定请求，空标签重试复用同一模型。
- 回复智能体的 `top_p`、`frequency_penalty`、`presence_penalty` 从 `AgentContext` 映射至 `SalesEngineConfig`，分别进入 agent-loop 与普通生成请求；dispatcher 将三项传给 provider 请求。
- 渠道策略、历史负责人提示及密码/通知提示已同步到九种语言；策略说明的导航副本与表单提示一致。

## 验证证据

- 前端定向 Vitest：六个相关测试文件、71 个用例通过，覆盖密码与 Telegram 边界、策略阈值和保存、智能体绑定、员工分页及历史负责人显示、启用模型目录与历史字段保留。
- 后端 TDD：将 `permission.go` 覆盖回基线的 `-overlay` 测试中，64 字节用例通过、65 字节用例因继续进入用户查询而失败；恢复修复后，两项边界用例通过。
- 后端定向 Go 回归：预算包装器运行 `./internal/service ./internal/aiagent/llm -count=1`，本轮筛选的 11 个测试函数（含模型路由子用例、密码/Telegram 输入边界和生成参数传递）全部通过；未执行真实数据库集成验证。
- 合并主干 `f43a3350f` 后，`python3 scripts/check-layer-boundary.py` 扫描 1932 个非测试 Go 文件，跨层违规 0。
- `make audit` 通过。API 契约检查覆盖 2159 条服务端路由，前端 1308 处调用均可解析。未提供本地覆盖率报告，且 8204 端口无服务，相关检查跳过。
- `gofmt -l` 检查本轮服务端修改文件，无输出。
- 合并后 `npm run lint:check` 通过，错误和告警均为 0。
- 全量前端 Vitest：此前完整运行 205 个测试文件、1949 个用例通过，Vitest 4.1.12，用时 224.12 秒。本轮再次执行被 420 秒命令超时终止；当次 Vitest 结果缓存记录 205 个文件、失败数 0，但命令未正常退出，故不计为完整通过。
- 前端构建：此前使用独立临时输出目录构建成功，Vite 用时 10.99 秒，PWA 生成 694 个 precache entries。
- 合并后 `npm run i18n:check` 检查 298 个视图。ar/de/en/es/fr/ja/pt/ru 每种语言 3290 个键，zh 基线 3267 个键，缺失键 0。
- `bash ../scripts/check-build-budget.sh go vet -p 1 ./...`：退出码 0。
- `bash ../scripts/check-build-budget.sh go build ./...`：退出码 0，实际以 `GOMAXPROCS=2 go build -p 1 -trimpath ./...` 执行；仅有第三方 `go-m1cpu` 的 clang 扩展警告。

## 覆盖边界

未执行浏览器逐元素页面点验，也未对真实 API 或数据库做在线读写验证。持久化与运行时链路由 API 路由、表单请求、服务调用和 dispatcher 参数构造的代码审查及组件/服务单测核对；因此不把本记录描述为线上端到端验证。

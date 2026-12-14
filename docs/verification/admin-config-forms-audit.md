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
- 合入 `82516dac4` 后，独立 PostgreSQL 测试库 `127.0.0.1:8217/user_db_test` 通过认证预检。以 `-tags integration -count=1` 运行 service、aiagent/llm、controller 和 router 四包定向测试，26 个测试函数全部通过，覆盖渠道策略与绑定、模型选择与重试、回复参数、智能体状态和系统用户表单。
- `TestSystemUserAdminFormPersistence` 以测试管理员和租户上下文调用实际 Gin 路由。7 次请求核对 HTTP 状态、业务码并回读数据库，验证越界 Telegram ID 不会新增账号，最小有符号 64 位 ID 可保存，非法编辑不会部分写入，省略与清空字段分别生效。65 字节密码被拒后哈希不变，64 字节密码生效且仅有一条重置审计。
- `python3 scripts/check-layer-boundary.py` 扫描 1932 个非测试 Go 文件，跨层违规 0。
- `make audit` 通过。API 契约检查覆盖 2159 条服务端路由，前端 1308 处调用均可解析。未提供本地覆盖率报告，且 8204 端口无服务，相关检查跳过。
- `gofmt -l` 检查本轮服务端修改文件，无输出。
- 合并后 `npm run lint:check` 通过，错误和告警均为 0。
- 合并 `f43a3350f` 后，Vitest 4.1.12 以两个 worker 运行完整管理端测试，216 个文件、2142 个用例全部通过，用时 931.63 秒。后续合入的 `91bf36c95` 仅涉及官网，`82516dac4` 只更新管理端 ESLint 排除规则，已复跑 lint。
- `2176c2a9a` 的 `npm run build` 用时 16.22 秒，生成 696 个 PWA 预缓存项，`dist/version.json` 的构建标识为 `2176c2a9a-1797224100937`。
- 合并后 `npm run i18n:check` 检查 298 个视图。ar/de/en/es/fr/ja/pt/ru 每种语言 3290 个键，zh 基线 3267 个键，缺失键 0。
- 本机默认 lint 工具由 Go 1.27.4 构建。通过独立 `GOBIN` 和 `make lint-install-force` 对齐 Go 1.27.5 与 golangci-lint 2.14.0。将触发 ST1005 的 Telegram 错误提示与前端中文提示对齐后，`make lint` 返回 `0 issues`，`make vet` 退出码 0。重新执行系统用户输入、Telegram 和路由持久化 4 个用例，全部通过。
- 合并后通过预算包装器执行 `GOMAXPROCS=2 go build -p 1 -trimpath ./...`，退出码 0。第三方 `go-m1cpu` v0.1.6 在 macOS 编译时产生两条 clang 数组常量折叠警告，均在依赖源文件中。

## 生产发布与只读回归

- API 链 A 于 `2026-12-14T15:38:57+08:00` 发布 revision `d27c08208983e7ad47857da755d1d079a6626162`。部署状态中的构建 revision 与提交一致，`vcs.modified=false`；线上二进制 SHA-256 为 `3a7ed7307639665510e02c31f877fdaa0168d77ef06e4c64ff989c84477bf478`，发布前回滚二进制为 `/www/wwwroot/hivemtk/user-server/user-server.bak-20261214-150411`。容器内和公网健康检查均通过，`https://workapi.xapptool.cn/api/health` 返回 HTTP 200、`status=ok`。
- SPA 链 D 使用同一提交构建，公网版本接口 `https://work.xapptool.cn/version.json` 返回 HTTP 200，`buildId=d27c08208-1797231631380`，构建时间为 `2026-12-14T07:00:37.541Z`。部署前快照为 `/www/wwwroot/hivemtk/user-web.snapshot-20261214-153948.tgz`，SHA-256 为 `8ef4fab8643bd2cfcc3d8d268c76628bd1631aac25e61b3d98f2a11362319a8f`；远端发布文件与本地构建产物核对一致，主页、`version.json`、`sw.js` 和入口脚本均可通过公网 HTTP 200 访问。
- 生产管理端以同一登录态完成五类表单的只读点验：渠道账号验证负责人列表、默认阈值、客户画像新消息触发和历史负责人保留；系统用户验证创建与重置密码的 8–64 位规则及字段；自动回复验证 token、temperature、RAG、连续回复上限和历史模型回显；线索发现验证判定配置、启用开关、人格与模型字段；客户画像验证画像池、判定配置、人格、模型和状态字段。所有弹窗均通过“取消”关闭，未提交生产写入。
- 生产线索发现编辑表单回显 `deepseek-v4.1-flash-1017（历史值）`，自动回复编辑表单回显 `Qwen2.5-3B-Instruct（历史值）`；两者下拉展开后仅保留对应历史值，未把它们当作当前可选模型。

## 生产模型目录限制

- 生产模型管理页显示“暂无模型数据，请新增模型或检查后端接口”。本轮刷新后的同源访问日志记录 `GET /api/llm/models` 在 `15:46:41`、`15:48:36`、`15:50:07`、`15:50:36` 均为 HTTP 200、响应 20 字节；20 字节与空列表响应 `{"code":0,"data":[]}` 一致。
- 线索发现和客户画像新建表单的模型选择器均显示“无数据”；自动回复新建表单同样没有可选模型。由于生产模型目录为空，本轮不能验证选择启用模型后的保存与运行时调用，也未为补齐目录而修改生产配置。该项是生产环境数据状态限制，不是本次表单代码发布失败。

## 覆盖边界

本机执行 `python3 scripts/api_verify_full.py api` 时，缺少 `HIVEMTK_DB_PASSWORD` 和 `HIVEMTK_ADMIN_PASS`，脚本在任何 HTTP 或 SQL 操作前以状态 3 退出。本地 8204 端口也没有运行验收服务。按[隔离 API 验收说明](../operations/API_CRM_ACCEPTANCE.md)注入专用测试账号和测试库配置、确认本地 API 连接同一 8217 测试库后可复验。该脚本未计入通过项。

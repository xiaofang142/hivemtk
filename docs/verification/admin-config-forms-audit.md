# 管理端配置表单审计

审计日期：2026-12-14

## 范围与结论

核查渠道账号、系统用户、自动回复智能体、线索发现智能体和客户画像智能体五类配置表单。前端自动化测试覆盖表单加载、编辑、保存和历史值保留。服务端重点检查账号输入校验与智能体配置到 LLM dispatcher 的运行时传递。生产回归仅查看表单和选项，未提交写入。

| 表单 | 审计发现与处理 | 持久化路径 |
|---|---|---|
| 渠道账号 | 隐藏数据授权编辑框，保存时保留详情中的 `data_scope`。开启策略须启用对应模块并选择有效智能体。负责人每页读取 100 项，已选但不在员工列表中的 ID 显示为禁用选项并继续保存。回复和线索发现默认每 20 条群聊消息或 2 条单聊消息触发，关闭时保留已设阈值。客户画像由新消息触发。 | 管理列表 `GET /api/channel-accounts/managed`、编辑详情 `GET /api/channel-accounts/:id`、创建 `POST /api/channel-accounts`、更新 `PUT /api/channel-accounts/:id`。 |
| 系统用户 | 创建和管理员重置密码均使用遮蔽输入，要求 8–64 位并含大小写字母和数字。服务端按字节计长，重置时在查询用户前拒绝超过 64 字节的密码。企微 userid 与飞书 open_id 继续手动输入。Telegram chat_id 可空，非空时前后端均校验非零有符号 64 位整数，覆盖创建和更新。 | 列表 `GET /api/system/users`、创建 `POST /api/system/users`、详情 `GET /api/system/users/:id`、更新 `PUT /api/system/users/:id`、管理员重置密码 `PUT /api/system/users/:id/password`。 |
| 自动回复智能体 | 新建时默认选中首个可用模型。当前配置不在选项中时显示为禁用的历史值，编辑保存继续携带该值。 | 模型目录 `GET /api/llm/models?purpose=agent`，列表 `GET /api/ai-agents`，详情 `GET /api/ai-agents/:id`，创建 `POST /api/ai-agents`，更新 `PUT /api/ai-agents/:id`。配置的模型与回复生成参数进入智能体上下文。 |
| 线索发现智能体 | 支持共享模型和租户自有模型。目录外的历史模型可见但不可新选。隐藏无效的模式控件，保留既有 `agent_mode`、头像和问候语。 | 模型目录 `GET /api/llm/models?purpose=agent`，列表 `GET /api/manage/lead-mining-agents`，创建 `POST /api/manage/lead-mining-agents`，更新 `PUT /api/manage/lead-mining-agents/:id`。智能体快照中的模型传给判定与 verdict 两类 dispatcher 请求。 |
| 客户画像智能体 | 支持共享模型和租户自有模型。目录外的历史模型可见但不可新选。隐藏无效的模式控件，保留既有 `agent_mode`、头像和问候语。 | 模型目录 `GET /api/llm/models?purpose=agent`，列表 `GET /api/manage/customer-profile-agents`，创建 `POST /api/manage/customer-profile-agents`，更新 `PUT /api/manage/customer-profile-agents/:id`。配置模型传给画像判定及重试请求。 |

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

## 首次生产发布与只读回归

首次审计发布提交为 `d27c08208983e7ad47857da755d1d079a6626162`。API 在专用 PostgreSQL 全量 `make test-go` 通过后于 `2026-12-14T15:38:57+08:00` 发布，容器内健康检查通过，公网 `/api/health` 返回 HTTP 200、`status=ok`。同一提交的管理端构建用时 6.10 秒，生成 696 个 PWA 预缓存项。公网 `/version.json` 返回 HTTP 200，构建标识为 `d27c08208-1797231631380`。二进制、静态资源哈希及两个回滚点见[生产变更台账](../operations/PROD_TOPOLOGY_CHANGES.md)。

同一账号逐页打开以下表单，查看后均点击“取消”。

| 表单 | 生产页面可见结果 |
| --- | --- |
| 渠道账号 | 新增时六个开关默认关闭，负责人下拉有两项。回复与线索发现均显示群聊 20 条、单聊 2 条，客户画像提示有新消息时触发。编辑页显示阈值范围 1–10000、关闭保留阈值及历史负责人提示。 |
| 系统用户 | 新建账号和重置密码均显示 8–64 位、含大小写字母和数字的要求。新建页可见企微 userid、飞书 open_id 和 Telegram chat_id，提示群组 ID 可为负数。64 字节上限由服务端测试验证。 |
| 自动回复智能体 | 新建页显示最大 token 数 2048、温度范围 0–2、RAG Top K 为 3、置信度 0.70、连续回复上限 5，模型下拉显示“无数据”。编辑页下拉仅有 `Qwen2.5-3B-Instruct（历史值）`。 |
| 线索发现智能体 | 新建页可见关键词、语义关键词、规则描述、启用判定、人设、系统提示词、模型选择器和状态。编辑页下拉仅有 `deepseek-v4.1-flash-1017（历史值）`。 |
| 客户画像智能体 | 新建页可见画像池、判定规则、启用判定、人设、系统提示词和状态。展开模型选择器显示“无数据”。 |

## 三类智能体的共享模型选项

首次回归时，模型管理页刷新后显示“暂无模型数据，请新增模型或检查后端接口”。管理端同源访问日志中，`15:46:41`、`15:48:36`、`15:50:07` 和 `15:50:36` 的 `GET /api/llm/models` 均为 HTTP 200、20 字节，长度与空列表响应 `{"code":0,"data":[]}` 一致。只读核查确认该租户没有自建服务商，默认租户的 7 条启用记录对应 3 个共享模型。最近 50 条带模型的画像任务均从旧模型回退。

原查询按服务商所有权过滤，导致三个表单都看不到调度器允许使用的共享模型。默认管理查询保留原有范围。三张表单改用 `purpose=agent`，服务端从运行中的调度器读取本租户可见的模型，排除已禁用、密钥失效、缺少所需平台代理和名称为空的记录。按模型标识去重排序后只返回 `model` 和 `enabled`。多租户模式下缺少租户上下文时返回空数组。列表反映配置可选范围，实际调用仍受服务商健康状况和调度策略影响。

修复前，真实路由测试和三类表单用例复现了空列表。合入 `fccb1ae38` 后，`23b1ca96e` 在独立 PostgreSQL 测试库上通过 `TestLLMRoutes_` 系列和 `TestAgentModelsRequireTenantInMultiTenantMode`。用例核对无自建服务商的租户能看到共享模型、另一租户的私有模型仅对所属租户可见、响应字段最小化及历史配置保留。管理端两份定向测试共 11 项通过，完整 Vitest 216 个文件、2142 项通过，用时 363.55 秒。`npm run lint:check` 通过，`npm run build` 用时 14.95 秒，生成 696 个 PWA 预缓存项。

### 共享模型修复发布与只读复验

前端 `cc47fa565` 和后端 `2a35e8444` 随 `23b1ca96e` 合入主干。`go build`、`make vet`、`make lint`、`make audit` 及架构检查通过。分层检查覆盖 1935 个 Go 文件，跨层违规 0 处，1308 个 API 调用全部匹配。联合发布版本 `cee506466` 通过专用 PostgreSQL 全量 `make test-go`，线上 `/api/health` 返回 HTTP 200、`code=0`、`status=ok`。

管理端发布版本 `0bc6157e9` 通过 22 项定向测试和完整 Vitest 测试（216 个文件、2143 项），`npm run lint:check` 与 `npm run build` 均通过。后续构建 `ebaf952fd-1797253452318` 的公网入口、主脚本及三张表单脚本与本次构建逐字节一致，详见[生产变更台账](../operations/PROD_TOPOLOGY_CHANGES.md)。

用首次回归的账号逐个展开模型下拉框。三个新增表单和三个编辑表单均列出 `deepseek-chat`、`deepseek-v4.1-flash-1017`、`deepseek/deepseek-v4.1-flash-1017-free`。

| 智能体 | 新增表单 | 编辑表单 |
| --- | --- | --- |
| 自动回复 | 默认选中 `deepseek-chat` | 保留 `Qwen2.5-3B-Instruct（历史值）` |
| 线索发现 | 初始显示“选择模型” | 已选中 `deepseek-v4.1-flash-1017`，不再标记为历史值 |
| 客户画像 | 初始显示“选择模型” | 保留 `Qwen2.5-3B-Instruct（历史值）` |

六次查看均取消退出，列表仍显示原模型。生产回归未保存配置，未发起模型推理。

## 覆盖边界

本机执行 `python3 scripts/api_verify_full.py api` 时，缺少 `HIVEMTK_DB_PASSWORD` 和 `HIVEMTK_ADMIN_PASS`，脚本在任何 HTTP 或 SQL 操作前以状态 3 退出。本地 8204 端口也没有运行验收服务。按[隔离 API 验收说明](../operations/API_CRM_ACCEPTANCE.md)注入专用测试账号和测试库配置、确认本地 API 连接同一 8217 测试库后可复验。该脚本未计入通过项。

# LLM / Embedding / Rerank 配置集中化与多账号调研论证

日期：2026-12-16

## 目标

1. `/llmRouting/list` 的模型列表改为 LLM 配置，新增/编辑支持「商户自有配置」与「平台下发配置」。
2. `/llmRouting/list` 菜单从客服智能体移到系统设置（后端菜单顶层 `system`）下作为二级菜单。
3. LLM、Embedding、Rerank 三种推理配置统一支持商户自有 / 平台下发两种来源，并支持多账号。
4. 全系统使用 LLM / Embedding / Rerank 的页面只从集中配置引用（下拉选择），不再手工填写总配置表或直连凭证。
5. 配置切换后用线上真实数据验证 AI 智能体、客户画像智能体、线索发现智能体。

## 现状盘点

- 集中配置页：`user-web/src/views/llmRouting/List.vue` + `InferenceConfigPanel.vue`。
  - Embedding / Rerank 已支持 `source=direct|platform`，后端 `PUT /api/llm/embedding-config/tenant`、`PUT /api/llm/rerank-config/tenant` 已持久化 `accounts` 数组与加密 API Key。
  - 前端此前固定提交 `accounts: []`，会清空多账号；`InferenceConfigPanel` 还存在平台选项 computed 多余闭合符的语法问题。
  - LLM 仍是旧「模型列表」单账号表格 + 手工新增模型，`CreateModel` 强制 `source=self` 与单 BaseURL/APIKey。
- 运行时：
  - Embedding 租户配置通过 `providerpool` 按账号轮询调用。
  - Rerank 租户配置只取池中第一个账号构造单账号配置，未真正按请求轮换。
  - LLM Dispatcher 只按单个 provider 字段调用；全局 `llm.global_override` 的 accounts 只用于默认配置路径。
  - 平台下发 Embedding / Rerank 走 `CallPlatformInference` 代理；平台下发 LLM 走 `LLMProxyClient.ChatCompletions`，代理目标名必须等于平台 provider_name。
- 使用方：
  - AI 智能体（`aiAgent/Edit.vue`）、客户画像智能体（`customer360/ProfileAgents.vue`）、线索发现智能体（`leads/MiningAgents.vue`）、Playground、意图识别展示、RAG 产品配置均通过集中 API 下拉引用模型，无凭证输入框。
  - `RagProductManagement.vue` 仍有隐藏的旧 direct 字段默认值，需要清理提交载荷，避免写出废弃的直连字段。
  - `ConfigParams.vue` 已隐藏原始 override 配置并提供跳转集中配置页入口。
  - Connectors / CustomIntegration 中的 base_url / api_key 属于第三方连接器或自定义集成凭证，不属于 LLM / Embedding / Rerank 模型配置，保留。

## 方案论证

- LLM 平台下发不复制平台密钥：新增平台 LLM 目录接口，只返回 provider_name / display_name / model / api_type / vendor / plan_code 元数据；商户在 LLM 配置中新增一条租户归属的 `source=platform` 配置，记录 `platform_provider_name`，持久化后由 Dispatcher 通过平台代理转发（`ProviderName` 使用平台目标名）。全局平台同步行仍保留用于展示/兼容，但租户配置可独立启停与测试，避免商户修改全局平台行。
- LLM 商户自有配置：`llm_providers` 增加 `accounts_json` 保存多账号（BaseURL / APIKey / Model / APIType / QPS / Burst / MaxConcurrency / Weight），API Key 使用现有主密钥加密落库、响应只返回 `api_key_set`；顶层 BaseURL / APIKey / Model 与第一个账号保持一致以兼容现有列表与路由引用。Dispatcher 按 provider 维护账号游标逐请求轮换，单账号行为不变。
- Embedding / Rerank 多账号：后端已支持账户数组与密钥合并，本次补齐前端账号编辑、回填与保存，并修复 Rerank 运行时按请求轮换账号。
- 平台模式单次只选择一个平台下发 provider，不使用本地账号；商户自有模式支持 1..N 个账号，至少第一个账号作为兼容主配置。
- 限制说明：当前 providerpool 与 LLM 账号轮换为按请求轮询 + QPS 限流，不含完整熔断/并发调度；满足多账号并发分担与界面配置需求，后续可再引入统一调度器。

## 验证策略

- 单测：菜单迁移、LLM 两类来源新增/更新/列表脱敏、多账号持久化与 Dispatcher 轮换、Rerank 多账号轮换、前端配置面板与列表渲染。
- 构建：Go 定向测试、`go vet ./...`、`go build ./...`、`gofmt`；前端定向 Vitest、ESLint、`vite build`。
- 线上：部署后用 ego-browser 在 `/llmRouting/list` 分别切换三种推理为平台下发与商户自有（读取平台配置值填入），并用线上真实数据触发 AI 智能体 / 客户画像智能体 / 线索发现智能体流程，记录接口返回与页面截图；复查所有引用下拉与展示。

## 2026-12-17 列表与修改专项审计

### 审计范围

- LLM 配置：`user-web/src/views/llmRouting/List.vue` 的列表展示、编辑/新增弹窗、状态切换，`user-server/internal/controller/llm_routing.go`、`user-server/internal/service/llm_routing.go`、`user-server/internal/service/llm_provider_config.go`、`user-server/internal/router/service_routes.go` 的读取与更新链路。
- Embedding / Rerank 配置：`user-web/src/views/llmRouting/InferenceConfigPanel.vue` 的列表、行编辑、新增账号、移除账号、保存，`user-server/internal/controller/embedding_config.go`、`rerank_config.go` 与全局 `llm_config.go` 的更新链路。
- 密钥回显路径：默认脱敏、`include_api_key=1` 按需回显、管理员权限边界。

### 已确认并修复的问题

1. **LLM 详情按需回显密钥缺少管理员校验**
   - 现状：`GET /api/llm/models/:name?include_api_key=1` 仅经过登录鉴权，非管理员登录角色可读取租户商户自有 LLM API Key。
   - 修复：`GetModel` 在 `include_api_key=1` 时校验 `role == admin`，否则返回 403；默认脱敏详情、列表、`purpose=agent` 保持原有登录角色可用。
   - 测试：新增 `llm_routing_get_model_auth_test.go`，覆盖 staff 显式回显被拒且响应无密钥、staff 脱敏详情、admin 显式回显、admin 脱敏详情。

2. **Embedding / Rerank 行编辑“移除账号”不生效**
   - 现状：`removeSelectedAccount` 仅 `splice` 后即关闭弹窗，关闭 watcher 用已持久化数据重置表单，移除结果被丢弃且未调用保存。
   - 修复：移除后保持弹窗打开，将 `dialogAccountIndex` 调整到剩余有效账号，列表展示剩余账号；保存时提交移除后的账号数组。行编辑加载密钥时将回显的全部账号密钥写入内存，切换剩余账号不出现空白密钥。
   - 测试：前端新增移除账号用例，验证弹窗保持打开、剩余账号密钥正确、保存载荷仅包含剩余账号。

3. **API Key 会在端点变化或新账号时被静默复用**
   - 现状：Embedding / Rerank / 全局 LLM 更新时，账号空 API Key 在无匹配旧账号时会回退到旧顶层 Key；LLM `normalizeProviderAccounts` 还会按数组索引无条件复用旧账号 Key，即使 `base_url`/`model` 已变化；顶层兼容路径在端点变化时也保留旧 Key。
   - 修复：统一按 `base_url + model` 端点匹配继承旧 Key；已匹配的旧 Key 使用 `used` 标记避免重复分配；端点变化且 Key 为空时保持为空；请求仅更新启用状态（`base_url` 与 `model` 都为空）时保留旧 Key；不跨账号/跨端点回退旧顶层 Key。LLM 旧顶层路径在端点变化且 Key 为空时清空首账号 Key。
   - 测试：新增 controller 更新测试与 service 辅助函数测试，覆盖同端点保留、改端点清空、新端点不继承、重复端点不重复分配、clear sentinel 清空、旧顶层路径端点变化清空。

4. **Embedding / Rerank 账号级校验缺口**
   - 现状：逐账号未校验 `base_url` / `model` 必填、协议白名单、Embedding 维度白名单及 URL 合规（空 `base_url` 会被跳过）；平台模式下禁用状态可保存空 `provider_name` / `model` 或非目录模型。
   - 修复：非平台模式逐账号校验必填端点、协议白名单、Embedding 维度 0/1024、URL 合规，禁用状态也拒绝结构性非法值；平台模式始终要求 `provider_name` 与 `model` 非空且命中平台目录。前端保存平台模式时同步校验必填。
   - 测试：controller 更新测试覆盖缺字段、非法协议、非法维度、非法 URL、禁用态非法账号、平台空选择与非法目录均返回 400，合法平台目录可保存。

5. **LLM 编辑弹窗早开导致空白密钥与并发打开**
   - 现状：`showModelDialog` 未等待平台列表和含密钥详情返回就打开弹窗；详情失败静默回退脱敏列表行，打开后 API Key 为空；无 loading/防并发。
   - 修复：等待平台列表与 `include_api_key=1` 详情完成后才构造表单并打开弹窗；按钮按行显示 loading 并阻止并发；失败提示“API Key 读取失败，请稍后重试”且不打开空白弹窗，可由用户重试。
   - 测试：前端新增延迟详情用例（请求期间弹窗未开且按钮 loading，返回后密钥非空）与失败用例（提示重试、不打开空白弹窗、loading 清除）。

6. **LLM 修改保存重复提交与顶层模型字段不一致**
   - 现状：提交使用异步校验回调，且弹窗确定按钮无保存中保护；self 模式下顶层“模型标识”表单项与首账号模型可能不同步或不一致。
   - 修复：`submitModel` 改为等待 `validate()` 并增加 `savingModel` loading/禁用防重复提交；self 模式隐藏顶层模型标识，统一以首账号模型作为顶层兼容字段；platform 模式保留顶层模型标识只读展示。
   - 测试：前端定向用例回归通过，构建通过。

7. **LLM `NoFC` 开关无法关闭**
   - 现状：后端 `UpdateModel` 使用 `info.NoFC || old.NoFC`，显式提交 `false` 无法关闭。
   - 修复：`LLMProviderInfo.NoFC` 改为 `*bool`；显式 `true/false` 更新对应值，字段缺失（如仅切换启用状态）保留旧值。
   - 测试：service 测试覆盖显式关闭、重新开启、缺失保留。

### 验证结果

- 后端定向单测（通过）：
  - `GOMAXPROCS=2 go test -p 1 ./internal/controller -run 'Test(EmbeddingUpdate|RerankUpdate|LLMConfigUpdate|InferenceKeyHelper|GetModelIncludeAPIKeyRequiresAdminRole)' -count=1`
  - `GOMAXPROCS=2 go test -p 1 ./internal/service -run 'Test(NormalizeProviderAccounts|DirectAccounts|UpdateModel|CreateModel)' -count=1`
- 后端静态与构建（通过）：
  - `GOMAXPROCS=2 go vet ./...`
  - `GOMAXPROCS=2 go build ./...`
- 前端（通过）：
  - `npx vitest run tests/unit/inference_config_panel_dialog.test.js tests/unit/llmRouting_platform_usage_tab_render.test.js`：2 个文件、9 个用例通过。
  - `npx vite build`：成功，buildId `07b4e9c1c-1797481666012`（构建产物未提交）。
- 环境阻塞（未绕过门禁）：
  - 全包 `go test ./internal/controller ./internal/service` 因本机未配置专用测试库密码（`POSTGRES_TEST_PASSWORD` / `POSTGRES_PASSWORD`）被测试安全门拒绝，未发起连接；本轮相关纯单测均已定向通过。
  - `internal/router` 真实数据库租户/权限测试因本机缺少安全门要求的专用测试实例端口 8217（`USER_POSTGRES_TEST_HOST_PORT`）被拒绝；权限逻辑已由 controller 单测覆盖，未修改测试安全门或使用其他端口绕过。

### 残余风险与后续

- 在线保存/恢复回归尚未执行本次审计修复后的版本；发布后需用 ego-browser 在线上验证 LLM/Embedding/Rerank 列表、编辑回显、移除账号保存、详情失败提示与禁用/启用切换，并确保不输出或截图泄露生产密钥。
- LLM 列表的状态切换与删除尚无按钮级 loading/防重复点击，属于体验优化项，未纳入本次修复范围。
- 允许商户自有账号不填 API Key（例如内网/免鉴权端点），本次未强制要求 Key 非空，仅确保不会静默继承其他端点密钥。

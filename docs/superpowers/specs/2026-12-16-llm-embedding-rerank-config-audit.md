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

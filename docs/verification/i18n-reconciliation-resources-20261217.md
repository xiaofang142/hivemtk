# i18n 剩余资源收口验证（2026-12-17）

## 范围与结论

- 固定基线：`42dd3bd5f9be22a8fb984eacc7780ccb90499e2f`。
- 任务分支：`fix/i18n-reconciliation-resources-20261217`。
- 独立红测提交：`0adc6de461826941e3f713a8f2432d534ce2174b`。
- 实现提交包含本报告，提交 SHA 以交接回执及 `git log -1 --format=%H` 为准。
- 已测产品及测试子树（`HEAD:user-web`）：`ce4971d1c5918d1e89dce37c997c08632c359823`。
- 仅修改指定 22 个产品文件，新增一个消费回归测试文件及本报告。22 个产品文件为九个完整语言包、十个中英文分包和三个现存 Vue 页面。
- 定向验证：11 个测试文件、175 项用例通过；三个改动 Vue 和新增测试的 ESLint 为零错误、零告警；19 个 locale 文件相对固定基线的键值差异符合下列精确集合。
- 本报告只代表上述定向验证。全量测试、全量 lint、构建和 i18n checker 均未在本任务树运行，fullfront 由主会话对最终组合集中执行一次。

## 64 项决策与根因

基线只读审计的 101 项孤儿中，模板族 37 项归主会话，本任务承接其余 64 项。静态孤儿结果混合了动态消费、已迁至组件局部消息的重复全局资源、真实退役资源及仍有对应界面的失联翻译，不能统一删除。

| 分类 | 项数 | 实施结果 |
| --- | ---: | --- |
| 动态消费保留 | 1 | 保留 `wecomcs.unknown` 及原值 |
| 局部消息替代 | 29 | 精确删除 WhatsApp 重复全局键，保留组件局部消息及其消费 |
| 精确退役 | 31 | 删除下列已由现存界面替代或退役的键 |
| 迁回现存界面 | 3 | 两个企微提示键恢复消费；分类按钮译值迁入业务命名空间 |

### 动态消费与必须保留项

`account-manage.vue` 通过 ``t(`wecomcs.${replyState(row)}`)`` 消费状态；渠道目录缺项时 `replyState` 返回 `unknown`。新增测试在组件挂载后验证英文显示 `Unconfirmed`，因此 `wecomcs.unknown` 不是可删孤儿。静态提取器的动态引用识别由主会话处理，本任务未修改 checker 或 baseline。

`Profile.vue` 直接使用三个 `systemUser.*Placeholder`，`UserList.vue` 通过渠道映射继续使用它们。九语言的 `wecomPlaceholder`、`feishuPlaceholder`、`telegramPlaceholder` 均逐值保留。通知表单的渠道、接收身份、发送应用等标签已归 `employeeNotify`，本次只退役旧标签。

以下全局键被资源测试直接消费，继续保留原值：

- `whatsappDelivery.accepted`
- `whatsappDelivery.invalidTemplate`
- `whatsappDelivery.uncertain`
- `whatsappDelivery.sendingUnavailable`
- `whatsappJobHistory.creationUnavailable`

`wecomcs.confirmRotation`、`wecomcs.rotated` 及识别码页的微信客服分支均保留。新增回归覆盖该分支英文提示。

### WhatsApp 的 29 个重复全局键

`BulkMessaging.vue` 的 `deliveryText` 已使用 `useI18n` 局部消息，`WhatsappJobs.vue` 的 `jobText` 亦有局部消息。两组件和资源注册清单均未改动。

删除 `whatsappDelivery` 下的 26 个后缀，中英文完全一致：

```text
changed checkReceipt content createTemplate customer_service duplicate
editTemplate example filterLeads history invalidText loadedLeads marketing
missingReceipt noSender notification preview product queueId remove selected
sendNow timeout tooMany total variables
```

删除 `whatsappJobHistory` 下的 `deleteRecord`、`pageStatus`、`total`，中英文完全一致。发送确认、取消、失效号码、模板校验、结果不明、历史详情与删除说明等现存消费由原局部资源提供，相关组件回归通过。

### 31 个精确退役键

九个完整语言包各退役 24 个叶子键：8 个旧通知标签、2 个旧收件人提示、14 个根键。

| 命名空间 | 后缀 |
| --- | --- |
| `systemUser` | `feishuId`、`feishuShort`、`notificationChannels`、`notificationHint`、`telegramChatId`、`telegramShort`、`wecomId`、`wecomShort` |
| `bulkLeadHandoff` | `missingNumber`、`recipients` |

收件人计数／标签继续消费 `deliveryText('selected')`，线索选择页的号码校验继续消费 `selectionText('missingPhone')`，不回接已退役的全局文案。

14 个根键的精确集合：

```text
1. 初始化系统
2. 配置存储
3. 添加素材
4. 创建卡片
5. 开始营销
LLM 路由
任务已创建
加载草稿列表失败
请填写目标号码
请输入 AWS 存储区域
请选择分群类型
请选择目标线索
连接测试成功
配置加载失败,使用默认配置
```

这些根键对应退役引导步骤、历史任务创建／草稿提示或已迁移的配置与导航入口。九语言同步删除，未替换现存页面的其他提示。

其余七项为：`wecomApplication.{adminOnly,managed,profileHint}`、`wecomcs.{adminOnly,managed,profileHint}` 和 `businessCopy.guide.support`，均删除中英文资源；`businessCopy` 的空 `guide` 对象一并移除。现存企微配置页继续使用各自的 `policy`／`policyHint`、权限与配置逻辑，系统指南不再消费旧五步结尾说明。

此前口头计数中的“中文根孤儿 16 项”经固定基线独立复枚举只能确认 15 项：上述 14 项及下述 `新建分类`。本任务按这 15 项处理，没有为凑数扩大删除范围。

### 三项迁回现存界面与语言回落

两页按渠道目录的 `code === 'wecom'` 选择 `wecomApplication.confirmRotation` 和 `wecomApplication.rotated`。重置前提醒修改企微自建应用回调地址，重置成功后再次提醒。其他渠道继续使用原通用确认／新码提示；识别码页另保留 `wecomcs` 专用分支，取消操作仍不调用写入接口。

企微分包维持既有装配规则：英文使用英文分包，中文使用中文分包，另七语言在资源装配时使用中文分包。新增测试在两页分别覆盖 `zh`、`en` 和 `fr`，验证法语场景确实显示中文回落提醒。

素材分类弹窗的现存新增按钮由硬编码改为 `materialLibrary.createCategory`。九语言根键 `新建分类` 的既有值逐字迁移，不顺带重译：

| 语言 | 迁移值 |
| --- | --- |
| `zh` | `新建分类` |
| `ar` | `فئة جديدة` |
| `ja` | `新しいクラス` |
| `en`、`de`、`es`、`fr`、`pt`、`ru` | `Add Category` |

新增测试逐语言点击现存分类入口，断言按钮文本，再点击该按钮验证分类输入表单出现。未新增页面、入口或引导流程。

## 红绿证据与命令

命令均在本任务树的 `user-web/` 执行。测试通过已有依赖软链接运行，未安装或更改依赖。实测工具版本：Node `v24.22.2`、npm `11.19.1`、Vitest `4.1.12`、ESLint `10.14.0`、Vite `8.3.5`、Vue `3.5.43`、vue-i18n `11.4.29`。Vitest 使用 `jsdom`；相关 API 均为测试替身。

红测在任何产品修改前执行，并以独立测试提交留存：

```bash
npm run test -- tests/unit/i18n_resource_consumers.test.js --maxWorkers=1 --no-file-parallelism
```

退出码 `1`，`15 failed / 5 passed`，耗时 `5.31s`。失败项恰为两页各三语言企微回调提示（6 项）和九语言分类按钮（9 项）；其他渠道、微信客服、取消操作及动态未知状态五项通过。

实现后的三组定向测试：

```bash
npm run test -- tests/unit/i18n_resource_consumers.test.js tests/unit/i18n_resources.test.js tests/unit/identify_code_manage.test.js tests/unit/wecom_channel_accounts.test.js tests/unit/channel_account_policy.test.js tests/unit/material_upload_safety.test.js --maxWorkers=1 --no-file-parallelism

npm run test -- tests/unit/whatsappDelivery_contract.test.js tests/unit/whatsapp_jobs.test.js tests/unit/bulk_lead_handoff.test.js --maxWorkers=1 --no-file-parallelism

npm run test -- tests/unit/system_user_password_requirement.test.js tests/unit/profile_self_service_update.test.js --maxWorkers=1 --no-file-parallelism
```

| 组 | 实际结果 | 退出码 | 耗时 |
| --- | --- | ---: | ---: |
| 消费与直接页面回归 | 6 files / 86 tests passed | 0 | 19.75s |
| WhatsApp 局部资源与收件人交接 | 3 files / 66 tests passed | 0 | 29.34s |
| 员工通知与个人资料消费 | 2 files / 23 tests passed | 0 | 32.51s |

`i18n_resources.test.js` 同时核对所有资源均已登记、原始 JSON 与运行时预编译消息键集合一致、九语言分包装配与中文回落、五个必须保留的 WhatsApp 全局键及模板变量示例。该测试已包含在首组 86 项中。

定向 lint：

```bash
./node_modules/.bin/eslint src/views/channels/account-manage.vue src/views/channels/identify-code-manage.vue src/views/system/MaterialLibrary.vue tests/unit/i18n_resource_consumers.test.js --max-warnings=0
```

退出码 `0`，无输出、无错误或告警。仓根 `git diff --check` 退出码 `0`。

另在仓根用只读 Python heredoc 读取 `git show <固定基线>:<文件>` 和当前 JSON，扁平化后断言增删集合、共有键值相等及迁移值相等；该核对未写入任何产品文件，也未调用仓库 i18n checker。按同结果文件归组的输出汇总：

```text
ar/de/en/es/fr/ja/pt/ru/zh.json: each removed=25, added=1, changed=0
whatsappDelivery.en/zh.json: each removed=26, added=0, changed=0
whatsappJobHistory.en/zh.json: each removed=3, added=0, changed=0
wecomApplication.en/zh.json: each removed=3, added=0, changed=0
wecomcs.en/zh.json: each removed=3, added=0, changed=0
businessCopy.en/zh.json: each removed=1, added=0, changed=0
PASS: 19 locale file deltas match exactly; retained values and all locale JSON parse checks passed
```

九完整包的 `removed=25` 包含 24 个退役键和一个已迁移的旧分类键，新增的唯一叶子为 `materialLibrary.createCategory`。已额外断言三个通知 Placeholder、两套企微重置提示、`wecomcs.unknown` 及五个 WhatsApp 保留键值均等于基线，并解析目录内全部 locale JSON。

## 主会话集成与验收边界

本任务没有修改主树、frontend 作者树、`useSessionList`、user store 测试、checker、baseline、资源注册清单或装配逻辑。没有执行 Go、数据库、真实 API、浏览器、生产环境、推送或发布操作。依赖链接只在本任务树内使用，并在交付前解除。

主会话将本任务的测试提交和实现提交组合到最终候选后，在候选 `user-web/` 集中执行 fullfront；对应产品命令为：

```bash
npm run test
npm run lint:check
npm run build
```

主会话负责其 checker 修复、模板族 37 项和 frontend 作者提交的组合验证。本任务不以 175 项定向通过替代全量门禁，也不声称最终候选已通过 fullfront。

## 追加：候选 73bf69d93 的剩余 18 项（2026-12-17）

### 基线与归属

上一批测试／实现已由主会话采纳为 `0ae0beb0f`／`d1a643ce8`。本轮按用户指定从 `73bf69d9323bbc100fa6aeac01a85ae6e12a152f` 创建任务分支 `fix/i18n-remaining-status-20261217`，继续复用原任务工作树，没有更改主树。前文证据属于上一批；本节记录本轮输入及结果。

本轮仅修改 `ProfileAgents.vue`、`account-manage.vue` 的回复状态翻译小段、新增 `tests/unit/agent_model_status_i18n.test.js` 及本报告。没有修改 locale、resources、checker、baseline、`useSessionList`、user store 或其他会话文件，也未新增产品功能、API 或 JS 映射文件。

独立红测提交：`dc434e1e915a63d1100473054e7b0c050c8f3271`。本轮实现 SHA 以交接回执为准。

本轮已测 `user-web` 子树为 `25abba28fa7d57f81a3326e52103315dadd2c74d`，提交后按 `git rev-parse HEAD:user-web` 核验。

### 后端只读核对与有限集合

在写消费者测试前完整读取以下后端来源，未执行 Go、数据库或真实 API：

- `internal/controller/agent_model_status.go`：现有只读诊断接口返回 service 的状态对象。
- `internal/service/model_dispatch_outcome.go`：`AgentModelStatus` 的四项诊断为 `int`；加载状态重分类、请求结果分类及回退标记均在此定义。
- `internal/aiagent/llm/dispatcher_outcome.go`：`ModelRuntimeStatus` 和 `ModelDispatchFailure` 的返回分支。
- `internal/aiagent/llm/dispatcher_failure.go`、`dispatcher_agent_model.go`：结构化失败分类和模型回退标记。
- `internal/repository/model_dispatch_outcome.go`：`last_failure` 优先取最近的非空 `failure`，否则取 `selection_reason`。

当前 `reason` 集合为 `available`、`unregistered`、`disabled`、`unselectable`、`not_loaded`、`no_route`、`global_override`、`rate_limit`、`unspecified`。后端失败分类增加 `timeout`、`cancelled`、`call_failed`、`invalid_response`、`unauthorized_fallback`；`last_failure` 也可能携带上述选择失败原因或为空。

`requested_model_unavailable` 当前是模型回退标记，不是当前 `Status` 方法直接设置的 reason。旧动态展示能翻译该既有分类，本轮有限映射继续兼容它；未修改后端以制造返回值，也未将其宣称为当前 reason 的实际分支。

另两类资源不应伪装成后端 reason：`insufficient` 由现有统计的严格 `denominator === 0` 显示“暂无样本”；`yes/no` 仅由严格布尔值 `true/false` 消费。当前后端实际返回的四项整数计数（含零）保持数字，缺失、空值或不符合计数／布尔类型的值显示 `—`。不会把 `0/1` 或字符串 `"false"` 强制转成布尔。

### 根因与最小实现

原来的 ``t(`agentModelStatus.${reason}`)`` 将任意 API 文本拼成翻译 key，已知分类虽可展示，静态资源核对却无法得到精确引用，未知分类还会泄露 `agentModelStatus.future_reason` 等不存在的 key。现改为组件内响应式有限映射，每项通过完整字面量调用 `t`，状态与失败共用该映射；非字符串或不在映射自身属性内的分类统一显示 `—`，`constructor`／`__proto__` 不会命中原型属性。

17 项模型资源均保留原值并接入对应展示：14 个状态／失败／兼容分类，1 个零样本说明，2 个严格布尔译文。另有已在统计区消费的 `unspecified` 同样列入有限分类映射。

账号页仍由原 `replyState` 判定 `enabled/disabled/unknown`，只把动态前缀消费替换成这三个状态的明确翻译映射。渠道目录缺项仍显示“待确认／Unconfirmed”，停用账号、缺少智能体绑定或关闭自动回复仍显示“关闭／Off”，启用判据及标签类型未改。

### 真实消费者红绿验证

新文件以真实组件、Element Plus 和全局 i18n 挂载，通过已存在的账号诊断入口触发请求替身，断言诊断面板文本与账号回复标签；不以测试内直接调用翻译代替产品消费。覆盖 `zh/en/fr` 三语言，法语沿既有分包装配回落中文；包含已知分类、严格布尔、缺失或非法值、零计数、零样本、未知分类、账号回复三态，以及管理员点击后才读取、员工／客服角色无诊断入口的控制。

最终红测命令在任何本轮产品修改之前执行：

```bash
npm run test -- tests/unit/agent_model_status_i18n.test.js --maxWorkers=1 --no-file-parallelism --reporter=json --outputFile=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/agent-model-status-red-20261217.json
```

退出码 `1`，`30 failed / 90 passed / 120 total`；JSON 报告记录开始到测试完成 `7.596s`。每语言失败十项：严格布尔一项、缺失或非法值五项、未知分类三项、零样本一项。其余消费、整数计数和可见控制按原行为通过。红测文件单独定向 ESLint 退出码 `0`。

实现后定向命令：

```bash
npm run test -- tests/unit/agent_model_status_i18n.test.js tests/unit/agent_model_status.test.js tests/unit/customer_profile_agent_list.test.js tests/unit/i18n_resource_consumers.test.js tests/unit/i18n_resources.test.js tests/unit/channel_account_policy.test.js --maxWorkers=1 --no-file-parallelism

./node_modules/.bin/eslint src/views/customer360/ProfileAgents.vue src/views/channels/account-manage.vue tests/unit/agent_model_status_i18n.test.js --max-warnings=0
```

实跑结果：`6 files / 178 tests passed`，退出码 `0`，耗时 `18.10s`；ESLint 退出码 `0`，零错误零告警。现存测试同时覆盖模型计数、切换账号后忽略迟到响应、打开面板后切换英文、账号策略及上一批企微重置／九语言分类消费。资源装配测试亦通过。

只读 Python 定向核对确认：17 个指定模型 label 和 3 个回复状态都有完整字面量翻译引用；所有引用的模型键均存在于现有中英文资源；两个目标位置不再拼接动态翻译前缀。此核对未调用或改造仓库 checker，不代表真实孤儿门已完成 `18 → 0` 验证。

文档具名暂存后，在仓根执行 `python3 scripts/check-md-links-offline.py .`：扫描 `409` 个 Markdown，断链 `0`，退出码 `0`；`git diff --cached --check` 退出码 `0`。相对本轮基线的差异仅含上述四个授权文件。

### 交付边界与主会话待验

本任务未执行 full npm、构建、i18n checker、Go、数据库、真实 API、浏览器、LLM、消息、生产、secret 读取、监测、push 或 deploy。主会话负责将两次本轮提交组合到最新候选，运行真实 i18n 孤儿门确认 18 项归零，再集中运行最终组合全 npm／lint／build；上述未执行项不计为通过。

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

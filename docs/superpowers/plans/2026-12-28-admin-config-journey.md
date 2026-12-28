# 管理员配置旅程：二次调研与实施计划

日期：2026-12-28。产品仓基线 `28bcdcc09`，线上 `b99414fae-1798423526788`；两者管理端源码一致。目标：管理员从任务进入，完成配置后能解释谁负责、何时触发、最后能证实到哪一步。由本次会话负责集成，独立工作树 `feature/admin-config-journey`。技术栈：Vue 3、Element Plus、Vue Router、vue-i18n、Vitest。

## 开始实施前的复查

1. **分组仍会丢失。** 已登录管理端，单独打开飞书开放平台下的「管理渠道账号」，到达 `/channels/accounts`，显示「全部分组」；新增仍要求「请选择渠道分组」，已取消。新版已有三步引导与技术详情折叠，继续复用。`ChannelAccess.vue` 未传分组、`index.vue` 只转交账号 ID、`account-manage.vue` 新建时清空分组。平台应用有独立 ID，`platform_account_linker.go` 读取失败也可能没有关联值。不能用名字匹配或自动重复建号。
2. **纠正初审的画像口径。** `user-server/internal/dto/channel.go` 列表、详情与保存均支持六项阈值。`service/channel_account.go` 设置回复、线索单聊 2 / 群聊 20，画像单聊 1 / 群聊 100；`service/account_message_gate.go`、`customer_profile.go`、`profile_batch.go` 使用实际阈值。旧文案和测试认为画像一律逐条执行。原值优先，旧响应缺字段时不在修改无关项时回写推测值。
3. **暂停与解除。** `channel_account.go` 更新时，双范围关闭且 ID 不变可保留绑定，双关且 ID 为空才能移除。范围开启要求启用且类型匹配的同租户智能体。`controller/channel_account.go` 新建成功返回记录。供应链独立提交，部分成功后回读并仅重试绑定；缺少确切 ID 时停止后续操作。禁止将账号保存、平台接入、达到阈值、模型调用、渠道回执合并为成功状态。
4. **判断边界。** `webhook_group_ingress.go` 按平台检查 AI、回调等；`reply_authorization.go` 区分无策略、观察、强制和暂停，授权清单无法证明当前模式。账号检查按需查已保存的对象、关联平台及运行记录，仅使用与对象匹配的数据，说明未取得的策略、人工接管或回执。无依据不诊断某条消息。不要为诊断调用会同步映射的 `/managed`。
5. **人员与接收。** `service/channel_account.go:324` 下拉默认仅启用，显式按 `status=1/0` 查可见账号可覆盖停用项。`lead_notify.go:245,300,457` 已知账号取负责人，有有效线索订阅才用员工偏好，否则按路由。`employee_notify.go:464` 已有 `configured`、`sender_bindings`、`channel_ready`、`readiness_gaps`，支持按人取值；总览有分页上限。只显示可验证的接收配置、应用来源和缺项，未确定的路由明确标注。角色菜单、账号数据权限与负责人独立。单独恢复偏好保存。
6. **试答与模型。** `aiAgent/Edit.vue` 已有创建回读与知识库恢复；测试只发送已存 ID 与输入，运行时可能使用缓存、调用工具或消耗额度。区分上次保存和当前编辑，不承诺隔离或具体运行版本，进入面板零自动调用。`agent_model_options.go` 无完整价格、目录错误可能为空，显示可证实的模型与未知项，提供重试。通过嵌入原编辑器保留账号草稿；只采纳当前弹窗回传的合规回复助手，单独检查并保存。线索、画像和供应链沿用专用入口与规则。
7. **导入和凭据。** `knowledge_merchant_external.go:114–226` 同步、异步都真实导入。JSON 本地检查，远端只核对来源与参数，不伪装为正文预览。`llm_provider_config.go:37–93,159` 与 `llm_routing.go:549–602` 按地址、模型与位置保留密钥。旧单账号沿用顶层形态，不确定的同端点重排禁止静默复用，换地址、换来源明确影响。仅用已有无密钥详情，避免将秘密传入路由、日志和摘要。

## 方案与验收

选择在原页面渐进展示、按用途搜索已有入口。跨页只传白名单分组、来源和 ID，账号内容留在内存。沿用业务服务校验和权限，不增路由，不引入新的发送、授权、凭据集中存储或数据库写入路径。避免全流程强制向导：只开登录、接 API 都可独立完成。并行分工按下表文件隔离，主会话独占 Git、共享翻译注册和最终发布。

| 任务 | `user-web/src` 实施位置 | `user-web/tests/unit` 红绿验证要点 |
|---|---|---|
| 渠道续接和检查 | `views/channels/{ChannelAccess,index,adapter-account-manage,AccountRuntimeCheck}.vue` | `channel_group_access`、`channels_module`、`adapter_account_manage`、`account_runtime_check`：授权、分组与确切 ID、空态、过期响应、关联证据 |
| 账号决策 | `views/channels/account-manage.vue` | `channel_account_policy`、`channel_account_agent_types`、`account_manage_supply_chain_binding`：范围与阈值、停用、冲突、部分成功只重试绑定 |
| 登录和通知 | `views/system/UserList.vue`、`views/channels/OwnerNotifyPreview.vue` | `system_user_password_requirement` 及通知用例：默认站内，影响、身份、来源、部分失败不重复创建 |
| 试答和绑定 | `views/aiAgent/Edit.vue` | `agent_save_recovery` 及回传用例：保稿重试、创建后确认、测试不自动调用、校验类型 |
| 模型和知识 | `views/llmRouting/{List,InferenceConfigPanel}.vue`、`views/KnowledgeWorkspace/ExternalImport.vue` | 模型编辑与 `knowledge_external_template`：遮挡、留空保留、重排保护、本地预览、取消、真实导入确认及结果分支 |
| 接入导航与指引 | `layout/Layout.vue`、`i18n/resources.json`、`i18n/locales`、引导配置 | 分别检索模型、平台、扩展、知识推拉、两种 MCP 和业务回调；受限菜单不泄露，中文英文键一致 |

每组先补反例并以 `npm run test -- tests/unit/<用例文件> --maxWorkers=1` 观察失败，再改对应组件、跑同一组及关联测试、执行变更文件 ESLint，按通过的批次定向提交。初始六文件 80 例通过；首次克隆本地依赖缓存引用旧树 Vue，清除工作树内旧预构建和反向链接后复测正常。

集成核对七个场景：仅登录、原账号开单聊、暂停及群授权条件、通知恢复、模型加载失败、知识与 MCP 方向、未触发或无回执。执行 `npm run test`、`npm run lint:check`、`npm run build`、仓根 `python3 scripts/check-md-links-offline.py .`，按管理端发布规程核对产物与真实页面。用合成数据做写路径测试，线上只检查页面、筛选与取消，不提交业务配置。十人首选率和耗时属于后续用户研究，不从代码推算。

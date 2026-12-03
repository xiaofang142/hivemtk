# 执行记录 — plan: .specify/specs/029-account-message-policy/plan.md

## 2026-12-02 恢复点

- 本feature沿用既有工作树；不移动并行会话分支或覆盖其未提交文件。根目录task_plan.md/findings.md/progress.md属于另一轮工作，不写入。
- T001–T003完成。独立二审七项P1已纳入设计，仍须实现验证。
- T004/T005：先观察失败后实现六字段及两保存口；`go test ./internal/service -run '^TestChannelAccount(Policy|Manage)_' -count=1`通过（0.042s）；隔离PostgreSQL预检通过（0.021s）；迁移测试通过（0.272s）。尚未定向提交。
- T006/T007在途：前端三个行为用例已观察缺字段的失败，表单初步接线，locale/引导与通过验证未完成。
- Ruling: 复用页面导览注册表pageTours.ts，不改通用useOnboarding.ts — 现有消费者已支持页面配置 — 成本为保持现有导览接口兼容。
- Ruling: 保留当前工作树执行 — 已存在本轮未提交实现及并行工作，plan明确禁止移动其feature指针 — 成本为每次提交须精确复核并隔离其他会话hunk。
- Graphify报告和wiki索引在产品仓不存在；只有cache目录，不将缓存当架构权威。后续按既有源码查证，完成代码后尝试规定的重建命令。
- 错误记录：方案首次patch因末段匹配文字与文件不同失败；重读确认未修改后按实际段落修订。
- T006/T007：默认/独立开关/阈值保留/详情失败禁止保存三个行为测试已通过；新增九语言完整性与空态检查，首次检查误以为编译后的locale仍为字符串，已改为检查键与真实翻译结果。locale大patch首次因ru/pt原文不匹配失败，核对未应用后修正。
- T006/T007 验证：`npx vitest run tests/unit/channel_account_policy.test.js tests/unit/channel_semantics.test.js`通过18/18；账号页面与测试ESLint零警告；`npm run build`通过（8.44s）。页面导览增加稳定可见的策略说明锚点，空表提示及字段提示齐全，九语言均通过真实翻译检查。真实浏览器验收仍在T022。
- US1已定向提交dd774bcb1，尚未推送或发布。
- Ruling: 平台账号通过真实平台表校验后建立独立持久映射及默认关闭的规范账号，不以同数字ID或昵称关联旧账号 — 现库不存在可自证的关联 — 成本为管理员需为映射后的平台账号明确配置绑定和开关；管理列表同步使其在首条消息前可配置。
- T008：新增策略矩阵与身份边界测试已观察缺实现失败。平台映射集成测试已观察缺模型和仓储失败；正在实现，尚未通过。测试文件首次patch因单行goroutine与预期多行不符未应用，重读后修正并使用SafeGo。
- 2026-12-02 T008/T009 阶段验证：平台持久映射、默认关闭、同数字跨平台及命名空间隔离、并发读取和 v3.125.0 重复迁移与数据保留通过。管理列表只同步未映射项。统一门禁覆盖四项开关的16种组合、显式租户与命名空间、账号启用和智能体绑定；未迁移账号不再放行。
- Webhook 直连、统一入站、编排及排队执行入口已接回复门禁；自动路径按规范账号决策加载智能体，保留外部账号作为交付目标。可信适配器建立命名空间，冲突拒绝；空命名空间不再回落猜测。
- 门禁阶段命令 `go test ./internal/service ./internal/repository ./internal/migration/migrations -run '^Test(AccountMessageGate_|ModuleGate|ExplicitAccountGate|ChannelAccountPolicy_|PlatformChannelAccount|ShouldTriggerAIForUnifiedIngress)' -count=1` 已通过；此前全 service 回归超过120秒被终止，无全量通过结论。
- T010/T011 仓储阶段已有精确收据冻结、稳定周期与轮换租约、判定原子消费、冻结上下文、反连接恢复及事务副作用检查点；125条累计与20条背景、低ID晚提交、旧租约、并发领取和迁移测试通过。`go test ./internal/repository ./internal/migration/migrations -run '^TestLeadAnalysisCycle' -count=1` 通过（10.327s/3.565s）。尚未接入生产分析入口，不标记周期、上下文或恢复任务完成。
- T008–T023 仍须完成生产线索入口与恢复、回复周期、上下文预算处理、出站提交许可与ACK、Bridge/SageX、有界调度、故障承载和真实浏览器验收；以上阶段结果不代表全链路交付。

## 2026-12-02 汇合与组件浏览器验证

- 生产周期、恢复调度及副作用检查点已提交 `c7e15afdc`；完整冻结判定身份与预算提交 `ebaf71855`，历史作用域与ReAct隔离提交 `d8a566c65`。父会话仍须独立复核后两笔生产差异及出站最终提交。
- 已独立读取协调后的完整service日志与汇总：5571个顶层通过、0失败、10跳过，含子例8398通过，377.768s，exit 0。运行期间service/repository源码未变化，结束HEAD为 `c7e15afdc`；此前7项ACK/lease和2项历史作用域失败未再出现。回复夹具验收报告提交 `0004541c1`。
- 当前源码账号组件的真实浏览器操作已覆盖新建四开关默认关闭、阈值显隐及关闭保留、群聊20/单聊2默认值、1..10000输入边界、回复与线索阈值独立、六字段保存含显式false、重新读取回显，以及029新增中英文文案。使用本机内存合成接口，不覆盖真实后端持久化、认证、实际引导或收件箱链路。
- 证据及剩余缺口汇总见 [verification.md](verification.md)。T008–T023未因局部绿色结果整体勾选；当前协议故障/承载、真实后端与设备边界、最终全量门禁仍须完成。未推送、未发布。

## 2026-12-03 回复阈值续接

- 用户确认群聊/单聊回复阈值要独立于线索阈值配置；回复默认1（实现方保持既有频率的选择，已向用户说明），线索仍为群20/单聊2。按此补充T024，不覆盖此前六字段已验收记录。
- 当前隔离分支已快进到本地master `e3a46310c`；该基线增量仅为另一功能设计文档。Go服务包编译及六个门禁纯单测已在 `d4f5d87d5` 基线上通过；快进提交只改文档，没有改动服务代码，因此需在T024验证时重跑。
- T024进行中；尚未修改产品源码、运行本模块测试或提交。用户本轮要求未获明确批准不得执行不可逆操作，本轮计划在可验证修改后停于提交前，不合并或推送。

## 2026-12-03 T024 本地验收续记

- 回复阈值字段/默认值/保存与读取/管理DTO/迁移/UI显隐及保留/九语言和账号门禁已接通；当前工作树无提交。`git diff --check` 与本轮所有变更Go文件 `gofmt -d` 检查通过。
- Go定向验证通过：`GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestChannelAccountPolicy_|TestAccountMessageGate_UsesIndependentReplyThresholds|TestAccountMessageGate_IndependentConversationPolicies|TestAccountMessageGate_ModuleEntriesKeepScope|TestAccountMessageGate_IngressUsesConversationPolicy|TestAccountMessageGate_WebhookEntriesRejectDisabledPolicy|TestAccountMessageGate_BoundAgentUsesCanonicalDecision)$' -count=1`（0.066s）；迁移 `TestChannelAccountReplyThresholdMigration` 通过（2.168s）。本次controller验收单测限定为产品源文件及本验收文件后，带 `integration` 标签的持久化/独立开关、阈值边界、认证与租户隔离三项通过（1.046s）。常规整个controller integration测试包因未修改的 `inbox_inbound_acceptance_test.go:253` 使用 `channelgw.IngestMessage` 不存在的 `OccurredAt`、`ClientSeq` 字段而不能编译。
- SPA全量验证：`npm run lint:check` 零错误、6条既有警告；`npm run test -- --maxWorkers=2` 为162个测试文件、1413项通过（316.78s）；`npm run build` 通过（6.93s）。
- 全量 `./internal/service` 测试在600秒超时并失败，日志可见出站持久化 `ON CONFLICT` 缺唯一约束及 lifecycle store unavailable 等其他失败，不能作为全量通过证据。`GOMAXPROCS=2 go build -p 1 ./...` 与 `go vet -p 1 ./...` 均被当前仓库其他编译不一致阻塞：未改动的 `internal/router/router.go` 引用缺失符号/方法；vet另报 `internal/channelgw` 既有测试字段与类型不匹配。不得将其归因于本次阈值变更。层边界扫描此前通过（1872个非测试Go文件，0违规）。
- 运行时核对未通过规格验收：门禁 `Decide` 会返回群/单聊回复阈值，但 `auto_reply.go`、`inbox_ingress.go` 与 `webhook_ai.go` 的实际回复触发路径未读取该阈值，也没有按会话累计并比较新消息条数。因此不能声称配置大于1后会等到第N条才触发。回复周期/累计实现超出本轮既定范围，未擅自复用线索周期或定义新语义；T024继续保持未勾选，待明确回复阈值的运行时计数/成功消费语义并纳入实现验收。
- 本轮停在提交前：未提交、合并、推送、部署或清理工作树；保留 `user-web/node_modules` 既有软链接。

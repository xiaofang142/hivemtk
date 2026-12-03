# 实施任务

## Phase 1：调研与二审

- [X] T001 阅读仓库规范并调研账号、线索、回复和客户端链路，形成`spec.md`与`research.md`。
- [X] T002 根据调研形成`plan.md`、`data-model.md`、`contracts/account-policy.md`和`quickstart.md`。
- [X] T003 独立审查本feature设计的并发、恢复、兼容、测试，修订`plan.md`、`data-model.md`与`research.md`，保留七项验收于`design-review.md`。

## Phase 2：US1 账号策略

- [X] T004 [US1] 在`user-server/internal/service/channel_account_policy_test.go`补默认、校验、省略和false往返测试。
- [X] T005 [US1] 在`user-server/internal/model/channel_account.go`、`internal/dto/channel*.go`、`internal/service/channel_account*.go`及迁移中实现六字段。
- [X] T006 [US1] 在`user-web/tests/unit/channel_account_policy.test.js`补条件字段、默认与保存行为测试。
- [X] T007 [US1] 在`user-web/src/views/channels/account-manage.vue`、locale和`config/onboarding/pageTours.ts`接通配置与引导，复用`useOnboarding.ts`，验证并定向提交。
- [ ] T024 [US1] 按2026-12-03用户澄清，为群聊和单聊回复分别增加新消息阈值；后端默认1、范围1..10000、旧请求省略时保留，前端仅在对应回复开关开启时显示并保留关闭值。先增加model/DTO/服务/迁移/UI测试并观察失败，再完成两套保存与回读、九种locale、账号门禁阈值和目标测试；本模块验证后暂停在提交前，等待用户明确授权不可逆操作。

## Phase 3：US2 门禁与完整周期

- [X] T008 [US2] 在`user-server/internal/service/`补回复/线索独立门禁、群单聊、跨账号与所有入口测试。
- [X] T009 [US2] 在`internal/service/auto_reply.go`、`lead_discovery.go`及webhook入口统一执行账号策略。
- [X] T010 [US2] 在`internal/repository/`补持久周期阈值、重复、晚提交、并发、失败、重启与在途消息集成测试。
- [X] T011 [US2] 在model/repository/migration实现周期和收据、fenced领取与恢复，接入`lead_mining.go`并移除无条件群跳过。
- [X] T012 [US2] 在`internal/service/`补大于20条周期与昵称群名证据测试，统一历史快照、预算压缩和完成语义，验证并定向提交。

## Phase 4：US3 客户端可靠交付

- [X] T013 [US3] 在`user-web/bridge/test/`补ACK状态/完整scope/栅栏、存储失败恢复与账号切换测试。
- [X] T014 [US3] 在`user-web/bridge/src/core/downlink.js`实现耐久提交记录与完整ACK信封，修复全部终态路径。
- [X] T015 [US3] 在`user-web/bridge/test/`补超时迟到、队列隔离、单次click与Unicode边界测试。
- [X] T016 [US3] 在`core/channel-adapter.js`、`downlink.js`、`dom.js`、`sanitize.js`贯穿取消及身份检查，验证并定向提交。
- [X] T017 [US3] 在`../sagex/wechat-listener`与`../sagex/qq-listener`核验Room/ACK/安装作用域/乱序契约，补缺失用例并运行Gradle测试。

## Phase 5：US4 服务端与收件箱

- [X] T018 [US4] 在`user-server/internal/`验证ACK归属/租约、上报去重/背压和入站耐久确认，修复实证缺口并补故障测试。
- [X] T019 [US4] 在`internal/service/inbox_ingress_persist.go`及`user-web/src/`核验事件完整scope、去重和断线恢复并补测试。
- [X] T020 [US4] 在隔离环境执行并发承载与故障注入，将实际环境、吞吐、延迟和错误记录到本feature验证报告。

## Phase 6：最终验收与交付

- [ ] T021 运行对应Go/SPA/Bridge/SageX构建、静态门、全量测试与API验证，在`verification.md`记录真实证据。
- [X] T022 使用ego-browser逐元素验收账号表单、引导和收件箱，记录快照与截图路径到`verification.md`。
- [ ] T023 对照`spec.md`、`plan.md`、`tasks.md`运行converge，闭环剩余问题并定向提交推送，按发布规范交付。

任务证据和边界见 `verification.md` 的“任务与证据对应”及各分项原始报告。T017的Room/ACK/安装作用域/乱序契约和Gradle验证之外，已补实际上传器到隔离生产Go/PostgreSQL的断连、丢ACK、Room重开及去重验收；这不代表设备、完整应用启动、可信平台来源账号或下行执行通过。T019的浏览器恢复证据是恢复网络后手动刷新HTTP补读；T020限于记录的本机隔离负载，不代表生产规模验收。旧实现清理后的完整Go已通过165个独立测试包，35包无测试文件；后续新增跨端集成用例另有实际运行、vet及构建证据。Bridge跳过条件已修正，实际后端九项为5通过/4失败/零跳过，暴露全局预设渠道绑定账号出站403，许可与ACK仍受阻；普通全量1476通过/7项显式集成跳过。该阻断及上述运行时边界未闭环，T021、T023保持未完成；推送与发布须另获明确批准。

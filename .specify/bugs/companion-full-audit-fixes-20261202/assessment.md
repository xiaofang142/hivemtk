# Bug Assessment: 微信伴侣全链路审核缺陷整改

- Slug: companion-full-audit-fixes-20261202
- Created: 2026-12-02
- Source: 已完成的本地全链路代码审核及隔离探针；用户要求“发现的问题全部处理，处理了二次回归测试”。
- Verdict: valid
- Severity: high

## Report

2026-12-02 审核确认 C01/C02/C04、S01–S05 八项缺陷或风险，以及当前安装实例改造的 W01 持久化断点。完整证据在临时目录 companion-full-audit-20261202/AUDIT.md。本次自主使用唯一目录，不覆盖既有报告。

## Symptom

配置变化造成队列不可见和发送防重失效；待 ACK 前缀积压阻塞后续；跨账号 AI 判断、锁和内容去重相互干扰；批量 ACK 错误接受租约；过期任务抹去活跃租约；正文及凭据存在日志或重定向泄漏路径；安装实例身份落库为空引发序号冲突。

## Reproduction

1. 客户端真实 SQLite：轮换识别码或补填账号，旧 pending 可见数从 1 变 0，相同出站再次触发发送替身。
2. 客户端实际 ACK 循环：50 条未决在前，3 轮 150 次请求后正常第 51 条仍未提交。
3. 两个本机 HTTP 服务：跨源 302 后目标收到测试 X-Channel-Identify-Code。
4. 隔离 PostgreSQL 与内存缓存：同租户双账号共享会话 ID，最后消息或 AI 锁抑制另一账号；内容窗口同样冲突。
5. 业务 ACK 服务：交换两条消息租约或只提供共享时间批次中的部分 fence，2 条仍被确认。
6. 8 天前创建而刚认领的行被过期，合法 ACK 返回 duplicate 且无 terminal_status。
7. 安装 A/B 同账号会话各用 seq=17，实时、事务和历史持久化安装字段为空，第二条 23505，最终 1 行。
8. 日志风险由源码调用点、认证解析与写出实现确认；没有读取生产日志或发现线上可利用重定向。

## Suspected Code Paths

- 客户端 bridge_client.py、bridge_store.py、companion.py：scope、请求头、重定向、待 ACK。
- 服务端 repository/message_hub_inbox_ctx.go、service/inbox_ingress.go、service/inbox_ingress_ingest.go：AI 与内容窗口范围。
- repository/message_hub_inbox_outbound.go、service/inbox_ingress_outbound.go、service/outbound_ack_terminal_evidence.go：逐条 fence、租约与终态。
- bridge/handler_http.go、bridge/bridge_helpers.go：敏感日志。
- service/inbox_ingress_persist.go、model/message_event.go、model/ai_sales_champion.go：安装字段持久化及其已存在依赖。

## Root Cause Hypothesis

高置信度：若干环节使用不完整或不稳定身份，集合操作丢失消息与租约对应关系，恢复任务没有统一租约与调度约束。八项均有代码或执行证据；W01 属于当前未提交安装改造，没有冒充已发布回归。

## Proposed Remediation

保留既有安全终态约束和账号边界，修复各环节身份、租约和恢复语义，不增加默认外部服务或生产操作。scope 的连续性必须有可信身份依据，不能为恢复旧队列合并不同账号。ACK 引入公平调度，保留 unknown。批量 fence 必须逐条完整匹配。过期不能抹掉活跃租约。日志仅保留必要元数据，HTTP 禁止不受控跳转。InstallationID 在可信绑定后贯通所有持久化路径。

### Files likely to change

- companion/src/wechat_companion/{bridge_client,bridge_store,companion}.py 与必要的同目录身份/存储辅助文件。
- companion/tests/ 下对应桥接、存储、请求与恢复回归文件及相关契约文档。
- user-server/internal/repository/{message_hub_inbox_ctx,message_hub_inbox_outbound}.go 与对应测试。
- user-server/internal/service/{inbox_ingress,inbox_ingress_ingest,inbox_ingress_outbound,inbox_ingress_persist,outbound_ack_terminal_evidence}.go 与对应测试。
- user-server/internal/bridge/{handler_http,bridge_helpers}.go 与对应测试。
- user-server/internal/model/{message_event,ai_sales_champion}.go 中本修复确有依赖的安装字段；保留其他会话非本轮部分。
- 必要的任务记录与本 Bug 的 fix.md、test.md；若证据要求扩展范围，在 fix.md 逐项说明。

### Tests to add or update

为九项各保留修复前失败、修复后通过的回归。覆盖旧数据库升级、重启、同名会话多账号、共享认领时间、缺失/交换租约、活跃租约和终态重试、敏感日志与真实本机 HTTP 跳转、安装实例复用序号。第一次逐项集成回归后，从最终代码再运行第二轮回归。

## Risks & Considerations

- 服务端存在大量其他会话修改，禁止全量暂存或覆盖；需要基线快照、按文件或按 hunk 定向提交。
- 安装身份模型和迁移改造属于其他会话，提交必须核实字段依赖及完整性。
- 不因同账号重复文本测试而删除既有 OCR 内容防重策略。
- 不把 expired、duplicate、unknown 或租期经过当成实际发送证明。
- 实机身份、收件端对照、Windows EXE、实际 CI 和生产状态不由模拟测试代替。

## Open Questions

本轮修复与隔离回归无需新增用户决策；真实 Windows 和生产验收继续如实区分。

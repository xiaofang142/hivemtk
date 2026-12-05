# Bug Assessment: 通知请求乱序及跨刷新重复扣减

- **Slug**: notification-count-races-20261205（自动生成的唯一目录）
- **Created**: 2026-12-05
- **Source**: 当前通知统计候选的独立代码复核
- **Verdict**: valid
- **Severity**: medium
- **Baseline**: 1ef6cde76473bff8e0d29c5724f71930e77dec00

## Report

复核发现旧 unreadCount 请求失败能把较新成功的 9491 清为未知；单条已读请求尚未返回时刷新，刷新已反映该通知已读的 9490 仍会被旧行对象再次扣为 9489。同一 ID 在刷新后取得新行对象时也可能重复提交、重复扣减。复核使用 Vue ref 的只读复现已确认状态流，下面的组件回归将保存实际 RED/GREEN 证据。

## Symptom

快速筛选、刷新和查看通知交错时，旧请求可以覆盖新列表或全局未读统计，或让同一通知被重复扣减。最新有效请求和服务端已读结果应决定页面状态。

## Reproduction

1. 挂载真实 Notifications.vue 与 Element Plus，API 边界使用可显式完成或拒绝的本地 Promise。
2. 延迟较早的列表或统计响应，完成较新的筛选响应后再结束旧请求，检查列表、全局未读、加载状态和错误提示。
3. 延迟 markRead(101)，刷新成新的行对象及 9490 或尚未反映提交的 9491；再次查看同一 ID，最后完成已读请求，检查只提交一次并显示正确全局结果。
4. 交错完成统计请求、单条已读及全部已读，确认旧快照不能覆盖新结果；请求失败后允许重试。

## Suspected Code Paths

- `user-web/src/views/Notifications.vue:loadList`：所有列表、统计、异常与 finally 分支缺少请求归属检查。
- `user-web/src/views/Notifications.vue:onView`：只依赖传入行对象的 is_read，无法识别刷新后的同一 ID，也无法判断统计是否已经包含该变更。
- `user-web/src/views/Notifications.vue:onMarkAllRead`：未使在途统计快照失效。
- `user-web/tests/unit/notification_count_scopes.test.js`：现有顺序测试未控制以上乱序完成。

## Root Cause Hypothesis

置信度高。列表请求、统计快照和已读写入各自异步完成，却共用无版本的状态；行对象身份被当成通知身份。旧回调因此仍能写入新状态，且对已包含变更的统计再次扣减。

## Proposed Remediation

为列表加载和未读统计分别记录请求版本，所有成功、失败及加载结束分支只处理当前版本。以通知 ID 合并在途单条已读请求并同步刷新后的可见行。未读快照未交错时保留减一；发生刷新或统计交错时重新读取权威全局计数，避免推测该快照是否已包含提交。全部已读成功使旧统计失效，并保护此前发出的列表响应。保留未知与真实零的区别。

**Files likely to change**:

- `user-web/src/views/Notifications.vue`
- `user-web/tests/unit/notification_count_scopes.test.js`

**Tests to add or update**:

- 旧统计失败或成功不能覆盖新统计；旧列表成功或失败不能覆盖新筛选状态。
- 在途 markRead 与刷新交错时全局计数不重复扣减；相同 ID 只提交一次。
- 在途统计与单条或全部已读交错时不能恢复旧计数。
- 失败后可重试；原统计范围、未知、零、双语和顺序操作测试保持通过。

## Risks & Considerations

- 只改变前端状态归属；不改 API、后端、路由、文案、样式、依赖或生产数据。
- 仅在并发快照归属不确定时增加只读计数请求；读数仍无法表示未来自然到达的通知。
- 单元测试在本地模拟网络顺序，不声称线上已部署或已完成浏览器回归。
- 当前隔离工作树没有 `.specify/extensions.yml`，没有可执行的扩展 hooks。

## Open Questions

无需要用户决定的事项。主干组合与最终验收另沿唯一任务清单推进。

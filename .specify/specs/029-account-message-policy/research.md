# 调研记录

## 已确认的源码事实

- `internal/model/channel_account.go`及`internal/dto/channel.go`只有两个智能体绑定，尚无六项策略。`service/channel_account.go`和`channel_account_mgmt.go`存在不同保存口，需要同时覆盖。
- `service/auto_reply.go`与`lead_discovery.go`现有账号门禁主要判断账号状态与绑定，不能表达单聊/群聊独立开关。
- `service/lead_mining.go`的`leadMiningSkipHub`无条件跳过群消息，与需求冲突；现有60秒去抖、进程内水位及固定20条历史均不足以实现跨进程条数周期。
- `repository/bridge_lead_task.go`已有租约领取与fenced状态转换，但其完成仅代表异步Enqueue，不能代表模型分析成功，不能据此清零。
- 现有其他会话已修改Bridge耐久上报、WebEmbed恢复与安装实例作用域；本轮不覆盖、不代为提交，必须独立验证最终行为。

## 设计决定

1. 原六个群/单聊开关与线索阈值已实现并验收。用户于2026-12-03澄清回复与线索应“分别设置两套条数”，因此回复另增群聊、单聊两个阈值；保存请求使用可选字段，省略保留。回复和线索的触发/消费进度仍须独立。
2. 线索采用数据库持久周期与逐消息收据，唯一键防重复；冻结批次领取采用租约与token校验。拒绝只用最大消息ID水位，因为并发事务可能晚提交较小ID。
3. 模型调用在数据库事务之外执行；完成只消费本次token关联的消息。错误保留消息；模型成功而后续结果不明需可追踪，不能把不确定副作用作为普通失败反复重放。
4. 历史按冻结批次最早消息扩展并补充之前多轮背景，使用同一份快照供提示词、检测与证据。昵称/群名只作低信任背景。
5. 可靠消息沿用现有outbox与客户端耐久状态机；禁止建立另一套发送权威。

## 外部资料核对

检索集成`parallel-cli`在本机因解释器路径失效无法启动，本轮不改动环境。使用官方原始资料核对：PostgreSQL SELECT文档的SKIP LOCKED、AWS Builders Library的幂等重试文章、Go官方字符串文章。官方Go文章已直接读取，明确字符串按字节索引，不能把任意字节截断当Unicode字符截断。

资料入口：

- https://www.postgresql.org/docs/current/sql-select.html
- https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/
- https://go.dev/blog/strings

## 二次论证结果

独立只读二审已返回：修订后可开工，七项P1、未发现足以认定P0的证据。已将跨实例提交许可、完整ACK栅栏、账号命名空间映射、cycle_id/lease_token分离及副作用检查点、有效判定消费与恢复资格、冻结快照完整覆盖、创建任务前admission写入plan和data-model。逐项验收落点见design-review.md。二审未运行测试，未将建议当作通过证据。

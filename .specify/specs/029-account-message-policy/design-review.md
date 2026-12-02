# 独立二审闭环

2026-12-02，独立审查只读核验设计与源码，结论为修订后可开工；七项P1，未发现足以认定P0的证据。以下是已采纳的设计及仍须实测的验收，不代表产品实现完成。

| 项 | 已采纳修订 | 必须证明的行为 | 状态 |
|---|---|---|---|
| R1 跨实例重复发送 | 现有outbox增加fenced committing许可；此阶段失联只转unknown | 两客户端、提交后断网、租约过期，第二实例无许可 | 设计已修订，待实现验证 |
| R2 ACK栅栏 | 每项完整scope+claim；缺失或冲突不降级；旧客户端升级后才能自动代发 | 缺失、部分缺失、旧租约、同ID不同会话不能误改 | 设计已修订，待实现验证 |
| R3 账号权威映射 | namespace+platform显式传递；平台账号经持久关联到canonical账号 | 同数字不同命名空间、同平台不同账号、群单聊四开关矩阵关闭时模型及派发为零 | 设计已修订，待实现验证 |
| R4 周期与副作用 | 稳定cycle_id与轮换lease_token分离；冻结批次保留；判定/消费/副作用检查点同事务 | 双worker接管、旧响应迟到、判定后崩溃、部分业务结果失败可恢复且不重复 | 设计已修订，待实现验证 |
| R5 消费与资格 | 仅完整有效判定消费；降级仅审计；anti-join恢复；保存资格生效边界 | 模型错而本地命中、满队列、低ID晚提交、历史补录、停开、重启、同内容不同事件及在途消息 | 设计已修订，待实现验证 |
| R6 长周期上下文 | 冻结ID快照共用于prompt/检测/证据/ContextView；超预算分块或分层覆盖 | 超20、超100、超预算、读取中插入、昵称含指令时无缺失/串线/指令提升 | 设计已修订，待实现验证 |
| R7 容量 | 任务创建前全局/租户admission；持久待办；无溢出goroutine；空闲worker回收 | 阻塞模型、大量不同会话及溢出任务时有界、ACK完成、容量释放后恢复 | 设计已修订，待实现验证 |

测试落点：R1 repository/message_hub_outbound_push_b11_test.go；R2 bridge/handler_http_ack_fence_test.go与service/inbox_ingress_outbound_test.go；R3 service/webhook_ai_unified_ingress_test.go；R4 repository/lead_analysis_cycle_test.go与service/lead_analysis_recovery_test.go；R5周期及恢复测试；R6 service/lead_context_view_provider_test.go与lead_judge_context_context_test.go；R7 service/ai_order_dispatch_capacity_test.go。

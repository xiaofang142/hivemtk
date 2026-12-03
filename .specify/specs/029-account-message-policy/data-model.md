# 数据模型

## ChannelAccount

策略字段包括`group_reply_enabled`、`group_reply_message_threshold`、`group_lead_enabled`、`group_lead_message_threshold`、`private_reply_enabled`、`private_reply_message_threshold`、`private_lead_enabled`、`private_lead_message_threshold`。布尔默认false，回复阈值默认1，线索阈值默认20/2；所有阈值范围1至10000。群/单聊的回复与线索分别维护阈值，不能共用或相互消费。

## LeadAnalysisCycle / LeadAnalysisReceipt

周期scope完整包含tenant、canonical账号、platform、群/单聊类型与稳定会话ID。收据关联权威MessageHub ID，tenant+hub唯一，保存资格边界及pending/frozen/consumed状态。cycle_id是稳定主键，lease_token是可轮换领取栅栏；接管不改变冻结集合及cycle_id。周期保存租期、策略快照、冻结消息集合、判定唯一关联及副作用检查点。状态改变均检查scope+cycle_id+lease_token。判定、精确消费及副作用待办同事务落库，不按最大ID删除。正常无线索可完成，模型错误降级不能完成。

## BridgeDeliveryRecord

服务端/tenant/渠道/账号命名空间下，以msg_id+原始ACK会话为唯一记录。保存intent/submitted/unknown、目标、内容摘要与完整ACK信封；ACK信封保存原始终态、claim timestamp/attempt。发送成功且ACK丢失时只补确认；未知状态等待对账，禁止盲目重发。

## 现有出站权威扩展

现有outbox增加committing阶段及当前claim标识。进入committing必须由完整scope与当前claim原子转换，服务端返回许可后才允许UI提交。inflight过期可回pending；committing过期只转unknown，不可重新分发。ACK逐项按完整scope+claim匹配，不支持无栅栏降级终结。

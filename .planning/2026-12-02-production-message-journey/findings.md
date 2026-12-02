# 发布与旅程核验发现

## 初始刷新

- 产品仓：`/Users/xiaofang/Documents/www/go/hivemtk/hivemtk-user`。
- 当前已提交 HEAD：`6b0d9e24b53048e760752c917318ce7dfd245809`。
- `c5ba71ee3` 后新增已提交修复涉及 Bridge 心跳/ACK 证据、完整事件身份去重、账号去重作用域、锁竞争持久化结果及租户绑定。
- 已 fetch `gitee-upstream/master` 与 `upstream/master`，包含关系待新证据确认。
- 主工作区存在其他会话后端、Bridge、SPA、迁移在途修改，不能作为发布候选。
- 本地 `mtk-postgres-test` 健康，宿主端口 `127.0.0.1:8217`；未发现运行中的 Go 全量测试或发布进程。
- 已读发布执行器；正常链 A 包含 vet、完整 internal/cmd 测试、交叉编译、双端校验、二进制和镜像备份、重建和健康检查。

## 证据边界

- 上一轮生产、143 项定向通过和完整失败均为历史证据；本次尚未核验生产和运行新候选。
- 已检查 Graphify 报告和 wiki 索引，均不存在；不据此猜测代码结构。

## 已复现门禁和生产观察

- 干净候选 6b0d9e24b 的完整测试于 07:25:36–07:36:46+08:00 执行，退出 2，33 个顶层失败，涉及 channelgw、controller、repository、service。
- lint 退出 2：心跳错误未处理、空分支、未使用重复键助手、两个未使用 websocket 符号。部分修复已在其他会话脏文件中，不能当作已提交成果。
- 文档修复 3f6f7cbd9 已同步双远端；离线 Markdown 链接检查扫描 206 个版本化文件、零断链。
- 本机直连公网健康 HTTP 200、TLS 校验 0；生产 OpenSSL 校验成功，旧 NSS curl 失败属于客户端验证差异。
- 07:31:46+08:00 的有界只读样本覆盖 message_hub 全部 45 字段；最新 30 条均为租户 18 的 SageX 群通知，20 条 QQ、10 条 personal_wx，身份必需字段无空缺。
- SageX 通知的 AI 代码门禁为 sagex_notification；群消息另受线索前置过滤。需逐事件关联证明，不能把未产生自动回复当作已验收。
- 生产观察的 5,000 条消息与各表最多 2,000 行均为样本上限，不代表全表总数。

## 07:48 逐事件只读关联

- 关联 70 条消息：最新群消息 30、最近私聊入站 30、最近 AI 出站 10；完整保留样本时间边界和消息身份摘要。
- 最新群消息发生于 07:43:58–07:48:10，全部为 gateway SageX customer 通知；30 条 ingest 与 inbox_sync 均成功，20 条有 sagex_notification 跳过决策，10 条决策尚未观察到。不能推断这 10 条已完成决策。
- 最近私聊发生于前日 23:16 至当日 05:27，均为 SageX；19 条有 SageX 跳过决策、9 条有 middleware_intercepted。仅 1 条关联到线索判断，结果 degraded 且 evidence_complete=false，仍须解释其余符合线索条件的消息。
- 10 条 AI 出站发生于前日 19:32–20:22，9 delivered、1 failed，属于旧版本历史观察，不能充作本轮上线验收。
- 关联查询对 hub、trace、judgement 分别限制 10,000、20,000、5,000 行；未关联到记录只能说明样本内未观察到。

## 08:04 至 08:17 无任意 trace 行数上限的定点复核

- 复查相同 70 个 hub ID，按租户、渠道、账号、会话、消息完整身份关联，不再限制 trace 或 judgement 候选行数；查询均确认只读。
- 账号 10（personal_wx）和 11（qq）状态正常，但 auto_reply_agent_id=0；绑定的 lead_mining 智能体 51、52 状态正常，账号规则 13、14 启用。不能将未自动回复解释为发送故障，也不能擅自启用。
- 30 条私聊只有 4 条 text，其中 3 条仍是方括号占位。唯一未被线索输入过滤的消息 164572 对应判断 23388：分数 5、matched=false、is_clue=false、degraded=true、evidence_complete=false。没有充分证据证明线索链路端到端健康。
- 最新消息 165050 的 SageX 跳过决策在入站约 12 秒后落库，解释了初次采样的时间差。剩余 11 条缺少精确决策的消息，均有同身份会话 12 秒内的先行消息及约 12 秒后的 SageX 决策。
- 已核对线上 3b8356683 的防抖实现：首事件获得窗口，后续事件合并后直接返回，最终决策保留首事件 ID。上述 11 条与此实现吻合，但没有逐消息合并成员表或决策记录，只能记为有证据支持的合并推断。
- 历史规范出站 160165 领取 20 次后失败，错误码 outbound_push_exhausted；精确关联 20 次 downlink_fetch，无 delivered_ack。不能把领取成功当作送达。
- 历史规范出站 160073、159888 各有一次领取及明确 delivered_ack；receipt 数组未产生可用条目，ACK 以独立 trace 节点核验。
- 另外七条 delivered、is_ai_reply=true 的记录没有规范出站标记、领取次数为 0，元数据为 bridge 历史同步形态。线上历史持久化代码会把非系统出站直接标记为 AI，故不纳入真实 AI 自动回复成功数。
- 全部出站样本发生于 2026-12-01，均不是本轮候选上线后的验收。

## 08:25 检测降级与完整性字段

- 判断 23388 的三路命中中，关键词和语义证据未降级；LLM 命中 1356219 为超时降级。判断原因分类为限流。相邻模型路由记录缺少 trace ID，不能逐条归因到该判断。
- LLM 检测器的失败分支明确生成 Complete=false、Degraded=true，但该生产命中的 complete=true。真实 PostgreSQL 回归随后确认，模型 default:true 导致 GORM 把显式 false 替换为 true，并改写传入的模型字段。
- Degraded 标记仍在，尚无证据证明发生了错误线索副作用。修复聚焦新命中的字段真实性，生产历史证据不作回写。
- b582ddcd3 将模型默认值改为 false，保留显式 true；两项真实 PostgreSQL 回归证明写入后调用方和数据库均保持传入完整性，并通过实际 AutoMigrate 升级旧默认值且保留已有 true。该修复已双推，尚未部署。

## 08:46 新增自然窗口

- 08:25:08 至 08:46:11 的查询上限为 200 条，实际 87 条，全部为 SageX 入站：85 条群消息、2 条私聊。核心身份无缺失，未出现规范出站。
- 两条私聊 165281、165352 的 ingest、inbox_sync 和 SageX 跳过决策均可精确关联；线索判断 23389、23390 的分数分别为 3、0，matched=false、is_clue=false、degraded=true、evidence_complete=false。
- 此窗口证明旧版本继续接收和处理自然通知，不能证明本轮修复已上线，也未覆盖合格自动回复及新版本实际送达。
- 45 字段、失败出站和全部证据边界汇总于独立操作记录 docs/operations/2026-12-02-MESSAGE-JOURNEY-OBSERVATION.md。

# Tenant 18 三智能体线上监督

## 本轮

- 时间：2026-12-14 01:24–01:26（Asia/Shanghai）。
- 方式：线上 SSH 运维只读通道；PostgreSQL `REPEATABLE READ READ ONLY`，核验 `transaction_read_only=on`，8 秒语句超时；所有业务查询限定 `tenant_id=18`。
- 数据边界：只查询列名、计数、状态、阈值、时间和内容长度/错误类别；未读取或保存 agent key、token、消息原文、模型完整提示词。未写库、重发、外发、迁移、部署或修改其他工作树。
- 语义质量：本轮未读取消息正文，且本机 Ollama 运行时此前不可用；因此不把状态/长度统计当作本地模型质量评估。

## 配置快照

- 客服 agent 59：启用、被动模式、Qwen2.5-3B-Instruct，温度 0.5、置信阈值 0.7、连续上限 10；RAG、内容审核、人性化开启，脚本匹配关闭。
- 线索 agent 63：启用、被动模式、deepseek-v4.1-flash-1017；数据库温度/置信阈值/连续上限为 0；RAG、脚本匹配、人性化开启，内容审核关闭。线索配置 `min_intent_score=45`，与线上规则描述的 50 分归档门槛不一致；此前出现过一条分数 45 却标记为线索的记录，需按版本化规则复核。
- 画像 agent 67：启用、被动模式、Qwen2.5-3B-Instruct，温度 0.7、置信阈值 0.7；RAG、人性化开启。
- 启用账号阈值：账号 10–13（个人微信/QQ/抖音/小红书）群回复 1、私聊回复 1、群线索 3、私聊线索 2、画像群/私聊 50/20；账号 21–22（飞书）群回复 1、私聊回复 1、群线索 20、私聊线索 2、画像 50/20；账号 4 企业微信群回复关闭、私聊回复 2，群/私聊线索 20/2，画像 500/50；账号 23 飞书工作号回复和线索均关闭，仅画像开启 500/50。

## 增量证据

输入游标取自前一检查点：message_hub `id=46993, updated_at=2026-12-14 01:19:47+08`；message_trace `id=272319`；回复收据 `hub_id=46991`；线索收据 `hub_id=46991`；画像 runs `id=7421, updated_at=01:19:32+08`；线索判断 `id=4505`；通知 outbox/delivery `id=96`。同时以更新时间条件重扫边界，避免遗漏更新的旧行。

快照时间 `2026-12-14 01:24:24+08`，后续关联核验至 `01:25:56+08`：

- 新增增量有 4 条 QQ 入站、4 条待处理 QQ AI 出站（含更新时间窗口覆盖的边界行）；回复收据 3 pending、1 consumed，线索收据 4 pending。线索判断新增 6 条均为 unknown、非线索、证据完整、未降级，分数 0–10。
- 新增 trace 有 4 条 `ai_result=abnormal`，均能关联到入站，错误字段为空、输出长度为 100–499 字符；另有 1 条 skipped。4 条 `outbound_enqueue=ok` 均能关联到 AI 出站 `pending`，未见领取、push attempt 或 read 标记；本增量没有 downlink/delivered ACK 节点，未发现重复 `reply_to_event_id`。生成/入队不能等同送达，异常 trace 仍需查清状态语义。
- 最近画像增量 3 条均 completed，`last_message_id` 均关联到 tenant 18 的入站。过去 24 小时仍有 4 条画像 failed，错误类别为 parse；未读取错误正文。
- tenant 18 当前回复收据约 16,752 pending、15,900 consumed、15 frozen；线索收据 16,534 pending、13,512 consumed、113 frozen。回复 batch 15 条 running 全部租约过期，10 条更新超过 1 小时。线索 cycle 43 条 running，其中 42 条 lease 过期、11 条 due；过去 24 小时 failed cycle 持续增加（01:23 快照 738 条，697 条超过 1 小时），均记为超过 1 小时最大周期时限的 abandon；先前快照累计覆盖 1,912 条消息。仓库 `lead_analysis_cycle.go` 的 abandon 路径会把 frozen receipts 解冻回 pending，因此这些历史 failed 记录不是已确认丢失，但反复过期/重算及旧 pending 表明明显处理滞后。
- 过去 24 小时 AI 出站 pending 约 4,834 条：抖音 1、个人微信 1,414、QQ 3,197、小红书 222；这些记录均无 claimed、push attempt、read 标记。另有 QQ 19 条和小红书 4 条 failed，`push_error` 为空。当前观察到的出站仍无客户端领取/ACK 证据，勿重发或推断已送达。
- 最近 24 小时通知 outbox/delivery 为 32 条 delivered/success；从游标 96 起无新通知记录。增量 reply/lead receipts 与 hub 的 tenant/account 连接未发现缺失行；检查的 tenant 18 receipt/scope/cycle tenant_id 不匹配均为 0。

## 结论与待查

1. **高优先级：**大批 AI 出站长期 pending，且无 claimed/push/read/ACK 证据；需只读核对桥接客户端在线状态、downlink fetch 轮询和 ACK 处理链，按稳定出站键逐笔对账。禁止补发，失败/unknown 先按客户端事件与平台回执定性。
2. **高优先级：**回复 batch 与线索 cycle 租约大量过期，线索周期出现持续 max-age abandon；核实 worker 健康、租约续期与周期吞吐，确认 retry 是否持续释放后再消费，避免只看 failed 数误判终态。
3. **中优先级：**线索配置 45 分门槛与规则描述 50 分不一致，另有历史 45 分线索记录；确定唯一有效阈值与配置来源，再做规则版本对照。
4. **中优先级：**画像 24 小时有 4 条 parse failure；本轮最近 3 次成功，未确认是否同一客户重试成功。后续仅以 run ID、状态时间与脱敏错误类别跟踪。
5. **中优先级：**新 `ai_result` 被标为 abnormal，但输出长度非空、错误字段为空，后续 enqueue 成功并进入 pending；需核对 trace 状态的判定来源，不能凭字符长度评价答案。

## 下一轮游标

以快照 `2026-12-14 01:24:24+08` 为下一轮起点，按 `(tenant_id,id)` 递增并对有 `updated_at` 的表附带时间重叠条件：

```text
message_hub: id=47000, created_at/updated_at=01:24:09.570342
message_trace: id=272353, created_at=01:24:21.780329
reply_message_receipts: hub_id=47000, created_at=01:24:09.595408
lead_analysis_receipts: hub_id=47000, created_at=01:24:09.606366
customer_profile_runs: id=7442, updated_at=01:24:18.540944, last_run_at=01:24:18.540821
lead_mining_judgements: id=4511, created_at=01:22:44.649229
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277
```

## 续轮

- 时间：输入边界为 `2026-12-14 01:57:23.653937+08`，终点快照为 `02:16:40.850338+08`（Asia/Shanghai）。
- 方式：线上 SSH PostgreSQL 只读通道，`REPEATABLE READ READ ONLY`，每条语句 8 秒超时；终点快照 `current_database=user_db`、`transaction_read_only=on`。本轮未执行集成、发布、写库、重发或外发。
- 输入增量游标：message_hub `id=47126`；message_trace `id=273091`；reply/lead receipts `hub_id=47125`；profile `id=180, updated_at=01:56:10.447710`；judgement `id=4518`；notify outbox/delivery `id=96`。这些边界由 01:57:23 前的只读行时间反推，并同时使用时间重叠条件。

### 当前配置

- Agent 59、63、67 均启用且为 passive。59 为 v3，温度/置信阈值/连续上限为 0.5/0.7/10；63 为 v0，数据库侧三项为 0/0/0；67 为 v1，三项为 0.7/0.7/0。三者的启用能力位与当前配置快照一致，未读取密钥、token 或提示词。
- 当前启用账号阈值未变：账号 10–13 回复群/私聊 1/1、线索群/私聊 3/2、画像群/私聊 50/20；账号 21–22 为 1/1、20/2、50/20；账号 4 关闭群回复、私聊回复 2，线索 20/2、画像 500/50；账号 23 关闭回复和线索，仅画像 500/50。全局线索配置仍启用，`min_intent_score=45`。

### 本轮增量链路

- 新增 21 条入站均有 ingest trace 和 reply receipt；其中 20 条有 lead receipt，8 条关联到 `customer_profile_runs`，画像增量均为 `completed`，消息计数 1–4。新增 judgement 为 2 条 `unknown`、非线索、分数 0、证据完整且未降级；本轮没有新增通知。
- 新增 trace 终点统计为：`ai_result` 18 条 `abnormal/send_failed`、4 条 `skipped/handoff`，`outbound_enqueue` 18 条 `ok`；18 条 AI 出站均为 canonical pending，带来源消息、批次和稳定轮次关联，尚未被领取、push 或 read。AI trace 可能因异步重试多于入站行数，未将 trace 计数直接当作消息计数。
- 新增出站的重复审计完成部分为 17 行：来源消息、turn、correlation 均无重复组，`reply_to_event_id` 均为空；来源作用域检查 17/17 匹配 tenant 18，未匹配其他租户。终点快照新增的一行沿用相同 canonical 出站路径，未见新的重复证据。
- 新增 1 条 QQ 入站仍缺 lead receipt：`bridge_lead_eligible=true`、`analysis_eligible` 不存在、内容非空且 ingest trace 带 event 标记。该现象与此前缺收据行模式相同，但仅凭只读结果不能把它定性为确定漏发；需继续核对线索 gate、停机开关与 receipt 注册路径。

### 出站真实状态与 ACK

- 终点队列为：pending 9,958、send_failed 271、failed 37、delivered 48；没有 `unknown` 行。所有这些状态的 `platform_msg_id` 均为空字符串，不能把 `IS NOT NULL` 统计当作平台 ID；所有行的 claimed、push_attempts、read_at 均为 0。send_failed 的 271 行有结构化 push_error，未输出错误正文；failed 的 37 行没有 push_error。
- 全 tenant 18 trace 中未发现 `downlink_fetch` 或 `delivered_ack` 行；因此本轮没有客户端领取或平台送达 ACK 证据。数据库中的 48 条 delivered 仅是内部状态，因无平台 ID、领取、push 或 read 证据，不能宣称已送达。
- QQ 与 personal_wx 的 bridge 账户状态字段为 online，但最近同步时间分别停在 12 月 10 日、12 月 9 日；这是陈旧健康信号，不能证明当前客户端在轮询。建议先核查客户端心跳、下行接口访问和 ACK 写回链路，禁止按当前 pending 数补发。

### 租约、恢复、通知和隔离

- reply batch：running 16 条，16 条租约已过期，14 条超过 1 小时；completed 10,227 条。lead cycle：running 42 条全部过期、17 条已到 due，failed 1,567 条；completed 4,520 条。ai reply recovery 仍有 exhausted 4 条、delivered 201 条，需先处理 worker 续租/释放和重算堆积，再判断失败是否终态。
- lead notify outbox/delivery 仍为 96/96，全部 delivered/success，失败 0；通知游标仍为 96。tenant 18 的 reply/lead receipt 全量 scope 归属检查均为 0 mismatch。
- 本轮只读核对的生产部署台账为 deployed SHA `5e883c73`；当前监督工作树为 `integration/three-agent-release`，未运行发布或修改产品代码。

### 结论与建议

1. **最高优先级：**18 条新增 AI 回复都停留在服务端 pending，且全量没有真实 platform ID、领取、push、read 或 ACK；应排查 bridge 客户端轮询/心跳、下行接口和 ACK 写回，禁止重发。
2. **高优先级：**新增 QQ 入站有 1 条 lead receipt 缺失且没有 `analysis_eligible`；保留为未定性异常，修复前应补充 gate/停机开关/receipt 注册的可观测计数与回归测试。
3. **高优先级：**reply batch 与 lead cycle 的运行租约持续过期，cycle due 和历史 failed 继续增长；核查 worker 活性、租约续期、abandon 解冻和吞吐，避免只重试或只看 failed 数。
4. **中优先级：**全局线索配置 45 分门槛仍与既有 50 分规则描述不一致；确定单一生效来源后再做版本化规则复核。本轮 judgement 未产生新线索通知。

### 下一轮游标

终点快照：`2026-12-14 02:16:40.850338+08`。

```text
message_hub: id=47165, created_at/updated_at=2026-12-14 02:14:11.110212+08
message_trace: id=273246, created_at=2026-12-14 02:14:11.279623+08
reply_message_receipts: hub_id=47164, created_at=2026-12-14 02:13:43.937038+08
lead_analysis_receipts: hub_id=47164, created_at=2026-12-14 02:13:45.401366+08
customer_profile_runs: id=26, updated_at=2026-12-14 02:13:48.895058+08, last_run_at=2026-12-14 02:13:48.894934+08
lead_mining_judgements: id=4520, created_at=2026-12-14 02:05:45.772553+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 再续轮

- 时间：链路增量从 `2026-12-14 02:16:40.850338+08` 继续，主增量快照为 `02:26:46.451365+08`，尾部补查快照为 `02:31:10.269219+08`，健康汇总快照为 `02:32:03.955617+08`。
- 方式：线上 SSH PostgreSQL `REPEATABLE READ READ ONLY`，每次均核验 `current_database=user_db`、`transaction_read_only=on`，8 秒语句超时；仅查询计数、状态、时间、ID、阈值和内容长度条件。未读取或保存密钥、token、完整提示词或消息原文，未写库、重发、外发、迁移、部署或修改产品代码。
- 增量链路：`message_hub.id>47165` 的主段有 4 条入站（personal_wx 账号 10 一条、QQ 账号 11 三条）和 4 条 QQ/微信 pending 出站；4/4 有 ingest、reply receipt、lead receipt，3 条画像 run completed。主段 trace 有 4 条 `ai_result=abnormal/send_failed`、4 条 `outbound_enqueue=ok`，均对应 canonical pending 出站；另有 1 条新增 judgement 为非线索 `unknown`、分数 10、证据完整、未降级。主段 receipt 查询包含边界重叠行 `hub_id=47164` 各一条，不能计入新入站。
- 尾部 `message_hub.id>47173` 至快照终点新增 7 条 QQ 账号 11 入站和 4 条 pending 出站；7/7 有 ingest、reply、lead，4 条画像 run completed，消息计数 1–2。尾部 trace 有 4 条 `ai_result=abnormal/send_failed` 对应 4 条 canonical pending 出站，另有 1 条 `ai_result=skipped/handoff` 无出站；7 条入站均有 `ingest`，没有新增缺 reply/lead receipt。合并本轮两段为 11 条入站、8 条 canonical pending AI 出站、7 条 completed 画像 run。
- 出站关联：本轮 8 条 abnormal AI 结果均有来源消息、回复批次和稳定轮次关联，均为 pending，`claimed=0`、push attempt=0、read=0、非空 `platform_msg_id=0`。主段和尾段的 source、turn、correlation 三类重复组均为 0，新增出站 `reply_to_event_id` 非空数为 0；来源 tenant 交叉检查为 0/0。

### 配置与客户端状态

- Agent 59/63/67 当前仍为启用、passive：59 为 `customer_service` v3（温度/置信阈值/连续上限 `0.5/0.7/10`，RAG 开、脚本匹配关、人性化和内容审核开）；63 为 `lead_mining` v0（`0/0/0`，RAG/脚本匹配/人性化开）；67 为 `customer_profile` v1（`0.7/0.7/0`，RAG/脚本匹配/人性化开）。
- 启用账号策略未变：账号 4 群回复关、私聊回复 2，线索群/私聊 `20/2`，画像群/私聊 `500/50`；账号 10–13 回复 `1/1`、线索 `3/2`、画像 `50/20`；账号 21–22 回复 `1/1`、线索 `20/2`、画像 `50/20`；账号 23 回复和线索关闭、画像 `500/50`。全局线索配置仍为 enabled、`min_intent_score=45`。
- 健康汇总中的 AI 出站状态为：`pending=9968`、`send_failed=271`、`failed=37`、`delivered=48`，无 `unknown`。四类状态的非空 `platform_msg_id`、claimed、push attempt、read 均为 0；`failed` 37 条的 push_error 为空，`send_failed` 271 条有结构化错误字段但未读取正文。全 tenant 18 trace 仍没有 `downlink_fetch` 或 `delivered_ack`，所以内部 `delivered` 仍不能证明客户端或平台送达。
- bridge 账号状态字段仍显示 online，但 personal_wx、QQ、抖音和小红书的最近同步时间停留在 12 月 9–11 日，属于陈旧健康信号，不能作为当前客户端轮询或 ACK 的证据。

### 租约、恢复、通知和隔离

- 健康汇总：reply batch `running=16` 且 16 条租约过期，15 条更新时间超过 1 小时；lead cycle `running=41` 且全部租约过期、12 条已到期，`failed=1580`；相较上一终点，failed cycle 继续增加。ai reply recovery 为 `delivered=200`、`exhausted=4`、`pending=1`，新增 pending 仍需结合 worker/租约处理，不能当作已送达。
- lead notify outbox/delivery 仍为 `96/96`，全部 delivered/success，失败 0，游标未前进；reply/lead scope mismatch 均为 0。新增出站来源未发现其他租户入站匹配，也没有缺失 tenant 18 来源。

### 结论与建议

1. **最高优先级：**本轮新增 8 条 AI 回复仍全部停在服务端 pending，累计 pending 9968，且没有真实 platform ID、领取、push、read 或 ACK；继续先排查 bridge 心跳、下行轮询、客户端确认和回写链路，禁止按 pending 数重发。
2. **高优先级：**reply batch 与 lead cycle 运行租约仍持续过期，lead failed cycle 已增至 1580，recovery 还有 1 条 pending 和 4 条 exhausted；核查 worker 活性、租约续期、abandon 解冻和吞吐，再决定重算或人工处置。
3. **中优先级：**本轮 11 条入站没有新增缺 reply/lead receipt，且重复及跨租户检查为零；此前 QQ 缺 receipt 的 gate 原因仍未被证明，继续保留 `analysis_eligible`、停机开关和 receipt 注册的可观测计数与回归测试建议。
4. **中优先级：**全局线索 `45` 分配置与既有 `50` 分规则描述仍不一致；先确定唯一生效来源，再做版本化规则复核。本轮新增 judgement 未触发通知。

### 下一轮游标

链路尾部快照 `2026-12-14 02:31:10.269219+08` 的最大游标如下；02:32:03 的健康汇总只用于状态观察，不推进链路游标，避免把未做关联核验的后续行标成已检查：

```text
message_hub: id=47184, created_at/updated_at=2026-12-14 02:31:07.694147+08
message_trace: id=273390, created_at=2026-12-14 02:31:07.980391+08
reply_message_receipts: hub_id=47184, created_at=2026-12-14 02:31:07.708164+08
lead_analysis_receipts: hub_id=47184, created_at=2026-12-14 02:31:07.707574+08
customer_profile_runs: id=23, updated_at=2026-12-14 02:31:05.512522+08, last_run_at=2026-12-14 02:31:05.512365+08
lead_mining_judgements: id=4521, created_at=2026-12-14 02:19:56.251616+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 三续轮

- 时间：输入游标为 `message_hub=47184`、`message_trace=273390`，链路主快照为 `2026-12-14 02:39:38.658830+08`，尾部补查快照为 `02:44:13.455599+08`，健康汇总为 `02:45:01.113324+08`（Asia/Shanghai）。所有成功快照均为 PostgreSQL `REPEATABLE READ READ ONLY`，`current_database=user_db`、`transaction_read_only=on`，8 秒语句超时。
- 本轮只查询状态、计数、时间、ID、阈值、内容长度条件和 JSON 键存在性；未读取或保存 key、token、完整提示词或消息原文。未写库、重发、外发、迁移、部署或修改产品代码/其他工作树。监督工作树仍为 `integration/three-agent-release`，HEAD `edfaa41e`，未发现不可分割的集成或发布步骤。

### 增量三链与关联

- 主段（`id>47184` 至快照）有 24 条 QQ 账号 11 群入站、11 条 pending 出站。24/24 有 ingest trace 和 reply receipt，21/24 有 lead receipt，6 条画像 run 为 completed；22 条带 `bridge_lead_eligible`，21 条带 `analysis_eligible` 标记。主段新增 11 条 `ai_result=abnormal/send_failed` 和 11 条 `outbound_enqueue=ok`，另有 2 条 `skipped/handoff` 无出站行。
- 尾段（`id>47219` 至 `02:44:13`）有 30 条入站和 9 条 pending 出站：30/30 有 ingest、reply receipt，26/30 有 lead receipt，5 条画像 run 为 completed，且画像 run 的 `last_message_id` 均能关联 tenant 18 入站。尾段 9 条 AI 结果均为 `abnormal/send_failed`，均关联 canonical 出站、来源消息和回复批次；未被领取、push 或 read。
- 合并本轮为 54 条入站、20 条 canonical pending AI 出站、11 条 completed 画像 run。54 条入站均有 ingest/reply；47 条有 lead receipt，7 条缺 lead receipt。缺失项均为群消息且 ingest trace 带 event 标记：主段 3 条，尾段 4 条；尾段 4 条分别为 personal_wx 账号 10 的 3 条和 QQ 账号 11 的 1 条，均 `bridge_lead_eligible=true`、`analysis_eligible` 未出现。该证据仍不足以把它们定性为确定漏发，应继续区分 gate、停机开关和 receipt 注册路径。
- 本轮 20 条 abnormal AI 结果全部映射到 20 条 pending canonical 出站，均有来源/批次/轮次关联；`claimed=0`、push attempts=0、read=0、非空 `platform_msg_id=0`。来源消息、turn、correlation 的重复组均为 0；`reply_to_event_id` 未出现；20/20 来源匹配 tenant 18 入站，跨租户来源匹配为 0。新增 judgement 仍为 0，通知没有增量。

### 配置与健康状态

- 目标三智能体仍为启用、passive 且由当前账号策略绑定：59 `customer_service` v3（`0.5/0.7/10`，RAG/人性化/审核开、脚本匹配关）；63 `lead_mining` v0（`0/0/0`，RAG/脚本匹配/人性化开）；67 `customer_profile` v1（`0.7/0.7/0`，RAG/脚本匹配/人性化开）。账号阈值未变：10–13 回复 `1/1`、线索 `3/2`、画像 `50/20`；21–22 回复 `1/1`、线索 `20/2`、画像 `50/20`；4 为群回复关、私聊回复 2、线索 `20/2`、画像 `500/50`；23 回复和线索关闭、画像 `500/50`。全局线索配置仍 `enabled`、`min_intent_score=45`。
- 快照另见 18、49、53、54、64、68 等启用 agent，但当前启用 `channel_accounts` 的三条 agent 绑定仍是 59/63/67；这些额外 agent 未出现在本轮渠道绑定路径中，作为配置清理项观察，不据此判定本轮链路串用。
- 当前 AI 出站为 `pending=9986`、`send_failed=271`、`failed=37`、`delivered=48`，无 `unknown`。四类状态的非空 `platform_msg_id`、claimed、push attempts、read 均为 0；`send_failed` 的 271 条有错误字段但未读取正文，`failed` 的 37 条错误字段为空。全量及本轮增量均无 `downlink_fetch` 或 `delivered_ack` trace，因此内部 `delivered` 仍不能证明客户端或平台送达。bridge 状态虽为 online，但最近同步仍停留在 12 月 9–11 日，不能作为当前轮询证据。

### 租约、恢复、通知和隔离

- reply batch 为 completed 10,255、running 15；15 条 running 租约均过期，13 条更新时间超过 1 小时。lead cycle 为 completed 4,522、failed 1,587、running 41；41 条 running 租约均过期，15 条已 due。相较上次健康汇总，failed cycle 和 due/过期积压仍在变化，需优先核查 worker 续租、abandon 解冻和吞吐。
- ai reply recovery 为 delivered 199、exhausted 4、pending 2；pending/exhausted 仍不能当作平台送达。lead notify outbox/delivery 仍为 `96/96`，全部 success，失败 0，游标未前进。reply/lead scope mismatch 均为 0。

### 结论与建议

1. **最高优先级：**本轮新增 20 条 AI 回复仍全部停留在服务端 pending，累计 pending 9,986，且没有真实平台 ID、领取、push、read 或 ACK；继续排查 bridge 心跳、下行轮询、客户端确认和回写链路，禁止按 pending 数重发。
2. **高优先级：**本轮 7 条 lead receipt 缺失，较主段和尾段分别定位到具体账号/数量，但共同呈现 `analysis_eligible` 缺失；补充 gate、停机开关、receipt 注册的可观测计数与回归测试后再定性。
3. **高优先级：**reply batch 和 lead cycle 的租约仍大面积过期，lead failed cycle 已到 1,587，recovery pending=2、exhausted=4；先确认 worker 与恢复机制，再决定重算或人工处置。
4. **中优先级：**全局线索 45 分配置与既有 50 分规则描述继续不一致；本轮没有新 judgement 或通知，仍需确定唯一生效来源并版本化复核。
5. **中优先级：**额外启用但未绑定当前渠道的 agent 应做配置来源清理，避免后续策略漂移；本轮没有证据表明它们参与 tenant 18 三链。

### 下一轮游标

以下为尾部链路快照 `2026-12-14 02:44:13.455599+08` 的稳定终点；`02:45:01` 仅用于健康汇总，不推进链路游标：

```text
message_hub: id=47258, created_at/updated_at=2026-12-14 02:44:12.796669+08
message_trace: id=273722, created_at=2026-12-14 02:44:13.079866+08
reply_message_receipts: hub_id=47258, created_at=2026-12-14 02:44:12.807060+08
lead_analysis_receipts: hub_id=47256, created_at=2026-12-14 02:43:07.668030+08
customer_profile_runs: id=1, updated_at=2026-12-14 02:43:18.444744+08, last_run_at=2026-12-14 02:43:18.444581+08
lead_mining_judgements: id=4521, created_at=2026-12-14 02:19:56.251616+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 四续轮

- 时间：输入游标为 `message_hub=47258`、`message_trace=273722`；主链快照为 `2026-12-14 02:55:08.918017+08`，关联补查至 `02:59:10`，尾部链路快照为 `03:02:29.417857+08`，配置与健康快照为 `03:02:29.534040+08`（Asia/Shanghai）。所有成功线上快照均为 PostgreSQL `REPEATABLE READ READ ONLY`，`current_database=user_db`、`transaction_read_only=on`，8 秒语句超时。一次只读批次聚合因遗漏投影列中止，随后在独立只读事务修正并成功；未发生写入。
- 本轮只查询状态、计数、时间、ID、阈值、内容长度条件和 JSON 键存在性；未读取或保存 key、token、完整提示词或消息原文。未写库、重发、外发、迁移、部署或修改产品代码/其他工作树。

### 增量三链与关联

- 主段（`message_hub.id>47258` 至 `02:55:08`）有 25 条入站；25/25 有 ingest trace 和 reply receipt，23/25 有 lead receipt，4 条画像 run 为 completed。主段 trace 有 18 条 `ai_result=abnormal/send_failed`、2 条 `skipped/handoff`，18 条 `outbound_enqueue=ok`；18 条 AI 结果均对应 canonical pending 出站。新增 judgement 为 3 条非线索 `unknown`，分数 0–10，证据完整且未降级；通知没有增量。
- 边界补查显示主段之后又出现 2 条 abnormal 结果及 2 条 canonical pending 出站；尾部（`message_hub.id>47301`、`message_trace.id>273922` 至 `03:02:29`）再有 4 条入站、4 条 abnormal/send_failed canonical pending 出站和 1 条 skipped/handoff。尾部 4/4 有 ingest、reply receipt、lead receipt，未新增缺 lead receipt。合并本轮为 29 条入站、22 条 canonical pending AI 出站、3 条 skipped/handoff；29/29 有 ingest/reply，27/29 有 lead receipt。
- 22 条 canonical 出站均有来源消息、批次和轮次关联；主段 18 条与尾段 4 条均为 pending，未被领取、push 或 read，非空 `platform_msg_id=0`。来源作用域 22/22 匹配 tenant 18，跨租户匹配 0；关联的 ingest trace 为 22/22。主段与尾段 source、turn、correlation 重复组均为 0，`reply_to_event_id` 非空数为 0。
- 主段缺失的 2 条 lead receipt 均为 QQ 账号 11 群消息，`bridge_lead_eligible=true`、`analysis_eligible` 未出现且内容非空；尾部没有新增缺失。它们仍只能定性为 gate/停机开关/receipt 注册异常候选，不能据此确认漏发。
- 新发现的批次关联异常：22 条出站所带的 reply batch 均能找到且状态为 `completed`，对应源入站 reply receipt 却全部为 `pending`；源 receipt 的 `batch_id` 与出站携带 batch 不相等（22/22），源入站 ID 也不在所引用 batch 的 `message_ids` 中（22/22），但 scope 归属均相等（22/22），引用 batch 均已消费且租约已过期。该结果与代码中发送前把当前 claim 的 batch ID 写入源上下文、canonical 落库后消费 batch 的路径不一致，应继续只读核对触发事件、源 hub 选择和 batch claim 身份；本轮不据此断言数据丢失或修复。
- 画像尾部新增 `completed` 1 条、`failed` 2 条，均为群画像、消息计数 2；失败正文未读取。最近链路仍有成功画像，但这 2 条失败需按 run ID、时间和脱敏错误类别继续跟踪。

### 配置与健康状态

- `03:02:29` 快照中 Agent 59/63/67 仍为启用、passive：59 `customer_service` v3（温度/置信阈值/连续上限 `0.5/0.7/10`，RAG/人性化开启、脚本匹配关闭）；63 `lead_mining` v0（`0/0/0`，RAG/脚本匹配/人性化开启）；67 `customer_profile` v1（`0.7/0.7/0`，RAG/脚本匹配/人性化开启）。当前账号仍绑定 59/63/67；账号 4、10–13、21–22、23 的回复/线索/画像开关与阈值未变，全局线索配置仍 enabled、`min_intent_score=45`。
- AI 出站状态为 `pending=10008`、`send_failed=271`、`failed=37`、`delivered=48`，无 `unknown`。各状态非空 `platform_msg_id`、claimed、push attempt、read 均为 0；`send_failed` 271 条有错误字段但未读取正文，`failed` 的错误字段为空。全量 ACK trace 仍没有 `downlink_fetch` 或 `delivered_ack`，所以内部 `delivered` 仍不能证明客户端或平台送达。
- bridge 账号仍显示 online，但最近同步停留在 11 月 26 日至 12 月 11 日，不能作为当前客户端轮询或 ACK 证据。reply batch 为 `running=14`，14 条租约均过期、13 条更新时间超过 1 小时；lead cycle 为 `running=40`，40 条租约均过期、14 条 due，`failed=1600`。recovery 为 `delivered=201`、`exhausted=4`，无 pending；通知 outbox/delivery 仍为 `96/96` 且全部成功；reply/lead scope mismatch 为 0。

### 结论与建议

1. **最高优先级：**本轮新增 22 条 AI 回复仍只到服务端 pending，累计 pending 10,008，继续先排查 bridge 心跳、下行轮询、客户端确认和 ACK 回写，禁止按 pending 数重发。
2. **最高优先级：**22 条新出站与已完成 reply batch、源入站 pending receipt 之间存在批次 ID/成员不一致，且 scope 虽一致。应按稳定的 source message、trigger turn 和 batch 标识只读追查 claim/consume 与源 hub 选择，补充一致性监控和回归测试。
3. **高优先级：**本轮仍有 2 条 QQ lead receipt 缺失，另有 2 条新画像失败；分别继续核对 lead gate/停机开关/receipt 注册和画像失败类别，不把候选异常直接定性为漏发。
4. **高优先级：**reply batch、lead cycle 租约仍全部过期，lead failed cycle 增至 1,600；先确认 worker 续租、abandon 解冻、batch consume 和恢复吞吐，再决定重算或人工处置。
5. **中优先级：**全局线索 45 分配置与既有 50 分规则描述仍不一致；本轮 unknown judgement 未触发通知，继续确定唯一生效来源并版本化复核。

### 下一轮游标

以下为 `03:02:29.417857+08` 链路快照的稳定终点；配置与健康快照只用于同一时间点状态观察，不另行推进链路游标：

```text
message_hub: id=47309, created_at/updated_at=2026-12-14 02:59:22.786131+08
message_trace: id=274002, created_at=2026-12-14 02:59:22.980280+08
reply_message_receipts: hub_id=47308, created_at=2026-12-14 02:59:03.735446+08
lead_analysis_receipts: hub_id=47308, created_at=2026-12-14 02:59:04.369419+08
customer_profile_runs: id=20, updated_at=2026-12-14 02:59:39.540052+08, last_run_at=2026-12-14 02:59:39.539815+08
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 五续轮

- 时间：输入游标为 `message_hub=47320`、`message_trace=274067`、reply/lead receipt `hub_id=47319`；只读快照覆盖 `03:26:30`–`03:33:36`（Asia/Shanghai）。所有成功线上查询均通过 PostgreSQL `REPEATABLE READ READ ONLY`，核验 `current_database=user_db`、`transaction_read_only=on`，8 秒语句超时；未发生线上写入，也未发现不可分割的集成或发布步骤。未读取或保存 key、token、完整提示词或消息原文。

### 增量三链与关联

- 稳定终点复核未发现新的 `message_hub` 入站或 canonical 出站、reply/lead receipt、customer profile run、judgement 或通知：从输入游标到 `03:33:36` 均为 0。两条新增 `message_trace` 均为 `ai_trigger_decision=skipped`（personal_wx 账号 10、QQ 账号 11），没有对应 `ai_result` 或出站；按 channel/account/msg_id 反查 tenant 18 入站 hub 均未匹配，属于需核对 trace 生成与入站持久化边界的孤立 trace 候选，不能据此判定漏发。
- 对前轮 5 条 canonical pending 出站做了脱敏一致性复核：5/5 来源匹配 tenant 18 入站，其他租户来源匹配 0，source 与 batch 均各自唯一；5/5 源 reply receipt 仍为 `pending`，引用 batch 均为 `completed`、已消费且租约已过期，源 receipt 的 batch ID 与出站 batch ID 不一致，源入站 ID 仍不在引用 batch 的 `message_ids` 中，scope 5/5 相等。该批次/成员错配持续存在，未出现新的消费或发送证据。
- 上轮 `reply_to_event_id` 计数差异已定位为两个存储字段的口径差异：5 条出站的专用列均为空，但 `extra` 中同名键的非空存在性均为 5/5；本轮只核验字段存在性和计数，未读取值。此前的重复组与跨租户检查仍为 0。
- 本轮没有新增画像结果、线索结果或通知；因此不能把两条 skipped trace 视为三链完成，也不把当前服务端 `delivered` 视为客户端送达。

### 配置与健康状态

- 当前 Agent 59/63/67 仍为启用、passive，版本和关键阈值未变：59 为 `0.5/0.7/10`，63 为 `0/0/0`，67 为 `0.7/0.7/0`；启用账号仍绑定 59/63/67，账号 4、10–13、21–22、23 的回复/线索/画像开关与阈值未见漂移，全局线索配置仍 enabled、`min_intent_score=45`。
- 当前 AI 出站为 `pending=10013`、`send_failed=271`、`failed=37`、`delivered=48`，无 `unknown`；四类状态均无非空 `platform_msg_id`、领取、push attempt 或 read。全 tenant 18 trace 的 `downlink_fetch` 与 `delivered_ack` 仍为 0；bridge 5 个账号虽为 online，最近同步时间仍停留在 2026-11-26 至 2026-12-11，不能作为当前 ACK 证据。
- reply batch 为 `completed=10282`、`running=13`，13 条 running 租约均过期且更新时间超过 1 小时。lead cycle 为 `completed=4524`、`failed=1620`、`running=40`；40 条 running 租约均过期，12 条已 due。failed cycle 在本轮观察期间由前一快照的 1607 增至 1620。recovery 仍为 `delivered=201`、`exhausted=4`、无 pending；通知 outbox/delivery 仍为 `96/96`、失败 0；scope mismatch 仍为 0。

### 新异常与建议

1. **新增：**两条 `ai_trigger_decision=skipped` trace 无法按 channel/account/msg_id 关联 tenant 18 入站 hub。只读追查 trace 生成时机、忽略事件是否应持久化以及 msg_id 映射；补充 orphan trace 计数与 skipped 原因分类，暂不重发。
2. **持续：**前轮 5 条出站仍未领取、push、read 或获得 ACK，且批次/成员与源 receipt 不一致。继续排查 source hub 选择、batch claim/consume 和 dual-field 写入路径，禁止按 pending 数重发。
3. **持续：**lead cycle failed 已增至 1620、running 租约全部过期；先核对 worker 续租、abandon 解冻和失败重试吞吐，再决定重算或人工处置。

### 下一轮游标

以下为 `03:33:36.545300+08` 只读快照的稳定终点；健康汇总只用于状态观察，不推进未关联的 hub 游标：

```text
message_hub: id=47320, created_at/updated_at=2026-12-14 03:18:12.321793+08
message_trace: id=274069, created_at=2026-12-14 03:31:56.579918+08
reply_message_receipts: hub_id=47319, created_at=2026-12-14 03:17:51.869627+08
lead_analysis_receipts: hub_id=47319, created_at=2026-12-14 03:17:51.869697+08
customer_profile_runs: id=23, updated_at=2026-12-14 03:18:06.927375+08, last_run_at=2026-12-14 03:18:06.927201+08
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 六续轮

- 时间：输入游标为 `message_hub=47320`、`message_trace=274069`、reply/lead receipt `hub_id=47319`；只读快照覆盖 `03:53:00`–`03:57:57`（Asia/Shanghai）。成功快照均为 PostgreSQL `REPEATABLE READ READ ONLY`，核验 `current_database=user_db`、`transaction_read_only=on`，8 秒语句超时；未发生线上写入，也没有不可分割的集成或发布步骤。两条中间聚合语句因查询结构错误中止，随后在独立只读事务修正；不影响数据且未产生写入。未读取或保存 key、token、完整提示词或消息原文。

### 增量三链与关联

- 本轮新增 12 条入站，均为 QQ 账号 11 的群消息；12/12 有 ingest trace、reply receipt、lead receipt，12/12 标记 `bridge_lead_eligible` 和 `analysis_eligible`。新增 reply/lead receipt 均为 `pending`（各 12 条，hub_id 47321–47341）。没有缺失 lead receipt。
- Trace 增量包含 11 条 `agent_turn=ok`、11 条 `ai_dispatch=ok`、10 条 `ai_result=abnormal`、1 条 `ai_result=skipped`、11 条 `ai_trigger_decision=ok`、7 条 `ai_trigger_decision=skipped`、12 条 `inbox_sync/ingest=ok` 和 10 条 `outbound_enqueue=ok`；检索节点为 18 条记录覆盖 9 个 turn。10 条 abnormal 结果均关联 canonical pending 出站，1 条 skipped 结果无出站。
- 7 条新增 skipped trigger trace 均无法按 channel/account/msg_id 反查到 tenant 18 入站 hub；总 trigger 增量 18 条中 11 条可匹配、7 条不可匹配。该结果继续作为 trace 生成与入站持久化边界的孤立 trace 候选，不据此判定漏发或重发。
- 10 条 canonical 出站全部为 `pending`，source、turn、correlation 各自唯一；10/10 来源匹配 tenant 18 入站，其他租户来源匹配 0，source ID 均非空。10/10 均未领取、未 push、未 read，非空 `platform_msg_id=0`。
- 10 条出站引用的 reply batch 均为 `completed`、已消费且租约过期；源 reply receipt 全部 `pending`，但源 receipt `batch_id` 与出站 batch ID 相等数为 0/10，源入站 hub ID 在引用 batch `message_ids` 中相等数为 0/10，scope 匹配 10/10。批次/成员错配持续，未出现消费或发送证据。
- 画像增量为 4 条 `completed` 群画像、1 条 `failed` 群画像；completed 的消息计数为 2 且 4/4 关联本轮入站，failed 的消息计数为 1 且关联本轮入站。未读取失败正文或错误正文。

### 配置与健康状态

- `03:54:17` 配置快照未见漂移：Agent 59/63/67 仍启用、passive，关键值仍为 59=`0.5/0.7/10`、63=`0/0/0`、67=`0.7/0.7/0`；账号 4、10–13、21–23 的绑定、回复/线索/画像开关与阈值未变；全局线索配置仍 enabled、`min_intent_score=45`。
- 当前 AI 出站状态为 `delivered=48`、`failed=37`、`pending=10022`、`send_failed=271`、`unknown=0`；各状态均无非空 `platform_msg_id`、领取、push attempt 或 read。全量及本轮增量均没有 `downlink_fetch` 或 `delivered_ack`，内部 `delivered` 仍不能证明客户端送达。bridge 仍显示 online，但最近同步时间停留在 2026-11-26 至 2026-12-11。
- reply batch 为 `completed=10291`、`running=13`，13 条 running 租约均过期且更新时间超过 1 小时。lead cycle 为 `completed=4524`、`failed=1632`、`running=40`；running 中 38 条租约过期、17 条已 due，failed 在本轮观察期间由 1620 增至 1632。recovery 为 `delivered=201`、`exhausted=4`、无 pending；通知 outbox/delivery 仍为 `96/96` 且失败 0；scope mismatch=0。

### 新异常与建议

1. **新增：**7 条 skipped trigger trace 全部无 tenant 18 入站匹配。只读核对 trace 生成时机、忽略事件是否应持久化及 msg_id 映射，并增加 orphan/skipped 原因观测；暂不重发。
2. **持续：**10 条新出站仍未获得领取、push、read 或 ACK，且 10/10 存在 batch ID/member 与源 receipt 不一致。继续只读追查 source hub 选择、batch claim/consume 和 dual-field 写入路径，禁止按 pending 数重发。
3. **新增：**本轮出现 1 条群画像 failed，需按 run ID、时间和脱敏错误类别核对 worker/依赖；不读取错误正文。
4. **持续：**lead cycle failed 增至 1632，running 租约大部分过期且 17 条 due；先核对 worker 续租、abandon 解冻和失败重试吞吐，再决定重算或人工处置。

### 下一轮游标

以下为 `03:57:57.556950+08` 稳定只读快照的终点：

```text
message_hub: id=47342, created_at/updated_at=2026-12-14 03:55:10.090081+08
message_trace: id=274260, created_at=2026-12-14 03:55:10.379692+08
reply_message_receipts: hub_id=47341, created_at=2026-12-14 03:54:49.951350+08
lead_analysis_receipts: hub_id=47341, created_at=2026-12-14 03:54:49.951959+08
customer_profile_runs: id=27, updated_at=2026-12-14 03:54:54.231629+08, last_run_at=2026-12-14 03:54:54.231375+08
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 七续轮

- 时间：输入游标为 `message_hub=47342`、`message_trace=274260`、reply/lead receipt `hub_id=47341`、profile run `(updated_at=2026-12-14 03:54:54.231629+08,id=27)`；只读快照覆盖 `04:05:28`–`04:07:57`（Asia/Shanghai）。成功查询均为 PostgreSQL `REPEATABLE READ READ ONLY`，核验 `current_database=user_db`、`transaction_read_only=on`，8 秒语句超时；未发生线上写入、重发、外发、迁移、部署或产品代码修改。未读取或保存 key、token、完整提示词或消息原文。

### 增量三链与关联

- 新增 5 条入站，hub_id 为 47343–47348；均为群消息，5/5 有 ingest trace 和 reply receipt，reply receipt 均为 `pending`。其中 4/5 具备 `bridge_lead_eligible` 与 `analysis_eligible`，这 4 条均有 `pending` lead receipt（hub_id 47343–47347）；第 47348 条两项 eligibility 均不存在，因此没有 lead receipt，当前不构成漏处理证据。
- Trace 增量包含 2 条 `agent_turn=ok`、2 条 `ai_dispatch=ok`、2 条 `ai_result=abnormal`、2 条 `outbound_enqueue=ok`、4 条 `ai_trigger_decision=skipped`、5 条 `inbox_sync/ingest=ok`；检索节点为 4 条记录覆盖 2 个 turn。2 条 abnormal 结果均关联 canonical pending 出站。
- 4 条 skipped trigger trace 中 1 条可匹配 tenant 18 入站，3 条无法按 channel/account/msg_id 反查入站 hub；本轮新增的 3 条 orphan skipped trace 仍是 trace 生成与入站持久化边界候选，不据此判定漏发或重发。
- 2 条 canonical 出站均为 `pending`，source、turn、correlation 各自唯一；2/2 来源匹配 tenant 18 入站，其他租户来源匹配 0。2/2 均未领取、未 push、未 read，非空 `platform_msg_id=0`。
- 2 条出站引用的 reply batch 均为 `completed`、已消费且租约过期；源 reply receipt 均为 `pending`，源 receipt `batch_id` 与出站 batch ID 相等数为 0/2，源入站 hub ID 在引用 batch `message_ids` 中相等数为 0/2，scope 匹配 2/2。批次/成员错配持续存在。
- 画像新增 2 条 `completed` 群画像，消息计数均为 2，2/2 关联本轮入站；未新增 judgement 或通知。

### 配置与健康状态

- `04:06:49` 配置快照未见漂移：Agent 59/63/67 仍启用、passive，关键参数保持 59=`0.5/0.7/10`、63=`0/0/0`、67=`0.7/0.7/0`；账号 11 仍绑定三 agent，群回复/线索/画像阈值和开关未变；全局线索配置仍 enabled、`min_intent_score=45`。
- 当前 AI 出站状态为 `delivered=48`、`failed=37`、`pending=10025`、`send_failed=271`、`unknown=0`；各状态均无非空 `platform_msg_id`、领取、push attempt 或 read。全量及本轮增量均没有 `downlink_fetch` 或 `delivered_ack`。bridge 仍为 online，但同步时间仍停留在 2026-11-26 至 2026-12-11。
- reply batch 为 `completed=10294`、`running=13`，running 租约全部过期且更新时间超过 1 小时。lead cycle 为 `completed=4524`、`failed=1639`、`running=40`；39 条 running 租约过期、19 条已 due，failed 在本轮观察期间由 1632 增至 1639。recovery 仍为 `delivered=201`、`exhausted=4`、无 pending；通知 outbox/delivery 仍为 `96/96` 且失败 0；scope mismatch=0。

### 新异常与建议

1. **新增：**3 条 skipped trigger trace 无法关联 tenant 18 入站 hub。继续只读核对 trace 生成时机、忽略事件持久化边界和 msg_id 映射，增加 orphan/skipped 原因观测；暂不重发。
2. **持续：**2 条新出站仍未获得领取、push、read 或 ACK，且 2/2 存在 batch ID/member 与源 receipt 不一致。继续追查 source hub 选择、batch claim/consume 和 dual-field 写入路径，禁止按 pending 数重发。
3. **状态变化：**lead cycle failed 增至 1639，running 租约 39/40 过期且 19 条 due；先核对 worker 续租、abandon 解冻和失败重试吞吐，再决定重算或人工处置。

### 下一轮游标

以下为 `04:07:57.052185+08` 稳定只读快照的终点；`hub_id=47348` 已确认不具备 lead eligibility，下一轮仍保留该 gate 结果作为核对上下文：

```text
message_hub: id=47349, created_at/updated_at=2026-12-14 04:04:14.577313+08
message_trace: id=274308, created_at=2026-12-14 04:04:15.482071+08
reply_message_receipts: hub_id=47348, created_at=2026-12-14 04:03:50.423929+08
lead_analysis_receipts: hub_id=47347, created_at=2026-12-14 04:05:31.080607+08
customer_profile_runs: id=24, updated_at=2026-12-14 04:04:09.519240+08, last_run_at=2026-12-14 04:04:09.502150+08
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 八续轮

2026-12-14 04:19:53–04:29:12（东八区）从 hub `47349`、trace `274308`、回复/线索收据 `47348/47347` 继续。线上 `user_db` 使用 `REPEATABLE READ READ ONLY`，核验 `transaction_read_only=on`，单语句限时 8 秒。04:27 一次辅助查询因 JSONB 数组转换失败中止，改用 JSONB 成员判断复核。04:31:16–04:31:35 仅复核固定窗口，不推进游标。只记录内部编号、状态和脱敏统计。

### 增量三链与关联

QQ 账号 11 新增 6 条群入站，均有 `ingest`、`inbox_sync` 和 `pending` 回复收据。下表的画像按运行记录末条消息关联，空项只表示窗口内没有该项匹配。排在来源之前的收据数按同一 scope 的 pending 队列统计。

| 入站 hub | AI 出站 hub | 批次实际消费的入站 hub | 来源之前待处理数 | 线索收据 | 已完成画像 run |
| --- | --- | --- | ---: | --- | --- |
| 47350 | 47352 | 30140 | 49 | 无分析标记 | — |
| 47351 | — | — | — | pending | 61 |
| 47353 | 47354 | 20267 | 232 | pending | — |
| 47355 | 47357 | 20394 | 233 | pending | — |
| 47356 | 47358 | 20405 | 234 | pending | 22 |
| 47359 | 47360 | 30418 | 853 | pending | 23 |

- 86 条新增 trace 中，5 次成功触发各有派发、`ai_result=abnormal` 和成功入队。5 条 canonical 出站均为 pending，来源与本租户入站匹配 5/5，其他租户同条件匹配 0。窗口内来源、turn、correlation 均无重复。未发现异常结果缺少对应出站。
- `47351` 按渠道、账号和消息标识只匹配到接收和同步成功，未见触发决策或对应出站。另 2 条 skipped 决策均未匹配到本租户入站，无法解释 `47351`。下一轮回查其触发条件、同期批次占用和迟到结果，暂不判定漏发。
- 5 条 `analysis_eligible=true` 的入站均有线索收据。`47350` 具备 bridge 资格，缺少分析标记和线索收据，按双标记筛选排除，标记缺失原因待核。无新增线索判定或通知。上轮快照后创建且落在旧回复/线索游标内的收据均为 0。
- 画像从 `(2026-12-14 04:04:09.519240+08,24)` 起按 `(updated_at,id)` 复核，完整窗口内有 3 条 agent 67 的 completed 群画像记录，平台、账号、会话和群属性均匹配。补计早段的 run 61，run 22 在两次快照间更新，按最终状态计一次。未见单独的画像收据表，按运行记录统计，不能据末条消息推断整批覆盖范围。

### 回复来源与实际消费成员

5 个批次均已完成，实际成员比对应来源早约 27–38 小时，其收据均为 `consumed`。5 条来源收据仍为 `pending`，与引用批次的 scope 均相同，但批次号匹配和来源属于批次成员均为 0/5。

本地产品仓 `a217988b4` 的 `user-server/internal/repository/reply_message_batch.go:167` 按 `created_at ASC, hub_id ASC` 领取最早的待处理收据，账号 11 群回复阈值为 1。`user-server/internal/service/inbox_ingress.go:934` 处理当前事件时领取批次。`user-server/internal/service/webhook_outbound.go:796–803,1047` 将该批次号写入当前来源的出站上下文，落库后消费所领批次。此路径可解释积压时来源与实际消费成员分离，尚未证实线上版本一致或发生数据丢失。

建议明确触发消息与回复目标的关系，分别记录触发来源和消费成员。用同一会话积压旧收据、新消息触发及重复处理场景验证回复归属和幂等性。本轮仅记录证据，未修改代码或重发。

### 配置与健康变化

- 04:20:58 核对 agent 59/63/67，均启用、被动模式，版本为 3/0/1。账号 4、10–13、21–23 绑定与阈值无漂移。账号 11 群回复、线索、画像均开启，阈值分别为 1、3、50，全局线索分数为 45。
- AI 出站 pending 从 10025 增至 10030（+5），failed 37、send_failed 271、unknown 0、delivered 48。各状态均无领取、推送尝试、已读或有效平台消息号。全量下行拉取与客户端 ACK 节点均为 0，5 个 bridge 虽显示在线，最近同步最晚为 12 月 11 日。5 条新出站均无送达证据。
- 回复批次 completed 10299，running 13 条均已过租期。线索周期 failed 从 1639 增至 1653（+14），completed 4524，running 40 条均已过租期，12 条到期应调度。建议按 scope 和成员集合检查重复失败及续租。恢复队列 delivered 201、exhausted 4、pending 0。通知 96/96，失败 0。回复和线索收据缺失所属 scope、活跃回复批次找不到运行记录的计数均为 0。

### 下一轮游标

取 `2026-12-14 04:29:12.178125+08` 的只读快照。画像继续按 `(updated_at,id)` 推进，收据另按创建时间回查迟到记录，保留 `47350`、`47351` 及表中 5 条出站做状态复核。

```text
message_hub: id=47360, created_at/updated_at=2026-12-14 04:29:04.401884+08
message_trace: id=274394, created_at=2026-12-14 04:29:04.679933+08
reply_message_receipts: hub_id=47359, created_at=2026-12-14 04:28:44.432821+08
lead_analysis_receipts: hub_id=47359, created_at=2026-12-14 04:28:45.268970+08
customer_profile_runs: id=23, updated_at=2026-12-14 04:28:53.388294+08, last_run_at=2026-12-14 04:28:53.387318+08
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 九续轮

增量窗口为 2026-12-14 04:29:12.178125 至 04:45:14.340380（东八区，左开右闭），起点为 hub `47360`、trace `274394`、回复和线索收据 `47359`。线上 `user_db` 使用 `REPEATABLE READ READ ONLY`，核验 `transaction_read_only=on`，单语句限时 8 秒。04:39:27 配置查询引用了不存在的 `channel_accounts.deleted_at`，04:40:10 移除该条件后重查成功。04:46:04 仅复核固定窗口及所涉收据的当前归属。仅记录脱敏计数、时间、内部编号和预设原因分类。

### 线索周期反复处理同一批消息

- 线索失败周期从 1653 增至 1665。按 `updated_at` 核对，新增 12 个失败周期分属 12 个 scope，12/12 的终止原因均命中一小时寿命上限。存续时间为 1 小时 19 秒至 1 小时 6 分 10 秒。按同租户、同 scope、相同有序 `message_ids` 回查，窗口前每组已失败 5–58 次，合计 294 次。
- 12 个 scope 均在原周期失败后约 7–123 毫秒创建了相同成员的运行周期。32 条不同的旧入站全部匹配租户 18，32 条线索收据均为 `frozen`，全部指向新活跃周期，仍指向原失败周期的为 0。截止快照时新周期租约均已到期，4 个已到调度时间。复查时 11 个 scope 另有 3313 条窗口截止前创建的待处理收据，单个 scope 最多 1540 条，存在后续消息长期排队风险。
- 本地产品仓 `a217988b4` 的 `user-server/internal/repository/lead_analysis_cycle.go:27,162–190,206–239` 显示，领取时将超龄运行周期置为失败，释放原冻结收据，随即按原创建时间和 hub 编号从队首重新领取并冻结。该路径可解释相同成员反复进入新周期。第 474 行还会在延迟重试时主动结束租约，判断是否应调度需同时看 `due_at`。线上版本一致性及首次分析未完成的原因仍待核实。
- 建议优先保留跨周期的失败次数和原因分类，对同一批成员设置重试上限和退避，连续超限后转入待核查队列。用旧批反复超龄且新消息排队的用例验证后续消息能够推进、判定及通知保持幂等。

### 增量三链与送达核对

- hub 无新增或更新。回复、线索收据新增均为 0，按创建时间回查旧 hub 无迟到收据。画像按 `(updated_at,id)` 无变化，线索判定和通知无增量。回查上轮 6 条入站，5 条各有且仅有 1 条出站，`47351` 仍为 0，`47350` 仍无线索收据。无新增重复出站或可确认的漏发。
- 唯一新增 trace `274395` 为 QQ 账号 11 的跳过决策。同一消息未匹配本租户或其他租户的入站，同一轮次未见 AI 结果或出站。按原因白名单复核，本条与上轮 2 条未匹配的跳过记录均为 `placeholder_message`。本地 `user-server/internal/service/inbox_ingress.go:638–644` 在持久化前记录占位消息并返回，符合这 3 条记录的表现。应按入库前过滤统计，不能用来解释 `47351`。
- Agent 59/63/67 均启用、被动模式，版本 3/0/1。账号 4、10–13、21–23 的绑定及阈值未见漂移。账号 11 群回复、线索、画像阈值为 1/3/50，全局线索分数为 45。
- AI 出站 pending 10030、failed 37、send_failed 271、unknown 0、delivered 48。各状态的领取、推送尝试、已读和非空平台消息号均为 0。上轮 5 条出站仍为 pending。下行拉取、客户端 ACK 均为 0，未见新增送达证据。
- 回复运行批次 13 个，均已过租期且逾一小时未更新。线索运行周期 40 个，租约均过期，12 个到调度时间，40 个均在一小时内更新过。恢复队列无 pending，通知投递 96 次均成功。回复和线索收据的 scope 缺失或租户不符计数均为 0。

### 下一轮游标

以 `2026-12-14 04:45:14.340380+08` 为本轮截止时间。仅 trace 游标推进 1。下轮同时按创建时间回查迟到收据，按更新时间复核旧出站和失败周期，按 scope 和有序成员比对重复失败。

```text
message_hub: id=47360, created_at/updated_at=2026-12-14 04:29:04.401884+08
message_trace: id=274395, created_at=2026-12-14 04:36:47.880013+08
reply_message_receipts: hub_id=47359, created_at=2026-12-14 04:28:44.432821+08
lead_analysis_receipts: hub_id=47359, created_at=2026-12-14 04:28:45.268970+08
customer_profile_runs: id=23, updated_at=2026-12-14 04:28:53.388294+08, last_run_at=2026-12-14 04:28:53.387318+08
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十续轮

窗口为 2026-12-14 04:45:14.340380 至 05:10:50.731148（东八区，左开右闭），起点为 hub `47360`、trace `274395`、回复和线索收据 `47359`，画像游标为 `(2026-12-14 04:28:53.388294+08,23)`。线上 `user_db` 使用 PostgreSQL `REPEATABLE READ READ ONLY`、8 秒语句超时，成功快照核验 `transaction_read_only=on`。辅助查询中时间类型、分组、结果格式、字段作用域及组合查询错误均已修正，改用结构化分类和分表核对。05:16:27、05:19:57、05:26:20 的只读复核限定在固定窗口及关联收据，未推进截止时间。下述代码路径与部署台账版本 `5e883c73b` 比对无差异。

### 增量三链

hub 新增 17 行，包括 10 条群入站和 7 条 AI 出站。10 条入站均有 ingest、inbox_sync 和 `ai_trigger_decision=ok`，回复收据均为 `pending`。按租户、账号、平台、会话及群属性核对，7 条出站的触发来源与回复目标均指向表中入站，各有一次成功入队，未见重复。另 3 条结果为 `handoff`，不计为回复漏发。

| 入站 hub | 账号 | 出站 hub 或结果 | 批次实际消费的回复收据 hub | 线索收据 | 以该入站为末条的画像运行编号（消息数） |
| --- | --- | --- | --- | --- | --- |
| 47361 | 11 | 47362 | 40160 | pending | — |
| 47363 | 11 | handoff | — | pending | 22（3） |
| 47364 | 11 | 47365 | 34525 | pending | — |
| 47366 | 11 | 47368 | 40161 | pending | 27（2） |
| 47367 | 13 | 47369 | 16387 | consumed | 223（2） |
| 47370 | 11 | 47371 | 23045 | pending | 35（2） |
| 47372 | 11 | handoff | — | 无 | — |
| 47373 | 11 | 47374 | 34528 | 无 | — |
| 47375 | 11 | 47377 | 34536 | 无 | — |
| 47376 | 11 | handoff | — | pending | 24（5） |

- 7 个完成的回复批次各消费了同一 scope 内的 1 条旧收据。消费时间均在截止前，批次成员均不含对应的新入站。`webhook_outbound.go:1046–1053` 在出站持久化后、检查勿扰时段前消费批次。下轮按出站编号和批次成员分别核对，防止把消费完成当作已送达。
- 7 条线索收据中，`47367` 所属周期已完成，其余 6 条待处理。缺收据的 3 条均没有 `analysis_eligible` 标记，需回查迟到收据。未新增线索判定或通知。
- 5 条更新的画像运行在截止时均由 agent 67 完成。运行 27 的末条消息已从 `47361` 推进到 `47366`。表中画像仅按截止时的 `last_message_id` 关联，空格不代表未分析。

### 历史群聊回复归属复核

- 从 01:24:24 到 hub `47360` 的 138 条 AI 出站中，21 条的 `extra.source_message_id` 与 `extra.reply_to_event_id` 指向不同入站。13 条来自同一成员，8 条来自同群不同成员，后者的接收人字段指向触发成员。21 条均属同一回复范围内的关联，来源和目标收据均待处理，已完成批次均未消费这两条收据。未见领取、投递尝试或 ACK，无法据此判定错发。
- `47352` 的触发来源是 `47350`，回复目标是 `47351`，实际消费的是 `30140`。因此上轮所述 `47351` 无出站仅适用于按触发来源统计。`ai_debounce.go:171,194–216` 保留触发事件并将有序合并后的最后事件设为回复目标，`outbound_lifecycle.go:200` 和 `webhook_ai.go:464–466` 分别保存来源和目标。建议按出站编号去重，分别核验来源、回复目标和批次成员，并用同群多人连续发言验证接收人选择。

### AI 结果、出站和客户端 ACK

- trace 新增 130 条。ingest、inbox_sync、触发成功各 10 条，`placeholder_message` 跳过 8 条，检索 6 个阶段各 10 条，agent turn 5 条，dispatch 10 条，outbound enqueue 7 条，`ai_result` 异常 7 条、跳过 3 条。
- 7 条新出站均为 `pending`，没有领取、推送、已读或有效平台消息号。7 条 `ai_result` 标记为 `send_failed`，按同一 `turn_id` 一一匹配 7 条 `reach_delayed_outbound`。这些记录均为 `kind=quiet_hours`、`status=pending`、`attempts=0`，计划于 07:00 发送，尚未领取且无租约。证据表明 7 条回复均已入队，尚未尝试投递。
- `user-server/internal/service/webhook_outbound.go:1062–1065` 在勿扰时段入队成功后返回 `(false,nil)`，`user-server/internal/service/webhook_ai_result.go:172–181` 将该返回值记为 `send_failed/abnormal`。建议明确返回延后入队状态，记录 `deferred` 和 `enqueued=true`，区分未尝试、真正失败和已送达。仅依据 `!sent` 无法判定具体原因。
- 全量 `downlink_fetch=0`、`delivered_ack=0`。5 个 bridge 状态为 online，但最近同步时间最晚为 2026-12-11 11:22:56.242191+08。新出站和历史内部 `delivered=48` 都没有客户端或平台送达证据。

### 线索周期与队列健康

- 失败线索周期从 1665 增至 1679。新增 14 个均命中一小时寿命上限，在 4.321–85.135 毫秒内按原顺序重新领取同批消息，34 条冻结收据已归新活跃周期。涉及的 8 个 scope 另有 2732 条收据排队，单个 scope 最多 1544 条。窗口前相同 scope 和成员已失败 5–41 次，合计 317 次。
- 40 个运行中线索周期均已过租期，17 个到调度时间，40 个都在窗口内更新。16 个运行中回复批次均已过租期，其中 13 个超过一小时未更新、3 个在窗口内更新。仅凭租约过期无法判断停机。
- 建议跨周期累计失败次数和原因，对同批成员设置重试上限与退避，连续超限后转待核查队列。验证旧批反复超龄时后续消息能否推进，以及判定和通知能否保持幂等。

### 配置、恢复、通知与租户隔离

- Agent 59/63/67 均启用、被动模式，版本为 3/0/1，温度、置信阈值和连续上限分别为 `0.5/0.7/10`、`0/0/0`、`0.7/0.7/0`。账号绑定和阈值无漂移。按回复、线索、画像排序，账号 4 关闭群回复，群阈值 `20/20/500`、私聊 `2/2/50`。账号 10–13 全开，群 `1/3/50`、私聊 `1/2/20`。账号 21–22 全开，群 `1/20/50`、私聊 `1/2/20`。账号 23 仅画像开启，群 `20/20/500`、私聊 `2/2/50`。全局线索启用，`min_intent_score=45`。
- 截止快照 AI 出站为 `pending=10037`、`failed=37`、`send_failed=271`、`unknown=0`、`delivered=48`，各状态均无领取、推送尝试、已读或有效平台消息号。`ai_reply_recovery` 为 delivered 201、exhausted 4、无 pending，本轮更新 5 条。通知 outbox/delivery 为 `96/96`，全部成功且窗口无增量。
- 新 trace 的跨租户同键、出站 source/target 对应其他租户入站、reply scope 缺失和 lead scope 缺失统计均为 0。LLM routing 窗口内 success=true 共 100 条，其中 11 条带 trace id。

### 下一轮游标

以 `2026-12-14 05:10:50.731148+08` 为稳定截止时间。下轮按创建时间回查迟到收据，画像按 `(updated_at,id)` 推进，按更新时间复核旧出站和重复超龄周期。07:00 后按表中出站编号核对 7 条勿扰延后记录的领取、尝试次数、平台结果和客户端 ACK。

```text
message_hub: id=47377, created_at/updated_at=2026-12-14 05:09:52.613225+08
message_trace: id=274525, created_at=2026-12-14 05:09:55.680492+08
reply_message_receipts: hub_id=47376, created_at=2026-12-14 05:09:43.454511+08
lead_analysis_receipts: hub_id=47376, created_at=2026-12-14 05:09:43.454434+08
customer_profile_runs: id=24, updated_at=2026-12-14 05:09:55.001946+08, last_run_at=2026-12-14 05:09:55.001814+08, last_message_id=47376
lead_mining_judgements: id=4524, created_at=2026-12-14 02:48:05.206293+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十一续轮

窗口为 2026-12-14 05:10:50.731148 至 05:58:44.544323（东八区，左开右闭）。从第十轮末尾八项游标开始，在生产 `user_db` 使用 `REPEATABLE READ READ ONLY`，核验 `transaction_read_only=on`，语句超时 8 秒。05:59、06:01、06:03、06:06 仅复核固定窗口内记录的归属。辅助查询中的分组、字段投影和列引用错误均在只读事务中止或回滚后修正。下述代码与部署台账版本 `5e883c73b` 对照一致。

### 逐条关联回复、线索和画像

`message_hub` 新增 49 行，含 32 条群入站、17 条 AI 出站，旧 hub 无更新。每条入站都有 ingest、inbox_sync 和 `pending` 回复收据。表中两列出站按同一出站 hub 去重，旧收据列仅在触发来源行填写。画像按运行记录的 `last_message_id` 关联，括号内为处理消息数。空格表示未按该字段关联到结果。

| 入站 hub | 以此条触发的出站 | 以此条为回复目标的出站 | 批次消费的旧收据 hub | 线索收据 | 画像运行（消息数） |
| --- | --- | --- | --- | --- | --- |
| 47378 | 47379 | 47379 | 34537 | pending | — |
| 47380 | 47389 | — | 17308 | pending | — |
| 47381 | — | — | — | pending | — |
| 47382 | — | — | — | pending | — |
| 47383 | — | — | — | pending | — |
| 47384 | — | — | — | pending | — |
| 47385 | — | 47389 | — | pending | — |
| 47386 | 47390 | — | 17309 | pending | — |
| 47387 | — | — | — | pending | — |
| 47388 | — | 47390 | — | pending | — |
| 47391 | 47392 | 47392 | 34611 | pending | 24（2） |
| 47393 | 47394 | 47394 | 30421 | pending | — |
| 47395 | — | — | — | pending | — |
| 47396 | 47397 | 47397 | 17311 | pending | — |
| 47398 | 47399 | 47399 | 30429 | pending | 23（2） |
| 47400 | 47402 | 47402 | 31352 | pending | — |
| 47401 | 47403 | 47403 | 31353 | pending | — |
| 47404 | 47405 | 47405 | 31354 | pending | — |
| 47406 | 47409 | 47409 | 31356 | pending | — |
| 47407 | 47410 | — | 31357 | pending | — |
| 47408 | — | 47410 | — | pending | — |
| 47411 | — | — | — | 无 | — |
| 47412 | 47416 | 47416 | 31358 | pending | — |
| 47413 | — | — | — | pending | — |
| 47414 | — | — | — | pending | — |
| 47415 | — | — | — | pending | — |
| 47417 | — | — | — | pending | — |
| 47418 | 47421 | — | 31362 | pending | — |
| 47419 | — | 47421 | — | pending | 26（1） |
| 47420 | 47423 | 47423 | 31363 | pending | — |
| 47422 | 47424 | 47424 | 17313 | pending | 1（2） |
| 47425 | 47426 | 47426 | 23065 | consumed | 35（2） |

- 新增 255 条 trace。ingest、inbox_sync 各 32 条，触发成功 19 条、跳过 13 条，检索六个阶段各 16 条，agent turn 8 条，dispatch 19 条，出站入队 17 条，handoff 2 条，`ai_result/send_failed` 17 条。跳过原因含入库前过滤的 `placeholder_message` 11 条、`last_message_outbound` 和 `reply_message_threshold_not_reached` 各 1 条。合并等待和转人工的消息不能仅凭缺少单独出站判为漏发。
- 线索收据有 30 条待处理、1 条已消费。`47411` 无线索收据，trace 显示 `last_message_outbound` 跳过，符合触发条件检查。5 条画像运行均由 agent 67 完成。

### 回复批次、延迟发送与 ACK

- 17 个完成批次各消费 1 条旧收据，均未消费本轮触发来源或回复目标的收据。按来源和目标分别统计均未见重复出站。4 条出站的来源和目标不同，均在同一租户、账号和群内。`47389`、`47390` 各自对应同一成员的连续消息，`47410`、`47421` 涉及不同群成员。缺少投递证据，尚无法确认错发。建议按出站号核对群消息合并后的接收人以及同一入站后续是否再次触发。
- 17 条新出站均为 `pending`，分别对应 17 条 `quiet_hours/pending`，预定 07:00，未领取、无租约、尝试 0 次。17 条 `send_failed/abnormal` 均为误报。`webhook_outbound.go:1062–1065` 在勿扰延迟入队后返回 `(false,nil)`，`webhook_ai_result.go:172–181` 将 `!sent` 记为失败。建议入队成功时明确记录 `deferred` 和 `enqueued=true`。
- 全量 AI 出站为 `pending=10054`、`failed=37`、`send_failed=271`、`unknown=0`、`delivered=48`。所有状态的领取、推送尝试、已读和有效平台消息号均为 0。客户端 `downlink_fetch=0`、`delivered_ack=0`。5 个 bridge 显示 online，最近同步仍为 2026-12-11 11:22:56.242191+08。48 条内部 delivered 也缺少送达证据。
- 延迟表 `reach_delayed_outbound` 中，`quiet_hours` 有 pending 600、failed 13、sent 65、superseded 2133、unknown 1099。pending 均未尝试，failed 和 unknown 均已领取且尝试 0 次，unknown 均已到计划时间且无发送时间。`send_retry` 有 failed 81（均有尝试）、sent 18（尝试 0 次）、superseded 144（12 条有尝试）、unknown 70（1 条有尝试）。
- 两类队列合计 1169 条历史 unknown，各类内关联标识均唯一。1099 条勿扰 unknown 中，357 条各匹配一条仍为 pending 的租户 18 AI 出站，742 条未匹配。70 条重试 unknown 均未匹配租户 18 出站。应逐条对账，避免重发。

### 线索积压、租约与通知

- 线索失败周期从 1679 增至 1707。新增 28 个均超过一小时寿命上限，5.701–132.663 毫秒内按相同 scope 和成员顺序重新建周期，27 个仍在运行、1 个已完成。75 条旧入站均属租户 18，其中 72 条收据仍冻结，3 条已消费。
- 按 `(scope_id,hub_id)` 去重得到 14077 条待处理收据，与原始关联行数和独立 hub 数一致。共 25 个 scope，单个最多 8496 条。含本轮入站的 4 个 scope 共有 11768 条待处理，含本轮 30 条。40 个运行中线索周期有 39 个租约过期、13 个到调度时间，40 个在窗口内均有更新。15 个运行中回复批次租约均过期，14 个超过一小时未更新。建议跨周期累计失败次数和原因，限制重试、增加退避，超限后转待核查，并验证后续消息推进及判定和通知幂等性。
- 按 ID 新增 3 条判定。`4525` 关联旧 hub `47367`，创建时间 05:00:37.133229 早于窗口，按时间单独取增量会遗漏。`4526` 于 05:53:33 关联 `47425`，未判为线索，证据完整且未降级。`4527` 于 05:53:36 关联两天前的 `22118`，判为线索，分数 55，来自超龄后重新建立并完成的周期。
- `lead_analysis_cycle.go:258–264` 将平台消息号写入判定 `message_id`，内部 hub 编号写入 `content_hash`。`lead_analysis_archive.go:59–88` 将内部 hub 编号写入线索 `message_id`。按租户、平台、账号、会话和内部编号复核，`4527` 关联窗口前已有线索，已有 2 条通知 outbox。本轮无新增通知，未见漏通知证据。通知 outbox/delivery 共 `96/96`，全部成功。恢复队列 delivered 201、exhausted 4、无 pending，本窗口更新 5 条。

### 配置与租户隔离

- Agent 59、63、67 均启用且为被动模式，版本分别为 3、0、1。温度、置信阈值、连续回复上限分别为 `0.5/0.7/10`、`0/0/0`、`0.7/0.7/0`。账号 4、10–13、21–23 的绑定、开关和群聊及私聊阈值与第十轮一致，全局 `min_intent_score=45`。
- 账号 10–13 各有 1 条启用的主私聊精确绑定，优先级 0，指向已停用且软删除的 agent 50（版本 2）。`ResolveBinding` 命中后直接加载该 agent，若无法取得有效上下文，可能跳过账号默认 agent。按账号、平台和会话精确匹配，历史及窗口入站均为 0 条，尚无私聊漏发证据。建议核实绑定用途后再处理。
- 新 trace 跨租户同入站键、本轮出站来源或目标匹配其他租户入站、回复和线索 scope 缺失或租户不符的计数均为 0。

### 下一轮游标

稳定截止时间为 `2026-12-14 05:58:44.544323+08`。下轮按 ID 和时间分别推进，回查迟到收据和判定，画像按 `(updated_at,id)` 推进。07:00 后复核表内 17 条出站的领取、尝试、平台结果和客户端 ACK。跟踪 72 条仍冻结的线索收据、回复批次实际消费成员及两类 unknown 的对账结果。

```text
message_hub: id=47426, created_at/updated_at=2026-12-14 05:53:55.064172+08
message_trace: id=274780, created_at=2026-12-14 05:53:55.079671+08
reply_message_receipts: hub_id=47425, created_at=2026-12-14 05:53:32.923790+08
lead_analysis_receipts: hub_id=47425, created_at=2026-12-14 05:53:32.943742+08
customer_profile_runs: id=35, updated_at=2026-12-14 05:53:45.166870+08, last_run_at=2026-12-14 05:53:45.166278+08, last_message_id=47425
lead_mining_judgements: id=4527, created_at=2026-12-14 05:53:36.438915+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十二续轮

本轮覆盖 `(2026-12-14 05:58:44.544323+08, 2026-12-14 06:33:37.690098+08]`。从上一轮的 hub `47426`、trace `274780`、两类收据 `47425`、画像 `(05:53:45.166870+08,35)`、判定 `4527` 和通知 `96/96` 接续。线上 `user_db` 主快照使用 `REPEATABLE READ READ ONLY`，核验 `transaction_read_only=on`，语句超时 8 秒。后续只读复核限定在同一截止时间和相关记录内，均以 `ROLLBACK` 结束。代码依据按部署版本 `5e883c73b` 核对。

### 增量与逐入站关联

- `message_hub` 新增 82 行，含 57 条群入站 `received`、25 条群 AI 出站 `pending`。两组消息键分别有 57、25 个不同值，无旧 hub 更新。57 条入站各有一次 ingest、一次 inbox_sync 和一条 `pending` 回复收据。
- `message_trace` 新增 355 条。触发成功 26 次，跳过 21 次，分别为占位消息 10 次、上一条为出站 5 次、回复阈值未达到 4 次、中间件拦截 2 次。另有 dispatch 26 次、六个检索阶段各 18 次、agent turn 9 次、出站入队 25 次。AI 结果异常 25 次、因转人工跳过 1 次。触发统计包含持久化前的占位消息。
- 线索收据新增 49 条，47 条 `pending`、2 条 `consumed`。两类收据均未见迟到补记。画像更新 6 次，均由 agent 67 完成，按运行的末条 hub 和消息数标注。表中旧收据按触发出站的批次归属列出，`—` 表示未找到该列关联，`无` 表示截至快照没有线索收据。

| 入站 hub | 以此条触发的出站 | 以此条为回复目标的出站 | 批次消费的旧收据 hub | 线索收据 | 画像运行（消息数） |
| --- | --- | --- | --- | --- | --- |
| 47427 | 47428 | 47428 | 30523 | pending | — |
| 47429 | 47430 | 47430 | 30446 | pending | 23（2） |
| 47431 | 47433 | — | 31364 | pending | — |
| 47432 | — | 47433 | — | pending | — |
| 47434 | 47436 | 47436 | 31365 | pending | — |
| 47435 | 47438 | 47438 | 31158 | pending | 721（2） |
| 47437 | 47440 | 47440 | 31366 | pending | — |
| 47439 | — | — | — | pending | — |
| 47441 | 47443 | — | 31367 | pending | — |
| 47442 | — | 47443 | — | pending | — |
| 47444 | 47447 | — | 31368 | pending | — |
| 47445 | — | 47447 | — | 无 | — |
| 47446 | 47448 | 47448 | 31370 | pending | — |
| 47449 | — | — | — | 无 | — |
| 47450 | 47452 | 47452 | 31371 | pending | — |
| 47451 | 47453 | 47453 | 40163 | pending | 27（3） |
| 47454 | 47455 | 47455 | 43658 | consumed | — |
| 47456 | 47459 | — | 31373 | pending | — |
| 47457 | — | 47459 | — | pending | — |
| 47458 | 47471 | — | 17314 | pending | 1（2） |
| 47460 | — | — | — | pending | — |
| 47461 | — | 47471 | — | pending | — |
| 47462 | 47472 | — | 17316 | pending | — |
| 47463 | — | — | — | pending | — |
| 47464 | — | — | — | pending | — |
| 47465 | — | — | — | pending | — |
| 47466 | — | — | — | pending | — |
| 47467 | — | — | — | pending | — |
| 47468 | — | — | — | pending | — |
| 47469 | — | — | — | pending | — |
| 47470 | — | 47472 | — | pending | — |
| 47473 | — | — | — | pending | — |
| 47474 | 47476 | 47476 | 31374 | pending | — |
| 47475 | 47479 | 47479 | 31376 | pending | — |
| 47477 | 47483 | — | 31379 | pending | — |
| 47478 | — | — | — | pending | — |
| 47480 | — | — | — | 无 | — |
| 47481 | — | 47483 | — | pending | — |
| 47482 | 47486 | 47486 | 31380 | pending | — |
| 47484 | — | — | — | 无 | — |
| 47485 | 47490 | 47490 | 31381 | pending | — |
| 47487 | — | — | — | 无 | — |
| 47488 | — | — | — | 无 | — |
| 47489 | 47496 | — | 31382 | pending | — |
| 47491 | — | 47496 | — | pending | — |
| 47492 | — | — | — | pending | — |
| 47493 | — | — | — | pending | — |
| 47494 | — | — | — | pending | — |
| 47495 | — | — | — | 无 | — |
| 47497 | — | — | — | 无 | — |
| 47498 | 47502 | 47502 | 31383 | pending | — |
| 47499 | — | — | — | pending | — |
| 47500 | — | — | — | pending | — |
| 47501 | — | — | — | pending | — |
| 47503 | 47504 | 47504 | 44568 | consumed | 209（2） |
| 47505 | 47506 | 47506 | 31384 | pending | — |
| 47507 | 47508 | 47508 | 31385 | pending | 26（2） |

### 回复消费、交接通知与送达证据

- 25 个完成批次各消费一条旧收据。出站的来源、目标和批次分别查重，重复数均为 0。8 条出站的来源和目标不同，其中 `47433、47443、47447、47459` 对应同一发送者的连续消息，`47471、47472、47483、47496` 涉及同群不同成员。应跟踪实际接收人和收据后续消费，尚无重复发送或错发证据。上一轮 32 条入站的回复和线索收据状态均未变。
- 25 条新出站与 `quiet_hours/pending` 一一对应，计划 07:00，均未领取、无租约、尝试数 0、无发送完成时间。上轮 17 条也仍待发。24 条 `send_failed/abnormal` 对应勿扰延迟入队。另 1 条为入站 `47427` 触发的交接通知 `47428`，记为 `handoff_notice/abnormal`。入站 `47473` 的 `handoff` 为跳过。`webhook_outbound.go` 延迟入队后返回 `(false,nil)`，`webhook_ai_result.go:124–139,172–181` 的通知和普通回复路径都可能把该返回值记为异常。建议两条路径均显式记录 `deferred`、`enqueued=true` 和延迟原因，分别统计入队、发送尝试和回执。
- 全量 AI 出站 `pending=10079`、`failed=37`、`send_failed=271`、`unknown=0`、`delivered=48`。各状态的领取、推送尝试、有效平台消息号和有效已读时间均为 0。`outbound_lifecycle.go:228–251` 创建出站时初始化 `IsRead=true` 和 `SentAt=now`。复核排除了 `read_at` 零时间，`read_at > 2000-01-01` 为 0。用 `is_read`、`read_at IS NOT NULL` 或消息表 `sent_at` 统计送达会高估结果。`downlink_fetch` 和 `delivered_ack` 均为 0。5 个 bridge 报在线，最新同步仍为 `2026-12-11 11:22:56.242191+08`。
- 延迟表 `quiet_hours` 的 pending 增 25 至 625，failed 13、sent 65、superseded 2133、unknown 1099。`send_retry` 的 failed 81、sent 18、superseded 144、unknown 70。两类 unknown 无新增，前者有 357 条对应本租户 pending 出站，742 条未匹配，后者 70 条均未匹配，其中 1 条有尝试。保留逐项对账，未重发。恢复队列 delivered 201，本轮更新 6 条，exhausted 4，无 pending。

### 线索资格、判定与通知

- 49 条有 `analysis_eligible` 标记的入站均有线索收据。另 8 条未标记且无收据，其中 `47449、47495` 有中间件拦截记录，`47480、47484、47487、47488、47497` 有 `last_message_outbound` 记录。回复触发的跳过原因只能作为旁证。
- `47445` 是出站 `47447` 的回复目标，只有 ingest 和 inbox_sync。其 `bridge_lead_eligible=true`，未记录分析资格和分析账号。可见性、方向、标识存在性、历史标志和事件时间范围检查未见异常。按同租户、平台、账号和会话重建写入前的自然顺序，前一条为入站 `47444`。`47445` 的发送时间更晚，事件时间也未提前，不支持因早于该锚点而判为历史补录。依据为 `message_hub_inbox_ctx.go:80`、`message_hub_inbox.go:372–374` 和 `inbox_ingress_persist.go:198,259–276,372–405`。桥接资格与分析资格分步判定。现有 trace 缺少具体退出原因，无法判定漏分析。建议给分析资格检查的每个退出分支记录脱敏原因码，区分过滤、账号策略未核实和功能关闭，并回查迟到收据。
- 唯一新增完成周期消费 `46702、47454、47503`，后两条属于本轮。`lead_analysis_context.go:75` 取周期末条作为当前消息。唯一新增判定 `4528` 落在 `47503`，分数 0、非线索、证据完整、未降级，无新增线索或通知。该批未见漏判或漏通知证据。通知 outbox 和 delivery 各 96 条，全部成功，本轮无增量。

### 重复超龄、租约和待处理范围

- 线索失败周期从 1707 增至 1730。新增 23 个均超龄，5.158–104.932 毫秒内由同一 scope 按原有序成员重建，后继全部运行中。59 条旧入站收据均冻结在活跃周期，其中 30 条与上轮失败成员重叠。上轮 28 个后继已有 11 个再次失败、16 个运行中、1 个完成。上轮 75 条成员仍有 72 条冻结、3 条已消费。建议按 scope 和有序成员累计跨周期失败，设置退避和重试上限，超限转待核查，检查后续新消息能否推进。
- 40 个运行中线索周期均过租期，其中 10 个已到调度时间，40 个本轮都有更新。13 个运行中回复批次均过租期且逾一小时未更新。已完成回复批次 10348 个，本轮更新 25 个。优先复核长期未更新的回复批次，按实际进度判断停滞。
- 截止快照，本租户全部 `state=pending` 线索收据共 16771 条，分布在 143 个 scope，单个最多 8508 条。原始行数、去重 `(scope_id,hub_id)` 数和去重 hub 数一致，均未分配周期。含本轮新增待处理收据的 5 个 scope 共有 11796 条，其中本轮 47 条。上轮记载的 25 个 scope、14077 条无法确认与本轮全量使用相同筛选条件，不据此计算增长量。
- 按同一截止时间分组复核，有活跃周期的 31 个 scope 含 16611 条待处理收据。窗口前已有失败周期的 57 个 scope 含 16649 条，其余 86 个含 122 条。窗口内出现失败周期的 15 个 scope 含 11930 条。各条件会重叠，下轮沿用全量与分组口径分别比较。

### 配置与租户隔离

- 回复、线索、画像 agent `59/63/67` 均启用且为被动模式，版本 `3/0/1`，温度、置信阈值和连续上限分别为 `0.5/0.7/10`、`0/0/0`、`0.7/0.7/0`。全局线索启用，最低意向分 45。本轮账号绑定、开关及阈值无漂移。
- 按回复、线索、画像排序，账号 4 关闭群回复，群阈值 `20/20/500`、私聊 `2/2/50`。账号 10–13 全开，群 `1/3/50`、私聊 `1/2/20`。账号 21–22 全开，群 `1/20/50`、私聊 `1/2/20`。账号 23 仅开画像，群 `20/20/500`、私聊 `2/2/50`。本轮均为群消息，未触及历史私聊绑定。
- 新 trace 跨租户同键、出站来源或目标匹配其他租户入站均为 0。57 条回复和 49 条线索收据均能匹配本租户 scope。

### 下一轮游标

稳定截止时间为 `2026-12-14 06:33:37.690098+08`。按 ID 和时间并行推进，画像按 `(updated_at,id)` 排序。回查 `47445`、13 个长期未更新的回复批次及 30 条重复冻结成员。07:00 后逐条核对两轮 42 条延迟出站的领取、尝试、平台结果和客户端 ACK，单列交接通知 `47428`。

```text
message_hub: id=47508, created_at/updated_at=2026-12-14 06:33:05.098709+08
message_trace: id=275135, created_at=2026-12-14 06:33:05.279941+08
reply_message_receipts: hub_id=47507, created_at=2026-12-14 06:32:40.198278+08
lead_analysis_receipts: hub_id=47507, created_at=2026-12-14 06:32:40.197449+08
customer_profile_runs: id=26, updated_at=2026-12-14 06:32:54.857855+08, last_run_at=2026-12-14 06:32:54.857684+08, last_message_id=47507
lead_mining_judgements: id=4528, created_at=2026-12-14 06:31:45.704725+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十三续轮

窗口 `(2026-12-14 06:33:37.690098+08, 2026-12-14 06:59:31.606992+08]`。第十三至十七轮各自固定线上 `user_db` 快照，均核验 `REPEATABLE READ READ ONLY`、`transaction_read_only=on`，语句超时 8 秒，结束时 `ROLLBACK`。后续复核标明所属窗口。服务代码对照部署基准 `5e883c73b`。

### 三条链

新增群入站 29、群 AI 出站 14，消息键各自唯一，无旧 hub 更新。trace 191 条。主查询迟到计数沿用了旧界值，按正确下界 `275135`、上界 `275326` 和固定时间重查得到 191 个不同 ID，迟到 0。触发成功 14，跳过 12 次，其中占位 9、末条出站 2、未达回复阈值 1。14 次 dispatch 和入队均成功，结果节点均报 `send_failed`，对应 14 条勿扰延迟记录，计划 07:00，快照时尚未到期，均未领取、未尝试。上轮 25 条仍待发。AI 出站 pending 增至 10093，勿扰 pending 增至 639，客户端 fetch 和 ACK 均为 0。

下列五轮逐条表均按各自快照展示。来源和目标列填对应出站 hub，消费列按来源出站填实际批次成员 hub。两列收据中 `P` 为 pending，`C` 为 consumed，`—` 为未关联。判定仅填在周期末条，画像为完成的运行 ID / 消息数。每条入站各有一次 ingest 和 inbox_sync。跨窗口出站另列。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47509 | 47510 | 47510 | 34612 | P | P | — | 24/2 |
| 47511 | 47513 | 47513 | 23082 | P | C | — | — |
| 47512 | 47516 | 47516 | 23108 | P | C | — | — |
| 47514 | — | — | — | P | C | 4529 | 35/2 |
| 47515 | 47517 | 47517 | 40169 | P | P | — | 27/2 |
| 47518 | 47519 | 47519 | 30450 | P | P | — | — |
| 47520 | 47529 | — | 17317 | P | P | — | — |
| 47521 | — | — | — | P | P | — | — |
| 47522 | — | — | — | P | P | — | — |
| 47523 | — | — | — | P | P | — | — |
| 47524 | — | — | — | P | P | — | — |
| 47525 | — | 47529 | — | P | P | — | — |
| 47526 | 47530 | — | 17318 | P | P | — | — |
| 47527 | — | — | — | P | P | — | — |
| 47528 | — | 47530 | — | P | P | — | — |
| 47531 | 47535 | 47535 | 44576 | P | P | — | 209/2 |
| 47532 | 47540 | 47540 | 30453 | P | P | — | — |
| 47533 | 47545 | — | 17319 | P | P | — | — |
| 47534 | 47544 | 47544 | 30454 | P | P | — | — |
| 47536 | — | — | — | P | P | — | — |
| 47537 | — | — | — | P | P | — | — |
| 47538 | — | — | — | P | P | — | — |
| 47539 | — | 47545 | — | P | P | — | — |
| 47541 | — | — | — | P | — | — | 23/2 |
| 47542 | 47547 | — | 17321 | P | P | — | — |
| 47543 | — | 47547 | — | P | P | — | — |
| 47546 | — | — | — | P | — | — | 1/3 |
| 47548 | 47549 | 47549 | 31213 | P | C | 4530 | 721/2 |
| 47550 | 47551 | 47551 | 33176 | P | — | — | — |

- 回复收据 29 条均 pending。14 个完成批次各消费一条旧收据，来源与目标不同的 4 条中，`47545、47547` 涉及不同群成员。画像 7 次均由 agent 67 完成。
- 线索收据 22 pending、4 consumed。判定 `4529` 对应 `47511、47512、47514`，`4530` 对应 `47427、47435、47548`，六条收据均消费。两次均为非线索，分数 0，证据完整且未降级。待处理总量净增 20 至 16791，143 个 scope，最大 8524。
- `47541、47546` 通过桥接资格，发送和事件时间均早于前序出站 `47540、47545`，符合历史补录过滤条件。回复均因末条出站跳过，画像均完成。`47550` 已触发 `47551`，两项时间均未早于前序 `42088`，桥接资格通过，缺分析标记、分析账号和线索收据。上轮 `47445` 仍无新增关联 trace。现有信息不足以认定漏判。
- 线索失败周期增 17 至 1747，均超龄，同成员重建耗时 5.997–95.162 毫秒，45 个旧成员冻结于活跃周期，与上轮 59 个成员无重叠。40 个运行周期租约全过期，20 个到调度时间。13 个运行回复批次均过租且超一小时未更新。

### 下一轮游标

```text
message_hub: id=47551, created_at/updated_at=2026-12-14 06:57:54.168155+08
message_trace: id=275326, created_at=2026-12-14 06:57:54.479646+08
reply_message_receipts: hub_id=47550, created_at=2026-12-14 06:57:35.739414+08
lead_analysis_receipts: hub_id=47548, created_at=2026-12-14 06:54:14.695237+08
customer_profile_runs: id=721, updated_at=2026-12-14 06:54:19.925903+08, last_run_at=2026-12-14 06:54:19.92578+08, last_message_id=47548
lead_mining_judgements: id=4530, created_at=2026-12-14 06:54:14.757867+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十四续轮

窗口 `(2026-12-14 06:59:31.606992+08, 2026-12-14 07:05:35.847873+08]`。新增群入站 7、群 AI 出站 4，trace 49。触发与 dispatch 各 6，结果成功 4，`47552、47553` 转人工跳过。4 条新出站均 pending，各有一条旧收据被消费，均无匹配延迟记录。全量 AI 出站 pending 增至 10097，未见领取、推送、平台号、有效已读或客户端 ACK。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47552 | — | — | — | P | P | — | — |
| 47553 | — | — | — | P | — | — | — |
| 47554 | 47555 | 47555 | 30476 | P | P | — | 23/1 |
| 47556 | 47557 | 47557 | 30478 | P | — | — | — |
| 47558 | 47559 | 47559 | 40176 | P | — | — | — |
| 47560 | 47562 | — | 40180 | P | P | — | 27/4 |
| 47561 | — | 47562 | — | P | P | — | — |

- 07:00 到期 639 条。首批 20 条领取于 07:00:03，其中 17 条 superseded、3 条 unknown。随后每 30 秒领取 20 条，11 批共 220 条 sending，其中租约已过期 20 条。余下 399 条到期未领。对应 hub 均 pending。前面三轮追踪的 56 条中，`47379、47389、47390、47392、47394、47397、47399` 已领取，其余 49 条仍待领，含交接通知 `47428`。
- 回复收据 7 pending，线索收据 4 pending，无新增判定。`47553、47556、47558` 缺分析标记，待复核。线索积压 16795，31 个有活跃周期的 scope 占 16636，另 112 个占 159。新增 1 个超龄失败周期，2 个成员同组重建。40 个运行线索周期均过租，9 个到调度时间。回复批次 14 个过租，13 个超一小时未更新。恢复队列新增 1 个 pending。
- 账号 11 的两次画像完成，消息数为 1 和 4。库中群画像阈值仍为 50。`account_message_gate.go:86–104` 返回阈值，`customer_profile.go:362–471` 仅在无增量时按条数退出。结合 `PROD_TOPOLOGY_CHANGES.md:1421` 的阈值移除记录，建议标注该配置为兼容字段，避免以 50 条为画像验收条件。

### 下一轮游标

```text
message_hub: id=47562, created_at=2026-12-14 07:05:33.806397+08, updated_at=2026-12-14 07:05:33.822047+08
message_trace: id=275375, created_at=2026-12-14 07:05:34.07965+08
reply_message_receipts: hub_id=47561, created_at=2026-12-14 07:05:18.269297+08
lead_analysis_receipts: hub_id=47561, created_at=2026-12-14 07:05:18.276358+08
customer_profile_runs: id=27, updated_at=2026-12-14 07:05:22.422701+08, last_run_at=2026-12-14 07:05:22.4226+08, last_message_id=47560
lead_mining_judgements: id=4530, created_at=2026-12-14 06:54:14.757867+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十五续轮

窗口 `(2026-12-14 07:05:35.847873+08, 2026-12-14 07:27:15.009005+08]`。新增 125 条 hub。86 条入站含群聊 85 条、私聊 `47604` 一条。39 条 AI 出站含 37 条群聊 pending、私聊 `47607` pending 和 `47585` failed。消息键各自唯一，无旧 hub 更新。663 条 trace 中触发成功 43 次、跳过 53 次，跳过原因包括占位 35 次、末条出站 12 次、阈值 5 次、中间件 1 次。派发 42 次，结果成功 38 次，`47574、47626、47641、47656` 转人工跳过。入队成功 38 次、异常 1 次。`47681` 在窗口内已触发，待查派发。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47563 | 47564 | 47564 | 40185 | P | P | — | 27/3 |
| 47565 | 47566 | 47566 | 47565 | C | P | — | 7700/3 |
| 47567 | 47570 | — | 17323 | P | P | — | — |
| 47568 | — | — | — | P | P | — | — |
| 47569 | — | 47570 | — | P | P | — | — |
| 47571 | 47573 | 47573 | 30479 | P | — | — | — |
| 47572 | 47575 | 47575 | 17324 | P | P | — | — |
| 47574 | — | — | — | P | P | — | — |
| 47576 | 47579 | 47579 | 31386 | P | P | — | 26/2 |
| 47577 | 47581 | — | 17327 | P | P | — | — |
| 47578 | — | 47581 | — | P | P | — | — |
| 47580 | 47583 | 47583 | 17329 | P | P | — | — |
| 47582 | 47584 | 47584 | 17330 | P | P | — | — |
| 47586 | 47600 | 47600 | 17332 | P | P | — | — |
| 47587 | — | — | — | P | P | — | — |
| 47588 | — | — | — | P | P | — | — |
| 47589 | — | — | — | P | P | — | — |
| 47590 | — | — | — | P | P | — | — |
| 47591 | — | — | — | P | P | — | — |
| 47592 | — | — | — | P | P | — | — |
| 47593 | — | — | — | P | P | — | — |
| 47594 | — | — | — | P | P | — | — |
| 47595 | — | — | — | P | P | — | — |
| 47596 | — | — | — | P | P | — | — |
| 47597 | — | — | — | P | P | — | — |
| 47598 | — | — | — | P | P | — | — |
| 47599 | — | — | — | P | P | — | — |
| 47601 | — | — | — | P | — | — | — |
| 47602 | 47605 | — | 17333 | P | P | — | — |
| 47603 | — | 47605 | — | P | P | — | — |
| 47604 | 47607 | 47607 | 29356 | P | P | — | 221/2 |
| 47606 | 47612 | 47612 | 17334 | P | P | — | — |
| 47608 | — | — | — | P | P | — | — |
| 47609 | — | — | — | P | P | — | — |
| 47610 | — | — | — | P | P | — | — |
| 47611 | 47618 | 47618 | 18604 | P | P | — | — |
| 47613 | — | — | — | P | — | — | — |
| 47614 | — | — | — | P | — | — | — |
| 47615 | 47619 | 47619 | 23123 | P | C | — | — |
| 47616 | — | — | — | P | — | — | — |
| 47617 | 47620 | 47620 | 17335 | P | P | — | — |
| 47621 | — | — | — | P | — | — | — |
| 47622 | 47625 | 47625 | 17337 | P | P | — | — |
| 47623 | 47624 | 47624 | 34400 | P | C | 4531 | — |
| 47626 | — | — | — | P | C | — | — |
| 47627 | — | — | — | P | — | — | — |
| 47629 | — | — | — | P | — | — | — |
| 47630 | 47637 | — | 17338 | P | P | — | — |
| 47631 | — | — | — | P | P | — | — |
| 47632 | — | — | — | P | P | — | — |
| 47633 | — | 47637 | — | P | P | — | — |
| 47634 | 47639 | — | 17340 | P | P | — | — |
| 47635 | — | — | — | P | P | — | — |
| 47636 | — | 47639 | — | P | P | — | — |
| 47638 | 47640 | 47640 | 20999 | P | P | — | — |
| 47641 | — | — | — | P | P | — | — |
| 47643 | 47644 | 47644 | 17342 | P | P | — | — |
| 47645 | 47648 | 47648 | 23161 | P | C | 4532 | — |
| 47646 | 47651 | 47651 | 17343 | P | P | — | — |
| 47647 | 47653 | 47653 | 47647 | C | P | — | 244/2 |
| 47649 | — | — | — | P | — | — | 35/2 |
| 47650 | — | — | — | P | P | — | — |
| 47652 | — | — | — | P | P | — | — |
| 47655 | 47658 | 47658 | 32622 | P | P | — | — |
| 47656 | — | — | — | P | P | — | 36/2 |
| 47657 | — | — | — | P | P | — | — |
| 47660 | 47663 | — | 17346 | P | P | — | — |
| 47661 | — | 47663 | — | P | P | — | — |
| 47662 | 47666 | 47666 | 17348 | P | P | — | — |
| 47664 | — | — | — | P | — | — | — |
| 47665 | 47670 | 47670 | 17351 | P | P | — | — |
| 47667 | — | — | — | P | — | — | — |
| 47668 | — | — | — | P | P | — | — |
| 47669 | 47675 | 47675 | 17353 | P | P | — | — |
| 47671 | — | — | — | P | — | — | — |
| 47672 | — | — | — | P | — | — | — |
| 47673 | 47680 | 47680 | 30481 | P | P | — | 23/6 |
| 47674 | 47682 | — | 17354 | P | P | — | — |
| 47676 | 47685 | 47685 | 35203 | P | P | — | 201/2 |
| 47677 | 47684 | 47684 | 14112 | P | P | — | 413/2 |
| 47678 | — | — | — | P | — | — | — |
| 47679 | — | 47682 | — | P | P | — | — |
| 47681 | — | — | — | P | P | — | — |
| 47683 | — | — | — | P | — | — | 1/4 |
| 47686 | — | — | — | P | P | — | — |
| 47687 | — | — | — | P | P | — | — |

- 回复收据 84 pending、2 consumed。38 个批次各消费一条，`47565、47647` 消费自身，另外 36 条消费旧成员。`47628、47642、47654、47659` 分别消费 `23128、17341、23167、18609`。这四条有来源字段，无目标字段，租户内未匹配到来源入站。第十六轮复核同会话来源均匹配正常 AI 结果，附近入队均成功。需保留未关联状态，避免按时间猜测来源。
- 07:00 的 639 条转为 superseded 586、unknown 52、failed 1，分别较上轮增加 569、49、1。对应 639 个 hub 均 pending，未见推送或 ACK。追踪的 56 条中，53 条 superseded，含 `47428`，`47424、47471、47472` 为 unknown。另 4 条上轮新增出站仍 pending。全量勿扰 unknown 1151，其中 409 条匹配 pending 出站，742 条未匹配，重试 unknown 70。
- AI 出站 pending 10135、failed 38。回复运行批次 15 个，14 个过租，13 个超一小时未更新。恢复任务 pending 2、retry 1、exhausted 4、delivered 198。
- 线索收据 67 pending、4 consumed。缺收据的 15 条中，12 条时间早于前序出站，`47629` 未通过桥接资格且有中间件拦截，`47571、47627` 待核查。判定 `4531` 消费 `41194、42079、47623`，`4532` 消费 `47615、47626、47645`，`4533` 消费 `11701、12513、12516`，分数依次为 0、0、10，均为非线索，证据完整且未降级。
- 待处理线索净增 62 至 16857，143 个 scope，最大 8575。31 个活跃 scope 占 16695，112 个非活跃 scope 占 162。失败周期新增 15 个至 1763，均超龄后在 4.179–99.813 毫秒内按相同成员重建，38 名旧成员均冻结于活跃周期。40 个运行周期均过租，8 个到调度时间。
- 画像 12 行变更，agent 67 完成 11 行，运行 `66` 失败，增量 4 条。`42079` 是保留的历史进度，无法据此定位失败触发消息。

### 下一轮游标

```text
message_hub: id=47687, created_at/updated_at=2026-12-14 07:27:12.395749+08
message_trace: id=276038, created_at=2026-12-14 07:27:12.780296+08
reply_message_receipts: hub_id=47687, created_at=2026-12-14 07:27:12.413868+08
lead_analysis_receipts: hub_id=47687, created_at=2026-12-14 07:27:12.413476+08
customer_profile_runs: id=1, updated_at=2026-12-14 07:27:12.521191+08, last_run_at=2026-12-14 07:27:12.520377+08, last_message_id=47683
lead_mining_judgements: id=4533, created_at=2026-12-14 07:23:04.441463+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十六续轮

窗口 `(2026-12-14 07:27:15.009005+08, 2026-12-14 07:29:36.647501+08]`。新增群入站 14、群 AI 出站 9，消息键各自唯一，无旧 hub 更新。138 条 trace 各有独立 ID，无迟到。触发成功 10 次，占位跳过 5 次，派发 10 次，结果成功 9 次，`47692` 转人工跳过，入队成功 9 次。`47710` 已触发，截止时未见派发。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47689 | — | 47690 | — | P | P | — | — |
| 47691 | 47697 | — | 39844 | P | — | — | — |
| 47692 | — | — | — | P | P | — | — |
| 47694 | — | 47697 | — | P | P | — | 275/5 |
| 47695 | — | — | — | P | P | — | — |
| 47696 | 47705 | — | 17359 | P | P | — | — |
| 47698 | 47702 | 47702 | 30488 | P | P | — | — |
| 47699 | — | — | — | P | P | — | — |
| 47700 | — | 47705 | — | P | P | — | — |
| 47701 | 47706 | — | 17360 | P | P | — | — |
| 47703 | — | 47706 | — | P | P | — | — |
| 47704 | 47707 | 47707 | 20555 | P | C | 4534 | 181/1 |
| 47708 | 47709 | 47709 | 17366 | P | P | — | 1/6 |
| 47710 | — | — | — | P | P | — | — |

### 跨窗回复与延迟回收

- `47681` 本轮派发成功，以自身为目标生成 `47688`，消费 `17357`。`47686` 触发 `47690`，目标 `47689`，消费 `30487`。`47687` 以自身为目标生成 `47693`，消费 `17358`。来源与目标不同的四条出站中，`47690、47697、47705` 涉及不同群成员，`47706` 为同一成员。9 条出站均 pending，无匹配延迟行，9 批各消费一个旧成员。第十三轮至本轮共 65 个批次成员，租户、平台、账号、会话与群私类型均对应，仅 2 个消费来源自身。
- 14 条新回复收据均 pending，上轮 86 条入站收据分布未变。全量回复收据 consumed 16155、frozen 14、pending 16959。14 个运行批次中 13 个过租，12 个超一小时未更新。恢复队列 delivered 200、exhausted 4、retry 1，重试使用 1/8，尚未到期，同范围新增 2 条 AI 出站均未送达。
- AI 出站 pending 10144、failed 38、send_failed 271、delivered 48、unknown 0。38 条 failed 全部带重复标记且类型为审计，含 `47585`，均无真实投递活动。07:00 队列唯一的 failed 行错误类别也命中重复，缺少证据将其与 `47585` 或异常入队 trace 一一对应。
- 固定截止复核 07:00 队列，首批 20 条最终为 17 条 superseded、3 条 unknown，第二批为 19 条 superseded、1 条 unknown。639 条的状态分布较上轮未变。以每条 superseded 的 `sent_at` 为处置时刻，586 条均已领取至少 5 分钟。重建当时已创建且未删除、排除事件和 send_failed 的自然序末条，586 条全为 pending 出站，39 条为待核记录自身，547 条为其他待发消息。末条均未在处置后更新。按租户、平台、账号、会话限定，从延迟记录创建至处置期间，符合正常重放判据的已送达回复为 0。样本内跨租户重号、同租户跨账号重号及两种查询的末条差异均为 0。
- `webhook_outbound.go:455,491,521–539` 在系统作用域仅按会话调用 `HasUnrepliedCustomerMessage`。`message_hub_inbox_ctx.go:65–125` 将末条为 pending 出站的会话判作无待回复入站，回收据此自动转 superseded。`delayed_outbound_repo.go:488–503` 同时写入 `sent_at`。这些样本证明回收缺少送达依据，无法据此计算漏发数。建议逐行绑定租户，采用 `delayed_replay_permission.go:45` 与 `message_hub_replay.go:15–35` 的 `HasDeliveredReplySince` 判据。范围不明、查询失败或无送达证据时保留 unknown，禁止自动补投。

### 线索与画像

- 线索 12 pending、1 consumed。`47691` 已触发 `47697`，桥接通过，缺分析标记、分析账号及收据。发送和事件时间均未早于前序出站，已查方向、标识、可见性、历史及时效无异常。另有 `47445、47550、47553、47556、47558、47571、47627` 同样缺少能解释退出的记录。建议 `inbox_ingress_persist.go:372–405` 记录脱敏退出原因，持续核对迟到收据。
- 判定 `4534` 对应 `40443、43891、47704`，`4535` 对应 `12804、12822、12824`，`4536` 对应 `13072、13074、13077`，`4537` 对应 `13084、13135、13205`，`4538` 对应 `13214、13217、13219`。前 3 次各 10 分，后 2 次各 0 分，均为非线索，证据完整且未降级。15 个成员均消费，其中 14 个来自旧窗口。
- 待处理线索净减 2 至 16855，142 个 scope，最大 8583，31 个活跃 scope 占 16694。失败周期新增 2 个至 1765，均超龄，同成员重建耗时 4.647–70.125 毫秒，5 名旧成员均冻结于活跃周期，与上轮 38 名成员无重叠。40 个运行周期租约均已过期，14 个到调度时间。
- 画像变更 4 行，agent 67 完成 3 行，运行 `23` 失败，增量 1 条，保留进度 `47686`。运行 `66` 尚未恢复。两条错误均命中 JSON 类别，需进一步区分未提取到结构化结果与解码失败。

### 下一轮游标

```text
message_hub: id=47710, created_at/updated_at=2026-12-14 07:29:06.968425+08
message_trace: id=276176, created_at=2026-12-14 07:29:31.980389+08
reply_message_receipts: hub_id=47710, created_at=2026-12-14 07:29:06.9855+08
lead_analysis_receipts: hub_id=47710, created_at=2026-12-14 07:29:06.985791+08
customer_profile_runs: id=1, updated_at=2026-12-14 07:28:51.730541+08, last_run_at=2026-12-14 07:28:51.730401+08, last_message_id=47708
lead_mining_judgements: id=4538, created_at=2026-12-14 07:28:53.809284+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十七续轮

窗口 `(2026-12-14 07:29:36.647501+08, 2026-12-14 07:34:02.278229+08]`。新增群入站 6、群 AI 出站 7，消息键各自唯一，无旧 hub 更新、重复入站或迟到。59 条 trace 各有独立 ID。6 条入站各触发、派发并取得正常结果一次。另有 7 次占位跳过，在相同租户、账号及会话下均未匹配到 hub，不计入新入站。跨窗的 `47710` 于 `07:30:11.280303+08` 取得正常结果，来源和目标均为自身，出站 `47711` 消费 `30510`。本轮共 7 次派发、结果和入队成功。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47712 | 47713 | 47713 | 17367 | P | P | — | — |
| 47714 | 47715 | 47715 | 17369 | P | P | — | — |
| 47716 | 47717 | 47717 | 14533 | P | C | 4539 | 413/2 |
| 47718 | 47719 | 47719 | 17370 | P | P | — | 1/2 |
| 47720 | 47722 | 47722 | 14975 | P | C | 4540 | 272/2 |
| 47721 | 47723 | 47723 | 38445 | P | P | — | 318/2 |

### 回复与送达

- 6 条新回复收据均 pending。7 个完成批次均只消费一条旧收据，逐条与批次成员及租户、平台、账号、会话、群私类型一致。仅 `47711` 的批次创建于上轮或更早。新出站均无匹配延迟行，无来源、目标或批次复用。全量回复收据 consumed 16162、frozen 13、pending 16959，上轮 14 条入站的收据分布未变。13 个运行批次全部过租，12 个超一小时未更新。
- AI 出站 pending 净增 7 至 10151，failed 38 条仍全为重复审计，send_failed 271、delivered 48、unknown 0。全量领取、推送尝试、平台消息号、有效已读、客户端 `downlink_fetch` 和 `delivered_ack` 均为 0。5 个桥接实例标记在线，最近同步最大值仍为 `2026-12-11 11:22:56.242191+08`。本轮仅能确认入队，尚无真实送达证据。
- 恢复任务 retry 从 1 增至 3，三条均使用 1/8 次且未到期。同范围本轮新增 AI 出站分别为 3、1、1 条，无 delivered。恢复任务另有 exhausted 4、delivered 198。本轮更新的两条 delivered 恢复任务，同范围出站 `47711、47722` 仍 pending。固定截止后复核还可关联一条生成中的 retry 与稍后出现的 `47723`，下次调度 `07:35:43.324319+08`。复核按更新时间限定，仅用于解释仍可匹配的行，三条 retry 总数以主快照为准。
- `ai_reply_recovery.go:168–211` 在已有待发、超出回复窗口及策略性推迟等分支也会结束恢复并标记 delivered。建议独立记录任务结束原因，送达统计核对出站与客户端回执。07:00 的 639 条仍为 superseded 586、unknown 52、failed 1，三组均未找到符合正常判据的已送达回复。全量勿扰 unknown 1151，重试 unknown 70，均无增量。

### 线索、画像与配置

- 6 条新入站均有桥接和分析资格，账号与作用域匹配。账号 10 的 4 条线索收据待处理，账号 11 的 2 条已消费。判定 `4539` 消费 `45547、47677、47716`，`4540` 消费 `41294、42107、47720`，均为非线索、0 分、证据完整且未降级。上轮列明的 8 条资格待核记录均未补收据。
- 线索 consumed 13617、frozen 104、pending 16855，按作用域和入站去重一致。140 个 scope 中，31 个活跃 scope 占 16698，109 个非活跃 scope 占 157，单个最大 8586。新增 2 个超龄失败周期至 1767，63.899–67.515 毫秒内按相同成员重建，6 个旧成员均冻结于活跃周期，与上轮 5 个无重叠。40 个运行周期均过租，19 个到调度时间。
- 画像 4 行变更均由 agent 67 完成，每行增量 2 条。旧失败 `23、66` 仅按错误类别复核，均命中 `dispatcher_dispatch.go:454` 的未提取到 JSON 分支，未命中所查解码错误。`customer_profile.go:302–344,394–399,475–490` 按入站触发，失败保留进度，退避 5 分钟。`23` 的两条后续入站均早于退避结束 `07:32:51.256353+08`，`66` 失败后无新入站，退避结束于 `07:21:05.646802+08`。两者退避后均未见同范围新入站。建议按失败类型计数，退避到期后检查未处理增量，按作用域去重并限制重试次数。
- 第十三至十七轮配置比对一致。回复、线索、画像 agent `59、63、67` 均启用被动模式，版本依次 `3、0、1`。账号 `10、11` 三项均开启，群配置依次为 `1、3、50`，私聊为 `1、2、20`，全局线索最低分 45。五轮均无新增通知，发件箱及投递各 96，全部成功，本轮无孤立或错租投递。各轮新增收据缺失 scope、跨租户 trace 或出站匹配、来源或目标或批次复用均为 0。

### 下一轮游标

稳定截止 `2026-12-14 07:34:02.278229+08`。按 ID 与时间并行接续，画像使用 `(updated_at,id)`，另查旧行更新。优先核对 3 个恢复重试、7 条出站的实际投递、画像 `23、66` 的后续触发及 8 条待核线索收据。

```text
message_hub: id=47723, created_at=2026-12-14 07:33:45.031241+08, updated_at=2026-12-14 07:33:45.045944+08
message_trace: id=276235, created_at=2026-12-14 07:33:56.279522+08
reply_message_receipts: hub_id=47721, created_at=2026-12-14 07:33:23.623715+08
lead_analysis_receipts: hub_id=47721, created_at=2026-12-14 07:33:24.749896+08
customer_profile_runs: id=318, updated_at=2026-12-14 07:33:30.039709+08, last_run_at=2026-12-14 07:33:30.039552+08, last_message_id=47721
lead_mining_judgements: id=4540, created_at=2026-12-14 07:33:15.835491+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十八续轮

窗口 `(2026-12-14 07:34:02.278229+08, 2026-12-14 07:40:34.239632+08]`。第十八、十九轮分别在 `user_db` 固定快照，核验 `REPEATABLE READ READ ONLY`、`transaction_read_only=on` 和 8 秒语句超时，主查询及限定窗口的复核均以 `ROLLBACK` 结束。逐条表沿用第十三轮口径，`F` 表示 frozen。

新增群入站 17、群 AI 出站 11，消息键各自唯一，无旧 hub 更新、迟到或重复入站。154 条 trace 各有独立 ID。17 条入站各有一次 ingest 和 inbox_sync。触发和派发各 12 次，结果与入队各成功 11 次，`47746` 因转人工跳过。另有 7 次占位跳过，均未匹配到 hub，`47734` 因末条为出站跳过。仅见 ingest 和 inbox_sync 的四条中，`47727、47736` 分别是 `47730、47738` 的回复目标，与各自来源为同一群成员。`47726、47747` 未直接关联出站，同范围后续 AI 出站仍待发。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47724 | 47728 | 47728 | 12947 | P | C | 4541 | 13/3 |
| 47725 | 47730 | — | 17371 | P | P | — | — |
| 47726 | — | — | — | P | P | — | — |
| 47727 | — | 47730 | — | P | P | — | — |
| 47729 | 47731 | 47731 | 34437 | P | — | — | — |
| 47732 | 47733 | 47733 | 17373 | P | P | — | — |
| 47734 | — | — | — | P | — | — | 1/2 |
| 47735 | 47738 | — | 23199 | P | C | 4542 | 35/4 |
| 47736 | — | 47738 | — | P | P | — | — |
| 47737 | 47740 | 47740 | 23201 | P | P | — | — |
| 47739 | 47741 | 47741 | 4318 | P | C | 4543 | 7768/17 |
| 47742 | 47743 | 47743 | 38447 | P | P | — | 318/2 |
| 47744 | 47745 | 47745 | 35232 | P | — | — | — |
| 47746 | — | — | — | P | C | 4544 | — |
| 47747 | — | — | — | P | P | — | — |
| 47748 | 47749 | 47749 | 24453 | P | P | — | 164/1 |
| 47750 | 47751 | 47751 | 45004 | P | F | — | 365/2 |

### 回复批次与实际送达

- 17 条新回复收据均 pending。11 个完成批次各消费一条旧入站收据，租户、平台、账号、会话、群私类型及 scope 均一致。11 条旧入站的发送者与本次来源和目标的发送者均不同。其中 `34437、35232、24453` 曾分别作为待发出站 `34449、35236、24474` 的来源与目标，本轮分别由 `47731、47745、47749` 的批次消费。新出站来源、目标、批次复用均为 0，未见重复送达证据。
- 10 个批次在来源入站后约 12 秒创建。`47749` 的批次创建于 `07:39:21.321898+08`，早于来源 `47748` 约 7.435 秒。同范围 `47746` 的转人工跳过结果在批次创建后 157.896 毫秒出现，仅凭时序无法确定批次最初的触发者。
- `inbox_ingress.go:934–959` 领取批次后继续使用当前事件。`reply_message_batch.go:146–167` 可接续过租批次，或按创建时间及 hub 顺序选取待处理收据。`webhook_outbound.go:796–803,1046–1047` 关联出站并消费成员。建议保留原触发、实际目标与消费成员三者的关联，标记成员曾有出站的情况，按平台结果及 ACK 核销。
- 回复收据 consumed 16173、frozen 13、pending 16965。13 个运行批次均已过租，12 个超一小时未更新。上轮 7 条及本轮 11 条出站均 pending，本轮无匹配延迟行。全量 AI 出站 pending 10162、failed 38（均为重复审计）、send_failed 271、delivered 48、unknown 0。领取、推送尝试、平台号、有效已读、客户端 fetch 和 ACK 均为 0。
- 恢复任务 retry 从 3 降至 1，前 3 项同范围的恢复任务已标 delivered，未见对应送达凭据。全量 delivered 200（8 条更新）、exhausted 4。剩余 retry 与 `47749` 同范围，原因类别为 `in_flight`，已用 1/8 次，调度于 `07:41:43.258308+08`。07:00 到期的 639 条及全量勿扰、重试 unknown 数量未变。

### 线索、画像与重复超龄

- 线索收据新增 14 条，9 pending、4 consumed、1 frozen。`4541` 消费 `47277、47278、47724`，`4542` 消费 `47650、47652、47735`，`4543` 消费 `12295、15563、47739`，`4544` 消费 `46387、47070、47746`。共 8 条旧收据、4 条新收据。仅 `4543` 为 10 分，其余 0 分，均为非线索，证据完整且未降级。`47750` 与 `46166、46459` 同周期，租约于 `07:40:08.831694+08` 到期，下次调度为 `07:45:08.831695+08`。
- 无收据的 `47734` 发送及事件时间早于前序出站，符合补录过滤条件。`47729、47744` 两项时间均未提前，桥接通过，缺分析标记及分析账号。已查类型、方向、可见性、标识、历史、时间标记无异常。此前 8 条仍未补收据，待核查增至 10 条。
- 画像变更 7 行，均由 agent 67 完成，作用域匹配。`47729、47744` 均属于账号 11 下失败画像 `66` 的群，画像开关开启，两条入站均晚于退避截止 `07:21:05.646802+08`。以进度 `42079` 按入站时刻重算同群增量分别为 6、8 条，快照时已分别等待约 267、102 秒。运行时间仍为 `07:16:05.646802+08`，错误类别仍为未提取到 JSON。该群此前 `47550` 也缺线索收据。画像 `23` 退避后无新入站。
- `customer_profile.go:302–313,346–410` 涉及消息过滤、入队容量、锁、账号开关、退避和增量计数。结合 `lead_mining.go:271–280` 与 `inbox_ingress_persist.go:372–405`，现有证据无法确定具体退出分支。建议为过滤、入队、竞争和退避分别记录脱敏原因，按作用域限次检查未处理的增量。
- 线索 consumed 13629、frozen 107、pending 16854，去重一致。137 个 scope 中活跃 31 个占 16703，非活跃 106 个占 151，单个最大 8590。41 个运行周期中 40 个过租，14 个到调度时间。新增 4 个超龄失败至 1771，6.635–58.519 毫秒内同成员重建，10 个旧成员均冻结于运行周期。
- 按同一 scope 和相同有序成员回查，四组本次失败前已分别超龄 10、19、21、61 次，最早记录为 `2026-12-11 15:23:46.478675+08`。`lead_analysis_cycle.go:27,167–238` 按单个周期计算一小时上限，重建后重新计时。建议跨周期累计同组超龄次数，逐步延长重试间隔，达到上限时转待核查。
- 配置较上轮无变化。新增收据缺 scope、跨租户 trace、出站和到期记录错配均为 0。通知发件箱及投递各 96，全部成功，无增量、孤立或错租投递。

### 下一轮游标

```text
message_hub: id=47751, created_at=2026-12-14 07:40:19.478121+08, updated_at=2026-12-14 07:40:19.490809+08
message_trace: id=276389, created_at=2026-12-14 07:40:19.680616+08
reply_message_receipts: hub_id=47750, created_at=2026-12-14 07:39:57.524392+08
lead_analysis_receipts: hub_id=47750, created_at=2026-12-14 07:39:57.497976+08
customer_profile_runs: id=365, updated_at=2026-12-14 07:40:02.0907+08, last_run_at=2026-12-14 07:40:02.090582+08, last_message_id=47750
lead_mining_judgements: id=4544, created_at=2026-12-14 07:39:09.346858+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 十九续轮

窗口 `(2026-12-14 07:40:34.239632+08, 2026-12-14 07:43:26.851118+08]`。新增群入站 3、群 AI 出站 3，消息键各自唯一，无旧 hub 更新、迟到或重复入站。33 条 trace 各有独立 ID。每条新入站均完成一次 ingest、inbox_sync、触发、派发、结果及出站入队。另有 2 次占位跳过，未匹配到 hub。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47752 | 47753 | 47753 | 28796 | P | P | — | 20/4 |
| 47754 | 47755 | 47755 | 45283 | P | P | — | 365/2 |
| 47756 | 47757 | 47757 | 25906 | P | P | — | 5/3 |

### 旧批次接续与送达核对

- 三条新入站的回复收据均 pending。三个完成批次各消费一条同作用域、不同群成员的旧收据。`47753、47755` 的批次分别晚于来源 12.114 秒、12.034 秒创建。`47755` 消费的 `45283` 曾同时作为 `45295` 的来源和目标，未见该历史出站已送达。`47757` 的批次则比来源和目标 `47756` 早 26099.343253 秒创建，约 7 小时 15 分钟，本轮消费旧成员 `25906`。未发现新出站复用来源、目标或批次，现有记录无法证明重复发送或漏发。
- 回复收据 consumed 增至 16176，frozen 从 13 降至 12，pending 增至 16966。运行批次从 13 降至 12，均过租，11 个超一小时未更新。建议对接续批次保存原始触发与本次领取时间，区分历史收据结清和当前入站处理进度。
- 上轮 11 条及本轮 3 条出站均 pending，本轮无匹配延迟行。全量 AI 出站 pending 10165、failed 38（均为重复审计）、send_failed 271、delivered 48、unknown 0。领取、推送尝试、有效已读、平台号、客户端 fetch 和 ACK 均为 0。07:00 队列仍为 superseded 586、unknown 52、failed 1，按正常送达判据匹配均为 0。勿扰和重试 unknown 分别为 1151、70。
- `47749` 同范围的恢复任务于 `07:42:03.279383+08` 更新为 delivered，出站仍 pending。恢复任务 delivered 200（3 条更新）、exhausted 4、retry 1。当前 retry 与 `47751、47755` 同范围，原因为 `in_flight`，已用 1/8 次，调度于 `07:43:43.262311+08`，截止时尚未到期。

### 线索、画像与隔离

- 三条新线索收据均 pending，无新增判定。上轮 17 条入站的收据分布未变。`47750` 仍在原三成员周期中冻结，尚未到调度时间。上轮 10 条资格待核记录仍无收据。线索 consumed 13629、frozen 107、pending 16857，去重一致。138 个 scope 中活跃 32 个占 16706，非活跃 106 个占 151，单个最大 8590。
- 41 个运行周期均过租，18 个到调度时间。新增 3 个超龄失败至 1774，三组有序成员此前已分别超龄 12、30、37 次。本轮 16.165–60.502 毫秒内原组重建，9 个旧成员均冻结于运行周期，与上轮 10 个无重叠。上轮 4 个后继周期仍在运行。
- 三条新画像均由 agent 67 完成，账号依次为 `11、11、10`，作用域一致。失败画像 `23、66` 同范围本轮无新增入站。`66` 的进度仍为 `42079`，上轮退避后两条入站已分别等待约 440、275 秒，未见运行时间推进。
- 三个 agent `59、63、67` 均启用被动模式，版本 `3、0、1`。账号 `10、11` 三项开关均开启，群配置 `1、3、50`，私聊配置 `1、2、20`，全局线索最低分 45。绑定与阈值均无变化。通知发件箱及投递各 96，全部成功，无新增、孤立或错租投递。收据缺 scope、跨租户 trace、出站及到期记录错配均为 0。

### 下一轮游标

稳定截止 `2026-12-14 07:43:26.851118+08`。按 ID 和时间并行推进，画像按 `(updated_at,id)`，另查旧行更新。优先回查 `47751、47755` 同范围恢复任务、`47750` 到期后的周期状态、画像 `66` 的进度，以及 `47757` 的出站回执与 `47756` 的回复收据。

```text
message_hub: id=47757, created_at=2026-12-14 07:43:10.236961+08, updated_at=2026-12-14 07:43:10.247852+08
message_trace: id=276422, created_at=2026-12-14 07:43:10.379751+08
reply_message_receipts: hub_id=47756, created_at=2026-12-14 07:42:49.771353+08
lead_analysis_receipts: hub_id=47756, created_at=2026-12-14 07:42:49.77424+08
customer_profile_runs: id=5, updated_at=2026-12-14 07:42:53.86344+08, last_run_at=2026-12-14 07:42:53.863187+08, last_message_id=47756
lead_mining_judgements: id=4544, created_at=2026-12-14 07:39:09.346858+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 二十续轮

窗口 `(2026-12-14 07:43:26.851118+08, 2026-12-14 07:49:19.278178+08]`。第二十至二十二轮分别在 `user_db` 核验 `REPEATABLE READ READ ONLY`、`transaction_read_only=on`、8 秒语句超时和东八区，均以 `ROLLBACK` 结束。补查按各轮截止限定关联，状态以各轮主快照为准。相关代码对照部署基准 `5e883c73b`。表中 `P` 为 pending，`C` 为 consumed，`—` 表示未直接关联。消费列按来源出站列出批次实际消费的入站编号，画像列仅按运行末条列出画像编号和条数。

新增 19 条群入站、11 条群 AI 出站和 187 条不同 trace。无迟到、重复入站或旧 hub 更新。每条入站各有一次 ingest 和 inbox_sync。触发、派发各 13 次，结果、入队各成功 11 次，`47773、47781` 转人工跳过。另有 21 次触发跳过，其中 14 次占位未匹配 hub，6 次前序为出站，`47758` 标为未达回复阈值。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47758 | — | — | — | P | P | — | — |
| 47759 | 47762 | — | 17374 | P | P | — | — |
| 47760 | — | 47762 | — | P | P | — | — |
| 47763 | — | — | — | P | — | — | — |
| 47764 | — | — | — | P | — | — | — |
| 47765 | — | — | — | P | — | — | — |
| 47766 | — | — | — | P | — | — | — |
| 47767 | — | — | — | P | — | — | — |
| 47768 | — | — | — | P | — | — | — |
| 47769 | 47772 | — | 17377 | P | P | — | — |
| 47770 | 47774 | 47774 | 46166 | P | P | — | — |
| 47771 | — | 47772 | — | P | P | — | — |
| 47773 | — | — | — | P | P | — | — |
| 47776 | 47777 | 47777 | 46459 | P | P | — | — |
| 47778 | 47780 | 47780 | 17379 | P | P | — | — |
| 47779 | 47782 | 47782 | 17383 | P | P | — | — |
| 47781 | — | — | — | P | P | — | 365/2 |
| 47784 | 47785 | 47785 | 17385 | P | P | — | — |
| 47786 | 47787 | 47787 | 17386 | P | P | — | 1/2 |

### 三条出站缺少直接入站关联

- `47761、47775、47783` 分别消费 `45612、17378、47750`。三条的来源编号均符合 UUID 格式，租户内无对应 hub，缺目标和原序号。与三次未关联入站的触发一一对应，各有一次同范围触发、派发、成功结果和入队，来源均无 ingest 或 inbox_sync。
- 按批次创建前同范围最近的非事件入站排序，候选分别为 `47758、47773、47781`，发送者均与出站接收者一致。后两条自身记录为转人工，现有证据无法认定绕过转人工。`service/ai_reply_recovery.go:279–305`、`service/inbox_ingress.go:1209–1280,1355–1366` 的恢复、补触发和合并均可产生新事件编号。建议保留触发类型和原入站编号，独立复核转人工状态。
- 群回复阈值为 1。`47758` 在 `07:43:51.542673+08` 已登记收据，跳过发生于 `07:44:03.780659+08`。`47761` 的同范围批次提前 222.737 毫秒创建，至 `07:44:17.521026+08` 完成。`repository/reply_message_batch.go:146–171` 在活动批次占用时也可返回空，`service/inbox_ingress.go:934–941` 将空批次统一记为未达阈值。建议区分占用和收据数量不足。
- 其余 8 个批次均在来源后约 12 秒创建。`47762` 的来源和目标是同一成员，`47772` 涉及两名成员。8 个消费成员均与本次来源、目标的发送者不同。11 批均完成，各消费一条同作用域旧收据，来源、目标和批次均未复用，无匹配延迟行。
- `47774、47777、47783` 分别消费 `46166、46459、47750` 的回复收据，三条线索收据仍在同一周期冻结。旧出站 `46184、46465、47751` 均 pending。另有 `45612` 曾作为 `45617` 的来源和目标，`17378、17379` 曾是 `17390` 的来源和目标，本轮分别由 `47775、47780` 消费。两条旧出站也仍 pending。

### 送达、线索与画像

- 上轮三条入站的两类收据和出站 `47757` 仍 pending，旧成员 `25906` 已消费。全量回复收据 consumed 16187、frozen 12、pending 16974。12 个运行批次均过租，11 个超一小时未更新。新出站全 pending，全量 pending 10176、failed 38（均为重复审计）、send_failed 271、delivered 48、unknown 0。领取、推送尝试、平台号、有效已读、客户端 fetch 和 ACK 均为 0，无重复送达或漏发实证。
- 恢复任务 delivered 199、exhausted 4、retry 2。与 `47751、47755` 同范围的一项为 `started`，已用 1/8 次，调度于 `07:50:23.2573+08`，本轮同范围新增 4 条出站。另一个范围有 7 条新出站，任务为 `in_flight`，已用 3/8 次，截止时距调度已过 12.785 秒。勿扰及重试 unknown 分别为 1151、70，无新增。07:00 到期的 639 条仍为 superseded 586、unknown 52、failed 1，均无送达凭据。
- 13 条新线索收据均 pending，分属两个有运行周期的作用域，合计积压 8604 条。`47763–47768` 桥接通过，发送及事件时间均早于前序出站，符合补录过滤条件。原有 10 条资格待核项仍无收据。判定 `4545` 消费 `13229、13230、13234`，10 分，证据完整且未降级，未形成线索。
- `47750` 所在周期于 `07:45:20.134704+08` 更新，租约截至 `07:45:20.134577+08`，调度由 `07:45:08.831695+08` 改为 `07:50:20.134577+08`。成员按字符串存储，逐个核对仍是原三条。`service/lead_analysis_cycle.go:19–23,128–150` 的默认退避为 5 分钟，`repository/lead_analysis_cycle.go:466–474` 释放时仅更新租约和调度时间。间隔吻合，具体退出原因未留存，建议记录释放原因和连续退避次数。
- 线索 consumed 13632、frozen 107、pending 16867。138 个作用域中活跃 32 个占 16716，非活跃 106 个占 151，单个最大 8599。41 个运行周期均过租，9 个到调度时间。新增 3 个超龄失败至 1777，原组此前分别超龄 8、25、58 次，6.528–68.505 毫秒内原组重建，8 个旧成员仍冻结，与上轮无重叠。
- 画像 `365、1` 均由 agent 67 完成，作用域匹配。失败画像 `23、66` 同范围无新增入站。`66` 仍停在 `42079`，退避后的 `47729、47744` 已等约 792、627 秒。三个 agent `59、63、67` 均启用被动模式，版本 `3、0、1`。账号 `10、11` 三项开关全开，群阈值 `1、3、50`，私聊 `1、2、20`，全局线索最低分 45。绑定和配置与上轮一致。通知发件箱及投递各 96，全部成功，无增量、孤立或错租。新增入站的回复收据缺失、作用域不符、跨租户收据、trace、出站及到期记录错配均为 0。

### 下一轮游标

```text
message_hub: id=47787, created_at=2026-12-14 07:49:17.322334+08, updated_at=2026-12-14 07:49:17.331434+08
message_trace: id=276609, created_at=2026-12-14 07:49:17.580498+08
reply_message_receipts: hub_id=47786, created_at=2026-12-14 07:48:52.438483+08
lead_analysis_receipts: hub_id=47786, created_at=2026-12-14 07:48:52.456111+08
customer_profile_runs: id=1, updated_at=2026-12-14 07:48:57.623511+08, last_run_at=2026-12-14 07:48:57.623348+08, last_message_id=47786
lead_mining_judgements: id=4545, created_at=2026-12-14 07:45:01.419329+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 二十一续轮

窗口 `(2026-12-14 07:49:19.278178+08, 2026-12-14 07:54:55.562603+08]`。新增 7 条群入站、5 条群 AI 出站、88 条不同 trace，无迟到、重复入站或旧 hub 更新。每条入站各有一次 ingest 和 inbox_sync。触发成功 6 次，派发、结果和入队各成功 5 次。另有 14 次占位跳过均无对应 hub。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47788 | 47790 | 47790 | 23203 | P | — | — | — |
| 47789 | 47792 | — | 47754 | P | P | — | — |
| 47791 | — | 47792 | — | P | P | — | 365/1 |
| 47793 | 47794 | 47794 | 23205 | P | C | 4546 | 35/7 |
| 47795 | 47796 | 47796 | 44579 | P | P | — | 209/2 |
| 47797 | 47799 | 47799 | 17389 | P | P | — | 1/2 |
| 47798 | — | — | — | P | P | — | 200/2 |

### 恢复任务重开时更新时间未推进

- 全量恢复任务 pending 2、delivered 199、exhausted 4、retry 0。两个 pending 均为 0/8 次，只有一个 `updated_at` 落在本轮。按同范围入站和调度时间核对，任务 `1、33` 的调度分别晚于 `47797、47798` 创建 14.175278、14.018363 秒。截止时已分别到期 9.162、5.730 秒，均在 20 秒轮询间隔内。
- 任务 `1` 与上轮 7 条出站和本轮 `47799` 同范围，上轮为 retry 3/8。本轮调度于 `07:54:46.400437+08`，更新时间为 `07:49:23.26073+08`。任务 `33` 同范围本轮只有 `47798`，无出站，调度于 `07:54:49.832548+08`，更新时间仍为 `00:02:43.293435+08`。上轮无 pending，两条 retry 均在其他范围。只按更新时间取增量会遗漏 `33`。
- `repository/ai_reply_recovery.go:73–129` 的冲突更新分支将终态恢复为 pending，清零次数、增加 revision 并更新调度时间，赋值列表未包含 `updated_at`。建议在同一次冲突更新中显式赋值该时间，以租户、内部行号和 revision 比对，另查非终态及上轮活跃行。
- 上轮 `started` 所在范围的任务于 `07:52:43.210216+08` 标为 delivered，已用 3/8 次。该范围的 `47751、47755、47761、47774、47777、47783、47792` 仍 pending。另两条本轮更新为 delivered 的任务，同范围 `47790、47794、47796` 也仍 pending。上述关联只到作用域。

### 回复、线索与画像

- `47798` 同范围新批次创建于 `07:54:47.845311+08`，冻结旧成员 `32738`。`47798` 在 35.057 毫秒后触发，截止已过 7.682 秒，尚无派发。其余 5 个批次完成，各消费一条同作用域旧收据。`47792` 的来源、目标、消费成员均为同一发送者。其余四条的来源和目标相同，与消费成员的发送者不同。`47754、44579、17389` 曾分别为 `47755、44590、17400` 的来源和目标，均未见已送达。来源、目标、批次无复用，无匹配延迟行。
- 新 7 条和上轮 19 条回复收据均 pending。全量 consumed 16192、frozen 13、pending 16975。13 个运行批次中 12 个过租，11 个超一小时未更新。AI 出站 pending 增至 10181，其余状态、勿扰及重试 unknown 和 07:00 队列与上轮一致。领取、推送尝试、平台号、有效已读、客户端 fetch 和 ACK 均为 0，未证实重复送达或漏发。
- 线索收据新增 6 条，5 pending、1 consumed。账号 11 的 `47788` 有出站 `47790`，桥接通过但无分析资格标记、分析账号和线索收据。发送及事件时间均未早于前序出站，类型、方向、可见性、身份及时间范围检查正常。原 10 条未补，待核增至 11 条。`service/bridge_lead_eligibility.go:10–24` 后仍有 `service/inbox_ingress_persist.go:198,259–276,372–405` 和 `service/lead_mining.go:271–280` 的独立过滤，具体分支未确定，建议留存脱敏过滤原因。
- 判定 `4546` 消费 `47736、47737、47793`，0 分。`4547` 消费 `22152、22164、22234`，10 分。两项证据完整且未降级，均未形成线索。`47750` 原三成员周期于 `07:50:29.922619+08` 更新，租约截至 `07:50:29.922444+08`，调度再延 300 秒至 `07:55:29.922444+08`。`47789、47791` 在同范围排队，未加入该周期。`47797` 所在范围的周期调度于 `07:59:17.406525+08`，`47795、47798` 所在范围均无运行周期。
- 线索 consumed 13638、frozen 107、pending 16867。137 个作用域中活跃 32 个占 16716，非活跃 105 个占 151，单个最大 8600。41 个运行周期均过租，20 个到调度时间。新增 2 个超龄失败至 1779，原组此前分别超龄 19、20 次，6.251、61.044 毫秒后重建，5 个旧成员仍冻结，与上轮无重叠。
- 5 条画像变更均由 agent 67 完成，作用域匹配。`47788、47789` 同范围的画像 `35、365` 已推进，无法仅凭末条确认这两条是否参与。失败画像 `23、66` 同范围无新增入站，`66` 仍停在 `42079`，退避后两条已等约 1128、964 秒。三个 agent、账号开关、阈值和绑定逐项未变。通知发件箱和投递各 96，均成功，无新增、孤立或错租。新增回复收据缺失、作用域不符及跨租户关联异常均为 0。

### 下一轮游标

```text
message_hub: id=47799, created_at=2026-12-14 07:54:51.595644+08, updated_at=2026-12-14 07:54:51.600946+08
message_trace: id=276697, created_at=2026-12-14 07:54:51.779701+08
reply_message_receipts: hub_id=47798, created_at=2026-12-14 07:54:35.827815+08
lead_analysis_receipts: hub_id=47798, created_at=2026-12-14 07:54:35.836112+08
customer_profile_runs: id=1, updated_at=2026-12-14 07:54:41.925814+08, last_run_at=2026-12-14 07:54:41.925638+08, last_message_id=47797
lead_mining_judgements: id=4547, created_at=2026-12-14 07:53:01.063053+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

## 二十二续轮

窗口 `(2026-12-14 07:54:55.562603+08, 2026-12-14 07:58:34.140444+08]`。新增 9 条群入站、3 条群 AI 出站和 41 条不同 trace，无迟到、重复入站或旧 hub 更新。每条入站各有一次 ingest 和 inbox_sync。`47801、47803、47809` 触发成功，派发、结果、入队各成功 3 次，含上轮触发的 `47798`。9 次占位跳过无对应 hub，`47805、47806` 因前序出站跳过。其余触发和出站均能关联入站。

| 入站 | 来源出站 | 目标出站 | 消费 | 回复 | 线索 | 判定 | 画像 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 47801 | 47804 | — | 17393 | P | P | — | — |
| 47802 | — | 47804 | — | P | P | — | — |
| 47803 | 47808 | — | 17394 | P | P | — | — |
| 47805 | — | — | — | P | — | — | — |
| 47806 | — | — | — | P | — | — | 1/4 |
| 47807 | — | 47808 | — | P | P | — | — |
| 47809 | — | — | — | P | P | — | 35/2 |
| 47810 | — | — | — | P | — | — | — |
| 47811 | — | — | — | P | P | — | 29/2 |

### 两条待处理任务全部更换，按更新时间均会漏查

按内部行号和 revision 核对租户内 205 条恢复任务。状态总数与上轮相同，pending 2、delivered 199、exhausted 4、retry 0。上轮两个 pending 均结束，本轮两个 pending 的 `updated_at` 均早于窗口起点。

| 任务 | revision | 状态 | 已用次数 | 更新时间（+08） | 同范围证据 |
| --- | --- | --- | --- | --- | --- |
| `1` | 7008 | delivered | 1/8 | 07:55:43.278029 | 47799、47804、47808 均 pending |
| `33` | 30 | delivered | 1/8 | 07:55:03.367814 | 47800 仍 pending |
| `42` | 1157 | pending | 0/8 | 07:51:43.211282 | 入站 47809、47810，调度 07:58:31.556795 |
| `75` | 201 | pending | 0/8 | 02:39:43.292322 | 入站 47811，调度 07:58:41.656621 |

- `42` 保留了上轮同范围 `47790、47794` 对应恢复任务标为 delivered 时的更新时间。`42、75` 的调度分别晚于 `47809、47811` 创建 14.038227、14.020744 秒。两范围本轮均无新出站，截止时 `42` 到期 2.584 秒，`75` 尚未到期。连续两轮复现冲突重开时的更新时间缺口。修复前逐轮全查非终态并回查上轮活跃行，按 `(tenant_id,id,revision)` 比对状态和调度。
- `1` 的更新时间介于 `47804、47808` 创建时间之间。`service/ai_reply_recovery.go:168–207,227–236` 在同会话已有排队出站等条件下可将任务标为 delivered。现有证据仅能关联范围，无法指定哪条出站使任务结束。

### 跨窗回复和送达核对

- `47798` 于 `07:54:56.301447+08` 生成 `47800`，比上轮截止晚约 739 毫秒，来源和目标均为 `47798`。批次于 `07:54:56.321095+08` 完成，消费同一发送者的 `32738`，该成员曾为 `32747` 的来源和目标，未见历史送达。`47798` 两类收据仍 pending。`47804、47808` 各自的来源和目标为同一发送者，分别消费其他成员的 `17393、17394`。三批均完成且作用域一致，来源、目标、批次无复用，无匹配延迟行。
- `47809` 在 `07:58:29.880361+08` 触发，截止已过 4.260 秒，尚无派发。与 `47809、47810` 同范围的新运行批次创建于 `07:58:29.589697+08`，冻结旧成员 `23206`，租约至 `08:02:29.588911+08`。`47810、47811` 仅见 ingest 和 inbox_sync，后者入站仅 6.505 秒，暂不能判定漏发。
- 新 9 条及上轮 7 条回复收据均 pending。全量 consumed 16195、frozen 13、pending 16981。13 个运行批次中 12 个过租，11 个超一小时未更新。AI 出站 pending 10184（新增 3）、failed 38（均为重复审计）、send_failed 271、delivered 48、unknown 0。领取、推送尝试、平台号、有效已读、客户端 fetch 和 ACK 均为 0，未证实重复送达。勿扰和重试 unknown 仍为 1151、70。07:00 到期队列仍为 superseded 586、unknown 52、failed 1，未见新增送达证据。

### 线索资格和画像进度

- 6 条新线索收据均 pending。`47805、47806` 发送及事件时间均早于前序出站，符合补录过滤。账号 11 的 `47810` 与 `47809` 同范围，桥接通过，前序为入站，两项时间均未提前。类型、方向、可见性、身份和时间范围检查正常，缺分析资格标记、分析账号及线索收据。含 `47788` 在内的原 11 条未补，待核增至 12 条。判定 `4548` 仅消费旧成员 `13242、13243、13248`，10 分，证据完整且未降级，未形成线索。
- `47801、47802、47803、47807` 与 `47797` 同范围，未加入当前周期，下次调度 `07:59:17.406525+08`。`47809、47811` 所在范围无运行周期。`47750` 原三成员仍冻结，周期于 `07:55:42.514277+08` 更新，租约截至 `07:55:42.514132+08`，下次调度 `08:00:42.514133+08`。连续三轮观察到租约截止与调度相差约 300 秒。
- 线索 consumed 13641、frozen 107、pending 16870。138 个作用域中活跃 32 个占 16717，非活跃 106 个占 153，单个最大 8604。41 个运行周期均过租，13 个到调度时间。新增 4 个超龄失败至 1783，原组此前分别超龄 8、10、16、44 次，5.588–79.976 毫秒内原组重建，10 个旧成员仍冻结，与上轮无重叠。
- 3 条变更画像均由 agent 67 完成，作用域匹配。画像 `1、35` 分别于 `07:55:54.449481+08、07:58:27.151254+08` 运行完成，末条为 `47806、47809`。同群的 `47807、47810` 已分别于 `07:55:47.906782+08、07:58:22.621081+08` 创建。`service/customer_profile.go:346–410,466–467` 存在锁竞争退出路径，进度写入触发入站编号。仅凭末条无法确认这两条是否参与。建议记录实际处理上界及锁竞争结果，回查进度是否越过两条入站。
- 失败画像 `23、66` 同范围无新增入站，`66` 进度仍为 `42079`，退避后的 `47729、47744` 已等约 1347、1182 秒。三个 agent、账号开关、阈值、绑定与第二十轮逐项一致。通知发件箱及投递各 96，均成功，无新增、孤立或错租。未发现新增回复收据缺失、作用域错配、跨租户收据、trace、出站或到期记录错配。

### 下一轮游标

稳定截止 `2026-12-14 07:58:34.140444+08`。沿 ID 与时间并行取增量，另查旧行变更。画像用 `(updated_at,id)`。恢复任务回查 `42/1157、75/201` 及全量非终态，复核 `1/7008、33/30` 有无重开。跟进 `47809–47811` 的派发、`47810` 的线索资格、画像 `1、35` 的进度和 `47750` 所在周期。

```text
message_hub: id=47811, created_at/updated_at=2026-12-14 07:58:27.635877+08
message_trace: id=276738, created_at=2026-12-14 07:58:29.880361+08
reply_message_receipts: hub_id=47811, created_at=2026-12-14 07:58:27.64815+08
lead_analysis_receipts: hub_id=47811, created_at=2026-12-14 07:58:27.648746+08
customer_profile_runs: id=29, updated_at=2026-12-14 07:58:31.818458+08, last_run_at=2026-12-14 07:58:31.818327+08, last_message_id=47811
lead_mining_judgements: id=4548, created_at=2026-12-14 07:56:10.772843+08
lead_notify_outbox: id=96, updated_at=2026-12-13 23:12:08.306381+08
lead_notify_deliveries: id=96, created_at=2026-12-13 23:12:08.305277+08
```

# 2026-12-02 生产消息旅程观察与发布验收

本轮正常链 A 已于 2026-12-02 12:10:20+08:00 成功完成。运行核验截止 12:10:30；部署后自然消息采样截止 12:13:26。下文区分本次发布结果、部署后真实覆盖与 08:52:55 以前的历史观察。

## 当前发布结果与证据边界

- 部署精确候选为 `fd7a8989f91e81015699dfaf42af8aaf9da4cfdd`。隔离副本在执行前后均干净，候选已通过正常凭证钩子推送并核对双远端；没有将共享工作区的未提交账号策略功能带入候选。
- 该精确候选的完整 `make audit`、`make lint`、`make vet`、`go build ./...` 于 11:16:00–11:17:26 依次通过。正常 `./deploy/deploy-api.sh` 于 11:21:11–12:10:20 执行，未带 `--skip-tests`、`--force` 或其他参数，退出码为 0。
- 部署内执行仓库既有 `make test-go`：真实 PostgreSQL 认证预检后，运行 `go test ./... -count=1 -p 1 -timeout 1800s`。完整日志有 166 条成功记录，包含认证预检与随后全量测试中的重复包，共 165 个不同的通过包；失败或 panic 标记为 0。不能把成功记录条数写成 166 个不同包。
- 12:10:30 的独立运行核验共 13 项通过。运行进程内嵌 revision 与候选一致；宿主机文件、容器文件与运行进程映像的 SHA-256 均为 `2b8f6dbcc0a44b190c868b581ebb601cda52a652250357d208697bf5349127b2`。
- 新容器启动于 `2026-12-02T04:10:05.158381015Z`，即北京时间 12:10:05，镜像为 `sha256:24066ce828029126094d03c2774b8e3fae6d91a52ad1c93250c80f03544367de`，重启次数为 0；state 使用直接读数，`verify_note` 为空。
- 内网和公网分别核验 `/api/health`、`/health`、`/readyz`，共六次 HTTP 200，业务状态符合预期；数据库、迁移、Redis 正常，embedding 与 inference 均为 up，默认口令探针通过。发布前曾短暂观察到的 embedding 异常保留为历史情况，不能覆盖本次读数。
- 新回滚点为 `mtk-user-server:rollback-20261202-112111` 和 `user-server.bak-20261202-112111`。回滚镜像仍为发布前 `sha256:e2cf95e679cd2e63967527fe1d5fe9217ae541401df045942df633e40e2494a5`，回滚二进制 SHA-256 为 `60331dcb4d83a7a19fbbdd1f8b2e2b2efef44620a1651fafe7d3fd90cb6ab7a6`。名称时间取自执行器启动时刻，不等于实际容器切换时间。
- 生产只读核验确认 `lead_mining_hits.complete DEFAULT false` 已生效；按发布前固定 ID 与租户逐条比较的 5,000 条历史记录均存在，complete 与 degraded 均未变化。没有用批量改写旧记录消除历史问题。
- 10:44:31–11:02:42 的首轮正常部署在本地测试阶段失败，候选为 `2bfe3ea9362207380477654c3383632c51fc027d`；service 包触及旧入口的默认十分钟预算，尚未上传或修改生产。入口修复统一复用 Makefile 的既定完整测试参数，没有增加其预算或削弱失败分类；三项执行器回归、七项分类器回归均通过。两轮结果分别保留，不将失败记录覆盖为成功。
- audit 的可选覆盖率、缺少本地服务的默认口令探针及五项跨仓端口对比警告，仍按实际跳过或警告记录；不能由整体退出 0 推断这些可选项已验证。生产默认口令探针另有本轮通过证据。graphify 刷新因本地 Python 缺少模块未完成，已单独记录。

生产采证始终使用只读 PostgreSQL 会话与语句超时。本轮没有模拟客户消息、启用自动回复绑定、手工改写历史证据或为制造验收而修改生产配置；正常发布中的迁移结果与只读取证分开记录。

## 部署后自然消息覆盖

自然窗口严格从新容器的实际启动时刻 12:10:05.158381 开始。12:10:30.892698 的首次只读采样返回 hub 0、trace 0、judgement 0，三项查询限额均未达到。约 25 秒的空窗口只能证明当时没有可供关联的样本，不能证明入库、线索、AI、出站或送达已通过。

12:13:26.751133 的扩展只读采样仍从同一实际启动时刻起算，返回 hub 16、trace 45、judgement 0，查询限额均未达到。16 条 hub 均纳入逐事件样本，观察如下：

| 分支 | 本轮直接证据 | 结论与限制 |
| --- | --- | --- |
| 接入与 Inbox 同步 | 16 条均为完整身份、入站、received；按完整消息身份关联的 ingest=ok、inbox_sync=ok 各 16 条 | 本窗口接入及 Inbox 同步已观察到成功 |
| 渠道与类型 | QQ 15 条、个人微信 1 条；全部为 SageX 群文本 | 没有非 SageX、私聊、媒体样本，不能外推这些分支 |
| 发生时间 | 15 条发生于启动后，1 条发生时间早于启动 | 早于启动的消息仅作为上线后入库记录，不算上线后新发生事件 |
| AI 跳过 | 聚合为 13 条 skipped trace；11 条消息具有精确关联的 `sagex_notification` 跳过证据 | 这 11 条为预期跳过；不能把同轮 trace 外推为每条消息的决策 |
| AI 决策缺口 | hub 168271、168270、168264、168263、168261 没有精确关联的逐消息 AI 决策 | 未据此认定防抖或失败，缺少直接决策证据 |
| 线索与模型 | judgement 0，无 LLM 调用记录 | 本窗口没有线索命中或模型判定正向证据 |
| 出站与送达 | 出站 0、精确 ACK 0 | AI 回复、出站和精确 ACK 正向闭环未覆盖；历史 ACK 不计入 |

该窗口未观察到精确消息关联的 failed/error 节点；这不补足缺失的决策证据。账号 10（个人微信）、11（QQ）均启用且绑定线索智能体，均未绑定自动回复智能体。本轮保持这些绑定状态，不为取得正向回复样本而启用回复。

采样限定 hub 5,000、trace 20,000、judgement 5,000，事件样本取最新 100 条、最新 50 条私聊入站及最新 50 条出站的并集；发生时间、入库时间、回填历史与未知方向分别标记。本次 16 条样本覆盖该有界窗口全部 hub，不能外推到其他窗口或全部历史。

精确 ACK 必须来自规范出站，按租户、渠道、账号、会话及消息完整身份关联 `delivered_ack`，要求 status=ok、`transition_applied=true`、`legacy_batch=false`，且会话一致。两项标记必须是显式 JSON 布尔值；缺失、null 或字符串均不算成功。该采证判定已通过本地只读 PostgreSQL 九种输入与十五项边界检查，没有借用历史 ACK 充当本轮通过证据。

## 发布前状态（截至 08:52:55，历史）

本节及随后发布前画像、逐事件记录保留其原始时点。以下“尚未发布”和旧候选失败均为当时状态，不代表 12:10:20 之后的当前发布结果。

- 本轮尚未执行链 A，没有生产部署、生产 SQL 写入、客户消息发送或生产配置变更，也没有生成新的生产回滚点。
- 08:52:55 重新核验运行基线：二进制内嵌 revision 仍为 `3b8356683b272abadf25c3522c2c04ce70d8818c`，SHA-256 仍为 `60331dcb4d83a7a19fbbdd1f8b2e2b2efef44620a1651fafe7d3fd90cb6ab7a6`；容器运行中、未处于重启或 OOM 状态，内网与本机公网健康检查均通过，数据库、Redis、迁移及推理检查正常。
- 最近完成完整门禁的精确候选是 `38dbe0e98e18c8b369df2fbc38d6b20ebf233b42`；工作副本执行前后均干净。`make vet` 通过，`make lint`、`make audit`、`make test-go` 未通过。
- 最新本轮修复提交 `b582ddcd3270f8c9c5970ad9537d74e251056139` 已确认同步两个远端，但尚无该提交的完整门禁全绿证据。局部验证不能替代完整发布门。
- 随后的报告提交 `9b58808b14772e579711ee17e5c31e3cb83fbdba` 已同步两个远端。08:51–08:52 的干净副本检查确认该精确提交仍有三项 lint 问题和四项静态检查失败，执行前后副本均干净。
- 主工作区存在其他会话在途修改。本轮只定向提交自身修改，不将并行工作打包成候选。

生产采证使用 PostgreSQL 只读会话，设置语句超时；保存状态、内部记录 ID、类型、数量、时间、长度和摘要，不保存客户原文、外部身份原值或凭证。摘要只用于同一证据集内关联，不构成匿名性保证。

## message_hub 的 45 字段画像

画像采集于 07:31:46+08:00，覆盖有界样本 5,000 行；表间采样另有限额，不能当作全表统计。下表统计的是落库形态，不能单凭非空证明字段语义正确。

| 字段 | 样本观察 | 核验结论或限制 |
| --- | --- | --- |
| id | 5,000 行均存在 | 内部关联键已观察，不等于端到端幂等验证 |
| tenant_id | 无空值、无零值 | 样本无非法租户；跨租户拒绝仍需独立负向验证 |
| account_id | 无空串 | 已对定点样本关联规范账号，未外推至全部账号 |
| platform | 无空串 | 渠道字段存在，不能据此确认官方适配分支均覆盖 |
| conversation_id | 无空串 | 定点 trace 使用完整会话身份关联 |
| conversation_key | 19 个空串 | 记录为历史缺口，不补造聚合身份 |
| msg_id | 无空串 | 定点 trace 使用消息 ID 精确匹配 |
| direction | 无空串，样本非法方向为 0 | 不替代可信发送方判定及回声负向验证 |
| sender_id | 无空串 | 不保存原值；未知身份门禁仍独立存在 |
| sender_name | 488 个空串 | 展示字段并非可信身份依据 |
| sender_avatar | 4,982 个空串 | 未覆盖头像资源可用性 |
| receiver_id | 16 个空串 | 记录缺口，不推断这些消息可回复 |
| receiver_name | 全部为空串 | 未覆盖收件人名称展示 |
| content | 均为非空字符串 | 仅保存长度与摘要；非空可包含媒体占位 |
| msg_type | 无空串 | 已区分文本、媒体和方括号占位 |
| media_url | 全部为空串 | 未验证媒体下载、原始资源引用或展示成功 |
| occurred_at | 13 个空值 | 发生时间未知保持未知，不以入库时间代填 |
| created_at | 均存在 | 只表示数据库创建时间 |
| updated_at | 均存在 | 只表示数据库更新时间 |
| sent_at | 5,000 行均存在，包含入站 | 不能作为平台送达证据 |
| read_at | 全部为空值 | 未覆盖实际已读回执 |
| recalled_at | 全部为空值 | 未覆盖撤回成功分支 |
| recall_error | 全部为空串 | 没有撤回失败证据，不等于功能正常 |
| deleted_at | 全部为空值 | 本样本未覆盖删除分支 |
| is_group | 4,232 真、768 假 | 群聊与私聊须分别判定业务门禁 |
| group_id | 768 个空串 | 与私聊数量相同，但未逐行据此证明群身份一致 |
| is_ai_reply | 2 真、4,998 假 | 历史同步可能标记为真，不能单独计算 AI 发送成功 |
| ai_agent | 4,998 个空串 | 不能凭此确认绑定、决策或模型调用 |
| is_read | 3 真、4,997 假 | 与 read_at 不同，不构成平台已读证明 |
| status | 无空串 | 状态须与领取、错误码和 ACK 共同核验 |
| bridge_lead_eligible | 4,090 真、910 假 | 仍须通过群聊、类型、占位、规则和证据门禁 |
| client_seq | 19 空值、2 个零值 | 不补造未知序号；未以序号存在代替顺序验收 |
| reply_to_seq | 19 空值，其余均为零 | 未覆盖非零回复锚定 |
| seq_derived | 全部为假 | 未覆盖推导序号分支 |
| reply_to_event_id | 全部为空串 | 未覆盖事件级回复锚定 |
| trace_id | 16 个空串 | 定点关联仍需完整消息身份，不能只靠 trace ID |
| dedup_hash | 17 个空串 | 未凭存在性宣称重放幂等正常 |
| platform_msg_id | 全部为空串 | 未取得平台消息 ID 的端到端证明 |
| claimed_at | 1 个非空值 | 领取时间不代表送达 |
| push_attempts | 3 行非零 | 结合历史明细辨别成功与重试耗尽 |
| push_error | 1 行非空串 | 已定点核验 outbound_push_exhausted |
| audience_json | 均为数组 | 仅确认类型，未证明受众授权正确 |
| visibility | 无空串 | 未覆盖各可见范围的授权负向分支 |
| visibility_evidence | 均为对象 | 仅确认类型，不等于可见性证据完整 |
| extra | 均为存储字符串 | 已对定点样本解析安全元数据；不保存原始载荷 |

## 逐事件关联

07:48:15 的原始样本为最近群消息 30 条、私聊入站 30 条、历史 AI 标记出站 10 条。原查询对 hub、trace、judgement 有行数上限；08:04:23 对相同 70 个 hub ID 按租户、渠道、账号、会话、消息完整身份重新查询，不再限制候选 trace 和 judgement 行数。未发现该样本的 trace 租户或账号错挂。

| 样本 | 实际观察 | 验收限制 |
| --- | --- | --- |
| 30 条群消息 | ingest 与 inbox_sync 各 30 条成功；21 条精确 SageX 跳过决策 | 群消息被线索前置过滤，不能证明线索或自动回复成功 |
| 30 条私聊入站 | ingest 与 inbox_sync 各 30 条成功；28 条有精确跳过决策 | 4 条 text 中有 3 条方括号占位，只有 1 条未被线索输入过滤 |
| 11 条缺少独立决策的消息 | 均有同一完整账号会话身份、12 秒窗口内的先行消息及其 SageX 跳过决策 | 与首事件防抖实现吻合，但未持久化合并成员，属于有证据支持的推断，不是逐条完成证明 |

微信规范账号 10、QQ 规范账号 11 均未绑定自动回复智能体；它们的线索智能体 51、52 状态有效，账号规则 13、14 已启用。本轮没有修改这些绑定或配置。

## 线索判断与降级

消息 164572 关联判断 23388：意向分数 5、matched=false、is_clue=false、degraded=true、evidence_complete=false；三个检测命中包含 keyword、semantic 和 llm。

08:25:08 的定点证据显示，keyword 与 semantic 命中未降级；LLM 命中 1356219 降级，原因分类为超时，判断原因包含限流类别。附近两分钟内同租户模型路由有 12 条限流失败和 4 条回退成功，但 trace ID 为空，不能将这些路由日志与该判断建立因果关联。

检测失败源码明确返回 Complete=false，而生产命中存储为 true。真实 PostgreSQL RED 回归确认 GORM 的 default:true 将显式 false 改为 true，且会修改调用者模型。本轮修复 `b582ddcd3` 将模型默认值改为 false：

- 两项新增真实 PostgreSQL 回归通过，验证混合真假批次、返回模型和落库值、生成 ID、时间、租户隔离，以及旧默认值升级后保留既有 true 证据。
- model 501 项顶层、545 项含子测试通过；lead repository 15 项通过；lead service 113 项顶层、183 项含子测试通过。
- scoped lint、完整 build 和 vet、五层边界、GORM-only、裸 goroutine 门均通过。
- 未改写生产历史证据。Degraded 另有业务保护，不能从字段问题推断已经造成客户副作用。

## 历史规范出站与 ACK

以下均发生于 2026-12-01，只用于定位生产历史行为，不属于本轮上线验收。

| hub ID | 事实 | 结论 |
| --- | --- | --- |
| 160165 | 规范出站；20 次领取；状态 failed；错误码 outbound_push_exhausted；20 个精确 downlink_fetch；无 delivered_ack | 领取预算耗尽，未取得送达证明 |
| 160073 | 规范出站；1 次领取；精确 outbound_enqueue、downlink_fetch、delivered_ack；状态 delivered | 观察到历史完整后端交付记录，不含客户端视觉验收 |
| 159888 | 规范出站；1 次领取；精确 outbound_enqueue、downlink_fetch、delivered_ack；状态 delivered | 观察到历史完整后端交付记录，不含客户端视觉验收 |
| 其余 7 条 AI 标记出站 | 领取次数为零、无规范出站标记，元数据为 bridge 历史同步形态 | 历史工厂会将非系统出站标记为 AI，不计入实际自动回复发送成功数 |

三条规范出站的 receipt 数组没有可用条目；上表 ACK 依据完整身份精确关联的独立 trace 节点。sent_at、is_ai_reply、delivered 状态任一字段均不足以单独证明实际发送。

## 08:25 至 08:46 的自然流量复查

08:46:11 的只读查询选取固定起点 08:25:08 之后最新最多 200 条未删除消息，实际返回 87 条，全部带 SageX 标记：85 条群聊、2 条私聊入站；未发现核心身份缺失，没有规范出站。

| 私聊 hub ID | 入库与决策 | 线索结果 |
| --- | --- | --- |
| 165281 | QQ 账号 11；ingest、inbox_sync 成功；约 12 秒后 sagex_notification 跳过 | 判断 23389；分数 3；未匹配、非线索；降级且证据不完整 |
| 165352 | QQ 账号 11；ingest、inbox_sync 成功；约 12 秒后 sagex_notification 跳过 | 判断 23390；分数 0；未匹配、非线索；降级且证据不完整 |

两条均为非占位私聊文本，但账号 auto_reply_agent_id=0，SageX 门禁也明确跳过 AI。观察到判断入库，不等于线索判断质量或自动回复端到端验收通过。

## 发布前候选门禁失败与当时剩余覆盖（历史）

精确候选 38dbe0e98 的完整 Go 测试在 08:01:18–08:35:40 执行，33 项顶层失败，涉及 channelgw、controller、repository、service 四个包。该结果属于此精确候选，不外推为后续提交的结果。

- lint 六项中，本轮三项废弃日志助手已由 ac817ad54 清理并双推；bridge 回归 87 项顶层、143 项含子测试通过。剩余空分支及 WebSocket 清理由其他会话处理，尚不能算已提交成果。
- audit 首个阻断为 bridge.ingest_max_body_bytes 无读取点。后续 22 项诊断检查有 19 项通过，另外三项为固定请求体上限基线、两条 i18n 孤词和 b-phase 过期豁免；这些诊断不替代完整 make audit。
- QQ 可信发送方、WebEmbed 身份、测试配置前提、服务层 GORM 句柄等失败已有并行修改，仍需归属会话完成提交后，在新的干净精确候选上验证。
- 未覆盖新版本真实自动回复成功、完整线索正向副作用、跨租户生产负向、媒体下载和展示、客户端实际送达与已读、撤回、重放幂等、安装范围与回复锚定。

最新已提交候选 `9b58808b1` 的定点阻断检查如下；本次未重复运行完整测试，不能把这些检查当作完整门禁。

| 检查 | 实际结果 | 剩余问题 |
| --- | --- | --- |
| make lint | 退出 2 | chat_visitor 空分支；WebSocket 的 onConnectInflight、sendWithTimeout 未使用，共三项 |
| 参数读取点 | 退出 1 | bridge.ingest_max_body_bytes 没有读取点且未声明退休 |
| 可调常量登记 | 退出 1 | HTTPIngestMaxBodySize 未登记固定安全上限依据 |
| i18n 覆盖 | 退出 1 | 三条孤词，高于零基线；此前旧候选为两条，不能沿用旧数 |
| 电池清单身份 | 退出 1 | b-phase 豁免条目已无对应轮次目录 |

以上为 08:52:55 以前的候选失败和并行工作边界。本轮随后在隔离副本形成已提交候选，修复并通过了本文开头所列完整门禁与正常发布；未将共享工作区未提交改动直接打包，也未削弱门禁。

当时计划中的干净候选、双远端确认、完整门禁、正常链 A、运行版本及回滚点核验现已完成。剩余工作是以部署后的合格自然事件确认业务分支；没有合格事件的分支继续标为未覆盖，不模拟客户流量填补验收，不用旧 ACK 或跳过决策代替新版本正向闭环。

## 证据索引

仓外证据目录名称为 production-journey-20261202。关键文件：

- traffic-before.json：07:31 的 45 字段有界画像。
- event-correlation.json、event-gates-20261202-080422.json：70 条样本与完整身份复查。
- debounce-neighbors-20261202-080753.json：11 条消息的邻接窗口证据。
- canonical-receipts-20261202-081704.json：规范出站、重试耗尽和 ACK。
- lead-evidence-20261202-082507.json：检测命中、降级和模型路由关联限制。
- recent-natural-window-20261202-084610.json：新增自然流量有界窗口。
- candidate-20261202-080114/gates-result.json、failure-summary.json、audit-tail-diagnostics/results.json：精确候选门禁。
- committed-blocker-check-20261202-085124/results.json：9b58808b1 的最新已提交候选阻断检查。
- production-baseline-refresh-20261202-085255.json：生产二进制 revision、SHA、容器与双健康刷新。
- outbox-online-write-failure/、unused-bridge-log-helpers/、lead-hit-completeness/：各项 RED、GREEN、提交与双远端确认。

本轮隔离修复与成功部署证据另位于该目录下的 `release-repair-20261202-090743/`：

- `entrypoint-fix-commit.json`、`entrypoint-candidate-validation.json`、`entrypoint-candidate-dual-push.json`：精确候选、四项完整静态与构建门禁、双远端确认。
- `chain-a-normal-deployment-result.json`、`normal-deploy-failure-index.json`：保留的首轮失败及超时诊断；未修改生产。
- `deploy-entrypoint-regression-red.json`、`deploy-entrypoint-regression-green-verified.json`：部署入口 RED、GREEN 与原分类器回归。
- `entrypoint-normal-deployment-start.json`、`entrypoint-normal-deployment-result.json`、`entrypoint-normal-deployment.log`、`entrypoint-normal-full-go-tests.log`：成功的无参数正常部署及完整真实数据库 Go 测试。
- `entrypoint-postdeploy-runtime.json`、`entrypoint-postdeploy-runtime-lead-flags.json`：十三项独立线上核验、六个健康端点结果及固定 5,000 条历史标记比对。
- `entrypoint-postdeploy-natural-initial.json`：从实际新容器启动时间起算的首次自然流量空窗口，不能据此声明业务正向验收。
- `entrypoint-postdeploy-natural-closeout.json`、`entrypoint-postdeploy-natural-closeout.sql`、`entrypoint-natural-closeout-interpretation.json`：截至 12:13:26 的 16 条自然消息、45 条 trace、完整身份逐消息关联，以及已覆盖与未覆盖分支。
- `entrypoint-exact-ack-guard-checks.json`、`entrypoint-runtime-verifier-guard-checks.json`：本地只读 ACK 判定边界与部署前置条件负向验证。
- `entrypoint-automatic-followup-v2-result.json`：由原部署进程退出事件自动衔接的运行核验与采样执行结果；其中 passed 仅表示这些步骤成功执行，不等于自然消息到 ACK 已覆盖。

相关缺陷记录：[线索完整性评估](../../.specify/bugs/20261202-lead-hit-completeness/assessment.md)、[修复](../../.specify/bugs/20261202-lead-hit-completeness/fix.md)、[验证](../../.specify/bugs/20261202-lead-hit-completeness/test.md)、[部署入口修复](../../.specify/bugs/20261202-release-gates/deployment-entrypoint-fix.md)。本轮实际发布结果同步登记于[生产台账](PROD_TOPOLOGY_CHANGES.md)。

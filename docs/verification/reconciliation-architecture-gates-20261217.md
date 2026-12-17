# 2026-12-17 组合候选架构门禁与失败分类修复

## 范围与归属

基线为 `40b8d5536059a9b5672de77a6ecaead24771dfbb`；本子任务分支为 `fix/reconciliation-architecture-gates-20261217`，工作树为 `/Users/xiaofang/worktrees/hivemtk-reconciliation-architecture-gates-20261217`。主会话独占组合候选、重型 Go 单槽、集成与发布。本子任务仅修改门禁问题涉及的报表边界、文件命名、入站装配、失败分类与两处协程入口，不操作主工作树、master、数据库、外发消息、历史重放或监测配置，不读取 secret 或完整 env。

逐文件阅读全文后才修改；不修改门禁脚本、基线或豁免。`service/profile_batch.go`、`service/profile_tag_evidence.go` 的主体进度工厂调用涉及画像任务所有权，本子任务保留原 API，具体原子替换建议见下文。

## 原始证据

以下命令在基线实际执行：

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `python3 scripts/check-layer-boundary.py` | 1 | 扫描 2041 个生产文件；新增 Controller → Repository import 1，基线豁免 0 |
| `bash scripts/check-architecture.sh` | 1 | 错误 5：Controller import、两份画像报告文件后缀、入站配置方法与主体进度工厂缺 ctx；Service interface warning 1 |
| `bash user-server/scripts/check_naked_goroutine.sh` | 1 | 扫描 2939 个文件；入站回复批次续租与平台推理目录刷新两处裸协程 |

本子任务没有运行 Go 测试、build、vet 或数据库。分类缺陷的运行时复现与回归红绿由主会话执行，不能将静态检查视为 Go 编译或行为通过。

## 逐问题论证

### 1. Controller 引用 Repository 筛选类型

根因是 `ReportService.ErrorReport` 的参数暴露 `repository.LLMUsageReportFilter`，Controller 为构造值而跨层。候选方案为 Service 类型 alias、扩大分层豁免、独立 DTO 并由 Service 转换。Alias 会继续暴露仓储契约，豁免会降低门禁；选择独立 DTO，四项筛选值由 Service 显式映射到仓储。模型、场景、渠道、来源的 AND 筛选和错误类筛选、分页、响应字段均保持。

### 2–3. 画像报告文件冗余后缀

根因是文件名带与 service 包重复的 `_service`。选择源文件与测试分别改名为 `profile_report.go`、`profile_report_test.go`；不改类型、调用、测试断言或业务逻辑。原源文件存在字段对齐差异，允许 gofmt 仅重排空白。

### 4. WithInboundReceipts 是装配而非即时 I/O

此方法只复制 MessageHubRepository 并安装 afterInboundCreate 回调。SQL 在之后的 Create/CreateWithStatus 事务中执行，使用回调参数的 ctx 和 tx。添加一个不参与查询的 ctx 会造成误导，捕获装配时 ctx 会错误绑定请求生命周期。选择包级 `NewMessageHubRepositoryWithInboundReceipts(repository, builder, history)`，保留 nil 行为、浅复制与回调逻辑；两个调用点只改装配写法。租户核验、账号判定、收据生成、事务与回填标记保持。

### 5. SubjectProgressRepository 是同数据库的仓储工厂

此方法只用批次仓储 database 构造主体进度仓储，不执行查询；真正查询为 `ProfileSubjectProgressRepository.Get(ctx, streamKey)`，包含租户核验与 WithContext。添加无用 ctx 或列入门禁白名单均不选。

正确修复应由画像文件所有者或主集成一次性完成：将 repository/profile_batch.go 的原方法改为包级 `NewProfileSubjectProgressRepositoryForBatch(batchRepository *ProfileBatchRepository) *ProfileSubjectProgressRepository`，保持 nil 时原构造和非 nil 时传同一个 database。然后同步替换两个调用：

```go
repository.NewProfileSubjectProgressRepositoryForBatch(s.profileBatchRepository()).Get(ctx, claim.Batch.SubjectKey)
repository.NewProfileSubjectProgressRepositoryForBatch(s.profileBatchRepository()).Get(ctx, customerProfileSubjectKey(hub))
```

前者位于 service/profile_batch.go 的 processEvidenceProfileBatch，后者位于 service/profile_tag_evidence.go 的画像进度读取。此组需要原子修改，避免仅改工厂留下悬空方法调用。本子任务不动这些其他任务文件，原门禁失败继续如实保留；主集成完成三文件替换后重新执行架构门与画像回归。

### 6. 失败服务缺 interface warning

内部失败组件同时负责计划、记录、解决与分类。改成导出具体 struct 或添加不表达行为的空 interface 只能隐藏结构问题；全量修改消费者会撞 customer_profile、recovery 和线索任务。选择声明完整的 `AgentWorkFailureService` 操作契约及编译期实现断言；独立分类回归实际以该契约消费分类操作。接口保留当前包内方法与失败计划类型，作为包内使用的封闭契约；现有具体类型、仓储注入、字段读取与构造函数保持。静态实测 `[7/10]` 已输出所有 service 遵循 interface+struct，warning 消失。

### 7–8. 两处裸协程

续租与目录同步原来直接 go func，panic 会越过 HTTP recovery 导致进程退出。选择现有 utils.SafeGo；保持续租 45 秒 tick/3 分钟租期和 stopCh、ctx、consumed/released 判断，保持目录刷新 10 分钟周期、runCtx 取消、done 关闭与 Stop 等待。只增加 panic 保护与现有日志，不改变授权阈值、投递动作或刷新目标。

### R1. 任意 429 子串误判限流

原限流判断既依赖另一层文本分类器，又接受任意 `429`，而工具分类先检查限流。`fmt.Errorf("chunk 429abc judgement: %w", context.DeadlineExceeded)` 因标识符被归为 rate_limited。仅将 timeout 调到 rate 前面不能阻止普通随机 429 误判，还可能把 RateLimitError 中描述 timeout 的正文当作超时。

选择共享结构化分类：errors.As 的 RateLimitError、errors.Is 的 DeadlineExceeded、errors.As 的 net.Error.Timeout 先确定类别，两个文本判断入口均先服从该类别。RateLimitError 优先于其正文；结构化超时优先于外围限流文本。没有这些结构时，保留 rate limit、rate_limit、too many requests，HTTP 状态需要 status/status code 或 HTTP 前缀，以及完整 429 状态码边界。取消直接依赖 ModelDispatchFailure 的文本回退，避免把同样宽泛的匹配重新引入。

独立确定性回归 `TestAgentWorkFailureClassification_StructuredErrorsAndHTTPRateLimitEvidence` 覆盖 20 个分类场景，两条分类入口及限流谓词，并验证 wrapped RetryAfter 仍为 45 秒。原大型 agent_work_failure_test.go 未改。重试延迟、RetryAfter 提取、jitter、FirstFailureAt 与预算算法未改。

## 提交与验证记录

`d3d781434` 只新增独立分类回归，gofmt 与差异检查通过，Go 未运行。`d8f7209cb` 加入结构化分类、完整接口契约和本文；gofmt、差异和文档链接门通过，架构门 `[7/10]` warning 消失，其他五项在该提交时仍为原始失败。

后续报表/命名/装配/协程修复的实际结果：

| 检查 | 退出码 | 证据 |
| --- | --- | --- |
| `python3 scripts/check-layer-boundary.py` | 0 | 扫描 2041 个生产文件；违规 0、基线豁免 0、新增 0 |
| `bash scripts/check-architecture.sh` | 1 | 五项错误降至一项，warning 0；仅 repository/profile_batch.go 的 SubjectProgressRepository 缺 ctx；916 个 Service 生产文件可解析 |
| `bash user-server/scripts/check_naked_goroutine.sh` | 0 | 扫描 2940 文件，0 hit |
| 两份画像报告文件比较 | 0 | 对基线 git blob 运行 gofmt，输出与改名后文件逐字节相同 |
| `gofmt -l` 与 `git diff --check` | 0 | 本轮改动 Go 文件均无格式差异，无空白错误 |
| `python3 scripts/check-md-links-offline.py .` | 0 | 定向暂存后扫描 402 个 Markdown，断链 0 |

报表和入站持久化文件中的说明性注释均在全文审核后逐处移除；Controller 的 @Tags/@Router 保留为 swaggo/swag 实际解析的工具指令（user-server/go.mod 已声明该依赖）。未修改授权、投递或存储规则。

按全局 graphify 规则执行 `python3 -c "from graphify.watch import _rebuild_code; from pathlib import Path; _rebuild_code(Path('.'))"`，退出码 1，原因是 `ModuleNotFoundError: No module named 'graphify'`。此工作树和基线均没有 graphify-out 报告或 wiki；在不安装依赖和不扩大文件范围的约束下保留该环境阻塞。已配置 graphify 的主会话可在最终组合工作树重新执行原命令；没有生成或提交残留文件。

## 主集成需要执行的验证

1. 在单槽执行新增分类回归，再执行现有 AgentWorkFailure 测试，重点核对 LeadToolBackoffJitterDistinctClassesAndPreservedFirstFailure、LeadToolRetryHintBeyondBudgetIsolatesImmediately、ProfileToolHintAndScannerIsolateReleaseSameSession。
2. 编译检查 Controller/Service/DTO/Repository 依赖，运行 LLM 报表筛选与错误明细相关测试、TestProfileReportServiceScopedDataTasksAndDownloads。
3. 运行入站收据/历史落库回归、回复批次续租取消回归与 PlatformInferenceSyncRunner 停止回归。使用现有测试替身，不真实投递消息。
4. 主集成完成主体进度工厂与两个调用点原子替换后，运行画像批次与证据任务回归，重跑 layer、architecture 和裸协程门，再纳入最终完整门禁。此项未解除前不宣称架构全绿或候选可发布。

## 后续子任务：未来 ai_result 来源证据与终态收口

本轮从 `c58bf6775` 继续，仅拥有 `service/webhook_ai_result.go`、新增 `webhook_ai_result_provenance*.go`/测试及本文。先提交仅依赖既有 API 的合成回归，再提交实现；不改批次 claim、shared tracing、recovery、画像、LLM、前端或其他测试。不操作主树、发布、数据库、真实消息或监测；监测保持 paused。用户明确禁止本子任务启动任何 Go test/build/vet，红绿由主会话统一运行，未执行结果一律记 not-run。

### 评估与方案决策

完整阅读 `webhook_ai_result.go`、批次 claim、批次模型与仓储契约、`MessageTrace`、tracing carrier/序列化、testutil DB 入口及既有观察/重复生成夹具，并对照后端、测试和 Git 规范。当前普通结果仅写 outcome/受理状态，generation_failed 又独立拼 trace，两条路径均缺少来源关联。`resolveTerminalAIReply` 在 claim.skip 错误后继续 MarkOriginDelivered，可能把未成功关闭的批次对应补偿任务标完成。

| 方案 | 影响与取舍 |
| --- | --- |
| 扩充现有 ai_result 的 Input JSON | 复用既有租户、turn、answer_attempt、计时和查询链路；无 schema/迁移/共享基础改动，选用 |
| 新建决策证据表 | 需跨 Model/Repository/迁移/写入事务，超出所有权且与 trace 重复；本轮不选 |

由一个 record helper 同时承接普通决策与 generation_failed。证据白名单分别记录租户、canonical account、namespace、platform/account/conversation/group scope、scope ID、batch ID 和 counted hub IDs，以及 generation hub ID/msg ID、agent ID/来源、trigger SHA-256/来源、选定规则证据可用性。只从匹配租户和业务范围的既有 claim/账号上下文取关联，不以 generation hub ID 必须属于 counted IDs 作为条件。进入 deliverAIResult 时保存证据副本，后续发送前复核当前配置不能冒充生成时快照。

`HandleResult` 未提供统一、完整的当次选定规则快照；嵌套 SalesResponse 的局部 MatchedSOP/Citations/ScriptTemplate 不能代表完整规则选择，AgentContext 的 FAQ/SOP/脚本配置也不能证明当次选中内容，因此本轮不捕获规则快照，规则证据为 `not_captured / selected_rule_snapshot_unavailable`。触发正文只取 SHA-256 并标明来源，命名为 trigger hash，不称为模型完整输入 hash；不序列化原文、prompt、凭证、leaseToken、配置或任意 Extra。若结果明确提供 EffectiveAgentID，则以该实际执行 agent ID 覆盖请求 agent ID 并标明来源；没有时只声明 `generation_request`。outcome/send_accepted/enqueued/quiet_hours_deferred/platform_delivery_confirmed 的现有含义保持，受理不等于平台送达。

终态修复仅在 skip 错误的既有 Warn 后 return；成功路径继续原收口。测试直接执行真实 resolveTerminalAIReply，通过故障 stub 核实 skip 被实际调用、错误后不得调用 MarkOriginDelivered，并设成功对照验证批次 flags 和租户/范围。来源测试使用真实 MessageTrace 与 testutil DB、真实批次 Claim 和 tracing carrier；批次两条计数消息与第三条生成消息故意不同。不会 Init/Stop 全局 tracing collector，不创建历史来源，不补造此前 42 条缺口，不回填或重放。

### 两段提交与主会话红绿

测试提交 `7d50dfc41` 仅新增 `webhook_ai_result_provenance_test.go` 与本文。全部测试调用既有 API，没有引用尚未新增的类型或函数；可在此提交实跑断言红。预期现有普通/重生成结果因缺 Input provenance 断言失败；终态故障对照因 MarkOriginDelivered 被调用 1 次而失败。这里的“预期”来自控制流审查，不是已执行的测试结果。

主会话在授权的测试环境和单槽中先对测试提交，再对实现提交执行：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestWebhookAIResultProvenance_' -count=1
```

需复用现有桥接/安全出口回归：`TestWebhookAIResult_`、`TestBridgeObservation_`、`TestDeliverAIResult_DuplicateRegenerationRechecksReplyPolicy`，以及主会话持有的完整候选验证。终态故障测试不连接 DB；来源/批次与真实 pending 行的测试需要 testutil 专用测试库。测试只构造合成入站、重复记录及桥接 outbox，不触发外部发送。

| 检查 | 本子任务状态 | 证据/边界 |
| --- | --- | --- |
| gofmt 与 diff | 通过 | 改动 Go 文件格式输出为空，git diff --check 无输出 |
| 文档链接 | 通过 | 测试与实现各自暂存后均扫描 402 个 Markdown，断链 0 |
| Go test/build/vet、DB | not-run | 用户明确由主会话独占；无运行时通过声明 |
| 所有权 | 定向检查 | 两段提交只触及上述四文件，测试正文自测试提交后保持不变 |

此方案沿用现有 trace best-effort 落库、容量及 8192 字节 JSON 上限，写入失败/截断不能当作证据完整；大批次可能只留下共享序列化器的整体摘要，不能据此声称 counted IDs 已完整捕获。本轮不修改 shared tracing 或扩大门禁豁免。选定规则快照、模型完整输入及此前历史缺口仍未捕获，后续若要求这些完整性保证，应由主会话另行定义跨层证据协议和容量方案。

### 主会话实跑红与 cache 夹具修正

主会话报告组合 HEAD `d4e94868f`，日志 `contact-action-classification-green-provenance-red-20261217.log`：分类与 lead/CRM 前置用例执行未见 FAIL；provenance 六个出口场景和 GenerationFailed 因 Input 为空触发真实业务断言红。AcceptedIsNotPlatformDelivery 在原 resultExitLockValueCache.Delete 转发至嵌入的 nil cache.Cache 时 panic，后续 TerminalSkip 尚未执行。本节是主会话提供的实跑证据，本子任务没有重新执行 Go 或读取主树。

根因回溯为发送收尾 `sendOutboundWithEvidence` 调用 `ReleaseAIProcessingFlag`，后者必需 `cache.Delete(ctx, key)`；原共享 stub 只覆盖 Get。本次仅在自有 `webhook_ai_result_provenance_test.go` 定义专用 `aiResultProvenanceCache`，显式 Get 返回 `"false", nil`、Delete 返回 nil，嵌入每例新建的非 nil `cache.MemoryCache` 承接 Set/SetNX/Exists/Incr 等其他完整缓存契约，通过 t.Cleanup 关闭其清理协程。GenerationFailed 与 Accepted 两处改用该专用夹具，不修改共享 stub、测试断言或任何生产实现。

此补丁基于 `457cf5e72` 单独追加，仅包含测试和本文，可在主会话尚未纳入实现时单独 cherry-pick，先消除夹具 panic 再验证 TerminalSkip 的真实红。`7d50dfc41` 和 `457cf5e72` 不 amend、不重写。实测 gofmt 无格式输出、git diff --check 与暂存差异检查通过，定向暂存后文档链接门扫描 402 个 Markdown、断链 0。Go test/build/vet、DB 仍为 not-run，运行时结果由主会话单槽重跑确认。既有 graphify 后台任务等待完成通知，不启动重复重建；监测保持 paused，未操作主树、发布或消息。

### Accepted 载体断言失败：入站追踪夹具不完整

主会话报告完整 Service 耗时 706.357 秒，原 49 个失败降至 5 个，其余来源测试与 TerminalSkip 均未见 FAIL。本子任务只读用户批准的临时日志 `contact-action-service-combination-70fb68144-final-20261217.log`，第 8963–8964 行确认 AcceptedIsNotPlatformDelivery 在载体断言处失败：tenant=501、生成 msg ID 准确、DurationMeasured=true，Input provenance 完整，输出为 answer_accepted/send_accepted=true/enqueued=true/platform_delivery_confirmed=false，但 TraceID 从夹具的任意字符串变为 `tr-21555208d38d474fdb386bf822048c40158f64cc`。这条日志在断言处终止，不能据此声称后面的 pending 行与批次消费断言已动态通过。

逐层只读结论：`localBridgeSubmitContextCustomEdition` 仅调用 `edition.WithContext` 和 `localBridgeSubmitContext`；后者通过 `capregistry.WithSubmissionBinding/WithCellEvidence` 在原 ctx 上添加不同 key 的值，不重置 Carrier。`deliverAIResult` 的 WithAnswerAttempt 复制父 Carrier，HandleResultToContext 保留该副本；发送进入 `outboundLifecycle.prepare` 时发现夹具的 Source.TraceID 为空，调用 `LinkOutboundTraceID`。测试没有 ingest trace，因此该函数使用 `NodeTraceID(conversationID, "")` 并修改当前生成尝试的 Carrier.TraceID，记录结果时得到日志中的会话回退值；原测试断言使用的外层父 Carrier 仍是任意字符串。TurnID 按准确消息身份派生，未在该路径丢失。日志的 Direction 为空来自 recordWebhookAIResult 未设置 NodeSpan.Direction，而 nodeToPending 不从 Carrier 补 Direction，是既有节点口径，不能据此推断授权 helper 清空了 Carrier。

生产 `inbox_ingress_persist.go` 在入站落库前通过 LinkInboundTraceID 设置 hub.TraceID，`webhook_ai.go` 再以 CarrierForHub 构造生成载体。本次测试直接写 hub，遗漏了这一真实入站前提；没有证据支持为本次失败修改生产载体逻辑。最小修正仅在自有测试夹具中通过 GenerateTraceID 创建并持久化三条同会话入站 hub 共享的 TraceID，生成 Carrier 从第三条 hub.TraceID 取值。该已持久化值独立于会话回退值，若发送错误地重建 TraceID，原载体相等断言仍会报红。Accepted 用例在授权 helper 之前保存非空且与 hub 一致的完整 Carrier 副本，helper 之后逐字段核实不变；原载体/计时/来源白名单/accepted 与平台交付分离/pending/批次消费断言全部保留，并要求 pending 出站行继续使用该 TraceID。没有把期望值改为发送之后的可变 Carrier 或实际结果行。

仅追加独立测试与本文提交，不改生产文件、共享 helper 或其他测试，不 amend 既有提交，不操作主工作树、prod、秘密、DB 或监测。实测 gofmt -l 无输出、git diff --check 与暂存差异检查通过，文档链接门扫描 402 个 Markdown、断链 0；源文本核对确认来源/载体/计时断言 helper、accepted 输出断言与其余后续用例逐字不变，独立哈希核对也确认既有会话回退算法得到日志中的 TraceID。Go test/build/vet、DB 和所有动态回归仍为 not-run，需由主会话按既有单槽重跑 `TestWebhookAIResultProvenance_` 后确认。graphify 仍复用已启动的后台任务，未重复启动或查询主进度。

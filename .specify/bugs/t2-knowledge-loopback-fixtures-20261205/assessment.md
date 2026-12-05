# T2 知识库重建的受控 embedding 夹具

基线：`b334d3b3e3d36efbe1789215b64701e8f58c8207`；分支：`fix/knowledge-loopback-fixtures-20261205`。

## 已确认的调用链与待验证假设

历史完整测试中，重建完成屏障、取消后持久化及重试、原子所有权、长租约和过期 owner 用例未到达本地提供方；质量测试随后在进度 80 的 owner 替换分支解引用空对象并 panic。历史证据仍只归属于 `523f30828`。

当前 clean `b334d3b3e3d36efbe1789215b64701e8f58c8207` 的定向红灯已于 2026-12-05 14:35:25—14:36:25 +08:00 实际执行，退出 1，源码稳定。`user-knowledge-loopback-red-143525.{json,log,patch}` 及 `user-knowledge-loopback-red-audit.json` 记录两包失败、34 个已启动测试、28 fail / 6 pass / 0 skip；完整 JSON 审计无缺失终态或孤立终态。日志确认出站安全校验拒绝，以及质量测试第 331 行的 nil pointer panic；这是当前复现，不是构建或资源门阻断。panic 后未启动的用例不计覆盖。

这些夹具把 `httptest.Server.URL` 存入租户 413 的产品 `EmbeddingProviderConfig.BaseURL`。`resolveEmbeddingConfig` 因此重新创建 `TenantControlled=true` 的 embedding 服务；私网出站策略正确拒绝 127.0.0.1。即便注入服务，只要保留产品 BaseURL，仍会被该产品覆盖分支替换。

现有 `KnowledgeServiceDeps.EmbeddingService` 能承载夹具拥有的本地提供方。产品 BaseURL 留空时，解析器返回该服务；`EmbedWithLane` 的 nil 配置会读取该服务的显式 `DefaultConfig`。假设在不更改租户身份、生产安全策略及业务断言的情况下，改为注入夹具配置，可使所有屏障与进度回调真正执行，并消除由提前失败引起的进度 80 panic。

## 最小修复范围

完整两包阶段 `user-knowledge-packages-144205` 于 14:42:05—14:44:10 +08 实际退出 1，源码稳定：339 个测试事件中 330 pass、6 skip、3 fail。完整日志审计为 `user-knowledge-packages-failure-audit.json`，无缺失终态或 panic。剩余失败属于 `knowledge_service_reindex_test.go` 的终态写入测试及两个子测试；错误仍是租户产品 BaseURL 导致的出站拒绝，`indexedWriteFailed=false` 证明尚未到达目标写入分支。同文件的 503 提供方测试虽通过，但未断言提供方被调用，需先加调用次数断言形成明确红灯，再使用相同依赖注入修复。

同一完整日志中 `TestReindexReadableSourceCompletesBeforeReturning` 记录 2 次默认真实模型请求及相应 DNS 失败。子进程回环沙箱已阻断，不能把该通过当作隔离证据。`setupReindexServiceDB` 只注入 reindex embedding seam，构造器仍安装默认 llmSvc；可读源文件走 contextual enhancement，因而越过 embedding seam 触发默认模型。拟只在此测试夹具将 llmSvc 置 nil，保留同步重建、持久化和失败重试的全部断言；真实上下文增强不属于这些本地夹具的覆盖。已完整阅读新增两个目标文件及实际构造器、contextual enhancement guard。

扩展范围仅为 `service/knowledge_service_reindex_test.go` 和 `service/knowledge_service_reindex_integration_test.go`。前者两处产品移除 BaseURL 并注入同一本地 embedding 服务，503 测试增加提供方恰好调用一次的断言；后者在共享夹具关闭不属于本用例目标的默认 LLM 依赖。继续逐文件手工清理普通说明注释。先执行新增断言的红灯，再完成匹配绿灯、完整两包、vet、race和独立复核。

14:55 独立复核为 Critical 0 / Important 0 / Minor 1。已对照实际构造器、contextual guard 与保存日志核实：followup 的取消重试、原子所有权和长租约三个实例仍装有默认 llmSvc；后两用例在旧绿灯确有 contextual 查询尝试，只因缺少租户上下文被拒绝而尚未到达 chat。拟在这三个本地夹具实例显式设置 `svc.llmSvc = nil`，与 quality 和 integration 夹具一致，不更改生产逻辑或原有业务断言。源码修订前已暂停并检查自有内核等待器，确认没有子阶段后仅取消自有等待器；其他会话进程未改动。此前六文件补丁 `a3fb9af0...` 的两包 333 pass / 6 skip 与 vet 退出 0 保留原归属，最终补丁需补测；race 首次因资源门阻断而未启动，不计源码失败或通过。

- `user-server/internal/aiagent/knowledge/controller/knowledge_workspace_reindex_test.go`：仅扩展本地测试构造器，接收可选的 embedding 服务并转交既有依赖注入入口。
- `user-server/internal/aiagent/knowledge/controller/knowledge_workspace_reindex_completion_test.go`：以本地提供方配置注入服务，不再写租户产品的 BaseURL；保留响应时序、数据库终态及请求屏障断言。
- `user-server/internal/aiagent/knowledge/service/knowledge_reindex_followup_test.go`：以小型测试构造函数配置本地 embedding 服务；受影响的四处产品保留租户及模型维度，BaseURL 留空，服务显式注入。保留并发、取消、租约、重试和向量 fencing 断言。
- `user-server/internal/aiagent/knowledge/service/knowledge_reindex_quality_test.go`：共享同一受控提供方注入；保留全部进度失败、清理错误、owner 替换及元数据断言。先验证实际到达进度 80，不以增加空指针保护掩盖未覆盖的分支。

上述文件已逐行完整阅读。只在这些测试文件中逐项移除普通说明性注释，不使用批量脚本或 AST 清理。生产服务、出站校验、租户身份、共享配置和凭据不改。

## 验证与执行边界

当前基线先在任务私有缓存、原资源门、子进程回环网络沙箱下执行所选失败用例，保留完整 JSON 及 panic 后未启动用例的覆盖缺口。修复后运行同组回归、两个知识库包、受影响包 vet 与定向 race。分支通过后再提交、同步主干、集成并执行实际主干回归。

FA12 只允许既定 Unix socket `fa12-pg-u0tmyd4x`、55412、`fa12_runner/fa12_synthetic`，执行前只读核实身份，各用例仅创建及清理自己的合成 schema。通用测试库仍仅使用明确授权的 `mtk-postgres-test`；凭据不写文件或日志。未启用的真实 embedding 和模型集成不计通过。

## 最终补丁结论

2026-12-05 15:04:09—15:06:47 +08，最终六文件补丁 `f7d036185cea9131712d6cca8a89a5404bb7532ed95d3c380103b027e9385624` 在上述基线上实际完成定向 39 pass、完整两包 333 pass / 6 skip、vet 退出 0、三轮定向 race 117 pass。15:08 完整日志审计及覆盖计数审计均通过，四阶段前后源码与补丁一致，所有已启动测试都有终态，race 为相同 39 个父／子测试各三次；没有失败、构建失败、panic、race 或默认 LLM 请求／错误标记。独立复核 Critical 0 / Important 0 / Minor 0。

六个跳过均有本轮日志证明是 `127.0.0.1:8208` 本地推理栈不可达，保持真实向量覆盖缺口。证据为 `user-knowledge-final-stages-audit.json`、`user-knowledge-final-coverage-audit.json` 及四个原始阶段 JSON/log/patch。已满足本地夹具修复提交条件；主干同步组合验证、集成和实际主干回归尚待执行，不据此关闭知识库模块或 T2。

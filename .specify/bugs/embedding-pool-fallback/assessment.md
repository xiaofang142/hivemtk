# Bug Assessment: Embedding 账号限流导致全局配置失效

- **Slug**: embedding-pool-fallback（自主生成）
- **Created**: 2026-12-05
- **Source**: 生产真实知识入库验收
- **Verdict**: valid
- **Severity**: high

## Report

全局 Cloudflare BGE-M3 配置保存成功且健康检查恢复后，连续导入两份合成文档。文档 543 索引成功；544 失败，错误为请求本地 `127.0.0.1:8208/v1/embeddings` 被拒绝连接。两份文档及独立验收产品均已通过正式 API 删除。

## Symptom

全局账号达到 QPS 限额时，默认配置读取返回文件中的本地地址。预期是保持已配置提供商，在实际请求阶段等待可用额度，并遵守调用上下文的取消和超时。

## Reproduction

1. 启用一个 BGE-M3 全局账号，设置 QPS=1、burst=1。
2. 生产使用 Redis 全局限流，文件默认地址指向未启动的本地服务。
3. 连续导入两份合成文本，检查文档索引进度。
4. 第一份成功；第二份因默认配置读取时账号限流失败而请求本地地址。

## Suspected Code Paths

- `user-server/internal/aiagent/llm/embedding.go:DefaultConfig`：配置读取调用 `Pool.Acquire(context.Background())`，失败后未应用全局覆盖。
- `user-server/internal/aiagent/llm/embedding.go:callProviderWithRetry`：真实请求没有账号配额等待。
- `user-server/internal/aiagent/providerpool/pool.go:Acquire`：额度耗尽返回错误，内存限流器随新建池重置，Redis 限流器则共享状态。

## Root Cause Hypothesis

置信度 high。账号限流被放在无错误返回值的配置读取方法中。限流失败与未配置共用回落分支；配置读取会消耗额度，分片及重试的真实请求却不消耗额度。Redis 和内存部署表现还不一致。

## Proposed Remediation

配置读取始终应用已启用的全局账号，并保留账号池元数据，不消耗请求额度。在实际 HTTP 调用前按账号池取得额度，耗尽时在有界请求上下文内等待；取消或超时立即结束，不访问本地端点或哈希降级。复用服务内限流器以保持内存部署额度连续；保留 Redis 共享限流、原有请求重试、批处理及租户出站保护。

**Files likely to change**:

- `user-server/internal/aiagent/llm/embedding.go`
- `user-server/internal/aiagent/llm/embedding_provider_pool.go`（需要时新增请求阶段账号选择辅助）
- `user-server/internal/aiagent/llm/embedding_provider_pool_test.go`

**Tests to add**:

- 反复读取配置不消耗额度，额度耗尽仍保留全局覆盖。
- 连续或并发请求按 QPS 等待，之后恢复成功。
- 等待时取消或超时，不发出额外 HTTP 请求。
- 多账号选择使用对应 URL、密钥、协议及维度；明确的 per-KB 配置不进入全局池。

## Risks & Considerations

- 不改变公开 API、数据库结构、配置字段或持久化方式。
- 不增加供应商配额、不放宽出站校验、不使用伪向量。
- 等待必须受上下文及请求超时约束；每次真实调用（含重试及分片）才取得额度。
- 生产复验仍需完成连续入库、1024 维存储、语义检索及清理，健康 HTTP 200 不能代替验收。

## Open Questions

无阻止修复的未决问题。

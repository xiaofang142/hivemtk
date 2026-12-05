# T2 GEO 默认测试的真实 LLM 出站

基线：`08dccfc16ad2b57249a50347dbda59e8f66b8407`；分支：`fix/geo-test-llm-optin-20261205`。

## 事实与根因

固定 `523f30828` 的完整 JSON 测试在 GEO API 包出现 api.openai.com 的未授权响应，随后七个用例才跳过。`geo_api_test.go` 的 `requireLLM` 在读取任何 opt-in 前直接调用真实全局 dispatcher。清除 API key 不能阻止请求。当前基线的对应代码相同。

工作流 API 的 CRUD 用例执行 `content_generate`；服务工作流用例也将真实 LLM adapter 传入执行器。这两处只验证执行状态，不需要真实生成。关键词增强 API 的当前夹具没有历史验证数据，分析提前返回，增强只写关键词；未发现该用例的真实 LLM 入口。

首轮补丁的 GEO 全包虽然通过，日志审计和独立复核仍确认 24 次真实 dispatcher 请求尝试：批量生成两个用例分别 3、20 次，唯一性 API 用例 1 次，均在沙箱 DNS 阶段失败。这是隔离验收失败，不能用包退出 0 替代。批量夹具错误地假定缺少 API key 等于不发请求；唯一性用例依靠真实调用失败后的降级返回成功。

## 修改范围

- `user-server/internal/geo/service/geo_api_test.go`：真实 LLM 探测前要求 `REAL_LLM_GEO_TESTS=1`，包括真实路由的唯一性检测；另加使用空 dispatcher 的本地控制器降级用例；CRUD 工作流使用无外部依赖的 trigger 步骤并断言执行结果。
- `user-server/internal/geo/service/geo_api_llm_optin_test.go`：验证没有严格 opt-in 时，即便先前探测成功也跳过；严格 opt-in 保留可执行路径。
- `user-server/internal/geo/service/geo_test.go`：工作流测试使用本地确定性执行器，断言成功状态、条件分支和步骤结果。
- `user-server/internal/geo/service/content_batch_b2_test.go`：使用非 nil、空 dispatcher 的 adapter，保留批次、截断、逐条产出验证，并断言实际使用本地降级。
- 本目录的评估、修复和验证记录。

生产 dispatcher、出站校验、路由及凭据不在修改范围。知识库和 cron 的失败另行闭环。

## 验证

先加入行为回归，原入口必须因未跳过而失败；测试预置成功缓存，红灯阶段也不会探测真实提供商。最小修改后在子进程网络沙箱下执行回归及 GEO 包测试，再执行匹配范围的构建、vet、资源门和实际主干回归。外部网络被拒绝，专用本机测试库允许连接。沙箱证明见外层 `test-egress-sandbox-preflight.json`。

扩展后的包验证同时要求完整 JSON 日志没有 `[LLM] request:` 或 `[LLM] request error` 事件。八个真实路由 LLM 集成用例未 opt-in 时明确跳过；本地唯一性用例验证分数、风险、模式和降级来源，不能将这些结果宣称为真实模型覆盖。

仓库的 `.specify/extensions/bug/commands/` 不存在，未声称调用缺失命令。按现有 SPEC-KIT-WORKFLOW 的 assess、fix、test 边界分别留档。

# 知识库本地 embedding 夹具修复

基线 `b334d3b3e3d36efbe1789215b64701e8f58c8207`，只修改 assessment 列明的六个测试文件。

controller 共享构造器接收可选 `*llm.EmbeddingService` 并交给既有依赖结构；完成屏障测试先创建 provider，再构造注入服务，不再把本地 URL 写入租户产品。清理顺序先释放屏障、再清理数据库、最后关闭 provider。

service 测试以 `newLoopbackReindexEmbeddingService` 统一设置本地 URL、OpenAI 兼容 API、synthetic 模型、1024 维、禁止 fallback、单次尝试和 10 秒请求超时。四处 followup 产品及 quality 产品仅移除 BaseURL，保留模型、维度、租户 413 及业务断言。没有修改生产出站 guard，也没有对 panic 增加 nil 守卫。

逐文件手工删除普通说明性注释；保留所有原来的断言和时限。gofmt 与 `git diff --check` 已完成。完整补丁保存在各验证阶段 `.patch` 中；红绿共同基线相同，绿灯补丁 SHA256 为 `59df71ff0a6284c403f771a0ae1ed2b03dda418a58cc441361a62881b51b6ba7`。

首次匹配绿灯 `user-knowledge-loopback-green-144139` 通过 34 个测试，但完整两包阶段暴露同类遗漏，不能作为模块通过结论。补充修复将 `knowledge_service_reindex_test.go` 的 503 与终态写入夹具改为同一显式依赖注入；503 用例新增提供方恰好调用一次的断言。该断言先在旧夹具上实际失败，日志为实际调用 0 次。

`knowledge_service_reindex_integration_test.go` 的共享构造器显式置 `svc.llmSvc=nil`，使只针对重建及数据库持久化的用例不再尝试默认 contextual enhancement 模型。保留现有 reindex embedding seam、真实测试库交互和原业务断言，不将真实上下文增强计入本地覆盖。

扩展绿灯 `user-knowledge-expanded-green-144919` 已通过 39 个测试，无跳过，源码稳定；完整日志零 LLM 请求和错误标记、失败、panic、race 或未终结测试。六文件补丁 SHA256 为 `a3fb9af0d26fddc95fee60f82db04a0ad75cf818dceb37707a2a7828c9039d98`。该补丁的完整两包 `user-knowledge-expanded-packages-144942` 为 333 pass / 6 skip，vet `user-knowledge-vet-145304` 退出 0。

独立复核 Minor 核实后，followup 的取消重试、原子所有权和长租约三个实例在启动 worker 前显式清空 llmSvc；最终补丁为 `f7d036185cea9131712d6cca8a89a5404bb7532ed95d3c380103b027e9385624`。二次复核 Critical 0 / Important 0 / Minor 0。

最终补丁已于 15:04:09—15:06:47 +08 完成定向 39 pass、两包完整测试 333 pass / 6 skip、vet 退出 0、三轮定向 race 117 pass；15:08 完整日志和覆盖审计均通过，源码稳定且无默认 LLM 请求／错误、panic、race 或缺失终态。六项真实推理跳过不计通过。待定向提交后同步最新主干、验证组合源码、集成及执行实际主干回归；分支结果不替代后续阶段。

# Bug Verification: Embedding 账号限流导致全局配置失效

## Regression Evidence

先运行三个新增回归，确认旧实现确实失败；初始修复后同一命令通过，耗时 1.109s。进一步加入等待取消、请求超时、per-KB 配置隔离和多协议账号选择验证。

独立审查后，新增容器/localhost 候选、共享超时预算与混合模型拒绝三个回归。修复前分别复现重复容器调用、2.002749583s 的双重等待和一次不应发出的混合模型请求；修复后三个新回归及原有七项全部通过，命令为 `GOMAXPROCS=2 go test -p 1 ./internal/aiagent/llm -run '^TestEmbeddingPool' -count=1 -timeout=90s`，耗时 3.169s。

独立复审结论为可继续集成：先前两项发现均已解决，未发现新的实质缺陷。审查没有运行构建、测试、网络或生产操作。

## Package Verification

2026-12-05，从本机专用 `mtk-postgres-test` 容器读取测试凭据到当前进程环境，显式清空 DSN，固定测试端口 8217；没有连接生产业务数据库，也没有保存口令。

执行 `GOMAXPROCS=2 go test -p 1 ./internal/pkg/testutil -count=1 -run '^TestTestDBAuthenticationPreflight$'`：审查修复后再次通过，0.046s。

执行 `GOMAXPROCS=2 go test -p 1 ./internal/aiagent/llm ./internal/aiagent/providerpool ./internal/aiagent/knowledge/... -count=1 -timeout=600s`：全部通过。

| 包 | 结果 | 耗时 |
| --- | --- | --- |
| llm | 通过 | 14.666s |
| providerpool | 通过 | 0.012s |
| knowledge/controller | 通过 | 50.776s |
| knowledge/kbcrawler | 通过 | 1.019s |
| knowledge/kbsearch | 无测试文件 | — |
| knowledge/model | 通过 | 0.012s |
| knowledge/repository | 通过 | 11.770s |
| knowledge/service | 通过 | 55.519s |

首次未提供测试口令的包级执行被安全门阻断；补齐专用测试环境后重新运行通过，该次环境失败没有被计入通过结果。

审查修复后，完整 `go build -p 1 -trimpath ./...` 和 `go vet ./...` 均通过。检查期间遵守跨会话资源门，没有终止其他会话进程。

`make audit` 首次执行在环境配置可发现性门停止：既有 `AI_AUTO_REPLY_DENIED_MARKERS`、`AI_AUTO_REPLY_DENIED_CHANNELS` 已在渠道策略专题文档说明，但未登记到门禁认可的部署指南。补齐部署指南两行，保留默认拒绝策略及现网配置，未放宽或跳过门禁。

后续审核发现 `deploy/message_hub_schema.sh` 缺少解释器声明。确认其由 Bash 发布入口加载且使用 Bash 语法后，补充 Bash shebang；`shellcheck`、`bash -n` 以及发布入口与回滚测试均通过，共 30 个场景。完整审计中的 204 个 Shell 文件检查也已通过。

完整 `make lint` 报告 23 项既有问题：3 项格式和 20 项 unused，报告文件与当时最新主分支内容一致。已完成逐项调用关系审查，正在清理不可达实现和失联测试；不通过禁用检查、增加忽略项、伪造调用或启用旧策略来消除报告。

最近一次 `make audit` 在菜单权限审计证据目录缺失处停止；这是当前工作树尚未运行真实菜单权限审计，不能用空目录或删除登记项替代。完整审计余下门禁及独立架构检查仍待执行。

## Remaining Acceptance

上述包级结果与完整构建均来自审查修复后的版本。静态检查仍在执行，主分支集成和正式发布尚未完成。生产双文档连续入库、1024 维真实向量、语义检索、数据清理、健康与 Bridge 新连接必须在发布后取得证据，当前不作通过声明。

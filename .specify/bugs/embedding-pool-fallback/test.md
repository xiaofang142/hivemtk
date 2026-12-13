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

完整 `make lint` 最初报告 23 项既有问题：3 项格式和 20 项 unused。逐项调用关系审查后，清理不可达实现，并将旧测试改为验证现行生产入口；固定版本 golangci-lint 2.14.0 全量复验为 `0 issues`。未禁用检查、增加忽略项、伪造调用或启用旧策略。清理后的完整构建和 vet 已通过，Service、Platform、trace_learning 全包回归分别通过，耗时 607.721s、4.975s、0.381s。十项架构检查和 1882 个非测试 Go 文件的分层检查通过，违规、豁免和新增均为 0。最终代码图以 `c67ad5b46` 重建，6459 个跟踪源码文件生成 62614 个节点、105204 条边、1669 个社区；全量图未采样，仅推荐问题的介数排名使用固定种子 0、64 点采样，并校验源码清单及新产物摘要。

真实菜单权限报告已生成，45 项自检全部通过，生成结果与现有 324 条能力规则逐字一致。随后审计识别到无文件、无子目录的历史 `b-phase` 空目录，仅使用 `rmdir` 移除该空目录后，主分支完整 `make audit` 和独立架构检查通过；代码清理及语法修复集成后的检查也已通过。未删除报告、修改登记项或放宽门禁。历史 50.7% 覆盖率不是本轮新产物；最终静态审计明确跳过缺少产物的覆盖率项。

Bridge 按锁文件重装依赖后，Vitest 5.0.3 回归为 114 个测试文件通过、1485 项通过、7 项夹具跳过，耗时 138.75s。

## Production Acceptance

Embedding 修复 `2f8803104`、部署审核修正 `bdd5760f4` 和 lint 清理 `dfc20dcb9` 均已集成主分支并同步两个远端。正常发布入口完整执行 `go vet` 和真实专用 PostgreSQL 全量 `make test-go`，结果为 `GREEN`，未使用 `--force` 或 `--skip-tests`。

- 生产于 `2026-12-05T15:05:33+08:00` 发布 `b334d3b3e3d36efbe1789215b64701e8f58c8207`。构建来源干净，本地、远端二进制 SHA-256 均为 `597b68dc3efa6d4bb395aebc45b3adb3f5b7e697dc3f971712c212ae652ca3df`，实际运行镜像与发布台账一致。
- 连续导入文档 547「蓝杉冷链箱」、548「北辰观星镜」，均 `indexed`、进度 100%、各 1 块；数据库各存储 1 条有限、非零、1024 维、来源 `tei` 的向量，列类型 `vector(1024)`，声明数与实际一致。
- 两次改述语义检索分别首命中 547、548，各返回 1 项，耗时 2874ms、2511ms；产品隔离正确，空产品返回零项。验收产品未配置私有 provider URL 或 API Key，继承全局 Cloudflare BGE-M3 配置。
- 正式 API 按文档后产品顺序删除本轮资源，逐项回读 HTTP 404；独立数据库核实文档、子块、父块和产品剩余均为 0，未删除真实业务数据。
- 容器内与四项公网健康均 HTTP 200、code 0，database、redis、migration 为 `ok`，embedding、inference 为 `up`，默认凭据探针 `ok`。容器未设置 Docker `HEALTHCHECK`，使用实际运行状态及内外健康响应核验。
- 管理端单次刷新、管理员认证和产品列表通过。Bridge 单次测试连接确认健康 HTTP 200、凭据有效且无依赖降级；单次刷新取得新状态回执，在线数 1，不声称已验证具名渠道。
- 中断尝试已清理后重做；最终证据不复用旧页面状态。用户端适用备份各保留最新一份，清理后生产来源和健康再次通过。

GEO 外部模型用例仍为显式 opt-in，未据默认全量测试结果声称完成真实 GEO 供应商调用。

## 2026-12-05 发布时的回滚与核验范围

以下备份对应当日 15:05 发布，后续轮换见[生产变更记录](../../../docs/operations/PROD_TOPOLOGY_CHANGES.md)。

- API 保留 `/www/wwwroot/hivemtk/user-server/user-server.bak-20261205-143831`，SHA-256 `1ec633e68b62b22fc49eafcab0bdb7948728c2770b3155104ac546b53af5c91e`，与上一版已验证发布一致。链 A 仍要求 schema 身份精确一致后才恢复二进制，不以旧镜像代替该守卫。
- 管理端保留 `user-web.snapshot-20261204-132040.tgz`，Widget 保留 `user-server.embed-sdk-dist.snapshot-20261201-154628.tgz`，归档成员及 JavaScript 资源可读取；用户数据库保留 `/var/backups/hivemtk/20261205_020002/user_db.dump`，`pg_restore -l` 成功列出 5134 行。此检查证明归档目录可读，不等同于完整恢复演练。
- 本机 `.planning/2026-12-05-free-embedding-acceptance/evidence/` 下的脱敏证据包括 `acceptance-state.json`、`verified-release.log`、`production-data-acceptance.log`、`production-ui-acceptance.log`、`current-source-graph-result.json`、`production-backups-after.json`。该目录未纳入 Git。

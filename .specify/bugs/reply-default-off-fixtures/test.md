# Bug Verification: 回复默认关闭后的四组回归夹具

- **Slug**: reply-default-off-fixtures
- **Tested**: 2026-12-02T13:19:38+08:00
- **Assessment**: [assessment.md](./assessment.md)
- **Fix**: [fix.md](./fix.md)
- **Result**: verified
- **Source commit**: 896e4cc78022fd33a926b760467515afde9ad1a6

## Summary

四组旧夹具导致的原始失败已消除。定向运行四个顶层测试、14 个子例通过；最终完整 service 回归为 5571 个顶层测试通过、0 失败、10 跳过，包耗时 377.768s，exit=0。

本轮后续只迁移测试夹具，保持生产默认关闭门禁、私聊与群聊独立开关、回复与线索独立性、canonical 身份验证及 AutoReplyAgentID 绑定。原有正负断言、隐私门、触发归属、重生成审计和人工锁均保留。

## Checks Performed

| Check | Command / Action | Result | Notes |
|---|---|---|---|
| 原始复现 | 读取 `029-reply-remaining-failures.log` | reproduced | 沿用本轮已取得的红测证据，不重复此前 56 项定向运行 |
| 四组夹具 | `go test ./internal/service -run '^(TestBatchK_NonQQHomeChannelsTriggerAIExactlyOnce\|TestTGGroupSpeakerVerifiedTransportAtHandleJob\|TestTGGateHandledSuppressesSalesTrigger\|TestWebhookAIResult_RecreatedAnswerUsesSafeExit)$' -count=1 -timeout=2m -v` | pass | 4 个顶层测试、14 个子例，10.206s |
| 完整 service | `GOMAXPROCS=2 go test -p 1 ./internal/service -count=1 -timeout=30m -json` | pass | 5571 通过、0 失败、10 跳过，377.768s，exit=0 |
| 构建 | `go build -p 2 ./...` | pass | 最终 service 运行前已完成，exit=0 |
| 静态分析 | `go vet -p 2 ./...` | pass | 最终 service 运行前已完成，exit=0 |
| 分层 | `python3 scripts/check-layer-boundary.py` | pass | 跨层违规 0 |
| 架构 | `bash scripts/check-architecture.sh` | pass | exit=0 |
| Goroutine | `bash user-server/scripts/check_naked_goroutine.sh` | pass | 命中 0 |
| GORM | `bash user-server/scripts/check-gorm-only.sh` | pass | 业务包违规 0 |
| Graphify | `python3 -c "from graphify.watch import _rebuild_code; from pathlib import Path; _rebuild_code(Path('.'))"` | unavailable | 缺少 graphify 模块，exit=1；未安装依赖或改环境 |

最终完整 service 在已有 Go 重任务退出后串行执行，使用本轮独立 GOCACHE。测试库固定为 `127.0.0.1:8217/user_db_test`，凭据由测试容器私下读取并通过 POSTGRES_TEST_* 传入，POSTGRES_TEST_DSN 为空。

## Output Excerpts

```text
ok  hivemtk-user/internal/service  10.206s
Action=pass Package=hivemtk-user/internal/service Elapsed=377.768
Top-level: pass=5571 fail=0 skip=10
Go service exit status: 0
```

最终日志中四个目标顶层测试均为 pass。启动及结束 HEAD 均为 `c7e15afdc44c5ccc5c4e3e036041416184cbb4eb`；验证对象是该 HEAD 加启动清单记录的共享工作区在途修改，不是仅由本轮提交构成的干净 checkout。运行期间已记录的 service/repository 源文件哈希无变化。

原始完整运行的 11 个失败、后续运行的 9 个失败均已在最终完整运行中归零。SageX 由本轮独立夹具提交修复；ACK/租约及 FrozenReactResolver 的修改由其他会话完成，不计作本轮代码修改。

证据目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/`。

- `029-reply-followup-targeted.log`
- `029-reply-followup-service-coordinated.jsonl`
- `029-reply-followup-service-coordinated.manifest.json`
- `029-reply-followup-service-coordinated.summary.json`
- `029-reply-followup-after-sagex-{build,vet,layer,architecture,goroutine,gorm,graph-refresh}.log`

## Residual Risks

- 10 个跳过不计作通过：2 个用例需要本地 API 服务，1 个清洗用例未装配 ingress，1 个登录用例需要真实浏览器，5 个 GCRA 用例因 Redis 不可达跳过，1 个 Website E2E 未配置运行库。
- Graphify 知识图刷新未完成；不影响已实际运行的 Go 测试结论。
- 全量结束后发现其他会话修改 `retention_cleanup_cron.go`，该后续修改不在本次绿色运行覆盖范围内；未编辑或提交该文件。
- 沿用已有 56/56、race detector 和原生产门禁验证证据，未为重新取证单独重复执行；本报告不宣称线上端到端验收。

## Recommendation

关闭这四组回复默认关闭夹具缺陷。本轮指定的完整 service 验收已取得 exit=0；仅定向提交自有报告，保留并行会话工作，不推送、不发布、不发送客户消息。

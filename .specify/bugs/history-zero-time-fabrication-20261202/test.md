# Bug Test: 历史缺失发生时间保持未知

- 日期：2026-12-02，时间均为 UTC+08:00。
- 评估：./assessment.md；修复：./fix.md。
- 实现提交：`1997b3dba`；兼容断言提交：`59f75f4bc`、`0d83d271e`。
- 判定：转换器到真实 PG 的本缺陷回归通过；完整发布门未通过，尚未部署。

## 失败优先与验证范围

修改实现前，HistoryToEvent 的缺时纯函数测试失败，转换到 PersistBridgeHistory 的 PG 测试也证明 OccurredAt 被填为当时当前时间；显式时间分支通过。对应 `second-review-regressions-red.log/.json`。实现仅改为显式 timestamp 非零时构造时间，缺时保持零值。

最终定向覆盖：

1. 父帧提供当前时间或已知 OccurredAt，历史项缺时仍不继承。
2. 历史项提供毫秒时间，Timestamp 与持久化 OccurredAt 保持原精度。
3. HistoryToEvent→NormalizeInboundContract→PersistBridgeHistory→真实 PG，缺时 OccurredAt 为 NULL；SentAt 仍在接收时间窗口内。
4. 方向 inbound、状态 received 保持，既有历史回复关联、顺序、去重、头像和不触发 AI 保护回归同跑。
5. bridge 兼容入口和原有 Signal 历史缺时断言，统一要求 Timestamp、OccurredAt 都保持未知。

## 兼容断言处理

完整读取 protocol_test.go 时未发现原评估预期的旧回退断言，因此首次未改它。之后完整套件在 bridge_helpers_test.go 与 signal_protocol_test.go 分别发现两处旧“缺时填现在”的断言；逐文件确认没有其他会话修改，只调整该契约断言及相应名称、过时局部注释和不再使用的 time 导入，保留身份、群字段等其他测试。

- `59f75f4bc`：桥接兼容入口两项顶层测试通过。
- `0d83d271e`：TestSignal_ 十二项顶层测试通过，零跳过。

这两项修正没有再次修改生产实现。完整测试里另外的 ingress_entry 白名单问题属于并行在途文件，不伪装成本时间契约的第三项修复。

## 最终干净提交结果

`0d83d271e773acfc45771c0947556df32b4237fd` 的独立候选克隆工作树干净，使用真实 PostgreSQL 127.0.0.1:8217/user_db_test，凭证从测试容器私下读取，数据库套件串行运行。

```sh
go test ./internal/bridge ./internal/channelgw ./internal/service ./internal/controller \
  -run 'TestHistoryItemToEvent|TestSignal_|TestHistoryToEvent|TestPersistBridgeHistory_|TestInboxT10HubProjection|TestLeadHistory_ProcessAccountDebounce|TestDispatchDouyin_LeadRowKeepsPlatform|TestIsPlaceholderOnlyMessage|TestIsNonTextMessage|TestInboxIngress_OfficialMediaPersistsBeforeDownload|TestInboxIngress_BridgeMediaPlaceholderRemainsFiltered|TestM01_|TestN10_|TestG2B_|TestInboundDirectionUnverified|TestRecheck.*History' \
  -count=1 -p=1 -v -timeout=300s
```

**01:51:51 结束，exit 0；143 项顶层测试通过，零失败、零跳过。** 同一候选 go build ./... 于 01:52:56 通过。该结果为定向范围，不替代完整发布门。

## 完整验证与发布结论

6cd4c4b57 的干净完整 make test-go 在 01:49:59 结束，exit 2，五个包共 35 项顶层测试失败，其中包含上述两项旧时间断言；其余 33 项同时出现在前一候选 f2259cc80 的失败集合中。兼容修正后的候选未重跑完整套件，不推算或伪报最新全量失败数。

6cd4c4b57 的构建、分层、架构脚本、GORM、goroutine、vet 通过；audit 的 17 个既有断链与 lint 的三项父版本问题仍失败。相关并行身份、AI、会话和架构修复未纳入本轮定向提交。完整 suite 和正常发布门未通过，因此本轮没有部署或建立新的生产回滚点。

01:38:43 生产只读核验仍为 3b8356683、modified=false；内网和本机公网健康正常，生产机访问公网存在证书 key usage 校验失败。新实现尚无生产自然流量验收。没有推造上游气泡时间、改写历史行、生产 SQL 修改或外部发送。

发生时间保留 NULL 后，既有自然排序仍可能用 SentAt 回退；这只能表明接收顺序，不能把缺失的真实发生时间重新解释为已知。原历史字段映射来自已部署 3b8356683，本轮修复的是转换器组合语义。

## 证据

目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/msg/`。

- `second-review-regressions-red.log/.json`：修改前的真实失败。
- `second-review-bridge-time-contract.log/.json`、`second-review-signal-time-contract.log/.json`：兼容断言复验。
- `second-review-clean-final-focused.log/.json`、`second-review-clean-final-build.log/.json`：最终干净提交的 143 项定向及构建。
- `second-review-clean-full.log/.json`、`second-review-full-comparison.json`：完整运行与跨候选失败集合。
- `second-review-clean-checks.json`、`second-review-production-readback.json`：独立静态结果与生产只读证据。

graphify 重建失败为 ModuleNotFoundError: graphify，已记录环境限制，未安装依赖或另开修复工作。

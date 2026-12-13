# Bug Test: 官方媒体下载前留存

- 日期：2026-12-02，时间均为 UTC+08:00。
- 评估：./assessment.md；修复：./fix.md。
- 实现提交：`587011a89`；最终定向候选：`0d83d271e773acfc45771c0947556df32b4237fd`。
- 判定：本缺陷定向验证通过；完整发布门未通过，尚未部署。

## 失败优先证据

修改实现前，六渠道媒体持久化用例均因记录不存在失败；桥接空占位反例通过。实现来源判断后，扩大回归发现 WhatsApp 原始 document 类型未被媒体识别，异步下载成功却无记录可回填。先补 document、user_local_image、user_local_video 断言并观察失败，再复用既有 InboundHubMsgType，未复制另一套类型别名表。

有效 RED：`second-review-regressions-red.log/.json`、`second-review-alias-red.log`。首轮扩大结果为 114 通过、1 失败；修复别名后开发工作树为 116 通过、零跳过。工作树含其他会话修改，以下干净提交复验才是本轮最终定向结论。

## 最终干净提交复验

候选 `0d83d271e` 的工作树为空，未复制主工作树的在途适配器或测试修改。使用真实 PostgreSQL：127.0.0.1:8217，数据库 user_db_test；凭证从本地测试容器私下读取，不写入报告。GOFLAGS=-p=1、EMBEDDING_ALLOW_FALLBACK=true，数据库套件串行运行。

从 user-server/ 执行：

```sh
go test ./internal/bridge ./internal/channelgw ./internal/service ./internal/controller \
  -run 'TestHistoryItemToEvent|TestSignal_|TestHistoryToEvent|TestPersistBridgeHistory_|TestInboxT10HubProjection|TestLeadHistory_ProcessAccountDebounce|TestDispatchDouyin_LeadRowKeepsPlatform|TestIsPlaceholderOnlyMessage|TestIsNonTextMessage|TestInboxIngress_OfficialMediaPersistsBeforeDownload|TestInboxIngress_BridgeMediaPlaceholderRemainsFiltered|TestM01_|TestN10_|TestG2B_|TestInboundDirectionUnverified|TestRecheck.*History' \
  -count=1 -p=1 -v -timeout=300s
```

**01:51:51 结束，exit 0；143 项顶层测试通过，零失败、零跳过。** 同一干净提交 go build ./... 于 01:52:56 通过。

覆盖官方待下载媒体的七种输入、六个渠道，检查原始资源引用与规范化类型、下载前留存、无 AI 触发；覆盖桥接空占位过滤、下载成功回填、取消请求、缺凭证、失败/超限/截断、多资源及跨账号分支。统一类型别名回归和历史/方向/去重保护同跑。此结果不等于四个包的全部测试通过，因为命令使用了明确的 -run 范围。

## 完整套件与发布限制

完整 make test-go 在干净 `6cd4c4b57ea22ebd9defb2e2a181d1dba6cf3386` 上于 01:27:58–01:49:59 运行，exit 2，35 个顶层失败，涉及 bridge、channelgw、controller、repository、service 五个包。相较上一候选 f2259cc80 的 58 项失败，25 项原媒体/批量留存失败不再出现，33 项失败在两次完整运行中共同出现；另有两项本轮时间契约调整后的旧断言失败。

这两项旧断言随后分别提交为 `59f75f4bc` 和 `0d83d271e`，最终定向均通过。两提交仅改测试，生产实现与 6cd4c4b57 相同；没有再次运行完整套件，也不将最新全量结果推算为 33 项失败或宣称已全绿。

完整套件其余失败包括 ingress_entry 白名单、AI 开关/身份夹具、配置最小值、WebEmbed 精确会话与 service 数据库守卫。相关文件存在其他会话修改；本轮不覆盖或代为提交。单元架构守卫失败与架构脚本退出 0 是不同检查。

6cd4c4b57 的构建、分层、架构脚本、GORM、goroutine 和 vet 均 exit 0；make audit exit 2，17 个既有文档断链；make lint exit 2，chat_visitor.go 的空分支及 websocket/hub.go 的两个未使用符号，共三项已在父版本复现的问题。发布保持阻断，未使用跳过测试参数。

## 生产状态与剩余验收

01:38:43 只读复核线上仍为 `3b8356683b272abadf25c3522c2c04ce70d8818c`、vcs.modified=false，二进制 SHA-256 为 `60331dcb4d83a7a19fbbdd1f8b2e2b2efef44620a1651fafe7d3fd90cb6ab7a6`；本轮没有部署。本机公网 HTTP 200、TLS 校验 0，内网健康正常；生产机请求同一公网端点仍为 curl 60，证书 key usage 校验失败，未使用不安全重试。

需在完整门禁通过的精确提交上正常发布后，才能验证新自然流量媒体路径；不得把现有生产或开发工作树结果写成此候选已上线。没有生产 SQL 修改或外部发消息。graphify 重建因模块未安装失败，未安装或修改该工具。

## 证据

目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/msg/`。

- `second-review-clean-final-focused.log/.json`：143 项定向及精确版本。
- `second-review-clean-final-build.log/.json`：最终提交构建。
- `second-review-clean-full.log/.json`：完整运行与 35 项失败清单。
- `second-review-full-comparison.json`：两次完整运行失败集合比较，不作为其他提交全量结论。
- `second-review-clean-checks.json` 与对应检查日志：各静态检查的独立退出值。
- `second-review-production-readback.json`：线上版本、校验值、健康及 TLS 分歧。

## 媒体与时间的判断依据

- Telegram 的 `file_id` 和钉钉的 `DownloadCode` 或 `fileId` 可供后续下载。尚无 URL 时保留官方媒体消息，过滤缺少可用载荷的桥接占位消息。非文本内容不触发 AI 回复。
- 历史事件时间未知时保留 `NULL`，接收时间单独记录。见[零时间回归](../history-zero-time-fabrication-20261202/test.md)。

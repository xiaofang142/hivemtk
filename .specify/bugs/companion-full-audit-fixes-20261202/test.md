# 微信伴侣整改验证记录

日期：2026-12-02。当前状态：同一最终冻结输入的九项静态检查、两轮独立完整 Go 与两轮真实 Go/Python 契约均已完成，产品测试零失败。客户端最终两轮及 48 个文件指纹已复核；跳过、环境限制和驱动错误记录保留。最终提交与普通推送在验收后进行。

## 证据位置

本轮证据根目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/companion-audit-fixes-20261202/`。

客户端修复提交为 `be3ef1b9339ab80884e8514a3df2e7de500fcd23`，整合远端 Windows 测试隔离提交后的最终代码版本为 `442f331bc0c032128d527c89372d52e26e04be7d`。合并保留双方历史，只改动三个测试文件，`src/` 与 `scripts/` 相对修复提交无变化；合并后重新执行两轮完整标准模拟，执行前后的 48 个 Python 文件指纹一致。服务端入站提交为 `f94668964c3e522c87ee25d5643cb662bcdad9d1`。早期固定快照使用产品仓 `75a9b76a0af5d10d8538b6b49a35b75c38ee6e94` 与客户端 `619de07658bbaa4d6c67b8a769e6407ca066861e`；冻结客户端的生产源码与最终客户端一致。该快照的失败及后续替换过程均保留。

最初合并候选位于 `final-integration/`：以本地 `61a136a1d862e90b2afff0a7b8eaa407b43fbb10` 为第一父提交，无冲突合并两个远端共同的 `2bfe3ea9362207380477654c3383632c51fc027d`，另加入本轮 QQ 方向契约测试。修复候选 `integration-gate-repair/` 从相同父提交重建，初始逐文件与该合并候选一致，再实施下述精确修复。保留双方历史及本地账号策略功能；没有覆盖产品主工作树。不能把第一父提交的 SHA 当作合并版本 SHA。

最初合并候选的 `final-integration-evidence/frozen-sources.json` 冻结 7,354 个非 Markdown 跟踪文件及客户端/契约输入，清单 SHA-256 为 `8712b3d658d881500ae2db54fbc87b03cbf3bf4317db226f7e9dab7b3000abae`。后继 gate 修复候选于 2026-12-02 11:36:43 +08:00 冻结 7,354 个文件，SHA-256 `6fc1f8f7edc92d418386f302f505dfd65ba5d2b92a48dfca58a6dd5dc99543d1`。两次完整首轮均失败，未继续第二轮或后续契约，结果分别保存在 `final-integration-evidence/`、`repaired-integration-evidence/`。

消费契约候选 `integration-contract-repair/` 从相同暂停合并及逐字节一致的已有修复开始，追加消费契约夹具修复。于 2026-12-02 12:25:40 +08:00 冻结 7,354 个输入，清单 SHA-256 `7bdbd30f8ad49e823dacdbd410147eec6e2d7b3c31168a042c0b2fa1924acb60`，八项静态均通过。随后两个产品远端前移，按进程归属仅取消该候选未完成的完整首轮，退出 143；没有完整 Go/native 通过结果。旧输入、静态和取消证据保存在 `contract-integration-evidence/`。

当前最终候选 `delivery-integration/` 保留本地 `61a136a1d862e90b2afff0a7b8eaa407b43fbb10` 与最新远端 `c4620c1b3661cc9d9853133e85190f75c7a57538` 的历史，逐路径迁入全部本轮修复。相对上一候选仅发布脚本和新增发布测试两个非 Markdown 文件变化，业务源码逐字节一致；来源和补丁摘要保存在 `delivery-integration-evidence/{integration-provenance,integration-preflight}.json`。于 2026-12-02 12:40:25 +08:00 冻结 7,355 项，清单 SHA-256 `b2b62453b922397a34f4afd57150fabba6f50d34e717bb44f4b4138de7d908cc`。九项静态与两轮完整 Go/跨语言顺序执行，每步前后核对指纹，不拼接不同候选结果。文档编辑不改变验收源码输入；前端依赖锁相同后复用本机依赖链接，没有安装或改写依赖。

## 最终两轮

| 验证 | 第一轮 | 第二轮 | 证据 |
| --- | --- | --- | --- |
| 客户端合并后完整标准模拟 | 310 项，0 failure/error/skip，27.30 秒 | 310 项，0 failure/error/skip，33.63 秒 | `final-regression/client-merged/round{1,2}.xml`、`.log`、`results.json` |
| 服务端独立候选定向回归 | 418 PASS，0 FAIL/SKIP，87.86 秒 | 418 PASS，0 FAIL/SKIP，51.23 秒 | `final-ingress-review/focused-round{1,2}.jsonl`、`validation-results.json` |
| 修复后最终版本全部 Go 包 | 22,853 PASS、122 SKIP、零 FAIL；165 包通过、35 包跳过；1,303.51 秒 | 22,856 PASS、119 SKIP、零 FAIL；165 包通过、35 包跳过；1,168.85 秒 | `delivery-integration-evidence/delivery-server-round{1,2}.log`、`regression-results.json`、`regression-round2-results.json` |
| 修复后最终版本真实 Go HTTP ↔ Python 契约 | 父用例及 rotation、optional_account 两场景共 3 PASS，零 FAIL/SKIP，3.48 秒 | 相同父用例及两场景共 3 PASS，零 FAIL/SKIP，3.31 秒 | `delivery-integration-evidence/delivery-native-round{1,2}.log`、两份回归结果及 `native-count-recovery.json` |

客户端 pytest 显示每轮 296 passed、14 subtests passed，JUnit 合计 310；不能把两种计数相加。最终 Ruff 与 `uv lock --check --offline` 均退出 0。

独立候选的全部 Go 包构建退出 0，耗时 54.96 秒。候选 SHA-256 为 `4a23552448f2a50be886c780056850a7def6016cf61ff3da024fe0f3842aec3d`，提交后核对与实际提交 diff 一致；候选通过不替代最终两轮全套结果。

共享工作树第一轮完整 Go 执行退出 0，22,837 PASS、124 SKIP、零 FAIL，165 个包通过；但执行前后 11 个 Go 文件指纹变化，流水线按预设规则退出 1，尚未执行后续契约和第二轮。该轮保留为整合观察证据，不计入稳定版本的最终两轮验收。新流水线使用分离 HEAD 的产品工作树和客户端提交归档，固定全部 Go、Python 及契约输入，逐步核对指纹；原共享目录及其他会话修改保持原样。旧证据位于 `final-regression/server-round1*`，新快照及版本清单位于 `immutable-regression/snapshot.json`。

## 最终静态检查

最终交付输入九项检查全部退出 0，且逐步 `source_changed: []`：发布入口替身测试 6.12 秒、build 248.05 秒、vet 63.06 秒、lint 6.13 秒、audit 95.65 秒、分层 1.20 秒、架构 68.16 秒、前端 lint 19.63 秒、前端测试 105.93 秒。前端 161 个文件、1,403 项测试全部通过；ESLint 为 0 errors、6 条既有 warnings。发布入口三个替身分支全部通过，未执行真实部署。证据为 `delivery-integration-evidence/static-results.json` 及各步日志。

完整两轮的 122、119 个跳过逐项保存在 `delivery-server-round{1,2}-skips.json`：包括未配置合成 PG/Redis/推理与 LLM 环境、未启动本机服务、真实浏览器和导出台账等条件。另有一个删除断言因夹具必填字段未落库而跳过，均不计通过。audit 未生成本轮 coverage profile，本机 8204 探针未执行、平台 8205 端口未对照，不能将 audit 退出 0 等同这些维度已验收。

逐条对照两个完整 Go 原始事件，测试集合相同，仅七项结果因本机 Redis 可用性变化而不同：`TestGCRABasicAllow`、`TestGCRAFallbackOnRedisDown`、`TestGCRAReset`、`TestGCRASmoothOutput`、`TestGCRAZeroLimit` 从 SKIP 变为 PASS；cache 包的 `TestCacheContract2_ListAndLockParity/redis`、`TestCacheContract_MemoryMatchesRedis/redis` 从 PASS 变为 SKIP。前者首轮和后者第二轮均有连接失败及 Redis 不可用的明确跳过证据，内存分支仍通过。共七项变化、净增三项通过，不将任一跳过改记为通过，也没有修改产品测试或重放完成调用。

`delivery-integration-evidence/final-acceptance.json` 于 2026-12-02 13:35:21 +08:00 汇总通过：7,355 项清单与当前输入一致，九项静态及四个回归命令均退出 0，两个 native 的父测试及两个子场景各运行和通过一次、包通过一次，零失败/跳过；客户端当前文件和固定契约输入的 48 个指纹均与已验收合并结果一致，两份 JUnit 各 310 项、零 failure/error/skip。七项 Redis 变化及原始跳过原因逐项记录，未发现其他测试状态变化。该汇总只读取既有证据，没有重跑测试。

共享工作树的 `go build -mod=readonly ./...`、`make vet`、`make lint` 分别退出 0，耗时 84.64、80.82、45.62 秒。`make audit USER_SERVER_PORT=62400` 退出 2，在 i18n 门禁中断，不能记为整套 audit 通过。

固定提交快照的数据库预检、构建、vet 分别退出 0，耗时 2.27、50.73、37.66 秒；lint 退出 2，检出 `chat_visitor.go:796` 的空分支，以及 `websocket/hub.go:53/101` 的未使用字段和方法。从入站提交前的远端基线 `94697456c` 到固定快照，这两个文件没有变化；共享工作树的其他会话修改仍保留。证据为 `immutable-regression/server-lint.log` 和 `lint-baseline-provenance.json`。该失败不记为通过；两轮业务回归从已完成步骤后独立续跑，未重跑或覆盖既有构建、vet、lint 证据。

已定位 i18n 的当前孤儿词条为 `活跃`。将 HEAD 的完整门禁输入归档到隔离目录重新执行，同样退出 1，孤儿词条为 `会话已结束，感谢您的咨询`、`客服已接入，正在为您服务`、`活跃`；本轮代码提交没有修改任何门禁输入。九个语言包及聊天页面存在其他会话在途修改，因此未覆盖这些文件，也未放宽基线或扫描规则。证据为 `final-regression/audit-i18n-{diagnosis.json,head.log,head-result.json}`。

中断后的 18 项静态检查已单独逐项执行并全部退出 0，覆盖编码、SQL 凭据、假资产、nil、异步全局读取、裸 goroutine、seam、shell、安装身份、路由、自检、Vite、依赖和 SBOM。证据为 `final-regression/audit-remainder/results.json` 及各项日志。这些补跑不改变原始 `make audit` 的失败结论。

已有 `user-server/coverage/go-cover.out` 的覆盖率阈值门退出 0：44 个核心包，合计 50.7%，无低于既有底线；该文件并非本轮两次全套新生成的 profile，不能据此声称最终版本覆盖率已重测。默认凭据检查在隔离保留端口下跳过，未判断，不探测运行实例。

## 基线失败归因与最终输入迁移

早期固定快照的完整 Go 第一轮记录 22,791 PASS、124 SKIP、21 FAIL，161 个包通过、4 个包失败；输入指纹稳定。对改动前远端基线 `94697456c1db9ffdb7f9080326f01ee2c7edb27b` 单独运行相同失败用例，复现相同 21 项失败，证明这些失败不是本轮九项修复新引入。原始失败仍是失败，不能因基线归因改写为通过。证据见 `immutable-regression/results.json`、`regression-failure-triage/{provenance,results,failed-test-names}.json`。

隔离的 `acceptance-dependencies/` 修复候选完成上述 21 项定向复测，全部 PASS；QQ/WebSocket 两包另有 125 PASS、零失败。新增 QQ 方向契约覆盖群 @、群消息、私聊客户方向及机器人加入/移除系统方向，均同时断言字段与 Extra；旧基线记录父用例及五个子用例共 6 FAIL，修复候选通过。该候选构建、vet、lint 均退出 0。

九个语言包各删除三个无消费者翻译键：`客服已接入，正在为您服务`、`会话已结束，感谢您的咨询`、`活跃`。逐文件 JSON 解析和字节对照确认只删除指定三行，其余条目不变。没有增加虚假引用或修改 i18n 扫描规则。候选前端测试、分层及架构检查退出 0，ESLint 为 0 errors、6 warnings；候选 `make audit` 退出 2，停在 `bridge.ingest_max_body_bytes` 未接线，仍保留失败结论。证据见 `acceptance-evidence/{targeted-verification,locale-diff-verification,frontend-audit-results}.json` 及相应日志。

准备同步时发现远端已独立提交上述同类修复，以及无效参数退役和 battery 门禁修复；本地另有账号消息策略提交。因此最终采用保留双方历史的隔离合并，不重复覆盖远端代码。旧候选全套在首轮未完成时主动取消，退出 143（SIGTERM）；取消前仅构建、vet、lint 完成，分别为 26.99、23.00、31.19 秒。未完成全套及未执行的后续轮次不计通过，也不记为产品测试失败。进程归属及取消原因见 `acceptance-evidence/input-transition-{processes,cancellation}.json`。

早期固定输入上的真实 Go HTTP ↔ Python 契约已独立执行两轮，各 3 PASS、零失败，耗时 6.00、3.87 秒，源码指纹均稳定；证据见 `regression-failure-triage/results.json`。这些结果支持早期契约，不代替最终合并结果的两轮验证。

最初合并候选的构建、vet、完整 `make audit`、分层、架构及前端 lint 均退出 0；Go lint 退出 2，检出五处仅被旧测试引用的退役函数/变量。前端为 161 个测试文件中 160 个通过、1 个失败，1,403 项中 1,402 通过、1 失败；失败是账号策略引导使用了不允许的 `channels.*` 命名空间。全部八步源码指纹稳定，原始失败保留在 `final-integration-evidence/static-results.json`。audit 虽退出 0，但未核对对端 8205 端口；因无新覆盖率文件及本机 8204 服务，覆盖率与默认凭据检查均未判定。

## 合并后新增问题的隔离修复

账号策略提交已将生产路径切换到 `AccountMessageGate`，旧模块 gate 和账号匹配函数只剩测试引用。修复候选删除退役生产代码，将未映射、仓库不可用、解析错误、规范账号与租户冲突、独立智能体绑定的断言迁移到现用 gate；保留命名空间及未授权拒绝断言。没有用虚假调用消除 lint，也没有放宽门禁。账号引导改用既有 `navigationGuide.pages` 命名空间，并补齐中英文专用文案；原引导测试保持不变。

上述修复的定向验证：45 PASS、零失败/跳过，耗时 49.73 秒；Go lint 退出 0，64.01 秒；两组引导/账号策略前端测试退出 0，18.43 秒。验证前后源码指纹一致。证据为 `integration-gate-repair-evidence/results.json` 及各项日志。

最初合并候选完整首轮最终退出 1：22,811 PASS、117 SKIP、52 FAIL，160 个包通过、35 个包跳过、5 个包失败，2,275.83 秒，`source_changed: []`。后继 gate 修复候选首轮退出 1：22,816 PASS、117 SKIP、42 FAIL，162 个包通过、35 个包跳过、3 个包失败，2,518.09 秒，`source_changed: []`。两次都因首轮失败停止，没有第二轮或后续 native 契约。原始结果、失败和跳过分别保存在两个证据目录的 `regression-results.json` 及首轮日志。早期单次读取归因材料仍保留，不能代替这些完整结果。

QQ 修复仅为已解析的三类客户消息和两类机器人系统事件同步顶层与 Extra 方向。端到端正例显式设置规范账号的回复智能体及群聊/私聊开关，生产默认关闭策略保持不变。未绑定账号与关闭策略的负例改为断言不调用模型且无出站；跨租户收件、认领及无租户拒绝断言保留。发送授权负例使用真实有效的规范账号和策略，通过另一账号的能力绑定触发出站拒绝，并保留“确实执行模型生成且没有出站落库”的断言。

第一次端到端复验为 20 PASS、3 FAIL、零 SKIP，112.03 秒；三个 QQ 正例仍超时。增加真实 gate 预检后，现有 C2C 用例在 1.81 秒因缺少 `platform_channel_accounts` 表明确失败。为夹具注册 PlatformChannelAccount 模型并创建平台账号到规范账号的明确映射，保留实际群聊/私聊 gate 预检，不假定两个命名空间的同号账号相同。最终方向及端到端定向复验 23 PASS、0 FAIL/SKIP，三个包通过，96.09 秒，源码指纹一致。证据 `integration-gate-repair-evidence/{end-to-end-results,qq-mapping-preflight-red,end-to-end-mapped-results}.json` 及对应日志。

后继 gate 修复候选八项静态检查全部退出 0，源码无漂移：build 250.64 秒、vet 254.12 秒、lint 141.34 秒、audit 264.14 秒、分层 4.74 秒、架构 190.16 秒、前端 lint 18.46 秒、前端测试 117.05 秒。证据 `repaired-integration-evidence/static-results.json`；这些通过只对应旧冻结清单，不能替代当前最终静态验收。

## 最后消费契约与测试隔离验证

表归属登记补入 `platform_channel_accounts`。SageX、CS01/CS02、接管竞态和 MD05 等正例显式设置租户、命名空间、账号策略及匹配智能体，RAG 正例显式开启。原有模型零调用、零出站、接管锁和禁止重复回复等负向断言保留。`canonical-policy-samples` 初次为 12 PASS、4 FAIL，138.87 秒；修正 RAG 后 `canonical-rag-and-race` 为 25 PASS、零 FAIL/SKIP，两个包通过，137.14 秒，源码无漂移。

渠道分发夹具补齐真实 canonical 策略及平台映射，飞书正例声明 sender_type=user；抖音/TikTok 私聊发掘正例开启账号策略，保留双平台、重放和群聊负例。首轮 `dispatch-policy-contracts` 为 11 PASS、11 FAIL、零 SKIP，41.03 秒，源码无漂移。新增 canonical 表仅临时 AutoMigrate，未进入测试库逐例清理，导致后续用例渠道全局唯一键冲突；custom webhook 夹具另误用 channel 身份。

QQ、多渠道与 TG 的实际 NewTestDB 注册三张 canonical 表，移除 helper 临时迁移。custom 恢复派工创建真实平台账号及明确映射，使用 platform 命名空间。所有恰好一次、零触发、门控正向控制和恢复断言保持不变。`dispatch-isolation-and-recovery` 为 22 PASS、零 FAIL/SKIP，25.91 秒，源码无漂移。

QQ 旧事件测试的机器人加入/移除预期从 empty 改为 system，保留注入 self 输入及客户事件断言；全 QQ 包 `qq-official-direction-alignment` 为 57 PASS、零 FAIL/SKIP，0.95 秒，源码无漂移。上述定向证据统一在 `integration-contract-repair-evidence/`，不替代最终两轮全套。

## 远端前移与最终静态入口

消费契约候选八项静态全部退出 0，源码无漂移：build 24.22 秒、vet 18.25 秒、lint 20.96 秒、audit 79.37 秒、分层 0.79 秒、架构 70.06 秒、前端 lint 28.25 秒、前端测试 225.42 秒。其任务最终因远端前移主动取消而退出 143，首轮全套未完成，后续契约及第二轮未执行；取消原因与进程归属见 `contract-integration-evidence/superseded-by-remote.json`。

新远端增加的发布入口测试覆盖完整门禁通过、业务断言失败和即使显示通过但进程非零退出三种情况，使用 fake git/make/go/ssh/scp，构建替身在生成产物前退出，网络调用被拒绝。只运行 `bash deploy/deploy_api_test.sh`，不运行真实发布命令。该检查及其余八项静态均已通过，后续两轮完整回归已在相同冻结输入上完成。

## 原缺陷的红绿证据

| 项目 | 修复前 | 修复后分项验证 |
| --- | --- | --- |
| C01 | 真实 SQLite scope 变化后队列不可见且发送替身再次调用；`client-red-c01.*` | 身份迁移、序号、跨账号拒绝和重启测试；`client-green-c01.*`，最终以严格渠道契约及全套模拟为准 |
| C02 | 50 条未决前缀令第 51 条 ACK 饥饿；`client-red-c02*` | 公平轮转、重启、claim CAS 和终态证明测试；`client-green-c02-c04.*` |
| C04 | 本机跨源重定向接收测试认证头 | GET/POST 五种状态码共 10 个真实 HTTP 用例，目标无认证请求；最终完整模拟包含全部用例 |
| S01/S03 | 不同账号的最后消息、锁和内容窗口相互抑制；`server-ingress-red.log` | `server-ingress-green.log`、身份/补触发/防抖/批次与空账号回归 |
| S02/S04 | 交换或缺失 fence 被接受，旧创建时间抹去新租约；`server-outbound-red.log` | `server-outbound-green.log`，逐条 fence 与活跃租约断言通过 |
| S05 | 实际 HTTP 日志捕获七类测试私有值；`server-logs-red.log` | `server-logs-green.log`，私有值消失且响应仍完整 |
| heartbeat | 缺少可信 identity；`heartbeat-identity-red.log` | `heartbeat-identity-green.log`，9 个顶层及 3 个子用例通过；识别码轮换身份不变 |
| W01 | direct/事务/history 均未保存安装，第二实例序号冲突；`server-ingress-installation-red.log` | 身份字段落库、同安装拒绝、跨安装允许及真实 PostgreSQL 索引回归 |
| W01-DEP-01 | 固定连接逐句执行真实 SQL，中途失败后索引消失且列残留；`w01-sql-atomicity-red-verified.log` | `w01-sql-atomicity-green.log`，三个顶层迁移用例连续两次通过 |

渠道测试曾错误使用未注册的 `personalwx`；该夹具失败不作为产品红测。中间放宽渠道归一化的结果已撤回，最终严格保持 `personal_wx`。W01 依赖审查中的“缺陷仍存在”测试也不作为修复通过证据。

## 执行入口

客户端在 `wechat-companion/` 执行：

```sh
/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/wechat-locked-venv/bin/python -m ruff check .
uv lock --check --offline
/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/wechat-locked-venv/bin/python -B scripts/simulate_tests.py --junitxml=结果路径.xml
```

服务端通过安全包装器注入测试密码，日志遮蔽凭据；测试 PostgreSQL 限 `127.0.0.1:8217`，不使用生产数据库。最初合并候选入口为：

```sh
python3 /private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/companion-audit-fixes-20261202/verify-final-integration.py static
python3 /private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/companion-audit-fixes-20261202/verify-final-integration.py regression
```

历史 gate 修复候选使用 `verify-repaired-integration.py`，消费契约候选使用 `verify-contract-integration.py`，均已结束或取消。当前最终候选使用 `verify-delivery-integration.py freeze` 固定输入。初始任务 `sh_2350df62400150FQBWJAtDyd4g` 完成九项静态、完整首轮及 native 首轮后，因验证驱动错误要求总 PASS 数为 1 而退出 1；实际父测试及两个子测试各运行且通过一次，产品命令均退出 0。原始结果和错误保留。

仅修改证据目录外的验证驱动，将判据改为父测试、rotation、optional_account 的 run/pass 事件各恰好一次、包通过一次且无失败/跳过，并验证缺场景、重复父运行、失败、跳过和缺包通过五种离线反例均被拒绝。未更改冻结产品/客户端/native 输入。恢复记录为 `delivery-integration-evidence/native-count-recovery.json`；任务 `sh_2352d00620018n8yOxKiHItq7A` 使用 `regression-round2` 接续第二轮完整 Go 与 native，最终退出 0，不重放已完成首轮，不覆盖既有日志。

早期快照曾使用 `immutable-validation.py --resume-tests` 在核对指纹后续跑；原 lint 及完整 Go 失败仍保留。最终输入已迁移，不重启旧快照或已取消候选的流水线，也不覆盖其结果文件。

两轮全套分别启动独立进程，命令为 `go -C 固定快照/user-server test -mod=readonly -json ./... -count=1 -p=1 -timeout=1800s`。早期隔离候选用 Go overlay 还原暂存内容并隐藏无关未提交 Go 文件；后续全套使用隔离工作树的完整冻结输入，并在提交后核对源码一致。共享缓存的旧测试不以同一进程 `-count=2` 替代两个独立回归进程。

## 失败记录和未覆盖边界

最早完整整合服务端退出 1，记录 22,827 PASS、124 SKIP、6 FAIL（含父测试），不能计入最终通过。六个失败来自竞争锁旧键及三个旧媒体策略夹具；修正后定向连续两次共 18 个测试结果通过，完整回归须从最后代码重新执行。

一次独立候选 `-count=2` 在 120 秒外层时限被 SIGTERM 中断。中断前发现未纳入的 customer 夹具身份，以及第一次运行通过、第二次因共享缓存重复命中的旧用例；该执行同样不计为通过。已保存 `final-ingress-review/interrupted-count2.jsonl`，补齐必要身份依赖后使用独立进程复验。

Graphify 的默认 Python 曾缺少模块，随后找到已安装的 Python 3.10 环境。客户端知识图重建返回成功，耗时 6.05 秒，证据为 `final-regression/client-graphify-result.json`。产品仓第一次重建在 3,600 秒后超时；第二次限定为 6,327 个项目源码文件，快照准备耗时 2.58 秒，重建仍在 1,800 秒后超时，退出 143。两次均未推广生成图；第二次日志为空且未执行到源码回查，不能记为重建成功或源码稳定。证据见 `final-regression/graphify-owned-result.json` 及原始超时记录。尚未运行 Windows 原生控件和收件端验收、EXE 烟测、实际 CI 或生产检查。没有真实微信发送或生产部署。

服务重启后的首次预检遇到 Go 标准库解析错误，未进入数据库或业务测试，不计为一次回归。所列目录实际存在，独立 `go list` 随后全部成功；没有修改源码、清理全局缓存或重装工具链。失败日志和恢复探针保留在 `final-regression/restart-toolchain-failure/`，重新执行预检后才开始最终全套。

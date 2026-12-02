# 微信伴侣整改验证记录

日期：2026-12-02。当前状态：客户端最终两轮和服务端独立候选两轮通过；服务端最终全套回归执行中，本文件尚不是整体验收通过结论。

## 证据位置

本轮证据根目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/companion-audit-fixes-20261202/`。

客户端修复提交为 `be3ef1b9339ab80884e8514a3df2e7de500fcd23`，整合远端 Windows 测试隔离提交后的最终代码版本为 `442f331bc0c032128d527c89372d52e26e04be7d`。合并保留双方历史，只改动三个测试文件，`src/` 与 `scripts/` 相对修复提交无变化；合并后重新执行两轮完整标准模拟，执行前后的 48 个 Python 文件指纹一致。服务端入站最终提交为 `f94668964c3e522c87ee25d5643cb662bcdad9d1`。新的完整回归固定产品仓 `75a9b76a0af5d10d8538b6b49a35b75c38ee6e94` 与客户端 `619de07658bbaa4d6c67b8a769e6407ca066861e`；后两次提交仅增加报告和计划，没有进一步修改产品源码。

## 最终两轮

| 验证 | 第一轮 | 第二轮 | 证据 |
| --- | --- | --- | --- |
| 客户端合并后完整标准模拟 | 310 项，0 failure/error/skip，27.30 秒 | 310 项，0 failure/error/skip，33.63 秒 | `final-regression/client-merged/round{1,2}.xml`、`.log`、`results.json` |
| 服务端独立候选定向回归 | 418 PASS，0 FAIL/SKIP，87.86 秒 | 418 PASS，0 FAIL/SKIP，51.23 秒 | `final-ingress-review/focused-round{1,2}.jsonl`、`validation-results.json` |
| 服务端全部 Go 包 | 固定提交的独立快照执行中 | 顺序执行 | `immutable-regression/server-round{1,2}.jsonl`、`results.json` |
| 真实 Go HTTP ↔ Python 契约 | 固定双方提交后待执行 | 顺序执行 | `immutable-regression/native-round{1,2}.jsonl` |

客户端 pytest 显示每轮 296 passed、14 subtests passed，JUnit 合计 310；不能把两种计数相加。最终 Ruff 与 `uv lock --check --offline` 均退出 0。

独立候选的全部 Go 包构建退出 0，耗时 54.96 秒。候选 SHA-256 为 `4a23552448f2a50be886c780056850a7def6016cf61ff3da024fe0f3842aec3d`，提交后核对与实际提交 diff 一致；候选通过不替代最终两轮全套结果。

共享工作树第一轮完整 Go 执行退出 0，22,837 PASS、124 SKIP、零 FAIL，165 个包通过；但执行前后 11 个 Go 文件指纹变化，流水线按预设规则退出 1，尚未执行后续契约和第二轮。该轮保留为整合观察证据，不计入稳定版本的最终两轮验收。新流水线使用分离 HEAD 的产品工作树和客户端提交归档，固定全部 Go、Python 及契约输入，逐步核对指纹；原共享目录及其他会话修改保持原样。旧证据位于 `final-regression/server-round1*`，新快照及版本清单位于 `immutable-regression/snapshot.json`。

## 最终静态检查

共享工作树的 `go build -mod=readonly ./...`、`make vet`、`make lint` 分别退出 0，耗时 84.64、80.82、45.62 秒。`make audit USER_SERVER_PORT=62400` 退出 2，在 i18n 门禁中断，不能记为整套 audit 通过。

固定提交快照的数据库预检、构建、vet 分别退出 0，耗时 2.27、50.73、37.66 秒；lint 退出 2，检出 `chat_visitor.go:796` 的空分支，以及 `websocket/hub.go:53/101` 的未使用字段和方法。从入站提交前的远端基线 `94697456c` 到固定快照，这两个文件没有变化；共享工作树的其他会话修改仍保留。证据为 `immutable-regression/server-lint.log` 和 `lint-baseline-provenance.json`。该失败不记为通过；两轮业务回归从已完成步骤后独立续跑，未重跑或覆盖既有构建、vet、lint 证据。

已定位 i18n 的当前孤儿词条为 `活跃`。将 HEAD 的完整门禁输入归档到隔离目录重新执行，同样退出 1，孤儿词条为 `会话已结束，感谢您的咨询`、`客服已接入，正在为您服务`、`活跃`；本轮代码提交没有修改任何门禁输入。九个语言包及聊天页面存在其他会话在途修改，因此未覆盖这些文件，也未放宽基线或扫描规则。证据为 `final-regression/audit-i18n-{diagnosis.json,head.log,head-result.json}`。

中断后的 18 项静态检查已单独逐项执行并全部退出 0，覆盖编码、SQL 凭据、假资产、nil、异步全局读取、裸 goroutine、seam、shell、安装身份、路由、自检、Vite、依赖和 SBOM。证据为 `final-regression/audit-remainder/results.json` 及各项日志。这些补跑不改变原始 `make audit` 的失败结论。

已有 `user-server/coverage/go-cover.out` 的覆盖率阈值门退出 0：44 个核心包，合计 50.7%，无低于既有底线；该文件并非本轮两次全套新生成的 profile，不能据此声称最终版本覆盖率已重测。默认凭据检查在隔离保留端口下跳过，未判断，不探测运行实例。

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

服务端通过安全包装器注入测试密码，日志遮蔽凭据；测试 PostgreSQL 限 `127.0.0.1:8217`，不使用生产数据库。最终全套入口为：

```sh
python3 /private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/companion-audit-fixes-20261202/immutable-validation.py
```

完成上述静态检查后，使用同一入口的 `--resume-tests` 模式核对初始指纹及已有四步结果，再顺序执行两轮全套和契约；原 lint 失败仍保留在结果清单中。

两轮全套分别启动独立进程，命令为 `go -C 固定快照/user-server test -mod=readonly -json ./... -count=1 -p=1 -timeout=1800s`。早期隔离候选用 Go overlay 还原暂存内容并隐藏无关未提交 Go 文件；最终全套使用完整已提交工作树。共享缓存的旧测试不以同一进程 `-count=2` 替代两个独立回归进程。

## 失败记录和未覆盖边界

最早完整整合服务端退出 1，记录 22,827 PASS、124 SKIP、6 FAIL（含父测试），不能计入最终通过。六个失败来自竞争锁旧键及三个旧媒体策略夹具；修正后定向连续两次共 18 个测试结果通过，完整回归须从最后代码重新执行。

一次独立候选 `-count=2` 在 120 秒外层时限被 SIGTERM 中断。中断前发现未纳入的 customer 夹具身份，以及第一次运行通过、第二次因共享缓存重复命中的旧用例；该执行同样不计为通过。已保存 `final-ingress-review/interrupted-count2.jsonl`，补齐必要身份依赖后使用独立进程复验。

Graphify 的默认 Python 曾缺少模块，随后找到已安装的 Python 3.10 环境。客户端知识图重建返回成功，耗时 6.05 秒，证据为 `final-regression/client-graphify-result.json`；产品仓重建仍待结果，不将启动等同成功。尚未运行 Windows 原生控件和收件端验收、EXE 烟测、实际 CI 或生产检查。没有真实微信发送或生产部署。

服务重启后的首次预检遇到 Go 标准库解析错误，未进入数据库或业务测试，不计为一次回归。所列目录实际存在，独立 `go list` 随后全部成功；没有修改源码、清理全局缓存或重装工具链。失败日志和恢复探针保留在 `final-regression/restart-toolchain-failure/`，重新执行预检后才开始最终全套。

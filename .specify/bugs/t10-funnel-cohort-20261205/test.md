# Bug Verification: T10 cohort 与 T10/T11 展示候选

- **Slug**: t10-funnel-cohort-20261205（交接指定，从上下文沿用）
- **Tested**: 2026-12-05
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial

## Summary

局部后端和两个授权页面的候选已写入。前端完成真实 RED/GREEN：最终 5 个文件 47 个用例通过、stderr 为空，局部 ESLint 零 warning；六个 Go 文件的格式、差异和四项轻量静态门均 exit 0，前端追加后后端哈希未变。没有执行 Go build、vet、test、全量前端构建或修复后线上复现，不能声称 Go 行为通过或关闭 T10/T11。没有提交、暂存、推送、部署、生产请求/写入、浏览器操作或再分子。

已区分三份旧版缺陷证据：24h GET 的 10900%；7d 页面截图的 7793.3%；17:36 同 7d GET 的 7780%。两个 7d 样本的滑动窗口采样时间不同，未将 1172/1170 差异判为不一致，亦未与 24h 混用分母。它们证明修复前症状，不是修复后验证。

转化页证据采用父会话已渲染并刷新后的 `online-conversion-funnel-rendered-20261205.snapshot.txt`、`online-conversion-funnel-refreshed-20261205.snapshot.txt` 和父已实际读回的 PNG。0 / 21 / 584 / 225 / 21 中顶部 0% 与线索详情 0.0% 为本次回归形状；ready 快照仍是旧 lead 页，已排除。后端 stage、分母、degraded 和意向过滤差异均仅作源码核对，没有生产请求。

## Candidate and evidence

- 工作树：`/Users/xiaofang/worktrees/hivemtk-t10-funnel-wt`
- 分支：`fix/t10-funnel-cohort-20261205`
- HEAD / 基线：`79677b9b5ac7980abef0db2ffe5f4113bf6a4745`
- 基线树：`9a0c46c03e6d00bedaf414e78df0d1ee5e427187`
- 候选未提交；最终预期范围为 6 个后端文件 + 7 个前端文件，合计 7 个修改、6 个新增；三个既有报告被忽略，未强制加索引。完整清单见 fix.md。
- 最终机器证据和逐文件 SHA-256：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/t10-funnel-static-20261205/final/results.json`
- 同目录 `1-gofmt.log`、`2-git.log`、`3-python3.log`、`4-bash.log`、`5-bash.log`、`6-bash.log` 为下表完整输出。

| Go file（相对 user-server/internal/） | SHA-256 |
|------|--------|
| `repository/observability_dashboard.go` | `6a09203b362ed82d918d9c676a6fb674659bcabea95e046f2777027bd80abe52` |
| `repository/observability_dashboard_repo_test.go` | `8b5e5bc9bd0110421f16f715dca16059924698d71fc2b52d514fa93bb3bc27bd` |
| `repository/observability_dashboard_funnel_test.go` | `eae3be58b78feab5981076ddd1fb0a22dcc3940cf120c5f0576b9cb16b8fefb2` |
| `service/observability_dashboard.go` | `8445c4868ed9a431bb890ea4b1be760f2283cea5b1a0a205a52e8541e2fbbac7` |
| `service/observability_dashboard_test.go` | `01195688ab04a8217a73325d0d225f83261ca365f1262f06371bb4b9df0fb570` |
| `service/observability_dashboard_funnel_test.go` | `be434a1aa31280dd47307dfb92b77fe5528cb62f19aee2af744d729aa4d0fd15` |

## Checks Performed

所有下述命令在任务工作树执行；未用静态门替代 Go 编译或行为验证。

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| 格式/语法 | `gofmt -l` 后跟上述六个文件，完整参数见 results.json | pass，exit 0 | 输出为空，含两个未跟踪的新测试文件 |
| 差异空白 | `git diff --check` | pass，exit 0 | 输出为空；新测试另由 gofmt 检查 |
| 层边界 | `python3 scripts/check-layer-boundary.py` | pass，exit 0 | 扫描 1882 个非测试 Go，违规/基线豁免/新增均 0 |
| 架构 | `bash scripts/check-architecture.sh` | pass with baseline warnings，exit 0 | 有四条基线 warning，逐项归属见下节；不是零 warning |
| 裸协程 | `bash user-server/scripts/check_naked_goroutine.sh` | pass，exit 0 | 2733 文件，0 hit |
| GORM-only | `bash user-server/scripts/check-gorm-only.sh` | pass，exit 0 | 业务包 0 处 .Exec/.Raw |
| 关联与接口只读核对 | 搜索旧 `ObsDashFunnelStageRow`、Funnel 签名、FunnelConversion 及调用方 | reviewed | 生产调用方为本 Service；替身与旧综合 SQL 用例已适配，不构成编译通过证据 |
| 修复后线上/页面复现 | 未执行 | not-run | 用户明确禁止本会话生产请求和浏览器；新截图属于主会话修复前证据 |
| 新/旧 Go 行为测试 | 未执行 | not-run | 主会话 Go 槽被占用，并明确禁止本会话执行重型任务 |
| Go build / vet / golangci 类型分析 | 未执行 | not-run | 不抢槽，不将格式解析当作类型检查 |
| API 自动校验脚本 | 未执行 | not-run | `scripts/api_verify_full.py` 涉接口/DB，须主会话确认隔离目标及依赖后安排 |
| graphify 图重建 | 下节原命令 | blocked，exit 1 | 当前 Python 缺 `graphify`；未安装依赖或改共享环境 |
| 前端观测页 RED | 下节命令；原 Index.vue | expected-fail，exit 1 | 12 failed / 1 passed；直接复现 0% 隐藏、分母/支线/覆盖缺失 |
| 前端转化页 RED | 下节命令；原 List.vue | expected-fail，exit 1 | 9 failed / 2 passed；真零和 >100% 原本已通过 |
| 统计组件告警 RED | 新告警断言，-t 精确选择 | expected-fail，exit 1 | 1 failed / 11 skipped；字符串 — 违反 ElStatistic value 类型 |
| 前端最终组合 GREEN | 下节完整 5 文件命令 | pass，exit 0 | 47 passed；12.72s；stderr 为空 |
| 前端局部 lint | 下节完整 ESLint 命令 | pass，exit 0 | 四个改动 Vue/JS，输出为空，--max-warnings=0 |
| locale 静态契约 | 对比双语键/插值与 HEAD manifest | pass | 19 个非空同名键，占位一致；只追加自有 bundle，九语言和 zh fallback 不变 |
| 最终输入复核 | final-input-check.json | pass | 六个 Go 哈希及最终 GREEN 的七个前端文件/四个依赖配置哈希均匹配 |
| 全量前端测试/lint/build、浏览器 | 未执行 | not-run | 仅执行已授权的窄组件回归和局部 lint，不把 jsdom 断言当浏览器点验 |

本地 Spec-kit hooks 核对：任务工作树没有 `.specify/extensions.yml`；原产品仓该文件仅 `installed: [bug]`、`auto_execute_hooks: true`、`hooks: {}`，无前后置 hook 需要执行。未改其配置。

## Output Excerpts and baseline warnings

```text
跨层违规：命中 0 处；基线豁免 0；新增 0
check-naked-goroutine: 0 hit（扫描 2733 文件）
[gorm-only] ✓ 业务包 0 处 .Exec( / .Raw(
```

架构门四条 warning 均为 Service 小写 struct 缺独立 interface 的既有扫描结果。逐个用 `git show HEAD:<file>` 与工作树字节比较，四项均相同；本轮没有改这些文件，不扩权改写：

- `user-server/internal/service/webhook_wecomcs_puller.go`：`wecomCSService`
- `user-server/internal/service/channel_contract_test.go`：`stubPresetService`
- `user-server/internal/service/cards/card_short_link_sync_test.go`：`fakeShortLinkSyncService`
- `user-server/internal/service/cards/tiktok_short_link_generation_test.go`：`recordingShortLinkService`

graphify 重建按本地规则尝试原命令：

```bash
python3 -c "from graphify.watch import _rebuild_code; from pathlib import Path; _rebuild_code(Path('.'))"
```

```text
ModuleNotFoundError: No module named 'graphify'
```

初次输出：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/t10-funnel-static-20261205/graphify-rebuild.log`。前端最终写入后再次执行同一原命令，仍 exit 1、相同缺模块；完整证据为下节目录 `frontend-graphify-rebuild.{json,log}`。解除条件为主会话使用已装 graphify 的批准 Python 环境重建本候选；本会话不改共享配置或安装包。

## Frontend RED/GREEN evidence

所有前端证据位于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/t10-funnel-frontend-20261205/`；JSON 记录 cwd、命令、退出码及被测输入 SHA-256。Node v24.22.2，Vitest v4.1.12，使用仓内既有 jsdom/Vite 配置和 settle()，请求、渠道目录与图表均 mock，未修改超时或配置。

任务工作树原无 node_modules。先逐字比较本工作树与原产品仓的 package.json/package-lock.json，二者一致，再临时链接 `/Users/xiaofang/Documents/www/go/hivemtk/hivemtk-user/user-web/node_modules` 复用已有安装；未安装/升级依赖或改共享配置。收尾只移除本会话创建的符号链接，不删除或清理共享依赖/缓存；最终状态由 final-audit.json 记录。以后重跑前须按相同输入恢复依赖入口。

观测页 `red-final.{json,log}`：原源码 SHA-256 `1e14a3c75513f601fe375492be85839aa356e2890a6fa57d5ac6458633610c36`，13 个用例中 12 个按预期失败、1 个不封顶断言通过，非依赖/编译失败。转化页 `conversion-red.{json,log}`：原源码 SHA-256 `1c87b9865fc673c654d2a5c23a70cbcbe824951be09cd343b856a3e3b5dc3011`，11 个用例中 9 个按预期失败、2 个正分母真零/>100% 通过。

```bash
cd /Users/xiaofang/worktrees/hivemtk-t10-funnel-wt/user-web
node node_modules/vitest/vitest.mjs run tests/unit/observabilityDashboard_funnel_render.test.js --maxWorkers=1 --no-cache --reporter=verbose
node node_modules/vitest/vitest.mjs run tests/unit/conversionFunnel_undefined_ratio.test.js --maxWorkers=1 --no-cache --reporter=verbose
```

首次组合 GREEN 为 46 passed，但日志发现本轮 ElStatistic 传字符串 — 的类型告警，未作为最终无告警证据。按实际组件实现确认 formatter 接口，先追加告警断言并以 `-t '未知比值通过统计组件格式化接口'` 得到 1 failed / 11 skipped（`statistic-warning-red.{json,log}`），再保留 null value 并通过 formatter 显示。最终命令如下，结果为 5 passed / 47 passed、exit 0、stderr_empty=true；证据 `final-green.{json,log}`。

```bash
node node_modules/vitest/vitest.mjs run tests/unit/observabilityDashboard_funnel_render.test.js tests/unit/observabilityDashboard_route_render.test.js tests/unit/locale_catalog_contract.test.js tests/unit/conversionFunnel_undefined_ratio.test.js tests/unit/conversionFunnel_summary.test.js --maxWorkers=1 --no-cache --reporter=verbose
node node_modules/eslint/bin/eslint.js --max-warnings=0 src/views/observabilityDashboard/Index.vue src/views/conversionFunnel/List.vue tests/unit/observabilityDashboard_funnel_render.test.js tests/unit/conversionFunnel_undefined_ratio.test.js
```

ESLint 证据 `final-eslint.{json,log}` 为 exit 0、输出为空；locale 与被测输入复核见 `final-input-check.json`。本次新增观测页 13 个、转化页 12 个；既有 route 6 个、summary 5 个、locale 11 个，共 47 个。新增/改动的七个前端文件逐文件完整读取并审核，未触碰通知文件或无关注释。

| Frontend file（相对 user-web/） | 最终 SHA-256 |
|------|--------|
| `src/views/observabilityDashboard/Index.vue` | `fa1c7d57118e106a912be5e6e086d086297106303ae61c2246b0e45735e295a8` |
| `src/views/conversionFunnel/List.vue` | `a63505839b01d253b2c21406552fa14b653c8c48a106b4f0f93aa8e98252d4a3` |
| `tests/unit/observabilityDashboard_funnel_render.test.js` | `a3c3d469133a6a51b4f0ad49a8a58da3effa9aa3d53b1ee3d3c679eeeccdf1af` |
| `tests/unit/conversionFunnel_undefined_ratio.test.js` | `f363fe40e6a3b8ea41bf75ef0aae1465077543ce6c3bf842e38548a0fb264f60` |
| `src/i18n/resources.json` | `cc8531a6fe63d579955883e5c0a8349e1543d88aa637e587f285d4996344cb0b` |
| `src/i18n/locales/observabilityFunnel.zh.json` | `630b97b10658e0cd342ccdde0e87a700088aca32169d7d5aede26106eb489a46` |
| `src/i18n/locales/observabilityFunnel.en.json` | `7ab2a71f524bdbd4b03741d8051f763b527807ea98f88de66632aa21fccb27af` |

所有测试是本地合成输入的组件证据；不会把 109/110 或 0/225 断言当成修复后生产统计。观测页需与本候选后端新 cohort 合同配套集成，不能仅靠旧后端的独立节点比例证明累计口径正确。转化详情虽固定窗口，仍为分开的查询，不保证数据库快照一致；详情 rate 来自后端，未重算或截断。意向汇总/详情的类型过滤差异维持原业务，已在 assessment 写明。

## Main-session minimum Go commands

以下全为待执行，非本轮输出。主会话先处理当前 Go/GCRA 队列、取得重型槽并确认候选归属，再在同一已审查文件树中串行运行。预算包装器会设置 GOMAXPROCS=2；`-p 1` 限制包并发，不能用 `-run` 伪称没有编译整个大包。

前提：仓库要求的 Go 工具链及已有共享模块缓存；本候选零新依赖。repository 用例需要专用 PG 测试实例和测试库安全门认可的 `POSTGRES_TEST_*` 或 `POSTGRES_TEST_DSN`，默认专用端点 `127.0.0.1:8217`（或已声明的 `USER_POSTGRES_TEST_HOST_PORT`）。工作树不复制密钥；由主会话注入现有授权测试环境，不连接业务/生产端口、不展示口令。DB 环境失败须单独报告，不能记为测试通过。

```bash
cd /Users/xiaofang/worktrees/hivemtk-t10-funnel-wt/user-server
bash ../scripts/check-build-budget.sh go test -p 1 -count=1 ./internal/service -run '^(TestDashboardFunnel_|TestDashboardSnapshot_|TestFunnelConversion_|TestSnapshot_)'
bash ../scripts/check-build-budget.sh go test -p 1 -count=1 ./internal/repository -run '^(TestDashboardFunnelRepository_|TestObservabilityDashboardRepo_)'
bash ../scripts/check-build-budget.sh go build -p 1 ./internal/repository ./internal/service ./internal/controller ./internal/router
bash ../scripts/check-build-budget.sh go vet -p 1 ./internal/repository ./internal/service ./internal/controller ./internal/router
```

前两条覆盖新增用例、nullable 百分比、既有 Snapshot 其他段、综合仓储 SQL；后两条覆盖修改接口的直接使用方及 HTTP 装配依赖。`-count=1` 确保依赖 DB 的用例实跑。它们是本候选最小验证集，不代替最终组合所需 `make audit/lint/vet/test-go` 和其他适用 CI 门。Go 测试源码先于实现写入，但本会话未执行 Go red/green，不能称 Go 回归已通过；已执行的前端 RED/GREEN 与之分开记账。Go slot3 等既有队列由父会话接收自动结果并继续调度，本会话不轮询或重跑。

## Residual Risks

- 尚无类型检查、Go 行为运行和修复后复现证据；应先 hold。
- API 有意更正 count、conversion、顺序；conversion 从数值变为 nullable，外部消费者需按新口径审查。
- 两个授权页面已有窄组件通过证据，尚无全量前端门、真实浏览器布局和修复后线上点验；不把组件 GREEN 等同整体产品验收。
- best-effort 观测可能丢失，严格关联会暴露历史缺键，partial 的已证实计数只是下界；不能解释为真实业务失败率。
- 大租户长窗口需要主会话在隔离环境检查读量和内存，不通过截断来假装完整；当前没有性能测试数据。
- graphify 环境阻塞及四条已确认的基线 warning 已记录归属和解除条件，无扩权清理。

## Recommendation

将本工作树的完整 6 后端 + 7 前端文件和三个既有报告交主会话审查、调度 Go 验证。整体状态仍 partial；在后端运行、组合构建与页面验收齐备前，不提交未经 Go 验证的代码、不合主干、不推送部署、不关闭 T10/T11。主干若较基线前进，应在主会话控制下重建已接受主干与候选的组合，并按受影响范围补测；resources.json 只串行合并自有 bundle，不覆盖通知候选。没有自行追逐新主干或轮询父会话。

## 父会话验证进展 — 2026-12-05

上文 `not-run`、未提交及 hold 结论仅记录子会话交接阶段，后续已取得以下证据，未改写原始阶段记录。

| Check | Input / Evidence | Result | Boundary |
|-------|------------------|--------|----------|
| 后端相关回归 | `deb2314be8b56e069839014b64d38c2be7b3e64f`；隔离真实PG、服务及仓储 | 28顶层、60通过事件，零失败/跳过 | 相关选择集，不是产品Go全量 |
| build / vet | repository、service、controller、router | 两阶段退出0 | 覆盖新签名使用方 |
| 所选静态门 | API strict、层边界、租户写、seam、异步全局读、测试nil、i18n、编码 | 八门退出0 | 不是完整 `make audit` |
| 前端组合 | `deb2314be` 的13文件 | 103通过、零失败/待定 | 新图表测试加入前 |
| 图表回归 | `549d27061aabeba4c1bafa674b43bcd300413ccc` | 旧实现3失败/1通过；修复后14文件107通过，9文件ESLint零告警 | 真实ECharts SVG SSR；独立复核各级发现为零 |
| 浏览器组件 | 实际组件/依赖和合成API | 完整、空、未知、真零、增长比值、阶段切换通过；七条明细请求均固定同一观察窗 | 零生产请求；不替代完整路由/线上链路 |
| 完整前端构建 | 精确 `549d27061` 的独立临时工作树 | `npm run build` 退出0，703产物，入口完整，PWA生成，原候选未变 | 保留6288个未使用词条 warn-only；非全量测试/lint |

当前 ACK 回归还覆盖 skipped 的旧批量事件：`legacy_batch=true` 不会冒充成功，也不会静默排除覆盖缺口；缺逐消息翻转证据时按未归属/未知处理。原 partial 浏览器夹具违反后端合同，已排除并修正重验；夹具硬编码流失率不作为后端计算正确的证明。

完整记录在外层 `internal-docs/t2-acceptance-20261205/funnel-combination-deb2314be-backend-20261205-1907-verification.json`、`candidate-static-20261205-2001-funnel-verification.json`、`funnel-combination-deb2314be-frontend-20261205-1905-verification.json`、`funnel-chart-layout-green-20261205-verification.json`、`funnel-chart-layout-independent-review-20261205.json`、`funnel-candidate-browser-20261205-verification.json`、`funnel-full-frontend-build-20261205-verification.json`。当前前端生产文件与测试哈希以图表GREEN记录为准，替代上文早期子会话哈希。构建标识为 `549d27061-1796475244232`。

最小Go门及独立候选构建已完成，不再因这些旧缺口 hold；最新主干组合和实际主干回归尚待运行。大租户长窗口资源、完整前端/产品Go门、自然消息及真实模型证据、适用线上回归和最终Python3.10 Graphify仍开放。候选局部通过不关闭T10/T11或整个审计。

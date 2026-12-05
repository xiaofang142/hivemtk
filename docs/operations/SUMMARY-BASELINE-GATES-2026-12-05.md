# 群聊摘要任务的独立基线门修复交接

日期：2026-12-05。基线为已验收本地 master `c6010905e287a5cc9cecc2fedaad942a652e961f`。

分支：`fix/summary-baseline-gates-20261205`。工作树：`/Users/xiaofang/worktrees/hivemtk-summary-baseline-gates-wt`。本任务只交付候选提交，由主会话验证最终组合并集成。

## 修复与提交

| 提交 | 根因与修复 |
| --- | --- |
| `40205130170b04a29971b5e62f53f4725020e7e8` | `b8f8aba16` 于 2026-12-03 将回复阈值正式改为群聊 20、单聊 2，模型、服务、迁移和前端已同步，兼容测试仍期待 1。本提交仅修正省略字段时的 DOM 与保存载荷断言，保留显式值 1，并补齐群聊输入边界断言。 |
| `97c05bcbebfb969b3c40e574d01880ca087bf7fc` | `/inbox/list` 仅一步且使用业务命名空间，违反既有导览不变量。改为筛选、会话列表、线程、刷新四步，扩展 `navigationGuide.pages.inboxList` 双语文案。线程说明通过 vue-i18n 链接复用摘要说明；补充双语解析断言及条件渲染检查映射，未放宽规范测试。 |
| `dd65f2a0e691680249daaa8c648785db44a49d1d` | `f360b412b` 已删除 MenuRouteAudit 的历史证据，磁盘与 Git 均无该族目录，A5 因过期登记失败。仅删除 `NOT_A_BATTERY` 的三行豁免，保留 A5 和过期登记反向自测，未创建占位目录。 |

代码差异共六个文件：渠道策略测试、导览注册表、导览测试、navigationGuide 中英文扩展及字节身份门。逐文件完整审核；未修改账号策略实现、主任务拥有的 inboxT10 文案、摘要组件或 Go 文件。

## 验证证据

基线先复现两个 Vitest 文件共 24 项中的 3 项失败，以及默认身份门的 MenuRouteAudit A5 失败。新增双语摘要说明断言先复现 2 项失败，再加入正式链接使其通过。

下列 npm 命令在 `user-web/` 执行，Python 命令在仓根执行；退出码均为 0。

| 检查 | 结果 |
| --- | --- |
| `npm run test -- tests/unit/onboarding_pageTours.test.js tests/unit/onboarding_moduleTour.test.js tests/unit/onboarding_driverHooks.test.js tests/unit/navigation_content_regression.test.js tests/unit/workflow_navigation.test.js tests/unit/channel_account_policy.test.js --maxWorkers=1` | 6 文件、59 项通过。 |
| `node node_modules/eslint/bin/eslint.js tests/unit/onboarding_pageTours.test.js tests/unit/channel_account_policy.test.js --max-warnings=0` | 定向 lint 零告警。 |
| `npm run lint:check` | 0 错误、2 条既有告警，未扩大基线。 |
| Vue 模板 AST 核对 | 四个导览锚点均唯一，位于 `.inbox-page` 内且无条件渲染祖先；静态核对，不代表浏览器点验。 |
| `python3 scripts/check-i18n-coverage.py` | 缺键 0、孤儿词条 0，九语言装配与回落相关测试通过。 |
| `python3 scripts/check-battery-identity.py --quiet-ok` | 默认源码、名字、产物、归属轴全部执行；23 枚驱动、41 枚候选、23 族产物、22 族磁盘归属，0 项不合格。 |
| `python3 scripts/check-battery-identity.py --selftest` | 59 格、0 失败，包含 T24 过期豁免反向控制。 |
| `python3 scripts/menu-route-role-audit.py --self-check` | 41 枚控制、0 失败。 |
| `python3 scripts/check-text-encoding.py` | 最终复验不可读路径 0，UTF-8、替身字符增量、双重编码及过期基线问题均为 0。 |

两条 lint 告警分别为 `user-web/scripts/e2e/ux_journey.mjs:53` 的 `teardownCreatedRecords` 和 `user-web/src/views/crm/List.vue:305` 的 `openCreate` 未使用。两个文件均与基线逐字节一致，本任务不接管。

工具版本：Node `v24.22.2`、npm `11.19.1`、Vitest `4.1.12`、ESLint `10.14.0`、Python `3.14.6`。依赖复用主仓 node_modules，临时软链接已移除，未提交依赖或产物。

原始输出保留于本工作树忽略目录 `.planning/2026-12-05-summary-baseline-gates/`，包括 `baseline-ui.log`、`baseline-battery.log`、`summary-guide-red.log`、`onboarding-green.log`、`lint-check.log`、`i18n-coverage.log`、`battery-green.log`、`battery-selftest.log`、`menu-route-selfcheck.log`、`inbox-selector-check.log`、`environment-and-warning-ownership.log`、`text-encoding-final.log`。

## 剩余限制与主会话交接

graphify 重建因环境缺少模块失败，未生成图谱。复现命令为：

```bash
python3 -c "from graphify.watch import _rebuild_code; from pathlib import Path; _rebuild_code(Path('.'))"
```

实际输出为 `ModuleNotFoundError: No module named 'graphify'`，退出码 1，见本地 `graphify-rebuild.log`。该基线也未包含 `graphify-out/`。后续在提供该模块的既有 Python 环境中重跑；本次未安装额外依赖或修改全局环境，不将图谱重建记为通过。

按委派范围，未运行 Go build/test/vet、数据库或生产操作、浏览器、完整 make audit、前端全量测试或生产构建；未更新 master、推送或发布。上述结果仅覆盖此候选及列明的定向检查，主会话继续负责与最新主干及摘要修复组合的验收、真实线上生成和 PNG 验证。

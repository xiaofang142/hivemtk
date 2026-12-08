# HiveMtk 测试规范（Go 后端 / Vue 管理端 / 桥接扩展 / UI 真机）

> **触发条件**：选择提交、集成或发布检查，写测试、改测试基建、判断测试失败归属之前必读。
> 本文件 §1 是本仓验证分层的唯一事实源；协作与集成顺序见 [Git 规则](../contribute/GIT_RULES.md)。
>
> **权威源**（全部仓内实证）：
> - `scripts/check-architecture.sh`（CI 架构门禁，测试也受 §6 文件命名约束）
> - `user-web/vitest.config.js`、`../hivemtk-bridge/vitest.config.js`
> - `user-web/tests/unit/settle-helper.js`（组件测试等待基建）
> - `../hivemtk-bridge/test/*.test.js`（扩展侧 vitest 用例）
> - AGENTS.md 规则-1（UI 测试逐元素显式操作）
>
> 版本：v1.1 · 2026-12-05

---

## 1. 分层验证（提交、集成、最终验收）

按实际差异选择行；混合改动取涉及行的并集。每次提交保留快速反馈，集成验证最新主干与候选的组合，最终验收集中执行适用的完整检查。已有 CI 必需门禁继续执行。

| 改动 | 编辑与提交 | 进入主干的候选组合 | 最终验收或发布前 |
|---|---|---|---|
| 纯规则、文档 | `git diff --check`、人工审查规则一致性；具名暂存后在仓根运行 `python3 scripts/check-md-links-offline.py .` | 核对最终差异、链接与规则引用；相同输入复用已有结果 | 文档门即可，不启动产品构建、数据库或发布 |
| Go 源码、测试 | 在 `user-server/` 对改动文件查 `gofmt -l`，对受影响包运行 `go build`、`go vet`、相关 `go test` | 扩到依赖方与受影响集成链路；仓根运行 `python3 scripts/check-layer-boundary.py` 及适用架构检查 | 仓根 `make audit`、`make lint`、`make vet`、`make test-go`，并在 `user-server/` 运行 `go build ./...` |
| 管理端 `user-web/src/**` | 在 `user-web/` 运行 `npm run test -- <相关测试路径>`，对改动源码运行 ESLint | 覆盖依赖组件、请求层、路由与共享能力；涉及页面按 §4 点验 | 在 `user-web/` 运行 `npm run test`、`npm run lint:check`、`npm run build`；ESLint 错误为零且 warning ≤ 80，不扩大基线 |
| 扩展 `../hivemtk-bridge/**`（私有仓） | 在扩展目录运行相关 vitest 用例及改动文件 lint | 覆盖受影响渠道、共享协议和 ack 链路；fixture 按 §5 核对 | 在扩展目录运行 `npm run test`、`npm run lint`；发布构建按发布链执行 |
| `embed-sdk/**`、`packages/**` | 运行相应包已有脚本中的语法、lint、相关用例 | 覆盖管理端消费者与嵌入边界 | 运行受影响包完整测试和构建，以及消费者相关回归 |
| 构建、测试配置、依赖、公共基础、迁移 | 检查语法与直接受影响用例 | 无法可靠界定影响时，在进入主干前执行受影响产品面的完整检查；迁移验证独立测试库的升级与兼容 | 针对最终组合完成适用集成、迁移与发布检查 |

### 1.1 影响与失败判定

- Go 包路径与测试选择以实际调用、导入和接口依赖为准；`-run` 只筛用例，不缩小包的编译范围。注释清理也要检查语法、非注释 token、必要机器指令和许可保留，再按影响执行测试。
- API 入参、响应、鉴权或写入行为变化时，在仓根运行 `python3 scripts/api_verify_full.py` 核对入参、返回、预期与 DB；纯文档不触发。
- 快速检查以数分钟反馈为目标，持续统计 P95；耗时长的完整回归集中排队。不得以追求速度为由缩小有证据表明会受影响的检查。
- 本轮引入或影响验收的失败须修复并复验。无关基线、他人在途变更或环境阻塞记录复现、影响、归属和解除条件；候选仍被阻断时不集成。未执行、跳过和环境失败均不得写成通过。

### 1.2 结果复用与资源预算

- 证据关联提交/文件树、命令、工具版本、依赖、配置、环境与结果。相同文件树和相关输入的 fast-forward 可复用结果；只有提交 SHA 改变不要求重跑。主干变化后检查相关输入，变化的影响范围必须补测；无法判定则扩大检查。
- 共享 `GOCACHE` 和已有依赖缓存。纯 Go 单测可使用工具的成功结果缓存；`-count=1` 禁用测试结果缓存，不会清编译缓存。数据库、网络和外部状态相关用例必须实跑，可用 `-count=1` 明确禁用结果缓存；使用独立测试实例，不连接业务库。
- 全机重型构建/测试默认一个槽，按 `AGENTS.md` 规则 0c 先检查其他会话进程并使用既有预算包装器。高负载采用 `GOMAXPROCS=2`、`-p 1`；其他会话继续编辑与轻检查，不抢锁、清缓存或终止他人进程。
- 同一最终候选已完成适用完整检查时，后续发布复用相同源码、依赖与构建配置的产物；环境 smoke、迁移及外部状态检查仍在目标环境执行。相关输入改变后重新验证或构建。

---

## 2. Go 后端测试

### 2.1 主流写法（仓内实证：1916 个 `*_test.go`）

- **标准库 `testing` 为主**：用 testify 的仅 56 个、table-driven（`tests := []struct`）102 个。
  ⇒ 新测试**默认标准库**，除非所在包已统一用 testify，跟随局部风格。
- 函数名 `Test<Subject>_<Condition>`，如 `TestAbExperiment_AssignStable`、
  `TestAbExperiment_AssignBalance1000`。
- 断言用 `t.Fatalf`，**错误消息写中文**，说清「期望什么、实际什么」。
- 用测试名称、场景输入和断言表达行为与边界，不新增说明性注释或文档字符串。
- service 测试 import `hivemtk-user/internal/pkg/testutil` 基建 + repository stub 替身
  （Service 可 Mock Repo 正是五层架构可测试性的体现）。

### 2.2 DB 门禁测试（重要，别误判）

需要 Postgres 的测试会走安全门，**环境缺 `POSTGRES_TEST_PASSWORD` 时直接 fail-closed**：

```
测试库配置未通过安全门（未发起任何连接）：test password is missing;
set POSTGRES_TEST_PASSWORD or POSTGRES_PASSWORD
```

出现该文案先按 `CLAUDE.md` §3.5 检查测试库配置，再运行受影响用例。逐项核对失败日志；门禁错误与其他失败可能同时存在，不能凭错误计数判定全部失败都来自环境。

### 2.3 与架构门禁的关系

测试文件同样受 `check-architecture.sh` [6/10] 文件命名约束的**豁免**：
含 `Test` / `Benchmark` / `Example` 的真测试文件不受 `_stub`/`_new` 等禁用后缀限制；
但 `[9/10]` 上下文透传规则**明确排除 `_test.go`**（测试替身实现的是第三方接口，不强制 ctx 首参）。

---

## 3. 前端测试（Vue 管理端）

### 3.1 配置口径（`user-web/vitest.config.js`，勿随手改）

| 项 | 值 | 纪律 |
|---|---|---|
| `environment` | `jsdom` | — |
| `globals` | `true` | 直接 `describe/it/expect` |
| `include` | `tests/unit/**/*.{test,spec}.{js,mjs,ts}` | 只跑 unit |
| `exclude` | `node_modules`、`dist`、`tests/e2e/**` | e2e 不走 vitest |
| `fileParallelism` | `true` | 并行恢复**前提**见 §3.2 |
| `testTimeout` | 15000 | **禁放大掩盖真悬挂** |
| `hookTimeout` | 30000 | 同上 |
| `coverage` | provider v8，include 仅白名单目录（`src/utils`、`src/api/{backup,order,securityAudit}.js`、`src/views/{backup,order,securityAudit}/**`） | 扩覆盖要同步白名单 |

`testTimeout`/`hookTimeout` 是 N-21（2026-11-12）为高负载防误杀确定性慢用例调的；
配套纪律是**用确定式等待排除假绿，不许靠放大超时**。

### 3.2 组件测试等待（并行恢复的前提）

所有组件用例必须用 `tests/unit/settle-helper.js` 的 `settle()` / `settleBody()`。
**禁止**裸 `flushPromises()` 与固定次数连刷（`for (i<10) await nextTick()`）——
前者等不到异步链尾，后者是猜次数，两者都是假绿来源，且破坏 `fileParallelism` 的安全性。

### 3.3 用例写法

- 一文件一主题，`describe('<组件/函数>')` + `it('<场景>')`，it 文案写**行为**不写实现。
- 接口层用 `vi.mock` 拦 `@/utils/request`，不要在单测里发真请求。
- 断言用户可见结果（DOM 文本 / toast 调用 / 路由跳转），不断言内部 state。

---

## 4. UI 测试（规则-1，最高优先级）

**任何 UI 测试 / 页面点验 / 回归验证，只允许用 ego-browser 对具体元素发显式操作。**

固定流程：`page.goto` → `page.snapshot()` 读语义快照 → **逐个明确指定**要点的按钮/要填的输入
（`ref=` / `css=` 精确到那一个元素）→ 看快照/文本/网络确认结果 → 下一个元素。

**硬禁止**：
- ❌ 自动枚举 + 循环点击：`document.querySelectorAll` 收集全部可点元素后 for 循环 click。
- ❌ 跑批器脚本：`run*.mjs` / `runall*.py` / `page.py` / `probe*.mjs`（历史已废弃，见到即删）。
- ❌ 定时任务式连续翻页、把一整页交互塞进一个自动循环。
- ✅ 允许的辅助：`page.snapshot()`、精确 `loc/ref` 点击与 `fill/selectOption/press`、
  `page.fetch`/curl 核对接口、构建/测试命令。
- ✅ **用 curl 或 `page.fetch` 调接口校验数据不算模拟点击**。

每完成一个元素/一页必须留**真实证据**：快照文本、接口状态码、toast 文案、截图路径之一。
无证据不得声称「已测/已修」。

### 4.1 浏览器工具链优先级

`curl`（公开内容）→ **ego-browser（主方案，复用登录态）** → browser-harness / chrome-devtools MCP
（仅 ego-browser 故障时回退，CDP 9223 / profile `/Users/xiaofang/chrome-main-profile`）→
playwright MCP（仅跨浏览器/mock/用户明确同意）。

禁止独立 profile、`--isolated`、临时浏览器、要求用户重新登录。

---

## 5. 桥接扩展测试（`../hivemtk-bridge/test/`）

- 同样 vitest，一渠道一文件（`channel-<platform>.test.js`）。
- **fixture 必须按真机 DOM 结构构造**：平台哈希类名（B站 `_Msg_*` / `_SessionItem_*`）、
  微博 `.name .hidden` 藏 uid、小红书卡片形态系统消息等，全部来自 ego-browser 真机读取。
  不许凭记忆写选择器 fixture（多轮实测教训：猜的选择器上线全不命中）。
- 覆盖要点：消息去重、系统消息漏斗、账号/会话 id 稳定性、风控限流、下行 ack 终态。
- 现网 DOM 变更后，先真机核对再改 fixture，并在提交信息里写实证依据。

---

## 6. 给 AI 编辑器的可判定约束

1. 按 §1 选择提交、集成和最终验收检查，保留命令、被测输入与真实结果；不把最终全量门绑定每次小提交。
2. Go 失败先 `grep "test password is missing"` 判是不是 DB 门禁，别把环境问题当代码 bug。
3. **不许**为让测试过去而放大 `testTimeout` / `hookTimeout`。
4. 组件测试必须用 `settle()` / `settleBody()`，**禁止**裸 `flushPromises` 与固定次数连刷。
5. UI 测试必须逐元素显式操作 + 每步留证据；**禁止**任何形式的跑批器/循环点击。
6. 新测试文件名不许撞 `check-architecture.sh` [6/10] 禁用后缀（`_v1`/`_stub`/`_new`/`_old`/`_bak`/`_copy`/`_2026-*` 等）；
   Go 测试文件以 `_test.go` 结尾。
7. 扩展 fixture 必须引用真机 DOM 实证，不许拍脑袋写选择器。
8. 接口层单测必须 mock，不发真请求。
9. 声称「已测/已修」必须附证据（快照文本/状态码/toast/截图路径之一）。

---

## 7. 深度参考

| 主题 | 文档 |
|---|---|
| 架构门禁 10 组检查全文 | `scripts/check-architecture.sh` |
| 五层架构 | `docs/architecture/GO_FIVE_LAYER_ARCHITECTURE.md` |
| 后端编码规范 | `docs/standards/BACKEND-CODING-STANDARDS.md` |
| 前端编码规范 | `docs/standards/FRONTEND-CODING-STANDARDS.md` |
| UI 点验规程 | AGENTS.md 规则-1 |

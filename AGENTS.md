# AGENTS.md — 所有 AI 编辑器通用入口（本仓最高规则摘要）

## 最高规则：全权自主推进，细分模块闭环后再继续，命名表达用途，代码自解释（2026-12-02 用户指令，2026-12-03 补充授权）

- 用户已授予全部执行权限：无需逐项请示、无需等待确认，可自行决定方案、创建/删除分支与工作树、改配置、装依赖、跑构建与发布、重启服务、清理产物。仅在不可逆且波及用户数据或生产环境的动作前留一次说明。
- 发现问题必须自动论证并处理，不得上报即止：先界定影响范围与根因，给出可验证的推断，再实施修复与验证；论证过程与结论写入对应仓库文档或任务清单，不靠口头描述。
- 不遗留任何问题：本轮触及的报错、告警、失败用例、失效链接、待办、临时脚手架、调试残留必须处理完或给出明确闭环结论；确因外部依赖无法解决的，记录阻塞项、复现步骤与后续触发条件，禁止用"已知问题"掩盖。
- 自主推进不等于降低标准：既有红线继续有效——不强推、不覆盖他人工作、不丢用户未确认的改动、不在未验证的情况下宣称完成。

- 所有任务每次只推进一个可独立验收的细分功能模块：从最新 `master` 隔离开发，完成模块验证并定向提交后立即合并到 `master`，再运行主分支回归验证。回归失败时留在当前模块修复并重复验证、合并和回归；通过后才选择并开始下一模块，不得积累多个模块再批量合并。验证范围必须与改动及受影响的集成链路相符。
- 开始前和合并前更新远端引用并核对主分支及工作区状态，保留已有改动；避免同一文件重叠编辑，只合并当前模块自己的提交。主分支发生变化时先同步并重新验证，冲突逐处审查，保留双方有效改动；禁止覆盖、丢弃其他会话工作或以强推解决冲突。模块提交已进入主分支、回归通过且工作区干净后，才清理对应任务分支或工作树。分支、合并、PR 与推送方式遵循本仓 Git 规则。
- 变量、常量、函数/方法、类型、包/模块、目录、文件及测试名称都必须直接、准确表达其用途、职责或行为；读者应能从名称和代码结构理解意图，不靠注释解释名称。
- 名称须在所属作用域内清晰，避免无业务含义的缩写，以及单独使用时含糊的 `data`、`info`、`temp`、`helper` 等泛名；必要时拆分职责或调整边界。新增和改动代码立即遵守；历史代码的系统性重命名遵循“注释清理验收后再模块化重构”的阶段顺序。
- 禁止新增或保留说明功能、流程、参数、返回值、历史缘由的行注释、块注释、文档字符串、TODO 和废弃代码；设计说明放独立文档。
- 编译器、解释器、构建工具实际执行的必要指令逐项核实保留，第三方许可与权属保全；普通说明不得借此豁免。
- 必须逐文件完整阅读、审核并明确修改；禁止脚本、正则替换或 AST 批处理清注释。只读盘点与验证可自动化。
- 全工作区第一阶段清理自有源码、测试、脚本、配置的说明性注释并保持行为；全部验收后才进入第二阶段，按模块改善命名、职责和可读性。不改写依赖、生成物、备份。
- 每完成一段可验证修改即定向提交，只提交自己的改动并保留其他会话工作；本规则优先于旧的注释要求和整任务一次提交约定。

> 本文件是**跨编辑器统一入口**：OpenCode / Codex / Cursor / Windsurf / Copilot / Claude 均读它。
> Claude 另外读 `CLAUDE.md`（更详细的版本，本文件与其冲突时以 `CLAUDE.md` 为准）。
> 深度规范见 `docs/standards/AI-EDITOR-CONTRACT.md`（AI 必须逐条遵守的契约）。
> **本文件只放"必须记住的硬规则 + 去哪查"，不放长教程。**

---

## 0. 先定位产品根目录（工作区根不是 git 仓，勿猜层级）

工作区根 `~/Documents/www/go/hivemtk` 是**普通目录、没有 `.git`**；用户端主产品仓是与其平级的
`~/Documents/www/go/hivemtk/hivemtk-user`（**独立 git 仓，非 submodule**）。真实代码
（`deploy/`、`user-server/`、`user-web/`、`skills/`）都在 `hivemtk-user/`。
工作区根也有一个 `deploy/`——那是平台侧另一套发布入口（`deploy.sh` + `deploy.conf`），
**不含判据文件 `deploy-api.sh`**（判据文件只在 `hivemtk-user/deploy/` 存在，2026-11-25 实测）。
`git rev-parse --show-toplevel` 从产品仓子目录跑会返回 `hivemtk-user` 本身，
`--show-superproject-working-tree` 为空；不要按 submodule 或旧的内层 `hivemtk/` 处理。

⇒ 拿“应用根目录”必须**从产品仓目录向上查找判据文件**；工作区根没有 `.git`，
不再使用 `git rev-parse --show-toplevel` 拼接旧内层目录的兜底：

```bash
# 在产品仓任意目录（含 user-server/、docs/）启动时运行：
APP=$PWD
while [ "$APP" != "/" ] && [ ! -f "$APP/deploy/deploy-api.sh" ]; do APP=$(dirname "$APP"); done
[ -f "$APP/deploy/deploy-api.sh" ] || { echo "未找到主代码目录（含 deploy/deploy-api.sh）；若从工作区根启动，请先 cd hivemtk-user"; exit 1; }
# APP = <workspace>/hivemtk-user

# 从工作区根启动时，先进入平级产品仓再执行上面同一段：
cd ~/Documents/www/go/hivemtk/hivemtk-user
```

**新机器/新 clone 第零步（缺了它约束体系静默残缺，2026-11-14 初心审核实测）**：

```bash
bash scripts/bootstrap-agent-env.sh    # 配置 git 钩子 + 安装 skills 到本机编辑器目录 + 自检
```

不做这步：commit-msg 白名单不生效、本机 agent 身上没有任何本仓 skill（编码动作序列
`hivemtk-coding`、发布链 `hivemtk-release`、浏览器规则 `browser-debug-rule` 全部缺失）。

## 1. 最高规则（凌驾一切，违反即失败）

### 规则 -1：UI 测试 / 页面点验 / 拟人点击 —— 只允许逐元素显式操作

- 每页流程固定：`goto` → `snapshot` 读语义快照 → **由人逐个明确指定**要点的按钮/要填的输入
  （`loc=` / `ref=` / `css=` 精确到那一个元素）→ 看快照/文本/网络确认结果 → 下一个元素。
- **严禁**"自动枚举 + 循环点击/批量点击"：禁止遍历全部可点元素后 for 循环 click，
  禁止 `run*.mjs` / `runall*.py` / `page.py` 这类跑批器，禁止定时任务式连续翻页，
  禁止把一整页交互塞进一个自动循环。**哪怕脚本里包了 ego-browser，只要它在替人"自动找元素并点"，就是违规。**
- 禁止复用历史批量脚本（`/tmp/ui-audit/run.mjs`、`run2.mjs`、`run3.mjs`、`runall*.py`、
  `page.py`、`probe*.mjs` 等），见到即删，不得"稍改一下再跑一遍"。
- 允许且必须使用的辅助只有：`snapshot` 读页面、精确 `loc/ref` 点击与 `fill/selectOption/press`、
  `page.fetch/curl` 核对接口、mark 脚本更新清单勾选、构建/测试命令。
  **用 curl 或 node 的 fetch 调接口校验数据不算模拟点击。**
- 每完成一个元素/一页必须留下真实证据：快照文本、接口状态码、toast 文案、截图路径之一；
  **无证据不得声称"已测/已修"**。

### 规则 -1b：ego-browser 空间限制（防内存膨胀，最高优先级）

- 进行 ego-browser 操作浏览器时，**只允许使用两个固定名称的 TaskSpace**：
  - 本地环境 / 本地 URL：`hivemtk-local`
  - 线上 / 生产 URL：`hivemtk-online`
- **禁止无限开空间**：不得为新目标、新任务、恢复卡住/超时/异常页面而创建其他名称的 TaskSpace；
  不得 `taskSpace("任意新名")`。
- 复用已有空间按名称或已记录的 numeric id 恢复；不存在时只创建上述两个之一。
- 本轮结束按 ego-browser 规程 `finish()` 收口页面；空间名称固定，不得改名/新增。

### 规则 0a：全权自主推进，问题自动论证并闭环（凌驾一切，2026-12-03 用户授权）

- 用户已授予全部执行权限：方案选择、分支/工作树增删、配置修改、依赖安装、构建与发布、服务重启、产物清理均无需逐项请示，直接执行；仅不可逆且波及用户数据或生产环境的动作前留一次说明。
- 发现问题自动论证并处理：先界定影响范围与根因，给出可验证推断，再修复并验证；论证过程与结论写入本仓文档或任务清单，禁止上报即止。
- 不遗留任何问题：本轮触及的报错、告警、失败用例、失效链接、待办、临时脚手架、调试残留必须处理完或给出明确闭环结论；外部依赖阻塞须记录复现步骤与后续触发条件，不得以"已知问题"掩盖。
- 既有红线不变：不强推、不覆盖他人工作、不丢用户未确认的改动、未验证不得声称完成。

### 规则 0：Git 协作模式（优先级最高）

- 每完成一段可验证修改即定向 `git commit` 防止丢失；整任务验收后按既有流程 push 到**双远端**（`gitee-upstream` + `upstream`）。
- `commit-msg` hook 只允许 Conventional Commits 类型：
  `feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert`（**`release` 被拒，用 `build`**）。
- 只提交自己本轮改动的文件；工作区有并行会话未提交文件时**不要 `git add -A` 一把梭**。

### 规则 0b：主智能体编排子智能体（最高优先级）

- 子智能体由**主智能体统一编排**：主智能体负责调度、监督、纠正，子智能体负责执行具体任务。
- 串行或并行由主智能体按任务依赖、资源约束与用户指令决定；本仓不预设禁止并行。
- 用户明确要求“一次一个任务”时，按该纪律逐个派发、回收结论、审查纠正后再派下一个；本次文档审计即遵循该串行纪律。
- 子智能体定义须含清晰任务边界、验收判据与文件路径；本规则优先于其他规则。

### 规则 0c：Go 构建资源协调（跨会话）

- 启动 Go `build`、`test` 或 `vet` 前，检查本机其他会话是否已有 Go 编译、链接或测试进程。全仓、`internal/service` 等大型包及 `-race` 属重任务；同一时段只运行一个重任务。其他会话可并行编辑或只读检查；确需并行构建时，由主智能体先分配整机 CPU 与内存预算，并为每条命令设置限制。
- 在高负载或内存有限的机器上运行重任务时，显式设置 `GOMAXPROCS=2` 并传入 `-p 1`，例如 `GOMAXPROCS=2 go test -p 1 ./internal/service`；按实测资源调整预算。`-p` 仅限制该 Go 命令的包级并行，不限制其他进程；`-p 1` 本身也不限制编译器内部并行，需同时限制 `GOMAXPROCS`。
- `-run` 只筛选测试执行，不缩小测试包的编译范围；`-count=1` 只禁用测试结果缓存，不禁用构建缓存。`-race` 会产生不同构建变体，按需使用并与其他重任务错开。
- 常规任务复用默认共享 `GOCACHE`；仅在确有隔离需求时使用独立缓存。不得通过清空缓存来缓解内存压力。
- 排查负载时记录实际命令、并发 Go/编译器/测试进程及 CPU、RSS、系统内存压力；区分编译阶段与测试运行阶段。未经用户授权，不得终止其他会话进程或容器，也不得更改共享 Go/OrbStack 配置。

### 规则 0d：Git worktree 生命周期（跨会话）

- 一个细分模块独占一个工作树与一条分支，路径固定在 `~/worktrees/hivemtk-<模块>-wt`，不得放在 `/private/var/folders/.../T/opencode/` 等易失临时目录。
- 建立工作树必须先更新远端引用并从远端主分支切出，禁止从本地 HEAD 或未推提交起步：`git fetch <remote> && git worktree add -b <分支> <路径> <remote>/master`。命令一律用 `&&` 串联，禁止 `;` 分隔；前半段失败时后续命令不得落回共享主目录。
- 开工前核对 `git worktree list --porcelain` 与 `git status --short`，确认目标模块没有被其他会话认领；工作树只隔离文件，不隔离任务意图。
- 提交时只暂存本模块自己的具名文件（`git add <file>...`），禁止 `git add -A`；提交前用 `git diff --cached --stat` 复核暂存清单。
- 工作树销毁前先确认其提交已进入主分支：`git merge-base --is-ancestor <工作树 HEAD> master`；通过后执行 `git worktree remove <路径> && git worktree prune`。回归未通过或工作区不干净时不得销毁。
- detached HEAD 的工作树必须查明归属会话，由该会话认领后再挂回分支或销毁，不得擅自删除其未提交改动。

### 规则 2：发现问题必须立即修复，禁止记录待办。

## 2. 代码规格（铁律）

### 后端（`user-server/`，Go）

**五层架构：Router → Controller → Service → Repository → Model，禁跨层。**

| 层 | 职责 | 禁止 |
|---|---|---|
| Router | URL→Controller 映射 + **依赖装配**（AV-04c 后的既成装配点，2026-11-14 溯源修正） | 写业务逻辑、内联闭包 |
| Controller | 解析入参、调 Service、组响应 | 直接碰 DB / 调 Repository |
| Service | 业务编排、事务边界 | 写 SQL / 碰 `*gin.Context` 细节 |
| Repository | 数据访问（SQL/GORM） | 写业务规则 |
| Model | 数据结构与表映射 | 带行为逻辑 |

- 代码位置：`user-server/internal/{router,controller,service,repository,model}/`。
  **本仓无 `handler` 包**：新域一律 `XxxController`，不引入 handler 同义词。
  类型与装配直接核对 `internal/controller/`、`internal/router/` 及对应测试，不维护数量快照。
- 分层有 CI 静态门：`python3 scripts/check-layer-boundary.py`（GitHub Actions `Layer Boundary`
  作业强制，新增跨层 import 即红）。存量例外 2026-11-14 已清零：router 层 33 处装配经
  AV-04c 溯源转为合法口径，controller→gorm 与 service→gin 共 5 处已重构消除；
  `scripts/layer-boundary.baseline` 机制保留，目标恒空。
- API 路径规范 `/api/{domain}/{resource}`；响应格式、错误码双通道口径见 `CLAUDE.md` §API 规范。
- 多租户 fail-closed：任何表访问必须带租户上下文，缺上下文一律拒绝而非放行。

### 前端（`user-web/`）

- 管理端：Vue3 + ElementPlus（`user-web/src/`）。
- 扩展端：Chrome MV3（`user-web/bridge/`），Vue3 popup + 多 content script；
  渠道适配器在 `user-web/bridge/src/channels/`，共享能力在 `src/core/`。
- 隐私红线：源码内**不得出现厂商域名字面量**（线上地址经构建期 env 注入）。
- 新功能必须自动纳入三层引导体系（`useOnboarding.ts`）并补 i18n 文案——见 `CLAUDE.md` §规则5。

### 代码区 × 约束覆盖矩阵（初心审核 2026-11-14：目录不止 user-server，每区都有归属）

| 代码区 | 标准文档 | 机器门（CI/本地） | 发布口径 |
|---|---|---|---|
| `user-server/`（Go 后端） | `BACKEND-CODING-STANDARDS.md` | layer-boundary / api-contract / enum-consistency / env-example-gate / seam-guard / user-server-ci / `make audit` | 链 A `deploy/deploy-api.sh` |
| `user-web/src/`（管理端 SPA） | `FRONTEND-CODING-STANDARDS.md` §1 | eslint 门（基线 63/门 80）+ vitest + api-contract | **链 D 已成文（2026-11-19 实测）**：build → tar 备份 → rsync dist → `mtk-prod:/www/wwwroot/hivemtk/user-web/`，nginx 宿主机直伺服，公网验 index 资产 hash（见 RELEASE-PIPELINE §链 D） |
| `user-web/bridge/`（Chrome MV3 扩展） | `FRONTEND-CODING-STANDARDS.md` §2 | vitest（基线 90+ files）+ ci-bridge | 链 B `npm run publish -- --reload` + 链 C 上链 |
| `embed-sdk/`（客服 Widget，ADR-011） | `FRONTEND-CODING-STANDARDS.md` §3 | ci-embed-sdk（unit+boundary 62 用例，2026-11-14 补） | **链 D 已成文（2026-11-19 实测）**：build → rsync dist → `mtk-prod:/www/wwwroot/hivemtk/user-server/embed-sdk-dist/`，nginx `/embed/` 伺服，公网验 `/embed/marketing-chat-widget.iife.js` 200（RELEASE-PIPELINE §链 D） |
| `packages/`（共享 JS：browser-core/http-core） | —（被 user-web `src/utils/request.js` 消费，随其 vitest 门 + ci-embed-sdk 触发） | 同左 | 随消费方 |
| `website/`（官网/术语/工具脚本） | `website/TERMINOLOGY.md`（命名权威） | markdownlint + docs-link-check + `check_i18n.mjs` | — |
| `../sagex/`（SageX Android 客户端，平级独立 git 仓库） | — | Android Gradle（Java 17）+ R8 混淆；授权/激活链路见 `app/src/main/java/.../license/` | 独立仓库，不随链 A/B/C/D 发布 |
| `migrations/`+`user-server/internal/model/` | — | enum-consistency（SQL↔Go 枚举） | 随链 A |
| 外层 `hivemtk-platform/`、`assetdpo/` | **各自仓库自治**（各有自己的 CLAUDE.md/GIT_RULES），本仓约束体系不跨仓强制 | 各仓自带 | 各仓自己的发布入口 |

## 3. 调试与验证口径（每条命令都实跑过，照抄即可）

```bash
# 后端
cd user-server && go build ./... && go vet ./...
cd user-server && go test ./internal/service/ ./internal/bridge/... ./internal/channelgw/...
#   ⚠️ DB 门禁测试报 "test password is missing; set POSTGRES_TEST_PASSWORD" = 环境缺变量，
#      fail-closed 未发起任何连接，**不是代码问题**，不得据此判定测试失败。

# 前端扩展
cd user-web/bridge && npx vitest run          # 基线 90+ files 全绿才算无回归
cd user-web && npx eslint src --max-warnings 80   # 全量 warning 基线 63、门 80

# 浏览器类验证：先加载 skill `browser-debug-rule`，主方案 ego-browser（复用登录态）
```

**宣称"已完成/已修复/已通过"前必须贴证据**（测试输出、快照文本、接口状态码、截图路径）。

## 4. 发布（改完了怎么到用户手里）

完整 SOP 见 `docs/operations/RELEASE-PIPELINE.md` §0.1，也可直接加载 Skill `hivemtk-release`。
三条链（A/B/C）+ 换机人工步，一条命令一步：

| 改动范围 | 命令 |
|---|---|
| `user-server/**`（Go API） | `deploy/deploy-api.sh`（变更驱动 + 双健康检查 + 自动回滚） |
| `user-web/bridge/**`（扩展） | `BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn npm run publish -- --reload` |
| 上链平台（租户下载源） | `node scripts/upload-platform-asset.mjs` |
| 换机器/新加载目录 | 唯一需人工一次：`chrome://extensions` → 开发者模式 → 加载未打包的扩展程序 → 选 `/Users/xiaofang/Documents/tool/hivebridge-1.0.2` |

- 扩展发版两道门：`package.json` 与 `manifest.json` **同时** bump + `scripts/release.mjs` 的
  `CHANGELOGS` 补当前版本条目，否则 `npm run release` 直接 exit 1。
- **保留扩展加载目录路径是硬约束**：路径变 ⇒ 扩展 ID 变 ⇒ `chrome.storage` 全丢
  ⇒ user-server 地址配置与已发送缓存丢失 ⇒ 可能重复发送历史消息。绝不能移除重装。
- **线上 HiveMtk 备份只保留最新 1 份**：每次发布/运维产生的 rollback 镜像标签、
  `user-server.bak-*`、`user-web`/`embed-sdk` 的 `.snapshot-*.tgz`、`user-web.bak-*`/
  `.prev-*`、`/var/backups/hivemtk/*`、`platform-db` dump 及 `backups/` 下同类副本，
  验证完成后立即删除更早副本，不得按天或按份堆积。

## 5. 禁止事项（踩过的坑，勿重犯）

- 不得臆测线上版本：后端无公开版本接口，线上版本只以
  `docs/operations/PROD_TOPOLOGY_CHANGES.md` / `deploy/.api-deploy-state.json` 台账为准。
- 不得手工复算平台商户签名 HMAC（本地复算与平台期望不一致，已两次失败）；
  统一走 user-server 代理端点或容器内调用。
- 平台后台「上传扩展包」按钮本身是坏的（`e.upload is not a function`），只能直调 admin 接口。
- ego-browser 子进程 `console.log` 透传父终端、stdout 捕获为空 ⇒ 状态必须写文件回传；
  `nodejs` 不接受脚本文件路径参数，必须 heredoc 或 `-e`。
- 不得要求用户重新登录；不得新建独立 profile / 清 cookie；不得擅自改 ego lite/CDP 配置。
- 不得在未获同意时执行：退出登录、清除站点数据、删除文件、发送消息、购买、关闭未保存窗口。
- 不得创建除 `hivemtk-local` / `hivemtk-online` 之外的 ego-browser TaskSpace；不得无限开空间。

## 6. 去哪查（深度文档索引）

| 想查什么 | 去哪 |
|---|---|
| 完整最高规则（含 spec-kit SDD 流程） | `CLAUDE.md` |
| AI 必须逐条遵守的契约 | `docs/standards/AI-EDITOR-CONTRACT.md` |
| **后端编码规范**（改 `user-server/**` 前必读） | `docs/standards/BACKEND-CODING-STANDARDS.md` |
| **前端编码规范**（改 `user-web/**` 前必读） | `docs/standards/FRONTEND-CODING-STANDARDS.md` |
| **交互规范**（改接口/toast/i18n/路由前必读） | `docs/standards/INTERACTION-STANDARDS.md` |
| **测试规范**（写测试/判读失败前必读） | `docs/standards/TESTING-STANDARDS.md` |
| **spec-kit 双车道执行手册**（规则3/4 分流表/命令体/铁律全文） | `docs/standards/SPEC-KIT-WORKFLOW.md` |
| 编码主规则 / i18n 策略 / 文档模板 | `docs/standards/`（索引见其 README） |
| 开发手册（AI 版 / 人类版） | `docs/handbook/` |
| 协作规范 / 代码地图 / Git 规则 | `docs/contribute/`（CODE_COLLABORATION.md / CODEBASE_MAP.md / GIT_RULES.md） |
| 发布链 / 线上拓扑台账 / 排障 | `docs/operations/`、`docs/TROUBLESHOOTING.md` |
| 桥接架构（HTTP 三通道） | `docs/bridge/BRIDGE-ARCHITECTURE-2026-08-14.md` |
| 文档总索引 | `docs/INDEX.md` |

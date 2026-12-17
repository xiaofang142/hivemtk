# HiveMtk 发布链（API 线上 / 蜂桥扩展 / 平台上链）
> 权威口径：本文件是「代码改完了，怎么让它到用户手里」的唯一入口。
> 基线：2026-11-13（考古 `.github/workflows/`、`deploy/`、`docs/operations/PROD_TOPOLOGY_CHANGES.md`、
> `../hivemtk-bridge/scripts/` 与历史提交后重建）。
>
> 配套执行器（三条链各一个，均在仓内、可重复跑）：
> - 链 A `deploy/deploy-api.sh`
> - 链 B `../hivemtk-bridge/scripts/publish.mjs`（+ `install-extension.mjs` 租户侧安装链）
> - 链 C `../hivemtk-bridge/scripts/upload-platform-asset.mjs`（+ `lib/platform-asset.mjs`）
>
> **日常使用先看 §0.1 固定流程（SOP）**，按改动范围选场景照做即可；
> §1~§3 是每条链的原理、口径与踩过的坑（改链前必读）。

## 0. 一页结论

改动落在哪里，就走对应的链，**三条链互不替代**：

| 改动范围 | 链路 | 现状 |
|---|---|---|
| `user-server/**`（Go API） | **链 A：发布线上** | ✅ 全自动：`deploy/deploy-api.sh`（变更驱动 + 双健康检查 + 自动回滚） |
| `../hivemtk-bridge/**`（谷歌扩展） | **链 B：本机构建 + 装进 Chrome + 重载** | ✅ 全自动：`npm run publish -- --reload` |
| 上面任一条合并后 | **链 C：安装包上链平台** | ✅ 全自动：`node scripts/upload-platform-asset.mjs`（ego-browser 复用平台运营登录态直调 `POST /platform/asset-market/file-assets`） |

铁律（两条，来自用户 2026-11-13 指令）：
1. **设计了 API 就发布线上**；
2. **设计了 bridge 就更新谷歌扩展**。

## 0.1 固定流程（SOP：改动完成后照这个顺序做）

先判改动范围，再走对应场景。**一条命令 = 一步，顺序固定，不要跳步。**

### 场景 1：只改了 Go API（`user-server/**`）

```bash
cd hivemtk/user-server
go test ./internal/service/ ./internal/bridge/... ./internal/channelgw/...   # DB 门禁失败=环境缺 POSTGRES_TEST_PASSWORD，非代码问题
cd ../..
deploy/deploy-api.sh          # 变更驱动；确认要发可加 --force
```
收尾：更新 `docs/operations/PROD_TOPOLOGY_CHANGES.md` 台账 → commit + push 双远端。

### 场景 2：只改了扩展（`../hivemtk-bridge/**`）

```bash
cd hivemtk/hivemtk-bridge
# ① 三处同版本：package.json、manifest.json、scripts/release.mjs 的 CHANGELOGS
BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn npm run publish -- --reload
node scripts/install-extension.mjs --zip release/hivebridge-<新版本>.zip   # 可选：以租户安装链复核一遍
```
收尾：commit + push 双远端。

### 场景 3：完整发版（API + 扩展 + 平台上链）

```bash
deploy/deploy-api.sh                                              # 链 A
cd hivemtk/hivemtk-bridge
BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn npm run publish -- --reload   # 链 B
node scripts/upload-platform-asset.mjs                           # 链 C（租户下载源）
cd ../..
git add -A && git commit && git push gitee-upstream master && git push upstream master
```

### 场景 4：换机器 / 新加载目录（全程唯一需要人工的一次性步骤）

见 §2.2b。稳态版本更新（场景 2）不需要重复这一步。

## 0.2 实现原理（每个执行器内部在做什么）

三条链都不是"人登服务器敲命令"的手工活，而是**本地脚本 + 已具备的通道**把重复动作固化成可重放的一步。核心机制：

| 链 | 执行器 | 内部机制 | 依赖的既有通道 |
|---|---|---|---|
| A | `deploy/deploy-api.sh` | 变更门（对比 `deploy/.api-deploy-state.json` 的 `deployed_sha` 与 `git log <基线>..HEAD -- user-server/`）→ 质量门 → `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` 交叉编译 → scp + 双端 sha256 → 备份二进制并记录 schema 身份 → `docker compose up -d --build` → 容器内 + 公网双健康检查 → 失败后按模式停机或校验后恢复二进制 → 写台账 | SSH `mtk-prod` 免密（`~/.ssh/config`） |
| B | `scripts/publish.mjs` | 版本一致性门 → 发行口径门（缺 `BRIDGE_ONLINE_SERVER` 拒绝构建）→ `npm run release` + 产物校验 → 备份旧加载目录（保留 5 份）→ `rsync -a --delete` → ego-browser 打开 `chrome://extensions`、搜索框过滤到唯一卡片、点「重新加载」、快照读回版本号回验 | ego-browser（复用登录态，独立 Space 不抢标签页） |
| C | `scripts/upload-platform-asset.mjs` | ego-browser 打开平台后台（复用运营登录态）→ 页面上下文 `fetch` 直调 `POST /platform/asset-market/file-assets`（zip 由父进程读成 base64 经 evaluate argument 传入）→ 调 `batch-publish` 留痕 → 回验租户端页面 | ego-browser + 平台后台登录态 |

三条链共用的两个工程约束（改脚本前必读）：

1. **ego-browser 子进程的 `console.log` 会透传到父终端，`execFileSync` 的 stdout 捕获为空**
   ⇒ 状态必须写文件（如 `/tmp/hivebridge-*.json`）回传，父进程再读。
2. **ego-browser 的 `nodejs` 不接受脚本文件路径参数**，必须 heredoc 或 `-e <script>` 传参；
   脚本里读本地文件用 `await import('node:fs')` 动态导入。

## 1. 链 A：API 发布线上（2026-11-13 起全自动）

### 1.1 现状

- **CI 仍无部署 job**。`.github/workflows/release.yml` 只在 tag 推送时打 zip + SBOM +
  GitHub Release 附件；镜像发行链已删（注释：恢复镜像发行时先补 Dockerfile）。
- 线上形态（2026-11-13 实测 `mtk-prod`，勿臆测）：**Docker**，非 systemd/helm。
  服务器 `/www/wwwroot/hivemtk/user-server/`（非 git 仓）+ `docker-compose.yml`，
  容器 `mtk-user-server`（image `mtk-user-server:latest`，`127.0.0.1:8204→8204`），
  同 compose 内 `mtk-postgres`（pgvector/pg15，容器内 8202）、`mtk-redis`（8203），
  共享外部网络 `hivemtk-cloud`。nginx：`workapi.xapptool.cn` → 全量 8204；
  `work.xapptool.cn` 静态 SPA + `/api/`、`/ws/`、`/files/`、`/share/`、`/s/` 等反代 8204，
  `^~ /files/extensions/`、`^~ /files/covers/` 反代 8205（平台端）。
- 历史证据：212505db（O 轮）记录「已部署线上 buildId=83832743-1794542399855」——
  即代码 push 后**人工**在服务器拉取构建部署。
- 服务器侧不同步的配置（nginx 片段、compose environment 等）登记在
  `docs/operations/PROD_TOPOLOGY_CHANGES.md`，改线上拓扑必须同步更新该台账。

### 1.2 判定「是否需要发布」

- 变更门由 `deploy/deploy-api.sh` 自动判：以 `deploy/.api-deploy-state.json` 的
  `deployed_sha` 为基线，`git log <基线>..HEAD -- user-server/` 为空 ⇒ **不发布**
  （零改动不该无脑重发）。台账缺失时按服务器二进制 mtime 收敛基线并强制 `--force`。
- 可观测佐证：`https://workapi.xapptool.cn/version.json` 的 `buildId` 只反映**前端**
  （user-web）构建，**不能**反映 Go 后端版本；后端无公开版本接口
  （`GET /api/system/info` 匿名只回 `platform_enabled`）。
  ⇒ 后端线上版本只能以 `PROD_TOPOLOGY_CHANGES.md` / `deploy/.api-deploy-state.json` 台账为准。

### 1.3 执行（一条命令）

```bash
deploy/deploy-api.sh              # 变更驱动：检测到未发布提交才部署
deploy/deploy-api.sh --dry-run    # 只预检+编译，不碰线上
deploy/deploy-api.sh --force      # 跳过变更门（首次/台账失效时）
deploy/deploy-api.sh --skip-tests # 跳过 go test
deploy/deploy-api.sh --fail-stop  # 失败后停止服务，不恢复或启动旧二进制
```

需要仅做发布后健康检查时，使用 `deploy/deploy-api.sh --health-only`。该选项保留发布前测试、上次失败阻断、构建校验和回滚流程，发布后不会尝试登录。台账中的 `default_credential_probe` 记为 `inconclusive`，表示本次未判定。

流程：预检（master / 无未提交 / 已 push / 变更门）→ `go vet` + `go test`
（DB 门禁失败单独识别）→ `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` 交叉编译 →
scp + **双端 sha256 校验** → 二进制 `.bak` 备份并记录 message_hub schema 身份与指纹 →
`docker compose up -d --build user-server` → 容器内与公网双健康检查 →
失败时先停止目标服务；默认模式仅在 schema 精确兼容、指纹未变且备份 hash 一致时恢复二进制，启动后再核健康、schema 和二进制 hash。没有镜像回退。成功才写台账。

`--fail-stop` 用于旧版无法识别新持久状态的发布。新版就位、启动或容器内健康检查失败后，脚本尝试停止目标服务；停止成功则退出非零，保留新版二进制和备份，不进入旧版恢复流程。停止失败会明确报错，不声称服务已经停止，也不启动旧版。成功部署的台账写入 `failure_action=stop`；该选项保留发布前全部测试与校验。

首次启用回复历史隔离时，先完成本地验收和产物准备，再停止旧 API 并确认旧在途 worker 已结束；使用不启动 worker 的初始化命令，对指定租户读取边界、写入 hold、原子冻结实际 hub 上界并重复读取核对。随后只启动识别该边界的新版本，发布必须携带 `--fail-stop`。初始化命令及其具体操作记录须随隔离实现一并验收，当前脚本仅提供发布失败后的停机保障。初始化失败时保持旧 API 停止；不得删除边界、扩大已冻结上界、将 review 收据恢复 pending，或直接启动不识别边界的备份版本。业务恢复须由兼容该持久状态的修复版本完成。

前置：本机 `~/.ssh/config` 有 `mtk-prod` 且 BatchMode 免密可用（已具备）。

发布后必须：①更新 `PROD_TOPOLOGY_CHANGES.md` 台账（脚本会提示）；②如涉及迁移，
按仓内迁移规程执行（db_migrate 在容器启动时自动跑，耗时见启动日志汇总）。

## 2. 链 B：蜂桥扩展（全自动）

### 2.1 为什么不是 Chrome Web Store

扩展**不上架**。平台运营把安装包作为 `browser_extension` 类型资产上传平台
（链 C），租户在用户端网页「桥接扩展安装包」页
（`user-web/src/views/bridge/ExtensionPackage.vue` → `GET /api/bridge/extension/package`，
路由 `/bridge/extension`）下载 zip，自行「加载已解压的扩展程序」。
下载通道服务：`user-server/internal/service/bridge_extension.go`。

### 2.2 一条命令（本机）

```bash
cd hivemtk/hivemtk-bridge
BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn \
HIVEBRIDGE_LOAD_DIR=/Users/xiaofang/Documents/tool/hivebridge-1.0.2 \
npm run publish -- --reload
```

`scripts/publish.mjs` 做四件事：

1. **版本一致性预检**：`package.json` 与 `manifest.json` 必须同版本（Chrome 读 manifest、
   zip 名读 package，不一致则 Chrome 里看到的版本和包名对不上）。
2. **发行口径门**：不带 `--self-hosted` 就必须有 `BRIDGE_ONLINE_SERVER`，
   否则拒绝构建——防止把 localhost 包当线上包发出去（1.0.4 历史教训）。
3. **构建 + 打包 + 产物校验**：调 `npm run release`（自带「版本一致 + CHANGELOGS 有条目」
   前置门），再校验 dist/zip 内 manifest 版本与 popup.js 注入串。
4. **安装 + 重载**：整份备份旧加载目录（保留最近 5 份回滚副本）→ `rsync -a --delete`
   → 调 ego-browser 打开 `chrome://extensions`、填搜索框过滤到唯一卡片、点「重新加载」，
   并以快照里的版本号回验。

选项：`--skip-build`（只安装现有 dist）、`--dry-run`（只打印）、`--self-hosted`（自部署产物）。

### 2.2b 租户侧安装链（下载 → 解压 → 安装 → 重载）

```bash
cd hivemtk/hivemtk-bridge
node scripts/install-extension.mjs --zip release/hivebridge-1.3.0.zip   # 本地 zip
node scripts/install-extension.mjs --dir /path/to/unpacked              # 已解压目录
node scripts/install-extension.mjs --download                           # 从用户端页面下载
```

`scripts/install-extension.mjs` 与 publish.mjs 共用 `scripts/lib/ego-browser.mjs`
的 `reloadExtension()`。三种取包来源互斥（`--zip` / `--dir` / `--download`），
安装后同样走「备份 → rsync → 重新加载 → 版本回验」。

安装策略分两种，判据是**目标加载目录是否已被 Chrome 登记**：

- **已登记**（目录里有 manifest.json）⇒ 原地 rsync 覆盖 + 重新加载，
  **全自动，零人工**。日常版本更新都走这条。
- **未登记**（全新机器）⇒ 解压就位后调「加载未打包的扩展程序」。
   这一步**无法全自动，需人工一次**（2026-11-13 实测结论，勿再试探）：
   1. ego-browser 能点到按钮，但 Chrome 对 CDP 合成点击**不弹出**文件选择器
      （`waitForFileChooser` 8s 超时）；ego-browser 的 CDP 白名单里没有
      `Page.handleFileChooser`，`page.waitForEvent` 只支持 popup/download。
   2. macOS 原生目录面板不受 CDP 键盘控制（CDP Input 只到 web 页）。
   3. AppleScript 真实点击这条路也不通：`osascript` 本身有权限
      （`ai.opencode.desktop` 在 TCC.db 辅助功能授权列表里，子孙进程继承），
      但 ego-browser 的页面渲染在 **isolated Space 的不可见窗口**里，
      System Events / `tarsx windows` 只能看到 ego lite 一个可见窗口
      ⇒ 拿不到 `chrome://extensions` 按钮的坐标。
   4. TarsX.app 授权路作废：bundle id `ai.topgemstoken.tarsx` **不在** TCC.db，
      macOS 只把真正发起过权限请求的进程加进列表，用户在辅助功能面板里搜不到它。
   5. ego-browser 官方指南亦明确：权限提示、设备选择器等**浏览器拥有的提示必须由用户处理**。

  ⇒ **本机固定安装地址（在「加载未打包的扩展程序」面板里选这个目录）**：

  ```
  /Users/xiaofang/Documents/tool/hivebridge-1.0.2
  ```

  人工一次性三步：`chrome://extensions/` → 开「开发者模式」→ 点「加载未打包的扩展程序」
  → 选上面这个目录 → 「打开」。目录名里的 `1.0.2` 是历史误导命名，**实际内容就是当前版本**
  （以目录内 `manifest.json` 的 `version` 为准）。
  新发行产物：`../hivemtk-bridge/release/hivebridge-<版本>.zip`，解压后可作为新加载目录。
  此后所有版本更新回到全自动（rsync + 重新加载 + 版本回验）。

`--download` 的前提是平台已上架 `browser_extension` 资产（链 C）。链 C 未跑通时
用户端页面无下载按钮，脚本会明确报这个错并退出（不是脚本故障）。
2026-11-13 起链 C 已全自动打通，`--download` 已可用（1.3.0 在架）。

### 2.3 为什么必须保留加载目录路径

Chrome 扩展 ID 由加载目录路径决定。**路径变化 = ID 变化 = `chrome.storage` 全丢**
（user-server 地址配置、已发送缓存），已发送缓存丢失可能导致历史消息重复发送。
⇒ 只能原地 rsync + 点「重新加载」，**绝不能移除重装**。
加载目录来源：环境变量 `HIVEBRIDGE_LOAD_DIR` 或 `~/.hivebridge-publish.json` 的 `loadDir`
（个人配置，不提交仓库）。

### 2.4 发版必做（两道门）

1. `package.json` 与 `manifest.json` **同时** bump（055fa098 只 bump 了 manifest 到 1.2.1、
   package.json 停在 1.1.0，导致 `npm run release` 前置门必红、发版链实际不可用；
   1.3.0 已修复并统一）。
2. `scripts/release.mjs` 的 `CHANGELOGS` 补当前版本条目（缺条目直接 exit 1）。
   历史教训：变更说明曾硬编码，1.0.2/1.0.3 两次把上一版改动说成本版改动。

### 2.5 版本史

`1.0.2` 会话锚点 → `1.0.3` 跨仓键漂移修复 + 开箱直连线上 → `1.0.4/1.0.5` 修 build 注入被
MV3 短路 → `1.2.0` 六渠道统一接待 → `1.2.1` 手工 bump manifest（package 漏 bump）→
`1.3.0` 四渠道真机校准修复 + 版本双源一致性修复（35e288db）。

## 3. 链 C：安装包上链平台（全自动，一条命令）

- 平台端代码**不在本仓**（全仓仅 `user-server/go.mod` 一个 go.mod；
  `AssetTypeBrowserExtension` 定义在平台仓），服务器上也只有编译产物。
- user-server 侧有完整客户端（`internal/platform/asset_market_client.go`：
  `ListAssets`/`GetAssetDetail`/`Purchase`/`PullData`/`MyPurchases`/`GetCredits`/`ReportUsage`）。
- **2026-11-13 实证（服务器 `platform-server` 二进制 strings 全量提取 + 平台前端 bundle 反查）**：
  平台确有资产上传路由，但**不在 merchant-api，而在 admin 侧**：
  - merchant-api：`/asset-market/list`、`/detail/{asset_id}`、`/purchase`、`/purchases`、
    `/my-purchases`、`/report-usage`、`/sync`、`/assets/{id}/purchase|sync`
  - platform（admin，Bearer JWT）：`/asset-market/all`、`/assets`、`/assets/batch-approve`、
    `/assets/batch-publish`、`/assets/{id}/approve|reject|offline`、`/pending`、`/contributors`、
    `/revenue(-summary)`、`/withdrawals`、`/playground/preview-parse|test-run`、`/credits/*`
  - **上传路由 = `POST /platform/asset-market/file-assets`**（multipart/form-data，
    字段 `file`/`name`/`industry`/`version`/`changelog`）。此路由只存在于 admin 侧，
    merchant-api 没有上传能力 —— 这是此前误判「零上传路由」的原因。
- **平台后台「上传扩展包」按钮本身是坏的**（bundle `assetMarket-*.js`：
  `f=t=>e.upload('/platform/asset-market/file-assets',t)`，而 multipart 能力在
  `l.upload` 上、`e` 是裸 axios 实例 ⇒ **真人点也报 `e.upload is not a function`
  且零网络请求**）。⇒ 只能绕开 UI，在已登录页面上下文里直调同一接口。
- **上传命令（全自动）**：

  ```bash
  cd ../hivemtk-bridge
  BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn npm run release   # 先出包
  node scripts/upload-platform-asset.mjs                            # 再上链（默认 --verify）
  ```

  `scripts/lib/platform-asset.mjs` 用 ego-browser 打开
  `https://manage.xapptool.cn/#/platform/asset-market/list`（复用平台运营登录态），
  在页面上下文里 `fetch('/platform/asset-market/file-assets')` 上传
  （zip 由父进程读成 base64 经 evaluate argument 传入——Chrome 禁止 fetch `file://`，
  实测 `TypeError: Failed to fetch`），成功后调 `batch-publish` 留痕，
  再回验 `https://work.xapptool.cn/#/bridge/extension`。
- **下载链的平台侧口径（2026-11-13 线上实证，user-server 侧已适配，见 0bae3039）**：
  1. **purchase 门**：平台 detail 的 `version_info` **只在资产 `purchased=true` 后才返回
     `file_url`/`filename`/`file_sha256`/`size_bytes`**；未购买时只有
     `{changelog, created_at, schema_version, version}`。⇒ `bridge_extension.go Latest()`
     必须先 `Purchase` 再 `GetAssetDetail`（免费资产 price=0，零成本幂等）。
  2. **不能取 list[0]**：平台 ListAssets 按 `updated_at` 倒序，而 purchase 会刷新
     `updated_at`（实测：买过旧版本后旧资产被顶到第一位，用户端因此拿到 1.0.5
     而非刚上传的 1.3.0）⇒ 按 `latest_version` 语义比较挑最新。
  3. `POST /api/v1/asset-market/sync` 恒回 `{"code":5000,"message":"操作失败，请稍后重试"}`
     ⇒ sync 路径不可用，不要走。
- 平台商户端认证三头（对接 merchant API 时用）：`X-Merchant-Key` / `X-Timestamp` /
  `X-Signature`（HMAC-SHA256 hex，payload = `method\npathNoQuery\ntimestamp\nbody`）。
  契约闸：`/merchant-api/`、`/llm-api/v1/`、`/api/platform/` 三组必须带
  `X-Contract-Version: 1`（十进制 "1"，传 "v1" 会按 v0 处理 ⇒ 426）。
- **⚠️ 从 manage.xapptool.cn 页面上下文调 `/merchant-api/...` 会拿到 SPA index.html**
  （nginx 上 `/merchant-api` 只在 work.xapptool.cn vhost 反代 8204；manage vhost 只反代
  `/platform/` 与静态资源）。merchant-api 只能在容器内或经 user-server 代理端点调。
- **2026-11-13 现状**：链 C 已全自动跑通并生效——`hivebridge-1.3.0.zip` 已上链
  （资产 `ast-general-4990ec7278b9fcd06e` / approved / `asset_versions` id=172 /
  file_url `/files/extensions/2026/11/bd55744d-….zip` / 441803B），
  user-server 0bae3039 已发布上线，租户端页面显示「版本 1.3.0 / 431.4 KB / 下载安装包」，
  `GET /api/bridge/extension/package` 回 200 且 `download_url` 指向
  `https://manageapi.xapptool.cn/files/extensions/...`。
- 历史遗留：平台库现有 2 条 browser_extension 资产（旧 id=2 / 1.0.5 / approved /
  10-22 建；新 id=153 / 1.3.0 / 11-13 建）。上传接口对同名资产**新建 asset**
  （不给旧资产加版本），旧资产可按需在后台「下架」。

## 4. 收尾清单（每次发布后逐项打勾）

> 顺序即 §0.1 的场景编号；哪几条链动了就打勾哪几条。

- [ ] 链 A：`deploy/deploy-api.sh` 全绿、容器内 + 公网 `/api/health` 200、`PROD_TOPOLOGY_CHANGES.md` 台账已更新
- [ ] 链 B：`npm run publish -- --reload` 全绿、chrome://extensions 快照版本号 = 目标版本
- [ ] 链 B 租户侧安装：`node scripts/install-extension.mjs --zip release/hivebridge-<v>.zip` 全绿
- [ ] 链 C：`node scripts/upload-platform-asset.mjs` 全绿、租户端页面版本徽章已变（ego-browser 全自动）

> 2026-11-13 本轮状态：链 A ✅（0bae3039 已上线，含扩展包分发链修复：先 purchase
> 解锁 file_url + 多资产按版本选最新）；链 B ✅（1.3.0 已装进 Chrome 并重载；
> 安装链执行器 install-extension.mjs 已实测）；链 C ✅（hivebridge-1.3.0.zip 已上链
> ast-general-4990ec7278b9fcd06e，租户端页面显示「版本 1.3.0 / 431.4 KB / 下载安装包」，
> GET /api/bridge/extension/package 回 200 且 download_url 正确）。
- [ ] 双远端已同步（`gitee-upstream` + `upstream`）

## 链 D：SPA 管理端 + embed-sdk 同步（nginx 宿主机伺服，2026-11-19 实测成文）

> 背景：这两面此前「发布口径未成文」（AGENTS.md 矩阵两格），2026-11-19 全量发版轮实测打通并登记
> PROD_TOPOLOGY 台账（见当日两条目）。无自动脚本——手工三步，与链 A/B 互不替代。

**user-web SPA（管理端）**：

```bash
cd "$APP/user-web" && npm run build          # 产物 dist/（含 sw.js prebuild，勿覆盖他人产物）
STAMP=$(date +%Y%m%d-%H%M%S)
ssh mtk-prod "cd /www/wwwroot/hivemtk && tar czf user-web.snapshot-$STAMP.tgz user-web"
rsync -a --delete user-web/dist/ mtk-prod:/www/wwwroot/hivemtk/user-web/
# .user.ini 报 Operation not permitted = 宝塔不可删保护文件，无害忽略
# 验证：curl -s https://work.xapptool.cn/ | grep -oE 'assets/index-[^"]+\.js' 与本地 dist/index.html 一致
```

**embed-sdk（访客 Widget）**：

```bash
cd "$APP/embed-sdk" && npm run build         # 产物 dist/（esm+iife；2026-11-14 的 rolldown bug 已自愈）
STAMP=$(date +%Y%m%d-%H%M%S)
ssh mtk-prod "cd /www/wwwroot/hivemtk && tar czf user-server.embed-sdk-dist.snapshot-$STAMP.tgz user-server/embed-sdk-dist"
rsync -a --delete embed-sdk/dist/ mtk-prod:/www/wwwroot/hivemtk/user-server/embed-sdk-dist/
# 验证：curl -s -o /dev/null -w '%{http_code}' https://work.xapptool.cn/embed/marketing-chat-widget.iife.js → 200
```

**换机注意**：两目录是宿主 nginx 直伺服（非容器卷），迁移=整目录 rsync；
备份快照（.snapshot-*.tgz）按日期堆积，定期清理保留最近 5 份。

---

## 智能体会话/缓存灰度运行手册（2026-11-27）

适用：消息总线 `llm_session_id`、长输入上下文、native session 白名单、平台代理 v2 契约。

1. **数据路径默认**：会话/长上下文默认 `user-server` 直连（配置 `capabilities.route_mode=direct` 且 `Source=self`）；只有 `Source=platform`（商户无本地 Key）或部署显式开启代理时才走平台。`Source=platform` 不能被默认直连覆盖，否则无本地 Key 的租户全部失败。
2. **供应商持久化默认**：`store=false`/无状态重放；native session 仅对白名单 `provider+model+protocol+region` 开启，并配置 TTL、删除策略与租户开关；白名单变化递增 generation 使旧 native response chain 失效。
3. **执行链隔离**：同一总线 `llmsess_*` key 下按 `ExecutionScenarioID` + provider/model/protocol/region 独立状态行；`DispatchScenario`（如 low_cost）只做路由/计费，不能当 session 隔离维度。
4. **群聊硬门**：真实群回复前必须有 audience 已验证的 `ContextView`，输出经隐私守卫；无证明的输入 fail-closed，不发送。输出守卫不能替代输入过滤。
5. **缓存观测**：session reuse ≠ cache hit ≠ answer reuse。灰度必须同时看 canonical prefix hash/version、真实 `cached tokens`、冷热 TTFT p50/p95；fake provider 只验字段形状，不得宣称缓存收益。平台代理 `X-Llm-Cached-Tokens` 只计量，缓存折扣默认不透传。
6. **验证脚本**：`scripts/verify-llm-real-provider.sh` 为 opt-in 真实供应商验证；缺 `REAL_LLM_*` 凭据时输出 `not-run` 并退出 0，**不得计为通过**。真实 DB 测试缺 `POSTGRES_TEST_PASSWORD` 同理。
7. **回滚**：关闭 native session 白名单即回退无状态重放；关闭长上下文灰度即回退摘要/小窗口；平台代理 v2 头缺失时自动兼容 v1，但新会话语义不可用。

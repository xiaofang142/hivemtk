# HiveMtk 前端编码规范（管理端 Vue3 + 蜂桥 Chrome MV3 扩展）

> **触发条件**：改动落在 `user-web/**`（管理端）或私有扩展仓 `../hivemtk-bridge/` 之前**必读**。
> 只改后端请读 `BACKEND-CODING-STANDARDS.md`；只改接口契约请读 `INTERACTION-STANDARDS.md`。
>
> **权威源**（本文所有规则均有仓内实证，非拍脑袋）：
> - `docs/architecture/GO_FIVE_LAYER_ARCHITECTURE.md`（后端五层，⭐⭐⭐）
> - `user-web/eslint.config.mjs`（flat config，CI 在 `.github/workflows/user-server-ci.yml` 的 `user-web-lint` job）
> - `user-web/vitest.config.js`、`../hivemtk-bridge/scripts/release.mjs`
> - `docs/standards/INTERACTION-STANDARDS.md`（接口与 toast/i18n 口径）
> - `docs/operations/RELEASE-PIPELINE.md`（发布链 SOP）
>
> 版本：v1.1 · 2026-12-01
>
> 最高规则见 `AGENTS.md`：用命名、职责和控制流表达意图，禁止功能性注释；逐文件完整审核后明确修改。
> 先完成全工作区说明性注释清理，再逐模块优化代码；每段验证后定向提交，必要工具指令和第三方权属逐项核实保全。

---

## 0. 三个前端产物，三套约束（embed-sdk 2026-11-14 补入）

| 前端 | 位置 | 技术栈 | 跑什么命令 |
|---|---|---|---|
| **管理端** | `user-web/src/` | Vue 3 + Element Plus + Vite + vue-i18n | `npm run lint:check` / `npm run test` |
| **桥接扩展** | `../hivemtk-bridge/`（私有仓） | Chrome MV3（manifest_version 3），原生 JS content script + Vue3 popup | `npm run lint` / `npm run test` |
| **客服 Widget** | `embed-sdk/`（共享库 `packages/`） | 原生 JS 单文件 IIFE（ADR-011，零运行时依赖） | `npm run test:all`（node:test 62 用例） |

**铁律**：改哪个前端跑哪个的门，不要只跑一个就当全绿。

---

## 1. 管理端（Vue 3 + Element Plus）

### 1.1 目录结构（实测）

```
user-web/src/
├── api/          124 个文件，一业务域一文件，只放请求函数
├── views/        255 个文件，页面组件（与 router/modules 对应）
├── router/       index.js + modules/（40+ 业务域模块）
├── constants/    23 个文件，常量与枚举
├── utils/        20 个文件（request.js / tokenRefresh.js 在此）
├── components/   18 个文件，跨页复用组件
├── i18n/         index.js / locale.js / locales/（10 语言）+ TRANSLATOR_GUIDE.md
├── stores/       9 个文件（pinia）
└── layout/ composables/ styles/ config/ types/
```

### 1.2 API 层铁律（`src/api/*.js`）

```js
import { http } from '@/utils/request';

export const listAssets = (params) => http.get('/api/v1/asset-market/list', params);
export const getAsset = (id) => http.get(`/api/v1/local-assets/${id}`);
```

1. **只 named import**：`import { http } from '@/utils/request'`。eslint `no-restricted-imports`
   **禁止 default 导入** `@/utils/request`（存量 43 文件走 overrides 临时放行待迁移 OPT-FE-03，新文件不许再加进豁免）。
2. 路径一律带 `/api/v1/` 前缀；id 用模板字面量拼接，不要字符串加号。
3. 命名语义化：`listXxx` / `getXxx` / `createXxx` / `updateXxx` / `deleteXxx` / `toggleXxx`。
4. **api 文件只放请求函数**，不放业务判断、不放 state、不放格式化逻辑。
5. 用请求函数名、参数和数据结构直接表达业务含义；业务缘由放独立文档，不写功能性注释。

### 1.3 路由（`src/router/`）

- 按业务域拆模块：一域一文件放在 `src/router/modules/`，由 `index.js` 汇总。
- `name` = PascalCase 组件名；`path` = kebab-case。
- **改路由必须同步仓根 `router-list.md`**：由 `scripts/gen_router_list.py` 从源码提取，供回归工具读取。
- 新路由要配新手引导（三层体系，见 `INTERACTION-STANDARDS.md` §5）。

### 1.4 组件规范

- 单文件组件 `<script setup>` + `<template>` + `<style scoped>`。
- `vue/multi-word-component-names: off`（Vue3 script setup 不需要 import Vue），但**仍然要求多词命名**，
  避免与 HTML 原生元素撞名。
- 表格/表单一律用 Element Plus 组件，不要手写裸 table + 裸 input（可访问性与风格统一）。
- 交互必须可访问：eslint 挂了 `vuejs-accessibility`，图标按钮要 `aria-label`。

### 1.5 eslint 规则（CI 阻断，`npm run lint:check`）

| 规则 | 值 | 说明 |
|---|---|---|
| `no-restricted-imports` | 禁 default 导入 `@/utils/request` | 见 §1.2 |
| `no-console` | `['warn', {allow:['warn','error']}]` | 生产禁 console.log |
| `no-unused-vars` | `['warn', {argsIgnorePattern:'^_', varsIgnorePattern:'^_'}]` | 下划线前缀=有意不用 |
| `vue/multi-word-component-names` | `off` | 见 §1.4 |
| warning 门 | **基线 63、门 80** | `npm run lint` 用 `--max-warnings=80`；新增 warning 会吃掉余量，**别留 warning** |

### 1.6 新手引导体系（CLAUDE.md 规则 5 的完整落地口径）

**任何新增业务功能（页面、模块、组件），开发完成前必须同步实现对应层级的新手引导**，纳入统一的三层引导体系，零例外。未实现引导的新功能 = 未完成，不允许提交推送。

体系已实现于 `user-web/src/composables/useOnboarding.ts`，三层结构：

| 层级 | 覆盖范围 | 触发方式 | 存储键前缀 |
|------|---------|----------|-----------|
| **全局导览** | 品牌/导航/侧边栏/通知/用户菜单/主内容区（6 步） | 首次登录自动 + 用户菜单「全局导览」 | `hivemtk_onboarding_completed_global` |
| **模块导览** | 14 大核心模块（各 3-4 步） | 进入模块首页自动 / `useModuleOnboarding(moduleKey)` | `hivemtk_onboarding_completed_module` |
| **页面导览** | 6 个核心页面（各 4 步） | 进入具体页面自动 / `usePageOnboarding(pageKey)` | `hivemtk_onboarding_completed_page` |

新增功能必须同步实现（同一任务内）：

1. **模块导览**（新增顶级菜单模块时）：在 `getModuleTourSteps()` 添加 `moduleKey` 配置（3-4 步：element 选择器、titleKey、descriptionKey、side），`zh.json`/`en.json` 的 `onboarding.module.{moduleKey}` 补中英文文案。
2. **页面导览**（新增核心业务页面时）：在 `getPageTourSteps()` 添加 `pageKey`（格式 `{routeName}`，如 `customer360-list`），4 步覆盖「筛选/工具栏 → 列表/主内容 → 详情/交互区 → 操作/配置区」，`onboarding.page.{pageKey}` 补文案。
3. **组件级引导**（复杂交互组件）：`driver.js` 的 `highlight(element, options)` 即时高亮，适用于首次使用的复杂表单、向导式流程。

选择器规范：全局/模块级用**语义化 class**（`.mh-stats-cards`、`.inbox-filter-bar`）；页面级在组件根元素加唯一标识 class（`<div class="c360-search-box">`）；**禁止** `nth-child`、深层嵌套 `> div > div`、动态生成 ID；新页面主容器加 `class="{pageKey}-page"`，关键区域 `{feature}-{area}`。

i18n 口径：命名空间 `onboarding.global` / `onboarding.module.{key}` / `onboarding.page.{key}`；每步含 `title` + `description`；中英文必须同时添加，描述需包含**功能定位 + 核心操作 + 关键特性**。

验收标准（新功能上线前逐项过）：模块/页面导览自动触发且高亮准确；4 步覆盖「筛选→列表→详情→操作」；中英文文案 100% 无缺 key；点击「完成」后 `localStorage` 正确标记不再弹；用户菜单/右键菜单可手动重看；切换语言文案即时生效。

技术栈锁定：**driver.js (MIT)** 已锁版本禁止更换；统一组合式 API `useOnboarding()` / `useModuleOnboarding()` / `usePageOnboarding()`；`App.vue` 首次登录自动启动全局导览，模块/页面级在对应组件 `onMounted` 调 `tryStart()`。文案缺失/选择器失效 = 构建时 i18n 检查失败或运行时控制台报警，必须修复；复用旧选择器导致高亮偏移 = 必须新增专用 class，禁止偷懒复用。

---

## 2. 桥接扩展（Chrome MV3，私有仓 `../hivemtk-bridge/`）

### 2.1 结构（实测）

```
../hivemtk-bridge/
├── manifest.json          MV3 清单，version 与 package.json 必须一致
├── src/
│   ├── background/        service_worker（index.js / injector.js / sse-client.js）
│   ├── content/           9 个 content script 入口（douyin/xhs/tiktok/bilibili/weibo/xianyu/jd/kuaishou/pdd）
│   ├── channels/          9 个渠道适配器（BaseAdapter 子类，平台 DOM 差异全在这一层）
│   ├── core/              21 个共享模块（channel-adapter / uplink / downlink / rate-limiter / sanitize / dom…）
│   └── popup/             Vue3 设置面板
├── scripts/               build.mjs / release.mjs / publish.mjs / install-extension.mjs / upload-platform-asset.mjs
└── test/                  vitest 用例
```

- `manifest_version: 3`；`background.service_worker: "background.js"`；CSP
  `script-src 'self'; object-src 'self'` ⇒ **禁止 inline script / eval / new Function**。
- content script 按域名精确挂（`https://*.douyin.com/*` 等 9 个），新增渠道必须同时加
  manifest 匹配 + `channels/<name>.js` 适配器 + `content/<name>.js` 入口。
- **`host_permissions` 保持全域是既定架构决策，勿"顺手收敛"**（2026-11-17 审计 T-06 实测）：
  `serverUrl` 是运行时用户可配的（`core/config-store.js`，落 `chrome.storage`），自建部署的
  user-server 可在任意域名/端口——收敛到平台域枚举会让 background 对自定义 server 的
  `fetch` 全部 403，等于打断 BYO-server 部署。注入面已由 `SUPPORTED_HOSTS`（injector.js）
  \+ manifest matches 双层限定，数据面由 http-relay 端点白名单（固定 4 个 `/api/channelbus/*`、
  `sender.id === chrome.runtime.id`、HTTPS、主框架）兜住；manifest 无 `externally_connectable`，
  网页不可直达。若未来确要收敛，路径是一次架构变更：`optional_host_permissions` +
  popup 填自定义 server 时 `chrome.permissions.request`（用户手势期授权）+ 中转层目标
  host 白名单——立项前任何单改 manifest 的动作都会破坏自建部署。

### 2.2 平台适配器的铁律（改 `channels/*.js` 前必读）

渠道适配器是**唯一**知道平台 DOM 长什么样的层。所有平台差异（选择器、消息 id、会话 id、
账号提取）必须关在 `channels/<platform>.js` 里，`core/` 只放平台无关逻辑。

1. **选择器改动必须真机核对**：用 ego-browser 打开真实页面读 DOM 后再改，不许凭记忆/猜。
   已有多轮实证教训：B站哈希类名 `_Msg_*` / `_SessionItem_*`（`.msg-item` 系全不命中）、
   微博 `.name .hidden` 藏 uid、小红书无发送按钮只能合成 Enter。
2. **消息 id**：`core/channel-adapter.js` 的 `_canonicalMsgId` 统一生成；同内容第 n 条加 `#<n>` 后缀。
   不要自造 id 规则。
3. **系统消息必须进漏斗**：平台通知/限流文案/「暂不支持该消息类型」等不能当客户消息上行触发 AI
   （各渠道 `isSystemText` / `isSystemMessage` 词表，`SYSTEM_TEXT_PATTERNS`）。
4. **账号与会话 id 取稳定值**：账号取 SSR/`window.SSR_RENDER_DATA` 等页面真实数据源，
   会话 id 取平台稳定 id（data-id / uid / hash 路由 mid），**不许用昵称派生 `conv:<昵称>`**
   （改昵称/同名会串台，P2-8 实测教训）。
5. **下行必须有风控**：`core/rate-limiter.js` 三层（全局间隔 + 账号桶 + 会话桶），
   新渠道不许绕过它直发。

### 2.3 隐私红线（硬禁止）

**源码零厂商域名字面量**：`douyin.com` / `xiaohongshu.com` 等平台域名只能出现在
`manifest.json` 的 `matches` 中；平台域名说明放独立文档，
业务代码不得硬编码。线上服务地址一律走构建注入 `__BRIDGE_ONLINE_SERVER__`
（`BRIDGE_ONLINE_SERVER=https://workapi.xapptool.cn npm run release`），
不带 env 的产物预填 localhost，**禁止把 localhost 包当线上包发**。

### 2.4 发版两道门（`npm run release` 前置，缺一 exit 1）

1. `package.json` 与 `manifest.json` **同时** bump 到同版本
   （历史事故 055fa098：只 bump manifest 到 1.2.1、package 停 1.1.0 ⇒ 发版链实际不可用）。
2. `scripts/release.mjs` 的 `CHANGELOGS` 必须有当前 version 条目。

版本历史：1.0.2 → 1.0.3 → 1.0.4/1.0.5 → 1.2.0 → 1.2.1 → 1.3.0。

---

## 3. 给 AI 编辑器的可判定约束

1. 改 `user-web/src/**` ⇒ 跑 `cd user-web && npm run lint:check && npm run test`。
2. 改 `../hivemtk-bridge/**` ⇒ 在私有扩展仓运行 `npm run lint && npm run test`。
3. 新 api 文件必须 named import `{ http }`；**不许** `import request from '@/utils/request'`。
4. 新增路由 ⇒ 同步仓根 `router-list.md`。
5. 改 `channels/*.js` 选择器 ⇒ 先 ego-browser 真机读 DOM，把证据写进提交信息。
6. 新增渠道 ⇒ manifest matches + channels + content 三处齐，缺一不发。
7. 扩展发版 ⇒ package.json / manifest.json / release.mjs CHANGELOGS 三处同版本。
8. **不许**在源码硬编码平台域名或线上地址（隐私红线）。
9. 安装/重载扩展 ⇒ 走 `npm run publish -- --reload`，**不许**移除重装
   （路径变 ⇒ 扩展 ID 变 ⇒ chrome.storage 全丢 ⇒ 可能重复发送历史消息）。

---

## 4. 深度参考

| 主题 | 文档 |
|---|---|
| 发布链 SOP（构建/安装/上链） | `docs/operations/RELEASE-PIPELINE.md` |
| 接口信封/toast/i18n/引导 | `docs/standards/INTERACTION-STANDARDS.md` |
| 测试规范 | `docs/standards/TESTING-STANDARDS.md` |
| 桥接架构 | `docs/bridge/BRIDGE-ARCHITECTURE-2026-08-14.md`（注意：该目录被 .gitignore 忽略，未入仓） |
| 路由工具输入 | 仓根 `router-list.md` |

## 5. embed-sdk（客服 Widget，ADR-011，2026-11-14 补章）

背景：初心审核实测发现本目录此前无标准章节、无机器门——自带 62 用例测试套件从未在 CI 跑过。本章与新增 CI 门 `ci-embed-sdk.yml` 一起补平。决策全文见 `docs/architecture/adr/ADR-011-chat-widget-embed.md`，此处只放编码必须踩住的口径：

1. **零运行时依赖是硬约束**：客户官网技术栈不可控（Vue/React/jQuery/原生），SDK 必须纯 JS 单文件 IIFE 嵌入（`marketing-chat-widget.iife.js`）；禁止引入任何 npm 运行时依赖，构建期也不得把依赖打进产物以外的方式引用。
2. **iframe 隔离**：Widget UI 跑在 iframe 里（嵌 `user-web` 的 `/chat/embed/:channel_ref`），外层只留悬浮按钮与通信；不直连业务 API。
3. **AppKey 软解析（可选）+ 访客消息轮询**：接入口径见 ADR-011 §2.2；改 `config.js`/连接逻辑前先读。
4. **附件访客直传七牛**（可 MinIO/OSS 替代）；**转人工走 NLP 关键词自动触发**（§2.6）。
5. **测试口径**：`node:test` 原生 runner、零 npm 依赖——`npm run test:all`（unit+boundary，62 用例基线，2026-11-14 实测全绿）；改 `src/**` 后必跑，CI `ci-embed-sdk.yml` 随 `embed-sdk/**`、`packages/**` 改动强制。
6. **packages/ 共享库**（browser-core/http-core）被管理端 `src/utils/request.js` 消费：改它 = 同时影响 Widget 与管理端请求层，两侧测试都要跑。
7. **发布口径未成文**：`dist/` 本地产出、git 不入库，PROD_TOPOLOGY 台账与 deploy-api.sh 均无 widget 上线记载——上线方式待立项补台账，在此之前不要臆测 widget 的线上版本。

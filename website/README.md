# HiveMTK 官网

HiveMTK · 私域 AI 营销操作系统的官方网站。基于 Vue 3 + Vite + vue-i18n（4 语言）+ vue-router 构建。

## 技术栈

- **框架**: Vue 3 (`<script setup>` SFCs)
- **构建工具**: Vite 8
- **路由**: Vue Router 4
- **国际化**: vue-i18n 9（中 / 英 / 日 / 阿语）
- **部署**: 线上 `https://xapptool.cn`——本地 `npm run build` 后把 `dist/` 整目录上传到服务器站点根（见「发布」章节，无发布脚本）

本站正文是**纯静态站**，无登录态。首页使用 15 秒黄昏骑行短片和模拟收件箱，复用 `concepts/2026-12-customer-next-step/` 的短片、封面和样式。常见问题页使用 `src/components/InboxFilm.vue` 的 18 秒短片。答复、跟进提醒和画像标签均为预设演示，开关只影响本页示例。小屏上，这两页的客服入口位于导航栏，避免遮挡视频控件。

**运行期外部依赖**为网页客服浮标。`index.html` 引用同源 `/widget-init.js`，由该脚本配置 `identifyCode` 并加载 `https://work.xapptool.cn/embed/marketing-chat-widget.iife.js`。现接入既有“官网体验客服”渠道。聊天 API 与 WebSocket 在 `work.xapptool.cn` 的 iframe 内运行，官网正文不直接调用后端或数据库。

> 它是在服能力，**不是死代码**：2026-10-23 曾被误判「指向已下线域名」删除，线上客服整块消失。判死规约、在服依赖清单、发布后自查命令见 `../../deploy/README.md` §9（`deploy/` 在工作区根、本仓之外，绝对路径 `~/Documents/www/go/hivemtk/deploy/README.md`，不入 git）。
>
> **构建门**：`scripts/postbuild.mjs` 校验页面实际引用 `/widget-init.js`、文件存在、全局配置和 `cid_` 识别码、SDK 地址，以及 CSP 对同源脚本、客服 SDK 与 iframe 的允许源。缺项即构建失败。构建门不替代发布后的 SDK 内容检查和浏览器打开面板验证；`npm test` 包含真实运行 postbuild 的缺失配置回归用例。

## 目录结构

```
website/
├── public/             # 静态资源（favicon、robots.txt、sitemap.xml、wechat.jpg）
├── scripts/            # 构建后处理脚本（postbuild.mjs：客服浮标硬门 + 按路由铺 index.html + 404 兜底）
├── src/
│   ├── components/     # Vue 组件（Navbar、Hero、Footer 等）
│   ├── composables/    # 组合式函数（useSite、useSiteContact、useToast）
│   ├── config/         # 内容配置（content.js）
│   ├── i18n/           # 国际化（4 语言模块）
│   ├── router/         # 路由配置
│   ├── views/          # 页面视图（Home、Features、Deploy、Docs 等）
│   ├── App.vue         # 根组件
│   ├── main.js         # 入口
│   └── style.css       # 全局样式
├── check_i18n.mjs      # 翻译词典完整性校验
├── dev-server.cjs      # 本机 dist 预览服务
├── vite.config.js      # Vite 配置（base = SITE_BASE = '/'，线上站点根路径）
└── package.json
```

## 启动说明

### 前置要求
- Node.js 20+
- 无其他依赖：本站不需要任何后端服务在跑

### 安装依赖

```bash
cd website
npm install
```

### 开发模式

本项目提供两种本地开发模式，**端口都是 8213**（一次只能起一种）：

1. **Vite 热更新开发**（推荐，源码修改实时生效）：
   ```bash
   npm run vite-dev
   ```
   访问 `http://127.0.0.1:8213/`。端口来自 `vite.config.js` 的 `server.port`。

2. **本地预览 dist 静态服务**（模拟线上站点根的静态托管行为，含 SPA fallback 与 404.html）：
   ```bash
   npm run dev
   ```
   启动 `dev-server.cjs`，端口在 `dev-server.cjs` 的 `const PORT = 8213` 配置。
   需先执行 `npm run build` 产出 dist/ 目录。`npm run preview` 是本命令的同义别名。

> `SITE_BASE = '/'` 是两处同步的同一字面量：`vite.config.js` 的 `base` 与 `dev-server.cjs` 的 `SITE_BASE`。线上是域名根路径托管，改托管路径须两处一起改。

### 构建生产版本

```bash
npm run build
```

产出 `dist/`，整目录上传到线上站点根。`postbuild.mjs` 在 vite build 之后补两类兜底产物：
`dist/404.html`（nginx `error_page 404 /404.html`，未知路径返回 404 状态码 + 该页，SPA 靠 `/:pathMatch(.*)*` 接管路由）
和按路由铺开的 `<route>/index.html`（让深链拿到真 200）。

## 发布（线上站点根目录，不用任何脚本）

发布只有一种方式：**本地构建 → 把 `dist/` 整目录上传到线上服务器的站点根目录**。
没有发布脚本、没有 CI 发布、不改域名、不替换任何 URL——构建产物本身就是线上要的东西。

```bash
# 1) 本地构建（产物落在 website/dist）
cd website
npm ci
npm run build            # vite build + postbuild（按路由铺 <route>/index.html、生成 404.html）

# 2) 上传：整目录覆盖线上站点根（--delete 清掉旧 hash 资源，避免残留文件堆积）
#    服务器别名 mtk-prod 见 ~/.ssh/config（101.35.252.112:57122，root）
#    --exclude=.user.ini：宝塔站点根那个文件带 immutable 属性，--delete 删它必报 EPERM
rsync -az --delete --exclude='.user.ini' -e 'ssh -p 57122' dist/ mtk-prod:/www/wwwroot/hivemtk/website/

# 3) 冒烟（状态码、引导引用与 SDK 内容）
curl -s -o /dev/null -w '%{http_code}\n' https://xapptool.cn/
curl -s -o /dev/null -w '%{http_code}\n' https://xapptool.cn/faq/
curl -s -o /dev/null -w '%{http_code}\n' https://xapptool.cn/pricing/
curl -fsS https://xapptool.cn/ | grep -Eo 'src="/widget-init\.js\?v=[a-f0-9]{12}"'
curl -fsS https://xapptool.cn/widget-init.js | grep -c 'identifyCode:'
curl -fsS https://work.xapptool.cn/embed/marketing-chat-widget.iife.js | grep -q 'MarketingChatWidget'
curl -s -o /dev/null -w '%{http_code}\n' https://xapptool.cn/does-not-exist-release-check
```

首页和有效子路由应返回 200，不存在路径应返回 404。`postbuild.mjs` 将客服脚本 SHA-256 的前 12 位写入 `?v=`，因此检查引用时要匹配完整的版本参数。SDK 必须返回 JavaScript 内容而非 SPA fallback。

在真实浏览器中，逐个点击“AI 回复”“AI 线索”“AI 客户”，确认首页短片分别跳到第 0、5、10 秒，常见问题页短片分别跳到第 2.5、6、12 秒。首页切换营业时间、试骑、维修咨询，核对各智能体开关和店员下一步。确认客服浮标可见、打开后 iframe 加载、关闭后面板隐藏。如未发送消息，应明确未覆盖消息发送与 AI 回复链路。

**服务器侧（一次性配置，与日常发布无关）**

| 项 | 值 |
|---|---|
| 站点根目录 | `/www/wwwroot/hivemtk/website`（`dist/` 内容平铺在此，无子目录） |
| Web 服务器 | 宝塔 nginx，站点配置 `/www/server/panel/vhost/nginx/xapptool.cn.conf` |
| HTTPS / SSL | 宝塔证书 `/www/server/panel/vhost/cert/xapptool.cn/fullchain.pem` + `privkey.pem`，443 已启用，HTTP 自动跳 HTTPS（证书在宝塔续期，不随发布变动） |
| 路由与 404 | rewrite 文件 `/www/server/panel/vhost/rewrite/xapptool.cn.conf` 使用 `try_files $uri $uri/ =404;`；配合 `error_page 404 /404.html`，有效路由实体目录返回 200，未知路径保留 404 |
| 数据库 | 同机 docker 容器 `mtk-postgres`（127.0.0.1:8202）、`mtk-redis`（127.0.0.1:8203）——**官网是纯静态站，运行期不连数据库**，这些容器服务于用户端 / 平台端后端 |

构建期没有任何环境变量与域名替换：`base` 固定为根路径 `/`（`vite.config.js` 的 `SITE_BASE`），
所以 `dist/` 可以直接铺到站点根，不需要在上传前 sed 任何东西。

## 配置口径

本站**没有任何构建期环境变量**：源码里 `import.meta.env` 只读 `BASE_URL`（Vite 由 `base` 注入，与 `.env` 无关），
因此仓库内不存在 `.env.example` / `.env.development` / `.env.production`，也不需要。

- 翻译词典：`src/i18n/modules/`（完整性由 `check_i18n.mjs` 校验，`MISSING_UNIQ=0` 才算绿）
- SEO：`index.html` 的 canonical/hreflang/JSON-LD、`public/robots.txt`、`public/sitemap.xml`

## 内容配置

所有页面文案集中在 `src/config/content.js`，修改该文件即可更新：
- 品牌信息（`brand`）
- 联系方式（`contact`）
- Hero 首屏内容（`hero`）
- 核心功能（`featuresSection`）
- 工程能力（`toolchainSection`）
- 工作流（`workflowSection`）
- 常见问题（`faqSection`）
- 技术规格（`techSpecs`）
- 部署指南（`deploySection`）
- 页脚（`footer`）
- 导航（`nav`）

## 开源协议

本项目以 **GNU Affero General Public License v3.0（AGPL-3.0）** 发布，详见 [../LICENSE](../LICENSE) 与 [../NOTICE](../NOTICE)。

- 任何对本项目的修改与网络服务提供（例如 SaaS / 云端 / API / 托管实例）均须按 AGPL-3.0 第 13 条向使用该服务的所有用户免费提供其修改后的完整对应源代码（Corresponding Source），且同样以 AGPL-3.0 开源
- 商业闭源集成 / 二次分发请先联系商务获取授权

商务合作 / 技术支持：`jideilvluoqun@gmail.com`

## 所在仓库

本站源码是 **hivemtk 仓库的 `website/` 目录**（不是独立仓库），线上发布 = 本地构建产物上传到服务器站点根：

- **主仓库（Gitee）**: [hivemtk](https://gitee.com/xhpmayun/hivemtk)
- **源码（GitHub）**: [xiaofang142/hivemtk](https://github.com/xiaofang142/hivemtk)（官网 = `website/` 目录）
- **平台端仓库（可选组件）**: [hivemtk-platform](https://gitee.com/xhpmayun/hivemtk-platform) —— 用户端默认 `PLATFORM_ENABLED=false`，不部署平台端也能完整运行

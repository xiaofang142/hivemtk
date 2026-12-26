# HiveMtk 部署运维手册

> **定位**：回答两个问题——**如何安装**、**装好之后日常怎么运维**。
> **事实基准**：本文所有端口、命令、环境变量均来自仓库源码（`user-server/internal/config/ports.go`、`Makefile`、`.env-example`、`docker-compose.yml`、`scripts/inference-host/`），未做任何推测性描述。
> **架构基线**：2026-08-17 推理栈宿主机化重构之后。

---

## 目录

1. [部署架构总览](#一部署架构总览)
2. [硬件需求](#二硬件需求)
3. [端口分配](#三端口分配)
4. [安装前准备](#四安装前准备)
5. [标准安装流程](#五标准安装流程)
6. [环境变量与配置](#六环境变量与配置)
7. [对外发布模式](#七对外发布模式)
8. [健康检查端点](#八健康检查端点)
9. [日常运维操作](#九日常运维操作)
10. [备份与恢复](#十备份与恢复)
11. [升级与回滚](#十一升级与回滚)
12. [部署向导（scripts/deploy-wizard.py）](#十二部署向导scriptsdeploy-wizardpy)
13. [推理降级档（inference.tier）](#十三推理降级档inferencetier)

---

## 一、部署架构总览

**核心结论先讲清楚：本项目的 Docker 只承载数据层（PostgreSQL + Redis），应用与推理全部跑在宿主机。**

```
┌─────────────────────── 宿主机 ───────────────────────────┐
│                                                          │
│  应用层                                                   │
│  ├─ user-server 二进制        默认监听 0.0.0.0:8204        │
│  │   （make user-build 产物，air 热重载用于开发；           │
│  │     SERVER_HOST=127.0.0.1 可把网口收回本机，见 §6.2）    │
│  └─ user-web 静态产物         由 Nginx 或任意静态服务托管   │
│                                                          │
│  推理层（scripts/inference-host/）                        │
│  ├─ llama-server · LLM       127.0.0.1:8207              │
│  ├─ llama-server · Embedding 127.0.0.1:8208              │
│  └─ llama-server · Rerank    127.0.0.1:8209              │
│                                                          │
│  数据层（Docker）                                          │
│  ├─ mtk-postgres (pgvector)  127.0.0.1:8202              │
│  └─ mtk-redis                127.0.0.1:8203              │
└──────────────────────────────────────────────────────────┘
```

为什么这样设计（摘自 `.env-example` 头部注释）：

- Docker 仅提供数据层，PG/Redis 端口绑定 `127.0.0.1`，不暴露公网；
- 推理走宿主机 llama.cpp（`scripts/inference-host/`），避免容器内 GPU/内存调度的额外复杂度；
- user-server 用二进制（生产）或 air 热重载（开发）运行；
- LLM 提供商配置不写死在文件里，而是通过后台「LLM 路由」页面写入数据库表 `llm_providers`，user-server 启动时经 `LoadProvidersFromDB` 加载；
- 合规基线：API Key 不落配置文件，`cloud_providers` 必须为空（禁止云端回落）。

## 二、硬件需求

| 资源 | 最低 | 推荐 | 说明 |
|------|------|------|------|
| CPU | 4 核 | 8 核 | x86_64 或 Apple Silicon（MLX 分支仅限 Mac） |
| 内存 | 8 GB | 16 GB | 三个 llama-server 进程常驻是内存大头 |
| 磁盘 | 60 GB SSD | 200 GB SSD | 含模型目录，建议给模型单独预留 ≥10 GB |
| GPU | 不需要 | 可选 | llama.cpp 无 GPU 也能跑，仅影响生成速度 |

> 数据层容器自身资源受限：docker-compose.yml 中 mtk-postgres 限制 768M、mtk-redis 限制 512M，不是资源消耗主体。

## 三、端口分配

**唯一权威来源：[ports.go](../user-server/internal/config/ports.go)。网上任何资料与本表冲突时，以代码为准。**

| 服务 | 端口 | 绑定 | 说明 |
|------|------|------|------|
| user-server API | **8204** | `0.0.0.0`（默认，全网卡） | 主 API（HTTP + WebSocket 同端口）。只给本机/内网代理用时设 `SERVER_HOST=127.0.0.1` 收回本机，见 §6.2 |
| PostgreSQL（Docker） | **8202** | 127.0.0.1 | 容器映射自 5432，宿主机侧永远是 8202 |
| Redis（Docker） | **8203** | 127.0.0.1 | 容器映射自 6379，宿主机侧永远是 8203 |
| platform-server | 8205 | `0.0.0.0`（默认，全网卡） | 可选组件，离线部署默认不启动。绑定地址走它自己的 `config.yaml` `server.host`（`internal/config/config_viper.go:188` 的 viper 默认值），**不读 `SERVER_HOST`** |
| Chromium CDP | 8206 | 内部 | 浏览器自动化调试口 |
| LLM (llama-server) | **8207** | 127.0.0.1 | 主对话模型 |
| Embedding (llama-server) | **8208** | 127.0.0.1 | bge-m3，1024 维 |
| Rerank (llama-server) | **8209** | 127.0.0.1 | bge-reranker-v2-m3 |
| PostgreSQL（本地开发直装） | 8232 | 127.0.0.1 | 仅 `DB_PORT` 未被 .env 覆盖时的开发默认值 |

> ⚠️ 常见误解纠正：**不存在"WebSocket 独立端口 8205"**。8204 同时承载 HTTP 与 WS；8205 是平台端端口。

## 四、安装前准备

### 4.1 软件依赖

| 软件 | 版本要求 | 用途 | 验证命令 |
|------|---------|------|---------|
| Go | **1.26+**（go.mod 声明 1.26.0） | 编译 user-server | `go version` |
| Node.js | 18 LTS+ | 构建 user-web / embed-sdk | `node -v` |
| Docker + Compose | 稳定版 | 数据层容器 | `docker compose version` |
| psql 客户端 | 14+ | 执行初始化 SQL | `psql --version` |
| git | 任意近期版本 | 拉取代码 | `git --version` |
| make | 系统自带 | 所有运维入口 | `make --version` |

```bash
# Ubuntu 22.04 / Debian 12 参考安装
apt-get update && apt-get install -y \
  curl wget git make postgresql-client \
# Go 1.26 与 Node 18 请按官方渠道安装，发行版仓库版本可能过旧
```

### 4.2 获取代码

```bash
git clone <你的仓库地址> hivemtk
cd hivemtk
```

## 五、标准安装流程

以下六步即 `make help` 体系覆盖的完整链路。**每一步都有对应 Makefile 目标，不要手拼 docker 命令。**

### 第 1 步：生成环境配置

```bash
make install
```

行为：复制 `.env-example` 为 `.env` 并提示你修改敏感字段。**必须**手工编辑 `.env`：

```bash
# 三把必改（全部要求强随机值，可用 openssl rand -hex 32 生成）
POSTGRES_PASSWORD=
REDIS_PASSWORD=
JWT_SECRET=               # ≥32 字符，不足启动时直接 panic
FIELD_ENCRYPTION_KEY=     # 第四把：只服务"加密落库"这条路径。启动不校验它，
                          # 但没配的话写 SMTP 凭据时会 fail-closed 直接报错
                          # （internal/email/service/email_smtp.go:24），
                          # GEO 平台凭据则降级明文存储并打告警
MERCHANT_API_SECRET=      # 仅开启平台集成时需要：出站请求的 HMAC 签名密钥（internal/platform/client.go:79）
```

> 历史版本这里还要求 `PLATFORM_LICENSE_SECRET`（商户授权签名）。该键在 user-server 与
> platform-server 两侧代码里都已无任何读取点（2026-09-21 逐仓 grep 复核），授权流程整体下线后不再需要设置。
>
> `PLATFORM_ADMIN_PASSWORD` 同样已退出用户端配置面（2026-11-11 L-1）：`/platform/*` JWT 代理
> 通道整体删除后 user-server 不再读取该键（历史占位、零消费者），开启平台集成只需
> `MERCHANT_API_SECRET`。平台端（hivemtk-platform）仍消费同名键 seed 首个平台超管——配置在
> 平台仓自己的 `.env`，本仓 `.env` 无需设置。第十二节部署向导仍会收集该键属历史遗留，写入与否不影响用户端运行。

> **推荐：用部署向导代替手工编辑 `.env`。** `python3 scripts/deploy-wizard.py` 会交互收集
> 上面这些密钥，对仍是占位值（`ChangeMe_*` / `your_*`）的自动替换为强随机值，其余键与注释
> 逐字节保留；生成后用 `python3 scripts/deploy-wizard.py --check` 只读自检（退出码 0=无硬错误）。
> 详见[第十二节](#十二部署向导scriptsdeploy-wizardpy)。

### 第 2 步：启动数据层

```bash
make db-up        # 拉起 mtk-postgres + mtk-redis（缺密码会启动失败）
make db-ps        # 确认两个容器 healthy
```

### 第 3 步：初始化数据库

```bash
PGPASSWORD=<你的POSTGRES_PASSWORD> psql -h 127.0.0.1 -p 8202 -U admin -d user_db \
  -f migrations/init-user-db.sql
```

该脚本做的事：启用 `vector` / `uuid-ossp` 扩展，创建 `knowledge_embeddings`（1024 维）、`rag_products`、`knowledge_documents` 等核心表。**其余业务表由 user-server 启动时的 GORM AutoMigrate 自动建齐，无需手动跑全量迁移。** 编号迁移脚本（`migrations/001~055_*.sql`)供需要精确复现历史结构时按序手工执行。

### 第 4 步：下载模型并启动推理栈

```bash
make inference-host-install   # 编译/安装 llama.cpp，写入 env.sh
make inference-host-models    # 按 .env 中 profile 下载 LLM/Embedding/Rerank 三个 GGUF
make inference-host-up        # 拉起 8207/8208/8209 三个 llama-server
make inference-host-status    # 确认三个端口就绪
make inference-host-warmup    # 可选：预热，消除首请求冷启动延迟
```

模型档位由 `.env` 的 `HIVEMTK_PROFILE` 控制（dev/prod 等），调参只改 `.env`，不改 `scripts/inference-host/models.env`。

### 第 5 步：构建并启动后端与前端

```bash
make user-build    # CGO_ENABLED=0 go build → user-server/bin/user-server
make web-build     # cd user-web && npm install && npm run build
make sdk-build     # 可选：构建 embed-sdk 网页挂件

# 启动后端（前台运行便于首次观察日志）
cd user-server && set -a; source ../.env; set +a; ./bin/user-server
# 或按 systemd 单元注册守护进程（ExecStart 指向 ./bin/user-server）
```

前端构建产物（`user-web/dist`）可由 user-server 直接托管（`embed_static_routes.go`，路径 `../user-web/dist`），也可部署到 Nginx 或任意静态服务器。

### 第 6 步：验证

```bash
curl http://127.0.0.1:8204/healthz      # 存活探针，期望 HTTP 200
curl http://127.0.0.1:8204/readyz       # 就绪探针
curl http://127.0.0.1:8204/health       # 含数据层依赖状态
curl http://127.0.0.1:8208/v1/models    # Embedding 服务模型清单
```

四个请求都通，即完成最小可运行部署。浏览器打开前端地址登录后台。

## 六、环境变量与配置

配置读取优先级：**环境变量 > config.yaml > 代码内默认值**。`.env` 由 `make install` 生成、进程启动前 source 注入。

### 6.1 必须正确设置

| 变量 | 要求 | 缺失/非法后果 |
|------|------|--------------|
| `POSTGRES_PASSWORD` | 强密码 | mtk-postgres 容器拒绝启动 |
| `REDIS_PASSWORD` | 强密码 | mtk-redis 容器拒绝启动 |
| `JWT_SECRET` | ≥32 字符 | user-server 启动 panic（测试专用短密钥仅在 test 模式放行）。代码先读 **`USER_JWT_SECRET`**，为空才回落到 `JWT_SECRET`（`internal/pkg/utils/jwt.go`）；两个都没有或都短于 32 字符即 panic，**不存在硬编码兜底密钥** |
| `FIELD_ENCRYPTION_KEY` | ≥32 字符 | 加密字段功能不可用；**轮换会使既有加密数据失效** |
| `MERCHANT_API_SECRET` | ≥32 字符 | **仅 `PLATFORM_ENABLED=true` 时才是必须**（离线部署默认关态，整条签名链路不装配，此键不参与读取）。开启后缺失/与平台端不一致 ⇒ merchant-api HMAC 签名鉴权失败（user-server 经 config/platform.yaml `secret: "${MERCHANT_API_SECRET}"` 消费） |
| `DB_HOST` / `DB_PORT` | 默认 `127.0.0.1:8202` | 连不上库直接启动失败 |

### 6.2 按需设置

| 变量 | 默认 | 何时需要设 |
|------|------|-----------|
| `PUBLIC_BASE_URL` | 空 | **部署 Telegram/飞书等被动回调渠道时**部署级兜底。优先级（B18 翻转）：参数中心 `urls.public_base_url`（按租户）> 本 env > config.yaml 遗留字段。格式 `https://域名`（不带路径、不带尾斜杠）；全空则这些渠道自动降级 polling 模式（仅单实例可用） |
| `PLATFORM_API_HOST` | `http://127.0.0.1:8205` | 平台端不在本机时改为其实际地址。注意实际读取的是 `PLATFORM_API_HOST` 不是 `PLATFORM_API_URL` |
| `SERVER_HOST` | `0.0.0.0` | **要把 user-server 网口收回本机时设 `127.0.0.1`**（存量实例不换超管口令时的加固路线，见 §6.2 末「换掉已经装好的那台」段）。改了要重启进程才生效；同机不同端口的数据层不受影响。设了它，`hivemtk-bridge`、真机浏览器扩展等**从另一台机器**打 8204 的用法会全部连不上（这正是"收回"的含义），单人本机部署才设 |
| `CORS_ALLOW_ORIGINS_USER` | 见 .env-example | 前端域名与 API 不同源时，把前端 Origin 加入白名单 |
| ~~`QINIU_*`~~ | 已退役 | 2026-11-17 SaaS 配置面改造：七牛凭据唯一来源是租户级 `obs_config` 表（管理端「系统设置 → 对象存储」页），env 配了不生效 |
| `LLM_*` / `EMBEDDING_*` / `RERANK_*` | 见 .env-example | 控制推理栈下载哪个模型、监听哪个端口 |
| `MAX_JSON_BODY_MB` | `8` | 全局 JSON/表单请求体上限（MB），超限直接 413。只兜"没另设上界的内部口"，比各端点自己的封顶更宽时不参与；迁移期要灌大 payload 时**显式设 0 关闭**（负数同义），别改成改代码 |
| `AI_AUTO_REPLY_DENIED_MARKERS` | `sagex` | 逗号分隔的入站事件 `Extra` 拒绝标记；命中后保留入库但不触发 AI 回复。未设置时拒绝 SageX 标记，显式空字符串会清空列表。启动时读取，修改后需重启；放开前按[渠道自动回复策略](operations/CHANNEL_AI_REPLY_POLICY.md)完成出站验收 |
| `AI_AUTO_REPLY_DENIED_CHANNELS` | 空 | 逗号分隔的入站渠道拒绝列表，按 `event.Channel` 匹配；去除首尾空白并转小写。命中后不触发 AI 回复，未命中仍须通过账号级策略。启动时读取，修改后需重启 |
| `SEED_PASSWORD` | `Seed@123456` | seed 写进 `system_users` 的 admin 与演示坐席统一口令，优先级 `SEED_PASSWORD` > `ADMIN_PASSWORD` > 该默认值（`cmd/seed/seed_users.go:32`）。**只有跑 `scripts/bootstrap.sh` 或 `go run ./cmd/seed` 才会写入它**——`make install` / `make dev` 不 seed（docker-compose 里的 `admin` 是数据库用户，不是后台账号）。这个默认值随开源仓库公开（文档与 FAQ 种子数据里都写着），**装到别人连得上的机器上就必须显式设**；bootstrap 用默认值启动时会打 warn（本文件下方那条"换掉已经装好的那台"注记解释了为什么**存量实例重跑无效**），直接 `go run ./cmd/seed` 则不会。取值走 `SEED_PASSWORD="…"` 注入，勿改成代码常量 |

以下这些键此前**只存在于代码里**（`.env-example` 与本文都没提），列出来是因为每一个都会改变安全姿态或身份口径，运维不知道它们存在比知道更危险。默认值一律取最严/最窄的一侧。

| 变量 | 默认 | 作用与设置后果 |
|------|------|-----------|
| `INGRESS_API_KEY` | 空 | 统一入站口 `POST /api/chat/ingress` 的 `X-Ingress-Secret` 密钥。**空即 503 拒绝**（fail-closed），要用该入口必须配。503 文案一度误印 `INGRESS_SECRET`（全仓无人读该键），照提示配置会永远 503 —— 以代码读取的 `INGRESS_API_KEY` 为准 |
| `BRIDGE_INGEST_TOKEN` / `BRIDGE_INGEST_TOKEN_PREV` | 空 | 桥接 WS 入站鉴权 token。DB 里的 `bridge_ingest_token` 优先，DB 无值才读 env；`_PREV` 供轮换期同时接受旧 token。两者都缺 ⇒ 接口 503 拒绝 |
| `BRIDGE_INGEST_AUTH` | 非 `off` | 只有在上面两个 token 全缺、且该端口**只暴露于可信内网**时才设 `off`，它把入站退回"无鉴权放行"。别拿它当配置缺失的 workaround |
| `ONEID_SALT` | 源码固定串 | OneID 手机号/邮箱哈希的盐。**只能在库里还没有客户之前设定**：换值会让存量 `customers.phone_hash` 与 `unified_id` 全体错位（按哈希查不到人 ⇒ 同一客户被建成第二条记录）。多实例必须同值，否则两台机器给同一手机号算出两个 OneID |
| `BRUTE_FORCE_DISABLED` | 关 | `1`/`true` 关闭登录爆破锁定。该判定在**包级变量初始化时求值**，运行中改环境变量无效，只能改完重启 |
| `ALLOW_INSECURE_WEBHOOK` | 关 | `true` 时对"渠道账号压根没配密钥"的回调跳过验签（每次跳过打 warn；已配密钥的账号不受该开关影响）。受启动护栏约束：`APP_ENV` 非开发值时进程**直接拒绝启动** |
| `ALLOW_INSECURE_TELEGRAM_WEBHOOK` | 关 | Telegram 专用：`true` 跳过 secret 校验。双重条件——开关必须是字面量 `"true"` **且** `APP_ENV`/`MODE` 为开发值（或 `GIN_MODE=debug`），生产误设**既不放行也不静默**，启动即失败。这是三把旁路开关里最后补上护栏的一把（2026-10-10） |
| `MARKETING_WEBHOOK_ALLOW_INSECURE` | 关 | 营销流 webhook 动作的 SSRF 闸门（只允许 https + 非内网地址）豁免开关。**只在 `APP_ENV=development`（或 `GIN_MODE=debug`）下生效**；生产设了也不放行，每次豁免打 warn |
| `ALLOW_SELF_RESTART` | 关 | `true` 才允许「系统运维」接口让本进程退出重启 |
| `WS_AGENT_ALLOW_ALL_USERS` | 关 | `true` 放开坐席通知订阅的角色限制（默认仅 admin/manager/staff/customer_service，见 R14-3 的 403 重连循环） |
| `TOOL_PERMISSION_DEFAULT_DENY` | 关 | 工具权限白名单的缺省姿态：**不设＝白名单外放行**，设 `true` 才拒绝。生产建议设 |
| `TOOL_PERMISSION_WHITELIST_SEED_FILE` | 空 | 工具权限白名单的种子文件路径（JSON：工具名 → 允许/拒绝）。**文件不存在或格式坏时按空种子处理并告警**，不会放宽到全放行——缺省姿态仍由 `TOOL_PERMISSION_DEFAULT_DENY` 决定。与 `TOOL_PERMISSION_DEFAULT_DENY` 配套：先从 `would_deny` 统计导出实际在用工具名落种子，再考虑收紧默认 |
| `TOOL_RISK_STATS_FLUSH_INTERVAL` | `30s` | 工具风险判定 `would_deny` 统计的刷盘间隔（`internal/app/permission_wiring.go`）。统计落 `platform_config_kv`（键 `agent_tool_risk_stats_v1`），无新表；间隔越短重启丢的计数越少，代价是更频繁的 KV 写。只在风险判定层挂载后生效 |
| `ORDER_WEBHOOK_NONCE_STRICT` | 关 | 设 `on` 开启商机回调 nonce 严格重放校验 |
| `SMS_ALLOW_NIGHT_SEND` | 关 | `true` 绕开 22:00–08:00（CST）夜间不发短信的限制 |
| `APP_ENV` / `MODE` / `GIN_MODE` | 无 | **开发环境判定**（`config.IsDevelopmentEnv`）：按 `APP_ENV` → `MODE` 取第一个非空值，`dev|development|debug|test|testing|local` 算开发；三者都空时再看 `GIN_MODE=debug`。都不设 ⇒ 按**生产**姿态走，这决定了多把安全闸的强度：`MASTER_KEY` 缺失时生产拒绝启动、`ALLOW_INSECURE_WEBHOOK=true` 或 `ALLOW_INSECURE_TELEGRAM_WEBHOOK=true` 时生产拒绝启动、`MARKETING_WEBHOOK_ALLOW_INSECURE` 与 Telegram 旁路只在开发姿态下才放行。**别指望"没设就是开发"**——没设恰恰是最严的那一侧 |
| `EMAIL_TRACKING_SECRET` | 空 | 邮件追踪 token 的 HMAC-SHA256 密钥（`internal/service/email_tracking.go`）。**未配置时签发与校验双双 fail-closed**：签发返回错误、校验直接拒。此前它退化成"空密钥自签自验"，任何人按公开的 claim 结构都能算出合法签名 ⇒ 伪造打开/点击事件、伪签他人邮箱的退订。token 有效期 90 天，轮换即让存量追踪链接失效 |
| `EMAIL_UNSUBSCRIBE_SECRET` | 空 | 邮件退订链接 token 的 HMAC-SHA256 密钥（`internal/service/email_unsubscribe.go`）。**未配置时签发与校验双双 fail-closed**：签发返回错误、校验侧拒绝**所有** token（包括 `payload.` 这种空签名——空密钥下 `hmac.Equal(空,空)` 为真，所以"没配密钥"绝不能当成一种校验，否则任何人都能伪签别人的退订链接）。有效期 30 天，轮换即让存量退订链接失效 |
| `MASTER_KEY` | 空 | 凭证盘 AES-256-GCM 主密钥，**≥32 字节**（`internal/secrets/aesgcm.go`）。缺失/过短时 `Ready()` 为 false，加解密降级为明文读写 + WARN；**生产环境（`APP_ENV`/`MODE` 非开发值）装配层据此拒绝启动**。任意路径泄露即整盘作废，建议由 secret manager 注入；改值不会自动重加密存量 |
| `FF_LTC_REACH_GATE` | `off` | 外发审批闸门模式 `off\|shadow\|block`（`internal/app/reach_gate_wiring.go`）。`shadow` 只留痕不拦，`block` 真拦；写布尔真值（`true`/`1`）一律按 `shadow` 处理并告警——给真人发短信不可撤回，转阻断必须在 env 里写出 `block` 这个词。依赖 `FF_LTC_APPROVAL_GATE` 未接线时**拒绝装门**（没有裁决来源的门只能恒放或恒拒，两种都长得像在拦） |
| `FF_TOOL_PERMISSION_ENFORCE` | `off` | 工具风险判定层 `off\|shadow`（`internal/app/permission_wiring.go`）。**这个构建里没有阻断态**：写 `enforce`/`block`/`true` 一律按 `shadow` 挂载并显式告警"它拦不住任何东西"（转阻断排在 P9）。别以为写了 `enforce` 就在拦 |
| `LTC_RECOVERY_WORKER_BATCH` | `20` | 挽回队列单轮处理上限，可用区间 `[1,500]`；非整数或超界 ⇒ 告警并沿用默认（`internal/service/recovery_queue_worker.go`）。前提是 `FF_LTC_RECOVERY_WORKER=enforce` |
| `LTC_RECOVERY_WORKER_INTERVAL` | `5m` | 挽回队列轮询间隔（Go duration 写法，如 `30s`/`5m`）。低于 `30s` 抬到 `30s`，否则一轮没跑完下一轮就起、同一条会被两轮领走 |
| `LTC_RECOVERY_WORKER_BACKOFF` | `24h` | 重试退避基数（同时是无文案项的推后幅度）。小于触达冷却窗口时抬到"冷却窗口 + 余量"，否则每次到期都只换来一次 cooldown 拒绝，白耗一轮 |
| `FF_LTC_COLLECTION_JOB` | `off` | 催收任务（逾期应收自动提醒 + 越过升级线转人工待办）的三态开关 `off\|shadow\|enforce`（`internal/service/collection_job.go`，解析复用挽回 worker 的 `parseRecoveryWorkerMode`，别名口径与它同一份）。`off` 连轮询协程都不起、一轮都不扫；`shadow` 只选路不发不写；`enforce` 才真给真人发提醒。**env 这一档在装配期读一次 ⇒ 改档要重启**；每轮现读的是第二把锁 `ltc.config` 的 `collection` 阶段档（它关着的每一轮一次查询都不发，一键回滚要下一轮就咬得住，指的是这一把）。写布尔真值（`true`/`1`/`on`）一律按 `shadow` 处理并告警——短信不可撤回，要真发必须显式写 `enforce` |
| `LTC_COLLECTION_JOB_BATCH` | `20` | 催收单轮扫描封顶（对应 `ScanOverdue` 的 limit），可用区间 `[1,200]`；非整数或超界 ⇒ 告警并沿用默认。上限比挽回队列的 `[1,500]` 窄是代价决定的：单轮内每行一次商机读（应收表上没有客户列，身份按 `bills.opportunity_id` 现推），批越大跨表读越多 |
| `BROWSER_JEV_ENABLED` | 关 | JEV 外部决策服务总开关（`internal/browser_automation/service/jev.go`）。**铁律：默认关闭**——未置位时每轮 plan 原样走内置 Brain 路径，一个字节都不发往外部。取值 `1/true/on` 才开启 |
| `EGOLITE_ASSET_TRUST_PUBKEY` | 空 | egolite 资产包通道的 ed25519 信任公钥（**base64 std 编码的 32 字节 raw key**，`internal/egolite/asset_package.go`）。未配置 ⇒ 带签名的资产直接报错（不是放行），未签名旧资产正常装；配置后 ⇒ 带签名资产强制三重校验（ed25519 验签、签名算法白名单、清单公钥指纹与本机一致），未签名仍放行（兼容存量）。**缺失不放宽姿态，配置才收紧**——发布签名资产的部署必须配它 |
| `BROWSER_JEV_ENDPOINT` | 空 | JEV `DispatchStructured` 的端点地址（无 scheme 时按 http 补齐）。为空 ⇒ JEV 侧不可用，退回内置 Brain 路径并打 warn。它同时是 `BROWSER_JEV_MODEL` 的生效前提：只设 MODEL 不设 ENDPOINT 时覆盖被忽略并显式告警——模型名长在 provider 上，没有 provider 就无处可挂 |
| `BROWSER_JEV_API_KEY` | 空 | JEV 端点的鉴权密钥，作为 `Authorization` 头发出。空 ⇒ 不带该头（端点自身若要求鉴权会 401，届时回退内置 Brain） |
| `BROWSER_JEV_MODEL` | 空 | 覆盖 JEV 路由里 provider 声明的模型名。**仅在 `BROWSER_JEV_ENDPOINT` 已设时生效**；单独设置会被忽略并告警（见上一行） |
| `BACKUP_BASE_DIR` | `./backups` | 备份落盘根目录（`internal/storage/backup_source.go`）。换盘或挂独立卷时设成挂载点 |
| `RESTORE_TMP_DIR` | `./restore_tmp` | 恢复流程的暂存根目录（还原期间解包落在这里再入正式库）。与大备份同盘时建议指到独立卷，否则还原期可能把目标卷写满 |
| `LTC_COLLECTION_JOB_INTERVAL` | `6h` | 催收轮询间隔（Go duration 写法，如 `30m`/`6h`）。非法时长 ⇒ 告警并沿用默认；低于 `30m` 抬到 `30m` 并告警——一轮没跑完下一轮就起时，同一张单会被两轮各领一次（提醒窗的锁拦得住外发，但报告会开始大量出现 `reminders_held`） |
| `FF_LTC_ORDER_DRAFT_DB` | `off` | 订单草稿持久化三态 `off\|shadow\|on`（`internal/app/order_draft_wiring.go`，常量 `OrderDraftFlagEnv`；**装配期读一次 ⇒ 改档要重启**）。`off` 不装配草稿运行时（`order_drafts` 无写入方、到期草稿无人清扫，与交付前一致）；`shadow` 读走内存并镜像进库、`Durable` 仍为 false（**重启仍会丢**，只用于对照）；`on` 才把权威副本交给库（拿不到 DB 句柄时底座退回内存并打 ❌ 告警）。布尔真值（`true`/`1`）按 `shadow` 处理并告警，不认识的值按 `off`。转 `on` 前先核对 `/api/agent/order-drafts/stats` 的 counts 与 mirror.row_counts |
| `FF_LTC_HANDOFF_SLA_JOB` | `off` | 转人工待办 SLA 超时闭环三态 `off\|shadow\|enforce`（`internal/app/human_task_sla_wiring.go` + `internal/service/human_task_sla_job.go`；**装配期读一次 ⇒ 改档要重启**）。`off` 不装配（逾期只被数、不被办）；`shadow` 只扫只数打日志、**一条不写**；`enforce` 才真写——逾期给责任人发站内提醒、拖过完整 SLA 窗口再向管理员广播升级（不新增 human task kind）。布尔真值按 `shadow` 处理并告警——要真写必须显式写 `enforce`；不认识的值按 `off` |
| `FF_LTC_SALES_TRIGGER` | `off` | AI 谈单响应后的分发路径开关，**只有开/关两态**（`internal/app/order_draft_wiring.go`，常量 `SalesTriggerFlagEnv`；**装配期读一次 ⇒ 改档要重启**）。关（默认）走既有 `CreateDraftsFromSalesResponse` 只建草稿，行为与从前逐字节一致；真值（`true`/`1`/`yes`/`on`）改走 `SalesActionTrigger.TriggerAfterSales`（打标/推旅程/建草稿/排跟进/记事件五类副作用一次到位）。与 `FF_LTC_ORDER_DRAFT_DB` 是**互斥分流不是叠加**：同一意向被两条路径各处理一次会让 pending 草稿数量翻倍（3 → 6），那是假订单数据。这里不设 shadow 档（行为开关没有可观察中间态），不认识的值按关处理并告警 |
| `TOOL_CIRCUIT_BASE_COOLDOWN` | `30s` | 按工具熔断的起始冷却，可用区间 `[1ms,1h]`。非法时长或超界 ⇒ 告警并沿用默认；五项参数各自校验，配错一项不拖累其余（`internal/app/tool_circuit_breaker_wiring.go`） |
| `TOOL_CIRCUIT_MAX_COOLDOWN` | `5m` | 熔断冷却的指数退避上限，可用区间 `[1ms,24h]`。小于 `TOOL_CIRCUIT_BASE_COOLDOWN` 时抬到 base，否则退避被反向夹住 |
| `TOOL_CIRCUIT_BACKOFF_MULTIPLIER` | `2.0` | 每多熔断一次的冷却倍率，可用区间 `[1,100]`；非数字或超界 ⇒ 沿用默认 |
| `TOOL_CIRCUIT_FAILURE_THRESHOLD` | `5` | 同一工具连续失败几次就熔断它，可用区间 `[1,1000]`；非整数或超界 ⇒ 告警并沿用默认（默认值来自 `tooluse.DefaultCircuitBreakerConfig()`，`internal/aiagent/agent/tooluse/circuit_breaker.go:50`）。这一层熔断挂在 executor 的装饰链上，与 ToolRouter 内部"失败即换同类工具"的那条短路各算各的，重置端点 `/agent/tools/circuit/reset` 只管后者 |
| `TOOL_CIRCUIT_HALF_OPEN_ATTEMPTS` | `1` | 熔断进入半开态后最多放几次试探请求，可用区间 `[1,100]`。默认 `1` = 一次试探定生死（成功即闭合、失败立刻重新熔断）；调大等于允许坏工具在恢复期连着挨几次真实调用，只在观察某工具抖动时临时设 |
| `TOOL_AUDIT_QUEUE_SIZE` | `10000` | 工具审计异步落库队列的容量，可用区间 `[1,200000]`（`internal/app/tool_audit_wiring.go`）。**队列满 ⇒ 那一条只进内存缓冲、不落库**，所以它是"突发写入从哪一刻开始掉 DB 侧"的唯一可调旋钮；只在 `FF_TOOL_AUDIT_DB` 打开时生效 |
| `TOOL_RISK_OBSERVED_RETAINED` | `2000` | 风险观察器在保留窗内留存的判定条数上限，可用区间 `[10,100000]`（`internal/app/permission_wiring.go`）。它不改变计数口径（环形留存，见 `tooluse.NewMemoryRiskObserver`），调小只是让"能回看的历史"变短 |
| `TELEGRAM_POLLING_ENABLED` | 未设置 | `1`/`true`/`yes` 强制启用 polling，`0`/`false`/`no` 强制禁用；**未设置则自动判定**：配了 `external.public_base_url` 就注册 webhook 并禁用 polling，没配（内网/本地）自动启用 polling（`internal/service/telegram_polling.go`）。polling 只能单实例跑，多实例部署须显式设 `0`，否则同一消息被多台机器各拉一遍 |
| `CONTENT_GUARD_API_ENABLED` | 关 | 内容安全闸的**外部审核源**总开关（`internal/app/content_guard_wiring.go`）。**默认关＝数据零出域**：关着的运行时不构造 HTTP 客户端，一个字节的用户原文都不外发，审查只用本地词库。开它＝把用户原文发给第三方，属数据出域决策，必须由部署方显式做；**开了也只是第一把锁**，策略里的 `api_enabled` 还要再开一次（双重显式），任一处关着都不外发 |
| `CONTENT_GUARD_API_ENDPOINT` | 空 | 外部审核端点完整 URL（自家网关或云厂商代理，请求/响应形状见 `internal/contentguard/provider/provider.go` 包头注释）。`CONTENT_GUARD_API_ENABLED=true` 但本键为空 ⇒ 打 warn 并按"不启用外部审核"降级（不瞎猜地址） |
| `CONTENT_GUARD_API_TOKEN` | 空 | 外部审核端点的 Bearer 令牌，空 ⇒ 不带 `Authorization` 头 |
| `CONTENT_GUARD_API_HOSTS` | 空 | 逗号分隔的主机白名单（`host` 或 `host:port`）。**非空才校验**；为空时只允许 https——即"要么给白名单，要么只能走 TLS 到任意主机"。自建审核服务在私网 http 上时**必须**同时填本键与 `CONTENT_GUARD_API_ALLOW_INSECURE` |
| `CONTENT_GUARD_API_TIMEOUT_MS` | `3000` | 单次外部审核调用超时（毫秒）。超时／报错一律降级为"仅本地词库结论"，不会因为外部不可用而全量放行或全量拦截；但配得太大会让审查结果滞后于消息（判定仍不影响回复链路，见 ADR-017） |
| `CONTENT_GUARD_API_ALLOW_INSECURE` | 关 | 允许 `http` 与私网地址（`provider.HTTPConfig.AllowInsecure`）。**仅供本地联调／内网自建审核服务**，公网部署设它等于把用户原文放在明文上送 |
| `CONTENT_GUARD_WORKERS` | `2` | 异步审查 worker 协程数（装配期读一次 ⇒ 改档要重启）。审查跑在专用 worker 里，不占请求协程；调大只加快积压消化，不会让单条审查变快 |
| `CONTENT_GUARD_BATCH` | `32` | 单轮领取任务条数（worker 从 `guard_tasks` 领批）。配得比 `CONTENT_GUARD_WORKERS` 小不会报错，但每轮必有 worker 空转一次 |
| `CONTENT_GUARD_POLL_MS` | `2000` | 队列轮询间隔（毫秒）。正常路径靠进程内 notify channel 唤醒，本值只决定"兜底轮询"多快发现漏唤醒的积压（跨进程写入、notify 丢失时的那条保险） |
| `CONTENT_GUARD_MAX_ATTEMPTS` | `5` | 单条审查任务最多尝试次数。用尽即转 `failed` 死信（不再重试，也不留在 `pending` 里污染积压数）。死信**落表不落日志**：`guard_tasks` 留有 `status=failed` 行与最后一次错误；**本次没有死信列表端点**（`GET /api/manage/content-guard/stats` 只给 `pending_tasks` 与流水线计数），查死信需直查表——异步链路约束见 [ADR-017](architecture/adr/ADR-017-content-guard-async-pipeline.md)。 |
| `BROWSER_ALLOW_PRIVATE_HOSTS` | 空 | 浏览器自动化导航的私网目的地白名单，逗号分隔：精确主机名、`*.后缀` 通配、IP（可带端口）或 CIDR（`internal/browser_automation/service/navigation_policy.go`，每次判定时读取）。不设时私网、回环、链路本地及云元数据地址一律拒绝。**只给内网测试站点和本地调试开口子**；API 侧的 DNS 判定不代表 Host 侧解析结果，真正的兜底仍是部署网络隔离 |
| `EMAIL_SMTP_ALLOW_PRIVATE_NETWORKS` | 关 | 允许 SMTP 连接私网地址，例如企业内网中继（`internal/pkg/mail/smtp_guard.go`，按 `strconv.ParseBool` 解析）。不设时 SMTP 目标只能是公网地址 |
| `EMAIL_SMTP_ALLOW_LOOPBACK` | 关 | 允许 SMTP 连接回环地址，**仅供本地测试中继**（同上文件）。生产环境不应设置 |
| `HIVEMTK_UPLOAD_ROOTS` | 进程工作目录 + 系统临时目录 | 浏览器自动化 `upload` 动作允许读取的本地根目录，按系统路径分隔符分隔（Unix 为 `:`）（`internal/browsercore/upload.go`）。服务端预检和执行端必须配置相同的根目录，否则两侧判定不一致 |
| `EMAIL_WEBHOOK_SECRET` | 空 | 邮件打开追踪 webhook（`POST /api/email/track/webhook/postmark`、`POST /api/email/track/webhook/sendcloud`）的共享密钥，调用方放在请求头 `X-Webhook-Secret`，按常量时间比较（`internal/controller/email_open_tracker.go`）。**未配置时非开发环境返回 503**，只有明确的开发环境放行；密钥不符返回 401。它也是下面上行短信入口的单租户旧接线口令 |
| `SMS_DELIVERY_WEBHOOK_SECRET` | 空 | `POST /api/sms/delivery/webhook` 的签名密钥（`internal/controller/sms_webhook_auth.go`）。请求头 `X-Webhook-Signature` 为 `hex(HMAC_SHA256(secret, tenant_code + "\n" + 原始请求体))`，可带 `sha256=` 前缀。**未配置时非开发环境返回 503**；只有明确的开发环境允许无签名请求并告警一次；签名错误返回 401 |
| `SMS_INBOUND_WEBHOOK_SECRET` | 空 | `POST /api/sms/webhook/inbound`（上行短信、退订）的签名密钥，签名算法同上，支持多租户。未配置时，只有设置了 `EMAIL_WEBHOOK_SECRET` 且只有一个租户才接受旧的 `X-Webhook-Secret`；多租户没有专用密钥时拒绝；两者都未配置返回 503。**此入口没有开发环境免签** |
| `SSO_ALLOW_INSECURE_HTTP` | 关 | 允许回环地址上的 `http://` IdP 端点，供本地 Keycloak 或测试服务器使用（`internal/pkg/sso/urlguard.go`，接受 `1/true/yes/on`）。私网、链路本地和元数据地址在任何模式下都拒绝，主机名在建立连接时重新校验。**生产环境不得设置** |
| `WEB_CHAT_AI_TIMEOUT_SECONDS` | `90` | 访客网页聊天等待 AI 回复的上限秒数（`internal/service/chat_visitor.go`）。只接受 30–300 的整数；非整数或超出范围时使用 90，不会截到边界值。超时后取消本次生成，访客收到空回复（`ai_replied=false`） |

#### 画像与线索服务的进程级配置

以下键由 `user-server` 服务直接读取环境变量，作用于当前进程服务的全部租户，不是租户参数。由部署环境注入，修改后重启服务；多实例需逐实例保持一致。它们不包含凭证，也不会绕过租户隔离、账号启用状态或智能体绑定。模型调用仍使用已配置的 LLM 路由，调整这些键不改变推理服务地址与数据出域策略。

| 变量 | 类型、默认与解析 | 用途、作用范围与限制 |
|---|---|---|
| `CUSTOMER_PROFILE_DISABLED` | 字符串停机开关，默认未设置；**仅原样 `1` 停机**，`true` 或带空格的值均不生效 | 在画像服务构造时读取，设为 `1` 不启动画像 worker，停止该进程的异步画像处理；消息入库与自动回复不由此键控制。恢复需移除该值并重启；它不负责删除已有客户、标签或画像运行记录。读取点：[画像服务构造](../user-server/internal/service/customer_profile.go)。 |
| `LEAD_MINING_DISABLED` | 字符串停机开关，默认关闭；去首尾空白、转小写后，`1` / `true` 停机，其余值不启用停机 | 线索服务构造时据此停止 worker 和 recovery 扫描；入站处理也读取该键，停机时不给新消息标记 `analysis_eligible`，消息仍可落库，已有 pending/frozen 周期保留。恢复处理需撤销停机配置并重启；恢复后会继续消化已有收据，应核对模型吞吐与积压。读取点：[线索服务](../user-server/internal/service/lead_mining.go) · [入站分析资格](../user-server/internal/service/inbox_ingress_persist.go)。 |
| `LEAD_TWO_LAYER_PIPELINE` | 字符串布尔开关，默认开启；去首尾空白、转小写后，仅 `0` / `false` / `off` / `no` 关闭，其他值（含空值和拼写错误）均开启 | 在线索服务构造时选定处理路径：开启使用 L1 召回、L2 判定与确定性评分，关闭走旧判定路径。只控制该进程的线索周期分析；切换需重启并核对判定差异，不能把关闭两层流水线当作停止线索服务。读取点：[开关解析](../user-server/internal/service/lead_two_layer.go) · [服务构造](../user-server/internal/service/lead_mining.go) · [周期选路](../user-server/internal/service/lead_analysis_cycle.go)。 |
| `LEAD_RECALL_FALLBACK` | 字符串布尔开关，默认开启；去首尾空白、转小写后，仅 `0` / `false` / `off` / `no` 关闭，其他值均开启 | 两层流水线 L1 未召回时，允许规则未配关键词，或客户消息含疑问、意向、联系方式、价格等信号的分片进入后续判定。关闭后未召回分片直接判非线索，可能降低召回；开启可能增加模型调用量，**不代表直接确认或自动触达客户**。在分片判定时读取，只对两层流水线生效。读取点：[兜底资格](../user-server/internal/service/lead_two_layer.go) · [分片判定](../user-server/internal/service/lead_two_layer_pipeline.go)。 |
| `LEAD_CONTEXT_WINDOW_ROUNDS` | 十进制正整数，默认 `12` 轮；空、非整数或非正数用默认值，大于 `50` 截为 `50` | 两层流水线建立周期策略时读取，写入冻结策略的 `WindowRounds`；调整不会重写已有周期的冻结策略。只控制线索周期上下文轮数，不改变消息触发阈值；扩大窗口会增加上下文读取与推理负载，仍受分片和总预算限制。读取点：[轮数解析](../user-server/internal/service/lead_two_layer.go) · [周期策略](../user-server/internal/service/lead_analysis_cycle.go)。 |
| `LEAD_REACT_TIMEOUT_MS` | 十进制正整数，单位毫秒，默认 `90000`；空、非整数或非正数用默认值，有效正值按 `5000`–`110000` 毫秒限制 | 每次线索 ReAct 只读取证循环开始时读取，最多 3 轮共享总预算，父 context 可以更早取消；不是单次模型请求的独立超时，也不延长周期租约。过短会产生 `timeout` 降级并阻止不完整判定完成，调大需核对上游模型延迟和周期处理时间。读取点：[ReAct 预算与循环](../user-server/internal/service/lead_react.go)。 |

#### 供应链 worker 的进程级配置

以下设置均为进程级环境变量，不是租户参数。默认保持关闭；仅记录其解析规则，不表示本轮验收允许启用。提取 worker 还要求模型版本、数据依赖和可用模型路由。匹配及 outbox dispatch 各自独立控制。outbox dispatch 开启本身不会发送外部消息；实际发送还需要单独的 sender 开关及至少一个受支持渠道。合成验收以外不得将渠道指向真实收件人。

| 变量 | 类型、默认与解析 | 用途、限制 |
|---|---|---|
| `SUPPLY_CHAIN_EXTRACTION_ENABLED` | 布尔开关，默认关闭；提取 worker 接受去首尾空白、忽略大小写后的 `true`、`1`、`on`、`yes`、`enabled` | 请求启用供应链事实提取；仍需非空模型版本及可用依赖/模型路由，否则 worker 不会启动。 |
| `SUPPLY_CHAIN_EXTRACTION_MODEL_VERSION` | 字符串，默认空 | 冻结提取任务使用的模型版本标识；空值会阻止生产提取 worker 启用。 |
| `SUPPLY_CHAIN_EXTRACTION_MODEL` | 字符串，默认空 | 可选的提取模型请求覆盖；空值不提供该覆盖。模型提供方与路由仍由既有 LLM dispatcher 配置决定。 |
| `SUPPLY_CHAIN_EXTRACTION_LEASE_SECONDS` | 十进制整数，默认 `300` 秒；有效范围 `1`–`3600`，空值、非整数或越界时回退默认值 | 提取任务租约时长。 |
| `SUPPLY_CHAIN_EXTRACTION_TIMEOUT_MS` | 十进制整数，默认 `120000` 毫秒；有效范围 `100`–`600000`，空值、非整数或越界时回退默认值 | 单次提取模型调用超时预算。 |
| `SUPPLY_CHAIN_EXTRACTION_MAX_ATTEMPTS` | 十进制整数，默认 `3`；有效范围 `1`–`20`，空值、非整数或越界时回退默认值 | 提取任务最大尝试次数。 |
| `SUPPLY_CHAIN_EXTRACTION_CONTEXT_CHARS` | 十进制整数，默认 `12000`；有效范围 `256`–`1000000`，空值、非整数或越界时回退默认值 | 提取上下文字符预算。 |
| `SUPPLY_CHAIN_MATCH_ENABLED` | 布尔开关，默认关闭；接受去空白并忽略大小写后的 `true`、`1`、`yes`、`on` | 请求启动匹配 worker。 |
| `SUPPLY_CHAIN_OUTBOX_ENABLED` | 布尔开关，默认关闭；解析规则同匹配开关 | 请求启动 outbox dispatch。即使开启，也不等同于允许渠道发送。 |
| `SUPPLY_CHAIN_WORKER_INTERVAL_SECONDS` | 十进制整数，默认 `5` 秒；有效范围 `1`–`3600`，空值、非整数或越界时回退默认值 | worker 轮询间隔。 |
| `SUPPLY_CHAIN_WORKER_BATCH_SIZE` | 十进制整数，默认 `50`；有效范围 `1`–`500`，空值、非整数或越界时回退默认值 | 每轮 worker/outbox 处理数量上限。 |
| `SUPPLY_CHAIN_WORKER_TENANT_IDS` | 必填于任一 extraction、match 或 outbox worker 开启时；正十进制租户 ID 逗号分隔，拒绝空项、空白、符号、0、溢出、非数字和 `*`；重复 ID 去重并按数值升序处理 | 缺失或任一项无效时，worker runtime 保持关闭；未配置任何 worker 时该值不启动 worker。只限制处理租户，仍需独立满足 sender/channel allowlist 及既有 tenant/account/recipient 授权。读取点：[worker tenant scope](../user-server/internal/app/supply_chain_worker_wiring.go)。 |
| `SUPPLY_CHAIN_OUTBOX_SEND_ENABLED` | 布尔开关，默认关闭；解析规则同匹配开关 | sender 的独立总开关；关闭时即使 dispatch 开启也不会构造渠道 sender。 |
| `SUPPLY_CHAIN_OUTBOX_CHANNELS` | 逗号分隔的渠道白名单，默认空；仅识别 `in_app`、`wecom`、`feishu`、`telegram`，逐项去空白并忽略大小写 | sender 开关开启且至少一个值有效时才配置对应渠道；空列表或无效列表保持 sender 关闭。 |

提取开关接受的 `enabled` 不适用于匹配、outbox dispatch 和 sender 开关。租户 allowlist 是进程级处理范围，配置多个租户时各租户都会被处理；它不能替代 sender/channel/account/recipient 授权。调整任一键均须先核对对应验收门、合成租户和受控接收路径；本表不是启用或外发操作指南。

> **换掉"已经装好的那台"的超管口令，不能靠重跑 bootstrap。** `SEED_PASSWORD=… bash scripts/bootstrap.sh`
> 只在**新装 / 库里还没有 admin 行**时决定口令；存量实例上它三重失效：`system_users` 上有 v3_36.0 装的两把守卫触发器
> （`trg_guard_initial_admin_password` 拒绝对 id=1 的 `password` 做任何 UPDATE，`trg_guard_initial_admin_delete` 拒删 id=1，
> 连"停用"这条路也没有——`enabled=false` / `status<>1` 同样被拒），而 seed 的 `Clean` 只删演示形状的行
> （`real_name LIKE '%[seed-demo]%'` / `phone LIKE '138000000%'` / `email LIKE '%@hivemtk.demo'`）。本机 id=1 是
> `InitAdmin` 建的（它只收 username/password/email，`phone` 为空），三条谓词一条都不命中 ⇒ `Clean` 一句没删，
> 随后它 `Create` 新 admin 撞 `idx_system_users_username` 唯一索引；若你那台的 id=1 是 `cmd/seed` 写的那行
> （`cmd/seed/seed_users.go:99` 的 phone 就是 `13800000001`），它会落进谓词 ⇒ 整条 DELETE 被删除触发器顶回来、seed 直接失败。
> 两条锁的活库实测（只回滚事务，前后 `count(*)` 均为 12）：`UPDATE ... SET password` 抛
> `初始超管账号(id=1)的密码不允许被修改`，`DELETE ... WHERE id=1` 抛 `初始超管账号(id=1)不允许被删除`。
> 存量实例二选一：
> ① 不碰口令，先把网口收回 `127.0.0.1`：`SERVER_HOST=127.0.0.1` 起进程（读取点 `user-server/cmd/api/main.go`
> 的 `resolveListenAddr`，缺省仍是 `0.0.0.0`，见 §三 端口分配与 §6.2 该行说明）。收回后本机
> `curl http://127.0.0.1:8204/healthz` 仍通、局域网侧不再可达；代价是同机之外的浏览器扩展 / 真机
> 联调全部要改走本机代理，所以这条只在"单人本机部署"时用；
> ② 换掉那一行的口令：`SEED_PASSWORD='<新口令>' bash scripts/rotate-admin-password.sh --with-env`。
> 它把"摘两把触发器 → `cmd/pwtool` 出 bcrypt → `UPDATE system_users SET password WHERE username='admin'` →
> 按 `internal/migration/migrations/v3_36_0_admin_password_guard_migration.go` 的守卫 DDL 把两把触发器建回"
> 放在**同一个事务**里（四步漏做任何一步的后果都是静默的：要么语句被触发器顶回、要么库留在无守卫状态），
> 并且顺带把新口令写进 `.env` 的 `SEED_PASSWORD` —— 不写这一笔，下一次 `bootstrap.sh` / `cmd/seed`
> 会把公开的默认值重新写回库里。口令自己决定（脚本不替你定，且拒绝长度 <12 或就是那四个公开字面量的值），
> 生一个：`openssl rand -base64 18`。
>
> 换没换成不要手工 curl，跑探针：`bash scripts/check-admin-default-credential.sh`
> （判据就是本段上面那句"拿仓库公开的默认值试登录，**从 200 变 401 才算换成功**"；
> 它默认只发**一次**登录请求——`/api/auth/login` 挂着 `BruteForceGuard("auth.login")`，
> 口径 5 次/15m 触发即锁 30m，探针扫满候选会把同机别的 e2e 一起锁在门外；`--full-ladder` 才扫满，
> `--list` 只印它从 `cmd/seed/seed_users.go` 与 `user-web/tests/auth.setup.spec.js` 抽到了哪些公开字面量。
> 手工等价式：`curl -s -o /dev/null -w '%{http_code}\n' -X POST http://127.0.0.1:8204/api/auth/login -H 'Content-Type: application/json' -d '{"username":"admin","password":"<仓库公开的默认值>"}'`）。
> 轮换后 `bootstrap.sh`、`user-server/tests/e2e/deep_lib.sh`、`deep_trace_v2.sh`、`scripts/geo_full_test.py`
> 不需要跟着改：它们的口令链都是"显式入参 > `SEED_PASSWORD`/`ADMIN_PASSWORD` 环境 > 公开默认值"，
> 而这几个脚本的既定跑法本来就要求先 `set -a && . ./.env && set +a`（`POSTGRES_PASSWORD` 是硬前置），
> `.env` 一更新它们读到的就是新口令。`user-web/tests/auth.setup.spec.js` 也已接上同一条链
> （显式入参 > `SEED_PASSWORD` 环境 > 仓根 `.env` 现取**首条** > 公开历史值；注入口 `HIVEMTK_ENV_FILE`，
> 它的候选数组从"3 个写死字面量"变成"环境档 + `.env` 档 + 那 3 个字面量"）。
> **轮换后会红的是剩下那批仍写死 `['Admin@12345678', …]` 的 dev-only 审计夹具**
> （`grep -rl Admin@12345678 user-web/tests user-server/tests` 现数 21 份，减去已接链的 `auth.setup.spec.js` 自己 = 20 份；
> 它们打的也是 `E2E_BASE_URL` → `/api/auth/login`，而轮换把库里那一行改成了随机值 ⇒ 这批必然 401）。
> 本批不代改那 20 份，理由有三条实测：其中 5 份此刻正被别的泳道改着（`git diff --name-only` 命中）、
> 整套 `npx playwright test --list` 在这棵树上本就收不起（两份用例在模块顶层读 `/tmp` 取证文件：
> `user-web/tests/e2e/walk-all-routes.spec.js:9` 读 `/tmp/route-paths.json`、
> `user-web/tests/e2e/ui-audit.spec.js:15` 读 `/tmp/uiwalk/routes.json`，两个文件此刻都不存在 ⇒ 收集阶段直接崩、
> 实测 `Total: 0 tests in 0 files` rc=1）、改完没有任何可跑的门。
> 补法照 `auth.setup.spec.js` 那一格：把写死的那一个值换成"环境档 + 公开档"的候选数组。
> 另见 `docs/superpowers/specs/2026-09-21-offline-deployment-design.md` §7 的"另一泳道夹具"口径。

### 6.3 config.yaml 要点（user-server/config.yaml）

- `inference.*`：本地推理栈回落默认值，必须与代码 `DefaultInferenceConfig()` 一致（有测试断言），**一般不改**；
- 运行时 LLM 参数（temperature/max_tokens/提供商切换）走后台「LLM 路由」页面写库，重启后从 `llm_providers` 表加载；
- ~~`i18n.fallback.enabled`~~：该配置节已退役（2026-11-17 SaaS 配置面改造，原 DeepL 降级桥为零消费点死配置）；
- `logging.output: both`：日志同时写 stdout 和 `logs/user-server.log`，生产保持默认即可。

## 七、对外发布模式

三种模式按需选择，可以叠加（例如反代 + FRP）。

### 模式 A：本机 / 局域网使用

什么都不用配。访问 `http://<内网IP>:8204` 即可。适合个人体验与内网测试。注意此模式下被动渠道 Webhook 不可用（无公网 HTTPS 地址），相关渠道自动走轮询。

### 模式 B：Nginx 反向代理 + HTTPS（公网标准部署）

证书签发：

```bash
```

配套两件事：

1. `.env` 设置 `PUBLIC_BASE_URL=https://chat.example.com`（被动渠道 Webhook 依赖它）；
2. `CORS_ALLOW_ORIGINS_USER` 加入前端实际 Origin。

### 模式 C：FRP 私域部署（服务在内网、无公网 IP）

适用：数据必须留在内网的合规场景。云端 VPS 只跑 frps 做隧道。

```ini
# 云端 VPS /etc/frp/frps.ini
[common]
bind_port = 7000
vhost_https_port = 443
vhost_http_port = 80
```

```toml
# 内网机器 frpc.toml
serverAddr = "your-vps-ip"
serverPort = 7000

[[proxies]]
name = "user-server"
type = "http"
localPort = 8204
customDomains = ["chat.example.com"]
```

完整拓扑、TLS 与域名解析细节见 [architecture/FRP私域部署指南.md](architecture/FRP私域部署指南.md)。

## 八、健康检查端点

路由注册于 `internal/server/router.go`，共三个，**没有 `/metrics` 端点**：

| 路径 | 类型 | 用途 |
|------|------|------|
| `/healthz` | 存活 | 进程活着即可过；适合 K8s liveness / 进程守护 |
| `/readyz` | 就绪 | 依赖就绪才返回 200；适合负载均衡摘流判断 |
| `/health` | 综合 | 附带数据层依赖检查详情；人工巡检首选 |

接入示例（systemd 或 supervisor 心跳检测用 `/healthz`；Nginx upstream 健康检查用 `/readyz`）。

## 九、日常运维操作

所有操作入口都在仓库根目录 `Makefile`，先看一遍全量帮助：

```bash
make dev-help        # 开发类目标说明
```

### 9.1 数据层

```bash
# 每条都是独立命令（`make a / b` 这种写法不是 make 语法，粘进去会把 `/` 当目标名报错）
make db-up
make db-down
make db-ps
make db-logs
make db-backup                 # 备份（见第十节）
make db-restore FILE=/path/to/dump
```

### 9.2 推理栈

```bash
make inference-host-status     # 三端口健康一览
make inference-host-logs       # 跟踪 llama-server 日志
# 没有 `make inference-host-restart` 这个目标（`grep -oE '^[a-z-]+:' Makefile` 现取：
# inference-host-{install,models,models-prod,up,down,ps,status,logs,warmup,test} 共 10 个）。
# 整组重启 = 先停再起：
make inference-host-down && make inference-host-up
make inference-host-warmup     # 冷启动预热
make inference-host-test       # 冒烟测试（含 smoke-test.sh）
make inference-host-models-prod # 切换生产档位模型
```

### 9.3 应用

```bash
make user-build                # 重编译后端二进制
make web-build                 # 重构建前端
make lint && make vet && make test-go   # 发布前质量门禁
```

### 9.4 开发热加载

```bash
make dev          # air 热重载（监听 *.go *.yaml *.html 及 ../.env 变更）
make dev-stop
make dev-clean
```

### 9.5 日志位置

- user-server：stdout + `user-server/logs/user-server.log`（滚动上限 200MB × 保留策略见 config.yaml logging 段）；
- llama-server：`make inference-host-logs` 查看；
- 数据层：`make db-logs` 查看。

## 十、备份与恢复

### 10.1 备份范围

| 对象 | 工具 | 说明 |
|------|------|------|
| PostgreSQL 全库 | `make db-backup`（pg_dump） | 业务数据主体，最高优先级 |
| Redis | RDB 快照 | 会话/缓存性质为主，丢失可接受时可不备 |

### 10.2 定时备份示例

```bash
#!/bin/bash
# /opt/hivemtk/scripts/backup.sh —— crontab: 0 2 * * *
set -euo pipefail
cd /opt/hivemtk                      # 仓库根目录，保证 Makefile 可寻址
BACKUP_DIR=/var/backups/hivemtk/$(date +%Y%m%d)
mkdir -p "$BACKUP_DIR"

source .env                          # 注入 POSTGRES_PASSWORD
PGPASSWORD="$POSTGRES_PASSWORD" pg_dump \
  -h 127.0.0.1 -p 8202 -U admin -d user_db \
  | gzip > "$BACKUP_DIR/user_db.sql.gz"

redis-cli -h 127.0.0.1 -p 8203 -a "$REDIS_PASSWORD" --no-auth-warning BGSAVE
sleep 3
docker cp mtk-redis:/data/dump.rdb "$BACKUP_DIR/" 2>/dev/null || true

find /var/backups/hivemtk/ -maxdepth 1 -mtime +7 -exec rm -rf {} +
```

### 10.3 恢复

```bash
# PostgreSQL
gunzip -c user_db.sql.gz | PGPASSWORD=<pwd> psql -h 127.0.0.1 -p 8202 -U admin -d user_db

# Redis（停容器 → 覆盖 dump.rdb → 起容器）
make db-down
docker cp dump.rdb mtk-redis:/data/dump.rdb   # 或直接替换对应 volume 内容
make db-up
```

> 恢复后务必跑一次 `curl :8204/health` 确认依赖连通，再放流量。

## 十一、升级与回滚

### 升级步骤

```bash
cd /opt/hivemtk
git pull

# 1. 质量门禁（可选但强烈建议）
make lint vet test-go

# 2. 构建新版本
make user-build web-build

# 3. 停旧进程 → 起新进程
#    （systemd/supervisor 场景：systemctl restart hivemtk-user）

# 4. 新表结构由启动时 AutoMigrate 自动对齐，无需手工迁移

# 5. 验证
curl http://127.0.0.1:8204/healthz
make inference-host-test
```

### 回滚

```bash
git checkout <上一个发布 tag>
make user-build web-build
# 重启进程；AutoMigrate 只加列不删列，回滚旧代码兼容新表结构
```

### 密钥轮换提醒

- `FIELD_ENCRYPTION_KEY` **不可直接轮换**：会使 api_logs / audit_logs 已加密字段无法解密。必须先解密存量数据再换钥；
- `JWT_SECRET` 轮换会使所有在线登录态失效（用户需重新登录），选择低峰期操作。

## 十二、部署向导（scripts/deploy-wizard.py）

`scripts/deploy-wizard.py` 是纯 Python3 标准库实现的部署向导，替代「手工编辑 `.env`」这一步。
它只读写项目根目录 `.env`，不触碰其它任何文件。

### 12.1 交互模式（默认）

```bash
python3 scripts/deploy-wizard.py
```

行为：

- 收集必改密钥：`POSTGRES_PASSWORD`、`REDIS_PASSWORD`、`JWT_SECRET`、`FIELD_ENCRYPTION_KEY`；
- 对仍是占位值（`ChangeMe_*` / `your_*`）的密钥，回车即自动替换为强随机值（`secrets.token_hex(32)`，64 字符）；
  已设置成非占位值的则回车保持不变；
- 可选补齐 `MASTER_KEY`（生产环境缺失会拒绝启动，向导默认生成）与 `SEED_PASSWORD`；
- 询问是否开启平台集成（`PLATFORM_ENABLED`），开启时再补齐 `MERCHANT_API_SECRET`、`PLATFORM_ADMIN_PASSWORD`（后者为向导的历史遗留收集项：L-1 后用户端不再读取该键，仅平台仓 `.env` 需要同值键；写入与否不影响用户端运行）；
- 写入 `.env` 时保留全部注释与既有键（原子写入：临时文件 + rename）。

非交互初始化（CI / 一键脚本用）：

```bash
python3 scripts/deploy-wizard.py --yes   # 占位密钥全部自动强随机替换，其余保持现状
```

### 12.2 `--check` 只读自检（CI / 巡检）

```bash
python3 scripts/deploy-wizard.py --check
echo $?   # 0=无 FAIL，1=有 FAIL，2=自检自身无法执行
```

只读探测，不写任何文件。检查项与判定口径：

| 检查项 | 判定 |
|--------|------|
| Python / 项目根目录 / `.env-example` 模板 | 不可用 ⇒ `rc=2`（自检无法执行）或 WARN |
| `.env` 是否存在 | 缺失 ⇒ WARN（按纯环境变量注入模式继续，K8s Secret 场景属正常） |
| JWT 密钥（`USER_JWT_SECRET` > `JWT_SECRET` 优先） | `.env` 存在但缺失或 <32 字符 ⇒ **FAIL**（启动会 panic） |
| `FIELD_ENCRYPTION_KEY` | `.env` 存在但缺失或 <32 字符 ⇒ **FAIL** |
| 密钥仍是占位值 | 长度合规 ⇒ 只 WARN，不挡 rc |
| PostgreSQL TCP（`DB_HOST`/`DB_PORT`，默认 `127.0.0.1:8202`） | 不可达 ⇒ WARN（组件可能尚未拉起） |
| Redis TCP（`REDIS_HOST`/`REDIS_PORT`，默认 `127.0.0.1:8203`） | 不可达 ⇒ WARN |
| LLM / Embedding / Rerank `GET /health`（2xx） | 不可达 ⇒ WARN（本地 LLM 未就绪正好演示降级档场景） |

> **FAIL 只留给硬配置错误**（`.env` 存在但密钥缺失/过短）。组件不可达、占位密钥、缺 `.env`、
> 缺工具链都只是 WARN——这样一台「推理栈还没拉起」的机器 `--check` 也能 rc=0，不误报为配置失败。
> 组件健康探测口径与 `scripts/inference-host/_common.sh` 的 `wait_health` 一致：根路径 `/health`。

### 12.3 接线建议（CI / Makefile，由主智能体实施）

建议在 Makefile 增加：

```makefile
deploy-check:
	python3 scripts/deploy-wizard.py --check
deploy-init:
	python3 scripts/deploy-wizard.py --yes
```

并把 `deploy-check` 挂到发布门禁（与 `make lint vet test-go` 并列），`deploy-init` 作为 `make install`
的向导替代入口。

## 十三、推理降级档（inference.tier）

### 13.1 要解决什么

本地 LLM（llama.cpp / 宿主机推理栈）挂掉时，默认行为是「LLM 请求在运行时逐个试候选 provider、
熔断、最后模板兜底」——这套回落链一直存在（`pickEnabledFallback` + `ProviderFailover`），但它是
**运行时**动作，日志里只有一串 warn，没有一条「现在跑在哪一档」的可判定状态。

推理降级档（C2）补的是**启动时显式定档 + 记录 + 打日志**这个缺口：user-server 启动时探测一次
本地 LLM / Embedding 可达性，结合云端 LLM 是否已配置、降级是否被允许，把档位定下来并打印
`[inference-tier]` 日志。它**不修改 Dispatcher 路由**，运行时回落链保持原样。

### 13.2 配置项

`user-server/config.yaml`：

```yaml
inference:
  tier:
    # 本地 LLM 不可达时是否允许回退云端 LLM。默认 false（合规基线：云端出域必须显式开启）。
    fallback_to_cloud_llm: false
```

「云端 LLM 已配置」的判据与 Dispatcher 注册云端 provider 的口径一致：`llm.cloud_providers` 里存在
`enabled=true` 且 `api_key` 非空且 `base_url` 非空的条目。三者缺一（只填了 api_key 之类）不算已配置。

### 13.3 档位与判定顺序

| 档位 | 含义 |
|------|------|
| `full_local` | 本地 LLM 可达，全本地档（Embedding / Rerank 亦本地） |
| `cloud_llm_local_embedding` | 本地 LLM 不可达，且允许降级 + 已配置云端 LLM：LLM 回退云端，**Embedding 仍走本地（数据不出域）** |
| `local_down_no_cloud` | 本地 LLM 不可达且无可用云端降级（未配置云端 LLM 或降级被禁用）：LLM 走运行时模板兜底 |

判定顺序固定：① 本地 LLM 可达 ⇒ `full_local`；② 否则允许降级且已配云端 ⇒ `cloud_llm_local_embedding`；
③ 其余 ⇒ `local_down_no_cloud`。Embedding 无论档位都保持本地，不参与该开关。

### 13.4 观测

- 启动日志：`[inference-tier] 档位=...`（`full_local` 为 Info，降级档为 Warn 并附原因）；
- 探测只读 `GET /health`（根路径，与 inference-host 同口径），不写库、不改配置；
- 代码落点：`user-server/internal/app/inference_tier.go`（选择器 + 探测 + 全局记录），
  `cmd/api/main.go` 在 provider / 路由装载后调用 `app.SelectAndRecordInferenceTier`。

---

## 外挂解析与图片知识库（P1-1，默认关闭）

两条能力都**默认关闭**且默认零外网请求：参数中心 `etl.parser_sidecar_url` /
`etl.image_describe_url` 未配时，结构化文档走内置 `ExtractText`、图片导入直接
markFailed（与 G13 口径一致）。两条都是「显式 opt-in 才生效」的本地/私域服务，
**不引入任何云 API 依赖**。2026-11-17 SaaS 配置面改造：`PARSER_SIDECAR_URL` /
`IMAGE_DESCRIBE_URL` / `IMAGE_DESCRIBE_MODEL` 环境变量退役，改在**参数中心 etl 组**
配置（管理端「参数中心」页搜索 `etl.`）。

### 外挂解析服务契约（参数中心 `etl.parser_sidecar_url`）

```
POST {etl.parser_sidecar_url}      # 例 http://127.0.0.1:8211/parse
Content-Type: multipart/form-data
  file=@<原始文档>                  # 不是 base64、不是路径，整份文件体
→ 200 text/plain                    # 响应体即提取后的纯文本（markdown 表格保留 |-行）
→ 其它状态码/超时(120s)/空体        # 上游按解析失败 markFailed，不回退内置
```

只有**结构化后缀**（pdf/docx/html 等）走外挂；纯文本类直通内置（外挂对 .txt 无增量价值）。

**表格感知分块随外挂自动开启**：配置 sidecar 后，分块器把 markdown 表格整体成块
（超长按行拆、每片重复表头+分隔行），避免单元格被切断导致「按 SKU 查价格」召回到半张表。
未配置 sidecar 时该分支不启用，分块结果与历史版本逐字节一致（`internal/etl/table_chunking.go`，
回归用例 `TestTableAware_OffMatchesLegacyByteForByte`）。

### compose 片段（sidecar 适配器 + 本地 VL）

```yaml
services:
  # 外挂解析：需自行提供一个 20 行左右的 HTTP 适配器，把 RAGFlow / MinerU 的
  # 「上传→轮询→取文本」流水线包成上面的单请求契约。本仓不含该镜像（不内置第三方引擎）。
  parser-sidecar:
    image: your-registry/parser-adapter:local
    environment:
      UPSTREAM: http://ragflow:9380      # 或 http://mineru:8000
    ports: ["127.0.0.1:8211:8211"]
    restart: unless-stopped

  # 图片知识库：本地 VL 推理（OpenAI chat completions 兼容，端口与推理栈同私域口径）
  vl-server:
    image: ghcr.io/ggerganov/llama.cpp:server
    command: ["-m", "/models/qwen2.5-vl-7b.gguf", "--mmproj", "/models/mmproj.gguf",
              "--host", "0.0.0.0", "--port", "8212"]
    volumes: ["./models:/models:ro"]
    ports: ["127.0.0.1:8212:8212"]
    restart: unless-stopped
```

```text
# 参数中心（管理端 → 参数中心 → 文档解析/ETL 组；显式开启，不配即全关）
etl.parser_sidecar_url   = http://127.0.0.1:8211/parse
etl.image_describe_url   = http://127.0.0.1:8212/v1/chat/completions
etl.image_describe_model = qwen2.5-vl-7b
```

### 隐私口径与验收

- **默认零外网**：两变量皆空时，解析/描述路径不发起任何 HTTP 请求（`internal/etl` 的
  `TestSidecar_E2E_TableOutputChunksKeepRows` 用极性对锁定：配了 URL 必命中 1 次、
  清空后再跑命中数不增）；
- 图片描述走 base64 内联，全程不出域，与「Embedding/Rerank 强制本地」同构；
- 外挂失败/图片服务不可用 → 文档 markFailed 并带原因，不会把二进制垃圾入库（G13）。

---

## 相关文档

- [产品功能总览（官方文档）](marketing-features/README.md)
- [故障排查手册](TROUBLESHOOTING.md)
- [FRP 私域部署指南](architecture/FRP私域部署指南.md)
- [推理栈脚本说明](../scripts/inference-host/README.md)

---

*最后更新：2026-10-09 · 基于 ports.go / Makefile / docker-compose.yml / .env-example / config.yaml 源码核对（同日补录 §6.2 三装配期旗 `FF_LTC_ORDER_DRAFT_DB` / `FF_LTC_HANDOFF_SLA_JOB` / `FF_LTC_SALES_TRIGGER`，并转义表内反引号中的 `|` 防拆列）。2026-10 增补 §十二 部署向导（scripts/deploy-wizard.py，C1）与 §十三 推理降级档（inference.tier，C2）。*
| ~~`PARSER_SIDECAR_URL`~~ | 已退役 | 2026-11-17 SaaS 配置面改造：改参数中心 `etl.parser_sidecar_url`。语义同前：默认空＝纯内置解析，零外网请求；外挂失败不回退内置 |
| `IMAGE_DESCRIBE_URL` | 空 | P1-1 图片知识库的本地 VL 推理服务（OpenAI chat completions 兼容，如 llama-server 挂 mmproj 模型，`internal/etl/image_describe.go`）。**默认空＝图片导入 markFailed**（报不支持格式）；配置后图片经 base64 内联发给本地服务，拿回文本描述走既有文本管线入库——图片可被文本 query 命中，且与「Embedding/Rerank 强制本地」同构（描述全程不出域） |
| ~~`IMAGE_DESCRIBE_MODEL`~~ | 已退役 | 2026-11-17 SaaS 配置面改造：改参数中心 `etl.image_describe_model`（默认 `vl`） |

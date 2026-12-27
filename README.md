<div align="center">

# 🐝 HiveMtk · 开源 SCRM / CRM / CDP 与 AI 销售增长系统

**把销冠的能力，复制给团队里每一个普通人。**

开源 SCRM / CRM / CDP 一体化：一个工作台管理多渠道，一个 AI 智能体接待客户。内置 AI 线索挖掘与评分、客户画像、B2B 供需撮合、统一收件箱与营销自动化；默认本地推理，核心数据留在自有环境。

[🚀 在线体验](https://work.xapptool.cn) · [产品定位](#产品定位) · [核心能力](#核心能力) · [适用场景](#适用场景) · [快速开始](#-快速开始) · [FAQ](#faq)

</div>

<div align="center">

[![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev) [![Vue 3](https://img.shields.io/badge/Vue-3-42b883?logo=vue.js&logoColor=white)](https://vuejs.org) [![Docker Compose v2](https://img.shields.io/badge/Docker%20Compose-v2-2496ED?logo=docker&logoColor=white)](https://docs.docker.com/compose/) [![PostgreSQL 15+](https://img.shields.io/badge/PostgreSQL-15+-336791?logo=postgresql&logoColor=white)](https://www.postgresql.org) [![License AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE) [![Gitee](https://img.shields.io/badge/Gitee-xhpmayun%2Fhivemtk-C71D23?logo=gitee)](https://gitee.com/xhpmayun/hivemtk) [![GitHub](https://img.shields.io/badge/GitHub-xiaofang142%2Fhivemtk-181717?logo=github)](https://github.com/xiaofang142/hivemtk)

[📖 英文文档](README.en.md) · [🌐 官网](https://xapptool.cn) · [📦 功能模块](docs/marketing-features/README.md)

</div>

---

## 产品定位

**HiveMtk**（Hive + Marketing Toolkit）是一套开源的 **AI 私域营销与销售增长系统**，支持私有化自托管，也提供官方云端版在线体验。它把 **SCRM（社交客户关系管理）、CRM（客户关系管理）、CDP（客户数据平台）与 AI 销售智能体**放进同一个工作台，覆盖 **获客 → 线索 → 客户画像 → 跟进 → 成交 → 复购** 全链路：

- **全渠道获客与统一收件箱（Omnichannel Inbox）**：企业微信、微信公众号、企业微信客服、飞书、Telegram、WhatsApp、Slack、OneBot（QQ）、TikTok、抖音、小红书、快手、闲鱼、邮件、短信、网页客服 Widget 统一接入，多账号聚合到一个收件箱。
- **AI 线索发现与线索挖掘（Lead Discovery / Lead Mining）**：从群聊/单聊对话和社媒评论互动中识别销售线索，自动评分、去重、证据追溯、通知分配，并沉淀到线索池与商机流程。
- **AI 客户画像与客户 360（Customer Profiling / Customer 360）**：从多轮对话自动提取客户画像标签与摘要，结合 OneID 身份合并、客户 360、RFM 分层和客群圈选，形成统一客户档案。
- **供应链智能体与 B2B 供需撮合（B2B Matchmaking / Supply-Demand Matching）**：从对话中整理买方需求与卖方资源，在授权账号范围内匹配商机并通知负责人跟进。
- **AI 销售智能体与智能客服（AI Sales Agent / AI SDR）**：ReAct 自主智能体调用 45 个工具，结合 SOP、话术、异议处理、置信度转人工与本地知识库 RAG 完成接待和跟单。
- **营销自动化与客户旅程（Marketing Automation / Customer Journey）**：营销画布、自动化 SOP、客户旅程、跟进任务、商机与 LTC 线索到回款、流失预警、沉睡激活和 GEO AI 搜索优化。
- **本地知识库 RAG 与默认本地推理**：基于 llama.cpp（llama-server）的 Qwen2.5 + bge-m3 + bge-reranker-v2-m3 本地推理栈，默认在自有环境内完成对话、知识库、向量化与检索增强；启用外部模型、第三方渠道、Webhook 或平台连接时，相关数据会按配置发送至对应服务。

**适合谁**：5–50 人的成长型销售/运营团队 · 需要线索获取、私域运营、客户画像和 B2B 商机撮合的企业 · 合规敏感行业（金融/医疗/政企）· 希望数据自主可控、不想被 SaaS 厂商锁定的团队。

---

## 数字一览

| | | | |
|---|---|---|---|
| **24** 个功能模块<br>7 个基础 + 17 个可选 | **10+** 个触达渠道<br>企业微信 / 飞书 / 抖音 / 小红书 / WhatsApp… | **45** 个智能体工具<br>ReAct 自主编排 | **自托管**<br>默认本地推理，核心数据留在自有环境 |

---

## 界面一览

| 统一收件箱 | AI 智能体 |
|---|---|
| ![统一收件箱](docs/screenshots/screenshot-unified-inbox.png) | ![AI 智能体](docs/screenshots/screenshot-ai-agent.png) |
| **营销画布** | **客户 360°** |
| ![营销画布](docs/screenshots/screenshot-marketing-canvas.png) | ![客户 360°](docs/screenshots/screenshot-customer-360.png) |
| **知识库 RAG** | **数据大屏** |
| ![知识库 RAG](docs/screenshots/screenshot-knowledge-rag.png) | ![数据大屏](docs/screenshots/screenshot-dashboard-screen.png) |

---

## 选型关注点

| 关注点 | 建议核对 | HiveMtk 的做法 |
|--------|----------|----------------|
| 业务覆盖 | 是否同时覆盖获客、线索、画像、跟进、成交与复购 | SCRM + CRM + CDP + AI 销售与 B2B 供需撮合一体化 |
| AI 深度 | 是通用工作流平台，还是内置营销与销售业务链路 | 内置线索挖掘、客户画像、供应链撮合、ReAct 智能体与 45 个工具 |
| 渠道接入 | 已接入哪些渠道，如何管理多账号 | 企业微信、飞书、WhatsApp、Telegram、抖音、小红书等 10+ 渠道，统一收件箱 |
| 数据边界 | 数据保存在哪里，哪些场景会调用外部服务 | 可私有化部署、默认本地推理；启用外部模型、渠道、Webhook 或平台连接时按配置发送相关数据 |
| 开源协议 | 协议是否允许私有部署、二次开发与商用 | AGPL-3.0；可自由私有部署、二次开发与商用；修改后通过网络向外部用户提供服务时，需按协议提供修改后的源码 |
| 适合团队 | 是否有 IT/运营能力持续维护 | 5–50 人成长型销售与运营团队，或需要私有化与行业定制的企业 |

---

## 核心能力

### 🌐 全渠道触达与统一收件箱

| 渠道 | 接入方式 | 能力 |
|------|---------|------|
| 企业微信 / 微信公众号 / 企业微信客服 | 官方 API / Webhook | 客户联系、单聊与群聊消息、客服会话、自动回复、RAG 客服 |
| 飞书 / Slack | 官方机器人 / Webhook | 群聊与单聊消息、智能卡片、自动回复、RAG 客服 |
| Telegram | Bot API | 群聊与单聊、群线索挖掘、主动私信、入群管控 |
| WhatsApp | Cloud API | 会话消息、模板消息、自动回复、RAG 客服 |
| OneBot（QQ）/ 自定义 Webhook | Webhook / 反向 WebSocket / HMAC 签名 | 消息收发、事件接入 |
| 抖音 / 小红书 / 快手 / 闲鱼 / TikTok | 浏览器扩展「蜂桥」 | 复用已登录浏览器收发网页私信，无需无头浏览器，支持文本消息 |
| 邮件 / 短信 | SMTP / 阿里云、腾讯云、华为云 | 批量触达、定时任务、通知 |
| 网页客服 Widget | embed-sdk 一行脚本嵌入 | 网站访客咨询、AI 接待 |

统一收件箱支持跨渠道会话合并、消息中枢、渠道分组与多账号聚合、批量群发、定时任务、消息撤回、平台专属卡片、短链追踪、活码和素材中心。一份 CDP 客户档案贯通所有渠道。

### 🎯 AI 线索发现与线索挖掘（Lead Discovery / Lead Mining）

- **社媒评论挖掘**：从社媒评论区与公开互动中抓取候选线索，经关键词评分与 LLM 复核过滤噪音，确认后进入线索库。
- **对话线索发现**：在群聊与单聊中按最近多轮上下文识别销售线索，区分需求方、供应方、资源方与撮合方，覆盖询价、采购、供货、合作、预约、要联系方式、成交等意图。
- **线索评分与分层**：关键词与语义双路召回，LLM 输出结构化判定（意图、紧急度、摘要、原文证据、缺失信息），结合版本化评分规则计算线索分，帮助销售优先跟进高意向线索。
- **证据追溯与分配**：每条线索可追溯到原始消息，支持自动去重、归档、通知路由、线索池/公海、线索统计与转化分析。
- **线索到回款**：线索可继续推进为商机、报价、账单与回款（LTC），衔接 CRM 与跟进任务。

### 👤 AI 客户画像与客户 360（Customer Profiling / Customer 360）

- **AI 客户画像智能体**：为每个渠道账号分别开启群聊画像和单聊画像，配置画像标签池、关键词与语义关键词、人设和提示词。
- **多轮对话自动打标**：读取最近双向对话，提取带置信度的客户标签与画像摘要；标签覆盖人口统计、行为、交易、心理四类，经清洗后写入客户标签并保留证据。
- **客户 360**：OneID 跨渠道身份合并、全渠道会话时间线、行为事件、订单/售后、营销触达记录、标签与画像摘要一屏查看。
- **分层与分群**：标签体系、RFM 分层、客群圈选、流失预警、沉睡激活；批量导入客户时可同时导入画像标签。

### 🏭 供应链智能体：B2B 供需匹配与商机撮合（B2B Matchmaking / Supply-Demand Matching）

- **供需信息沉淀**：从群聊与单聊对话中整理买方需求和卖方资源，支持多条记录、修订与字段级原文证据；买方需求库与卖方资源库分开管理。
- **授权范围内撮合**：在租户内按管理员授予的渠道账号范围寻找匹配客户，推荐时携带双方原话、规格、价格等关键信息；同一个客户可以同时是买方与卖方。
- **负责人通知与处置**：匹配结果通知渠道账号授权通知组，支持通知中心、员工跟进处置、贡献统计和只读短链溯源。
- **可控启用**：默认关闭，由管理员创建并启用智能体、绑定渠道账号、配置撮合范围与通知组。系统负责整理、匹配与通知，不代替签约、支付或履约。

### 🤖 ReAct 自主智能体与 AI 销售

- **ReAct 循环**：感知 → 规划 → 调工具 → 反思，撞到预设之外的场景也能自主组合工具处理。
- **45 个原子工具**：覆盖触达、项目管理、客户、知识库、业务等领域，逐层经过权限、重试、超时、限流与审计护栏。
- **混合检索 RAG**：pgvector 向量召回与关键词检索融合粗排，bge-reranker 精排，可选 HyDE / MultiQuery 查询改写。
- **多类智能体**：自动回复智能体（销售转化 / 客服答疑 / 混合）、线索发现智能体、客户画像智能体、供应链智能体可按渠道账号独立启用。
- **四层记忆系统**：短期记忆、长期记忆、SOP 状态与业务事实。
- **可视化工作流**：零代码营销画布与 SOP 编辑器，配合拟人化表达、异议处理和置信度转人工。

### 📈 CRM、营销自动化与客户旅程

- **线索与商机管理**：线索列表、线索统计、公海、跟进任务、商机机会、报价、账单与回款。
- **客户运营**：OneID 身份合并、客户 360、客户事件/CDP 行为数据、标签分层、RFM 分群、流失预警与沉睡激活。
- **营销自动化**：营销画布、SOP 流程引擎、客户旅程编排、批量群发、定时任务、活码、短链追踪与素材中心。
- **销售与分析**：销售工作台、销售驾驶舱、转化漏斗、渠道效果报表与自定义报表。

### 🔒 数据安全：默认本地推理，核心数据留在自有环境

- **本地推理栈**：llama.cpp（llama-server）同时提供 LLM（Qwen2.5）、Embedding（bge-m3）与 Rerank（bge-reranker-v2-m3）三个 OpenAI 兼容服务，全部跑在客户内网。
- **默认在自有环境运行**：对话、知识库、向量化、检索增强默认在域内完成；启用外部模型、第三方渠道、Webhook 或平台连接时，相关数据会按配置发送至对应服务。
- **FRP 私域穿透**：访客从公网进入，流量经隧道转发回本地，云端只转发、不存储对话。
- **合规友好**：便于满足等保、数据出境管控与私有化部署基线。
- **可选云端 LLM**：把 `LLM_BASE_URL` 指向 DeepSeek/OpenAI 即可；启用后相关对话文本会发送至所选模型服务，Embedding/Rerank 仍可保持本地。
- **可选平台端**：平台端（独立仓库 hivemtk-platform）为可选自建组件，默认关闭；启用后用于模块同步、订阅、资产市场与心跳等平台能力，数据交换范围以部署配置为准。

### 🎯 GEO 智能优化：AI 搜索获客闭环

> SEO 争搜索结果排名，GEO（生成式引擎优化）争 **AI 答案里的「席位」**——让 ChatGPT Search、Perplexity、Google SGE 作答时提及你的品牌。

```
品牌配置 → 关键词蒸馏 → 内容创作 → 多模型验证 → 平台同步发布
                ↑                             ↓
           数据增强 ← 历史验证数据 ←──────────┘
```

关键词蒸馏 · E-E-A-T + Schema 注入 · 多厂商 LLM 模拟 AI 搜索作答量化「席位」 · RAG 锚定品牌事实 · 高权重平台同步。完整指南见 [user-server/docs/geo-module-guide.md](user-server/docs/geo-module-guide.md)。

### 🧭 新功能上手路径

| 目标 | 第 1 步 | 第 2 步 | 第 3 步 |
|------|---------|---------|---------|
| AI 线索挖掘 | 在渠道账号开启线索发现 | 配置关键词/提示词与通知范围 | 在线索库查看证据、评分并分配给销售 |
| AI 客户画像 | 在渠道账号开启群聊/单聊画像 | 配置画像标签池、关键词与人设 | 在客户 360 查看标签、摘要与证据 |
| B2B 供需撮合 | 管理员创建并启用供应链智能体 | 绑定渠道账号、撮合范围与通知组 | 查看匹配结果并通知负责人跟进 |

---

## 适用场景

| 场景 | 关键能力 | 典型行业 |
|------|---------|---------|
| 线索获取与 AI 销售跟进 | 社媒评论与群聊/单聊线索挖掘 + 线索评分 + 自动回复 + 异议处理 + 商机跟进 | 招商加盟 / 教培 / 医美 / 企业服务 / B2B |
| 私域客户画像与分层运营 | AI 客户画像标签 + 客户 360 + OneID + RFM + 客群圈选 + 自动化触达 | 零售 / 美业 / 母婴 / 会员运营 |
| B2B 供应链供需撮合 | 买方需求与卖方资源提取 + 授权范围内供需匹配 + 负责人通知 | 批发贸易 / 制造业 / 跨境供应链 / 企业服务 |
| 企微 SCRM 多账号聚合 | 多账号统一收件箱 + 渠道分组 + 客户 360 与标签沉淀 | 连锁门店 / 品牌方 |
| AI 客服 / RAG 知识库 | 混合检索 + 7×24 自动回复 | 电商 / SaaS / 售后 |
| 营销自动化 SOP | 销冠 SOP 可视化编排 + RFM 分层 + 流失预警 + 沉睡激活 | 会员制零售 / 母婴 / 美业 |
| 跨境出海多渠道触达 | TikTok + WhatsApp + Telegram + 邮件统一管理 | 跨境电商 / 出海品牌 |
| 合规私有化部署 | 本地推理栈 + 默认数据留在自有环境 + 行级权限 + 审计存档 | 金融 / 医疗 / 政企 |

---

## 🚀 快速开始

> 环境要求：Linux 或 macOS（macOS 需 Homebrew）；Git、Go 1.26+、Node.js 18+、Docker 与 Docker Compose v2、make。`make install` 会安装 llama.cpp（macOS 用 Homebrew，Linux 走 apt 或 cmake 编译）并下载模型。
>
> 硬件建议：最低 4 核 / 8GB / 60GB SSD（dev 档，Qwen2.5-3B），推荐 8 核 / 16GB / 200GB SSD（prod 档，Qwen2.5-14B）；GPU 可选，无 GPU 走 CPU 推理。
>
> 安装脚本会构建前端与 Widget、下载模型并启动数据层与推理栈，实际耗时取决于网络与机器配置。

```bash
# 1. 克隆（国内走 Gitee，海外走 GitHub 镜像）
git clone https://gitee.com/xhpmayun/hivemtk.git && cd hivemtk

# 2. 生成并修改配置（请在安装前改好密钥）
cp .env-example .env
vim .env   # 必改：POSTGRES_PASSWORD / REDIS_PASSWORD / JWT_SECRET / FIELD_ENCRYPTION_KEY
           # 生产另设：MASTER_KEY / SEED_PASSWORD；可选：LLM_BASE_URL / LLM_MODEL / LLM_API_KEY
           # 启用平台端时再设置：PLATFORM_ENABLED / MERCHANT_API_SECRET
# 也可用向导自动生成密钥：python3 scripts/deploy-wizard.py

# 3. 一键安装：构建前端与 Widget、安装 llama.cpp、下载模型、启动数据层与推理栈
make install

# 4. 启动后端（同时托管已构建的前端）→ http://localhost:8204
make dev
# 前端热更新开发（可选，另开终端）→ http://localhost:8211
cd user-web && npm run dev

# 5. 初始化管理员与演示数据（服务启动后，另开终端执行）
SEED_PASSWORD='<你的强口令>' bash scripts/bootstrap.sh
```

dev/prod 模型档切换、常见命令、数据库备份恢复等运维细节，见 [docs/DEPLOYMENT_GUIDE.md](docs/DEPLOYMENT_GUIDE.md) 与 [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md)。

---

## FAQ

**它和通用 LLM 应用平台有什么区别？**

HiveMtk 是面向私域营销与销售增长的业务系统，聚焦「多渠道触达 + 线索挖掘 + 客户画像 + 供应链撮合 + 销冠 SOP + CDP + 本地推理」，内置 24 个功能模块（7 个基础 + 17 个可选），可按业务场景启用；通用 LLM 应用平台更偏 Workflow 编排，不内置营销业务。

**线索挖掘和客户画像怎么工作？**

AI 线索发现会在群聊、单聊和社媒评论互动中识别购买、采购、供货、合作等意向，结合关键词/语义召回与 LLM 结构化判定生成带证据的线索并评分；AI 客户画像会读取多轮对话，自动提取带置信度的客户标签和摘要，写入客户档案。两者都可以按渠道账号独立开启。

**可以只开启线索挖掘或客户画像，不开启自动回复吗？**

可以。每个渠道账号都能单独开启 AI 回复、AI 线索或 AI 客户画像。关闭自动回复后，团队可以自己回复，继续让 AI 找线索、整理客户标签。

**供应链智能体是电商履约的供应链管理（SCM）吗？**

不是。HiveMtk 的供应链智能体做的是 **B2B 供需信息整理与商机撮合**：从对话中提取买方需求与卖方资源，在授权账号范围内寻找匹配客户并通知负责人跟进；签约、支付和履约仍由业务人员完成。

**是真的开源吗？可以商用吗？**

✅ AGPL-3.0 完全开源。可自由 fork、私有部署、二次开发与商用。若修改后的版本通过网络向外部用户提供服务（例如 SaaS/云端 API），需按 AGPL-3.0 向这些用户提供修改后的源码；仅在内部使用、不对外提供网络服务时不触发该义务。

**数据会离开我的环境吗？**

默认本地推理下，对话、知识库、向量化、检索增强在自有环境内完成，FRP 穿透时云端只转发流量、不存储对话。消息与业务数据可保存在企业自有环境；启用外部模型、第三方渠道、Webhook 或平台连接时，相关数据会按配置发送至对应服务。Embedding/Rerank 可保持本地。

**支持哪些大模型？**

✅ DeepSeek / 通义千问 / GPT-4o / 智谱 GLM / 本地 Qwen2.5。LLM 路由网关按场景动态路由：复杂异议用强模型，常规回复用轻模型。Embedding/Rerank 默认使用本地服务。

**海外能用吗？**

✅ TikTok、WhatsApp、Telegram、Slack 与邮件覆盖跨境出海场景。

**有云端版吗？**

✅ 有。除了可部署在自有环境的开源版本，官方还提供云端版（SaaS 多租户形态），可直接访问 [work.xapptool.cn](https://work.xapptool.cn) 在线体验；云端版的开通方式与计费以官网说明为准。如果要求数据完全留在自有环境，选择私有化部署即可。企业级技术支持/定制集成联系 `jideilvluoqun@gmail.com`。

---

## 架构一图

```
   访客浏览器（公网）
       │ HTTPS / WSS（经 FRP / 公网 IP / 反向代理）
       ▼
   ┌─────────────────────────────────────────────────┐
   │  客户本地内网                                    │
   │                                                 │
   │  user-server (Go + Gin) :8204                   │
   │    ├── PostgreSQL + pgvector :8202 (1024 维)     │
   │    └── Redis 7 :8203                            │
   │                                                 │
   │  宿主机推理栈（llama.cpp，非容器化）             │
   │    ├── LLM :8207 (Qwen2.5)                      │
   │    ├── Embedding :8208 (bge-m3)                 │
   │    └── Rerank :8209 (bge-reranker-v2-m3)        │
   │                                                 │
   │  user-web (Vue 3) · embed-sdk（客服 Widget）     │
   └─────────────────────────────────────────────────┘
```

平台端（独立仓库 hivemtk-platform）是可选自建组件，默认关闭；启用后用于模块同步、订阅、资产市场与心跳等平台能力，数据交换范围以部署配置为准。

后端按 Controller → Service → Repository → Model → DTO 五层组织，完整规范见 [docs/architecture/GO_FIVE_LAYER_ARCHITECTURE.md](docs/architecture/GO_FIVE_LAYER_ARCHITECTURE.md)，部署与平台端分工见 [docs/architecture/部署方案_用户端.md](docs/architecture/部署方案_用户端.md)。

**技术栈**：Go 1.26 + Gin + GORM · Vue 3 + Vite + Element Plus + Pinia · PostgreSQL 15 + pgvector · Redis 7 · llama.cpp（llama-server）+ Qwen2.5 / bge-m3 / bge-reranker-v2-m3 · Docker Compose。

---

## 仓库结构

```
hivemtk/                        # 用户端仓库
├── user-server/                # Go 后端（核心业务，五层架构）→ user-server/README.md
├── user-web/                   # Vue 3 前端（B 端工作台）→ user-web/README.md
├── embed-sdk/                  # 嵌入式客服 Web Widget（IIFE/ESM）
├── website/                    # 官网源码（Vue 3 SPA）
├── migrations/                 # 数据库迁移 SQL（幂等）
├── scripts/inference-host/     # 宿主机推理栈脚本（llama.cpp）
├── docs/                       # 文档：INDEX.md / DEPLOYMENT_GUIDE.md / marketing-features/ …
├── docker-compose.yml          # 数据层编排（PG + Redis）
├── Makefile                    # 一键安装/启动/停止/推理栈/开发热更新
└── .env-example                # 环境变量模板
```

---

## 文档导航

| 文档 | 入口 |
|------|------|
| 📖 英文说明 | [README.en.md](README.en.md) |
| 📚 文档索引 | [docs/INDEX.md](docs/INDEX.md) |
| 🚀 部署指南 / 排查手册 | [docs/DEPLOYMENT_GUIDE.md](docs/DEPLOYMENT_GUIDE.md) · [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) |
| 📦 功能模块明细 | [docs/marketing-features/README.md](docs/marketing-features/README.md) |
| 📕 功能文档 · 操作手册（人读 / AI 读 四册） | [docs/handbook/README.md](docs/handbook/README.md) |
| 🤝 贡献指南 / 安全策略 | [CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) |

---

## 功能模块全景（24 个功能模块 · 5 层架构）

> 完整明细与操作手册见 [docs/marketing-features/README.md](docs/marketing-features/README.md) 与 [docs/handbook/](docs/handbook/README.md)。以下按业务域聚合，便于快速了解系统覆盖范围。

| 业务层 | 核心模块 | 关键能力 |
|--------|---------|---------|
| **AI 引擎层** | LLM 调度与降级 · ReAct Agent 推理闭环 · 工具集与护栏 · RAG 检索 · 知识库管线 · 拟人化 · 自学习闭环 · 多智能体 · 质量评测 | 8 场景路由 · 四级降级 · 45 原子工具 · 多层护栏 · 向量与关键词混合检索 · 重排 |
| **业务流程层** | 入站编排 · 销售回复生成管线 · 意图识别 · SOP 流程引擎 · 置信度与转人工 · 异议处理 · 线索发现智能体 · 客户画像智能体 · 供应链智能体 · 客户旅程 · 营销自动化 | 多轮上下文线索判定 · 画像标签提取 · 供需撮合与通知 · 多意图识别 · 置信度转人工 · A/B 分流 |
| **渠道触达层** | 10+ 渠道接入 · 统一收件箱 · 渠道分组 · 批量群发 · 定时任务 · 消息撤回 · 平台专属卡片 · 短链追踪 · 活码 · 素材中心 | 企业微信/微信公众号/企微客服/飞书/Telegram/WhatsApp/Slack/OneBot/TikTok/抖音/小红书/快手/闲鱼/邮件/短信/Web Widget |
| **客户数据层** | OneID 身份合并 · 客户 360 · 线索挖掘与线索池 · 线索评分 · AI 客户画像 · 标签与 RFM 分层 · 行为事件 · 客户同意与偏好 · 商机/CRM · 供应链供需撮合 · 会话管理 · 黑名单 | 跨渠道身份归一 · 对话画像自动打标 · 供需匹配 · 公海 · 客群圈选 · 行为事件 |
| **系统管理层** | 用户/角色/权限 · 多语言界面（9 语种） · 审计日志 · 备份恢复 · 功能开关 · 监控 · 平台应用凭据 | `/health` `/healthz` `/readyz` · LLM 路由可视化配置 |

---

## 合规与免责

主动触达（短信/邮件/社媒私信/Telegram/WhatsApp 等主动推送能力）属于核心敏感功能，本项目作为开源工具不对使用者的调用方式承担责任。主动触达发送前会执行授权与合规策略校验并记录合规审计；统一发送管线会输出 `[COMPLIANCE]` 合规提醒，命中拦截时会输出 `[COMPLIANCE]` 告警。完整声明见 [DISCLAIMER.md](DISCLAIMER.md)（[English](DISCLAIMER.en.md)）。

**License**：本项目采用 [AGPL-3.0](LICENSE) 发布。可自由私有部署、内部使用、二次开发与商用；若修改后的版本通过网络向外部用户提供服务（如 SaaS、云服务或托管 API），需按 AGPL-3.0 向这些用户提供修改后的源码。版权与联系方式见 [NOTICE](NOTICE)。

---

## 联系与社区

| 渠道 | 入口 | 说明 |
|------|------|------|
| 🐛 Bug / Feature Request | [Gitee Issues](https://gitee.com/xhpmayun/hivemtk/issues) / [GitHub Issues](https://github.com/xiaofang142/hivemtk/issues) | 提交问题与建议 |
| 💬 微信交流群 | 通过 Issue / 邮箱申请加入 | 产品/技术/运营答疑，禁止广告/政治/人肉，违者秒踢 |
| 📧 商务合作 / 技术支持 | `jideilvluoqun@gmail.com` | 企业级技术支持、定制集成、私有部署咨询 |
| 🔒 安全漏洞 | `jideilvluoqun@gmail.com` | 私密报告，详见 [SECURITY.md](SECURITY.md) |

### 添加作者微信，入群同频交流

> 扫码或搜索微信号 `xiao142000`，备注来意通过，一起交流。

![作者微信二维码](docs/wechat-qr.png)

**镜像仓库**：Gitee 主仓库 [gitee.com/xhpmayun/hivemtk](https://gitee.com/xhpmayun/hivemtk)（国内推荐，下载更快）· GitHub 镜像 [github.com/xiaofang142/hivemtk](https://github.com/xiaofang142/hivemtk)

---

<div align="center">

⭐ **Star / Watch 一下，跟项目一起成长**

**多端打透 · AI 真自主 · 数据留在自有环境**

Made with ❤️ by HiveMtk Team

</div>

---

<div align="center">

### 兄弟们，向生活妥协了

<sub>纯开源、没融资、也没加付费墙 —— 服务器和 API 账单总得有人付，于是接了这个广告位。<br>不喜欢可以划走：功能一行没少，代码一行没锁，协议仍是 AGPL-3.0。</sub>

<br>

<a href="https://www.ipwo.net/?ref=githubhivemt" target="_blank">
  <img src="docs/ads/ipwo-github-banner.jpg" width="100%" alt="IPWO 住宅代理 · 覆盖 195+ 国家和地区 · 动态 / 静态 / 不限量">
</a>

**IPWO 住宅代理** —— 面向海外社媒运营与跨境营销，提供覆盖 **195+ 国家和地区**的住宅代理资源，<br>
支持**动态、静态及不限量**代理，多协议适配，满足多地区网络访问、市场调研与海外业务场景。

动态代理支持 **免费测试** · 静态代理低至 **9.9 元/月/条** · 优惠折扣码：**`0200`**

<a href="https://www.ipwo.net/?ref=githubhivemt" target="_blank"><b>→ 点击了解 IPWO 住宅代理</b></a>

</div>

<div align="center">

# 🐝 HiveMtk · Open-Source SCRM, CRM & CDP with AI Sales Growth

**Turn your best salesperson's playbook into every rep's daily workflow.**

Open-source SCRM / CRM / CDP in one workspace. One workspace for every social channel, one AI agent for every customer conversation; local inference by default keeps core data inside your environment.

[🚀 Try Online](https://work.xapptool.cn) · [Product Positioning](#product-positioning) · [Core Capabilities](#core-capabilities) · [Use Cases](#typical-use-cases) · [Quick Start](#-quick-start) · [FAQ](#faq)

</div>

<div align="center">

[![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![Vue 3](https://img.shields.io/badge/Vue-3-42b883?logo=vue.js&logoColor=white)](https://vuejs.org)
[![Docker](https://img.shields.io/badge/Docker-24+-2496ED?logo=docker&logoColor=white)](https://www.docker.com)
[![PostgreSQL 15+](https://img.shields.io/badge/PostgreSQL-15+-336791?logo=postgresql&logoColor=white)](https://www.postgresql.org)
[![License AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)
[![Gitee](https://img.shields.io/badge/Gitee-xhpmayun%2Fhivemtk-C71D23?logo=gitee)](https://gitee.com/xhpmayun/hivemtk)
[![GitHub](https://img.shields.io/badge/GitHub-xiaofang142%2Fhivemtk-181717?logo=github)](https://github.com/xiaofang142/hivemtk)

[📖 中文文档](README.md) · [🌐 Website](https://xapptool.cn) · [📦 Feature Modules](docs/marketing-features/README.md)

</div>

---

## Product Positioning

**HiveMtk** ("Hive" + "Marketing Toolkit") is a self-hosted, open-source **AI sales growth and social CRM system** built for private-domain and owned-channel marketing. It combines **SCRM (Social CRM), CRM, a CDP (Customer Data Platform)** and AI sales agents in one workspace, covering the full funnel: **acquisition → lead discovery → customer profiling → follow-up → closing → retention**:

- **Omnichannel reach and unified inbox**: WeCom, WeChat Official Accounts, WeCom Customer Service, Feishu, Telegram, WhatsApp, Slack, OneBot (QQ), TikTok, Douyin, Xiaohongshu, Kuaishou, Xianyu, Email, SMS and a website customer-service widget in one place, with multi-account aggregation.
- **AI lead discovery and lead mining**: detect sales leads from group/private chats and social comments and interactions, with automatic scoring, deduplication, evidence traceability, routing and a lead pool.
- **AI customer profiling and Customer 360**: extract profile tags and summaries from multi-turn conversations, combined with OneID identity resolution, Customer 360, RFM segmentation and audience building.
- **Supply chain agent for B2B supply-demand matching and matchmaking**: extract buyer needs and seller resources from conversations, match opportunities across authorized accounts and notify account owners.
- **AI sales agents and customer service (AI SDR)**: ReAct autonomous agents call 45 tools, combined with SOPs, scripts, objection handling, confidence-based human handoff and local knowledge-base RAG.
- **Marketing automation and customer journey**: marketing canvas, automated SOPs, customer journeys, follow-up tasks, opportunities and LTC (lead-to-cash), churn prediction, reactivation campaigns and GEO optimization.
- **Local knowledge-base RAG and local inference by default**: the llama.cpp (Qwen2.5) + TEI local inference stack runs conversations, knowledge base, embeddings and retrieval in your own environment by default; enabling external models, third-party channels, webhooks or platform connections sends relevant data to those services according to configuration.

**Who it's for**: growing 5–50 person sales and operations teams · businesses that need lead generation, owned-channel operations, customer profiling and B2B matchmaking · compliance-sensitive industries (finance, healthcare, government) · teams that want data ownership without SaaS vendor lock-in.

---

## At a Glance

| | | | |
|---|---|---|---|
| **24** functional modules<br>7 base + 17 optional | **10+** reach channels<br>WeCom / Feishu / Douyin / Xiaohongshu / WhatsApp… | **45** agent tools<br>ReAct autonomous orchestration | **Self-hosted**<br>Local inference by default, core data in your environment |

---

## Screenshots

| Unified Inbox | AI Agent |
|---|---|
| ![Unified Inbox](docs/screenshots/screenshot-unified-inbox.png) | ![AI Agent](docs/screenshots/screenshot-ai-agent.png) |
| **Marketing Canvas** | **Customer 360°** |
| ![Marketing Canvas](docs/screenshots/screenshot-marketing-canvas.png) | ![Customer 360°](docs/screenshots/screenshot-customer-360.png) |
| **Knowledge Base RAG** | **Dashboard Screen** |
| ![Knowledge Base RAG](docs/screenshots/screenshot-knowledge-rag.png) | ![Dashboard Screen](docs/screenshots/screenshot-dashboard-screen.png) |

---

## Evaluation Checklist

| Consideration | What to Verify | HiveMtk's Approach |
|---------------|----------------|--------------------|
| Business coverage | Whether acquisition, leads, profiling, follow-up, closing and retention are covered in one system | Integrated SCRM + CRM + CDP + AI sales and B2B matchmaking |
| AI depth | Whether AI is a general workflow builder or built into marketing and sales workflows | Built-in lead mining, customer profiling, supply-chain matchmaking, ReAct agents and 45 tools |
| Channel access | Which channels are supported and how multi-account management works | 10+ channels including WeCom, Feishu, WhatsApp, Telegram, Douyin and Xiaohongshu, with a unified inbox |
| Data boundary | Where data is stored and when external services receive data | Private deployment and local inference by default; enabling external models, channels, webhooks or platform connections sends relevant data according to configuration |
| License | Whether private deployment, modification and commercial use are allowed | AGPL-3.0: internal private deployment and modification are free; network services built on modified code must release the modifications |
| Team fit | Whether your team has the IT/operations capacity to maintain it | Growing 5–50 person sales and operations teams, or businesses needing private deployment and customization |

---

## Core Capabilities

### 🌐 Omnichannel Reach: One Workspace

| Channel | Integration | Capabilities |
|---------|-------------|--------------|
| WeCom / WeChat Official Accounts / WeCom Customer Service | Official API / Webhook | Customer contacts, group and private messages, customer-service sessions, auto-reply, RAG support |
| Feishu / Slack | Official bot / Webhook | Group and private messages, smart cards, auto-reply, RAG support |
| Telegram | Bot API | Group and private chats, group lead mining, proactive DMs, join control |
| WhatsApp | Cloud API | Session messages, template messages, auto-reply, RAG support |
| OneBot (QQ) / custom webhook | Webhook / reverse WebSocket / HMAC signature | Message send/receive and event ingestion |
| Douyin / Xiaohongshu / Kuaishou / Xianyu / TikTok | Browser-extension bridge | Web DM send/receive using your logged-in browser, no headless browser required, text messages |
| Email / SMS | SMTP / Alibaba Cloud, Tencent Cloud, Huawei Cloud | Bulk outreach, scheduled tasks, notifications |
| Web customer-service widget | One-line embed-sdk script | Website visitor chats and AI reception |

The unified inbox covers cross-channel conversation merging, message hub, channel groups and multi-account aggregation, bulk sending, scheduled tasks, message recall, platform cards, short-link tracking, live QR codes and an asset library. One CDP customer profile works across every channel.

### 🎯 AI Lead Discovery & Lead Mining

- **Social comment mining**: collect candidate leads from social comments and public interactions, filter noise with keyword scoring and LLM review, and push confirmed leads into the lead pool.
- **Conversational lead discovery**: detect leads in group and private chats using recent multi-turn context, distinguishing demand-side, supply-side, resource-side and broker roles across intents such as inquiry, purchasing, supplying, partnership, booking, contact request and deal intent.
- **Lead scoring and grading**: keyword and semantic recall, structured LLM output (intent, urgency, summary, source evidence, missing information) and versioned scoring rules produce a lead score so sales can prioritize high-intent leads.
- **Evidence traceability and routing**: every lead links back to the source message, with deduplication, archiving, notification routes, lead pool/public pool, statistics and conversion analysis.
- **Lead-to-cash**: advance leads into opportunities, quotes, bills and collections (LTC), connected to CRM and follow-up tasks.

### 👤 AI Customer Profiling & Customer 360

- **AI customer profiling agent**: enable group-chat and private-chat profiling per channel account, with a configurable tag pool, keywords, semantic keywords, persona and prompt.
- **Multi-turn conversational tagging**: read recent two-way conversations and extract customer tags with confidence and profile summaries; tags cover demographic, behavioral, transactional and psychographic categories, are cleaned before writing and keep evidence.
- **Customer 360**: OneID cross-channel identity resolution, full-channel conversation timeline, behavioral events, orders/after-sales, marketing touchpoints, tags and profile summaries in one view.
- **Segmentation and analytics**: tag system, RFM tiers, audience building, churn prediction and reactivation; customer import can include profile tags.

### 🏭 Supply Chain Agent: B2B Supply-Demand Matching & Matchmaking

- **Supply and demand facts**: extract buyer needs and seller resources from group and private chats, supporting multiple records, revisions and field-level source evidence; buyer demand and seller resource libraries are managed separately.
- **Authorized-scope matchmaking**: find matching customers within the channel accounts authorized by the tenant administrator, recommending with both sides' original words, specifications and pricing; one customer can be both buyer and seller.
- **Owner notification and follow-up**: notify the channel account's authorized notification group, with a notification center, employee follow-up actions, contribution statistics and read-only short-link traceability.
- **Controlled enablement**: off by default; an administrator creates and enables the agent, binds channel accounts and configures matching scope and notification groups. The system organizes, matches and notifies — it does not sign contracts, process payments or fulfill orders.

### 🤖 ReAct Autonomous Agents & AI Sales

- **ReAct loop**: perceive → plan → tool-call → reflect, composing tools on the fly for scenarios outside hardcoded workflows.
- **45 atomic tools** across reach, projects, customers, knowledge base and business domains, wrapped by permission, retry, timeout, rate-limit and audit guardrails.
- **Hybrid RAG**: pgvector semantic recall fused with keyword search, fine-ranked by bge-reranker, with optional HyDE / MultiQuery rewriting.
- **Multiple agent types**: auto-reply agents (sales / customer service / hybrid), lead discovery agents, customer profiling agents and supply chain agents can be enabled independently per channel account.
- **Four-layer memory**: short-term memory, long-term memory, SOP state and business facts.
- **Visual workflow**: zero-code marketing canvas and SOP editor, with humanized replies, objection handling and confidence-based human handoff.

### 📈 CRM, Marketing Automation & Customer Journey

- **Leads and opportunities**: lead list, lead analytics, public pool, follow-up tasks, opportunities, quotes, bills and collections.
- **Customer operations**: OneID identity resolution, Customer 360, customer events/CDP behavioral data, tag tiers, RFM segmentation, churn prediction and reactivation.
- **Marketing automation**: marketing canvas, SOP engine, customer journey orchestration, bulk sending, scheduled tasks, live QR codes, short-link tracking and asset library.
- **Sales and analytics**: sales workbench, sales cockpit, conversion funnel, channel performance reports and custom reports.

### 🔒 Data Security: Local Inference by Default, Core Data in Your Environment

- **Local inference stack**: llama.cpp (Qwen2.5) + TEI (bge-m3 + bge-reranker-v2-m3) — three OpenAI-compatible services (LLM / Embedding / Rerank) inside your network.
- **Runs in your environment by default**: conversations, knowledge base, embeddings and retrieval complete within your perimeter by default; enabling external models, third-party channels, webhooks or platform connections sends relevant data to those services according to configuration.
- **FRP private tunneling**: visitors come in from the public internet, data flows back through the tunnel — the cloud never stores a message.
- **Compliance-friendly**: helps meet data-residency, data-export control and private-deployment baselines.
- **Optional cloud LLM**: point `LLM_BASE_URL` at DeepSeek/OpenAI for stronger models; when enabled, relevant conversation text is sent to the chosen model service, while Embedding/Rerank can remain local.
- **Optional platform component**: the separate hivemtk-platform component is an optional self-hosted component, off by default; when enabled it supports module sync, subscriptions, asset marketplace, heartbeats and other platform capabilities. The data exchanged depends on your deployment configuration.

### 🎯 GEO Optimization: AI-Search Acquisition Loop

> SEO fights for search ranking; GEO (Generative Engine Optimization) fights for a **seat in the AI answer** — getting your brand cited when ChatGPT Search, Perplexity, or Google SGE answers.

```
Brand config → Keyword distillation → Content creation → Multi-model validation → Platform syndication
                    ↑                                                  ↓
              Data feedback ← Historical validation data ←──────────────┘
```

Keyword distillation · E-E-A-T + Schema injection · multi-vendor LLM simulation quantifying your "AI answer seat" · RAG grounding to brand facts · high-authority platform syndication. Full guide: [user-server/docs/geo-module-guide.md](user-server/docs/geo-module-guide.md).

### 🧭 Getting Started with New Features

| Goal | Step 1 | Step 2 | Step 3 |
|------|--------|--------|--------|
| AI lead mining | Enable lead discovery on a channel account | Configure keywords/prompts and notification scope | Review evidence and scores in the lead pool, then assign to sales |
| AI customer profiling | Enable group/private chat profiling on a channel account | Configure the profile tag pool, keywords and persona | View tags, summaries and evidence in Customer 360 |
| B2B matchmaking | Admin creates and enables the supply chain agent | Bind channel accounts, matching scope and notification group | Review matches and notify owners to follow up |

---

## Typical Use Cases

| Scenario | Key Capabilities | Industries |
|----------|-----------------|------------|
| Lead generation and AI sales follow-up | Social comment and chat lead mining + lead scoring + auto-reply + objection handling + opportunity follow-up | Franchise / EdTech / Medical aesthetics / B2B services |
| Customer profiling and tiered private-domain operations | AI profile tags + Customer 360 + OneID + RFM + audience building + automated outreach | Retail / Beauty / Mother & baby / Membership operations |
| B2B supply-demand matchmaking | Buyer demand and seller resource extraction + authorized-scope matching + owner notification | Wholesale trade / Manufacturing / Cross-border supply chains / B2B services |
| WeCom SCRM multi-account aggregation | Multi-account unified inbox + channel groups + Customer 360 and tag consolidation | Chain stores / Brands |
| AI customer service / RAG knowledge base | Hybrid retrieval + 24/7 auto-reply | E-commerce / SaaS / After-sales |
| Marketing automation SOP | Visual SOP editor + RFM segmentation + churn prediction + reactivation | Membership retail / Beauty |
| Cross-border multi-channel outreach | TikTok + WhatsApp + Telegram + Email unified | Cross-border e-commerce / Global brands |
| Compliant private deployment | Local inference + data kept in your environment by default + row-level security + audit archive | Finance / Healthcare / Government |

---

## 🚀 Quick Start

> Requirements: Docker 24+ with Docker Compose v2. Minimum hardware 4 cores / 8GB RAM / 50GB disk (dev tier); recommended 8 cores / 16GB (prod tier with 14B model). GPU optional — CPU-only inference works.
>
> The install script builds the frontend and backend and downloads models; actual time depends on your network and machine.

```bash
# 1. Clone (Gitee primary for China; GitHub mirror elsewhere)
git clone https://gitee.com/xhpmayun/hivemtk.git && cd hivemtk

# 2. One-click install: .env template + build frontends + download models + start data layer & inference stack
make install

# 3. Set secrets
vim .env   # Required: POSTGRES_PASSWORD / REDIS_PASSWORD / JWT_SECRET
           # Optional: LLM_BASE_URL / LLM_MODEL / LLM_API_KEY
           # When enabling the platform component: PLATFORM_ENABLED / MERCHANT_API_SECRET

# 4. Start
make dev                    # user-server with hot reload → http://localhost:8204
cd user-web && npm run dev  # Admin workspace → http://localhost:8211 (another terminal)
```

For dev/prod model tiers, common commands, and backup/restore operations, see [docs/DEPLOYMENT_GUIDE.md](docs/DEPLOYMENT_GUIDE.md) and [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md).

---

## FAQ

**How is it different from a general-purpose LLM application platform?**

HiveMtk is a business system built for private-domain marketing and sales growth, focused on "multi-channel reach + lead mining + customer profiling + supply-chain matchmaking + sales playbook SOPs + CDP + local inference", with 24 functional modules (7 base + 17 optional) out of the box. General-purpose LLM application platforms focus on Workflow orchestration and do not include built-in marketing business logic.

**How do lead mining and customer profiling work?**

AI lead discovery detects purchase, procurement, supply, partnership and other intents in group chats, private chats and social interactions, then combines keyword/semantic recall with structured LLM judgment to produce scored leads with evidence. AI customer profiling reads multi-turn conversations and extracts confidence-scored customer tags and summaries into the customer profile. Both can be enabled independently per channel account.

**Can I enable only lead mining or customer profiling without auto-reply?**

Yes. Each channel account can independently enable AI reply, AI lead discovery or AI customer profiling. With auto-reply off, your team can reply manually while AI continues to find leads and organize customer tags.

**Is the supply chain agent e-commerce fulfillment SCM?**

No. HiveMtk's supply chain agent performs **B2B supply-demand information organization and business matchmaking**: it extracts buyer needs and seller resources from conversations, finds matching customers within authorized account scope and notifies account owners. Contracts, payments and fulfillment remain with your staff.

**Is it really open-source? Can I use it commercially?**

✅ Fully open-source under AGPL-3.0. Fork, self-host, extend, and use commercially — free. The only constraint: if you offer a modified version as a network service (SaaS / cloud API), you must release your modifications under AGPL-3.0 as well. Internal-only self-hosting never triggers this.

**Will my data leave my environment?**

With default local inference, conversations, knowledge base, embeddings and retrieval run in your own environment; with FRP tunneling the cloud never stores a message. Messages and business data can be kept in your environment; enabling external models, third-party channels, webhooks or platform connections sends relevant data to those services according to configuration. Embedding/Rerank can remain local.

**Which LLMs are supported?**

✅ DeepSeek / Qwen / GPT-4o / GLM / local Qwen2.5. The LLM routing gateway dispatches by scenario: strong models for complex objections, light models for routine replies. Embedding/Rerank use local services by default.

**Can it be used overseas?**

✅ TikTok, WhatsApp, Telegram, Slack and Email cover cross-border scenarios.

**Is there a SaaS version?**

❌ No. We insist on private deployment and data sovereignty. For enterprise support or custom integration: `jideilvluoqun@gmail.com`.

---

## Architecture at a Glance

```
   Visitor Browser (Public Internet)
       │ HTTPS / WSS (via FRP / public IP / reverse proxy)
       ▼
   ┌─────────────────────────────────────────────────┐
   │  Customer On-Prem Network                       │
   │                                                 │
   │  user-server (Go + Gin) :8204                   │
   │    ├── PostgreSQL + pgvector :8202 (1024-dim)   │
   │    └── Redis 7 :8203                            │
   │                                                 │
   │  Host Inference Stack (llama.cpp, no containers)│
   │    ├── LLM :8207 (Qwen2.5)                      │
   │    ├── Embedding :8208 (bge-m3)                 │
   │    └── Rerank :8209 (bge-reranker-v2-m3)        │
   │                                                 │
   │  user-web (Vue 3) · embed-sdk (CS Web Widget)   │
   └─────────────────────────────────────────────────┘
```

The platform component (separate hivemtk-platform repo) is an optional self-hosted component, off by default; when enabled it supports module sync, subscriptions, asset marketplace, heartbeats and other platform capabilities. The data exchanged depends on your deployment configuration.

The backend is organized into five layers: Controller → Service → Repository → Model → DTO. Full specification: [docs/architecture/GO_FIVE_LAYER_ARCHITECTURE.md](docs/architecture/GO_FIVE_LAYER_ARCHITECTURE.md); deployment split with the platform: [docs/operations/MERCHANT_DEPLOYMENT.md](docs/operations/MERCHANT_DEPLOYMENT.md).

**Tech stack**: Go 1.26 + Gin + GORM · Vue 3 + Vite + Element Plus + Pinia · PostgreSQL 15 + pgvector · Redis 7 · llama.cpp + Qwen2.5 · TEI + bge-m3 / bge-reranker-v2-m3 · Docker Compose.

---

## Repository Layout

```
hivemtk/                        # User-side repo
├── user-server/                # Go backend (core business, 5-layer arch) → user-server/README.md
├── user-web/                   # Vue 3 frontend (B-side workspace) → user-web/README.md
├── embed-sdk/                  # Embeddable CS Web Widget (IIFE/ESM)
├── website/                    # Website source (Vue 3 SPA)
├── migrations/                 # DB migration SQL (idempotent)
├── scripts/inference-host/     # Host inference stack scripts (llama.cpp + TEI)
├── docs/                       # Docs: INDEX.md / DEPLOYMENT_GUIDE.md / marketing-features/ …
├── docker-compose.yml          # Data layer orchestration (PG + Redis)
├── Makefile                    # install / up / down / inference / dev
└── .env-example                # Env template
```

---

## Documentation

| Doc | Entry |
|-----|-------|
| 📖 Chinese readme | [README.md](README.md) |
| 📚 Doc index | [docs/INDEX.md](docs/INDEX.md) |
| 🚀 Deployment guide / Troubleshooting | [docs/DEPLOYMENT_GUIDE.md](docs/DEPLOYMENT_GUIDE.md) · [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) |
| 📦 Feature modules in detail | [docs/marketing-features/README.md](docs/marketing-features/README.md) |
| 📕 Handbook (human / AI four volumes) | [docs/handbook/README.md](docs/handbook/README.md) |
| 🤝 Contributing / Security | [CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) |

---

## Feature Modules (24 Functional Modules · 5-Layer Architecture)

> Full details and operating handbook: [docs/marketing-features/README.md](docs/marketing-features/README.md) and [docs/handbook/](docs/handbook/README.md). Grouped by business domain below.

| Layer | Core Modules | Key Capabilities |
|-------|--------------|------------------|
| **AI Engine** | LLM routing & fallback · ReAct agent loop · tools & guardrails · RAG retrieval · knowledge pipeline · humanization · self-learning loop · multi-agent · quality evaluation | 7-scenario routing · 4-level fallback · 45 atomic tools · multi-layer guardrails · hybrid vector and keyword retrieval · reranking |
| **Business Process** | Inbound orchestration · sales reply pipeline · intent recognition · SOP engine · confidence & handoff · objection handling · lead discovery agent · customer profiling agent · supply chain agent · customer journey · marketing automation | Multi-turn lead judgment · profile tag extraction · supply-demand matching & notification · multi-intent recognition · confidence-based handoff · A/B routing |
| **Channel Reach** | 10+ channel access · unified inbox · channel groups · bulk sending · scheduled tasks · message recall · platform cards · short-link tracking · live QR codes · asset library | WeCom / WeChat Official Accounts / WeCom CS / Feishu / Telegram / WhatsApp / Slack / OneBot / TikTok / Douyin / Xiaohongshu / Kuaishou / Xianyu / Email / SMS / Web Widget |
| **Customer Data** | OneID identity resolution · Customer 360 · lead mining & lead pool · lead scoring · AI customer profiling · tag & RFM tiers · behavioral events · customer consent & preferences · opportunities/CRM · supply-demand matchmaking · session management · blocklist | Cross-channel identity resolution · conversational auto-tagging · supply-demand matching · public pool · audience building · behavioral events |
| **System Management** | Users / roles / permissions · 10-language UI · audit logs · backup & restore · feature flags · monitoring · platform app credentials | `/health` `/healthz` `/readyz` · visual LLM routing configuration |

---

## Compliance & Disclaimer

Proactive outreach (SMS / email / social DM / Telegram / WhatsApp) is a core sensitive capability; as an open-source tool, this project takes no responsibility for how users invoke it. Every proactive send prints an unclosable `[COMPLIANCE]` notice in server logs. Full statement: [DISCLAIMER.md](DISCLAIMER.md) ([English](DISCLAIMER.en.md)).

**License**: released under [AGPL-3.0](LICENSE). Private deployment, internal use, and modification are fully free with no obligation to open-source; offering a modified version as a SaaS / cloud service / managed API triggers the copyleft obligation for your modifications. See [NOTICE](NOTICE) for copyright and contact.

---

## Contact & Community

| Channel | Entry | Notes |
|---------|-------|-------|
| 🐛 Bug / Feature Request | [GitHub Issues](https://github.com/xiaofang142/hivemtk/issues) / [Gitee Issues](https://gitee.com/xhpmayun/hivemtk/issues) | Report issues & suggestions |
| 💬 WeChat group | Apply via Issue / email | Product / tech / ops Q&A; no ads, no politics |
| 📧 Business / Support | `jideilvluoqun@gmail.com` | Enterprise support, custom integration, deployment consulting |
| 🔒 Security reports | `jideilvluoqun@gmail.com` | Private disclosure, see [SECURITY.md](SECURITY.md) |

**Mirrors**: Gitee primary [gitee.com/xhpmayun/hivemtk](https://gitee.com/xhpmayun/hivemtk) (faster in China) · GitHub mirror [github.com/xiaofang142/hivemtk](https://github.com/xiaofang142/hivemtk)

---

<div align="center">

⭐ **Star / Watch to follow along**

**All Channels · True AI Autonomy · Data Stays in Your Environment**

Made with ❤️ by HiveMtk Team

</div>

---

<div align="center">

### We compromised with life.

<sub>Fully open source, no funding, no paywall — but servers and API calls still cost money.<br>So we took one sponsor slot. Nothing removed, nothing locked, still AGPL-3.0.</sub>

<br>

<a href="https://www.ipwo.net/?ref=githubhivemt" target="_blank">
  <img src="docs/ads/ipwo-github-banner.jpg" width="100%" alt="IPWO Residential Proxies · 195+ regions · Rotating / Static / Unlimited">
</a>

**IPWO Residential Proxies** — residential IP resources across **195+ countries and regions** for overseas social media operations and cross-border marketing.<br>
Rotating, static and unlimited plans, multi-protocol ready: multi-region access, market research and overseas business scenarios.

Free trial on rotating proxies · static proxies from **¥9.9 / month / IP** · promo code **`0200`**

<a href="https://www.ipwo.net/?ref=githubhivemt" target="_blank"><b>→ Explore IPWO residential proxies</b></a>

</div>

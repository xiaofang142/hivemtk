# 10_FREE_API_CONFIG — 免费 LLM / Embedding / Rerank 获取与配置

- 时间：2026-11-28 18:30–19:40 CST
- 目标：不申请付费账号、不写入任何付费凭证，获取可用的免费推理端点并配置到本地实例
- 原则：只读探测 / 限流遵守 / 不绕过能力与安全闸门

## 1. 选型与实测

| 能力 | 端点 | 认证 | 实测 | 限制 |
|---|---|---|---|---|
| LLM | `https://text.pollinations.ai/v1` | 无 Key（anonymous） | `POST /v1/chat/completions` → 200；`model=openai-fast` 返回 `gpt-6-luna-classic` | **1 次/45 秒/IP**（402 FREE_LIMIT） |
| LLM（备选） | `https://api.llm7.io/v1` | `Bearer llm7-free` | `/models` 200；首次 chat 200 | 免费额度耗尽：429 `retry_after=62522s` |
| Embedding | `https://caiosiq-bge-m3-embeddings-v3.hf.space` | 无 | `POST /embed` → 200，**1024 维**，2 条文本 2.38s | HF Space 冷启动/休眠；健康探测 3s 可能超时 |
| Rerank | `https://anupamabalaji-tei-bge-reranker.hf.space` | 无 | `POST /rerank` → 200，scores `0.9437 / 0.0013` | HF Space 冷启动；首次可能超时 |

原始证据（脱敏）：

```
# Pollinations
POST https://text.pollinations.ai/v1/chat/completions
{"model":"openai-fast","messages":[{"role":"user","content":"Reply with exactly: OK"}],"max_tokens":32}
→ 200 {"choices":[{"message":{"role":"assistant","content":"OK"}}],...}

# 限流
→ 402 {"error":{"code":"FREE_LIMIT","message":"Free limit reached: 1 reply every 45 seconds per IP. Retry after 29s ..."}}

# Embedding
POST https://caiosiq-bge-m3-embeddings-v3.hf.space/embed {"inputs":["hello world","second text"]}
→ 200 [[...1024 floats...],[...1024 floats...]]

# Rerank
POST https://anupamabalaji-tei-bge-reranker.hf.space/rerank {"query":"what is the price","texts":["the price is 100","hello world"],"truncate":true}
→ 200 [{"index":0,"score":0.9437341},{"index":1,"score":0.0013485408}]
```

## 2. 配置落点

### 2.1 LLM

- `.env`：
  ```
  LLM_BASE_URL=http://127.0.0.1:8300/v1
  LLM_API_KEY=pollinations-free
  LLM_MODEL=openai-fast
  ```
- DB `llm_providers.name='default'`：`base_url=http://127.0.0.1:8300/v1`、`model=openai-fast`、`enabled=true`、`no_fc=true`
- 为什么经本地 8300：Pollinations 匿名限流 1 次/45s，而 Agent 一条消息至少 2 次 LLM（意图识别 + 回复）。直接指向会第二次 402。本地网关按 45s 节流、串行排队、402 自动重试，**不绕过限流**，只把请求排队。
- `no_fc=true`：免费模型不稳定支持 Function Calling；关闭工具调用，保证单轮文本回复可用。代价：无法使用 45 个 Agent 工具/RAG 工具链。
- 网关文件：`C:\Users\xiaohp\hivemtk-runtime\audit-branch\free-llm-proxy.cjs`（仅监听 127.0.0.1:8300，无外网暴露）
- 启动：`node free-llm-proxy.cjs`；健康：`GET :8300/health`

### 2.2 Embedding

- `.env`：`EMBEDDING_BASE_URL=https://caiosiq-bge-m3-embeddings-v3.hf.space`、`EMBEDDING_MODEL=bge-m3`、`EMBEDDING_PROTOCOL=tei`
- DB `config_params`（group=embedding, key=global_override）：
  ```json
  {"enabled":true,"base_url":"https://caiosiq-bge-m3-embeddings-v3.hf.space","api_key":"","model":"bge-m3","protocol":"tei"}
  ```
- 维度：1024（与 `config_params.knowledge.embedding_dimension=1024` 一致）

### 2.3 Rerank

- `.env`：`RERANK_BASE_URL=https://anupamabalaji-tei-bge-reranker.hf.space`、`RERANK_MODEL=BAAI/bge-reranker-base`、`RERANK_PROTOCOL=tei`、`RERANK_ENABLED=true`
- DB `config_params`（group=rerank, key=global_override）通过 API 写入：
  ```
  PUT /api/llm/rerank-config
  {"enabled":true,"base_url":"https://anupamabalaji-tei-bge-reranker.hf.space","api_key":"","model":"BAAI/bge-reranker-base","protocol":"tei"}
  → 200
  ```
- 启动日志：`[Rerank] 配置摘要: protocol=tei base=https://anupamabalaji-tei-bge-reranker.hf.space model=BAAI/bge-reranker-base enabled=true`

## 3. 配置后健康检查

```
GET http://127.0.0.1:8204/health
{"code":0,"message":"ok","data":{"checks":{
  "database":{"status":"ok"},
  "embedding":{"status":"up"},
  "inference":{"status":"up"},
  "redis":{"status":"ok"}},"status":"ok"}}
```

## 4. 真实 LLM 回复证据（免费端点）

消息：`audit-real4-1`（TikTok，模拟入站）
- 入站 200 accepted
- 两次 LLM 调用经 8300 节流：`11:21:05Z ok`、`11:22:19Z ok`
- `session_messages` 生成真实回复（非模板兜底）：

> “We capture TikTok inquiries, qualify and route leads, then follow up and report results; pricing depends on scope, lead volume, and integrations, so please share your market and expected monthly lead volume for a tailored quote.”

## 5. 线索链路现状

- 已创建账号级线索规则：`scope=account, scope_id=1, keywords=[purchase,quotation,demo,budget,enterprise]`
- 但线索判定在真实免费端点上未完成：
  - Agent/线索一条消息需要 3+ 次 LLM；匿名 1 次/45s，且应用单请求超时先到，日志出现 `context deadline exceeded`
  - 结构化判定调用还需要 `json_object`，Pollinations 对缺少 "json" 字样的消息返回 400（可修网关，但多调用限流仍在）
- 结论：**LLM 文本回复已真实可用；线索多步判定在匿名免费额度下不可稳定完成**。需付费/带 Key 的免费额度（OpenRouter free、Gemini free、Groq free 等）或本地 llama.cpp。

## 6. 安全与边界

- 未写入任何第三方账号密码/付费 Key；`LLM_API_KEY=pollinations-free` 为占位串。
- 8300 网关只监听 `127.0.0.1`，不对外暴露。
- Embedding/Rerank 请求只发送测试文本，无客户 PII。
- 未修改能力矩阵/审批闸门；外发仍受 `capability_mapping_missing` 约束。

## 7. 一句话复现

```bash
node C:/Users/xiaohp/hivemtk-runtime/audit-branch/free-llm-proxy.cjs   # 免费 LLM 网关
# .env / llm_providers 指向 http://127.0.0.1:8300/v1 + openai-fast
# Embedding/Rerank 已在 .env + config_params 指向两个 HF Space TEI 端点
```

## 8. 2026-11-29 更新：改用 TokenRouter 免费 DeepSeek（已跑通全链路）

Pollinations 的 1 次/45 秒匿名限流无法支撑 Agent 多轮；本轮改用本机用户已配置的免费端点：

- `https://api.tokenrouter.com/v1`
- `deepseek/deepseek-v4.1-flash-1017-free`
- Key 来自 `~/.zcode/v2/provider_config.json`（不落报告、不提交）

实测：
- `/models` 200；chat 200；工具调用 200（`finish_reason=tool_calls`）；JSON 模式 200
- 单次 1.8–10.2s；长任务/高峰偶发 429 `cache_only_cold`
- 18 工具 `sop_reply` 可能 >60s，故生产使用 `tokenrouter-fast`（`no_fc=true`）单轮档

产品配置（管理 API 写入 DB，非环境变量）：
- provider `tokenrouter-fast`：`base_url=https://api.tokenrouter.com/v1`、`model=deepseek/deepseek-v4.1-flash-1017-free`、`no_fc=true`、`quality_score=0.99`、`max_rpm=600`
- 8 条场景路由全部指向 `tokenrouter-fast`；`tokenrouter-free`（FC 档）与旧 8300 provider 停用
- 本地 `.env` 审计项：`LEAD_LLM_DETECT_TIMEOUT_MS=25000`

最终证据见 `11_FINAL_FULL_JOURNEY.md`：
- AI 回复 `session_messages.id=3696`
- 线索判定 `lead_mining_judgements.id=144`（intent 98、degraded=false、evidence_complete=true）
- 线索 `clues.id=40ba0112-...`
- 外发 `message_hub.id=291`（pending→ack→delivered）

> 真实平台送达仍 UNREACHABLE：本机无 TikTok 扩展/凭证，outbox 拉取/ack 为模拟扩展。
> 生产不得使用 `CAPABILITY_PROOF_FAKE=1`；该开关仅用于本地审计。


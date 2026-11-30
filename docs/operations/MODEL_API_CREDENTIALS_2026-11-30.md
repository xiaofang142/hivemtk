# 模型 / Embedding / Rerank API 凭证与配置（2026-11-30）

> 敏感信息：本文件含真实 API Key，仅供运维/开发内部使用，**不得提交到公开仓库或外发**。
> 用途：避免凭证丢失；记录已写入本地与生产 `config_params`（group/key = `*.global_override`）的配置。

## 1. Embedding（硅基流动 SiliconFlow）

| 项 | 值 |
|---|---|
| Base URL（写入 DB 的 base_url） | `https://api.siliconflow.cn/v1` |
| API Key | `sk-dvvdmalkyctxxfwiitwiyvunqiuzfykbearifulvkmmvldvo` |
| 模型 A（已配置） | `BAAI/bge-large-zh-v1.5`（1024 维） |
| 模型 B（备选） | `BAAI/bge-m3`（1024 维） |
| Protocol | `openai` |
| Request dimensions | `0`（不发送 `dimensions` 参数；硅基流动对 bge 系列不接受该参数，发送会报 `parameter is invalid`） |
| 存储维度 | 1024（pgvector `vector(1024)` 硬约束） |

已配置到 DB（embedding.global_override）：
- 本地：模型 A
- 生产：模型 A

备选模型 B 未写入 DB，如需切换，将 `model` 改为 `BAAI/bge-m3` 并保持其余字段不变。

## 2. Rerank（硅基流动 SiliconFlow）

| 项 | 值 |
|---|---|
| Base URL（写入 DB 的 base_url） | `https://api.siliconflow.cn/v1` |
| API Key | `sk-elrjoprdrakzutyixcuprfemdiwscdqmdgtrtjogcxkylmvv` |
| 模型（已配置） | `BAAI/bge-reranker-v2-m3` |
| 不可用模型 | `BAAI/bge-m3`（硅基流动返回 `Model does not exist`，bge-m3 不是 rerank 模型） |
| Protocol | `openai` |

已配置到 DB（rerank.global_override）：
- 本地 / 生产：`BAAI/bge-reranker-v2-m3`

## 3. LLM（商汤 SenseNova）

| 项 | 值 |
|---|---|
| Base URL（写入 DB 的 base_url） | `https://token.sensenova.cn/v1` |
| API Key 1 | `sk-aBq5ujZnVkh1ICZpYkCVCgrTNrhIthzS` |
| API Key 2 | `sk-PijVhMgCnJ5TJF2oBe3OLkS1ferc3SwT` |
| 可用模型（/v1/models 返回） | `deepseek-flash`、`sensenova-6.8-flash-lite`、`sensenova-u1.5-lite`、`sensenova-6.8-flash`、`kimi-k3`、`glm-5.3` |
| 不可用模型 | `sensenova-u1.6-lite`（账号模型列表不包含，返回 `engine is not available temporarily`） |
| API Type | `openai` |

已配置到 DB（llm.global_override）：
- 本地 / 生产：`deepseek-flash` + API Key 1

说明：
- API Key 2 对 `deepseek-flash` 触发 `RateLimitExceeded.EndpointTPMExceeded`，仅作为备用 Key。
- `sensenova-u1.6-lite` 不存在，建议改用 `sensenova-u1.5-lite` 或 `sensenova-6.8-flash-lite`。

## 4. 代码兼容性结论

- Embedding：硅基流动 base_url 必须写 `https://api.siliconflow.cn/v1`（代码会补 `/embeddings`）；**不能**把用户提供的 `https://api.siliconflow.cn/v1/embedding` 原样写入，否则会拼成错误路径。`dimensions` 必须为 `0`（不发送），硅基流动对 bge 系列不接受 `dimensions` 参数。
- Rerank：base_url 写 `https://api.siliconflow.cn/v1`，代码补 `/rerank`；协议 `openai`，请求体 `{model, query, documents}` 与硅基流动兼容。
- LLM：base_url `https://token.sensenova.cn/v1`（已带 `/v1`），代码补 `/chat/completions`；API type `openai`。模型名必须来自 `/v1/models` 返回列表。

## 5. 变更记录

- 2026-11-30：新增本文件；本地与生产 `config_params` 的 `embedding.global_override` / `rerank.global_override` / `llm.global_override` 已更新为上述配置（API Key 已按对应环境 MASTER_KEY 加密落库）。

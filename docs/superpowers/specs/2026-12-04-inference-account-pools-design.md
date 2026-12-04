# LLM、embedding、rerank 多账号池全链路设计

日期：2026-12-04。状态：调研与设计稿，轮换机制尚未实施或发布。产品代码基线 `dd9c0faab`，平台代码基线 `c877200`；本节源码事实对应这两个固定基线，生产回读另列时间与证据。

## 1. 用户目标与本轮交付

用户要求：“所有可用账号配置到线上”“同类账号需要完成轮换机制，429 自动降级，429 时间过了又加入轮换池”，同时覆盖平台账户、用户账户以及 LLM、embedding、rerank，并明确“先调研链路，设计方案”。本轮交付调用链事实、推荐方案、实施顺序和验收标准；本轮没有修改业务代码、增加依赖或写入生产配置。

保留先前“只要 DeepSeek”的 Discovery LLM 范围。embedding 和 rerank 必须按各自能力单独验证，不能把聊天模型目录当作这两类服务可用的证据。平台既有其他租户及已购模型不在本次删除范围。

成功标准：所有通过对应业务资格验证的账号都能纳入所属池；连续请求真正分散到多个有容量的账号；429 后及时切换兼容账号，期限届满后受控恢复；多实例总并发、RPM、TPM 不超配额；不串租户、不隐式改变计费方、不因重试重复扣费或重复执行工具。

## 2. 账号现状与证据边界

| 核验项目 | 已确认事实 | 不能据此推断 |
| --- | --- | --- |
| Discovery 候选 | 历史清单 23 个，均读取过目录并尝试过 DeepSeek 调用 | 23 个当前都能完成业务请求 |
| 短调用 | 20、21、22、23 有 HTTP 200 且有效 JSON 的历史证据 | 四个都通过完整摘要和并发验收 |
| 完整摘要 | 21 的 DeepSeek 成功；20、22、23 在后续完整摘要测试为 502 | 历史 502 等于永久失效 |
| 限流 | 16:44:55 的 23 账号 DeepSeek 批测均为 429；18:47/18:48 线上群聊、单聊成功 | 可永久停用全部账号，或可保证持续可用 |
| 最新线上配置 | 22:48:10+08 只读事务确认 20–23 四个 provider 启用，均为 DeepSeek、`source=self`、`tenant_id=1`；旧四渠道启用数为 0 | tenant 1 的凭据可供任意租户共享 |

原同步的八条路由主账号为 21，备用条目为 20；账号数组包含 20–23。配置存在与自动轮换是两件事，当前尚无完整账号轮换与限流恢复机制。历史同步、发布及成功 trace 见[同步记录](../../operations/discovery-deepseek-sync-20261204.md)。本轮只读回读的脱敏证据名为 `inference-pool-design-production-readback-20261204.json`，保存在批准的本地证据目录。

“所有可用账号上线”按如下规则落实：导入 23 个候选的不敏感标识和受控凭据引用，按能力验证；成功者全部配置入池，暂时 429 者保留候选身份并预约恢复验证，认证失败者隔离。每个账号记录时间、能力、模型版本、HTTP 状态、业务断言及 trace；不能把未经验证的其他 19 个账号标为可用。当前未发现可调用的 Magpie 账号连接器，后续资格验证必须使用经授权的账号来源；不在提示词、文档、脚本参数或日志中复制凭据。

## 3. 已有共用模块的缺口

源码链接相对本产品仓根；平台代码位置在后文标为平台仓路径。

| 位置 | 当前行为 | 影响 |
| --- | --- | --- |
| [providerpool/pool.go](../../../user-server/internal/aiagent/providerpool/pool.go) `Acquire:72` | 进程内轮询，只调用 QPS limiter；release 是空函数 | 没有实际并发槽、完成反馈、429 冷却与恢复 |
| 同文件 `NewGlobalLimiter:55`、`redisLimiter.Allow:162` | Redis GCRA 错误放行，内存回退是另一种固定窗口语义 | Redis 故障可能使所有实例超发 |
| [llm_global_config.go](../../../user-server/internal/aiagent/llm/llm_global_config.go) `LLMProviderAccount:38` | 有 QPS、Burst、MaxConcurrency、Weight；AccountID 为地址加模型 | 不同密钥可撞身份，声明了容量不代表已经执行 |
| 同文件 `GetGlobalLLMOverride:140` | 使用 Background 读取全局默认 | 不能凭调用者 ctx 自动实现租户账户隔离 |
| [config_param_tenant_scope.go](../../../user-server/internal/service/config_param_tenant_scope.go) `81–83` | 三个 global_override 明确是部署级平台默认 | 必须定义默认凭据的归属和使用授权 |
| [rate_limit_error.go](../../../user-server/internal/aiagent/llm/rate_limit_error.go) `28` | Retry-After 只解析整数秒；错误可携带原始上游正文 | 缺 HTTP-date 和规范化分类，也需避免错误正文进入日志 |
| [providerpool/pool_test.go](../../../user-server/internal/aiagent/providerpool/pool_test.go) `18` | 轮询重复只记录日志，没有使测试失败 | 现有测试不能证明持续公平轮换 |

### 3.1 产品 LLM 完整链路

主链为业务服务 → `Dispatcher.Dispatch` 场景候选 → 租户可见性/健康/RPM → `providerWithGlobalOverride` → `callProvider` → `GenerateWithTools` → 直连 HTTP 或产品 `LLMProxyClient`。当前全局投影只使用顶层凭据，忽略 accounts，并强制有效来源为 self、TenantID 为 0；因此不同的主备 provider 名可能实际调用同一个账号。这是“四账号已配置但不能真实轮换”的直接原因。

| 入口/环节 | 源码位置与本轮确认 | 必须处理 |
| --- | --- | --- |
| 主 Dispatch | [dispatcher.go](../../../user-server/internal/aiagent/llm/dispatcher.go) `174–200,298–465` | 从“投影顶层凭据”改为执行时解析所属账号池；先固定归属和来源，不能替换租户 BYOK 或平台代理 |
| 实际执行与多模型 | [dispatcher_dispatch.go](../../../user-server/internal/aiagent/llm/dispatcher_dispatch.go) `177–443,571–621` | `DispatchMultiModel` 缺普通路径的租户/RPM 闸门；统一执行 seam，并为多路请求分配子预算 |
| fan-out | [dispatcher.go](../../../user-server/internal/aiagent/llm/dispatcher.go) `604–707` | 直接 callProvider，跳过普通投影、健康/RPM 记录；所有并发分支仍须占用同一个共享池容量 |
| 默认配置 | [llm.go](../../../user-server/internal/aiagent/llm/llm.go) `639–682` | 每次新建池，用 Background 获取后丢弃 release；不能在取得配置时提前占槽并立即失去生命周期 |
| 传输与错误 | [llm.go](../../../user-server/internal/aiagent/llm/llm.go) `472–584` | 5xx/部分网络错误先同账号最多三次，再叠加候选/结构化/业务重试；统一实际尝试总预算 |
| 现有冷却 | [provider_failover.go](../../../user-server/internal/aiagent/llm/provider_failover.go) `400–473,516–669` | 按 provider 名，部分本地无状态分支先返回而未查 Redis；到期无单探测，探活 /models 不能证明推理恢复 |
| 平台错误 | [llm_platform_proxy.go](../../../user-server/internal/aiagent/llm/llm_platform_proxy.go) `41–101`、[llm_proxy_client.go](../../../user-server/internal/platform/llm_proxy_client.go) `144–208` | 429 被折叠为普通错误；409 outcome_unknown 的错误映射不能落入普通继续候选分支 |
| 直接路径 | [rag.go](../../../user-server/internal/aiagent/rag/service/rag.go) `126–204`、[search_probe.go](../../../user-server/internal/geo/service/search_probe.go) `213–363` | RAG、客服和内容生成的直接 LLMService，以及 GEO 直连/代理探针都须接入；只改 Dispatcher 不完整 |
| 管理测试 | [llm_routing.go](../../../user-server/internal/service/llm_routing.go) `525–557,646–705` | 当前测试注册凭据，不等于测试全局投影后的有效凭据；测试模式改为请求局部状态并走限额 |
| 缓存 | [dispatcher_cache_scope.go](../../../user-server/internal/aiagent/llm/dispatcher_cache_scope.go) `15–81` | 现有指纹未含全局覆盖；纳入有效 owner/profile/配置 revision，不能让旧全局模型结果继续命中 |

provider 注册表当前按 Name 全进程索引，数据库读全部租户；普通路由主要来自默认租户。可见性会将默认租户/租户 0 视为公共，缺租户也可能放行；全局覆盖再把有效 TenantID 清为 0。迁移必须审查并显式保留合法共享授权，不能拿现有默认可见性当作账号池的权限模型。租户 CRUD 已有按归属过滤与 Source 保留，应继续沿用并补齐执行路径。

本轮未找到 `LocalLLMClient`、`DispatchWithFailover` 和 `DecisionTree.ExecuteWithFallback` 的生产装配调用点，不能把这些备用实现算作已经接通。通用 GenerateWithTools 发送 Stream=false；销售已有先生成完整回复再分段输出的实现，未确认供应商 token 流式生产路径。首期按完整上游调用持有租约，同时将真实流式/工具事件后的禁止透明重放写入契约，防止未来接线破坏约束。

### 3.2 embedding、索引与 rerank 完整链路

查询主链为知识检索入口 → RAG 配置解析 → HybridSearcher → embedding → 向量/关键词融合 → rerank → 业务答案。入库主链为知识导入/重建任务 → 切块及可选上下文增强 → embedding → chunk 仓储。两条链必须解析到同一份索引空间配置，不能各自读取当时的全局默认。

| 入口/环节 | 源码位置与本轮确认 | 必须处理 |
| --- | --- | --- |
| 默认账号选择 | [embedding.go](../../../user-server/internal/aiagent/llm/embedding.go) `184–255`、[rerank.go](../../../user-server/internal/aiagent/rag/retrieval/rerank.go) `228–282` | 在配置 getter 新建池、选择账号；失败可落回文件/默认配置。改为实际 HTTP 尝试时 Acquire，配置读取和缓存命中不能消耗上游配额 |
| embedding HTTP | 同 embedding 文件 `293–403,442–451,521–635` | 同凭据重试、错误字符串匹配 429，丢失限流头和用量；各子批次分别占槽，保留索引映射并核验回包 |
| rerank HTTP | 同 rerank 文件 `638–804` | 同凭据处理 429/5xx/网络错误，状态错误缺头部；统一单次 Adapter 和规范化错误，校验索引唯一及分数有限 |
| 在线与批量容量 | 同 embedding 文件 `88–152,266–365` | 已有 online/batch semaphore，但生产 Embed/EmbedWithSource 走 online，未找到 batch lane 装配；后台导入必须显式归入作业预算 |
| 查询与降级 | [hybrid_searcher.go](../../../user-server/internal/aiagent/rag/retrieval/hybrid_searcher.go) `155–342`、[rag_searcher.go](../../../user-server/internal/aiagent/knowledge/service/rag_searcher.go) `160–250` | embedding 失败可关键词降级，rerank 失败可保留融合排序；外层还可能重新向量检索。先记录账号错误再降级，统一整次 deadline 和重试预算，返回退化原因 |
| 知识配置 | [rag_config_rag.go](../../../user-server/internal/aiagent/knowledge/service/rag_config_rag.go) `112–157`、[knowledge.go](../../../user-server/internal/aiagent/knowledge/service/knowledge.go) `349–425` | per-KB 显式 endpoint/key 可绕过全局选择；部分协议/维度依赖默认。将其迁为所属 owner 的显式 pool/profile，不能直接删掉用户专用配置 |
| 工作区与增强 | 同 knowledge 文件 `450–475`、[knowledge_service_contextual.go](../../../user-server/internal/aiagent/knowledge/service/knowledge_service_contextual.go) `30–43` | 工作区查询和 playground 可读全局默认；contextual enhancement 注入全局 embeddingSvc，可能覆盖专用配置生成的向量。必须传递固定 index generation 的空间配置 |
| 协议及空间验证 | [embedding_registry.go](../../../user-server/internal/aiagent/llm/embedding_registry.go) `8–40`、embedding HTTP 同上 | 维度表和 source=tei 不代表空间一致；OpenAI 回包尚缺重复索引、返回模型及有限值完整验证，TEI 实际部署模型也须绑定 revision |
| embedding 缓存 | [cached_embedding_client.go](../../../user-server/internal/aiagent/rag/retrieval/cached_embedding_client.go) `79–160,218–298` | 当前文本哈希会小写及折叠空白，而上游收到原文；模型名和维度不足以分空间。改为实际发送字节与完整空间 profile 的指纹 |
| rerank 缓存 | 同 rerank 文件 `138–206,233–267,401–453` | 缓存缺模型 revision/文档内容版本，部分失败以 nil error 返回原排序。补 profile、内容指纹与显式 degraded 元数据 |

写入接线还包括 `knowledge_service_pipeline.go:168–193`、知识重建 `reindex`、`knowledge.go:412–425`、商户批量导入及旧知识导入的 Vectorizer 路径。实施 M6 须以这些装配点逐项核验，不能只测搜索按钮；重建作业、每个子批次和上下文增强都固定同一空间及路由 revision。

22:55:13+08 的生产只读元数据回读确认 `public.embedding_cache` 已有 `UNIQUE(tenant_id,text_hash,model)`，不能据此宣称现网存在缓存跨租户复用。已确认的缺口是没有向量空间 revision 和实际输入字节指纹；脱敏证据为 `inference-pool-design-cache-schema-20261204.json`。其他缓存、chunk 和检索的租户过滤仍须逐路径回归，不能用这一条索引代替全链路权限验证。

### 3.3 平台代理、额度与扣费完整链路

平台仓位置以下使用仓内路径，不建立指向另一独立仓的相对链接。现有主链为签名与上下文验证 → merchant/tenant → provider/plan → 钱包检查与预占 → 请求 claim → 一次 chat 上游 HTTP → usage/钱包结算。产品通过 `internal/platform/LLMProxyClient` 调用平台；当前 embedding/rerank 为产品直连，尚无对应的平台代理、计划授权和扣费链。这里的“无平台扣费”不代表上游不计费。

| 平台仓位置 | 当前事实或静态风险 | 设计约束 |
| --- | --- | --- |
| `platform-server/internal/router/router.go:175`、`service/llm_proxy_service.go:101–273` | 只有 chat 代理；按输入/输出 token 预占并注入默认 max_tokens，SSE 也整段缓冲 | 新增 embedding/rerank 能力路由及各自计量，不能套用 chat 输出参数 |
| `model/llm_billing.go:55`、`service/llm_billing_service.go:550–589` | 单个 binding 为单 endpoint/model/key；MaxRPM/TPM 仅配置。Upsert 未复制输入 APIType，forward 固定 chat/OpenAI | 迁移为逻辑 provider/profile 到池的引用；先修协议持久化与 Adapter 选择；下发目录继续不含平台密钥 |
| `service/llm_proxy_service.go:273`、产品 SDK | 上游状态/正文返回，但 Retry-After 等头丢失；SDK 与代理 Adapter 未完整保留错误分类 | 两仓错误契约及兼容测试先发布，不能把 429 或 outcome_unknown 当成普通 502 随意重发 |
| `repository/llm_billing.go:917,932` | 已有钱包行锁和数据库共享 claim；不能沿用旧 ADR 断言平台完全没有跨实例防护 | 保留既有事务语义，在实际 claim 上扩展 holder/fencing 与续期 |
| `service/llm_proxy_service.go:69`、`repository/llm_billing.go:932` | claim 期限 60 秒，上游超时 120 秒，未见覆盖整个调用的续期及 holder 校验 | 长请求可能跨 claim 期限；M0 必须先完成 >60 秒重复提交及过期 holder 回报测试 |
| `repository/llm_billing.go:221–390` | 成功结算未将 hold 明确变为 consumed；重复 usage 分支或随后 release 只检查 released | 存在已消费预占可能再释放的静态风险，未在生产做故障复现；先实现互斥终态并用真实 PG 回归 |
| `repository/llm_billing.go:744` | 既有对账主要发现 usage 无交易，不覆盖所有“有 hold、无 usage” | 增加孤儿预占、未知上游结果及结算失败的可恢复账本与对账 |
| `middleware/merchant_auth.go:153`、`middleware/merchant_llm_auth.go:167` | 商户认证已有数据库共享防重放但错误可本地回退；LLM nonce 仍用本地缓存 | 平台多副本上线前明确 fail-closed 共享 nonce 语义，不能只增账号池 |
| `utils/cache/cache.go:25`、平台依赖/部署 | cache 与若干限流为本地内存；未发现已接通的 Redis client、健康门及生产协调依赖 | 本设计选择 Redis 意味着平台新增依赖、配置、权限、健康及部署验收，不能当作现成能力 |

产品镜像同步另有冲突风险：[platform_llm_usage.go](../../../user-server/internal/repository/platform_llm_usage.go) `37` 按 tenant+name upsert，可改变 Source 且保留旧 key；[平台用量服务](../../../user-server/internal/service/llm_platform_usage.go) `109` 的空目录不禁用历史镜像。迁移改用 owner+source+外部稳定 ID，保留既有“同步不覆盖本地 enabled”的修复；空目录与显式撤销事件区分，不能批量误停用户账号。

请求 ID 当前由 merchant、tenant、逻辑 provider、trace/body 等派生；新协议补 capability、执行语义和价格 profile，并保持不依赖物理账号。平台还存在 cached-token 响应头命名与产品 SDK 不一致、claim held 错误映射不明确的兼容缺口，一并列入 M2。平台 playground 的直接 Chat 也接平台池，但使用运维资格预算与审计，不伪造客户扣费。

## 4. 方案选择

| 方案 | 评价 |
| --- | --- |
| 各调用点分别扩展账号数组和重试循环 | 改动看似小，但账号身份、冷却、计费和重试预算继续分散，无法跨请求或跨实例正确协调 |
| 立即把所有 BYOK 和平台请求集中转发到一个新代理 | 能集中调度，但改变用户密钥和内容流向，增加迁移与运维范围 |
| 推荐：统一调度契约，在凭据归属端执行池化 | 产品侧调度本部署获授权的自有凭据；平台侧调度平台持有的凭据。两侧共享状态语义和契约用例，平台调用通过现有签名代理衔接 |

本方案采用第三项。调度不是规避上游限额：同一个项目、组织或配额组下的多密钥共用总限额；无法证明独立额度的 Discovery 账号先归入保守的同一上游组，取得独立配额证据后才拆组。不承诺吞吐随账号数线性增长。

两仓是独立 Go module，禁止互相 import 对方的 internal 包。首期分别在两仓内部实现同一小契约及同一组版本化契约测试向量，避免为本项目立即增加一个新仓库和发布依赖；状态机、错误分类、Redis 脚本摘要及测试向量以协议版本核对。后续是否提取公共 Go 模块由重复维护成本决定，不作为首期前置条件。

## 5. 调度结构与归属

```mermaid
flowchart TD
    Entry[业务请求 / 后台任务] --> Policy[带租户上下文解析路由与计费策略]
    Policy --> Own[本部署自有账号池]
    Policy --> Proxy[已授权的平台计划代理]
    Own --> LocalScheduler[产品侧账号调度模块]
    Proxy --> PlatformScheduler[平台侧账号调度模块]
    LocalScheduler --> OwnUpstream[所属用户的上游凭据]
    PlatformScheduler --> PlatformUpstream[平台持有的上游凭据]
    LocalScheduler --> LocalState[产品调度协调存储]
    PlatformScheduler --> PlatformState[平台调度协调存储]
```

### 5.1 四种身份不能混用

- `credential_id`：不透明 UUID，对应一份加密密钥及其版本，和模型、显示名称、URL 分开。服务端以版本化 HMAC 指纹识别重复凭据，不输出密钥、明文散列或指纹。
- `account_id`：可调度的上游账号与能力配置，引用 credential、兼容性 profile 和一个或多个 quota group。重命名、路由调整和池重建均不改变身份。
- `pool_id`：一组归属、付费来源和兼容能力一致的 account membership；同一账号在多个池中出现仍共享容量。
- `quota_group_id`：上游共同限制的项目、组织、地域或计费主体。LLM、embedding、rerank 若共享总限额，必须绑定同一上级配额组。

去重在服务端进行：同一密钥多个 provider 别名不能多算容量；密钥轮换只增加 credential version，保留账号状态和配额关系。跨 owner 重复密钥不自动合并权限或共享明细，先拒绝重复归属导入，由持有人明确授权后建立共享关系。

### 5.2 平台与用户账户规则

| 请求来源 | 可选择的池 | 付费与授权 |
| --- | --- | --- |
| 租户自有账户 BYOK | 当前 tenant、当前部署或明确授权主体拥有的本地池 | 自有密钥直连，不走平台扣费 |
| 平台购买计划 | 计划及 capability 授权的平台代理池 | 平台保管凭据，校验计划、余额、价格版本及用量 |
| 系统/异步任务 | 创建任务时持久化的 tenant、主体和路由版本 | 缺租户上下文拒绝，不能借 Background 取得其他租户账号 |
| 跨来源备用 | 默认不允许 | 仅在租户已显式开启、预算可用且有审计时，从 BYOK 转平台或反向切换 |

产品中的 `source=self` 只说明现有调用来源，不等于“全平台公共账号”。最新回读的 Discovery 四账号归 tenant 1；迁移时必须保持这一归属，不能因全局 override 曾覆盖其他请求而固化越权。需要共享的部署默认凭据，建立明确的 deployment owner、授权租户集合和不扣平台费策略；没有授权记录则不迁移为共享池。

### 5.3 同类账号的兼容性

| 能力 | 同池及备用池必须满足的条件 |
| --- | --- |
| LLM | 允许的模型族与版本、协议、工具调用、视觉、JSON/结构化输出、流式能力、数据区域、上下文与输出预算；Discovery 首期仍只选 DeepSeek |
| embedding | 提供商、模型及 revision、维度、归一化、输入预处理和向量空间标识全部一致；相同维度不等于同一空间 |
| rerank | 已验证的模型语义、语言、topN、分数约定、文档长度及索引返回格式；不得将不同量纲分数混在同一次排序 |

LLM 输入预算取本次允许的所有候选模型最小预算；若选择后仍不满足能力则提前拒绝，不能让备用模型接收超长请求。embedding 换空间必须新建索引版本、全量重建并原子切换，不能在重试时临时换模型。rerank 缺省可回退到重排前检索顺序，必须返回 degraded 标识；要求严格重排的请求则报错。

## 6. 持久配置与运行状态

持久身份、授权及资格证据保存在 PostgreSQL，短周期配额与租约保存在独立的调度协调存储。不能把每次 Acquire 变成多表写事务，也不能把冷却只保存在单个 HTTP 请求的池对象中。

首期逻辑数据集合如下，物理迁移按两仓已有命名和迁移规范落地：

| 集合 | 必需字段与约束 |
| --- | --- |
| credentials | UUID、owner_type、owner_id、加密 secret、credential_version、指纹版本、启停和审计；owner 内指纹唯一，密钥只允许受控解密 |
| accounts | UUID、credential 引用、协议及 endpoint 引用、capability profile、qualification 状态、revision；引用不准跨 owner |
| quota_groups | UUID、owner、上游组标识、RPM/TPM/并发/QPS 与 burst、限额来源及验证时间；未知配额不能被当成无限 |
| pools 与 members | pool owner、能力 profile、策略版本；membership 的 account 引用、priority、weight、enabled；pool+account 唯一 |
| qualification_runs | account+credential version+profile、测试类型、脱敏结果、trace、观察时间；追加审计，不存请求正文或响应正文 |

账号到配额组为多对多映射。路由仍以既有 scenario / plan 路由为入口，新增 pool reference 和显式 fallback policy，不复制一套互相竞争的路由系统。三种 global_override 通过兼容读取器映射为带 owner 的默认 pool；新注册表成为配置事实源，旧 JSON 只用于迁移期投影与回滚。

PostgreSQL 设计约束：内部高增长审计键用 bigint，外部身份用 UUID；时间用 timestamptz，费用沿用精确数值类型；owner、外键、路由查询及资格历史查询建相应联合索引。外键引用使用包含 owner 的复合唯一键防止错绑；启用账号可用部分索引，审计保留不级联删除。权限由现有五层服务和仓储强制校验；不得声称仅凭 tenant_id 字段或未部署的 RLS 已隔离。实施时提供实际迁移、约束负例和 EXPLAIN 证据，本设计不直接执行 DDL。

向量元数据同步迁移：增加不可变 `vector_space_id` 与 `index_generation`，绑定模型工件/revision、tokenizer、pooling、归一化、任务提示词、截断和投影约定；知识 chunk、重建 job 及每个子批次引用相同空间和文档 revision。查询固定读取当前 generation，向量检索强制相同空间；缓存键为 tenant+space+实际发送输入字节指纹，rerank 为 tenant+profile revision+查询字节+有序文档内容指纹+topN。不同模型账号不能仅因维度相同就共享缓存或索引。

历史向量无法从旧 model/source 字段可靠反推空间，不盲目回填“已验证”。保留旧 generation 供已固定的旧查询路径使用，影子重建独立 generation、golden fixture 与召回回归通过后事务性切换 current generation；失败只切回整套旧 generation，不能混用新旧向量。无法证明一致的旧配置进入待验证状态，允许已声明的关键词降级，不能悄悄改成另一个 embedding 模型。

计费持久化区分 logical request、attempt 与 hold。logical request 保存 owner、能力、价格版本、幂等键及最终状态；attempt 保存独立尝试 ID、物理账号匿名引用、发送/结果证据和供应商成本；hold 具有 held、consumed、released 互斥终态，金额和扣费记录在同一 PG 事务完成。未知结果保留持有状态并进入对账，不用通用 Refund 方法充当可重复调用的尝试补偿。claim、账本和调度租约是不同职责，必须分别持有者校验，不能拿 Redis 容量租约代替钱包事务。

运行态包含：inflight 租约、配额计数/令牌预留、cooldown_until、连续错误次数、半开探测租约、资格版本和调度公平状态。命名空间与业务缓存分离，缓存清理不得抹去冷却和并发占用。所有 key 使用不敏感的稳定 ID。

## 7. 深化调度模块的 Interface

在现有 providerpool seam 扩展为进程生命周期内注入的账号调度模块，调用者不再临时 New 一个池。策略解析、账号选择、配额、状态机和租约都藏在模块 Implementation 内；协议 Adapter 只发送一次上游尝试并返回结构化结果。

Interface 的概念操作为 `Acquire(ctx, SelectionRequest) -> Lease | Unavailable`、`Renew(ctx, Lease) -> result`、`Complete(ctx, Lease, AttemptOutcome) -> result`。这是设计契约，不是本轮新增代码。

- SelectionRequest 带经服务端授权解析的 owner、tenant、capability profile、pool route revision、deadline、逻辑请求 ID、尝试 ID、已尝试账号集合、预计输入/最大输出 token；不接受调用者伪造上游 endpoint、API key 或平台 owner。
- Lease 带租约 ID、账号/凭据版本、配额预留、到期时间和单次尝试的最小调用配置；密钥只在本模块与协议 Adapter 内存中传递，不能放进外部 DTO、trace、错误或日志。
- Unavailable 包含规范化原因、最早可重试时间、是否有兼容备用池。容量不足、冷却、无资格、认证失败和授权拒绝必须区分。
- Complete 记录成功/错误类别、可验证的 Retry-After、实际用量、响应是否开始、取消原因。操作按租约和尝试 ID 幂等，不能重复释放或重复记费；过期回报不能把新 cooldown 清除。

账号配置刷新使用不可变 revision；禁用立即停止新租约，在途请求按撤销级别决定取消或排空。变更 weight 不清空冷却；更换密钥也不清空上游共享配额。所有调用都必须 Complete；进程退出、取消和崩溃通过有界租约回收兜底。

## 8. 选择、公平、配额与并发

### 8.1 一次调度的顺序

1. 在租户上下文中解析策略，先固定计费来源与兼容 profile，再取 authorized members。
2. 排除管理停用、资格不满足、冷却未到期、当前逻辑请求已尝试及能力不匹配的账号。
3. 同 priority 内采用 smooth weighted round-robin：对本次可准入候选累加 weight，选 current_weight 最大者，扣除该集合总 weight；同分先取在途占比低者，再按跨请求持久游标破平。选择及游标更新与容量预留在同一原子操作中，未成功取得租约不推进份额。重新入场权重状态有界重置，不积攒冷却期的“欠账”突发。没有配置差异时等权轮换，不能每请求从第一个账号开始。
4. 原子检查并预留账号及所有上级组的并发、RPM、TPM、QPS/burst；任一不满足不得部分占用。TPM 先按实际输入和最大输出预留，完成后结算，未知用量保守保留至窗口结束。
5. 取得租约后发出一次上游请求，完成反馈状态并释放并发。RPM 按真实已发出的尝试消耗，不因失败免费重置；明确未发送的预留可以退还。

共享平台池先按授权租户的权重/配额分配入场份额，再做账号选择；租户层同样使用有界加权轮询，只对有等待请求且未到租户上限者分配。后台导入有独立低优先级配额及最低保留份额，持续在线流量不能使其永久饥饿，离线空闲份额可借给在线；具体比例由容量验收填写。租户份额与池容量由同一调度原子预留约束，不能靠每实例本地队列声称全局公平。队列只保存有界请求引用，取消和过期立即出队。

### 8.2 多实例与协调存储

产品已有 Redis，可使用专用调度命名空间及 Lua 原子脚本协调。平台必须在实施前落实可用的共享协调依赖与权限，不假设平台已有同样接线。两侧分别维护自己持有的凭据状态；同一凭据不得同时由两个独立调度域发放容量。发现相同上游组跨部署共用时指定一个调度权威，其他端通过它代理调用。

首期采用单一专用协调主节点，使账号、组、租约和租户份额的原子预留在同一调度域执行；关闭未经协调的自动提升，避免异步复制丢失租约后双发。未来迁入 Redis Cluster 时，整个域须使用固定 hash tag，禁止跨槽 Lua，并先完成主节点 fencing 和故障切换验收。按调度域扩容时，仍共用配额的账号不能拆到不同域。脚本使用协调端时间，账号并发由有期限的租约集合计算，持有者 token 匹配后才可续租、释放或结算。

租约覆盖整个上游硬超时及取消清理宽限；长流每租期三分之一续租。续租失败立即取消上游、停止输出和后续工具，但槽位保守保留至原租约与安全宽限结束，避免故障时提前复用槽位。供应商不支持 fencing 时，无法在网络分区中证明远端立即停工，因此严格并发保证以可控请求生命周期为界，必须保留这一残留并发风险并提供观测。

Redis 不可用时共享池停止新发放，返回 coordination_unavailable；不沿用现有 fail-open。只有明确单进程、互斥持有凭据的开发部署可配置同语义内存 Adapter。恢复时先核对冷却和未到期租约，不能简单清空状态再放流。重新部署与常规缓存清理不能重置运行态。

协调实例使用持久化及 noeviction，和可任意清理/淘汰的业务缓存分开；平台部署验收覆盖磁盘、恢复、ACL 和容量告警。调度域在 PG 保存运行 epoch 与暂停状态，客户端连接/重连核验协调实例身份；实例重启、换主或检测到状态缺失时暂停整个域，不能只因 PING 成功就恢复。先核对持久快照、持久化 attempt 与限流证据，确认旧在途和配额窗口已排空且所有已知冷却仍保留，再提高 epoch 放流；无法重建的长冷却继续阻塞。异步复制不提供零丢失承诺，不能据此声称任意故障切换下总并发严格不超限。

### 8.3 建议默认值

以下为本设计选择，可由实施时实测修订，均不是用户给出的上游配额：每逻辑调用最多 3 次实际推理尝试；最多 1 次跨池备用且仍计入这 3 次；在线调度排队最多 min(2 秒，剩余 deadline)，无足够时间则立即返回；后台任务交还原作业队列按最早可用时间重调度。所有账号冷却时返回最早恢复时间，不在 HTTP goroutine 中长时间 sleep。

缺乏上游限额证据的新账号和共享组先使用并发 1、QPS 1、burst 1 的资格验证策略；RPM/TPM 按最保守已知契约填写，完全未知则仅允许运维资格探测，不进入无人值守的生产流量。上线放量必须记录配额来源、token 估算和实测延迟。可用并发近似受 min(账号总并发、共享组并发、RPM×平均延迟/60、TPM×平均延迟/(60×平均 token)) 约束。

## 9. 429 自动降级与恢复

管理 enabled、资格状态、运行态分开。运行态为 ready、cooling、half_open；认证或安全撤销使资格变为 quarantined，余额/长期额度阻塞为 capacity_blocked。后两种不能只因短期冷却定时器到期就重新入场，须经对应账单/额度证据或重新资格验证恢复。

```mermaid
stateDiagram-v2
    [*] --> ready: 已授权且资格通过
    ready --> cooling: 可重试429或连续瞬时错误
    cooling --> half_open: 到期并获得唯一探测租约
    half_open --> ready: 兼容业务探测成功
    half_open --> cooling: 仍429或瞬时失败
    ready --> quarantined: 401/403或凭据撤销
    half_open --> quarantined: 认证失败
    quarantined --> ready: 修复凭据并重新验资格
```

| 结果 | 状态与后续行为 |
| --- | --- |
| 本地容量不足 | 不修改账号健康；选择有容量的兼容账号或返回等待时间 |
| 上游瞬时 429 | 记录账号及上游已指明的组冷却；当前请求立即尝试其他非冷却组/账号 |
| 429 表示余额、日额度或永久 quota exhausted | 转 capacity_blocked/资格隔离，按账单或重置时间恢复；不能每 15 秒重试 |
| 401/403 | 隔离对应凭据或权限范围，告警；不把其他正常账号一并停用 |
| 400/422、上下文过长、协议错误 | 拒绝或修正请求，不盲目换同能力账号重试 |
| 502/503/连接失败 | 有界重试并可短时熔断；只有未暴露输出且重放安全时换账号 |
| 用户取消/超时 | 释放本地租约并记录取消；不自动算成上游账号故障 |

Retry-After 支持整数秒与 HTTP-date，使用可信响应时间/本地接收时间求期限，并防整数溢出。缺失或非法时用 15 秒指数退避，连续同类失败上限 5 分钟，并加非负 0–20% jitter；有合法服务端期限时不得早于该期限。超出自动调度范围的长等待保存为 blocked_until，不把它裁短。多条在途 429 使用 max 合并期限，成功的旧请求不得覆盖更新的冷却。

可信响应若明确是项目/组织/模型总配额则冷却对应组；未知作用域按已登记的最保守共享组处理。一个池有其他独立组可继续，组内多密钥不能绕过共同 429。平台返回给产品的限流信息必须带来源类别和组作用域的匿名标识，不能让产品猜测平台内部账号。

到期只允许一个半开探测租约，其他并发请求继续选择 ready 账号。优先用排队的真实兼容请求探测；没有请求时不周期性烧 token。失败回冷却；成功先以单并发恢复，再按连续成功和剩余配额增至配置容量，恢复不改变 weight、owner 或价格。整池冷却不新增账号、不重置配额。

## 10. 跨层重试与计费契约

逻辑请求 ID 贯穿产品、SDK、平台和供应商调用；每次实际尝试有独立 attempt ID。一次业务调用的重试预算由一个调度权威消费，SDK/HTTP Adapter 不再自己重试 429。产品 BYOK 由产品调度；平台计划由平台内部调度，产品不得在平台池未结束时另起同一请求的备用代理调用。

平台代理需要兼容版本的结构化错误：error_class、retryable、rate_limit_scope、retry_after 或 next_available_at、attempts_consumed、response_started、outcome_unknown、request_id。客户端只信任签名链及服务端派生字段；HTTP 状态和包络 code 都要校验，响应头是兼容补充。原始上游 body 不进入返回错误或普通日志。

M0 先修现有平台 claim 与 hold 终态：claim 以 holder token/fencing version 续租，覆盖整个上游硬期限和结算；旧 holder 不能 confirm/release 新持有者。重复逻辑请求在正在执行时返回明确 in_progress，在结果未知时返回 outcome_unknown 并供状态查询，均不另起上游。结算只允许 held→consumed，释放只允许 held→released，重复操作返回既有结果且金额不变；成功后 release、重复 usage、进程崩溃和 >60 秒调用都必须有真实 PG 反例测试。孤儿 hold 按 attempt 发送证据及上游幂等/状态查询能力对账，不能仅凭本地超时判定未消费。

同一平台逻辑请求只做一次余额预占并绑定价格版本，各尝试只追加成本明细；最终成功按契约结算一次，明确失败退款一次。无法确认是否消费的超时进入 outcome_unknown 和对账，不能立即退款后重发。BYOK 不调用平台扣费；跨来源备用必须先结束/核对上一次计费状态，再按已授权政策新开来源阶段。尝试日志保留逻辑 ID、source、owner、pool、匿名 account、模型与用量，不包含内容和凭据。

计费 profile 显式区分 chat 的输入/输出/缓存 token、embedding 的供应商计量以及 rerank 的 token/请求/文档单位；先以现有计划的合法单位为准，新增单位必须有不可变价格版本和 wallet adapter。没有已配置计量与价格的能力不开放平台收费流量，不推断价格，也不向 embedding/rerank 注入 max_tokens。重试的失败尝试成本由平台尝试账本记录，用户不因切账号而被多扣一次；同一逻辑请求保持已承诺价格 profile，换物理账号不改收费标准。

客户端幂等键在同 tenant+capability+执行语义内绑定请求字节指纹和价格 profile；同键不同请求拒绝，不用不同 trace 绕过。同一请求重发沿用 logical ID，每个传输重新生成 timestamp/nonce 并签名；attempt ID 由持有调度权威生成。产品不能伪造平台内部的 attempts_consumed。错误协议须明确“已知未接受的 429”和“可能已执行”的差异，只有前者可立即换账号；不确定结果不得通过重置预算继续循环。

流式首字节或任何可见工具事件发出后，不透明地切换模型或重放。只在确认零输出且供应商支持安全重放时允许重试；工具执行以原有 action 幂等键和审批记录为准，账号切换不能重新执行已生效动作。后台 embedding 批次对每个输入保留索引映射、文档 revision 和幂等任务键，重试失败子批次不重复写向量。

## 11. 资格验证与上线清单

每个候选按五步进入生产池：来源授权与 owner 证明 → 凭据加密与去重 → capability/schema 检查 → 真实业务完整请求 → 配额内的小并发与冷却恢复验证。资格按 credential version+profile 保存，改模型或改密钥需重新验证受影响能力。

- LLM：DeepSeek 完整摘要、中文结构化输出、流式/工具能力按实际路由需要分别验证；记录完整输入预算及输出使用量。
- embedding：真实批量输入、输出个数/顺序、非空有限值、正确维度和固定空间 golden fixture；查询与入库必须同空间。
- rerank：多文档排序、唯一合法索引、topN、有限分数及已知相关性样本；非法回包不能标成功。
- 限流验证优先用受控本地 Adapter 和真实协调存储故障注入，生产只做已授权、配额内的少量探测，不主动打爆供应商限额。

Discovery 20–23 迁移时保留已配置状态并标明历史证据级别；21 先作为完整摘要验证的首个灰度账号，其余三个重新通过业务验证后提高流量。其他 19 个完整验证成功则全部新增入池；429 保持待恢复，不记录永久失败，也不冒充上线成功。旧四个已停用渠道不因同步或迁移重新启用。

## 12. 分模块实施与验收顺序

每个模块在所属仓独立分支/工作树完成、验证、定向提交、立即合入 master，再做主分支回归；当前模块失败不继续下一模块。先发布兼容的错误协议和后端路径，再启用流量，避免两仓版本不一致。

| 顺序 | 模块与触及范围 | 独立验收门 |
| --- | --- | --- |
| M0 | 平台 claim/hold 终态、孤儿预占对账、共享防重放 | >60 秒重复请求不重发，旧 holder 无法结束新 claim；重复结算/结算后释放余额不变；未知结果不退款重发；多副本 nonce 一次消费 |
| M1 | 账号身份、owner/profile/配额组、资格注册与迁移工具 | 23 候选逐项状态可审计；凭据不泄漏；owner 约束负例；迁移重复执行不增重复账号；旧渠道保持停用 |
| M2 | 两侧错误规范、SDK 透传及单次 HTTP Adapter | 秒/HTTP-date 429、in_progress/outcome_unknown、缓存 token 头与包络错误不丢失；APIType 持久化及协议选择正确；正文脱敏；客户端兼容；SDK 不叠加重试 |
| M3 | 共享状态调度模块及租约/配额/冷却 | 多实例真实存储测试证明总上限、单探测、崩溃回收、幂等完成、Redis 故障停止发放和恢复 |
| M4 | 产品 LLM 所有入口与平台计划接入 | 连续请求实际命中多个账号；直接调用/流式/工具/总结无旁路；DeepSeek 范围、输入预算和租户权限保留 |
| M5 | 平台 LLM 池、新 embedding/rerank 路由与计划计量、镜像同步 | 两租户并发隔离、共享组约束、一次扣费/退款、未知结果对账；不下发平台密钥，不覆盖 BYOK Source/key/enabled；显式撤销与空目录区分 |
| M6 | 产品 embedding/rerank、查询与离线索引、缓存及空间迁移 | 查询/入库/contextual enhancement 固定同一 generation；批次顺序正确，错误先入账再有限降级；在线及后台均有有界等待 |
| M7 | 管理配置与观测、资格验证和逐池灰度 | 同时显示 configured/qualified/ready/cooling/quarantined 数量，全部通过账号纳入；端到端 trace 可对账 |

M0 是扩大平台付费重试与多副本流量的前置，不以池化掩盖现存计费静态风险。M2 在两仓分别落地协议后才进入平台流量灰度；M3 的平台共享协调依赖须完成部署、权限、健康/就绪和恢复验收，否则平台池功能保持关闭。M4 保留兼容的旧 chat 代理读路径，M5 在 M0–M3 通过后启用平台内部轮换与新能力，M6 再接对应代理能力。两仓版本组合与回滚版本写入发布清单。M4/M5/M6 的真实链路清单以本文调用链章节逐项勾验，不允许只改三处 New(pool) 即宣称完成。

## 13. 测试、观测、发布与回滚

测试面包括：同 URL/同模型不同密钥轮换、同密钥多别名共用配额、跨请求公平、按权重份额、租户授权、跨组 fallback、Retry-After 秒/日期/溢出、TTL 边界、时钟偏差、过期成功不清新冷却、唯一半开、配置热更新、重复 Complete、崩溃、长流续租、协调分区/重启/状态丢失与 epoch、两副本并发上限、TPM 预留/实际结算、重试预算、平台幂等扣费与退款、SDK 包络错误、embedding 空间污染及 rerank 退化语义。限流测试使用可控时钟，不用长 sleep；涉及 Lua/PG 的正确性必须有真实 Redis/PostgreSQL 集成测试，单纯 mock 不够。

关键观测：按能力/source/pool 的成功率、排队时长、429 分类、cooldown/half_open、实际在途/限额、配额组余额、尝试放大率、限流后恢复时间、调度存储故障、计费对账差额和知识任务积压。高基数 account/tenant 明细进入受控审计，不将凭据、响应正文或高基数 ID 放进公共指标标签。

灰度顺序：影子调度只计算选择不发额外上游请求 → tenant 1 的 DeepSeek 池 → 平台测试计划 → embedding/rerank 的固定空间池 → 已授权租户分批放量。每阶段比较真实账号分布、总容量、计费、长尾和错误；基线流量与新路径不能同时发出同一业务请求。

开关按能力、owner 和池分开，关闭时排空租约。兼容期保留迁移前加密快照及由新注册表事务性生成的旧配置投影；配置事实源只允许一个写入口，旧写接口转接注册表或明确拒绝，不能双向漂移。回滚前冻结账号/密钥变更，核对投影 revision；只将没有半开/冷却且仍有授权的账号交给旧路径，受限账号继续禁用，不能因回滚清空限流状态。不能安全回退的共享池保持停流，采用修复发布，优先保留权限与配额约束。

首期上线必须提交逐账号资格台账、两仓固定版本、迁移审计、容量配置来源、真实多实例回归和计费对账证据。单条成功请求、仅目录 200、或“账号全部 enabled”均不足以关闭本任务。

## 14. 本设计作出的决定

推荐在凭据持有端调度，保留两仓和现有平台代理；同类池必须同归属、同计费政策、同兼容 profile；429 冷却后单探测恢复；所有共享限额集中约束；跨付费来源 fallback 默认关闭；无配额证据不扩大生产并发；Redis 故障对共享池停止发放；先上线完整后端契约，再按能力灰度。这些是本设计的工程选择，不是已部署事实。

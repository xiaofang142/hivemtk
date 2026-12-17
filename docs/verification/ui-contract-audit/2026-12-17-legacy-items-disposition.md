# 2026-12-17 遗留问题逐项论证与处置闭环

> 用户指令：「1遗留问题全部论证处理，2代码合并主分支，3发布线上，4 线上回归测试」，随后要求「遗留问题逐个头脑风暴调研论证」。
> 本文记录 r8-DEEP 及历轮点验沉淀的全部遗留项的逐项取证、定性、处置与验证。

## 1. 遗留项总表

| # | 遗留项 | 定性 | 处置 | 验证 |
|---|---|---|---|---|
| 1 | kb_connector.go 后端 binding:required 未走链 A | 真修复未上线 | 链 A 补发布 | 见 §2 |
| 2 | EC-07 Guide.vue NavigationFailure 误报 | 已被其他会话修复 | 仅记录 | 见 §3 |
| 3 | B-05 客服会话 URL 试错降级 | 已被其他会话重构消除 | 仅记录 | 见 §4 |
| 4 | C-01 brand-config 域名无格式校验 | 主体已修（26ad8aca4），残余=格式校验 | 本轮修复 f24c3ea82 | 线上回归 PASS |
| 5 | C-04 GEO 平台账号空凭据前端不拦 | 后端已拦核心平台，前端无前置提示 | 本轮修复 f24c3ea82 | 线上回归 PASS |
| 6 | EC-06 /api/monitor/* 慢查询 | 真性能缺陷（message_trace 相关子查询无可用索引） | 复合索引 5609e2687 + 链 A | EXPLAIN 755ms→247ms |
| 7 | D8A-04 流失预测 >20s | 性能特征（无 LLM，纯规则，N 客户×4-6 次 DB 往返串行） | 性能 backlog | 见 §7 |
| 8 | D8A-06 LLM 免费模型空返回 | provider 外部 | provider 侧观察 | — |
| 9 | D8B-03 GEO 自有域引用=0 | 配置缺失（geo_config.domain 空串），前端已有配置入口 | 配置操作（不改码） | 见 §8 |
| 10 | D8B-04 收件箱群卡口径差 | 设计语义（统计按行/列表按群卡） | 可选优化，不修 | 见 §9 |
| 11 | no-record 行（44/45/46/62/99/115/172/203/253/277/280） | 无真实数据/功能未装配 | 仅记录 | — |
| 12 | 环境性 502 窗口（D-03/E-01/E-02/EC-01） | 发布/重启窗口瞬时故障，自愈 | 仅记录 | — |
| 13 | i18n-hardcode 基线债 | 存量债务（棘轮已同步） | 仅记录 | — |

## 2. kb_connector 后端校验补上线（链 A）

r8-DEEP 修复 commit 5fd21145a 含 user-server/internal/controller/kb_connector.go 的 `req.Name` binding:"required"，当时仅发布前端。2026-12-17 07:17 链 A 发布补上：代码 a14de99e3（1 个 user-server 提交），image sha256:9ebfa1baed16…，回滚点 user-server.bak-20261217-071637，schema f587c2ee 未变，健康检查/公网 /api/health/默认口令探针 GREEN。台账 commit 85edf9c67。

## 3. EC-07（Guide.vue 把 router.push 返回值当失败）

已被其他会话修复：commit 26ad8aca4（12-16 17:40）将 system/Guide.vue goTo() 改为
`const failure = await router.push(path); if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) ElMessage.error(...)`，
正确区分 duplicated 且只对真实 failure 弹「操作失败」。master 已含，无需改码。

## 4. B-05（客服会话 4 候选 URL 试错降级）

已被重构消除：commit 8f9b17424（12-14）重写 customerSession 模块——views/customerSession/composables/sessionPages.js 只 import getSessions（唯一端点 /api/customer-sessions），readPage 严格校验信封（code!=0/total 非法/行数不匹配均 throw），无候选 URL 降级逻辑。无需改码。

## 5. C-01（brand-config 域名格式校验，本轮修复）

前置：26ad8aca4 已做主要改善（previewDomain 默认 ''、loadLlms trim、onMounted 配置回填），残余=非法域名格式无前置校验。
修复 commit f24c3ea82（4 文件 +70/-3）：
- views/geo/BrandConfig.vue：新增 `DOMAIN_PATTERN = /^(?=.{1,253}$)(?!-)[a-z0-9-]{1,63}(?<!-)(\.(?!-)[a-z0-9-]{1,63}(?<!-))+$/i` 与 isValidDomain()；loadLlms 先 trim，非法域名 ElMessage.warning(t('navigationContent.brandConfig.domainInvalid')) 直接 return，合法才 loadPreview。
- navigationContent.zh.json + en.json brandConfig 节 +1 key domainInvalid（zh「请输入有效域名，例如 example.com」/ en 同义）。

线上回归 PASS（buildId 0e7c7e9fa，BrandConfig-CrOgw7zI.js md5 MATCH）：填「not a domain」点「生成预览」→ warning toast + 零请求；恢复 example.com → 正常生成预览。

## 6. C-04（GEO 平台账号空凭据前置提示，本轮修复）

后端事实（user-server/internal/geo/service/platform.go）：normalizePlatformCredentials——github→user/access_token（token 落 secret 槽）、wordpress→username/password（endpoint 在 extra）、webhook→url 在 extra；validateAccount 对 github/wordpress/webhook 已 400 拦截，default 类平台可存空凭据。
修复（同 commit f24c3ea82）：views/geo/PlatformPublish.vue saveAccount 前新增 parseExtraCredentials()（JSON 解析容错）+ validateAccountForm()——extra 非 JSON 对象 warning、github 类 secret 空 warning（access_token 落 secret 槽）、wordpress 三段式提示（endpoint 在 extra）、webhook extra 无 url warning。硬编码中文风格与文件一致。前端拦截避免一次必然失败的往返。

线上回归 PASS（PlatformPublish-OKOhf6aL.js md5 MATCH）：GitHub 行配置账号全空保存 → warning「GitHub 平台需要在 Secret/Token 填写 access_token」+ 零请求；WordPress 行全空保存 → 三段式 warning + 零请求。取消关闭净零。

## 7. EC-06（监控链路慢查询，本轮修复）

取证（生产 DB EXPLAIN ANALYZE，user_db）：
- `/api/monitor/*` 7 端点在 user-server/internal/monitor/monitor.go（router.go:504 注册）。sync-gap 查询瓶颈=每行相关子查询 `(SELECT channel FROM message_trace mt WHERE mt.conversation_id = m.conversation_id ORDER BY id DESC LIMIT 1)`。
- 已有单列索引 idx_mt_conv 在完整查询中不被 planner 使用（相关子查询形态 + 统计过期导致误走 pkey backward scan，Rows Removed by Filter=19017/loop，Execution Time 755ms）。
- 验证实验：`CREATE INDEX CONCURRENTLY idx_mt_conv_id_desc ON message_trace (conversation_id, id DESC)` 后 SubPlan 改走新索引（Index Cond 只含 conversation_id，零 filter 移除），**Execution Time 755ms → 247ms**；剩余成本=Parallel Seq Scan message_hub 34k 行 + triad CASE 排序 spill，属可接受范围。

修复 commit 5609e2687（2 文件 +46）：新建迁移 v3_162_0_message_trace_conversation_index_migration.go（CREATE INDEX IF NOT EXISTS idx_mt_conv_id_desc，模式对齐 v3_161_0）+ initial_schema.go 注册。链 A 发布（代码 97bed3511，回滚点 user-server.bak-20261217-075632）：启动日志 "[migration] 同步迁移完成"，migration_records 含 v3.162.0，pg_indexes 确认索引存在，单点子查询 EXPLAIN 0.057ms。台账 commit 4e658e40d。
后续可选：message_hub created_at 部分索引优化 Seq Scan（暂不必需）；stuckRow 同构子查询（monitor.go L254）同样受益。

## 8. D8A-04（流失预测 >20s）——性能 backlog，本轮不修

取证：链路 controller/user_segment.go:251 → RunChurnCalculationForAllCustomers（churn_prediction.go:666）。**无 LLM 调用**——CalculateChurnPrediction 是纯规则四分量加权（inactive/purchaseFreq/orderValue/engagement）。成本根因：
- aggregateCustomerBehavior 全量聚合 customer_events + ListRecentPurchaseEventPayloads 拉 90 天购买事件 payload 在 Go 侧逐行解析 AOV；
- 每客户 Upsert 先 First 查再 Update/Create（2 次往返）+ GetByUserID+CreateChurnWarning（又 2 次往返）→ N 客户×4-6 次 DB 往返串行。

修复方向（backlog，需专项）：a) Upsert 改 ON CONFLICT 单语句；b) 批量 prefetch predictions+warnings 内存比对；c) 异步 job（按钮立即返回 job id，前端轮询）；d) 增量计算（只算 30 天有事件的客户）。前端已有 loading+toast，无需改前端。

## 9. D8B-03（GEO 自有域引用=0）——纯配置操作

取证：citation.go loadClassifyContext own=ExtractDomain(cfg.Domain)，cfg 来自 geo_config 表（每租户一行）。生产 DB 实测 tenant_id=18 的 domain 为空串（competitors 有值）→ 自有域统计=0 根因坐实。
**前端已有完整配置入口**：/geo-tools/config（ConfigOptimizer.vue handleSave）已有 domain 字段 + isValidDomain 校验 + PUT /api/geo/config。用户在该页填官网域名保存即修复，无需改码。可选增强：citation 分析页在 own 为空时提示「未配置官网域」（未实施，属 UX 增强）。
注意：geo_sites（SiteConfig 管理）与 geo_config.domain 是两个体系，勿混淆。

## 10. D8B-04（收件箱群卡口径差）——设计语义，不修

前端 buildInboxListParams 固定 grouped:'true' → 服务端 foldInboxGroupCards 折叠群卡（同一 conversation_id 多 customer 折叠 1 卡），列表按群卡计数；stats 按真实会话行计数。DB 实测 douyin 6 行全有效状态/同租户/未删，差异即群卡折叠。属设计语义（统计=会话数、列表=卡片数）。可选优化（未实施）：群卡显示成员数，或 stats 按折叠口径重算。

## 11. 发布与合并记录

- 前端：f24c3ea82（C-01+C-04）双远端推送，发布 buildId f24c3ea82-1797463599859；线上随后被其他会话更新至 0e7c7e9fa-1797463646765（f24c3ea82 为其祖先，修复在线上）。
- 后端链 A 两次：07:17（a14de99e3，kb_connector 校验补上线）与 07:57（97bed3511，v3.162.0 索引迁移）。
- master 终态：4e658e40d（双远端一致，工作树干净）。

## 12. 后续观察项（不在本轮处置）

- D8A-06：tokenrouter-free-primary 免费模型常返空建议，provider 侧跟进。
- EC-06 残余：message_hub 34k 行 Seq Scan（可加 created_at 部分索引）。
- D8A-04：流失预测异步 job 化（性能专项）。
- no-record 行：依赖真实数据/功能装配（FF_LTC_ORDER_DRAFT_DB 等）。

package migrations

import (
	"context"
	"fmt"
	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

// InitialSchemaMigration 初始版本迁移
// 私域部署: 单租户,无 merchant_id 字段
type InitialSchemaMigration struct {
	db *gorm.DB
}

func NewInitialSchemaMigration(db *gorm.DB) *InitialSchemaMigration {
	return &InitialSchemaMigration{db: db}
}

func (m *InitialSchemaMigration) Version() string {
	return "v1.1.0"
}

func (m *InitialSchemaMigration) Name() string {
	return "初始版本迁移"
}

func (m *InitialSchemaMigration) Description() string {
	return "创建基础表结构"
}

func (m *InitialSchemaMigration) Up(ctx context.Context) error {
	return nil
}

func (m *InitialSchemaMigration) Down(ctx context.Context) error {
	return nil
}

var _ migration.Migration = (*InitialSchemaMigration)(nil)

// MarketingFlowSchemaMigration 营销自动化迁移
type MarketingFlowSchemaMigration struct {
	db *gorm.DB
}

func NewMarketingFlowSchemaMigration(db *gorm.DB) *MarketingFlowSchemaMigration {
	return &MarketingFlowSchemaMigration{db: db}
}

func (m *MarketingFlowSchemaMigration) Version() string {
	return "v1.3.0"
}

func (m *MarketingFlowSchemaMigration) Name() string {
	return "营销自动化"
}

func (m *MarketingFlowSchemaMigration) Description() string {
	return "添加营销流程、触发器、动作表"
}

func (m *MarketingFlowSchemaMigration) Up(ctx context.Context) error {
	m.db.Exec(`
		CREATE TABLE IF NOT EXISTS marketing_flows (
			id BIGSERIAL PRIMARY KEY,
			name VARCHAR(100),
			description VARCHAR(500),
			status VARCHAR(20) DEFAULT 'draft',
			trigger_type VARCHAR(20),
			trigger_config TEXT,
			flow_data TEXT,
			version INTEGER DEFAULT 1,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)
	`)

	m.db.Exec(`
		CREATE TABLE IF NOT EXISTS flow_executions (
			id BIGSERIAL PRIMARY KEY,
			flow_id BIGINT,
			trigger_id VARCHAR(50),
			user_id VARCHAR(50),
			status VARCHAR(20),
			current_node VARCHAR(50),
			execution_data TEXT,
			started_at TIMESTAMP,
			completed_at TIMESTAMP,
			error_message TEXT
		)
	`)

	m.db.Exec("CREATE INDEX IF NOT EXISTS idx_marketing_flows_status ON marketing_flows(status)")
	m.db.Exec("CREATE INDEX IF NOT EXISTS idx_flow_executions_flow ON flow_executions(flow_id)")
	m.db.Exec("CREATE INDEX IF NOT EXISTS idx_flow_executions_user ON flow_executions(user_id)")

	return nil
}

func (m *MarketingFlowSchemaMigration) Down(ctx context.Context) error {
	declineTableDrop(m.Version(), "flow_executions", "marketing_flows")
	return nil
}

var _ migration.Migration = (*MarketingFlowSchemaMigration)(nil)

// RegisterMigrations 注册所有迁移
// 如果检测到重复版本号会 panic（开发期错误，必须立即修复）
func RegisterMigrations(registry *migration.MigrationRegistry, db *gorm.DB) {
	register := func(m migration.Migration) {
		if err := registry.Register(m); err != nil {
			panic(fmt.Sprintf("迁移注册失败: %v", err))
		}
	}

	register(NewInitialSchemaMigration(db))
	register(NewMarketingFlowSchemaMigration(db))
	register(NewUnmultitenantSchemaMigration(db))
	register(NewMerchantIDNullableMigration(db))
	register(NewWecomWebhookFieldsMigration(db))
	register(NewAIAgentSchemaMigration(db))
	register(NewAIAgentExtensionMigration(db))
	register(NewKnowledgeVectorMigration(db))
	register(NewRagHybridMigration(db))
	register(NewSOPExecutorMigration(db))
	register(NewConfidenceMigration(db))
	register(NewRagMonitoringMigration(db))
	register(NewAmountMoneyMigration(db))
	register(NewHumanizeEvaluatorMigration(db))
	register(NewFeedbackLoopMigration(db))
	register(NewAuthSecurityMigration(db))
	register(NewComplianceDEMigration(db))
	register(NewHP1Migration(db))
	register(NewLP1Migration(db))
	register(NewADomainP1Migration(db))
	register(NewShortLinkColumnsMigration(db))
	register(NewMP1Migration(db))
	register(NewLLMUsageRecordsMigration(db))
	register(NewAssetBundleMigration(db))
	register(NewLLMRoutingLogsMigration(db))
	register(NewLLMRoutingLogsExtendMigration(db))
	register(NewAgentAssetBindingMigration(db))
	register(NewUserBlacklistMigration(db))
	register(NewBridgeAccountMigration(db))
	register(NewWorkflowVisualOrchestratorMigration(db))
	register(NewMultilingualI18nMigration(db))
	register(NewMultilingualI18nP13Migration(db))
	register(NewKnowledgeWeightMigration(db))
	register(NewTelegramPollingLockMigration(db))
	register(NewAIPerfFAQSOPLayerMigration(db))
	register(NewAIAgentKBBindingMigration(db))
	register(NewKBUnificationMigration(db))
	register(NewRagSafetyAuditDropMigration(db))
	register(NewRagAlertsDropMigration(db))
	register(NewBridgeChannelNormalizeMigration(db))
	register(NewBridgeChannelUnifyV2Migration(db))
	register(NewBridgeChannelUnifyV3_18_1Migration(db))
	register(NewCustomerSessionUpdatedAtMigration(db))
	register(NewKnowledgeSearchLogProductOptionalMigration(db))
	register(NewDropCdpAutoReplyMigration(db))
	register(NewLiveCodeClickLogsMigration(db))
	register(NewBridgeMetricsMigration(db))
	register(NewCustomerIDStandardizeMigration(db))
	register(NewSoftDeleteMigration(db))
	register(NewEnumOptimizeMigration(db))
	register(NewIntentMergeMigration(db))
	register(NewSessionIDLengthMigration(db))
	register(NewAlertRuleMigration(db))
	register(NewUnifiedIDWidenMigration(db))
	register(NewCustomerOwnerAgentMigration(db))
	register(NewReachTablesMigration(db))
	register(NewSOPTimerSinkColumnsMigration(db))
	register(NewSOPHeatmapIndexMigration(db))
	register(NewEmailSmtpPasswordEncryptMigration(db))
	register(NewSOPExecutedNodesMigration(db))
	register(NewBanditRefluxLogMigration(db))
	register(NewEmbeddingSourceMigration(db))
	register(NewHandoffOutcomeMigration(db))
	register(NewAgentCheckpointMigration(db))
	register(NewChurnScoreMigration(db))
	register(NewGroupGatePolicyMigration(db))
	register(NewAdminPasswordGuardMigration(db))
	register(NewBrowserAutomationMigration(db))
	register(NewBrowserCommandLogMigration(db))
	register(NewBrowserTaskPlatformMigration(db))
	register(NewBrowserAuditRetryTzMigration(db))
	register(NewOperationLogEncryptFieldsMigration(db))
	register(NewBrowserRequireConfirmMigration(db))
	register(NewBrowserWriteLedgerConfirmBudgetMigration(db))
	register(NewBrowserCommandLogOkTriStateMigration(db))
	register(NewMessageHubOutboundPushBudgetMigration(db))
	register(NewBrowserAuditPruneCutoffSourceMigration(db))
	register(NewConfigParamGroupKeyUniqueMigration(db))
	register(NewBrowserTaskCopyTextMigration(db))
	register(NewBrowserProfileHealthMigration(db))
	register(NewBrowserOutreachDedupeMigration(db))
	register(NewBrowserTaskCampaignBudgetMigration(db))
	register(NewBrowserOutreachReceiptMigration(db))
	register(NewFailoverPolicyToConfigParamMigration(db))
	register(NewEmbeddingGlobalOverrideToConfigParamMigration(db))
	register(NewMenuGrantCeilingPruneMigration(db))
	register(NewClueGeoCaptureTypeSplitMigration(db))
	register(NewTenantTableMigration(db))
	// 生产装配点：不得链 .withTables(...)（那是测试专用口子，会把"真库内省"退化成
	// "只处理指定表"）。TestTenantColumnBatchRegistration 钉住这一条。
	register(NewTenantColumnBatchMigration(db))
	register(NewTenantUniqueIndexMigration(db))
	register(NewTenantGlobalEmailUniqueMigration(db))
	register(NewAggregationWatermarkPKMigration(db))
	// v3.62.0：LLM 输入/输出分列计价与 provider 来源（模块化改造 · 任务五）
	register(NewLLMSeparatePricingMigration(db))
	// v3.63.0：tenants 静默合规采集三列
	register(NewTenantInitComplianceColumnsMigration(db))
	// v3.64.0：订阅镜像表
	register(NewTenantSubscriptionMirrorMigration(db))
	// v3.65.0：system_config_kv 租户分域（平台键迁至 platform_config_kv，主键复合化）
	register(NewPlatformKVTenantSplitMigration(db))
	// v3.66.0：站点配置一租户一行；功能开关唯一键降为租户内
	register(NewTenantSiteConfigAndFeatureFlagMigration(db))
	// v3.67.0：摘除浏览器定时触发器的软删残留行（它们占着 (tenant_id, task_id) 唯一键位，
	// 让同一任务再也挂不上新触发器）
	register(NewBrowserCronTriggerTombstonePruneMigration(db))
	// v3.68.0：A/B 实验结果唯一键从 (tenant_id, experiment_id) 恢复为
	// (tenant_id, experiment_id, variant_id)——单列唯一会让多变异实验算不出第二条结果
	register(NewABExperimentResultUniqueKeyMigration(db))
	// v3.69.0：bandit_arms 唯一键从 (tenant_id, arm_key) 恢复为
	// (tenant_id, experiment_id, arm_key)——arm_key 只在实验内唯一
	register(NewBanditArmUniqueKeyMigration(db))
	// v3.70.0：channel_agent_bindings 唯一键加入 chat_id 维度——同一账号下的
	// telegram 群组要能各自建绑定，而 account 级默认仍只允许一条
	register(NewChannelBindingChatIDUniqueKeyMigration(db))
	// v3.71.0：geo_daily_stats 唯一键 (tenant_id, stat_date, engine, intent)——
	// 模型原标签建出的是非唯一索引，ON CONFLICT 在全新库上 42P10
	register(NewGeoDailyStatUniqueKeyMigration(db))
	// v3.72.0：geo_entity_relations 唯一键 (tenant_id, entity_a_id, entity_b_id, relation)
	// ——先按该键去重再建，修复并发抽取写重复关系边；顺带删除 source_doc_id 僵尸列
	register(NewGeoEntityRelationUniqueKeyMigration(db))
	// v3.73.0：geo_index_trackings 唯一键 (tenant_id, article_id, engine)——先按该键
	// 去重再建，保证验证结果幂等写入（原「先 UPDATE 再 INSERT」并发写重复行）
	register(NewGeoIndexTrackingUniqueKeyMigration(db))
	// v3.74.0：geo_keyword_groups 唯一键 (tenant_id, name)——先去重再建，
	// 修复话题聚类并发 upsert 建出同名分组 / Save 复活软删除行
	register(NewGeoKeywordGroupUniqueKeyMigration(db))
	// v3.75.0：站内消息通知模块——建 notification_reads 回执表（平台消息
	// 按人已读），notifications 加 level/source_msg_id/source 列与
	// (tenant_id, source_msg_id) 幂等部分唯一索引
	register(NewInAppNotificationMigration(db))
	// v3.76.0：churn_predictions / customer_rfm 的存量孤儿行（tenant_id=0）
	// 归入默认租户 1 —— 那批行不属于任何租户，谁都读不到，等于隐身；
	// 写入侧已改为按主键定向更新，不再产生新孤儿行
	register(NewTenantOrphanRowRepairMigration(db))
	// v3.77.0：sop_state_memories.session_id 加 NOT NULL（D-6）——
	// 带失败前置检查：存在 NULL 行时报错不执行（处置决定留给运维，不静默删数据）
	register(NewSOPStateMemorySessionIDNotNullMigration(db))
	// v3.78.0：内容安全闸 guard_* 五张表——离线词库（deny/allow）+ 按主体类型
	// （user/merchant）的策略 + 异步审查任务队列 + 审查结论留痕 + 冻结/黑名单处置。
	// 表都是租户表，唯一索引经 tenancyidx 复合化为 (tenant_id, ...)
	register(NewContentGuardMigration(db))
	// v3.79.0：11 张手写 DDL 建表的租户表补 tenant_id 前导索引——
	// 判据是真库索引族里有没有 tenant_id 打头的列，不 grep 模型 tag：
	// tag 只对 AutoMigrate 建的表生效，对手写 CREATE TABLE 的表形同虚设（这 11 张就是这么漏的）
	register(NewTenantLeadingIndexMigration(db))
	// v3.80.0：存量"明文租户段"文件 URL 就地重签——/files 在 on 模式下
	// 只认签名凭证，把租户归属与过期时间搬进 ?s= token、URL 路径里不再出现 tenant_{id}。
	// 不改库形状、不删东西；幂等（签名后的值不再匹配 /files/tenant_<数字>/ 形态）
	register(NewFileURLSignMigration(db))
	// v3.81.0（引用漂移）：geo_citation_snapshots 唯一键 (tenant_id, snapshot_date)
	// ——快照 UPSERT 的 ON CONFLICT 依赖它；模型有意不用 uniqueIndex 标签（同 v3.71.0 教训）
	register(NewGeoCitationSnapshotUniqueKeyMigration(db))
	// v3.82.0（D-9 存储半项）：message_hub 加 platform_msg_id 列 +
	// (platform, account_id, platform_msg_id) 索引；存量行按行键格式回填，
	// 不能无歧义解析的留空（读路径有 platformMessageID 解析兜底）
	register(NewMessageHubPlatformMsgIDMigration(db))
	// v3.83.0（T3 观测报表）：llm_usage_daily 日聚合表（复合唯一索引 = upsert 冲突目标）+
	// llm_routing_logs / platform_llm_usage_records 补 channel、error_class 列 +
	// 存量失败行 error_class 回填 unknown
	register(NewLLMUsageDailyMigration(db))
	// v3.83.1（T1 低置信度回流）：unknown_questions 三表（沉淀/聚类/审核流水，均带 tenant_id）
	// + pg_trgm 扩展与 question GIN trigram 索引（相似归簇）
	register(NewUnknownQuestionRefluxMigration(db))
	// v3.84.0（退款行"原因"格）：payments 加可空 reason 列——
	// 退款行四格（金额/原因/渠道引用/状态）的第四格补齐，refunded 行填渠道退款原因
	register(NewPaymentReasonMigration(db))
	// v3.85.0（P0-2/P0-3/D-8 方案 A）：kb_item_bindings 成员表——知识库与内容
	// （FAQ/SOP/文档）的多对多绑定，UNIQUE(kb_id,item_type,item_id) 租户内唯一。
	// 无回填：存量内容与 KB 的 owner agent 交集≈0，绑定由管理端点显式登记。
	register(NewKBItemBindingMigration(db))
	// v3.86.0（B2 撤回状态格）：message_hub 加 recalled_at / recall_error——
	// 平台撤回通道早已接通，缺的是本地回执，导致重复撤回会重复出网。
	// 无回填：历史行的撤回状态保持"未知"，不猜成"没撤过"。
	register(NewMessageHubRecallMigration(db))
	// v3.86.1（内容审计 2026-10-28 §5-①）：sop_exec_events 去掉 uk_sop_exec_events
	// 唯一约束——与同 attempt 写 started/executed/completed 的路径结构性冲突，
	// 事件流被吞成每 (node,attempt) 一条；改 append-only + 普通复合索引。
	register(NewSOPExecEventConstraintFixMigration(db))
	// v3.86.2（G0 施工卡 schema 补齐）：D02-D05 五新表 + reach_delayed_outbound
	// 租约三列收进正式迁移链——原依赖启动期 AutoMigrate，纯迁移链恢复库缺表缺列
	//（TestReachTablesMigration_UpBuildsModelReadableTables 抓到）。
	register(NewG0SchemaMigration(db))
	// v3.87.0（006-geo-autopilot 审计轮）：geo_autopilot_runs 每租户至多一条
	// running 的部分唯一索引——服务层「先查后插」存在 TOCTOU 窗口，DB 兜底。
	register(NewGeoAutopilotSingleRunMigration(db))
	// v3.88.0（2026-11-09 审计轮 AUD-03）：obs_config.access_key/secret_key
	// 凭据落库加密（enc:v1 AES-256-GCM）——扩列 text 容纳密文 + 存量明文回填；
	// 仓储读写出口统一加解密，双轨（明文/密文）读取兜底。
	register(NewObsConfigEncryptFieldsMigration(db))
	// v3.89.0（2026-11-10 内容重复菜单收口轮）：备份高级版并入备份恢复、
	// 统一消息并入收件箱/客户360 之后，摘掉两节点在 role_menu_permissions
	// 的存量分配行——防未来同名节点静默复权（v3.55.0 收敛迁移同一取舍）。
	register(NewMenuGrantRemovedNodesCleanupMigration(db))
	// v3.90.0（M-2 客户头像链路）：message_hub / inbox_conversations 各加可空
	// sender_avatar varchar(500) 列——桥端提取的客户头像经协议落库、管理台展示；
	// 无回填，历史行头像保持为空（读侧降级为默认形态）。
	register(NewSenderAvatarMigration(db))
	// v3.91.0（PLT-01 刀1 单价落地，合并撞号升版）：llm_providers 加平台套餐单价快照两列
	// （sync 按 plan_code 关联套餐价落列；写入时点算成本，读侧不重算不回填）。
	register(NewLLMProviderPlanPriceMigration(db))
	// v3.92.0（桥接渠道枚举扩容）：channel_type_enum 补 jd/bilibili/weibo/personal_wx/pdd
	// 五值——v3.22.2 建枚举时渠道白名单只有 12 值，2026-11 渠道注册表扩容后运行时会以
	// 这些值写 channel_agent_bindings.channel_type，存量库上被 ENUM 拒写。
	register(NewChannelTypeEnumBridgeValuesMigration(db))
	// v3.93.0（K-4 API 台账轮）：旧 bootstrap 库 knowledge_documents.filename NOT NULL
	// 残留放宽为可空（file_name 空行先回填历史值）——AutoMigrate 只加列不降约束，
	// 存量库上任何文档插入都 23502「保存文档记录失败」。
	register(NewKnowledgeDocumentsLegacyFilenameMigration(db))
	// v3.94.0（资产包全链路审计轮）：asset_bundles 加平台提交回执四列
	// （platform_asset_id/platform_status/platform_review_note/platform_submitted_at）——
	// 提交平台幂等化（复用既有平台资产）且审核状态可回程回显。
	register(NewAssetBundlePlatformRefMigration(db))
	// v3.95.0（资产包全链路审计轮）：asset_bundle_ratings 评分表——
	// 此前 rating/rating_count 无任何写路径，评分只展示不生效。
	register(NewAssetBundleRatingMigration(db))
	// v3.96.0（资产包全链路审计二轮）：生效闸门存量对齐——把已托管（热启用
	// KV="1"）但 status 仍为 draft 的存量包提升为 active，闸门上线不误拦存量商户包。
	register(NewAssetBundleGateBackfillMigration(db))
	// v3.97.0：日志知识库ID兼容字符串，阶段时间可空；历史缺测不回填为实测。
	register(NewKnowledgeSearchObservationMigration(db))
	// v3.98.0（电商店铺五渠道枚举扩容，二次审核）：channel_type_enum 补
	// taobao/douyin_shop/kuaishou_shop/shopee/walmart_us——v3.92.0 同类漂移再演的收口。
	register(NewShopChannelTypeEnumMigration(db))
	// v3.99.0：knowledge_documents 持久化重建尝试计数，支持排障与显式重试审计。
	register(NewKnowledgeReindexAttemptMigration(db))
	// v3.100.0：knowledge_documents processing 状态增加可过期重建租约，支持中断后恢复。
	register(NewKnowledgeReindexLeaseMigration(db))
	// v3.101.0：异步索引与 Reindex 共用 owner claim，token 用于隔离过期 owner 的写入。
	register(NewKnowledgeReindexOwnerMigration(db))
	// v3.102.0：商家 OAuth 尝试和已验证的店铺凭证绑定。
	register(NewMerchantConnectionMigration(db))
	// v3.103.0：商家凭证续期领取和本地吊销状态。
	register(NewMerchantConnectionLifecycleMigration(db))
	// v3.104.0：可信商家订阅、同意代次和持久回调收件箱。
	register(NewMerchantCallbackMigration(db))
	// v3.105.0：回调事件顺序水位与可恢复分页补偿游标。
	register(NewMerchantCallbackInboxMigration(db))
	// v3.106.0：精确动作能力证据与来源店铺映射。
	register(NewCapabilityEvidenceMigration(db))
	// v3.107.0：交易操作/审批/attempt/outbox 与订单资源守卫。
	register(NewCommerceExecutionMigration(db))
	// v3.108.0：营销图版本、绝对等待与节点派发事实。
	register(NewReachExecutionMigration(db))
	// v3.109.0（T014 三粒度线索规则）：每租户一行的 lead_mining_configs 补
	// scope/scope_id，并为每租户回填一条 global 规则（存量配置不丢）。
	register(NewLeadRulesScopeMigration(db))
	// v3.110.0（T021 CRM 统一主数据）：顶层 migrations/093 的 Go 注册入口。
	// 只补三张新实体表 + 合并审计表 + 存量表扩展字段；不重建 companies，
	// 不重复 080/customer.go/clue.go/companies 已建模的来源字段。
	register(NewCRMEntitiesMigration(db))
	// v3.111.0（T034 US2 线索全链路审计）：顶层 migrations/094 的 Go 注册入口。
	// 三路证据 / 判定扩展 / 通知路由三级回退 / 共享上下文 / clues 归档字段。
	register(NewLeadMiningMigration(db))
	// v3.112.0（T063 三步切换收尾）：删除旧 Bridge token 的 KV 字段，
	// 读路径已切渠道识别码（T058）、双写已停用（T061）。
	register(NewDropBridgeTokenMigration(db))
	// v3.113.0（FIX-5 Phase7 回归修复）：customer_id 全链路收敛 VARCHAR(64)。
	// 幂等加宽 093/094 在 045 之后新建的 VARCHAR(36) customer_id 列（OneID JOIN 键，
	// USING 安全转换防截断）；对应顶层 migrations/096_customer_id_widen_varchar64.sql。
	register(NewCustomerIDWidenVarchar64Migration(db))
	// v3.114.0：合并目标标识与 customer_id 主链统一为 VARCHAR(64)。
	register(NewMergedIntoIDWidenVarchar64Migration(db))
	// v3.115.0：SageX 非空安装标识在租户内唯一；重复存量数据 fail-closed。
	register(NewSageXInstallationUniqueMigration(db))
	// v3.116.0：渠道统一数据落地——补齐规范渠道全局行 + 历史旧码归一（幂等）。
	// 对应顶层 migrations/100_channel_code_unify.sql。
	register(NewChannelCodeUnifyMigration(db))
	// v3.117.0（item2）：线索通知耐久 outbox 与独立送达历史；Down 只回滚本 lane 两表。
	register(NewLeadNotifyOutboxMigration(db))
	// v3.118.0：线索批量导入去重的库级唯一兜底——非空且未软删的
	// (tenant_id, type, account) 建部分唯一索引，仓库侧 ON CONFLICT 依赖它推断目标。
	register(NewClueDedupPartialUniqueMigration(db))
	// v3.119.0：内容安全闸——同一主体至多一行生效处置的部分唯一索引。
	// 先把过期未收口的临时行与历史并发重复行收口，再建索引（幂等可重入）。
	register(NewGuardSanctionActiveUniqueMigration(db))
	// v3.120.0（F-S060-01）：browser_sessions 每用户至多一条在途会话的部分唯一索引——
	// RunTask 的「先 count 再 create」在并发下有 TOCTOU 窗口，DB 约束才是收口。
	// 先把历史并发重复在途会话收敛为 failed，再建索引（幂等可重入）。
	register(NewBrowserSessionInflightUniqueMigration(db))
	// v3.121.0：消息发生时刻/自然序号列——上报前冻结的时间与序号是收件箱顺序、
	// AI 回复顺序的唯一权威；存量回填派生序号并标记 seq_derived（幂等可重入）。
	register(NewMessageOrderColumnsMigration(db))
	// v3.122.0：v3.121.0 派生的 last_message_seq 会盖过真实客户端序号；
	// 按 message_hub 最新消息重算，派生值清空、真实值回填（幂等可重入）。
	register(NewInboxOrderNormalizeMigration(db))
	register(NewMessageHubInstallationScopeMigration(db))
	register(NewChannelAccountPolicyMigration(db))
	register(NewPlatformChannelAccountsMigration(db))
	register(NewLeadAnalysisCyclesMigration(db))
	register(NewChannelAccountReplyThresholdMigration(db))
	register(NewReplyMessageBatchesMigration(db))
	register(NewChannelAccountReplyThresholdDefaultsMigration(db))
	register(NewChannelAccountSelfAvatarMigration(db))
	// v3.131.0：员工外部 IM 通知标识（企微 userid / 飞书 open_id / TG chat_id）
	// 落到 system_users；账号级线索规则复制为所绑智能体的 agent 规则（幂等）。
	register(NewStaffNotifyIdentityMigration(db))
	register(NewWeComUserIDColumnMigration(db))
	// v3.133.0：customers.douyin_open_id 加宽到 VARCHAR(128)——抖音 sec_uid 长 76 字符，
	// 原 VARCHAR(64) 让建档 22001，Orchestrator best-effort 静默失败，AI 回复永远发不出。
	register(NewCustomerDouyinOpenIDWidenMigration(db))
	// v3.134.0：全库 customer_id 加宽到 VARCHAR(128)——抖音 sec_uid（76）与群聊会话标识
	// （"group:"+64 hash，70+）都写不进 VARCHAR(64)，下游四表 warn 后丢弃，AI 回复不落库。
	register(NewCustomerIDWidenAllTablesMigration(db))
	// v3.135.0：识别码强制化后，存量平台账号（飞书/企微/TG/WA/QQ）从未建过
	// 渠道账号，回调一律 401。为已开回调的账号幂等补出渠道账号 + 识别码 + 映射。
	register(NewPlatformAccountChannelBackfillMigration(db))
	register(NewDashboardShareExpiryMigration(db))
	register(NewLeadTwoLayerRubricMigration(db))
	register(NewCustomerProfileAgentMigration(db))
	register(NewCustomerProfileTasksMigration(db))
	register(NewAgentQualityPolicyMigration(db))
	register(NewReplyAuthorizationMigration(db))
	register(NewLeadQualificationMigration(db))
	register(NewProfileEvidenceMigration(db))
	register(NewModelDispatchOutcomesMigration(db))
	register(NewAgentFailureReviewMigration(db))
	register(NewLeadSubjectStreamsMigration(db))
	register(NewProfileSubjectBatchesMigration(db))
	register(NewQualitySamplesMigration(db))
	register(NewAssistantActionKeyMigration(db))
	register(NewReplyReceiptBacklogMigration(db))
	register(NewReplyReceiptBacklogFinalizeMigration(db))
	register(NewReplyBatchStaleExpiryMigration(db))
	register(NewWeComPlatformMsgIDWidenMigration(db))
	register(NewLLMRouteMinekuaiFallbackMigration(db))
	register(NewLLMRouteDropInvalidDeepSeekFallbackMigration(db))
	register(NewRemoveServerQuietHoursMigration(db))
	register(NewSupersedeQuietHoursDelayedMigration(db))
	register(NewProfileThresholdDefaultsMigration(db))
	register(NewEmployeeNotifyConfigMigration(db))
	register(NewEmployeeNotifySenderBindingMigration(db))
	register(NewLLMRoutingLogBillingSourceMigration(db))
	register(NewMessageTraceConversationIndexMigration(db))
	register(NewRetentionFiveTablesIndexMigration(db))
	register(NewWeComChannelSplitMigration(db))
	register(NewModelDispatchEvidenceMigration(db))
	register(NewSupplyChainMigration(db))
	register(NewSupplyChainAccountGroupsMigration(db))
	register(NewSupplyChainExtractionResultsMigration(db))
	register(NewSupplyChainAuthorizationIntegrityMigration(db))
	register(NewSupplyChainMatchTaskStatesMigration(db))
	register(NewSupplyChainExtractionContextMigration(db))
	register(NewSupplyChainSubstantiveRevisionMigration(db))
	register(NewRemoveTokenRouterRoutesMigration(db))
	register(NewRequeueIsolatedLeadReceiptsMigration(db))
	register(NewWebDisplayChannelBackfillMigration(db))
	register(NewSupplyChainManualDeliveryReconciliationMigration(db))
	register(NewSupplyChainAccountGroupSnapshotIdentityIndexMigration(db))
	register(NewSupplyChainSchemaRepairMigration(db))
	register(NewSupplyChainOwnerGroupMigration(db))
	register(NewSupplyChainOwnerScopeRebindMigration(db))
	register(NewSupplyChainAgentSystemPromptMigration(db))
	register(NewSupplyChainOutboxClaimLeaseMigration(db))
	register(NewSupplyChainNotificationTemplateCreateActionMigration(db))
	register(NewSupplyChainMatchItemTriggersMigration(db))
	register(NewSupplyChainMenuRestructureMigration(db))
	register(NewSupplyChainPerAgentScopeMigration(db))
	register(NewSupplyChainOutboxDeliveryPartsMigration(db))
	register(NewSupplyChainAgentMatchingPromptMigration(db))
	register(NewSupplyChainExtractionModelTraceMigration(db))
	register(NewSupplyChainInAppTemplateMigration(db))
	register(NewSupplyChainConciseTemplateMigration(db))
	register(NewChannelGroupArchitectureMigration(db))
	register(NewChannelRouteGroupCodeMigration(db))
	register(NewChannelRecoveryGroupCodeMigration(db))
	register(NewChannelExtendedGroupCodeMigration(db))
	register(NewBusinessGroupCodeMigration(db))
	register(NewChannelLegacyBrandCleanupMigration(db))
	register(NewLegacyBrandSchemaDropMigration(db))
	register(NewLegacyBrandColumnsDropMigration(db))
	register(NewBridgeLeadTaskGroupCodeMigration(db))
	register(NewLegacyBrandTablesDropMigration(db))
	register(NewNotificationIdentityStorageMigration(db))
	register(NewLegacyBrandCardTablesMigration(db))
	register(NewDropChannelsTableMigration(db))
	register(NewAdapterAccountsMigration(db))
	register(NewGroupGateTablesMigration(db))
	register(NewSourceChannelNormalizeMigration(db))
	register(NewChannelGroupGovernanceMigration(db))
	register(NewLegacyNotifyFieldsDropMigration(db))
	register(NewChannelGroupLegacyCleanupMigration(db))
	register(NewScopeIdentityRekeyMigration(db))
	register(NewChannelGroupCapabilitySeedMigration(db))
	register(NewReachPipelineChannelMigration(db))
	register(NewReachPipelineMissingChannelMigration(db))
	register(NewHistoricalOutboundPendingExpiryMigration(db))
	register(NewRetentionReceiptsIndexesMigration(db))
	register(NewMessageHubRecoveryIndexesMigration(db))
}

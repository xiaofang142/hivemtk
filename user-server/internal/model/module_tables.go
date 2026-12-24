package model

var coreOwnedTables = []string{
	"system_users", "user_mfa", "login_events", "password_history",
	"password_reset_tokens", "sso_identities", "role_menu_permissions",
	"security_audits", "security_audit_items", "security_alerts",
	"operation_logs", "user_blacklist", "retention_archives",
	"dashboard_templates",
	"alert_rules", "alert_histories", "mcp_credentials",
	"layer_decision_logs", "tool_call_audits", "sync_logs", "saved_views",
	"agent_quality_policies", "agent_quality_receipts", "agent_quality_reviews",
	"agent_quality_samples", "agent_review_verdicts", "agent_work_failures",
	"employee_notify_preferences", "tenant_notify_senders",
	"system_config", "system_config_kv", "config_params", "config_param_groups",
	"config_param_audit_logs", "dictionaries", "feature_flags",
	"feature_flag_audit_logs", "feature_flag_eval_logs", "threshold_policies",
	"tenant_config_params", "tenant_config_param_audit_logs", "platform_config_kv",
	"tenant_edition_settings",
	"obs_config", "platform_accounts", "platform_account_configs",
	"integration_accounts", "integration_templates", "webhook_events",
	"webhook_subscriptions", "webhook_deliveries", "bridge_accounts", "api_logs",
	"merchant_connections", "merchant_callback_subscriptions", "merchant_callback_events",
	"merchant_callback_compensation_cursors", "merchant_callback_resource_watermarks",
	"capability_source_bindings", "capability_evidences",
	"bridge_metrics",
	"email_accounts",
	"bridge_selector_health",
	"bridge_follow_events",
	"tenants", "tenant_modules", "module_sync_logs", "module_orders",
	"tenant_subscription_mirror",
	"market_catalog_entries", "market_entry_orders",
	"llm_providers", "llm_routing_rules", "llm_routing_logs", "llm_usage_records",
	"llm_usage_daily", "llm_routing_audit", "trace_events",
	"upgrade_tasks", "migration_checkpoints", "migration_records",
	"backups", "restore_records", "system_metrics", "visit_logs",
	"aggregation_watermarks", "macros",
	"message_hub", "message", "visitor_ingress_outbox", "ai_reply_recovery",
	"channel_event_audits", "channel_interactions", "channel_route_rules",
	"session_messages", "message_trace", "msg_hourly_summary",
	"notifications", "notification_reads", "web_vital_records", "help_center_test_records",
	"cron_job_leases", "account", "user", "order",
	"channels", "channel_groups", "channel_accounts", "platform_channel_accounts", "channel_account_authorizations",
	"sagex_installations", "sagex_event_receipts",
	"conversation_contexts", "conversation_memberships", "conversation_message_dispositions",
	"message_tombstones", "llm_session_states", "scenario_transcripts", "tool_invocations",
}

var customerOwnedTables = []string{
	"customers", "customer_channels", "customer_events", "customer_tags",
	"customer_tag_assignments", "customer_segments", "customer_rfm",
	"customer_rfms", "rfm_rules", "customer_do_not_contact", "customer_long_term_memory",
	"clues", "clue_scores", "clue_engagement_events",
	"user_tags", "user_rfms", "smlist", "lead_mining_configs", "bridge_lead_tasks",
	"contacts", "customer_merges", "service_providers", "suppliers",
	"lead_mining_hits", "lead_mining_rules",
	"customer_profile_rules", "customer_profile_runs", "customer_profile_tasks",
	"profile_batches", "profile_batch_members", "profile_subject_progress",
	"profile_tag_evidence", "profile_tag_suggestions", "profile_tag_vocabulary",
	"ai_insight_drafts", "business_account_authorizations", "companies",
	"customer_company_relations", "customer_import_jobs",
	"customer_origin_repair_batches", "customer_origin_repair_items",
	"lead_mining_judgements", "lead_mining_notify_routes", "lead_notify_deliveries", "lead_notify_outbox",
	"lead_analysis_scopes", "lead_analysis_receipts", "lead_analysis_cycles", "lead_analysis_effects",
	"lead_demand_evidence", "lead_notice_events", "agent_scheduler_slots",
	"supply_chain_account_group_assignments", "supply_chain_account_group_audits",
	"supply_chain_account_group_snapshots", "supply_chain_account_notification_groups",
	"supply_chain_account_bindings", "supply_chain_agent_revisions", "supply_chain_agents",
	"supply_chain_config_audits", "supply_chain_employee_actions", "supply_chain_extraction_results",
	"supply_chain_item_evidence", "supply_chain_item_projections", "supply_chain_item_revisions",
	"supply_chain_items", "supply_chain_knowledge_facts", "supply_chain_match_pairs",
	"supply_chain_match_scope_audit_events", "supply_chain_match_scope_authorizations",
	"supply_chain_match_item_triggers",
	"supply_chain_match_task_states", "supply_chain_notification_events",
	"supply_chain_notification_recipients", "supply_chain_notification_template_releases",
	"supply_chain_notification_template_revisions", "supply_chain_notification_template_states",
	"supply_chain_outbox_deliveries", "supply_chain_outbox_delivery_history", "supply_chain_outbox_delivery_parts",
	"supply_chain_projection_events", "supply_chain_recommendation_contributions",
	"supply_chain_task_items", "supply_chain_tasks", "supply_chain_trace_events",
	"supply_chain_customer_profile_projections",
}

var inboxOwnedTables = []string{
	"inbox_conversations", "inbox_assignments", "customer_sessions",
	"session_tags", "session_ai_summaries", "quick_replies", "quick_reply_folders",
	"agent_statuses", "customer_service_agents", "csat_surveys", "ai_suggestions",
	"sla_policies", "sla_first_response_at", "sla_escalate_at", "sla_decide_at",
	"sla_violations", "chat_channels",
	"reply_message_scopes", "reply_message_receipts", "reply_message_batches",
	"reply_group_grants", "reply_dispatch_decisions",
}

var knowledgeOwnedTables = []string{
	"knowledge_bases", "knowledge_documents", "knowledge_chunks",
	"knowledge_api_tokens", "knowledge_feedbacks", "knowledge_import_logs",
	"knowledge_openapi_sources", "knowledge_search_logs", "kb_documents",
	"kb_releases", "kb_change_audit_logs", "kb_change_requests",
	"external_kb_connectors", "external_kb_sync_items", "external_import_jobs",
	"faq_entries", "rag_products", "rag_metrics_daily", "rag_query_logs",
	"unknown_questions", "unknown_question_clusters", "unknown_question_review_logs",
	"rag_eval_runs", "rag_eval_questions", "rag_recall_monitor_snapshots",
	"rag_answer_cache",
	"kb_item_bindings",
	"kb_crawler_sources", "kb_crawl_batches", "kb_crawl_pages", "qa_candidates",
	"knowledge_chunk_parents",
	"kb_templates",
}

var assetOwnedTables = []string{
	"local_assets", "local_asset_data", "local_asset_sync_log",
	"asset_bundles", "asset_bundle_version_logs", "asset_bundle_ratings", "script_library",
	"script_versions", "script_exposure_logs", "prompt_ab_tests",
	"prompt_candidates",
	"asset_listings", "asset_versions", "asset_reports", "asset_ratings", "extension_usage_monthly",
}

var aiAgentOwnedTables = []string{
	"ai_agents", "channel_agent_bindings", "agent_kb_bindings",
	"ai_tool_configs", "ai_tool_account_bindings",
	"custom_tools",
	"mcp_servers",
}

var aiSalesOwnedTables = []string{
	"dialogue_memories", "business_memories", "memory_items",
	"intent_records", "intent_examples", "sales_intent_scores",
	"intent_tool_chains",
	"intent_route_daily",
	"intent_catalog",
	"custom_intents",
	"order_change_requests",
	"objection_templates", "sales_personas",
	"sales_champion_profile_snapshots", "champion_baselines",
	"champion_dialogues", "champion_phrases",
	"sop_agents", "sop_templates", "sop_executions", "sop_node_transitions",
	"sop_state_memories", "sop_timers", "sop_outbox", "sop_exec_events",
	"sop_dispatch_claims",
	"confidence_signals", "confidence_calibrations", "humanize_scores",
	"humanize_dimensions", "feedback_records", "feedback_signals",
	"feedback_events", "learning_insights", "bandit_reflux_log",
	"low_quality_samples", "dialogue_eval_runs", "trace_eval_log",
	"dialogue_eval_sets",
}

var reachAutoOwnedTables = []string{
	"reach_pipelines", "reach_jobs", "reach_delayed_outbound", "reach_compliance_log",
	"reach_deferred_outbound", "contact_consent_events", "contact_preferences",
	"contact_consent_identity_links",
	"reach_quota_counters", "reach_quota_reservations",
	"automation_rules", "rule_pending_executions", "optimization_suggestions",
	"workflow_versions", "workflow_executions", "workflow_node_executions",
}

var reachSmsOwnedTables = []string{
	"sms", "sms_unsubscribes", "sms_tracking", "sms_delivery_statuses",
	"sms_number_portability_logs",
}

var reachEmailOwnedTables = []string{
	"email_list", "email_smtp", "email_jobs", "email_tracking_events",
	"email_unsubscribes", "email_job_metrics",
}

var reachSocialOwnedTables = []string{
	"douyin_cards", "douyin_card_activities", "kuaishou_cards",
	"kuaishou_card_activities", "xiaohongshu_cards", "xiaohongshu_card_activities",
	"xianyu_cards", "xianyu_card_activities", "tiktok_cards", "tiktok_card_activities",
	"wechat_accounts", "wechat_messages",
}

var reachLinkOwnedTables = []string{
	"short_links", "short_link_accesses", "live_codes", "live_code_qrs",
	"live_code_qr_stats", "livecode_click_log", "qr_code_click_log",
	"domain_pool", "domain_blacklist", "domain_health_log",
}

var imWecomOwnedTables = []string{
	"wecom_accounts", "wecom_account_health", "wecom_groups",
	"wecom_group_members", "wecom_messages", "wecom_tags", "wecom_customers",
}

var imIntlOwnedTables = []string{
	"telegram_accounts", "telegram_group_gates", "telegram_group_members",
	"qq_accounts", "feishu_accounts", "feishu_customers", "feishu_messages",
	"dingtalk_app_accounts", "whatsapp_accounts", "whatsapp_sessions",
	"whatsapp_messages", "whatsapp_drafts", "whatsapp_jobs", "whatsapp_job_details",
	"whatsapp_message_queues", "whatsapp_queue_statuses", "whatsapp_group_messages",
	"whatsapp_message_templates", "whatsapp_cloud_accounts",
	"community_groups", "community_members", "community_messages",
	"wecom_cs_accounts", "onebot_accounts", "slack_accounts",
	"wecombot_accounts", "custom_accounts",
}

var analyticsOwnedTables = []string{
	"daily_stats", "conversion_funnels", "report_subscriptions",
	"customer_journey", "external_customers",
	"support_metrics",
}

var experimentOwnedTables = []string{
	"churn_scores", "bandit_arms", "recovery_queue",
}

var salesCRMOwnedTables = []string{
	"opportunities", "quotes", "quote_line_items", "order_drafts",
	"bills", "payments", "after_sales", "sales_events", "external_orders", "follow_up_reminders",
	"followup_records",
	"external_products",
	"commerce_operations", "commerce_approvals", "commerce_attempts", "commerce_resources",
	"commerce_outbox", "commerce_policies", "commerce_members", "commerce_evidences",
}

var geoOwnedTables = []string{
	"geo_brands", "geo_domains", "geo_keywords", "geo_query_chains",
	"geo_contents", "geo_entities", "geo_relations", "geo_competitors",
	"geo_crawler_visits", "geo_index_records", "geo_alerts", "geo_reports",
	"geo_decisions", "geo_publish_jobs", "geo_sites", "geo_push_logs",
	"geo_verifications", "geo_sov_snapshots", "geo_dict", "geo_tasks",
}

var approvalOwnedTables = []string{
	"approval_requests", "human_tasks", "bad_cases", "handoff_decisions",
}

var i18nOwnedTables = []string{"glossaries", "dictionary_transitions"}

var llmCloudOwnedTables = []string{
	"llm_wallets", "llm_wallet_txns", "platform_llm_usage_records", "platform_inference_providers",
}

var browserAutomationOwnedTables = []string{
	"browser_tasks", "browser_sessions", "browser_steps",
	"browser_command_log", "browser_cron_triggers", "browser_llm_plans",
	"browser_audit_digests", "browser_audit_prune_runs",
	"browser_write_claims", "browser_outreach_dedupe",
	"browser_outreach_receipts", "browser_profile_health",
}

var egoLiteOwnedTables = []string{
	"egolite_executions", "ego_event_log", "egolite_flows", "egolite_write_claims",
	"egolite_assets", "egolite_runner_tokens", "egolite_flow_crons",
	"egolite_sessions", "egolite_rounds",
	"egolite_telemetry",
}

var moduleTableRegistry = map[string][]string{
	ModuleCore:              coreOwnedTables,
	ModuleCustomer:          customerOwnedTables,
	ModuleInbox:             inboxOwnedTables,
	ModuleKnowledge:         knowledgeOwnedTables,
	ModuleAsset:             assetOwnedTables,
	ModuleAIAgent:           aiAgentOwnedTables,
	ModuleAISales:           aiSalesOwnedTables,
	ModuleReachAuto:         reachAutoOwnedTables,
	ModuleReachSMS:          reachSmsOwnedTables,
	ModuleReachEmail:        reachEmailOwnedTables,
	ModuleReachSocial:       reachSocialOwnedTables,
	ModuleReachLink:         reachLinkOwnedTables,
	ModuleIMWecom:           imWecomOwnedTables,
	ModuleIMIntl:            imIntlOwnedTables,
	ModuleAnalytics:         analyticsOwnedTables,
	ModuleExperiment:        experimentOwnedTables,
	ModuleSalesCRM:          salesCRMOwnedTables,
	ModuleGEO:               geoOwnedTables,
	ModuleApproval:          approvalOwnedTables,
	ModuleI18N:              i18nOwnedTables,
	ModuleLLMCloud:          llmCloudOwnedTables,
	ModuleBrowserAutomation: append(browserAutomationOwnedTables, egoLiteOwnedTables...),
}

var TableOwners = buildTableOwners()

func buildTableOwners() map[string]string {
	out := make(map[string]string, 512)
	for mk, tables := range moduleTableRegistry {
		for _, t := range tables {
			out[t] = mk
		}
	}
	return out
}

func OwnerOfTable(table string) string { return TableOwners[table] }

func TablesOfModule(moduleKey string) []string {
	out := append([]string(nil), moduleTableRegistry[moduleKey]...)
	return out
}

func TotalRegisteredTables() int { return len(TableOwners) }

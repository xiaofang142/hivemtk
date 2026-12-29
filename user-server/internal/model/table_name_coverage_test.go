package model

import "testing"

func TestTableNamesCoverage(t *testing.T) {
	if got := (&Account{}).TableName(); got != "account" {
		t.Fatalf("Account.TableName()=%q want %q", got, "account")
	}
	if got := (&AdapterAccount{}).TableName(); got != "adapter_accounts" {
		t.Fatalf("AdapterAccount.TableName()=%q want %q", got, "adapter_accounts")
	}
	if got := (&AfterSale{}).TableName(); got != "after_sales" {
		t.Fatalf("AfterSale.TableName()=%q want %q", got, "after_sales")
	}
	if got := (&ConversationMembership{}).TableName(); got != "conversation_memberships" {
		t.Fatalf("ConversationMembership.TableName()=%q want %q", got, "conversation_memberships")
	}
	if got := (&ConversationMessageDisposition{}).TableName(); got != "conversation_message_dispositions" {
		t.Fatalf("ConversationMessageDisposition.TableName()=%q want %q", got, "conversation_message_dispositions")
	}
	if got := (&MessageTombstone{}).TableName(); got != "message_tombstones" {
		t.Fatalf("MessageTombstone.TableName()=%q want %q", got, "message_tombstones")
	}
	if got := (&AgentKBBinding{}).TableName(); got != "agent_kb_bindings" {
		t.Fatalf("AgentKBBinding.TableName()=%q want %q", got, "agent_kb_bindings")
	}
	if got := (&AgentQualityPolicy{}).TableName(); got != "agent_quality_policies" {
		t.Fatalf("AgentQualityPolicy.TableName()=%q want %q", got, "agent_quality_policies")
	}
	if got := (&AgentQualityReceipt{}).TableName(); got != "agent_quality_receipts" {
		t.Fatalf("AgentQualityReceipt.TableName()=%q want %q", got, "agent_quality_receipts")
	}
	if got := (&AgentQualityReview{}).TableName(); got != "agent_quality_reviews" {
		t.Fatalf("AgentQualityReview.TableName()=%q want %q", got, "agent_quality_reviews")
	}
	if got := (&AgentQualitySample{}).TableName(); got != "agent_quality_samples" {
		t.Fatalf("AgentQualitySample.TableName()=%q want %q", got, "agent_quality_samples")
	}
	if got := (&AgentReviewVerdict{}).TableName(); got != "agent_review_verdicts" {
		t.Fatalf("AgentReviewVerdict.TableName()=%q want %q", got, "agent_review_verdicts")
	}
	if got := (&AgentSchedulerSlot{}).TableName(); got != "agent_scheduler_slots" {
		t.Fatalf("AgentSchedulerSlot.TableName()=%q want %q", got, "agent_scheduler_slots")
	}
	if got := (&AgentStatus{}).TableName(); got != "agent_statuses" {
		t.Fatalf("AgentStatus.TableName()=%q want %q", got, "agent_statuses")
	}
	if got := (&AgentWorkFailure{}).TableName(); got != "agent_work_failures" {
		t.Fatalf("AgentWorkFailure.TableName()=%q want %q", got, "agent_work_failures")
	}
	if got := (&AIAgent{}).TableName(); got != "ai_agents" {
		t.Fatalf("AIAgent.TableName()=%q want %q", got, "ai_agents")
	}
	if got := (&CustomerServiceAgent{}).TableName(); got != "customer_service_agents" {
		t.Fatalf("CustomerServiceAgent.TableName()=%q want %q", got, "customer_service_agents")
	}
	if got := (&AIInsightDraft{}).TableName(); got != "ai_insight_drafts" {
		t.Fatalf("AIInsightDraft.TableName()=%q want %q", got, "ai_insight_drafts")
	}
	if got := (&AIReplyRecovery{}).TableName(); got != "ai_reply_recovery" {
		t.Fatalf("AIReplyRecovery.TableName()=%q want %q", got, "ai_reply_recovery")
	}
	if got := (&MessageHub{}).TableName(); got != "message_hub" {
		t.Fatalf("MessageHub.TableName()=%q want %q", got, "message_hub")
	}
	if got := (&IntentRecord{}).TableName(); got != "intent_records" {
		t.Fatalf("IntentRecord.TableName()=%q want %q", got, "intent_records")
	}
	if got := (&DialogueMemory{}).TableName(); got != "dialogue_memories" {
		t.Fatalf("DialogueMemory.TableName()=%q want %q", got, "dialogue_memories")
	}
	if got := (&SOPAgent{}).TableName(); got != "sop_agents" {
		t.Fatalf("SOPAgent.TableName()=%q want %q", got, "sop_agents")
	}
	if got := (&SOPExecution{}).TableName(); got != "sop_executions" {
		t.Fatalf("SOPExecution.TableName()=%q want %q", got, "sop_executions")
	}
	if got := (&ReachPipeline{}).TableName(); got != "reach_pipelines" {
		t.Fatalf("ReachPipeline.TableName()=%q want %q", got, "reach_pipelines")
	}
	if got := (&ReachJob{}).TableName(); got != "reach_jobs" {
		t.Fatalf("ReachJob.TableName()=%q want %q", got, "reach_jobs")
	}
	if got := (&AdapterAccountHealth{}).TableName(); got != "adapter_account_health" {
		t.Fatalf("AdapterAccountHealth.TableName()=%q want %q", got, "adapter_account_health")
	}
	if got := (&SalesIntentScore{}).TableName(); got != "sales_intent_scores" {
		t.Fatalf("SalesIntentScore.TableName()=%q want %q", got, "sales_intent_scores")
	}
	if got := (&ScriptLibrary{}).TableName(); got != "script_library" {
		t.Fatalf("ScriptLibrary.TableName()=%q want %q", got, "script_library")
	}
	if got := (&ScriptVersion{}).TableName(); got != "script_versions" {
		t.Fatalf("ScriptVersion.TableName()=%q want %q", got, "script_versions")
	}
	if got := (&ScriptExposureLog{}).TableName(); got != "script_exposure_logs" {
		t.Fatalf("ScriptExposureLog.TableName()=%q want %q", got, "script_exposure_logs")
	}
	if got := (&ObjectionTemplate{}).TableName(); got != "objection_templates" {
		t.Fatalf("ObjectionTemplate.TableName()=%q want %q", got, "objection_templates")
	}
	if got := (&ConversionFunnel{}).TableName(); got != "conversion_funnels" {
		t.Fatalf("ConversionFunnel.TableName()=%q want %q", got, "conversion_funnels")
	}
	if got := (&SalesPersona{}).TableName(); got != "sales_personas" {
		t.Fatalf("SalesPersona.TableName()=%q want %q", got, "sales_personas")
	}
	if got := (&InboxConversation{}).TableName(); got != "inbox_conversations" {
		t.Fatalf("InboxConversation.TableName()=%q want %q", got, "inbox_conversations")
	}
	if got := (&InboxAssignment{}).TableName(); got != "inbox_assignments" {
		t.Fatalf("InboxAssignment.TableName()=%q want %q", got, "inbox_assignments")
	}
	if got := (&AISuggestion{}).TableName(); got != "ai_suggestions" {
		t.Fatalf("AISuggestion.TableName()=%q want %q", got, "ai_suggestions")
	}
	if got := (&AIToolConfig{}).TableName(); got != "ai_tool_configs" {
		t.Fatalf("AIToolConfig.TableName()=%q want %q", got, "ai_tool_configs")
	}
	if got := (&AIToolAccountBinding{}).TableName(); got != "ai_tool_account_bindings" {
		t.Fatalf("AIToolAccountBinding.TableName()=%q want %q", got, "ai_tool_account_bindings")
	}
	if got := (&AlertRule{}).TableName(); got != "alert_rules" {
		t.Fatalf("AlertRule.TableName()=%q want %q", got, "alert_rules")
	}
	if got := (&AlertHistory{}).TableName(); got != "alert_histories" {
		t.Fatalf("AlertHistory.TableName()=%q want %q", got, "alert_histories")
	}
	if got := (&ApprovalRequest{}).TableName(); got != "approval_requests" {
		t.Fatalf("ApprovalRequest.TableName()=%q want %q", got, "approval_requests")
	}
	if got := (&AssetBundle{}).TableName(); got != "asset_bundles" {
		t.Fatalf("AssetBundle.TableName()=%q want %q", got, "asset_bundles")
	}
	if got := (&AssetBundleVersionLog{}).TableName(); got != "asset_bundle_version_logs" {
		t.Fatalf("AssetBundleVersionLog.TableName()=%q want %q", got, "asset_bundle_version_logs")
	}
	if got := (&AssetBundleRating{}).TableName(); got != "asset_bundle_ratings" {
		t.Fatalf("AssetBundleRating.TableName()=%q want %q", got, "asset_bundle_ratings")
	}
	if got := (&AssetListing{}).TableName(); got != "asset_listings" {
		t.Fatalf("AssetListing.TableName()=%q want %q", got, "asset_listings")
	}
	if got := (&AssetVersion{}).TableName(); got != "asset_versions" {
		t.Fatalf("AssetVersion.TableName()=%q want %q", got, "asset_versions")
	}
	if got := (&AssetReport{}).TableName(); got != "asset_reports" {
		t.Fatalf("AssetReport.TableName()=%q want %q", got, "asset_reports")
	}
	if got := (&AssetRating{}).TableName(); got != "asset_ratings" {
		t.Fatalf("AssetRating.TableName()=%q want %q", got, "asset_ratings")
	}
	if got := (&ExtensionUsageMonthly{}).TableName(); got != "extension_usage_monthly" {
		t.Fatalf("ExtensionUsageMonthly.TableName()=%q want %q", got, "extension_usage_monthly")
	}
	if got := (&Backup{}).TableName(); got != "backups" {
		t.Fatalf("Backup.TableName()=%q want %q", got, "backups")
	}
	if got := (&RestoreRecord{}).TableName(); got != "restore_records" {
		t.Fatalf("RestoreRecord.TableName()=%q want %q", got, "restore_records")
	}
	if got := (&BadCase{}).TableName(); got != "bad_cases" {
		t.Fatalf("BadCase.TableName()=%q want %q", got, "bad_cases")
	}
	if got := (&BanditRefluxLog{}).TableName(); got != "bandit_reflux_log" {
		t.Fatalf("BanditRefluxLog.TableName()=%q want %q", got, "bandit_reflux_log")
	}
	if got := (&Bill{}).TableName(); got != "bills" {
		t.Fatalf("Bill.TableName()=%q want %q", got, "bills")
	}
	if got := (&BridgeAccount{}).TableName(); got != "bridge_accounts" {
		t.Fatalf("BridgeAccount.TableName()=%q want %q", got, "bridge_accounts")
	}
	if got := (&BridgeFollowEvent{}).TableName(); got != "bridge_follow_events" {
		t.Fatalf("BridgeFollowEvent.TableName()=%q want %q", got, "bridge_follow_events")
	}
	if got := (&BridgeLeadTask{}).TableName(); got != "bridge_lead_tasks" {
		t.Fatalf("BridgeLeadTask.TableName()=%q want %q", got, "bridge_lead_tasks")
	}
	if got := (&BridgeMetricRow{}).TableName(); got != "bridge_metrics" {
		t.Fatalf("BridgeMetricRow.TableName()=%q want %q", got, "bridge_metrics")
	}
	if got := (&BridgeSelectorHealth{}).TableName(); got != "bridge_selector_health" {
		t.Fatalf("BridgeSelectorHealth.TableName()=%q want %q", got, "bridge_selector_health")
	}
	if got := (&BusinessAccountAuthorization{}).TableName(); got != "business_account_authorizations" {
		t.Fatalf("BusinessAccountAuthorization.TableName()=%q want %q", got, "business_account_authorizations")
	}
	if got := (&CapabilitySourceBinding{}).TableName(); got != "capability_source_bindings" {
		t.Fatalf("CapabilitySourceBinding.TableName()=%q want %q", got, "capability_source_bindings")
	}
	if got := (&CapabilityEvidence{}).TableName(); got != "capability_evidences" {
		t.Fatalf("CapabilityEvidence.TableName()=%q want %q", got, "capability_evidences")
	}
	if got := (&Card{}).TableName(); got != "cards" {
		t.Fatalf("Card.TableName()=%q want %q", got, "cards")
	}
	if got := (&CardActivity{}).TableName(); got != "card_activities" {
		t.Fatalf("CardActivity.TableName()=%q want %q", got, "card_activities")
	}
	if got := (&ChannelAccount{}).TableName(); got != "channel_accounts" {
		t.Fatalf("ChannelAccount.TableName()=%q want %q", got, "channel_accounts")
	}
	if got := (&ChannelAccountAuthorization{}).TableName(); got != "channel_account_authorizations" {
		t.Fatalf("ChannelAccountAuthorization.TableName()=%q want %q", got, "channel_account_authorizations")
	}
	if got := (&ChannelAgentBinding{}).TableName(); got != "channel_agent_bindings" {
		t.Fatalf("ChannelAgentBinding.TableName()=%q want %q", got, "channel_agent_bindings")
	}
	if got := (&ChannelEventAudit{}).TableName(); got != "channel_event_audits" {
		t.Fatalf("ChannelEventAudit.TableName()=%q want %q", got, "channel_event_audits")
	}
	if got := (&ChannelGroup{}).TableName(); got != "channel_groups" {
		t.Fatalf("ChannelGroup.TableName()=%q want %q", got, "channel_groups")
	}
	if got := (&ChannelInteraction{}).TableName(); got != "channel_interactions" {
		t.Fatalf("ChannelInteraction.TableName()=%q want %q", got, "channel_interactions")
	}
	if got := (&ChannelRouteRule{}).TableName(); got != "channel_route_rules" {
		t.Fatalf("ChannelRouteRule.TableName()=%q want %q", got, "channel_route_rules")
	}
	if got := (&ChatChannel{}).TableName(); got != "chat_channels" {
		t.Fatalf("ChatChannel.TableName()=%q want %q", got, "chat_channels")
	}
	if got := (&ChurnScore{}).TableName(); got != "churn_scores" {
		t.Fatalf("ChurnScore.TableName()=%q want %q", got, "churn_scores")
	}
	if got := (&Clue{}).TableName(); got != "clues" {
		t.Fatalf("Clue.TableName()=%q want %q", got, "clues")
	}
	if got := (&ClueScore{}).TableName(); got != "clue_scores" {
		t.Fatalf("ClueScore.TableName()=%q want %q", got, "clue_scores")
	}
	if got := (&ClueEngagementEvent{}).TableName(); got != "clue_engagement_events" {
		t.Fatalf("ClueEngagementEvent.TableName()=%q want %q", got, "clue_engagement_events")
	}
	if got := (&CommerceOperation{}).TableName(); got != "commerce_operations" {
		t.Fatalf("CommerceOperation.TableName()=%q want %q", got, "commerce_operations")
	}
	if got := (&CommerceApproval{}).TableName(); got != "commerce_approvals" {
		t.Fatalf("CommerceApproval.TableName()=%q want %q", got, "commerce_approvals")
	}
	if got := (&CommerceAttempt{}).TableName(); got != "commerce_attempts" {
		t.Fatalf("CommerceAttempt.TableName()=%q want %q", got, "commerce_attempts")
	}
	if got := (&CommerceResource{}).TableName(); got != "commerce_resources" {
		t.Fatalf("CommerceResource.TableName()=%q want %q", got, "commerce_resources")
	}
	if got := (&CommerceOutbox{}).TableName(); got != "commerce_outbox" {
		t.Fatalf("CommerceOutbox.TableName()=%q want %q", got, "commerce_outbox")
	}
	if got := (&CommercePolicy{}).TableName(); got != "commerce_policies" {
		t.Fatalf("CommercePolicy.TableName()=%q want %q", got, "commerce_policies")
	}
	if got := (&CommerceMember{}).TableName(); got != "commerce_members" {
		t.Fatalf("CommerceMember.TableName()=%q want %q", got, "commerce_members")
	}
	if got := (&CommerceEvidence{}).TableName(); got != "commerce_evidences" {
		t.Fatalf("CommerceEvidence.TableName()=%q want %q", got, "commerce_evidences")
	}
	if got := (&Company{}).TableName(); got != "companies" {
		t.Fatalf("Company.TableName()=%q want %q", got, "companies")
	}
	if got := (&CustomerCompanyRelation{}).TableName(); got != "customer_company_relations" {
		t.Fatalf("CustomerCompanyRelation.TableName()=%q want %q", got, "customer_company_relations")
	}
	if got := (&ConfidenceSignal{}).TableName(); got != "confidence_signals" {
		t.Fatalf("ConfidenceSignal.TableName()=%q want %q", got, "confidence_signals")
	}
	if got := (&ConfidenceCalibration{}).TableName(); got != "confidence_calibrations" {
		t.Fatalf("ConfidenceCalibration.TableName()=%q want %q", got, "confidence_calibrations")
	}
	if got := (&HandoffDecisionRecord{}).TableName(); got != "handoff_decisions" {
		t.Fatalf("HandoffDecisionRecord.TableName()=%q want %q", got, "handoff_decisions")
	}
	if got := (&ThresholdPolicy{}).TableName(); got != "threshold_policies" {
		t.Fatalf("ThresholdPolicy.TableName()=%q want %q", got, "threshold_policies")
	}
	if got := (&ConfigParam{}).TableName(); got != "config_params" {
		t.Fatalf("ConfigParam.TableName()=%q want %q", got, "config_params")
	}
	if got := (&ConfigParamAuditLog{}).TableName(); got != "config_param_audit_logs" {
		t.Fatalf("ConfigParamAuditLog.TableName()=%q want %q", got, "config_param_audit_logs")
	}
	if got := (&ConfigParamGroup{}).TableName(); got != "config_param_groups" {
		t.Fatalf("ConfigParamGroup.TableName()=%q want %q", got, "config_param_groups")
	}
	if got := (&TenantConfigParam{}).TableName(); got != "tenant_config_params" {
		t.Fatalf("TenantConfigParam.TableName()=%q want %q", got, "tenant_config_params")
	}
	if got := (&TenantConfigParamAuditLog{}).TableName(); got != "tenant_config_param_audit_logs" {
		t.Fatalf("TenantConfigParamAuditLog.TableName()=%q want %q", got, "tenant_config_param_audit_logs")
	}
	if got := (&Contact{}).TableName(); got != "contacts" {
		t.Fatalf("Contact.TableName()=%q want %q", got, "contacts")
	}
	if got := (&ContactConsentEvent{}).TableName(); got != "contact_consent_events" {
		t.Fatalf("ContactConsentEvent.TableName()=%q want %q", got, "contact_consent_events")
	}
	if got := (&ContactPreference{}).TableName(); got != "contact_preferences" {
		t.Fatalf("ContactPreference.TableName()=%q want %q", got, "contact_preferences")
	}
	if got := (&ContactConsentIdentityLink{}).TableName(); got != "contact_consent_identity_links" {
		t.Fatalf("ContactConsentIdentityLink.TableName()=%q want %q", got, "contact_consent_identity_links")
	}
	if got := (&ConversationContext{}).TableName(); got != "conversation_contexts" {
		t.Fatalf("ConversationContext.TableName()=%q want %q", got, "conversation_contexts")
	}
	if got := (&CronJobLease{}).TableName(); got != "cron_job_leases" {
		t.Fatalf("CronJobLease.TableName()=%q want %q", got, "cron_job_leases")
	}
	if got := (&CSATSurvey{}).TableName(); got != "csat_surveys" {
		t.Fatalf("CSATSurvey.TableName()=%q want %q", got, "csat_surveys")
	}
	if got := (&CustomIntent{}).TableName(); got != "custom_intents" {
		t.Fatalf("CustomIntent.TableName()=%q want %q", got, "custom_intents")
	}
	if got := (&CustomTool{}).TableName(); got != "custom_tools" {
		t.Fatalf("CustomTool.TableName()=%q want %q", got, "custom_tools")
	}
	if got := (&Customer{}).TableName(); got != "customers" {
		t.Fatalf("Customer.TableName()=%q want %q", got, "customers")
	}
	if got := (&CustomerChannel{}).TableName(); got != "customer_channels" {
		t.Fatalf("CustomerChannel.TableName()=%q want %q", got, "customer_channels")
	}
	if got := (&CustomerDoNotContact{}).TableName(); got != "customer_do_not_contact" {
		t.Fatalf("CustomerDoNotContact.TableName()=%q want %q", got, "customer_do_not_contact")
	}
	if got := (&CustomerEvent{}).TableName(); got != "customer_events" {
		t.Fatalf("CustomerEvent.TableName()=%q want %q", got, "customer_events")
	}
	if got := (&CustomerImportJob{}).TableName(); got != "customer_import_jobs" {
		t.Fatalf("CustomerImportJob.TableName()=%q want %q", got, "customer_import_jobs")
	}
	if got := (&CustomerLongTermMemory{}).TableName(); got != "customer_long_term_memory" {
		t.Fatalf("CustomerLongTermMemory.TableName()=%q want %q", got, "customer_long_term_memory")
	}
	if got := (&CustomerMerge{}).TableName(); got != "customer_merges" {
		t.Fatalf("CustomerMerge.TableName()=%q want %q", got, "customer_merges")
	}
	if got := (&CustomerOriginRepairBatch{}).TableName(); got != "customer_origin_repair_batches" {
		t.Fatalf("CustomerOriginRepairBatch.TableName()=%q want %q", got, "customer_origin_repair_batches")
	}
	if got := (&CustomerOriginRepairItem{}).TableName(); got != "customer_origin_repair_items" {
		t.Fatalf("CustomerOriginRepairItem.TableName()=%q want %q", got, "customer_origin_repair_items")
	}
	if got := (&CustomerProfileRule{}).TableName(); got != "customer_profile_rules" {
		t.Fatalf("CustomerProfileRule.TableName()=%q want %q", got, "customer_profile_rules")
	}
	if got := (&CustomerProfileRun{}).TableName(); got != "customer_profile_runs" {
		t.Fatalf("CustomerProfileRun.TableName()=%q want %q", got, "customer_profile_runs")
	}
	if got := (&CustomerProfileTask{}).TableName(); got != "customer_profile_tasks" {
		t.Fatalf("CustomerProfileTask.TableName()=%q want %q", got, "customer_profile_tasks")
	}
	if got := (&CustomerRFM{}).TableName(); got != "customer_rfm" {
		t.Fatalf("CustomerRFM.TableName()=%q want %q", got, "customer_rfm")
	}
	if got := (&RecoveryQueue{}).TableName(); got != "recovery_queue" {
		t.Fatalf("RecoveryQueue.TableName()=%q want %q", got, "recovery_queue")
	}
	if got := (&CustomerSegment{}).TableName(); got != "customer_segments" {
		t.Fatalf("CustomerSegment.TableName()=%q want %q", got, "customer_segments")
	}
	if got := (&Macro{}).TableName(); got != "macros" {
		t.Fatalf("Macro.TableName()=%q want %q", got, "macros")
	}
	if got := (&SessionAISummary{}).TableName(); got != "session_ai_summaries" {
		t.Fatalf("SessionAISummary.TableName()=%q want %q", got, "session_ai_summaries")
	}
	if got := (&WebhookSubscription{}).TableName(); got != "webhook_subscriptions" {
		t.Fatalf("WebhookSubscription.TableName()=%q want %q", got, "webhook_subscriptions")
	}
	if got := (&WebhookDelivery{}).TableName(); got != "webhook_deliveries" {
		t.Fatalf("WebhookDelivery.TableName()=%q want %q", got, "webhook_deliveries")
	}
	if got := (&SavedView{}).TableName(); got != "saved_views" {
		t.Fatalf("SavedView.TableName()=%q want %q", got, "saved_views")
	}
	if got := (&ReportSubscription{}).TableName(); got != "report_subscriptions" {
		t.Fatalf("ReportSubscription.TableName()=%q want %q", got, "report_subscriptions")
	}
	if got := (&AutomationRule{}).TableName(); got != "automation_rules" {
		t.Fatalf("AutomationRule.TableName()=%q want %q", got, "automation_rules")
	}
	if got := (&RulePendingExecution{}).TableName(); got != "rule_pending_executions" {
		t.Fatalf("RulePendingExecution.TableName()=%q want %q", got, "rule_pending_executions")
	}
	if got := (&CustomerSession{}).TableName(); got != "customer_sessions" {
		t.Fatalf("CustomerSession.TableName()=%q want %q", got, "customer_sessions")
	}
	if got := (&CustomerTag{}).TableName(); got != "customer_tags" {
		t.Fatalf("CustomerTag.TableName()=%q want %q", got, "customer_tags")
	}
	if got := (&CustomerTagAssignment{}).TableName(); got != "customer_tag_assignments" {
		t.Fatalf("CustomerTagAssignment.TableName()=%q want %q", got, "customer_tag_assignments")
	}
	if got := (&DashboardTemplate{}).TableName(); got != "dashboard_templates" {
		t.Fatalf("DashboardTemplate.TableName()=%q want %q", got, "dashboard_templates")
	}
	if got := (&DialogueEvalRun{}).TableName(); got != "dialogue_eval_runs" {
		t.Fatalf("DialogueEvalRun.TableName()=%q want %q", got, "dialogue_eval_runs")
	}
	if got := (&DialogueEvalSet{}).TableName(); got != "dialogue_eval_sets" {
		t.Fatalf("DialogueEvalSet.TableName()=%q want %q", got, "dialogue_eval_sets")
	}
	if got := (&Dictionary{}).TableName(); got != "dictionaries" {
		t.Fatalf("Dictionary.TableName()=%q want %q", got, "dictionaries")
	}
	if got := (&DictionaryTransition{}).TableName(); got != "dictionary_transitions" {
		t.Fatalf("DictionaryTransition.TableName()=%q want %q", got, "dictionary_transitions")
	}
	if got := (&DomainPool{}).TableName(); got != "domain_pool" {
		t.Fatalf("DomainPool.TableName()=%q want %q", got, "domain_pool")
	}
	if got := (&DomainHealthLog{}).TableName(); got != "domain_health_log" {
		t.Fatalf("DomainHealthLog.TableName()=%q want %q", got, "domain_health_log")
	}
	if got := (&DomainBlacklist{}).TableName(); got != "domain_blacklist" {
		t.Fatalf("DomainBlacklist.TableName()=%q want %q", got, "domain_blacklist")
	}
	if got := (&EgoliteExecution{}).TableName(); got != "egolite_executions" {
		t.Fatalf("EgoliteExecution.TableName()=%q want %q", got, "egolite_executions")
	}
	if got := (&EgoEventLog{}).TableName(); got != "ego_event_log" {
		t.Fatalf("EgoEventLog.TableName()=%q want %q", got, "ego_event_log")
	}
	if got := (&EgoliteFlow{}).TableName(); got != "egolite_flows" {
		t.Fatalf("EgoliteFlow.TableName()=%q want %q", got, "egolite_flows")
	}
	if got := (&EgoliteWriteClaim{}).TableName(); got != "egolite_write_claims" {
		t.Fatalf("EgoliteWriteClaim.TableName()=%q want %q", got, "egolite_write_claims")
	}
	if got := (&EgoliteAsset{}).TableName(); got != "egolite_assets" {
		t.Fatalf("EgoliteAsset.TableName()=%q want %q", got, "egolite_assets")
	}
	if got := (&EgoliteRunnerToken{}).TableName(); got != "egolite_runner_tokens" {
		t.Fatalf("EgoliteRunnerToken.TableName()=%q want %q", got, "egolite_runner_tokens")
	}
	if got := (&EgoliteTelemetry{}).TableName(); got != "egolite_telemetry" {
		t.Fatalf("EgoliteTelemetry.TableName()=%q want %q", got, "egolite_telemetry")
	}
	if got := (&EgoliteFlowCron{}).TableName(); got != "egolite_flow_crons" {
		t.Fatalf("EgoliteFlowCron.TableName()=%q want %q", got, "egolite_flow_crons")
	}
	if got := (&EgoliteSession{}).TableName(); got != "egolite_sessions" {
		t.Fatalf("EgoliteSession.TableName()=%q want %q", got, "egolite_sessions")
	}
	if got := (&EgoliteRound{}).TableName(); got != "egolite_rounds" {
		t.Fatalf("EgoliteRound.TableName()=%q want %q", got, "egolite_rounds")
	}
	if got := (&EmailAccount{}).TableName(); got != "email_accounts" {
		t.Fatalf("EmailAccount.TableName()=%q want %q", got, "email_accounts")
	}
	if got := (&EmailJobs{}).TableName(); got != "email_jobs" {
		t.Fatalf("EmailJobs.TableName()=%q want %q", got, "email_jobs")
	}
	if got := (&EmailList{}).TableName(); got != "email_list" {
		t.Fatalf("EmailList.TableName()=%q want %q", got, "email_list")
	}
	if got := (&EmailSmtp{}).TableName(); got != "email_smtp" {
		t.Fatalf("EmailSmtp.TableName()=%q want %q", got, "email_smtp")
	}
	if got := (&EmailTrackingEvent{}).TableName(); got != "email_tracking_events" {
		t.Fatalf("EmailTrackingEvent.TableName()=%q want %q", got, "email_tracking_events")
	}
	if got := (&EmailJobMetric{}).TableName(); got != "email_job_metrics" {
		t.Fatalf("EmailJobMetric.TableName()=%q want %q", got, "email_job_metrics")
	}
	if got := (&EmailUnsubscribe{}).TableName(); got != "email_unsubscribes" {
		t.Fatalf("EmailUnsubscribe.TableName()=%q want %q", got, "email_unsubscribes")
	}
	if got := (&EmployeeNotifyPreference{}).TableName(); got != "employee_notify_preferences" {
		t.Fatalf("EmployeeNotifyPreference.TableName()=%q want %q", got, "employee_notify_preferences")
	}
	if got := (&TenantNotifySender{}).TableName(); got != "tenant_notify_senders" {
		t.Fatalf("TenantNotifySender.TableName()=%q want %q", got, "tenant_notify_senders")
	}
	if got := (&FAQEntry{}).TableName(); got != "faq_entries" {
		t.Fatalf("FAQEntry.TableName()=%q want %q", got, "faq_entries")
	}
	if got := (&FeatureFlag{}).TableName(); got != "feature_flags" {
		t.Fatalf("FeatureFlag.TableName()=%q want %q", got, "feature_flags")
	}
	if got := (&FeatureFlagAuditLog{}).TableName(); got != "feature_flag_audit_logs" {
		t.Fatalf("FeatureFlagAuditLog.TableName()=%q want %q", got, "feature_flag_audit_logs")
	}
	if got := (&FeatureFlagEvalLog{}).TableName(); got != "feature_flag_eval_logs" {
		t.Fatalf("FeatureFlagEvalLog.TableName()=%q want %q", got, "feature_flag_eval_logs")
	}
	if got := (&SalesChampionProfileSnapshot{}).TableName(); got != "sales_champion_profile_snapshots" {
		t.Fatalf("SalesChampionProfileSnapshot.TableName()=%q want %q", got, "sales_champion_profile_snapshots")
	}
	if got := (&SOPNodeTransition{}).TableName(); got != "sop_node_transitions" {
		t.Fatalf("SOPNodeTransition.TableName()=%q want %q", got, "sop_node_transitions")
	}
	if got := (&OptimizationSuggestion{}).TableName(); got != "optimization_suggestions" {
		t.Fatalf("OptimizationSuggestion.TableName()=%q want %q", got, "optimization_suggestions")
	}
	if got := (&FeedbackEvent{}).TableName(); got != "feedback_events" {
		t.Fatalf("FeedbackEvent.TableName()=%q want %q", got, "feedback_events")
	}
	if got := (&FeedbackSignal{}).TableName(); got != "feedback_signals" {
		t.Fatalf("FeedbackSignal.TableName()=%q want %q", got, "feedback_signals")
	}
	if got := (&ChampionDialogue{}).TableName(); got != "champion_dialogues" {
		t.Fatalf("ChampionDialogue.TableName()=%q want %q", got, "champion_dialogues")
	}
	if got := (&PromptCandidate{}).TableName(); got != "prompt_candidates" {
		t.Fatalf("PromptCandidate.TableName()=%q want %q", got, "prompt_candidates")
	}
	if got := (&BanditArm{}).TableName(); got != "bandit_arms" {
		t.Fatalf("BanditArm.TableName()=%q want %q", got, "bandit_arms")
	}
	if got := (&PromptABTest{}).TableName(); got != "prompt_ab_tests" {
		t.Fatalf("PromptABTest.TableName()=%q want %q", got, "prompt_ab_tests")
	}
	if got := (&FeedbackRecordORM{}).TableName(); got != "feedback_records" {
		t.Fatalf("FeedbackRecordORM.TableName()=%q want %q", got, "feedback_records")
	}
	if got := (&FollowupRecord{}).TableName(); got != "followup_records" {
		t.Fatalf("FollowupRecord.TableName()=%q want %q", got, "followup_records")
	}
	if got := (&FollowUpReminder{}).TableName(); got != "follow_up_reminders" {
		t.Fatalf("FollowUpReminder.TableName()=%q want %q", got, "follow_up_reminders")
	}
	if got := (&Glossary{}).TableName(); got != "glossaries" {
		t.Fatalf("Glossary.TableName()=%q want %q", got, "glossaries")
	}
	if got := (&GroupGatePolicy{}).TableName(); got != "group_gate_policies" {
		t.Fatalf("GroupGatePolicy.TableName()=%q want %q", got, "group_gate_policies")
	}
	if got := (&GroupGateMember{}).TableName(); got != "group_gate_members" {
		t.Fatalf("GroupGateMember.TableName()=%q want %q", got, "group_gate_members")
	}
	if got := (&HumanTask{}).TableName(); got != "human_tasks" {
		t.Fatalf("HumanTask.TableName()=%q want %q", got, "human_tasks")
	}
	if got := (&HumanizeScore{}).TableName(); got != "humanize_scores" {
		t.Fatalf("HumanizeScore.TableName()=%q want %q", got, "humanize_scores")
	}
	if got := (&HumanizeDimensionRecord{}).TableName(); got != "humanize_dimensions" {
		t.Fatalf("HumanizeDimensionRecord.TableName()=%q want %q", got, "humanize_dimensions")
	}
	if got := (&ChampionBaseline{}).TableName(); got != "champion_baselines" {
		t.Fatalf("ChampionBaseline.TableName()=%q want %q", got, "champion_baselines")
	}
	if got := (&ChampionPhrase{}).TableName(); got != "champion_phrases" {
		t.Fatalf("ChampionPhrase.TableName()=%q want %q", got, "champion_phrases")
	}
	if got := (&IntegrationAccount{}).TableName(); got != "integration_accounts" {
		t.Fatalf("IntegrationAccount.TableName()=%q want %q", got, "integration_accounts")
	}
	if got := (&SyncLog{}).TableName(); got != "sync_logs" {
		t.Fatalf("SyncLog.TableName()=%q want %q", got, "sync_logs")
	}
	if got := (&ExternalCustomer{}).TableName(); got != "external_customers" {
		t.Fatalf("ExternalCustomer.TableName()=%q want %q", got, "external_customers")
	}
	if got := (&ExternalOrder{}).TableName(); got != "external_orders" {
		t.Fatalf("ExternalOrder.TableName()=%q want %q", got, "external_orders")
	}
	if got := (&ExternalProduct{}).TableName(); got != "external_products" {
		t.Fatalf("ExternalProduct.TableName()=%q want %q", got, "external_products")
	}
	if got := (&WebhookEvent{}).TableName(); got != "webhook_events" {
		t.Fatalf("WebhookEvent.TableName()=%q want %q", got, "webhook_events")
	}
	if got := (&IntegrationTemplate{}).TableName(); got != "integration_templates" {
		t.Fatalf("IntegrationTemplate.TableName()=%q want %q", got, "integration_templates")
	}
	if got := (&IntentCatalog{}).TableName(); got != "intent_catalog" {
		t.Fatalf("IntentCatalog.TableName()=%q want %q", got, "intent_catalog")
	}
	if got := (&IntentExample{}).TableName(); got != "intent_examples" {
		t.Fatalf("IntentExample.TableName()=%q want %q", got, "intent_examples")
	}
	if got := (&IntentLog{}).TableName(); got != "intent_records" {
		t.Fatalf("IntentLog.TableName()=%q want %q", got, "intent_records")
	}
	if got := (&IntentRouteDaily{}).TableName(); got != "intent_route_daily" {
		t.Fatalf("IntentRouteDaily.TableName()=%q want %q", got, "intent_route_daily")
	}
	if got := (&IntentToolChain{}).TableName(); got != "intent_tool_chains" {
		t.Fatalf("IntentToolChain.TableName()=%q want %q", got, "intent_tool_chains")
	}
	if got := (&ExternalKBConnector{}).TableName(); got != "external_kb_connectors" {
		t.Fatalf("ExternalKBConnector.TableName()=%q want %q", got, "external_kb_connectors")
	}
	if got := (&ExternalKBSyncItem{}).TableName(); got != "external_kb_sync_items" {
		t.Fatalf("ExternalKBSyncItem.TableName()=%q want %q", got, "external_kb_sync_items")
	}
	if got := (&KBCrawlerSource{}).TableName(); got != "kb_crawler_sources" {
		t.Fatalf("KBCrawlerSource.TableName()=%q want %q", got, "kb_crawler_sources")
	}
	if got := (&KBCrawlBatch{}).TableName(); got != "kb_crawl_batches" {
		t.Fatalf("KBCrawlBatch.TableName()=%q want %q", got, "kb_crawl_batches")
	}
	if got := (&KBCrawlPage{}).TableName(); got != "kb_crawl_pages" {
		t.Fatalf("KBCrawlPage.TableName()=%q want %q", got, "kb_crawl_pages")
	}
	if got := (&QACandidate{}).TableName(); got != "qa_candidates" {
		t.Fatalf("QACandidate.TableName()=%q want %q", got, "qa_candidates")
	}
	if got := (&KBDocument{}).TableName(); got != "kb_documents" {
		t.Fatalf("KBDocument.TableName()=%q want %q", got, "kb_documents")
	}
	if got := (&KBItemBinding{}).TableName(); got != "kb_item_bindings" {
		t.Fatalf("KBItemBinding.TableName()=%q want %q", got, "kb_item_bindings")
	}
	if got := (&KnowledgeAPIToken{}).TableName(); got != "knowledge_api_tokens" {
		t.Fatalf("KnowledgeAPIToken.TableName()=%q want %q", got, "knowledge_api_tokens")
	}
	if got := (&KnowledgeFeedback{}).TableName(); got != "knowledge_feedbacks" {
		t.Fatalf("KnowledgeFeedback.TableName()=%q want %q", got, "knowledge_feedbacks")
	}
	if got := (&ExternalImportJob{}).TableName(); got != "external_import_jobs" {
		t.Fatalf("ExternalImportJob.TableName()=%q want %q", got, "external_import_jobs")
	}
	if got := (&KBChangeRequest{}).TableName(); got != "kb_change_requests" {
		t.Fatalf("KBChangeRequest.TableName()=%q want %q", got, "kb_change_requests")
	}
	if got := (&KBRelease{}).TableName(); got != "kb_releases" {
		t.Fatalf("KBRelease.TableName()=%q want %q", got, "kb_releases")
	}
	if got := (&KBChangeAuditLog{}).TableName(); got != "kb_change_audit_logs" {
		t.Fatalf("KBChangeAuditLog.TableName()=%q want %q", got, "kb_change_audit_logs")
	}
	if got := (&KbTemplate{}).TableName(); got != "kb_templates" {
		t.Fatalf("KbTemplate.TableName()=%q want %q", got, "kb_templates")
	}
	if got := (&KnowledgeDocument{}).TableName(); got != "knowledge_documents" {
		t.Fatalf("KnowledgeDocument.TableName()=%q want %q", got, "knowledge_documents")
	}
	if got := (&KnowledgeChunk{}).TableName(); got != "knowledge_chunks" {
		t.Fatalf("KnowledgeChunk.TableName()=%q want %q", got, "knowledge_chunks")
	}
	if got := (&KnowledgeImportLog{}).TableName(); got != "knowledge_import_logs" {
		t.Fatalf("KnowledgeImportLog.TableName()=%q want %q", got, "knowledge_import_logs")
	}
	if got := (&KnowledgeSearchLog{}).TableName(); got != "knowledge_search_logs" {
		t.Fatalf("KnowledgeSearchLog.TableName()=%q want %q", got, "knowledge_search_logs")
	}
	if got := (&KnowledgeOpenAPISource{}).TableName(); got != "knowledge_openapi_sources" {
		t.Fatalf("KnowledgeOpenAPISource.TableName()=%q want %q", got, "knowledge_openapi_sources")
	}
	if got := (&HelpCenterTestRecord{}).TableName(); got != "help_center_test_records" {
		t.Fatalf("HelpCenterTestRecord.TableName()=%q want %q", got, "help_center_test_records")
	}
	if got := (&KnowledgeBase{}).TableName(); got != "knowledge_bases" {
		t.Fatalf("KnowledgeBase.TableName()=%q want %q", got, "knowledge_bases")
	}
	if got := (&KnowledgeChunkParent{}).TableName(); got != "knowledge_chunk_parents" {
		t.Fatalf("KnowledgeChunkParent.TableName()=%q want %q", got, "knowledge_chunk_parents")
	}
	if got := (&LayerDecisionLog{}).TableName(); got != "layer_decision_logs" {
		t.Fatalf("LayerDecisionLog.TableName()=%q want %q", got, "layer_decision_logs")
	}
	if got := (&LeadAnalysisScope{}).TableName(); got != "lead_analysis_scopes" {
		t.Fatalf("LeadAnalysisScope.TableName()=%q want %q", got, "lead_analysis_scopes")
	}
	if got := (&LeadAnalysisReceipt{}).TableName(); got != "lead_analysis_receipts" {
		t.Fatalf("LeadAnalysisReceipt.TableName()=%q want %q", got, "lead_analysis_receipts")
	}
	if got := (&LeadAnalysisCycle{}).TableName(); got != "lead_analysis_cycles" {
		t.Fatalf("LeadAnalysisCycle.TableName()=%q want %q", got, "lead_analysis_cycles")
	}
	if got := (&LeadAnalysisEffect{}).TableName(); got != "lead_analysis_effects" {
		t.Fatalf("LeadAnalysisEffect.TableName()=%q want %q", got, "lead_analysis_effects")
	}
	if got := (&LeadDemandEvidence{}).TableName(); got != "lead_demand_evidence" {
		t.Fatalf("LeadDemandEvidence.TableName()=%q want %q", got, "lead_demand_evidence")
	}
	if got := (&LeadMiningConfig{}).TableName(); got != "lead_mining_configs" {
		t.Fatalf("LeadMiningConfig.TableName()=%q want %q", got, "lead_mining_configs")
	}
	if got := (&LeadMiningHit{}).TableName(); got != "lead_mining_hits" {
		t.Fatalf("LeadMiningHit.TableName()=%q want %q", got, "lead_mining_hits")
	}
	if got := (&LeadMiningJudgement{}).TableName(); got != "lead_mining_judgements" {
		t.Fatalf("LeadMiningJudgement.TableName()=%q want %q", got, "lead_mining_judgements")
	}
	if got := (&LeadMiningNotifyRoute{}).TableName(); got != "lead_mining_notify_routes" {
		t.Fatalf("LeadMiningNotifyRoute.TableName()=%q want %q", got, "lead_mining_notify_routes")
	}
	if got := (&LeadMiningRule{}).TableName(); got != "lead_mining_rules" {
		t.Fatalf("LeadMiningRule.TableName()=%q want %q", got, "lead_mining_rules")
	}
	if got := (&LeadNoticeEvent{}).TableName(); got != "lead_notice_events" {
		t.Fatalf("LeadNoticeEvent.TableName()=%q want %q", got, "lead_notice_events")
	}
	if got := (&LeadNotifyOutbox{}).TableName(); got != "lead_notify_outbox" {
		t.Fatalf("LeadNotifyOutbox.TableName()=%q want %q", got, "lead_notify_outbox")
	}
	if got := (&LeadNotifyDelivery{}).TableName(); got != "lead_notify_deliveries" {
		t.Fatalf("LeadNotifyDelivery.TableName()=%q want %q", got, "lead_notify_deliveries")
	}
	if got := (&LearningInsight{}).TableName(); got != "learning_insights" {
		t.Fatalf("LearningInsight.TableName()=%q want %q", got, "learning_insights")
	}
	if got := (&LiveCode{}).TableName(); got != "live_codes" {
		t.Fatalf("LiveCode.TableName()=%q want %q", got, "live_codes")
	}
	if got := (&LiveCodeClickLog{}).TableName(); got != "livecode_click_log" {
		t.Fatalf("LiveCodeClickLog.TableName()=%q want %q", got, "livecode_click_log")
	}
	if got := (&QRCodeClickLog{}).TableName(); got != "qr_code_click_log" {
		t.Fatalf("QRCodeClickLog.TableName()=%q want %q", got, "qr_code_click_log")
	}
	if got := (&LiveCodeQR{}).TableName(); got != "live_code_qrs" {
		t.Fatalf("LiveCodeQR.TableName()=%q want %q", got, "live_code_qrs")
	}
	if got := (&LiveCodeQRStat{}).TableName(); got != "live_code_qr_stats" {
		t.Fatalf("LiveCodeQRStat.TableName()=%q want %q", got, "live_code_qr_stats")
	}
	if got := (&LLMProvider{}).TableName(); got != "llm_providers" {
		t.Fatalf("LLMProvider.TableName()=%q want %q", got, "llm_providers")
	}
	if got := (&LLMRoutingLog{}).TableName(); got != "llm_routing_logs" {
		t.Fatalf("LLMRoutingLog.TableName()=%q want %q", got, "llm_routing_logs")
	}
	if got := (&LLMRoutingAudit{}).TableName(); got != "llm_routing_audit" {
		t.Fatalf("LLMRoutingAudit.TableName()=%q want %q", got, "llm_routing_audit")
	}
	if got := (&LLMRoutingRule{}).TableName(); got != "llm_routing_rules" {
		t.Fatalf("LLMRoutingRule.TableName()=%q want %q", got, "llm_routing_rules")
	}
	if got := (&LLMSessionState{}).TableName(); got != "llm_session_states" {
		t.Fatalf("LLMSessionState.TableName()=%q want %q", got, "llm_session_states")
	}
	if got := (&ScenarioTranscript{}).TableName(); got != "scenario_transcripts" {
		t.Fatalf("ScenarioTranscript.TableName()=%q want %q", got, "scenario_transcripts")
	}
	if got := (&ToolInvocation{}).TableName(); got != "tool_invocations" {
		t.Fatalf("ToolInvocation.TableName()=%q want %q", got, "tool_invocations")
	}
	if got := (&LLMUsageDaily{}).TableName(); got != "llm_usage_daily" {
		t.Fatalf("LLMUsageDaily.TableName()=%q want %q", got, "llm_usage_daily")
	}
	if got := (&LocalAsset{}).TableName(); got != "local_assets" {
		t.Fatalf("LocalAsset.TableName()=%q want %q", got, "local_assets")
	}
	if got := (&LocalAssetData{}).TableName(); got != "local_asset_data" {
		t.Fatalf("LocalAssetData.TableName()=%q want %q", got, "local_asset_data")
	}
	if got := (&LocalAssetSyncLog{}).TableName(); got != "local_asset_sync_log" {
		t.Fatalf("LocalAssetSyncLog.TableName()=%q want %q", got, "local_asset_sync_log")
	}
	if got := (&LoginEvent{}).TableName(); got != "login_events" {
		t.Fatalf("LoginEvent.TableName()=%q want %q", got, "login_events")
	}
	if got := (&LowQualitySample{}).TableName(); got != "low_quality_samples" {
		t.Fatalf("LowQualitySample.TableName()=%q want %q", got, "low_quality_samples")
	}
	if got := (&MarketCatalogEntry{}).TableName(); got != "market_catalog_entries" {
		t.Fatalf("MarketCatalogEntry.TableName()=%q want %q", got, "market_catalog_entries")
	}
	if got := (&MarketEntryOrder{}).TableName(); got != "market_entry_orders" {
		t.Fatalf("MarketEntryOrder.TableName()=%q want %q", got, "market_entry_orders")
	}
	if got := (&MCPCredential{}).TableName(); got != "mcp_credentials" {
		t.Fatalf("MCPCredential.TableName()=%q want %q", got, "mcp_credentials")
	}
	if got := (&MCPServer{}).TableName(); got != "mcp_servers" {
		t.Fatalf("MCPServer.TableName()=%q want %q", got, "mcp_servers")
	}
	if got := (&MemoryItem{}).TableName(); got != "memory_items" {
		t.Fatalf("MemoryItem.TableName()=%q want %q", got, "memory_items")
	}
	if got := (&SOPStateMemory{}).TableName(); got != "sop_state_memories" {
		t.Fatalf("SOPStateMemory.TableName()=%q want %q", got, "sop_state_memories")
	}
	if got := (&BusinessMemory{}).TableName(); got != "business_memories" {
		t.Fatalf("BusinessMemory.TableName()=%q want %q", got, "business_memories")
	}
	if got := (&RoleMenuPermission{}).TableName(); got != "role_menu_permissions" {
		t.Fatalf("RoleMenuPermission.TableName()=%q want %q", got, "role_menu_permissions")
	}
	if got := (&MerchantCallbackSubscription{}).TableName(); got != "merchant_callback_subscriptions" {
		t.Fatalf("MerchantCallbackSubscription.TableName()=%q want %q", got, "merchant_callback_subscriptions")
	}
	if got := (&MerchantCallbackEvent{}).TableName(); got != "merchant_callback_events" {
		t.Fatalf("MerchantCallbackEvent.TableName()=%q want %q", got, "merchant_callback_events")
	}
	if got := (&MerchantCallbackResourceWatermark{}).TableName(); got != "merchant_callback_resource_watermarks" {
		t.Fatalf("MerchantCallbackResourceWatermark.TableName()=%q want %q", got, "merchant_callback_resource_watermarks")
	}
	if got := (&MerchantCallbackCompensationCursor{}).TableName(); got != "merchant_callback_compensation_cursors" {
		t.Fatalf("MerchantCallbackCompensationCursor.TableName()=%q want %q", got, "merchant_callback_compensation_cursors")
	}
	if got := (&MerchantConnection{}).TableName(); got != "merchant_connections" {
		t.Fatalf("MerchantConnection.TableName()=%q want %q", got, "merchant_connections")
	}
	if got := (&Message{}).TableName(); got != "message" {
		t.Fatalf("Message.TableName()=%q want %q", got, "message")
	}
	if got := (&MessageTrace{}).TableName(); got != "message_trace" {
		t.Fatalf("MessageTrace.TableName()=%q want %q", got, "message_trace")
	}
	if got := (&MsgHourlySummary{}).TableName(); got != "msg_hourly_summary" {
		t.Fatalf("MsgHourlySummary.TableName()=%q want %q", got, "msg_hourly_summary")
	}
	if got := (&AggregationWatermark{}).TableName(); got != "aggregation_watermarks" {
		t.Fatalf("AggregationWatermark.TableName()=%q want %q", got, "aggregation_watermarks")
	}
	if got := (&Notification{}).TableName(); got != "notifications" {
		t.Fatalf("Notification.TableName()=%q want %q", got, "notifications")
	}
	if got := (&NotificationRead{}).TableName(); got != "notification_reads" {
		t.Fatalf("NotificationRead.TableName()=%q want %q", got, "notification_reads")
	}
	if got := (&ObsConfig{}).TableName(); got != "obs_config" {
		t.Fatalf("ObsConfig.TableName()=%q want %q", got, "obs_config")
	}
	if got := (&OperationLog{}).TableName(); got != "operation_logs" {
		t.Fatalf("OperationLog.TableName()=%q want %q", got, "operation_logs")
	}
	if got := (&Opportunity{}).TableName(); got != "opportunities" {
		t.Fatalf("Opportunity.TableName()=%q want %q", got, "opportunities")
	}
	if got := (&Order{}).TableName(); got != "order" {
		t.Fatalf("Order.TableName()=%q want %q", got, "order")
	}
	if got := (&OrderChangeRequest{}).TableName(); got != "order_change_requests" {
		t.Fatalf("OrderChangeRequest.TableName()=%q want %q", got, "order_change_requests")
	}
	if got := (&OrderDraft{}).TableName(); got != "order_drafts" {
		t.Fatalf("OrderDraft.TableName()=%q want %q", got, "order_drafts")
	}
	if got := (&PasswordHistory{}).TableName(); got != "password_history" {
		t.Fatalf("PasswordHistory.TableName()=%q want %q", got, "password_history")
	}
	if got := (&PasswordResetToken{}).TableName(); got != "password_reset_tokens" {
		t.Fatalf("PasswordResetToken.TableName()=%q want %q", got, "password_reset_tokens")
	}
	if got := (&Payment{}).TableName(); got != "payments" {
		t.Fatalf("Payment.TableName()=%q want %q", got, "payments")
	}
	if got := (&PlatformAccountConfig{}).TableName(); got != "platform_account_configs" {
		t.Fatalf("PlatformAccountConfig.TableName()=%q want %q", got, "platform_account_configs")
	}
	if got := (&PlatformChannelAccount{}).TableName(); got != "platform_channel_accounts" {
		t.Fatalf("PlatformChannelAccount.TableName()=%q want %q", got, "platform_channel_accounts")
	}
	if got := (&PlatformConfigKV{}).TableName(); got != "platform_config_kv" {
		t.Fatalf("PlatformConfigKV.TableName()=%q want %q", got, "platform_config_kv")
	}
	if got := (&ProfileBatch{}).TableName(); got != "profile_batches" {
		t.Fatalf("ProfileBatch.TableName()=%q want %q", got, "profile_batches")
	}
	if got := (&ProfileBatchMember{}).TableName(); got != "profile_batch_members" {
		t.Fatalf("ProfileBatchMember.TableName()=%q want %q", got, "profile_batch_members")
	}
	if got := (&ProfileSubjectProgress{}).TableName(); got != "profile_subject_progress" {
		t.Fatalf("ProfileSubjectProgress.TableName()=%q want %q", got, "profile_subject_progress")
	}
	if got := (&ProfileEvidencePolicy{}).TableName(); got != "agent_quality_policies" {
		t.Fatalf("ProfileEvidencePolicy.TableName()=%q want %q", got, "agent_quality_policies")
	}
	if got := (&ProfileTagReceipt{}).TableName(); got != "agent_quality_receipts" {
		t.Fatalf("ProfileTagReceipt.TableName()=%q want %q", got, "agent_quality_receipts")
	}
	if got := (&ProfileTagEvidence{}).TableName(); got != "profile_tag_evidence" {
		t.Fatalf("ProfileTagEvidence.TableName()=%q want %q", got, "profile_tag_evidence")
	}
	if got := (&ProfileTagSuggestion{}).TableName(); got != "profile_tag_suggestions" {
		t.Fatalf("ProfileTagSuggestion.TableName()=%q want %q", got, "profile_tag_suggestions")
	}
	if got := (&ProfileTagVocabulary{}).TableName(); got != "profile_tag_vocabulary" {
		t.Fatalf("ProfileTagVocabulary.TableName()=%q want %q", got, "profile_tag_vocabulary")
	}
	if got := (&QuickReply{}).TableName(); got != "quick_replies" {
		t.Fatalf("QuickReply.TableName()=%q want %q", got, "quick_replies")
	}
	if got := (&QuickReplyFolder{}).TableName(); got != "quick_reply_folders" {
		t.Fatalf("QuickReplyFolder.TableName()=%q want %q", got, "quick_reply_folders")
	}
	if got := (&Quote{}).TableName(); got != "quotes" {
		t.Fatalf("Quote.TableName()=%q want %q", got, "quotes")
	}
	if got := (&QuoteLineItem{}).TableName(); got != "quote_line_items" {
		t.Fatalf("QuoteLineItem.TableName()=%q want %q", got, "quote_line_items")
	}
	if got := (&RAGAnswerCache{}).TableName(); got != "rag_answer_cache" {
		t.Fatalf("RAGAnswerCache.TableName()=%q want %q", got, "rag_answer_cache")
	}
	if got := (&RagQueryLog{}).TableName(); got != "rag_query_logs" {
		t.Fatalf("RagQueryLog.TableName()=%q want %q", got, "rag_query_logs")
	}
	if got := (&RagMetricsDaily{}).TableName(); got != "rag_metrics_daily" {
		t.Fatalf("RagMetricsDaily.TableName()=%q want %q", got, "rag_metrics_daily")
	}
	if got := (&RagProduct{}).TableName(); got != "rag_products" {
		t.Fatalf("RagProduct.TableName()=%q want %q", got, "rag_products")
	}
	if got := (&RagRecallMonitorSnapshot{}).TableName(); got != "rag_recall_monitor_snapshots" {
		t.Fatalf("RagRecallMonitorSnapshot.TableName()=%q want %q", got, "rag_recall_monitor_snapshots")
	}
	if got := (&ReachComplianceLog{}).TableName(); got != "reach_compliance_log" {
		t.Fatalf("ReachComplianceLog.TableName()=%q want %q", got, "reach_compliance_log")
	}
	if got := (&ReachDeferredOutbound{}).TableName(); got != "reach_deferred_outbound" {
		t.Fatalf("ReachDeferredOutbound.TableName()=%q want %q", got, "reach_deferred_outbound")
	}
	if got := (&DelayedOutboundReply{}).TableName(); got != "reach_delayed_outbound" {
		t.Fatalf("DelayedOutboundReply.TableName()=%q want %q", got, "reach_delayed_outbound")
	}
	if got := (&ReachQuotaCounter{}).TableName(); got != "reach_quota_counters" {
		t.Fatalf("ReachQuotaCounter.TableName()=%q want %q", got, "reach_quota_counters")
	}
	if got := (&ReachQuotaReservation{}).TableName(); got != "reach_quota_reservations" {
		t.Fatalf("ReachQuotaReservation.TableName()=%q want %q", got, "reach_quota_reservations")
	}
	if got := (&ReplyGroupGrant{}).TableName(); got != "reply_group_grants" {
		t.Fatalf("ReplyGroupGrant.TableName()=%q want %q", got, "reply_group_grants")
	}
	if got := (&ReplyDispatchDecision{}).TableName(); got != "reply_dispatch_decisions" {
		t.Fatalf("ReplyDispatchDecision.TableName()=%q want %q", got, "reply_dispatch_decisions")
	}
	if got := (&ReplyMessageScope{}).TableName(); got != "reply_message_scopes" {
		t.Fatalf("ReplyMessageScope.TableName()=%q want %q", got, "reply_message_scopes")
	}
	if got := (&ReplyMessageReceipt{}).TableName(); got != "reply_message_receipts" {
		t.Fatalf("ReplyMessageReceipt.TableName()=%q want %q", got, "reply_message_receipts")
	}
	if got := (&ReplyMessageBatch{}).TableName(); got != "reply_message_batches" {
		t.Fatalf("ReplyMessageBatch.TableName()=%q want %q", got, "reply_message_batches")
	}
	if got := (&RetentionArchive{}).TableName(); got != "retention_archives" {
		t.Fatalf("RetentionArchive.TableName()=%q want %q", got, "retention_archives")
	}
	if got := (&RFMRule{}).TableName(); got != "rfm_rules" {
		t.Fatalf("RFMRule.TableName()=%q want %q", got, "rfm_rules")
	}
	if got := (&UserRFM{}).TableName(); got != "user_rfms" {
		t.Fatalf("UserRFM.TableName()=%q want %q", got, "user_rfms")
	}
	if got := (&SageXInstallation{}).TableName(); got != "sagex_installations" {
		t.Fatalf("SageXInstallation.TableName()=%q want %q", got, "sagex_installations")
	}
	if got := (&SageXEventReceipt{}).TableName(); got != "sagex_event_receipts" {
		t.Fatalf("SageXEventReceipt.TableName()=%q want %q", got, "sagex_event_receipts")
	}
	if got := (&SalesEvent{}).TableName(); got != "sales_events" {
		t.Fatalf("SalesEvent.TableName()=%q want %q", got, "sales_events")
	}
	if got := (&SecurityAlert{}).TableName(); got != "security_alerts" {
		t.Fatalf("SecurityAlert.TableName()=%q want %q", got, "security_alerts")
	}
	if got := (&SecurityAudit{}).TableName(); got != "security_audits" {
		t.Fatalf("SecurityAudit.TableName()=%q want %q", got, "security_audits")
	}
	if got := (&SecurityAuditItem{}).TableName(); got != "security_audit_items" {
		t.Fatalf("SecurityAuditItem.TableName()=%q want %q", got, "security_audit_items")
	}
	if got := (&ServiceProvider{}).TableName(); got != "service_providers" {
		t.Fatalf("ServiceProvider.TableName()=%q want %q", got, "service_providers")
	}
	if got := (&SessionMessage{}).TableName(); got != "session_messages" {
		t.Fatalf("SessionMessage.TableName()=%q want %q", got, "session_messages")
	}
	if got := (&SessionTag{}).TableName(); got != "session_tags" {
		t.Fatalf("SessionTag.TableName()=%q want %q", got, "session_tags")
	}
	if got := (&ShortLink{}).TableName(); got != "short_links" {
		t.Fatalf("ShortLink.TableName()=%q want %q", got, "short_links")
	}
	if got := (&ShortLinkAccess{}).TableName(); got != "short_link_accesses" {
		t.Fatalf("ShortLinkAccess.TableName()=%q want %q", got, "short_link_accesses")
	}
	if got := (&SLAPolicy{}).TableName(); got != "sla_policies" {
		t.Fatalf("SLAPolicy.TableName()=%q want %q", got, "sla_policies")
	}
	if got := (&SLAViolation{}).TableName(); got != "sla_violations" {
		t.Fatalf("SLAViolation.TableName()=%q want %q", got, "sla_violations")
	}
	if got := (&Smlist{}).TableName(); got != "smlist" {
		t.Fatalf("Smlist.TableName()=%q want %q", got, "smlist")
	}
	if got := (&SmsNumberPortabilityRecord{}).TableName(); got != "sms_number_portability_logs" {
		t.Fatalf("SmsNumberPortabilityRecord.TableName()=%q want %q", got, "sms_number_portability_logs")
	}
	if got := (&SmsDeliveryStatus{}).TableName(); got != "sms_delivery_statuses" {
		t.Fatalf("SmsDeliveryStatus.TableName()=%q want %q", got, "sms_delivery_statuses")
	}
	if got := (&SmsUnsubscribe{}).TableName(); got != "sms_unsubscribes" {
		t.Fatalf("SmsUnsubscribe.TableName()=%q want %q", got, "sms_unsubscribes")
	}
	if got := (&SOPDispatchClaim{}).TableName(); got != "sop_dispatch_claims" {
		t.Fatalf("SOPDispatchClaim.TableName()=%q want %q", got, "sop_dispatch_claims")
	}
	if got := (&SOPExecEvent{}).TableName(); got != "sop_exec_events" {
		t.Fatalf("SOPExecEvent.TableName()=%q want %q", got, "sop_exec_events")
	}
	if got := (&SOPTimer{}).TableName(); got != "sop_timers" {
		t.Fatalf("SOPTimer.TableName()=%q want %q", got, "sop_timers")
	}
	if got := (&SOPOutbox{}).TableName(); got != "sop_outbox" {
		t.Fatalf("SOPOutbox.TableName()=%q want %q", got, "sop_outbox")
	}
	if got := (&SOPTemplate{}).TableName(); got != "sop_templates" {
		t.Fatalf("SOPTemplate.TableName()=%q want %q", got, "sop_templates")
	}
	if got := (&SSOIdentity{}).TableName(); got != "sso_identities" {
		t.Fatalf("SSOIdentity.TableName()=%q want %q", got, "sso_identities")
	}
	if got := (&APILog{}).TableName(); got != "api_logs" {
		t.Fatalf("APILog.TableName()=%q want %q", got, "api_logs")
	}
	if got := (&VisitLog{}).TableName(); got != "visit_logs" {
		t.Fatalf("VisitLog.TableName()=%q want %q", got, "visit_logs")
	}
	if got := (&DailyStats{}).TableName(); got != "daily_stats" {
		t.Fatalf("DailyStats.TableName()=%q want %q", got, "daily_stats")
	}
	if got := (&SystemMetrics{}).TableName(); got != "system_metrics" {
		t.Fatalf("SystemMetrics.TableName()=%q want %q", got, "system_metrics")
	}
	if got := (&Supplier{}).TableName(); got != "suppliers" {
		t.Fatalf("Supplier.TableName()=%q want %q", got, "suppliers")
	}
	if got := (&SupplyChainAgent{}).TableName(); got != "supply_chain_agents" {
		t.Fatalf("SupplyChainAgent.TableName()=%q want %q", got, "supply_chain_agents")
	}
	if got := (&SupplyChainAccountBinding{}).TableName(); got != "supply_chain_account_bindings" {
		t.Fatalf("SupplyChainAccountBinding.TableName()=%q want %q", got, "supply_chain_account_bindings")
	}
	if got := (&SupplyChainMatchScopeAuthorization{}).TableName(); got != "supply_chain_match_scope_authorizations" {
		t.Fatalf("SupplyChainMatchScopeAuthorization.TableName()=%q want %q", got, "supply_chain_match_scope_authorizations")
	}
	if got := (&SupplyChainMatchScopeAuditEvent{}).TableName(); got != "supply_chain_match_scope_audit_events" {
		t.Fatalf("SupplyChainMatchScopeAuditEvent.TableName()=%q want %q", got, "supply_chain_match_scope_audit_events")
	}
	if got := (&SupplyChainItem{}).TableName(); got != "supply_chain_items" {
		t.Fatalf("SupplyChainItem.TableName()=%q want %q", got, "supply_chain_items")
	}
	if got := (&SupplyChainItemRevision{}).TableName(); got != "supply_chain_item_revisions" {
		t.Fatalf("SupplyChainItemRevision.TableName()=%q want %q", got, "supply_chain_item_revisions")
	}
	if got := (&SupplyChainItemEvidence{}).TableName(); got != "supply_chain_item_evidence" {
		t.Fatalf("SupplyChainItemEvidence.TableName()=%q want %q", got, "supply_chain_item_evidence")
	}
	if got := (&SupplyChainTask{}).TableName(); got != "supply_chain_tasks" {
		t.Fatalf("SupplyChainTask.TableName()=%q want %q", got, "supply_chain_tasks")
	}
	if got := (&SupplyChainTaskItem{}).TableName(); got != "supply_chain_task_items" {
		t.Fatalf("SupplyChainTaskItem.TableName()=%q want %q", got, "supply_chain_task_items")
	}
	if got := (&SupplyChainMatchPair{}).TableName(); got != "supply_chain_match_pairs" {
		t.Fatalf("SupplyChainMatchPair.TableName()=%q want %q", got, "supply_chain_match_pairs")
	}
	if got := (&SupplyChainRecommendationContribution{}).TableName(); got != "supply_chain_recommendation_contributions" {
		t.Fatalf("SupplyChainRecommendationContribution.TableName()=%q want %q", got, "supply_chain_recommendation_contributions")
	}
	if got := (&SupplyChainNotificationEvent{}).TableName(); got != "supply_chain_notification_events" {
		t.Fatalf("SupplyChainNotificationEvent.TableName()=%q want %q", got, "supply_chain_notification_events")
	}
	if got := (&SupplyChainNotificationRecipient{}).TableName(); got != "supply_chain_notification_recipients" {
		t.Fatalf("SupplyChainNotificationRecipient.TableName()=%q want %q", got, "supply_chain_notification_recipients")
	}
	if got := (&SupplyChainOutboxDelivery{}).TableName(); got != "supply_chain_outbox_deliveries" {
		t.Fatalf("SupplyChainOutboxDelivery.TableName()=%q want %q", got, "supply_chain_outbox_deliveries")
	}
	if got := (&SupplyChainOutboxDeliveryHistory{}).TableName(); got != "supply_chain_outbox_delivery_history" {
		t.Fatalf("SupplyChainOutboxDeliveryHistory.TableName()=%q want %q", got, "supply_chain_outbox_delivery_history")
	}
	if got := (&SupplyChainEmployeeAction{}).TableName(); got != "supply_chain_employee_actions" {
		t.Fatalf("SupplyChainEmployeeAction.TableName()=%q want %q", got, "supply_chain_employee_actions")
	}
	if got := (&SupplyChainTraceEvent{}).TableName(); got != "supply_chain_trace_events" {
		t.Fatalf("SupplyChainTraceEvent.TableName()=%q want %q", got, "supply_chain_trace_events")
	}
	if got := (&SupplyChainAccountGroupAssignment{}).TableName(); got != "supply_chain_account_group_assignments" {
		t.Fatalf("SupplyChainAccountGroupAssignment.TableName()=%q want %q", got, "supply_chain_account_group_assignments")
	}
	if got := (&SupplyChainAccountNotificationGroup{}).TableName(); got != "supply_chain_account_notification_groups" {
		t.Fatalf("SupplyChainAccountNotificationGroup.TableName()=%q want %q", got, "supply_chain_account_notification_groups")
	}
	if got := (&SupplyChainAccountGroupSnapshot{}).TableName(); got != "supply_chain_account_group_snapshots" {
		t.Fatalf("SupplyChainAccountGroupSnapshot.TableName()=%q want %q", got, "supply_chain_account_group_snapshots")
	}
	if got := (&SupplyChainAccountGroupAudit{}).TableName(); got != "supply_chain_account_group_audits" {
		t.Fatalf("SupplyChainAccountGroupAudit.TableName()=%q want %q", got, "supply_chain_account_group_audits")
	}
	if got := (&SupplyChainAgentRevision{}).TableName(); got != "supply_chain_agent_revisions" {
		t.Fatalf("SupplyChainAgentRevision.TableName()=%q want %q", got, "supply_chain_agent_revisions")
	}
	if got := (&SupplyChainConfigAudit{}).TableName(); got != "supply_chain_config_audits" {
		t.Fatalf("SupplyChainConfigAudit.TableName()=%q want %q", got, "supply_chain_config_audits")
	}
	if got := (&SupplyChainExtractionResult{}).TableName(); got != "supply_chain_extraction_results" {
		t.Fatalf("SupplyChainExtractionResult.TableName()=%q want %q", got, "supply_chain_extraction_results")
	}
	if got := (&SupplyChainKnowledgeFact{}).TableName(); got != "supply_chain_knowledge_facts" {
		t.Fatalf("SupplyChainKnowledgeFact.TableName()=%q want %q", got, "supply_chain_knowledge_facts")
	}
	if got := (&SupplyChainProjectionEvent{}).TableName(); got != "supply_chain_projection_events" {
		t.Fatalf("SupplyChainProjectionEvent.TableName()=%q want %q", got, "supply_chain_projection_events")
	}
	if got := (&SupplyChainMatchItemTrigger{}).TableName(); got != "supply_chain_match_item_triggers" {
		t.Fatalf("SupplyChainMatchItemTrigger.TableName()=%q want %q", got, "supply_chain_match_item_triggers")
	}
	if got := (&SupplyChainMatchTaskState{}).TableName(); got != "supply_chain_match_task_states" {
		t.Fatalf("SupplyChainMatchTaskState.TableName()=%q want %q", got, "supply_chain_match_task_states")
	}
	if got := (&SupplyChainNotificationTemplateRevision{}).TableName(); got != "supply_chain_notification_template_revisions" {
		t.Fatalf("SupplyChainNotificationTemplateRevision.TableName()=%q want %q", got, "supply_chain_notification_template_revisions")
	}
	if got := (&SupplyChainNotificationTemplateState{}).TableName(); got != "supply_chain_notification_template_states" {
		t.Fatalf("SupplyChainNotificationTemplateState.TableName()=%q want %q", got, "supply_chain_notification_template_states")
	}
	if got := (&SupplyChainNotificationTemplateRelease{}).TableName(); got != "supply_chain_notification_template_releases" {
		t.Fatalf("SupplyChainNotificationTemplateRelease.TableName()=%q want %q", got, "supply_chain_notification_template_releases")
	}
	if got := (&SupplyChainOutboxDeliveryPart{}).TableName(); got != "supply_chain_outbox_delivery_parts" {
		t.Fatalf("SupplyChainOutboxDeliveryPart.TableName()=%q want %q", got, "supply_chain_outbox_delivery_parts")
	}
	if got := (&SupplyChainItemProjection{}).TableName(); got != "supply_chain_item_projections" {
		t.Fatalf("SupplyChainItemProjection.TableName()=%q want %q", got, "supply_chain_item_projections")
	}
	if got := (&SupplyChainCustomerProfileProjection{}).TableName(); got != "supply_chain_customer_profile_projections" {
		t.Fatalf("SupplyChainCustomerProfileProjection.TableName()=%q want %q", got, "supply_chain_customer_profile_projections")
	}
	if got := (&SystemConfig{}).TableName(); got != "system_config" {
		t.Fatalf("SystemConfig.TableName()=%q want %q", got, "system_config")
	}
	if got := (&SystemConfigKV{}).TableName(); got != "system_config_kv" {
		t.Fatalf("SystemConfigKV.TableName()=%q want %q", got, "system_config_kv")
	}
	if got := (&SystemUser{}).TableName(); got != "system_users" {
		t.Fatalf("SystemUser.TableName()=%q want %q", got, "system_users")
	}
	if got := (&Tenant{}).TableName(); got != "tenants" {
		t.Fatalf("Tenant.TableName()=%q want %q", got, "tenants")
	}
	if got := (&TenantModule{}).TableName(); got != "tenant_modules" {
		t.Fatalf("TenantModule.TableName()=%q want %q", got, "tenant_modules")
	}
	if got := (&ModuleSyncLog{}).TableName(); got != "module_sync_logs" {
		t.Fatalf("ModuleSyncLog.TableName()=%q want %q", got, "module_sync_logs")
	}
	if got := (&ModuleOrder{}).TableName(); got != "module_orders" {
		t.Fatalf("ModuleOrder.TableName()=%q want %q", got, "module_orders")
	}
	if got := (&LLMWallet{}).TableName(); got != "llm_wallets" {
		t.Fatalf("LLMWallet.TableName()=%q want %q", got, "llm_wallets")
	}
	if got := (&LLMWalletTxn{}).TableName(); got != "llm_wallet_txns" {
		t.Fatalf("LLMWalletTxn.TableName()=%q want %q", got, "llm_wallet_txns")
	}
	if got := (&PlatformLLMUsageRecord{}).TableName(); got != "platform_llm_usage_records" {
		t.Fatalf("PlatformLLMUsageRecord.TableName()=%q want %q", got, "platform_llm_usage_records")
	}
	if got := (&PlatformInferenceProvider{}).TableName(); got != "platform_inference_providers" {
		t.Fatalf("PlatformInferenceProvider.TableName()=%q want %q", got, "platform_inference_providers")
	}
	if got := (&TenantSubscriptionMirror{}).TableName(); got != "tenant_subscription_mirror" {
		t.Fatalf("TenantSubscriptionMirror.TableName()=%q want %q", got, "tenant_subscription_mirror")
	}
	if got := (&ToolCallAudit{}).TableName(); got != "tool_call_audits" {
		t.Fatalf("ToolCallAudit.TableName()=%q want %q", got, "tool_call_audits")
	}
	if got := (&TraceEvalLog{}).TableName(); got != "trace_eval_log" {
		t.Fatalf("TraceEvalLog.TableName()=%q want %q", got, "trace_eval_log")
	}
	if got := (&TraceEvent{}).TableName(); got != "trace_events" {
		t.Fatalf("TraceEvent.TableName()=%q want %q", got, "trace_events")
	}
	if got := (&UnknownQuestion{}).TableName(); got != "unknown_questions" {
		t.Fatalf("UnknownQuestion.TableName()=%q want %q", got, "unknown_questions")
	}
	if got := (&UnknownQuestionCluster{}).TableName(); got != "unknown_question_clusters" {
		t.Fatalf("UnknownQuestionCluster.TableName()=%q want %q", got, "unknown_question_clusters")
	}
	if got := (&UnknownQuestionReviewLog{}).TableName(); got != "unknown_question_review_logs" {
		t.Fatalf("UnknownQuestionReviewLog.TableName()=%q want %q", got, "unknown_question_review_logs")
	}
	if got := (&UpgradeTask{}).TableName(); got != "upgrade_tasks" {
		t.Fatalf("UpgradeTask.TableName()=%q want %q", got, "upgrade_tasks")
	}
	if got := (&MigrationRecord{}).TableName(); got != "migration_records" {
		t.Fatalf("MigrationRecord.TableName()=%q want %q", got, "migration_records")
	}
	if got := (&MigrationCheckpoint{}).TableName(); got != "migration_checkpoints" {
		t.Fatalf("MigrationCheckpoint.TableName()=%q want %q", got, "migration_checkpoints")
	}
	if got := (&User{}).TableName(); got != "user" {
		t.Fatalf("User.TableName()=%q want %q", got, "user")
	}
	if got := (&UserTag{}).TableName(); got != "user_tags" {
		t.Fatalf("UserTag.TableName()=%q want %q", got, "user_tags")
	}
	if got := (&UserBlacklist{}).TableName(); got != "user_blacklist" {
		t.Fatalf("UserBlacklist.TableName()=%q want %q", got, "user_blacklist")
	}
	if got := (&UserMFA{}).TableName(); got != "user_mfa" {
		t.Fatalf("UserMFA.TableName()=%q want %q", got, "user_mfa")
	}
	if got := (&VisitorIngressOutbox{}).TableName(); got != "visitor_ingress_outbox" {
		t.Fatalf("VisitorIngressOutbox.TableName()=%q want %q", got, "visitor_ingress_outbox")
	}
	if got := (&WebVitalRecord{}).TableName(); got != "web_vital_records" {
		t.Fatalf("WebVitalRecord.TableName()=%q want %q", got, "web_vital_records")
	}
	if got := (&RagEvalQuestion{}).TableName(); got != "rag_eval_questions" {
		t.Fatalf("RagEvalQuestion.TableName()=%q want %q", got, "rag_eval_questions")
	}
	if got := (&RagEvalRun{}).TableName(); got != "rag_eval_runs" {
		t.Fatalf("RagEvalRun.TableName()=%q want %q", got, "rag_eval_runs")
	}
	if got := (&WorkflowVersion{}).TableName(); got != "workflow_versions" {
		t.Fatalf("WorkflowVersion.TableName()=%q want %q", got, "workflow_versions")
	}
	if got := (&WorkflowExecution{}).TableName(); got != "workflow_executions" {
		t.Fatalf("WorkflowExecution.TableName()=%q want %q", got, "workflow_executions")
	}
	if got := (&WorkflowNodeExecution{}).TableName(); got != "workflow_node_executions" {
		t.Fatalf("WorkflowNodeExecution.TableName()=%q want %q", got, "workflow_node_executions")
	}
}

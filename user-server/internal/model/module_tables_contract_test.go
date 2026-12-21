package model

import "testing"

func TestModuleTableOwners_QualityLeadProfileAndReplyLifecycles(t *testing.T) {
	for _, expected := range []struct {
		table string
		owner string
	}{
		{"agent_quality_policies", ModuleCore},
		{"agent_quality_receipts", ModuleCore},
		{"agent_quality_reviews", ModuleCore},
		{"agent_quality_samples", ModuleCore},
		{"agent_review_verdicts", ModuleCore},
		{"agent_work_failures", ModuleCore},
		{"employee_notify_preferences", ModuleCore},
		{"tenant_notify_senders", ModuleCore},
		{"customer_origin_repair_batches", ModuleCustomer},
		{"customer_origin_repair_items", ModuleCustomer},
		{"lead_demand_evidence", ModuleCustomer},
		{"lead_notice_events", ModuleCustomer},
		{"agent_scheduler_slots", ModuleCustomer},
		{"profile_batches", ModuleCustomer},
		{"profile_batch_members", ModuleCustomer},
		{"profile_subject_progress", ModuleCustomer},
		{"profile_tag_evidence", ModuleCustomer},
		{"profile_tag_suggestions", ModuleCustomer},
		{"profile_tag_vocabulary", ModuleCustomer},
		{"reply_group_grants", ModuleInbox},
		{"reply_dispatch_decisions", ModuleInbox},
		{"message_hub", ModuleCore},
		{"conversation_message_dispositions", ModuleCore},
		{"ai_reply_recovery", ModuleCore},
		{"reply_message_receipts", ModuleInbox},
		{"reply_message_batches", ModuleInbox},
		{"lead_analysis_cycles", ModuleCustomer},
		{"customer_profile_tasks", ModuleCustomer},
	} {
		t.Run(expected.table, func(t *testing.T) {
			if owner := OwnerOfTable(expected.table); owner != expected.owner {
				t.Fatalf("表 %s 应归属 %s，实际 %s", expected.table, expected.owner, owner)
			}
		})
	}
}

func TestModuleTableOwners_SupplyChainLifecycle(t *testing.T) {
	for _, table := range []string{
		"supply_chain_account_group_assignments",
		"supply_chain_account_group_audits",
		"supply_chain_account_group_snapshots",
		"supply_chain_account_notification_groups",
		"supply_chain_account_bindings",
		"supply_chain_agent_revisions",
		"supply_chain_agents",
		"supply_chain_config_audits",
		"supply_chain_employee_actions",
		"supply_chain_extraction_results",
		"supply_chain_item_evidence",
		"supply_chain_item_projections",
		"supply_chain_item_revisions",
		"supply_chain_items",
		"supply_chain_knowledge_facts",
		"supply_chain_match_pairs",
		"supply_chain_match_scope_audit_events",
		"supply_chain_match_scope_authorizations",
		"supply_chain_match_item_triggers",
		"supply_chain_match_task_states",
		"supply_chain_notification_events",
		"supply_chain_notification_recipients",
		"supply_chain_notification_template_releases",
		"supply_chain_notification_template_revisions",
		"supply_chain_notification_template_states",
		"supply_chain_outbox_deliveries",
		"supply_chain_outbox_delivery_history",
		"supply_chain_outbox_delivery_parts",
		"supply_chain_projection_events",
		"supply_chain_recommendation_contributions",
		"supply_chain_task_items",
		"supply_chain_tasks",
		"supply_chain_trace_events",
		"supply_chain_customer_profile_projections",
	} {
		t.Run(table, func(t *testing.T) {
			if owner := OwnerOfTable(table); owner != ModuleCustomer {
				t.Fatalf("table %s should belong to %s, got %s", table, ModuleCustomer, owner)
			}
		})
	}
}

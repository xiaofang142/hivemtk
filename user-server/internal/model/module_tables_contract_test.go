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

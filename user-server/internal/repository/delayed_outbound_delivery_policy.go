package repository

import "fmt"

const activeDelayedLeasePredicate = `btrim(claim_token) <> '' AND claimed_at BETWEEN created_at AND clock_timestamp()
	AND lease_until > clock_timestamp() AND send_at <= clock_timestamp()`

func quietHoursDeliveryPredicate(table string) string {
	qualifier := table
	if qualifier == "" {
		qualifier = "message_hub"
	}
	prefix := qualifier + "."
	extra := "COALESCE(NULLIF(" + prefix + "extra, ''), '{}')::jsonb"
	return "COALESCE(" + extra + "->'quiet_hours_hold', 'false'::jsonb) = 'false'::jsonb"
}

func trustedDelayedReplyMetadata(extra string) string {
	return "jsonb_typeof(" + extra + ") = 'object' " +
		"AND COALESCE(" + extra + "->'unknown', 'false'::jsonb) = 'false'::jsonb AND COALESCE(" + extra + "->'partial', 'false'::jsonb) = 'false'::jsonb " +
		"AND COALESCE(" + extra + "->>'history_only', 'false') = 'false' AND COALESCE(" + extra + "->>'is_backfill', 'false') = 'false' " +
		"AND COALESCE(" + extra + "->>'backfill', 'false') = 'false' AND COALESCE(" + extra + "->>'time_untrusted', 'false') = 'false' " +
		"AND COALESCE(" + extra + "->>'sagex', 'false') = 'false' AND COALESCE(" + extra + "->>'ctx.sagex', 'false') = 'false' " +
		"AND COALESCE(" + extra + "->>'event_id_untrusted', 'false') = 'false' AND NOT jsonb_exists(" + extra + ", 'original_occurred_at') " +
		"AND lower(btrim(COALESCE(" + extra + "->>'direction_observed', ''))) <> 'unknown' " +
		"AND NOT jsonb_exists(" + extra + ", 'duplicate_of') AND COALESCE(" + extra + "->>'delivery_kind', '') <> 'audit'"
}

func delayedOutboundDeliveryPredicate(table string) string {
	qualifier := table
	if qualifier == "" {
		qualifier = "message_hub"
	}
	prefix := qualifier + "."
	extra := "COALESCE(NULLIF(" + prefix + "extra, ''), '{}')::jsonb"
	return quietHoursDeliveryPredicate(table) + " AND NOT EXISTS (" +
		"SELECT 1 FROM reach_delayed_outbound AS delayed " +
		"WHERE delayed.tenant_id = " + prefix + "tenant_id " +
		"AND delayed.platform = " + prefix + "platform " +
		"AND delayed.account_id = " + prefix + "account_id " +
		"AND delayed.conversation_id = " + prefix + "conversation_id " +
		"AND delayed.is_group = " + prefix + "is_group " +
		"AND (NOT delayed.is_group OR delayed.group_id = " + prefix + "group_id) " +
		"AND (COALESCE(delayed.hub_extra->>'account_namespace', '') = '' OR delayed.hub_extra->>'account_namespace' = " + extra + "->>'account_namespace') " +
		"AND delayed.correlation_id = COALESCE(NULLIF(" + extra + "->>'correlation_id', ''), " + extra + "->>'llm_correlation_id', '') " +
		"AND delayed.correlation_id <> '' AND COALESCE(delayed.status, '') <> 'sent')"
}

func delayedOutboundIntentPredicate(table string) string {
	qualifier := table
	if qualifier == "" {
		qualifier = "reach_delayed_outbound"
	}
	prefix := qualifier + "."
	extra := "COALESCE(" + prefix + "hub_extra, '{}'::jsonb)"
	quietHours := "(" + prefix + "kind = 'quiet_hours' AND " + extra + "->'quiet_hours_hold' = 'true'::jsonb)"
	sendRetry := "(" + prefix + "kind = 'send_retry' AND COALESCE(" + extra + "->'quiet_hours_hold', 'false'::jsonb) = 'false'::jsonb)"
	return prefix + "tenant_id > 0 AND btrim(" + prefix + "platform) <> '' AND btrim(" + prefix + "account_id) <> '' " +
		"AND btrim(" + prefix + "conversation_id) <> '' AND btrim(" + prefix + "sender_id) <> '' " +
		"AND (NOT " + prefix + "is_group OR btrim(" + prefix + "group_id) <> '') " +
		"AND btrim(" + prefix + "correlation_id) <> '' AND " + prefix + "sent_at IS NULL " +
		"AND " + prefix + "created_at <= clock_timestamp() AND " + prefix + "send_at >= clock_timestamp() - interval '24 hours' " +
		"AND (" + prefix + "status <> 'pending' OR (COALESCE(" + prefix + "claim_token, '') = '' AND " + prefix + "claimed_at IS NULL AND " + prefix + "lease_until IS NULL)) " +
		"AND COALESCE(" + extra + "->>'correlation_id', " + prefix + "correlation_id) = " + prefix + "correlation_id " +
		"AND COALESCE(" + extra + "->>'llm_correlation_id', " + prefix + "correlation_id) = " + prefix + "correlation_id " +
		"AND COALESCE(" + extra + "->>'delivery_state', '') IN ('', 'pending', 'send_failed') AND " + trustedDelayedReplyMetadata(extra) + " " +
		"AND NOT EXISTS (SELECT 1 FROM reach_delayed_outbound AS other_task WHERE other_task.tenant_id = " + prefix + "tenant_id " +
		"AND other_task.correlation_id = " + prefix + "correlation_id AND other_task.id <> " + prefix + "id) " +
		"AND (" + quietHours + " OR " + sendRetry + ")"
}

func delayedOutboundReplayPredicate(table string) string {
	if table == "" {
		table = "reach_delayed_outbound"
	}
	return delayedOutboundIntentPredicate(table) + fmt.Sprintf(` AND EXISTS (
		SELECT 1 FROM message_hub AS original
		CROSS JOIN LATERAL (SELECT NULLIF(original.extra, '')::jsonb AS metadata) AS saved
		WHERE original.tenant_id = %[1]s.tenant_id AND original.platform = %[1]s.platform
			AND original.account_id = %[1]s.account_id AND original.conversation_id = %[1]s.conversation_id
			AND original.direction = 'outbound' AND original.receiver_id = %[1]s.sender_id
			AND original.is_group = %[1]s.is_group AND (NOT original.is_group OR original.group_id = %[1]s.group_id)
			AND original.status = 'pending' AND original.deleted_at IS NULL AND original.recalled_at IS NULL
			AND original.claimed_at IS NULL AND original.push_attempts = 0 AND COALESCE(original.platform_msg_id, '') = ''
			AND original.push_error NOT IN ('ack_unknown', 'outbound_commit_expired', 'outbound_push_exhausted', 'outbound_stale_expired', 'outbound_orphan_expired')
			AND NOT starts_with(original.push_error, 'reconciled_unknown:') AND NOT jsonb_exists(saved.metadata, 'outbound_protocol')
			AND COALESCE(saved.metadata->>'delivery_state', '') IN ('', 'pending', 'send_failed')
			AND original.content = %[1]s.content AND saved.metadata->>'correlation_id' = %[1]s.correlation_id
			AND saved.metadata->>'origin' = %[1]s.origin AND saved.metadata->>'turn_id' = %[1]s.hub_extra->>'turn_id'
			AND saved.metadata->>'account_namespace' = %[1]s.hub_extra->>'account_namespace'
			AND saved.metadata->>'source_message_id' = %[1]s.hub_extra->>'source_message_id'
			AND saved.metadata->'reply_message_batch_id' IS NOT DISTINCT FROM %[1]s.hub_extra->'reply_message_batch_id'
			AND saved.metadata->'cards' IS NOT DISTINCT FROM %[1]s.cards->'cards'
			AND COALESCE(saved.metadata->>'session_id', '') = COALESCE(%[1]s.session_id, '')
			AND COALESCE(saved.metadata->'quiet_hours_hold', 'false'::jsonb) = COALESCE(%[1]s.hub_extra->'quiet_hours_hold', 'false'::jsonb)
			AND %[2]s AND %[3]s AND %[4]s
		)`, table, trustedDelayedReplyMetadata("saved.metadata"), outboundReplySourcePredicate("original"), outboundReplyAuthorizationPredicate("original"))
}

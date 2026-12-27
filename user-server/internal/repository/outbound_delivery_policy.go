package repository

import "fmt"

func outboundDeliveryPredicate(table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	extra := "COALESCE(NULLIF(" + prefix + "extra, ''), '{}')::jsonb"
	return "NOT jsonb_exists(" + extra + ", 'duplicate_of') AND " +
		"COALESCE(" + extra + "->>'delivery_kind', '') <> 'audit'"
}

const consumedReplyBatchPredicate = `EXISTS (
	SELECT 1 FROM reply_message_batches AS batch
	JOIN reply_message_scopes AS scope ON scope.tenant_id = batch.tenant_id AND scope.scope_id = batch.scope_id
	JOIN reply_message_receipts AS registered ON registered.tenant_id = scope.tenant_id AND registered.scope_id = scope.scope_id
		AND registered.hub_id = source.id
	WHERE batch.tenant_id = source.tenant_id AND batch.batch_id = NULLIF(outgoing.metadata->>'reply_message_batch_id', '')
		AND batch.status = 'completed' AND batch.lease_token = '' AND scope.active_batch_id <> batch.batch_id
		AND batch.lease_until BETWEEN outgoing.created_at AND statement_timestamp() + interval '5 seconds'
		AND batch.consumed_at BETWEEN floor(extract(epoch FROM outgoing.created_at) * 1000) AND floor(extract(epoch FROM batch.lease_until) * 1000)
		AND batch.created_at <= outgoing.created_at AND registered.created_at <= outgoing.created_at
		AND registered.state IN ('pending', 'frozen', 'consumed')
		AND scope.canonical_account_id > 0 AND scope.group_code = source.group_code AND scope.account_id = source.account_id
		AND (outgoing.metadata->>'delivery_route' IS DISTINCT FROM 'channelbus' OR scope.account_id = scope.canonical_account_id::text)
		AND scope.namespace = outgoing.metadata->>'account_namespace' AND scope.is_group = source.is_group
		AND scope.conversation_id = CASE WHEN source.is_group THEN source.group_id ELSE source.conversation_id END
		AND CASE WHEN jsonb_typeof(batch.message_ids) = 'array' THEN (
			SELECT count(*) BETWEEN 1 AND 10000 AND count(*) = jsonb_array_length(batch.message_ids) AND bool_and(receipt.state = 'consumed')
				AND jsonb_agg(receipt.hub_id::text) <@ batch.message_ids
			FROM reply_message_receipts AS receipt
			WHERE receipt.tenant_id = batch.tenant_id AND receipt.scope_id = batch.scope_id AND receipt.batch_id = batch.batch_id
		) ELSE false END
)`

func outboundQueuePredicate(table string) string {
	extra := "COALESCE(NULLIF(" + table + ".extra, ''), '{}')::jsonb"
	return trustedDelayedReplyMetadata(extra) + " AND " + delayedOutboundDeliveryPredicate(table) + fmt.Sprintf(`
	AND %[1]s.recalled_at IS NULL AND COALESCE(%[1]s.platform_msg_id, '') = ''
	AND %[1]s.push_error NOT IN ('ack_unknown', 'outbound_commit_expired', 'outbound_push_exhausted', 'outbound_stale_expired', 'outbound_orphan_expired')
	AND NOT starts_with(%[1]s.push_error, 'reconciled_unknown:')
	AND COALESCE(%[2]s->>'delivery_state', '') IN ('', 'pending', 'send_failed')
	AND ((%[1]s.push_attempts = 0 AND %[1]s.status <> 'inflight' AND NOT jsonb_exists(%[2]s, 'outbound_protocol'))
		OR (%[1]s.push_attempts > 0 AND %[2]s->'outbound_protocol' = '4'::jsonb))
	AND ((%[1]s.status = 'inflight' AND %[1]s.claimed_at <= statement_timestamp() + interval '5 seconds')
		OR (%[1]s.status <> 'inflight' AND %[1]s.claimed_at IS NULL))`, table, extra)
}

func inboundReplyRoutePredicate(table string) string {
	return fmt.Sprintf(`(
		(outgoing.metadata->>'delivery_route' IS DISTINCT FROM 'channelbus'
			AND NOT jsonb_exists(incoming.metadata, 'sagex') AND COALESCE(incoming.metadata->>'ctx.sagex', 'false') = 'false')
		OR (outgoing.metadata->>'delivery_route' = 'channelbus'
			AND %[1]s.is_ai_reply AND %[1]s.msg_type = 'text' AND NOT source.is_group
			AND source.group_code = 'sagex'
			AND incoming.metadata->>'ingress_entry' = 'gateway' AND incoming.metadata->>'account_namespace' = 'channel'
			AND incoming.metadata->>'sender_type' IN ('customer', 'user')
			AND outgoing.metadata->>'target_type' = 'private'
			AND outgoing.metadata->>'target_name' = NULLIF(btrim(source.sender_name), ''))
	)`, table)
}

func outboundReplySourcePredicate(table string) string {
	return fmt.Sprintf(`%[1]s.tenant_id > 0 AND btrim(%[1]s.group_code) <> '' AND btrim(%[1]s.account_id) <> ''
	AND btrim(%[1]s.conversation_id) <> '' AND %[1]s.sender_id = %[1]s.account_id
	AND %[1]s.created_at BETWEEN statement_timestamp() - interval '5 minutes' AND statement_timestamp() + interval '5 seconds'
	AND EXISTS (
		SELECT 1 FROM message_hub AS source
		CROSS JOIN LATERAL (SELECT NULLIF(%[1]s.extra, '')::jsonb AS metadata, %[1]s.created_at AS created_at) AS outgoing
		CROSS JOIN LATERAL (SELECT NULLIF(source.extra, '')::jsonb AS metadata) AS incoming
		WHERE source.tenant_id = %[1]s.tenant_id AND source.group_code = %[1]s.group_code AND source.account_id = %[1]s.account_id
			AND source.conversation_id = %[1]s.conversation_id AND source.is_group = %[1]s.is_group
			AND (NOT source.is_group OR (btrim(source.group_id) <> '' AND source.group_id = %[1]s.group_id))
			AND btrim(source.sender_id) <> '' AND source.sender_id = %[1]s.receiver_id
			AND source.msg_id = NULLIF(outgoing.metadata->>'source_message_id', '') AND outgoing.metadata->>'source_direction' = 'inbound'
			AND source.direction = 'inbound' AND source.status = 'received' AND NOT source.is_ai_reply AND source.deleted_at IS NULL AND source.recalled_at IS NULL
			AND %[2]s
			AND source.created_at BETWEEN statement_timestamp() - interval '5 minutes' AND outgoing.created_at
			AND COALESCE(source.occurred_at, source.sent_at) BETWEEN statement_timestamp() - interval '5 minutes' AND LEAST(source.created_at, statement_timestamp()) + interval '5 seconds'
			AND incoming.metadata->>'turn_id' ~ '^[0-9a-f]{64}$' AND incoming.metadata->>'turn_id' = outgoing.metadata->>'turn_id'
			AND (COALESCE(incoming.metadata->>'bridge', 'false') = 'false' OR incoming.metadata->>'ingress_entry' = 'gateway')
			AND lower(btrim(COALESCE(incoming.metadata->>'sender_type', ''))) IN ('', 'customer', 'user')
			AND incoming.metadata->>'account_namespace' IN ('channel', 'platform')
			AND incoming.metadata->>'account_namespace' = outgoing.metadata->>'account_namespace'
			AND %[4]s AND NOT jsonb_exists(outgoing.metadata, 'sagex')
			AND outgoing.metadata->'canonical_outbound' = 'true'::jsonb AND btrim(outgoing.metadata->>'correlation_id') <> ''
			AND COALESCE(outgoing.metadata->>'llm_correlation_id', outgoing.metadata->>'correlation_id') = outgoing.metadata->>'correlation_id'
			AND right(%[1]s.msg_id, length(outgoing.metadata->>'correlation_id') + 5) = '-out-' || (outgoing.metadata->>'correlation_id')
			AND ((NOT %[1]s.is_ai_reply AND outgoing.metadata->>'origin' = 'human' AND NOT jsonb_exists(outgoing.metadata, 'reply_message_batch_id'))
				OR (%[1]s.is_ai_reply AND outgoing.metadata->>'origin' = 'ai' AND %[3]s))
	)`, table, trustedReplyMetadata("incoming.metadata"), consumedReplyBatchPredicate, inboundReplyRoutePredicate(table))
}

func outboundSagexRawChannelPredicate(table string) string {
	qualifier := "message_hub"
	if table != "" {
		qualifier = table
	}
	extra := "COALESCE(NULLIF(" + qualifier + ".extra, ''), '{}')::jsonb"
	return "(" + qualifier + ".group_code <> 'sagex' OR LOWER(COALESCE(BTRIM(" + extra + "->>'source_channel'), '')) NOT IN ('', 'sagex'))"
}

func outboundDeliveryEligibilityPredicate(table string) string {
	return outboundQueuePredicate(table) + " AND " + outboundReplySourcePredicate(table) + " AND " + outboundReplyAuthorizationPredicate(table) + " AND " + outboundSagexRawChannelPredicate(table)
}

func outboundReplyAuthorizationPredicate(table string) string {
	qualifier := "message_hub"
	if table != "" {
		qualifier = table
	}
	extra := "COALESCE(NULLIF(" + qualifier + ".extra, ''), '{}')::jsonb"
	return "(NOT " + qualifier + ".is_ai_reply OR EXISTS (" +
		"SELECT 1 FROM reply_message_batches AS reply_batch " +
		"JOIN reply_message_scopes AS reply_scope ON reply_scope.tenant_id = reply_batch.tenant_id AND reply_scope.scope_id = reply_batch.scope_id " +
		"JOIN reply_message_receipts AS reply_receipt ON reply_receipt.tenant_id = reply_scope.tenant_id AND reply_receipt.scope_id = reply_scope.scope_id " +
		"JOIN message_hub AS reply_source ON reply_source.tenant_id = reply_receipt.tenant_id AND reply_source.id = reply_receipt.hub_id " +
		"JOIN channel_accounts AS reply_account ON reply_account.tenant_id = reply_scope.tenant_id AND reply_account.id = reply_scope.canonical_account_id " +
		"WHERE reply_batch.tenant_id = " + qualifier + ".tenant_id AND reply_batch.batch_id = " + extra + "->>'reply_message_batch_id' " +
		"AND reply_batch.status = 'completed' AND reply_batch.lease_token = '' AND reply_batch.consumed_at > 0 " +
		"AND reply_receipt.hub_id = reply_source.id AND reply_receipt.state IN ('pending','frozen','consumed') " +
		"AND reply_source.direction = 'inbound' AND reply_source.status = 'received' AND NOT reply_source.is_ai_reply " +
		"AND reply_source.deleted_at IS NULL AND reply_source.recalled_at IS NULL " +
		"AND reply_source.group_code = " + qualifier + ".group_code AND reply_source.account_id = " + qualifier + ".account_id " +
		"AND reply_source.conversation_id = " + qualifier + ".conversation_id AND reply_source.is_group = " + qualifier + ".is_group " +
		"AND (NOT reply_source.is_group OR reply_source.group_id = " + qualifier + ".group_id) " +
		"AND reply_source.msg_id = " + extra + "->>'source_message_id' AND reply_source.sender_id = " + qualifier + ".receiver_id " +
		"AND reply_scope.canonical_account_id > 0 AND reply_scope.group_code = " + qualifier + ".group_code " +
		"AND reply_scope.account_id = " + qualifier + ".account_id AND reply_scope.namespace = " + extra + "->>'account_namespace' " +
		"AND reply_scope.is_group = " + qualifier + ".is_group " +
		"AND reply_scope.conversation_id = CASE WHEN " + qualifier + ".is_group THEN " + qualifier + ".group_id ELSE " + qualifier + ".conversation_id END " +
		"AND reply_account.status = 1 AND reply_account.auto_reply_agent_id IS NOT NULL " +

		"AND CASE WHEN reply_scope.is_group THEN reply_account.group_reply_enabled ELSE reply_account.private_reply_enabled END " +
		"AND ((COALESCE(" + extra + "->>'reply_authorization_checked', 'false') <> 'true' AND NOT EXISTS (SELECT 1 FROM agent_quality_policies AS active_policy " +
		"WHERE active_policy.tenant_id = reply_scope.tenant_id AND active_policy.account_id = reply_scope.canonical_account_id " +
		"AND active_policy.module = 'reply' AND active_policy.mode IN ('paused', 'enforce') AND active_policy.is_current)) OR EXISTS (" +
		"SELECT 1 FROM agent_quality_policies AS policy WHERE policy.tenant_id = reply_scope.tenant_id " +
		"AND policy.group_code = reply_scope.group_code AND policy.account_id = reply_scope.canonical_account_id " +
		"AND policy.agent_id = reply_account.auto_reply_agent_id AND policy.module = 'reply' AND policy.mode = 'enforce' AND policy.is_current " +
		"AND COALESCE(" + extra + "->>'reply_authorization_checked', 'false') = 'true' " +
		"AND policy.version::text = " + extra + "->>'reply_authorization_policy_version' " +
		"AND policy.account_id::text = " + extra + "->>'reply_authorization_account_id' " +
		"AND policy.agent_id::text = " + extra + "->>'reply_authorization_agent_id' " +
		"AND (NOT reply_scope.is_group OR EXISTS (SELECT 1 FROM reply_group_grants AS grant_row " +
		"WHERE grant_row.tenant_id = policy.tenant_id AND grant_row.account_id = policy.account_id " +
		"AND grant_row.group_code = policy.group_code AND grant_row.agent_id = policy.agent_id " +
		"AND grant_row.group_id = " + qualifier + ".group_id " +
		"AND grant_row.id::text = " + extra + "->>'reply_authorization_grant_id' " +
		"AND grant_row.version::text = " + extra + "->>'reply_authorization_grant_version' AND grant_row.revoked_at IS NULL))))))"
}

func outboundRecoverableErrorPredicate(table string) string {
	return outboundDeliveryEligibilityPredicate(table) + ` AND excluded.is_ai_reply = message_hub.is_ai_reply
		AND excluded.sender_id = message_hub.sender_id AND excluded.receiver_id = message_hub.receiver_id
		AND excluded.is_group = message_hub.is_group AND (NOT excluded.is_group OR excluded.group_id = message_hub.group_id)
		AND excluded.push_attempts = 0 AND excluded.claimed_at IS NULL AND excluded.deleted_at IS NULL
		AND excluded.recalled_at IS NULL AND COALESCE(excluded.platform_msg_id, '') = '' AND excluded.push_error = ''
		AND NULLIF(excluded.extra, '')::jsonb = NULLIF(message_hub.extra, '')::jsonb`
}

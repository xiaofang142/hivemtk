package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type SupplyChainMigration struct {
	db *gorm.DB
}

func NewSupplyChainMigration(db *gorm.DB) *SupplyChainMigration {
	return &SupplyChainMigration{db: db}
}

func (*SupplyChainMigration) Version() string { return "v3.166.0" }

func (*SupplyChainMigration) Name() string { return "供应链智能体默认关闭数据模型" }

func (m *SupplyChainMigration) Description() string { return m.Name() }

func (m *SupplyChainMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil || ctx == nil {
		return fmt.Errorf("supply chain migration database or context unavailable")
	}
	db := m.db.WithContext(tenant.WithSystemScope(ctx))
	if err := db.AutoMigrate(
		&model.SupplyChainAgent{},
		&model.SupplyChainAgentRevision{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
		&model.SupplyChainItemProjection{},
		&model.SupplyChainCustomerProfileProjection{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainOutboxDeliveryHistory{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
	); err != nil {
		return err
	}
	for _, statement := range supplyChainConstraints {
		if err := db.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply chain constraint: %w", err)
		}
	}
	return nil
}

var supplyChainConstraints = []string{
	`DROP INDEX IF EXISTS uq_supply_chain_item_tenant_customer`,
	`DROP INDEX IF EXISTS uq_supply_chain_revision_tenant_item`,
	`DROP INDEX IF EXISTS uq_supply_chain_pair_scope`,
	`CREATE INDEX IF NOT EXISTS idx_supply_chain_pair_scope ON supply_chain_match_pairs (tenant_id, match_scope_id, match_scope_version)`,
	`DROP INDEX IF EXISTS uq_supply_chain_employee_action`,
	`DROP INDEX IF EXISTS uq_supply_chain_task_item_identity`,
	`CREATE INDEX IF NOT EXISTS idx_supply_chain_task_item_item ON supply_chain_task_items (tenant_id, item_id)`,
	`DROP INDEX IF EXISTS uq_supply_chain_template_revision_id`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_template_revision_id ON supply_chain_notification_template_revisions (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_agent_tenant_id ON supply_chain_agents (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_binding_tenant_account ON supply_chain_account_bindings (tenant_id, id, channel_account_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_scope_tenant_id ON supply_chain_match_scope_authorizations (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_scope_tenant_version ON supply_chain_match_scope_authorizations (tenant_id, id, version)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_item_tenant_id ON supply_chain_items (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_revision_tenant_item_version ON supply_chain_item_revisions (tenant_id, item_id, revision)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_evidence_tenant_revision_id ON supply_chain_item_evidence (tenant_id, item_id, item_revision, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_knowledge_fact_evidence_tenant ON supply_chain_knowledge_facts (tenant_id, item_id, item_revision, evidence_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_task_tenant_id ON supply_chain_tasks (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_task_item ON supply_chain_task_items (tenant_id, task_id, ordinal)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_pair_tenant_id ON supply_chain_match_pairs (tenant_id, id)`,
	`DROP INDEX IF EXISTS uq_supply_chain_notification_event`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_notification_event ON supply_chain_notification_events (tenant_id, pair_id, channel_account_id, group_code)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_notification_tenant_id ON supply_chain_notification_events (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_recipient_tenant_id ON supply_chain_notification_recipients (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_contribution_pair_tenant ON supply_chain_recommendation_contributions (tenant_id, pair_id, customer_id, role)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_outbox_idempotency ON supply_chain_outbox_deliveries (tenant_id, idempotency_key)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_outbox_tenant_id ON supply_chain_outbox_deliveries (tenant_id, id)`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_binding_agent_tenant') THEN ALTER TABLE supply_chain_account_bindings ADD CONSTRAINT fk_supply_chain_binding_agent_tenant FOREIGN KEY (tenant_id, agent_id) REFERENCES supply_chain_agents (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_scope_audit_authorization_tenant') THEN ALTER TABLE supply_chain_match_scope_audit_events ADD CONSTRAINT fk_supply_chain_scope_audit_authorization_tenant FOREIGN KEY (tenant_id, authorization_id) REFERENCES supply_chain_match_scope_authorizations (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_revision_item_tenant') THEN ALTER TABLE supply_chain_item_revisions ADD CONSTRAINT fk_supply_chain_revision_item_tenant FOREIGN KEY (tenant_id, item_id) REFERENCES supply_chain_items (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_evidence_revision_tenant') THEN ALTER TABLE supply_chain_item_evidence ADD CONSTRAINT fk_supply_chain_evidence_revision_tenant FOREIGN KEY (tenant_id, item_id, item_revision) REFERENCES supply_chain_item_revisions (tenant_id, item_id, revision); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_knowledge_fact_revision_tenant') THEN ALTER TABLE supply_chain_knowledge_facts ADD CONSTRAINT fk_supply_chain_knowledge_fact_revision_tenant FOREIGN KEY (tenant_id, item_id, item_revision) REFERENCES supply_chain_item_revisions (tenant_id, item_id, revision); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_knowledge_fact_evidence_tenant') THEN ALTER TABLE supply_chain_knowledge_facts ADD CONSTRAINT fk_supply_chain_knowledge_fact_evidence_tenant FOREIGN KEY (tenant_id, item_id, item_revision, evidence_id) REFERENCES supply_chain_item_evidence (tenant_id, item_id, item_revision, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_item_projection_item_tenant') THEN ALTER TABLE supply_chain_item_projections ADD CONSTRAINT fk_supply_chain_item_projection_item_tenant FOREIGN KEY (tenant_id, item_id) REFERENCES supply_chain_items (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_item_projection_revision_tenant') THEN ALTER TABLE supply_chain_item_projections ADD CONSTRAINT fk_supply_chain_item_projection_revision_tenant FOREIGN KEY (tenant_id, item_id, revision) REFERENCES supply_chain_item_revisions (tenant_id, item_id, revision); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_item_projection_evidence_count') THEN ALTER TABLE supply_chain_item_projections ADD CONSTRAINT ck_supply_chain_item_projection_evidence_count CHECK (evidence_count >= 0); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_task_account_tenant') THEN ALTER TABLE supply_chain_tasks ADD CONSTRAINT fk_supply_chain_task_account_tenant FOREIGN KEY (tenant_id, channel_account_id) REFERENCES supply_chain_account_bindings (tenant_id, channel_account_id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_pair_buyer_revision_tenant') THEN ALTER TABLE supply_chain_match_pairs ADD CONSTRAINT fk_supply_chain_pair_buyer_revision_tenant FOREIGN KEY (tenant_id, buyer_item_id, buyer_revision) REFERENCES supply_chain_item_revisions (tenant_id, item_id, revision); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_pair_seller_revision_tenant') THEN ALTER TABLE supply_chain_match_pairs ADD CONSTRAINT fk_supply_chain_pair_seller_revision_tenant FOREIGN KEY (tenant_id, seller_item_id, seller_revision) REFERENCES supply_chain_item_revisions (tenant_id, item_id, revision); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_pair_scope_tenant') THEN ALTER TABLE supply_chain_match_pairs ADD CONSTRAINT fk_supply_chain_pair_scope_tenant FOREIGN KEY (tenant_id, match_scope_id) REFERENCES supply_chain_match_scope_authorizations (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_contribution_pair_tenant') THEN ALTER TABLE supply_chain_recommendation_contributions ADD CONSTRAINT fk_supply_chain_contribution_pair_tenant FOREIGN KEY (tenant_id, pair_id) REFERENCES supply_chain_match_pairs (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_notification_pair_tenant') THEN ALTER TABLE supply_chain_notification_events ADD CONSTRAINT fk_supply_chain_notification_pair_tenant FOREIGN KEY (tenant_id, pair_id) REFERENCES supply_chain_match_pairs (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_recipient_notification_tenant') THEN ALTER TABLE supply_chain_notification_recipients ADD CONSTRAINT fk_supply_chain_recipient_notification_tenant FOREIGN KEY (tenant_id, notification_id) REFERENCES supply_chain_notification_events (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_outbox_recipient_tenant') THEN ALTER TABLE supply_chain_outbox_deliveries ADD CONSTRAINT fk_supply_chain_outbox_recipient_tenant FOREIGN KEY (tenant_id, recipient_id) REFERENCES supply_chain_notification_recipients (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_delivery_history_delivery_tenant') THEN ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT fk_supply_chain_delivery_history_delivery_tenant FOREIGN KEY (tenant_id, delivery_id) REFERENCES supply_chain_outbox_deliveries (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_delivery_history_recipient_tenant') THEN ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT fk_supply_chain_delivery_history_recipient_tenant FOREIGN KEY (tenant_id, recipient_id) REFERENCES supply_chain_notification_recipients (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_employee_action_notification_tenant') THEN ALTER TABLE supply_chain_employee_actions ADD CONSTRAINT fk_supply_chain_employee_action_notification_tenant FOREIGN KEY (tenant_id, notification_id) REFERENCES supply_chain_notification_events (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_employee_action_pair_tenant') THEN ALTER TABLE supply_chain_employee_actions ADD CONSTRAINT fk_supply_chain_employee_action_pair_tenant FOREIGN KEY (tenant_id, pair_id) REFERENCES supply_chain_match_pairs (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_task_item_task_tenant') THEN ALTER TABLE supply_chain_task_items ADD CONSTRAINT fk_supply_chain_task_item_task_tenant FOREIGN KEY (tenant_id, task_id) REFERENCES supply_chain_tasks (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_task_item_item_tenant') THEN ALTER TABLE supply_chain_task_items ADD CONSTRAINT fk_supply_chain_task_item_item_tenant FOREIGN KEY (tenant_id, item_id) REFERENCES supply_chain_items (tenant_id, id); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_task_item_ordinal') THEN ALTER TABLE supply_chain_task_items ADD CONSTRAINT ck_supply_chain_task_item_ordinal CHECK (ordinal > 0); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_agent_status') THEN ALTER TABLE supply_chain_agents ADD CONSTRAINT ck_supply_chain_agent_status CHECK (status IN ('disabled', 'active', 'revoked')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_scope_status') THEN ALTER TABLE supply_chain_match_scope_authorizations ADD CONSTRAINT ck_supply_chain_scope_status CHECK (status IN ('disabled', 'active', 'revoked')); END IF; END $$`,
	`ALTER TABLE supply_chain_outbox_deliveries DROP CONSTRAINT IF EXISTS ck_supply_chain_outbox_status`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_outbox_status') THEN ALTER TABLE supply_chain_outbox_deliveries ADD CONSTRAINT ck_supply_chain_outbox_status CHECK (status IN ('pending', 'sent', 'delivered', 'failed', 'unknown')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_delivery_history_status') THEN ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT ck_supply_chain_delivery_history_status CHECK (previous_status IN ('pending', 'sent', 'delivered', 'failed', 'unknown') AND next_status IN ('pending', 'sent', 'delivered', 'failed', 'unknown')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_delivery_history_outcome') THEN ALTER TABLE supply_chain_outbox_delivery_history ADD CONSTRAINT ck_supply_chain_delivery_history_outcome CHECK (outcome IN ('accepted', 'confirmed', 'sent', 'delivered', 'failed-retryable', 'permanent', 'unknown', 'timeout')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_item_role') THEN ALTER TABLE supply_chain_items ADD CONSTRAINT ck_supply_chain_item_role CHECK (role IN ('buyer', 'seller')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_item_status') THEN ALTER TABLE supply_chain_items ADD CONSTRAINT ck_supply_chain_item_status CHECK (status IN ('review_required', 'active', 'paused', 'fulfilled', 'withdrawn', 'expired', 'archived')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_task_status') THEN ALTER TABLE supply_chain_tasks ADD CONSTRAINT ck_supply_chain_task_status CHECK (status IN ('pending', 'running', 'completed', 'failed', 'cancelled')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_pair_status') THEN ALTER TABLE supply_chain_match_pairs ADD CONSTRAINT ck_supply_chain_pair_status CHECK (status IN ('pending', 'notified', 'accepted', 'rejected', 'invalidated')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_notification_status') THEN ALTER TABLE supply_chain_notification_events ADD CONSTRAINT ck_supply_chain_notification_status CHECK (status IN ('pending', 'queued', 'sent', 'failed', 'unknown')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_notification_view_level') THEN ALTER TABLE supply_chain_notification_events ADD CONSTRAINT ck_supply_chain_notification_view_level CHECK (view_level = 'safe_task'); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_scope_audit_action') THEN ALTER TABLE supply_chain_match_scope_audit_events ADD CONSTRAINT ck_supply_chain_scope_audit_action CHECK (action IN ('grant', 'revoke')); END IF; END $$`,
	`ALTER TABLE supply_chain_employee_actions DROP CONSTRAINT IF EXISTS ck_supply_chain_employee_action`,
	`ALTER TABLE supply_chain_employee_actions ADD CONSTRAINT ck_supply_chain_employee_action CHECK (action IN ('accepted', 'rejected', 'interested', 'dismissed', 'claimed', 'assigned', 'qualified', 'contacted', 'resolved', 'reopened', 'delivered', 'read', 'opened', 'source_clicked', 'evidence_accessed'))`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_trace_state') THEN ALTER TABLE supply_chain_trace_events ADD CONSTRAINT ck_supply_chain_trace_state CHECK (state IN ('started', 'completed', 'failed', 'unknown')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_template_key') THEN ALTER TABLE supply_chain_notification_template_revisions ADD CONSTRAINT ck_supply_chain_template_key CHECK (template_key IN ('in_app', 'feishu', 'wecom', 'telegram')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_template_status') THEN ALTER TABLE supply_chain_notification_template_revisions ADD CONSTRAINT ck_supply_chain_template_status CHECK (status IN ('draft', 'active', 'archived')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_template_release_action') THEN ALTER TABLE supply_chain_notification_template_releases ADD CONSTRAINT ck_supply_chain_template_release_action CHECK (action IN ('publish', 'rollback', 'disable')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_evidence_provenance') THEN ALTER TABLE supply_chain_item_evidence ADD CONSTRAINT ck_supply_chain_evidence_provenance CHECK ((source_type = 'system_message' AND system_message_id > 0 AND channel_account_id <> '' AND conversation_id <> '') OR (source_type = 'external_event' AND external_event_id <> '') OR (source_type = 'manual' AND author_id <> '' AND content_hash <> '')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_knowledge_fact_source') THEN ALTER TABLE supply_chain_knowledge_facts ADD CONSTRAINT ck_supply_chain_knowledge_fact_source CHECK (source_type IN ('system_message', 'external_event', 'manual')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_projection_event_kind') THEN ALTER TABLE supply_chain_projection_events ADD CONSTRAINT ck_supply_chain_projection_event_kind CHECK (kind IN ('item_index', 'customer_profile')); END IF; END $$`,
	`ALTER TABLE supply_chain_projection_events DROP CONSTRAINT IF EXISTS ck_supply_chain_projection_event_status`,
	`ALTER TABLE supply_chain_projection_events ADD CONSTRAINT ck_supply_chain_projection_event_status CHECK (status IN ('pending', 'running', 'succeeded', 'retryable_failed', 'failed', 'cancelled', 'processed'))`,
	`CREATE OR REPLACE FUNCTION supply_chain_reject_audit_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'supply-chain audit events are immutable'; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'tr_supply_chain_scope_audit_immutable' AND tgrelid = 'supply_chain_match_scope_audit_events'::regclass) THEN CREATE TRIGGER tr_supply_chain_scope_audit_immutable BEFORE UPDATE OR DELETE ON supply_chain_match_scope_audit_events FOR EACH ROW EXECUTE FUNCTION supply_chain_reject_audit_mutation(); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'tr_supply_chain_outbox_history_immutable' AND tgrelid = 'supply_chain_outbox_delivery_history'::regclass) THEN CREATE TRIGGER tr_supply_chain_outbox_history_immutable BEFORE UPDATE OR DELETE ON supply_chain_outbox_delivery_history FOR EACH ROW EXECUTE FUNCTION supply_chain_reject_audit_mutation(); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'tr_supply_chain_template_release_immutable' AND tgrelid = 'supply_chain_notification_template_releases'::regclass) THEN CREATE TRIGGER tr_supply_chain_template_release_immutable BEFORE UPDATE OR DELETE ON supply_chain_notification_template_releases FOR EACH ROW EXECUTE FUNCTION supply_chain_reject_audit_mutation(); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_supply_chain_config_audit_entity') THEN ALTER TABLE supply_chain_config_audits ADD CONSTRAINT ck_supply_chain_config_audit_entity CHECK (entity_type IN ('agent', 'binding', 'scope', 'group')); END IF; END $$`,
	`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'tr_supply_chain_config_audit_immutable' AND tgrelid = 'supply_chain_config_audits'::regclass) THEN CREATE TRIGGER tr_supply_chain_config_audit_immutable BEFORE UPDATE OR DELETE ON supply_chain_config_audits FOR EACH ROW EXECUTE FUNCTION supply_chain_reject_audit_mutation(); END IF; END $$`,
}

func (m *SupplyChainMigration) Down(context.Context) error {
	if m == nil {
		return fmt.Errorf("supply chain migration unavailable")
	}
	declineTableDrop(m.Version(),
		"supply_chain_agents",
		"supply_chain_agent_revisions",
		"supply_chain_account_bindings",
		"supply_chain_match_scope_authorizations",
		"supply_chain_match_scope_audit_events",
		"supply_chain_items",
		"supply_chain_item_revisions",
		"supply_chain_item_evidence",
		"supply_chain_knowledge_facts",
		"supply_chain_projection_events",
		"supply_chain_item_projections",
		"supply_chain_customer_profile_projections",
		"supply_chain_tasks",
		"supply_chain_task_items",
		"supply_chain_match_pairs",
		"supply_chain_recommendation_contributions",
		"supply_chain_notification_events",
		"supply_chain_notification_template_revisions",
		"supply_chain_notification_template_states",
		"supply_chain_notification_template_releases",
		"supply_chain_notification_recipients",
		"supply_chain_outbox_deliveries",
		"supply_chain_outbox_delivery_history",
		"supply_chain_employee_actions",
		"supply_chain_trace_events",
		"supply_chain_config_audits",
	)
	return nil
}

var _ migration.Migration = (*SupplyChainMigration)(nil)

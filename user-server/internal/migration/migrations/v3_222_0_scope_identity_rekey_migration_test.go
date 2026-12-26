package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/testutil"
)

func TestScopeIdentityRekeyMigration(t *testing.T) {
	database := testutil.NewTestDB(t)
	migrationInstance := NewScopeIdentityRekeyMigration(database)
	if migrationInstance.Version() != "v3.222.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	if migrationInstance.Down(context.Background()) != nil {
		t.Fatal("Down must be no-op nil")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.222.0"); !ok || registered == nil {
		t.Fatalf("v3.222.0 not registered: %v", ok)
	}

	fixtureTables := []string{
		"lead_analysis_scopes", "lead_analysis_receipts", "lead_analysis_cycles",
		"reply_message_scopes", "reply_message_receipts", "reply_message_batches",
		"inbox_assignments", "inbox_conversations",
	}
	dropFixtures := func() {
		for _, table := range fixtureTables {
			_ = database.Exec("DROP TABLE IF EXISTS " + quoteIdent(table) + " CASCADE").Error
		}
	}
	dropFixtures()
	t.Cleanup(dropFixtures)

	ddl := []string{
		`CREATE TABLE lead_analysis_scopes (
			scope_id varchar(64) PRIMARY KEY,
			tenant_id bigint NOT NULL,
			canonical_account_id bigint NOT NULL,
			group_code varchar(64) NOT NULL DEFAULT '',
			module varchar(16) NOT NULL,
			is_group boolean NOT NULL,
			conversation_id varchar(512) NOT NULL,
			conversation_scope_id varchar(64) NOT NULL DEFAULT '',
			sender_id varchar(128) NOT NULL DEFAULT '',
			partition varchar(16) NOT NULL DEFAULT '',
			committed_hub_id bigint NOT NULL DEFAULT 0,
			active_cycle_id varchar(32) NOT NULL DEFAULT '',
			created_at timestamptz NOT NULL,
			updated_at timestamptz NOT NULL
		)`,
		`CREATE TABLE lead_analysis_receipts (
			tenant_id bigint NOT NULL,
			hub_id bigint NOT NULL,
			module varchar(16) NOT NULL,
			scope_id varchar(64) NOT NULL,
			state varchar(16) NOT NULL,
			cycle_id varchar(32) NOT NULL DEFAULT '',
			PRIMARY KEY (tenant_id, hub_id, module)
		)`,
		`CREATE TABLE lead_analysis_cycles (
			cycle_id varchar(32) PRIMARY KEY,
			tenant_id bigint NOT NULL,
			scope_id varchar(64) NOT NULL,
			status varchar(32) NOT NULL,
			updated_at timestamptz NOT NULL
		)`,
		`CREATE TABLE reply_message_scopes (
			scope_id varchar(64) PRIMARY KEY,
			tenant_id bigint NOT NULL,
			canonical_account_id bigint NOT NULL,
			group_code varchar(64) NOT NULL DEFAULT '',
			namespace varchar(16) NOT NULL,
			account_id varchar(100) NOT NULL,
			is_group boolean NOT NULL,
			conversation_id varchar(512) NOT NULL,
			active_batch_id varchar(32) NOT NULL DEFAULT '',
			created_at timestamptz NOT NULL,
			updated_at timestamptz NOT NULL
		)`,
		`CREATE TABLE reply_message_receipts (
			tenant_id bigint NOT NULL,
			hub_id bigint NOT NULL,
			scope_id varchar(64) NOT NULL,
			state varchar(16) NOT NULL,
			batch_id varchar(32) NOT NULL DEFAULT '',
			PRIMARY KEY (tenant_id, hub_id)
		)`,
		`CREATE TABLE reply_message_batches (
			batch_id varchar(32) PRIMARY KEY,
			tenant_id bigint NOT NULL,
			scope_id varchar(64) NOT NULL,
			status varchar(32) NOT NULL,
			lease_token varchar(32) NOT NULL,
			lease_until timestamptz NOT NULL,
			message_ids jsonb NOT NULL DEFAULT '[]',
			consumed_at bigint NOT NULL DEFAULT 0,
			created_at timestamptz NOT NULL,
			updated_at timestamptz NOT NULL
		)`,
		`CREATE UNIQUE INDEX uni_reply_batch_active_scope ON reply_message_batches (tenant_id, scope_id) WHERE status = 'running'`,
		`CREATE TABLE inbox_assignments (
			id bigint PRIMARY KEY,
			tenant_id bigint NOT NULL,
			conversation_id bigint NOT NULL,
			group_code varchar(64) NOT NULL
		)`,
		`CREATE TABLE inbox_conversations (
			id bigint PRIMARY KEY,
			tenant_id bigint NOT NULL,
			group_code varchar(64) NOT NULL
		)`,
	}
	for _, stmt := range ddl {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("fixture ddl %q: %v", stmt, err)
		}
	}

	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	leadOld, err := leadConversationScopeDigest(18, "qq", 11, true, "conv-a", "lead")
	if err != nil {
		t.Fatalf("lead old digest: %v", err)
	}
	leadNew, err := leadConversationScopeDigest(18, "sagex", 11, true, "conv-a", "lead")
	if err != nil {
		t.Fatalf("lead new digest: %v", err)
	}
	leadSubjectOldBasic, err := leadConversationScopeDigest(18, "qq", 11, false, "conv-s", "lead")
	if err != nil {
		t.Fatalf("lead subject old basic: %v", err)
	}
	leadSubjectOld := leadSubjectStreamScopeDigest(18, "qq", 11, "lead", false, "conv-s", "sender-1", "fresh")
	leadSubjectNewBasic, err := leadConversationScopeDigest(18, "sagex", 11, false, "conv-s", "lead")
	if err != nil {
		t.Fatalf("lead subject new basic: %v", err)
	}
	leadSubjectNew := leadSubjectStreamScopeDigest(18, "sagex", 11, "lead", false, "conv-s", "sender-1", "fresh")
	if leadOld == leadNew || leadSubjectOld == leadSubjectNew {
		t.Fatal("legacy and canonical lead digests must differ")
	}

	seedLead := []string{
		`INSERT INTO lead_analysis_scopes
			(scope_id, tenant_id, canonical_account_id, group_code, module, is_group, conversation_id,
			 conversation_scope_id, sender_id, partition, committed_hub_id, active_cycle_id, created_at, updated_at)
			VALUES ('` + leadOld + `', 18, 11, 'qq', 'lead', true, 'conv-a', '` + leadOld + `', '', '', 10, 'cycle-old', '` + base.Format(time.RFC3339) + `', '` + base.Add(2*time.Hour).Format(time.RFC3339) + `')`,
		`INSERT INTO lead_analysis_scopes
			(scope_id, tenant_id, canonical_account_id, group_code, module, is_group, conversation_id,
			 conversation_scope_id, sender_id, partition, committed_hub_id, active_cycle_id, created_at, updated_at)
			VALUES ('` + leadNew + `', 18, 11, 'sagex', 'lead', true, 'conv-a', '` + leadNew + `', '', '', 20, '', '` + base.Add(time.Hour).Format(time.RFC3339) + `', '` + base.Add(3*time.Hour).Format(time.RFC3339) + `')`,
		`INSERT INTO lead_analysis_scopes
			(scope_id, tenant_id, canonical_account_id, group_code, module, is_group, conversation_id,
			 conversation_scope_id, sender_id, partition, committed_hub_id, active_cycle_id, created_at, updated_at)
			VALUES ('` + leadSubjectOld + `', 18, 11, 'qq', 'lead', false, 'conv-s', '` + leadSubjectOldBasic + `', 'sender-1', 'fresh', 5, '', '` + base.Format(time.RFC3339) + `', '` + base.Format(time.RFC3339) + `')`,
		`INSERT INTO lead_analysis_cycles (cycle_id, tenant_id, scope_id, status, updated_at)
			VALUES ('cycle-old', 18, '` + leadOld + `', 'running', '` + base.Add(2*time.Hour).Format(time.RFC3339) + `')`,
		`INSERT INTO lead_analysis_receipts (tenant_id, hub_id, module, scope_id, state, cycle_id)
			VALUES (18, 1001, 'lead', '` + leadOld + `', 'pending', ''), (18, 1002, 'lead', '` + leadNew + `', 'consumed', ''), (18, 1003, 'lead', '` + leadSubjectOld + `', 'pending', '')`,
	}
	for _, stmt := range seedLead {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("seed lead fixture %q: %v", stmt, err)
		}
	}

	replyOld, err := replyMessageScopeDigest(18, "douyin", 13, "channel", "13", false, "conv-r")
	if err != nil {
		t.Fatalf("reply old digest: %v", err)
	}
	replyNew, err := replyMessageScopeDigest(18, "sagex", 13, "channel", "13", false, "conv-r")
	if err != nil {
		t.Fatalf("reply new digest: %v", err)
	}
	if replyOld == replyNew {
		t.Fatal("legacy and canonical reply digests must differ")
	}
	seedReply := []string{
		`INSERT INTO reply_message_scopes
			(scope_id, tenant_id, canonical_account_id, group_code, namespace, account_id, is_group, conversation_id, active_batch_id, created_at, updated_at)
			VALUES ('` + replyOld + `', 18, 13, 'douyin', 'channel', '13', false, 'conv-r', 'batch-old', '` + base.Format(time.RFC3339) + `', '` + base.Add(2*time.Hour).Format(time.RFC3339) + `')`,
		`INSERT INTO reply_message_scopes
			(scope_id, tenant_id, canonical_account_id, group_code, namespace, account_id, is_group, conversation_id, active_batch_id, created_at, updated_at)
			VALUES ('` + replyNew + `', 18, 13, 'sagex', 'channel', '13', false, 'conv-r', 'batch-new', '` + base.Add(time.Hour).Format(time.RFC3339) + `', '` + base.Add(3*time.Hour).Format(time.RFC3339) + `')`,
		`INSERT INTO reply_message_batches
			(batch_id, tenant_id, scope_id, status, lease_token, lease_until, created_at, updated_at)
			VALUES ('batch-old', 18, '` + replyOld + `', 'running', 'tok-old', '` + base.Add(5*time.Hour).Format(time.RFC3339) + `', '` + base.Add(2*time.Hour).Format(time.RFC3339) + `', '` + base.Add(2*time.Hour).Format(time.RFC3339) + `'),
			       ('batch-new', 18, '` + replyNew + `', 'running', 'tok-new', '` + base.Add(5*time.Hour).Format(time.RFC3339) + `', '` + base.Add(time.Hour).Format(time.RFC3339) + `', '` + base.Add(time.Hour).Format(time.RFC3339) + `'),
			       ('batch-done', 18, '` + replyOld + `', 'completed', '', '` + base.Format(time.RFC3339) + `', '` + base.Format(time.RFC3339) + `', '` + base.Format(time.RFC3339) + `')`,
		`INSERT INTO reply_message_receipts (tenant_id, hub_id, scope_id, state, batch_id)
			VALUES (18, 2001, '` + replyOld + `', 'frozen', 'batch-old'), (18, 2002, '` + replyNew + `', 'frozen', 'batch-new'), (18, 2003, '` + replyOld + `', 'consumed', 'batch-done')`,
	}
	for _, stmt := range seedReply {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("seed reply fixture %q: %v", stmt, err)
		}
	}

	seedInbox := []string{
		`INSERT INTO inbox_conversations (id, tenant_id, group_code)
			VALUES (346, 146, 'wecomcs'), (500, 146, 'custom')`,
		`INSERT INTO inbox_assignments (id, tenant_id, conversation_id, group_code)
			VALUES (1, 146, 346, 'custom'), (2, 146, 500, 'custom')`,
	}
	for _, stmt := range seedInbox {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("seed inbox fixture %q: %v", stmt, err)
		}
	}

	for range 2 {
		if err := migrationInstance.Up(context.Background()); err != nil {
			t.Fatalf("migration Up: %v", err)
		}
	}

	var leadScopes []leadScopeRekeyRow
	if err := database.Order("scope_id").Find(&leadScopes).Error; err != nil {
		t.Fatalf("query lead scopes: %v", err)
	}
	if len(leadScopes) != 2 {
		t.Fatalf("expected 2 canonical lead scopes, got %+v", leadScopes)
	}
	var basicScope leadScopeRekeyRow
	for _, row := range leadScopes {
		if row.ScopeID == leadNew {
			basicScope = row
		}
	}
	if basicScope.ScopeID == "" || basicScope.GroupCode != "sagex" || basicScope.ConversationScopeID != leadNew ||
		basicScope.CommittedHubID != 20 || basicScope.ActiveCycleID != "cycle-old" {
		t.Fatalf("merged lead basic scope mismatch: %+v", basicScope)
	}
	var subjectScope leadScopeRekeyRow
	for _, row := range leadScopes {
		if row.ScopeID == leadSubjectNew {
			subjectScope = row
		}
	}
	if subjectScope.ScopeID == "" || subjectScope.ConversationScopeID != leadSubjectNewBasic || subjectScope.SenderID != "sender-1" ||
		subjectScope.Partition != "fresh" || subjectScope.GroupCode != "sagex" {
		t.Fatalf("merged lead subject scope mismatch: %+v", subjectScope)
	}
	var receiptScopeRows []struct {
		HubID   int64
		ScopeID string
	}
	if err := database.Raw(`SELECT hub_id, scope_id FROM lead_analysis_receipts ORDER BY hub_id`).Scan(&receiptScopeRows).Error; err != nil {
		t.Fatalf("query lead receipts: %v", err)
	}
	if len(receiptScopeRows) != 3 || receiptScopeRows[0].ScopeID != leadNew || receiptScopeRows[1].ScopeID != leadNew ||
		receiptScopeRows[2].ScopeID != leadSubjectNew {
		t.Fatalf("lead receipts not rekeyed: %+v", receiptScopeRows)
	}
	var cycleScope string
	if err := database.Raw(`SELECT scope_id FROM lead_analysis_cycles WHERE cycle_id = 'cycle-old'`).Scan(&cycleScope).Error; err != nil {
		t.Fatalf("query lead cycle: %v", err)
	}
	if cycleScope != leadNew {
		t.Fatalf("lead cycle scope = %s, want %s", cycleScope, leadNew)
	}

	var replyScopes []replyScopeRekeyRow
	if err := database.Order("scope_id").Find(&replyScopes).Error; err != nil {
		t.Fatalf("query reply scopes: %v", err)
	}
	if len(replyScopes) != 1 || replyScopes[0].ScopeID != replyNew || replyScopes[0].GroupCode != "sagex" ||
		replyScopes[0].ActiveBatchID != "batch-old" {
		t.Fatalf("merged reply scope mismatch: %+v", replyScopes)
	}
	var replyBatchRows []struct {
		BatchID string
		ScopeID string
		Status  string
		Token   string
	}
	if err := database.Raw(`SELECT batch_id, scope_id, status, lease_token AS token FROM reply_message_batches ORDER BY batch_id`).Scan(&replyBatchRows).Error; err != nil {
		t.Fatalf("query reply batches: %v", err)
	}
	if len(replyBatchRows) != 3 || replyBatchRows[0].BatchID != "batch-done" || replyBatchRows[0].ScopeID != replyNew ||
		replyBatchRows[1].BatchID != "batch-new" || replyBatchRows[1].Status != "expired" || replyBatchRows[1].Token != "" || replyBatchRows[1].ScopeID != replyNew ||
		replyBatchRows[2].BatchID != "batch-old" || replyBatchRows[2].Status != "running" || replyBatchRows[2].ScopeID != replyNew {
		t.Fatalf("reply batches after rekey mismatch: %+v", replyBatchRows)
	}
	var replyReceiptRows []struct {
		HubID   int64
		ScopeID string
		State   string
	}
	if err := database.Raw(`SELECT hub_id, scope_id, state FROM reply_message_receipts ORDER BY hub_id`).Scan(&replyReceiptRows).Error; err != nil {
		t.Fatalf("query reply receipts: %v", err)
	}
	if len(replyReceiptRows) != 3 || replyReceiptRows[0].ScopeID != replyNew || replyReceiptRows[0].State != "frozen" ||
		replyReceiptRows[1].ScopeID != replyNew || replyReceiptRows[1].State != "review" ||
		replyReceiptRows[2].ScopeID != replyNew || replyReceiptRows[2].State != "consumed" {
		t.Fatalf("reply receipts after rekey mismatch: %+v", replyReceiptRows)
	}

	var assignmentGroups []string
	if err := database.Raw(`SELECT group_code FROM inbox_assignments ORDER BY id`).Scan(&assignmentGroups).Error; err != nil {
		t.Fatalf("query inbox assignments: %v", err)
	}
	if len(assignmentGroups) != 2 || assignmentGroups[0] != "wecomcs" || assignmentGroups[1] != "custom" {
		t.Fatalf("inbox assignment groups = %v", assignmentGroups)
	}
}

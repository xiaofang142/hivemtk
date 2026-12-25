package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestGroupGateTablesMigrationCopiesAndDropsLegacyTables(t *testing.T) {
	database := testutil.NewTestDB(t)
	for _, table := range []string{"telegram_group_gates", "telegram_group_members"} {
		if err := database.Exec("DROP TABLE IF EXISTS " + table + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy gate table: %v", err)
		}
	}
	statements := []string{
		`CREATE TABLE telegram_group_gates (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint NOT NULL,
			chat_id varchar(64) NOT NULL, chat_title varchar(255), mode varchar(32),
			enabled boolean, verify_ttl_min int, welcome_msg text, verify_msg text,
			ai_agent_enabled boolean, created_at timestamptz, updated_at timestamptz
		)`,
		`CREATE TABLE telegram_group_members (
			id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint NOT NULL,
			chat_id varchar(64) NOT NULL, user_id varchar(64) NOT NULL, username varchar(128),
			full_name varchar(128), join_status varchar(32), join_mode varchar(32),
			authorized boolean, authorized_at timestamptz, verify_token varchar(64),
			expires_at timestamptz, welcome_sent_at timestamptz, welcome_resends int,
			created_at timestamptz, updated_at timestamptz
		)`,
		`INSERT INTO telegram_group_gates (id, tenant_id, account_id, chat_id, chat_title, mode, enabled, verify_ttl_min, created_at, updated_at)
		 VALUES (5, 7, 11, '-100', '群', 'mute_unlock', true, 15, now(), now())`,
		`INSERT INTO telegram_group_members (id, tenant_id, account_id, chat_id, user_id, username, join_status, authorized, verify_token, created_at, updated_at)
		 VALUES (8, 7, 11, '-100', 'u-1', 'alice', 'approved', true, 'tok', now(), now())`,
	}
	for _, statement := range statements {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatalf("create legacy gate table: %v", err)
		}
	}
	m := NewGroupGateTablesMigration(database)
	ctx := context.Background()
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration Up second run: %v", err)
	}
	for _, table := range []string{"telegram_group_gates", "telegram_group_members"} {
		if database.Migrator().HasTable(table) {
			t.Fatalf("legacy gate table %s remains", table)
		}
	}
	var gate model.GroupGatePolicy
	if err := database.Where("id = ?", 5).First(&gate).Error; err != nil {
		t.Fatalf("load gate: %v", err)
	}
	if gate.AccountID != 11 || gate.ChatID != "-100" || gate.VerifyTTLMin != 15 || gate.TenantID != 7 {
		t.Fatalf("gate copy mismatch: %+v", gate)
	}
	var member model.GroupGateMember
	if err := database.Where("id = ?", 8).First(&member).Error; err != nil {
		t.Fatalf("load member: %v", err)
	}
	if member.AccountID != 11 || member.UserID != "u-1" || !member.Authorized || member.VerifyToken != "tok" || member.TenantID != 7 {
		t.Fatalf("member copy mismatch: %+v", member)
	}
	if err := (*GroupGateTablesMigration)(nil).Up(ctx); err == nil {
		t.Fatal("nil migration must fail")
	}
}

package migrations

import (
	"context"
	"strings"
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
	if err := NewGroupGateTablesMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil db must fail")
	}
	if err := NewGroupGateTablesMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	if err := (*GroupGateTablesMigration)(nil).Down(ctx); err != nil {
		t.Fatalf("nil migration down=%v", err)
	}
}

func TestGroupGateTablesMigrationFailsClosedOnPolicyConflict(t *testing.T) {
	database := testutil.NewTestDB(t, &model.GroupGatePolicy{}, &model.GroupGateMember{})
	ctx := context.Background()
	for _, table := range []string{"telegram_group_gates", "telegram_group_members"} {
		if err := database.Exec("DROP TABLE IF EXISTS " + table + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy gate table: %v", err)
		}
	}
	t.Cleanup(func() {
		_ = database.Exec("DROP TABLE IF EXISTS telegram_group_gates CASCADE").Error
		_ = database.Exec("DROP TABLE IF EXISTS telegram_group_members CASCADE").Error
	})
	if err := database.Exec(`CREATE TABLE telegram_group_gates (
		id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint NOT NULL,
		chat_id varchar(64) NOT NULL, chat_title varchar(255), mode varchar(32),
		enabled boolean, verify_ttl_min int, welcome_msg text, verify_msg text,
		ai_agent_enabled boolean, created_at timestamptz, updated_at timestamptz
	)`).Error; err != nil {
		t.Fatalf("create legacy gates table: %v", err)
	}
	if err := database.Exec(`INSERT INTO telegram_group_gates (id, tenant_id, account_id, chat_id, chat_title, mode, enabled, verify_ttl_min, created_at, updated_at)
		VALUES (5, 7, 11, '-100', 'legacy群', 'mute_unlock', true, 15, now(), now())`).Error; err != nil {
		t.Fatalf("seed legacy gate: %v", err)
	}
	existing := model.GroupGatePolicy{
		TenantID: 7, ID: 5, AccountID: 99, ChatID: "-999", ChatTitle: "existing群", Mode: "join_request", Enabled: true, VerifyTTLMin: 30,
	}
	if err := database.Create(&existing).Error; err != nil {
		t.Fatalf("seed conflicting target policy: %v", err)
	}
	m := NewGroupGateTablesMigration(database)
	err := m.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "telegram_group_gates") || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("conflicting policy migration must fail closed, got %v", err)
	}
	if !database.Migrator().HasTable("telegram_group_gates") {
		t.Fatal("legacy telegram_group_gates must be preserved on conflict")
	}
	var stored model.GroupGatePolicy
	if err := database.Where("id = ?", 5).First(&stored).Error; err != nil {
		t.Fatalf("load preserved policy: %v", err)
	}
	if stored.AccountID != 99 || stored.ChatID != "-999" || stored.ChatTitle != "existing群" {
		t.Fatalf("existing policy overwritten: %+v", stored)
	}
	if err := database.Where("id = ?", 5).Delete(&model.GroupGatePolicy{}).Error; err != nil {
		t.Fatalf("remove conflicting policy: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration after policy conflict removal: %v", err)
	}
	if database.Migrator().HasTable("telegram_group_gates") {
		t.Fatal("legacy telegram_group_gates must be dropped after successful migration")
	}
	if err := database.Where("id = ?", 5).First(&stored).Error; err != nil {
		t.Fatalf("load migrated policy: %v", err)
	}
	if stored.AccountID != 11 || stored.ChatID != "-100" || stored.ChatTitle != "legacy群" || stored.VerifyTTLMin != 15 {
		t.Fatalf("migrated policy mismatch: %+v", stored)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("idempotent rerun without legacy table: %v", err)
	}
}

func TestGroupGateTablesMigrationFailsClosedOnPolicyBusinessKeyConflict(t *testing.T) {
	database := testutil.NewTestDB(t, &model.GroupGatePolicy{}, &model.GroupGateMember{})
	ctx := context.Background()
	for _, table := range []string{"telegram_group_gates", "telegram_group_members"} {
		if err := database.Exec("DROP TABLE IF EXISTS " + table + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy gate table: %v", err)
		}
	}
	t.Cleanup(func() {
		_ = database.Exec("DROP TABLE IF EXISTS telegram_group_gates CASCADE").Error
		_ = database.Exec("DROP TABLE IF EXISTS telegram_group_members CASCADE").Error
	})
	if err := database.Exec(`CREATE TABLE telegram_group_gates (
		id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint NOT NULL,
		chat_id varchar(64) NOT NULL, chat_title varchar(255), mode varchar(32),
		enabled boolean, verify_ttl_min int, welcome_msg text, verify_msg text,
		ai_agent_enabled boolean, created_at timestamptz, updated_at timestamptz
	)`).Error; err != nil {
		t.Fatalf("create legacy gates table: %v", err)
	}
	if err := database.Exec(`INSERT INTO telegram_group_gates (id, tenant_id, account_id, chat_id, chat_title, mode, enabled, verify_ttl_min, created_at, updated_at)
		VALUES (5, 7, 11, '-100', 'legacy群', 'mute_unlock', true, 15, now(), now())`).Error; err != nil {
		t.Fatalf("seed legacy gate: %v", err)
	}
	existing := model.GroupGatePolicy{
		TenantID: 7, ID: 77, AccountID: 11, ChatID: "-100", ChatTitle: "existing群", Mode: "join_request", Enabled: true, VerifyTTLMin: 30,
	}
	if err := database.Create(&existing).Error; err != nil {
		t.Fatalf("seed conflicting target policy business key: %v", err)
	}
	m := NewGroupGateTablesMigration(database)
	err := m.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "telegram_group_gates") || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("business key conflict must fail closed, got %v", err)
	}
	if !database.Migrator().HasTable("telegram_group_gates") {
		t.Fatal("legacy telegram_group_gates must be preserved on business key conflict")
	}
	var count int64
	if err := database.Model(&model.GroupGatePolicy{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("target policies=%d err=%v want=1", count, err)
	}
}

func TestGroupGateTablesMigrationFailsClosedOnMemberConflict(t *testing.T) {
	database := testutil.NewTestDB(t, &model.GroupGatePolicy{}, &model.GroupGateMember{})
	ctx := context.Background()
	for _, table := range []string{"telegram_group_gates", "telegram_group_members"} {
		if err := database.Exec("DROP TABLE IF EXISTS " + table + " CASCADE").Error; err != nil {
			t.Fatalf("drop legacy gate table: %v", err)
		}
	}
	t.Cleanup(func() {
		_ = database.Exec("DROP TABLE IF EXISTS telegram_group_gates CASCADE").Error
		_ = database.Exec("DROP TABLE IF EXISTS telegram_group_members CASCADE").Error
	})
	if err := database.Exec(`CREATE TABLE telegram_group_members (
		id bigserial PRIMARY KEY, tenant_id bigint DEFAULT 1, account_id bigint NOT NULL,
		chat_id varchar(64) NOT NULL, user_id varchar(64) NOT NULL, username varchar(128),
		full_name varchar(128), join_status varchar(32), join_mode varchar(32),
		authorized boolean, authorized_at timestamptz, verify_token varchar(64),
		expires_at timestamptz, welcome_sent_at timestamptz, welcome_resends int,
		created_at timestamptz, updated_at timestamptz
	)`).Error; err != nil {
		t.Fatalf("create legacy members table: %v", err)
	}
	if err := database.Exec(`INSERT INTO telegram_group_members (id, tenant_id, account_id, chat_id, user_id, username, join_status, authorized, verify_token, created_at, updated_at)
		VALUES (8, 7, 11, '-100', 'u-1', 'alice', 'approved', true, 'tok', now(), now())`).Error; err != nil {
		t.Fatalf("seed legacy member: %v", err)
	}
	existing := model.GroupGateMember{
		TenantID: 7, ID: 8, AccountID: 99, ChatID: "-999", UserID: "other", Username: "existing", JoinStatus: "pending",
	}
	if err := database.Create(&existing).Error; err != nil {
		t.Fatalf("seed conflicting target member: %v", err)
	}
	m := NewGroupGateTablesMigration(database)
	err := m.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "telegram_group_members") || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("conflicting member migration must fail closed, got %v", err)
	}
	if !database.Migrator().HasTable("telegram_group_members") {
		t.Fatal("legacy telegram_group_members must be preserved on conflict")
	}
	var stored model.GroupGateMember
	if err := database.Where("id = ?", 8).First(&stored).Error; err != nil {
		t.Fatalf("load preserved member: %v", err)
	}
	if stored.AccountID != 99 || stored.UserID != "other" || stored.Username != "existing" {
		t.Fatalf("existing member overwritten: %+v", stored)
	}
	if err := database.Where("id = ?", 8).Delete(&model.GroupGateMember{}).Error; err != nil {
		t.Fatalf("remove conflicting member: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("migration after member conflict removal: %v", err)
	}
	if database.Migrator().HasTable("telegram_group_members") {
		t.Fatal("legacy telegram_group_members must be dropped after successful migration")
	}
	if err := database.Where("id = ?", 8).First(&stored).Error; err != nil {
		t.Fatalf("load migrated member: %v", err)
	}
	if stored.AccountID != 11 || stored.UserID != "u-1" || stored.Username != "alice" || stored.VerifyToken != "tok" {
		t.Fatalf("migrated member mismatch: %+v", stored)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("idempotent rerun without legacy table: %v", err)
	}
}

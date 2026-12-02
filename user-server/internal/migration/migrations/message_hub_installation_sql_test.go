package migrations

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/testutil"
)

func TestMessageHubInstallationScopeSQL_UpgradeIsIdempotent(t *testing.T) {
	connection := messageHubLegacyMigrationConnection(t)
	for attempt := 0; attempt < 2; attempt++ {
		if err := executeMessageHubInstallationSQL(t, connection); err != nil {
			t.Fatalf("第 %d 次离线迁移失败：%v", attempt+1, err)
		}
	}
	definition := messageHubTemporarySequenceIndex(t, connection)
	if !strings.Contains(definition, "installation_id") {
		t.Fatalf("迁移后索引缺少安装范围：%s", definition)
	}
	ctx := context.Background()
	for _, installationID := range []string{"installation-a", "installation-b"} {
		if _, err := connection.ExecContext(ctx, `INSERT INTO message_hub
			(tenant_id, platform, account_id, conversation_id, conversation_key, installation_id, client_seq)
			VALUES (31, 'qq', 'account', 'conversation', 'stable', $1, 7)`, installationID); err != nil {
			t.Fatalf("不同安装复用序号失败：%v", err)
		}
	}
	if _, err := connection.ExecContext(ctx, `INSERT INTO message_hub
		(tenant_id, platform, account_id, conversation_id, conversation_key, installation_id, client_seq)
		VALUES (31, 'qq', 'account', 'conversation', 'stable', 'installation-a', 7)`); err == nil {
		t.Fatal("同安装重复序号未被拒绝")
	}
}

func TestMessageHubInstallationScopeSQL_FailureRestoresLegacyConstraint(t *testing.T) {
	connection := messageHubLegacyMigrationConnection(t)
	ctx := context.Background()
	if _, err := connection.ExecContext(ctx, `ALTER TABLE message_hub RENAME COLUMN conversation_key TO unavailable_conversation_key`); err != nil {
		t.Fatalf("准备索引创建失败夹具：%v", err)
	}
	before := messageHubTemporarySequenceIndex(t, connection)
	if err := executeMessageHubInstallationSQL(t, connection); err == nil {
		t.Fatal("缺失会话列时迁移应失败")
	}
	if _, err := connection.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatalf("回滚失败迁移：%v", err)
	}
	after := messageHubTemporarySequenceIndex(t, connection)
	if after != before {
		t.Errorf("失败迁移未恢复原唯一索引：迁移前 %q，迁移后 %q", before, after)
	}
	var installationColumnExists bool
	if err := connection.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_attribute
		WHERE attrelid = 'pg_temp.message_hub'::regclass
		AND attname = 'installation_id' AND NOT attisdropped
	)`).Scan(&installationColumnExists); err != nil {
		t.Fatalf("读取回滚后的安装列：%v", err)
	}
	if installationColumnExists {
		t.Error("失败迁移保留了未提交的安装列")
	}
}

func messageHubLegacyMigrationConnection(t *testing.T) *sql.Conn {
	t.Helper()
	database := testutil.NewTestDB(t)
	pool, err := database.DB()
	if err != nil {
		t.Fatalf("读取测试数据库连接池：%v", err)
	}
	connection, err := pool.Conn(context.Background())
	if err != nil {
		t.Fatalf("固定迁移连接：%v", err)
	}
	t.Cleanup(func() {
		_, _ = connection.ExecContext(context.Background(), "ROLLBACK")
		_ = connection.Close()
	})
	for _, statement := range []string{
		`CREATE TEMPORARY TABLE message_hub (
			id bigserial PRIMARY KEY, tenant_id bigint NOT NULL, platform varchar(30) NOT NULL,
			account_id varchar(100) NOT NULL, conversation_id text NOT NULL,
			conversation_key text, client_seq bigint, deleted_at timestamptz
		)`,
		`CREATE UNIQUE INDEX uk_mh_client_seq ON message_hub
			(tenant_id, platform, account_id, COALESCE(NULLIF(conversation_key, ''), conversation_id), client_seq)
			WHERE client_seq IS NOT NULL AND deleted_at IS NULL`,
	} {
		if _, err := connection.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("准备旧版消息表：%v", err)
		}
	}
	return connection
}

func executeMessageHubInstallationSQL(t *testing.T, connection *sql.Conn) error {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "migrations", "107_message_order_installation_scope.sql")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取离线迁移：%v", err)
	}
	var statements strings.Builder
	for _, line := range strings.Split(string(content), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			statements.WriteString(line)
			statements.WriteByte('\n')
		}
	}
	for _, statement := range strings.Split(statements.String(), ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := connection.ExecContext(context.Background(), statement); err != nil {
			return err
		}
	}
	return nil
}

func messageHubTemporarySequenceIndex(t *testing.T, connection *sql.Conn) string {
	t.Helper()
	var definition string
	err := connection.QueryRowContext(context.Background(), `SELECT COALESCE((
		SELECT indexdef FROM pg_indexes WHERE schemaname = (
			SELECT nspname FROM pg_namespace WHERE oid = pg_my_temp_schema()
		) AND indexname = 'uk_mh_client_seq'
	), '')`).Scan(&definition)
	if err != nil {
		t.Fatalf("读取迁移索引：%v", err)
	}
	return definition
}

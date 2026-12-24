package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestMessageHubInstallationScopeMigration(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	db := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.WithSystemScope(context.Background())
	m := NewMessageHubInstallationScopeMigration(db)

	if err := m.Up(ctx); err != nil {
		t.Fatalf("Up failed: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("second Up must be idempotent: %v", err)
	}
	if !db.Migrator().HasColumn(&model.MessageHub{}, "installation_id") {
		t.Fatal("message_hub.installation_id column was not added")
	}
	indexDef := messageHubClientSeqIndexDef(t, db)
	for _, want := range []string{"UNIQUE", "installation_id", "client_seq", "deleted_at IS NULL"} {
		if !strings.Contains(indexDef, want) {
			t.Fatalf("index definition %q missing %q", indexDef, want)
		}
	}

	seq := int64(7)
	seed := func(msgID, installationID string) error {
		return db.WithContext(ctx).Create(&model.MessageHub{
			TenantID: 31, GroupCode: model.ChannelQQ, MsgID: msgID, Direction: "inbound",
			AccountID: "account-31", MsgType: "text", ConversationID: "conversation-31",
			ConversationKey: "stable-conversation-31", InstallationID: installationID,
			ClientSeq: &seq,
		}).Error
	}
	if err := seed("install-a-1", "install-a"); err != nil {
		t.Fatalf("seed first installation sequence: %v", err)
	}
	if err := seed("install-b-1", "install-b"); err != nil {
		t.Fatalf("different installations must be allowed to reuse client_seq: %v", err)
	}
	if err := seed("install-a-duplicate", "install-a"); err == nil {
		t.Fatal("same installation/conversation/client_seq duplicate was accepted")
	}
	if err := seed("legacy-empty-1", ""); err != nil {
		t.Fatalf("seed legacy empty installation sequence: %v", err)
	}
	if err := seed("legacy-empty-duplicate", ""); err == nil {
		t.Fatal("empty installation IDs must retain the legacy uniqueness scope")
	}

	if err := m.Down(ctx); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	indexDef = messageHubClientSeqIndexDef(t, db)
	if !strings.Contains(indexDef, "installation_id") {
		t.Fatalf("Down must preserve the installation-scoped unique index: %s", indexDef)
	}
}

func messageHubClientSeqIndexDef(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var def string
	if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE tablename = 'message_hub' AND indexname = ?`, messageHubClientSeqInstallationUniqueIndex).Scan(&def).Error; err != nil {
		t.Fatalf("read client_seq index definition: %v", err)
	}
	return def
}

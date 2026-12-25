package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelRecoveryGroupCodeMigrationBackfillsAndIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.AIReplyRecovery{},
		&model.ReplyMessageScope{},
		&model.ConversationMembership{},
		&model.ConversationMessageDisposition{},
		&model.MessageTombstone{},
		&model.MessageTrace{},
	)
	seed := func(value any) {
		t.Helper()
		if err := database.WithContext(context.Background()).Create(value).Error; err != nil {
			t.Fatalf("seed %T: %v", value, err)
		}
	}
	now := time.Now()
	seed(&model.AIReplyRecovery{TenantID: 7, GroupCode: "douyin", AccountID: "a1", ConversationID: "conv1", OriginKey: "origin1", Status: "pending", NextAttemptAt: now})
	seed(&model.ReplyMessageScope{ScopeID: "scope-1", TenantID: 7, CanonicalAccountID: 1, GroupCode: "telegram", Namespace: "channel", AccountID: "a1", ConversationID: "conv1", ActiveBatchID: "batch-1"})
	seed(&model.ConversationMembership{TenantID: 7, GroupCode: "wecom_listener", ChannelAccountID: 1, GroupID: "group1", MemberID: "member1", DisplayName: "成员", EvidenceSource: "event", EvidenceRef: "ref1"})
	seed(&model.ConversationMessageDisposition{TenantID: 7, GroupCode: "xiaohongshu", ChannelAccountID: 1, ConversationID: "conv1", MessageID: "msg1", MessageCursor: "cursor1", BusLLMSessionIDBlind: "blind1", Status: "pending", Version: 1})
	seed(&model.MessageTombstone{TenantID: 7, GroupCode: "feishu", ChannelAccountID: 1, ConversationID: "conv1", MessageID: "msg1", TombstoneType: "recall", EffectiveAt: now, SourceCursor: "cursor1"})
	seed(&model.MessageTrace{TenantID: 7, TraceID: "trace1", ConversationID: "conv1", AccountID: "a1", GroupCode: "unknown_legacy", Node: "node1", NodeOrder: 1, Direction: "in", MsgID: "msg1", Status: "ok"})

	instance := NewChannelRecoveryGroupCodeMigration(database)
	for range 2 {
		if err := instance.Up(context.Background()); err != nil {
			t.Fatalf("Up: %v", err)
		}
	}

	cases := []struct {
		model  any
		query  string
		args   []any
		expect string
	}{
		{&model.AIReplyRecovery{}, "tenant_id = ? AND account_id = ?", []any{7, "a1"}, "sagex"},
		{&model.ReplyMessageScope{}, "tenant_id = ? AND scope_id = ?", []any{7, "scope-1"}, "telegram"},
		{&model.ConversationMembership{}, "tenant_id = ? AND member_id = ?", []any{7, "member1"}, "sagex"},
		{&model.ConversationMessageDisposition{}, "tenant_id = ? AND message_id = ?", []any{7, "msg1"}, "sagex"},
		{&model.MessageTombstone{}, "tenant_id = ? AND message_id = ?", []any{7, "msg1"}, "feishu"},
		{&model.MessageTrace{}, "tenant_id = ? AND trace_id = ?", []any{7, "trace1"}, "unknown_legacy"},
	}
	for _, tc := range cases {
		var groupCode string
		if err := database.Model(tc.model).Where(tc.query, tc.args...).Select("group_code").Scan(&groupCode).Error; err != nil {
			t.Fatalf("query %T: %v", tc.model, err)
		}
		if groupCode != tc.expect {
			t.Fatalf("%T group_code=%q want=%q", tc.model, groupCode, tc.expect)
		}
	}

	var nilMigration *ChannelRecoveryGroupCodeMigration
	if err := nilMigration.Up(context.Background()); err == nil {
		t.Fatal("nil migration must fail closed")
	}
	if err := NewChannelRecoveryGroupCodeMigration(nil).Up(context.Background()); err == nil {
		t.Fatal("nil database must fail closed")
	}
	if err := NewChannelRecoveryGroupCodeMigration(database).Up(nil); err == nil {
		t.Fatal("nil context must fail closed")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.198.0")
	_, matches := registered.(*ChannelRecoveryGroupCodeMigration)
	if !ok || !matches || registered.Version() != "v3.198.0" || registered.Name() == "" || registered.Description() == "" {
		t.Fatalf("v3.198.0 registration invalid: ok=%v matches=%v", ok, matches)
	}
}

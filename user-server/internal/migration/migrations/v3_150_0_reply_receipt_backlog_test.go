package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/stretchr/testify/require"
)

func TestReplyReceiptBacklogMigrationSkipsStaleAndSageXOnly(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	now := time.Now()
	rows := []model.MessageHub{
		{TenantID: 7, ID: 701, Direction: "inbound", GroupCode: "personal_wx", AccountID: "10", ConversationID: "g", IsGroup: true, CreatedAt: now.Add(-time.Minute), Extra: model.JSONMap{"sagex": true, "ctx.sagex": true}},
		{TenantID: 7, ID: 702, Direction: "inbound", GroupCode: "xiaohongshu", AccountID: "13", ConversationID: "c", IsGroup: true, CreatedAt: now.Add(-10 * time.Minute), Extra: model.JSONMap{"ctx.sagex": true}},
		{TenantID: 7, ID: 703, Direction: "inbound", GroupCode: "xiaohongshu", AccountID: "13", ConversationID: "c2", IsGroup: true, CreatedAt: now.Add(-time.Minute), Extra: model.JSONMap{"ctx.sagex": true}},
	}
	require.NoError(t, database.WithContext(tenant.WithSystemScope(ctx)).Create(&rows).Error)
	receipts := []model.ReplyMessageReceipt{
		{TenantID: 7, HubID: 701, ScopeID: "s1", State: "pending"},
		{TenantID: 7, HubID: 702, ScopeID: "s2", State: "pending"},
		{TenantID: 7, HubID: 703, ScopeID: "s3", State: "pending"},
	}
	require.NoError(t, database.WithContext(tenant.WithSystemScope(ctx)).Create(&receipts).Error)
	require.NoError(t, NewReplyReceiptBacklogMigration(database).Up(ctx))
	var stored []model.ReplyMessageReceipt
	require.NoError(t, database.WithContext(tenant.WithSystemScope(ctx)).Order("hub_id").Find(&stored).Error)
	require.Len(t, stored, 3)
	require.Equal(t, "skipped", stored[0].State)
	require.Equal(t, "skipped", stored[1].State)
	require.Equal(t, "pending", stored[2].State)
}

package service

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// seedCanonicalBridgeOutboundAccount 为桥接出站用例播种权威渠道/账号主数据。
// 显式账号校验只认数值 ChannelAccount.ID，不再接受历史测试里的外部字符串账号。
func seedCanonicalBridgeOutboundAccount(t *testing.T, db *gorm.DB, tenantID uint, channelCode, name string) string {
	t.Helper()
	channel := &model.Channel{TenantID: tenantID, Name: channelCode, Code: channelCode, Type: "dm", Enabled: true}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(channel).Error; err != nil {
		t.Fatalf("写入 canonical 渠道夹具失败 channel=%s: %v", channelCode, err)
	}
	account := &model.ChannelAccount{
		TenantID: tenantID, ChannelID: channel.ID, Name: name,
		IdentifyCode: fmt.Sprintf("bridge-fixture-%s-%d-%s", channelCode, tenantID, name), Status: 1,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(account).Error; err != nil {
		t.Fatalf("写入 canonical 账号夹具失败 channel=%s: %v", channelCode, err)
	}
	return strconv.FormatUint(uint64(account.ID), 10)
}

func seedCanonicalAccountReplyPolicy(t *testing.T, database *gorm.DB, tenantID uint, accountID string, agentID uint) {
	t.Helper()
	result := database.WithContext(tenant.WithTenantID(context.Background(), tenantID)).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", tenantID, accountID).Updates(map[string]any{
		"auto_reply_agent_id": agentID, "group_reply_enabled": true, "private_reply_enabled": true,
	})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("seed canonical reply policy: account=%s rows=%d error=%v", accountID, result.RowsAffected, result.Error)
	}
}

func seedCanonicalPlatformReplyPolicy(t *testing.T, database *gorm.DB, tenantID uint, platform, platformAccountID string, agentID uint) context.Context {
	t.Helper()
	platformID, err := strconv.ParseUint(platformAccountID, 10, 64)
	if err != nil || platformID == 0 {
		t.Fatalf("invalid platform account ID %q: %v", platformAccountID, err)
	}
	canonicalAccountID := seedCanonicalBridgeOutboundAccount(t, database, tenantID, platform, "platform-policy-"+platformAccountID)
	seedCanonicalAccountReplyPolicy(t, database, tenantID, canonicalAccountID, agentID)
	canonicalID, err := strconv.ParseUint(canonicalAccountID, 10, 64)
	if err != nil {
		t.Fatalf("invalid canonical account ID %q: %v", canonicalAccountID, err)
	}
	ctx := customEditionContext(tenant.WithTenantID(context.Background(), tenantID))
	mapping := &model.PlatformChannelAccount{
		TenantID: tenantID, Platform: platform, PlatformAccountID: uint(platformID), ChannelAccountID: uint(canonicalID),
	}
	if err := database.WithContext(ctx).Create(mapping).Error; err != nil {
		t.Fatalf("seed explicit platform account mapping: %v", err)
	}
	for _, group := range []bool{false, true} {
		decision, err := NewAccountMessageGate().Decide(ctx, AccountMessageScope{
			Namespace: AccountNamespacePlatform, Platform: platform, AccountID: platformAccountID, IsGroup: group,
		}, AccountMessageReply)
		if err != nil || !decision.Enabled || decision.AgentID != agentID || decision.Account == nil || decision.Account.ID != uint(canonicalID) {
			t.Fatalf("platform reply policy preflight: platform=%s account=%s group=%v decision=%+v error=%v", platform, platformAccountID, group, decision, err)
		}
	}
	return ctx
}

// localBridgeSubmitContextCustomEdition 在既有精确能力夹具上显式开放定制版渠道，
// 让账号校验走真实 ChannelRepository edition 门，而不是绕过版本控制。
func localBridgeSubmitContextCustomEdition(t *testing.T, ctx context.Context, product, account, msgType string) context.Context {
	t.Helper()
	return localBridgeSubmitContext(t, edition.WithContext(ctx, edition.TypeCustom), product, account, msgType)
}

func customEditionContext(ctx context.Context) context.Context {
	return edition.WithContext(ctx, edition.TypeCustom)
}

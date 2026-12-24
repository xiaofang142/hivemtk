package service

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func seedCanonicalReplyPolicy(t *testing.T, db *gorm.DB, tenantID uint, accountID string, privateReply, groupReply bool) *AgentContext {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	agent := &model.AIAgent{
		TenantID: tenantID, AgentCode: fmt.Sprintf("reply-fixture-%d-%s", tenantID, accountID),
		Name: "reply fixture", Persona: "reply fixture", Status: 1,
	}
	if err := db.WithContext(ctx).Create(agent).Error; err != nil {
		t.Fatalf("seed reply agent: %v", err)
	}
	updated := db.WithContext(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, accountID, 1).
		Updates(map[string]any{"auto_reply_agent_id": agent.ID, "private_reply_enabled": privateReply, "group_reply_enabled": groupReply})
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("enable canonical reply policy: rows=%d err=%v", updated.RowsAffected, updated.Error)
	}
	loaded, err := NewAIAgentService().LoadContext(ctx, agent.ID)
	if err != nil || loaded == nil {
		t.Fatalf("load reply agent: agent=%v err=%v", loaded, err)
	}
	return loaded
}

func seedPlatformReplyPolicy(t *testing.T, db *gorm.DB, tenantID uint, platform, accountID string, privateReply, groupReply bool) *AgentContext {
	t.Helper()
	ctx := customEditionContext(tenant.WithTenantID(context.Background(), tenantID))
	channel := &model.Channel{TenantID: tenantID, Name: platform, Code: platform, Type: "dm", Enabled: true}
	if err := db.WithContext(ctx).Create(channel).Error; err != nil {
		t.Fatalf("seed platform channel: %v", err)
	}
	account, err := repository.NewPlatformChannelAccountRepositoryWithDB(db).Resolve(ctx, platform, accountID)
	if err != nil || account == nil {
		t.Fatalf("resolve canonical platform account: account=%v err=%v", account, err)
	}
	return seedCanonicalReplyPolicy(t, db, tenantID, strconv.FormatUint(uint64(account.ID), 10), privateReply, groupReply)
}

func boundReplyAgentForTest(t *testing.T, svc *WebhookService, ctx context.Context, channel WebhookChannel, accountID string, isGroup bool) *AgentContext {
	t.Helper()
	verified, err := svc.accountReplyContext(ctx, AccountMessageScope{
		Namespace: defaultAccountNamespace(string(channel)), GroupCode: string(channel), AccountID: accountID, IsGroup: isGroup,
	})
	if err != nil {
		t.Fatalf("verify reply policy: %v", err)
	}
	agent, err := svc.loadAgentForChannel(verified, channel, accountID)
	if err != nil || agent == nil {
		t.Fatalf("load canonical reply binding: agent=%v err=%v", agent, err)
	}
	return agent
}

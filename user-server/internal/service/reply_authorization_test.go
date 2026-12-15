package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type syntheticReplyPolicy struct {
	TenantID  uint
	AccountID uint
	Platform  string
	Module    string
	AgentID   uint
	Mode      string
	Version   uint
	IsCurrent bool
}

func (syntheticReplyPolicy) TableName() string { return "agent_quality_policies" }

func TestReplyAuthorization_GatewayMentionWithoutGrantSkipsBusinessData(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyGroupGrant{}, &syntheticReplyPolicy{})
	ctx := tenant.OnlyTenant(context.Background(), 7519)
	policy := syntheticReplyPolicy{TenantID: 7519, AccountID: 1, Platform: "douyin", Module: "reply", AgentID: 8, Mode: "enforce", Version: 4, IsCurrent: true}
	if err := database.WithContext(ctx).Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	trigger := &fakeAITrigger{}
	reads := 0
	account := &model.ChannelAccount{TenantID: 7519, ID: 1, Status: 1, GroupReplyEnabled: true, AutoReplyAgentID: new(uint)}
	*account.AutoReplyAgentID = 8
	authorization := NewReplyAuthorizationService(repository.NewReplyAuthorizationRepositoryWithDB(database)).(*replyAuthorizationService)
	authorization.gate = &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
	ingress := &InboxIngressService{
		hubRepo: repository.NewMessageHubRepositoryWithDB(database), aiTrigger: trigger, replyAuthorization: authorization,
		sharedBusinessForEvent: func(context.Context, *model.MessageEvent) SharedBusinessInput { reads++; return SharedBusinessInput{} },
	}
	event := &model.MessageEvent{Channel: "douyin", ConversationID: "conversation", EventID: "first", IsGroup: true, GroupID: "ungranted", SenderID: "member", Content: "@客服 部署报错怎么查", Extra: model.JSONMap{"ingress_entry": "gateway", "account_namespace": "channel", "account_id": "1", "ctx.mentioned": true}}
	got := ingress.attemptAITrigger(ctx, event, event.EventID)
	if got != aiTriggerPolicyDenied || reads != 0 || trigger.called != 0 {
		t.Fatalf("未授权点名必须在加载资料前沉默，实际决策 %v 资料 %d 模型 %d", got, reads, trigger.called)
	}
}

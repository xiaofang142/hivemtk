package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type duplicatePolicySenderSpy struct {
	channelSender
	calls              int
	firstHandoffQueued bool
}

func (spy *duplicatePolicySenderSpy) Send(ctx context.Context, request *OutboundRequest) *OutboundResult {
	spy.calls++
	result := spy.channelSender.Send(ctx, request)
	if spy.calls == 1 {
		spy.firstHandoffQueued = result != nil && result.Queued
		request.Fail(&ChannelError{
			Category: CategoryBadRequest, Retryable: false,
			Raw: "duplicate reply already delivered/pending (test transport duplicate)",
		})
		return &OutboundResult{}
	}
	return result
}

func ensureDuplicatePolicyOutboundIndex(t *testing.T, database *gorm.DB) {
	t.Helper()
	if err := database.Exec("DROP INDEX IF EXISTS uni_message_hub_platform_msg_conv").Error; err != nil {
		t.Fatalf("reset message hub outbound index: %v", err)
	}
	if err := database.Exec("DROP INDEX IF EXISTS idx_duplicate_policy_bridge_outbound").Error; err != nil {
		t.Fatalf("reset bridge idempotency index: %v", err)
	}
	if err := database.Exec("CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id, group_code, msg_id, conversation_id, direction)").Error; err != nil {
		t.Fatalf("create message hub outbound index: %v", err)
	}
	if err := database.Exec("CREATE UNIQUE INDEX idx_duplicate_policy_bridge_outbound ON message_hub (tenant_id, group_code, account_id, msg_id, conversation_id, direction)").Error; err != nil {
		t.Fatalf("create bridge idempotency index: %v", err)
	}
}

func seedDuplicatePolicyAgent(t *testing.T, database *gorm.DB, accountID string) *AgentContext {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), c01TenantA)
	agent := &model.AIAgent{
		TenantID: c01TenantA, AgentCode: fmt.Sprintf("duplicate-policy-%d", time.Now().UnixNano()),
		Name: "duplicate policy", Persona: "duplicate policy", Status: 1,
	}
	if err := database.WithContext(ctx).Create(agent).Error; err != nil {
		t.Fatalf("seed reply agent: %v", err)
	}
	result := database.WithContext(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ? AND status = ?", c01TenantA, accountID, 1).
		Updates(map[string]any{"auto_reply_agent_id": agent.ID, "private_reply_enabled": true, "group_reply_enabled": false})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("enable canonical reply policy: rows=%d err=%v", result.RowsAffected, result.Error)
	}
	loaded, err := NewAIAgentService().LoadContext(ctx, agent.ID)
	if err != nil || loaded == nil {
		t.Fatalf("load reply agent: agent=%v err=%v", loaded, err)
	}
	return loaded
}

func TestDeliverAIResult_DuplicateRegenerationRechecksReplyPolicy(t *testing.T) {
	for _, testCase := range []struct {
		name         string
		changePolicy func(*testing.T, *gorm.DB, string, uint)
	}{
		{
			name: "policy_disabled",
			changePolicy: func(t *testing.T, database *gorm.DB, accountID string, _ uint) {
				result := database.WithContext(tenant.WithTenantID(context.Background(), c01TenantA)).
					Model(&model.ChannelAccount{}).Where("tenant_id = ? AND id = ?", c01TenantA, accountID).
					Update("private_reply_enabled", false)
				if result.Error != nil || result.RowsAffected != 1 {
					t.Fatalf("disable reply policy: rows=%d err=%v", result.RowsAffected, result.Error)
				}
			},
		},
		{
			name: "canonical_agent_changed",
			changePolicy: func(t *testing.T, database *gorm.DB, accountID string, currentAgentID uint) {
				replacement := &model.AIAgent{
					TenantID: c01TenantA, AgentCode: fmt.Sprintf("duplicate-regenerated-%d", time.Now().UnixNano()),
					Name: "duplicate regenerated", Persona: "duplicate regenerated", Status: 1,
				}
				if err := database.WithContext(tenant.WithTenantID(context.Background(), c01TenantA)).Create(replacement).Error; err != nil {
					t.Fatalf("create replacement agent: %v", err)
				}
				if replacement.ID == currentAgentID {
					t.Fatal("replacement agent must have a different ID")
				}
				result := database.WithContext(tenant.WithTenantID(context.Background(), c01TenantA)).
					Model(&model.ChannelAccount{}).Where("tenant_id = ? AND id = ?", c01TenantA, accountID).
					Update("auto_reply_agent_id", replacement.ID)
				if result.Error != nil || result.RowsAffected != 1 {
					t.Fatalf("change canonical reply agent: rows=%d err=%v", result.RowsAffected, result.Error)
				}
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ws, baseContext := newBridgeSentTestService(t)
			t.Cleanup(func() { ws.Stop(baseContext) })
			database := ws.eventRepo.GetDB()
			if err := database.AutoMigrate(&model.AIAgent{}, &model.SessionMessage{}); err != nil {
				t.Fatalf("migrate reply/session fixture: %v", err)
			}
			ensureDuplicatePolicyOutboundIndex(t, database)
			accountID := seedCanonicalOutboundAccount(t, database, c01TenantA, "douyin", "duplicate-policy")
			agent := seedDuplicatePolicyAgent(t, database, accountID)
			ctx := localBridgeSubmitContext(t, tenant.WithTenantID(baseContext, c01TenantA), "douyin", accountID, "text")
			hub := bridgeInboundHub("douyin", accountID, "duplicate-policy-conversation", "duplicate-policy-customer")
			hub.TenantID = c01TenantA
			hub.Extra = model.JSONMap{"account_namespace": AccountNamespaceChannel}
			payload := &ParsedPayload{
				EventID: "duplicate-policy-event", Sender: hub.SenderID, ChatID: hub.ConversationID,
				Content: "duplicate policy question", Extra: map[string]any{"account_namespace": AccountNamespaceChannel},
			}
			priorIngress := GlobalInboxIngressService()
			authorizerCalls := 0
			SetGlobalInboxIngressService(&InboxIngressService{outboundAuthorizer: func(
				authorizationContext context.Context, channel, authorizedAccount, messageType string, authorizedAt time.Time,
			) error {
				authorizerCalls++
				return capregistry.AuthorizeBridgeSubmission(authorizationContext, channel, authorizedAccount, messageType, authorizedAt)
			}})
			t.Cleanup(func() { SetGlobalInboxIngressService(priorIngress) })
			actualSender, senderAvailable := ws.outboundSenderFor(ChannelDouyin)
			if !senderAvailable {
				t.Fatal("douyin canonical sender unavailable")
			}
			senderSpy := &duplicatePolicySenderSpy{channelSender: actualSender}
			ws.sendersMu.Lock()
			ws.senders[ChannelDouyin] = senderSpy
			ws.sendersMu.Unlock()
			releaseReplyClaimForTest(t, payload.EventID)
			secondReply := "regenerated reply after policy change"
			regenerationCalls := 0
			authorizationCallsBeforeRegeneration := 0
			ws.deliverAIResult(ctx, webhookReplyRequest{
				channel: ChannelDouyin, accountID: accountID, payload: payload, hub: hub, agent: agent,
				incoming: &IncomingContext{GroupCode: "douyin", AccountID: accountID, SenderID: hub.SenderID, MessageID: payload.EventID},
			}, &HandleResult{SessionID: "duplicate-policy-session", AIReplied: true, Reply: "first reply before duplicate"},
				func(context.Context, *IncomingContext, *AgentContext) (*HandleResult, error) {
					regenerationCalls++
					authorizationCallsBeforeRegeneration = authorizerCalls
					if authorizerCalls == 0 || senderSpy.calls != 1 || !senderSpy.firstHandoffQueued {
						t.Fatalf("重生成必须发生在首轮真实授权和 sender 入队之后：授权=%d sender=%d queued=%t", authorizerCalls, senderSpy.calls, senderSpy.firstHandoffQueued)
					}
					testCase.changePolicy(t, database, accountID, agent.AgentID)
					return &HandleResult{SessionID: "duplicate-policy-session", AIReplied: true, Reply: secondReply}, nil
				})
			if regenerationCalls != 1 {
				t.Fatalf("测试必须实际经过一次 duplicate 重生成，实际 %d", regenerationCalls)
			}
			if authorizationCallsBeforeRegeneration == 0 || authorizerCalls != authorizationCallsBeforeRegeneration {
				t.Fatalf("策略变化后第二轮不得进入真实能力授权，重生成前=%d 最终=%d", authorizationCallsBeforeRegeneration, authorizerCalls)
			}
			if senderSpy.calls != 1 {
				t.Fatalf("策略变化后第二轮不得进入实际渠道 sender，首次 duplicate 应调用一次，实际 %d", senderSpy.calls)
			}
			var pendingCount int64
			if err := database.Model(&model.MessageHub{}).
				Where("tenant_id = ? AND conversation_id = ? AND direction = ? AND status = ?", c01TenantA, hub.ConversationID, "outbound", "pending").
				Count(&pendingCount).Error; err != nil {
				t.Fatalf("count regenerated outbound rows: %v", err)
			}
			if pendingCount != 0 {
				t.Fatalf("策略变化后第二轮不得进入 sender/pending 出站，实际 %d", pendingCount)
			}
		})
	}
}

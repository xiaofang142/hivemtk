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
	calls int
}

func (spy *duplicatePolicySenderSpy) Send(ctx context.Context, request *OutboundRequest) *OutboundResult {
	spy.calls++
	return spy.channelSender.Send(ctx, request)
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
					TenantID: c01TenantA, AgentCode: fmt.Sprintf("duplicate-regenerated-%s", accountID),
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
			if err := database.AutoMigrate(&model.AIAgent{}); err != nil {
				t.Fatalf("migrate reply agent fixture: %v", err)
			}
			accountID := seedCanonicalOutboundAccount(t, database, c01TenantA, "douyin", "duplicate-policy")
			agent := seedCanonicalReplyPolicy(t, database, c01TenantA, accountID, true, false)
			ctx := localBridgeSubmitContext(t, tenant.WithTenantID(baseContext, c01TenantA), "douyin", accountID, "text")
			hub := bridgeInboundHub("douyin", accountID, "duplicate-policy-conversation", "duplicate-policy-customer")
			hub.TenantID = c01TenantA
			hub.Extra = model.JSONMap{"account_namespace": AccountNamespaceChannel}
			payload := &ParsedPayload{
				EventID: "duplicate-policy-event", Sender: hub.SenderID, ChatID: hub.ConversationID,
				Content: "duplicate policy question", Extra: map[string]any{"account_namespace": AccountNamespaceChannel},
			}
			firstReply := "already delivered reply"
			if err := database.Create(&model.MessageHub{
				TenantID: c01TenantA, Platform: hub.Platform, AccountID: accountID,
				ConversationID: hub.ConversationID, Direction: "outbound", Status: "delivered",
				MsgType: "text", Content: firstReply,
				MsgID: ContentHashMsgID(hub.Platform, hub.ConversationID, firstReply), SentAt: time.Now(),
			}).Error; err != nil {
				t.Fatalf("seed delivered reply: %v", err)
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
				incoming: &IncomingContext{Platform: "douyin", AccountID: accountID, SenderID: hub.SenderID, MessageID: payload.EventID},
			}, &HandleResult{SessionID: "duplicate-policy-session", AIReplied: true, Reply: firstReply},
				func(context.Context, *IncomingContext, *AgentContext) (*HandleResult, error) {
					regenerationCalls++
					authorizationCallsBeforeRegeneration = authorizerCalls
					if authorizerCalls == 0 || senderSpy.calls != 1 {
						t.Fatalf("重生成必须发生在首轮真实授权和 duplicate sender 之后：授权=%d sender=%d", authorizerCalls, senderSpy.calls)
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

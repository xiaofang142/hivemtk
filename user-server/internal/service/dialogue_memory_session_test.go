package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestDialogueMemory_ContextWithoutRepositoryFails(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 71)
	text, err := newDialogueMemoryServiceNoDB(nil).BuildContext(ctx, "session", "")
	if err == nil || text != "" {
		t.Fatal("仓储未就绪时应返回错误，不应返回成功的空上下文")
	}
}

func TestDialogueMemory_SalesSessionHistory(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.CustomerSession{}, &model.SessionMessage{}, &model.MessageHub{}, &model.DialogueMemory{}, &model.Customer{})
	ctx := tenant.WithTenantID(context.Background(), 71)
	hub := repository.NewMessageHubRepositoryWithDB(database)
	orchestrator := SmartCSOrchestrator{
		sessionRepo: repository.NewCustomerSessionRepositoryWithDB(database),
		messageRepo: repository.NewSessionMessageRepositoryWithDB(database),
	}
	memories := NewDialogueMemoryService(nil)
	engine := SalesEngine{memory: memories}
	for _, scenario := range []struct {
		name, sender, conversation string
		sameKey                    bool
	}{
		{"异键", "buyer-a", "thread-a", false},
		{"同键", "buyer-b", "sess_custom_shop_buyer-b", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			inbound := newInboundHubMessage("custom", "shop", scenario.conversation, scenario.sender, "提问-"+scenario.sender, "event-"+scenario.sender, nil)
			if err := hub.Create(ctx, inbound); err != nil {
				t.Fatal(err)
			}
			payload := &ParsedPayload{Sender: inbound.SenderID, Content: inbound.Content, ChatID: inbound.ConversationID}
			incoming := newIncomingContext(WebhookChannel(inbound.GroupCode), inbound.AccountID, payload, inbound)
			session, err := orchestrator.findOrCreateSession(ctx, incoming)
			if err != nil {
				t.Fatal(err)
			}
			request := salesRequestFromIncomingContext(session.SessionID, session.UserID, incoming)
			if request.SessionID == "" || request.CustomerID != scenario.sender || request.ConversationID != scenario.conversation || (request.SessionID == request.ConversationID) != scenario.sameKey {
				t.Fatal("销售请求未保留会话、渠道用户和对话键的预期关系")
			}
			if err := orchestrator.saveInboundMessage(ctx, session, incoming); err != nil {
				t.Fatal(err)
			}
			memory, err := engine.recallMemory(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			memory.Summary = "摘要-" + scenario.sender
			if err := memories.repo.SaveDialogueMemory(ctx, memory); err != nil {
				t.Fatal(err)
			}
			page, total, err := memories.ListVisibleMemories(ctx, SessionScope{Role: "staff", UserID: 7}, request.CustomerID, 1, 20)
			if err != nil || total != 1 || len(page) != 1 || page[0].ID != memory.ID || page[0].SessionID != session.SessionID {
				t.Errorf("销售引擎创建的未分配会话应在员工列表中精确命中，实际共 %d 条，错误 %v", total, err)
			}
			reply := "回复-" + scenario.sender
			if err := orchestrator.saveOutboundMessage(ctx, session, reply, true); err != nil {
				t.Fatal(err)
			}
			if err := hub.Create(ctx, newInboundHubMessage("custom", "another-shop", session.SessionID, scenario.sender, "排除-其他账号", inbound.MsgID, nil)); err != nil {
				t.Fatal(err)
			}
			if err := hub.Create(ctx, newInboundHubMessage("custom", "shop", "another-"+scenario.conversation, scenario.sender, "排除-其他对话", inbound.MsgID, nil)); err != nil {
				t.Fatal(err)
			}
			for _, message := range []model.SessionMessage{
				{SessionID: session.SessionID, SenderType: "agent", Content: "排除-内部备注", IsInternal: true},
				{SessionID: session.SessionID, SenderType: "system", Content: "排除-系统提示"},
				{SessionID: "another-" + session.SessionID, SenderType: "user", SenderID: scenario.sender, Content: "排除-其他会话"},
			} {
				if err := orchestrator.messageRepo.Create(ctx, &message); err != nil {
					t.Fatal(err)
				}
			}
			foreign := tenant.WithTenantID(context.Background(), 72)
			if err := orchestrator.messageRepo.Create(foreign, &model.SessionMessage{SessionID: session.SessionID, SenderType: "user", Content: "排除-其他租户"}); err != nil {
				t.Fatal(err)
			}
			short, err := memories.GetShortTermMemory(ctx, session.SessionID)
			if err != nil || len(short) != 2 || short[0].Role != "user" || short[0].Content != inbound.Content || short[1].Role != "ai" || short[1].Content != reply {
				t.Errorf("短期应仅按时间返回本会话的提问和回复，实际 %d 条，错误 %v", len(short), err)
			}
			long, err := memories.GetLongTermMemory(ctx, session.SessionID)
			if err != nil || long == nil || long.ID != memory.ID || long.CustomerID != scenario.sender || long.Summary != memory.Summary {
				t.Errorf("长期应读取销售请求创建的同一行，错误 %v", err)
			}
			text, err := memories.BuildContext(ctx, session.SessionID, "")
			if err != nil || !strings.Contains(text, memory.Summary) || strings.Count(text, inbound.Content) != 1 || strings.Count(text, reply) != 1 || strings.Contains(text, "排除-") {
				t.Errorf("上下文应仅含本会话摘要和各一条提问、回复，错误 %v", err)
			}
		})
	}
}

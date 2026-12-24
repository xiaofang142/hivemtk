package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestInboxSummaryUsesActualCountsAndQuotes(t *testing.T) {
	now := time.Now().UTC()
	rows := []map[string]any{
		{"sender_id": "a", "sender_name": "小林", "content": "周五发样品", "content_type": "text", "sent_at": now},
		{"sender_id": "b", "sender_name": "小林", "content": "https://example.test/image", "content_type": "image", "sent_at": now.Add(-time.Minute)},
		{"sender_id": "a", "sender_name": "旧昵称", "content": "库存充足", "created_at": now.Add(-2 * time.Minute)},
	}
	poster, err := summarizeInboxMessages(context.Background(), rows, 205, "en", func(_ context.Context, request llm.DispatchRequest) (*llm.DispatchResult, error) {
		if request.Scenario != llm.ScenarioLongSummary || !request.JSONMode || !strings.Contains(request.SystemPrompt, "English") {
			t.Fatal("应使用长摘要场景并要求英文 JSON 输出")
		}
		var transcript []inboxSummaryExcerpt
		if err := json.Unmarshal([]byte(request.Prompt), &transcript); err != nil {
			t.Fatal(err)
		}
		if len(transcript) != 2 || transcript[0].Text != "库存充足" || transcript[1].Text != "周五发样品" {
			t.Fatalf("unexpected transcript: %#v", transcript)
		}
		return &llm.DispatchResult{Content: "```json\n" + `{"overview":"Sample shipment","headline":"Samples ship on Friday","quote_ids":[999,3,3,1]}` + "\n```"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if poster.MessageCount != 3 || poster.TotalMessages != 205 || poster.TextCount != 2 || poster.ParticipantCount != 2 || !poster.StartedAt.Equal(now.Add(-2*time.Minute)) || !poster.EndedAt.Equal(now) {
		t.Fatalf("unexpected statistics: %#v", poster)
	}
	if poster.ActiveSpeakers[0].Name != "小林" || poster.ActiveSpeakers[0].Count != 2 || poster.ActiveSpeakers[1].Count != 1 {
		t.Fatalf("unexpected ranking: %#v", poster.ActiveSpeakers)
	}
	if len(poster.Quotes) != 2 || poster.Quotes[0].Text != "库存充足" || poster.Quotes[1].Text != "周五发样品" {
		t.Fatalf("unexpected quotes: %#v", poster.Quotes)
	}
}

func TestInboxSummarySkipsInferenceWhenNoReadableText(t *testing.T) {
	rows := []map[string]any{{"content_type": "image", "content": "https://example.test/image"}}
	_, err := summarizeInboxMessages(context.Background(), rows, 1, "zh", nil)
	if !errors.Is(err, ErrInboxSummaryNoText) {
		t.Fatalf("expected no-text error, got %v", err)
	}
}

func TestInboxSummaryRequiresTenantAndRoleBeforeReading(t *testing.T) {
	var inbox InboxService
	_, err := inbox.GenerateConversationSummary(context.Background(), InboxSummaryRequest{ConversationID: 1}, InboxScope{Role: "admin"})
	if !errors.Is(err, ErrInboxForbidden) {
		t.Fatalf("expected missing tenant to be forbidden, got %v", err)
	}
}

func TestInboxSummaryReadsScopedDirectAndGroupThreads(t *testing.T) {
	inbox, db := newInboxService(t)
	direct := t10Conv("wecom", "summary-account", "direct", "direct-thread", "单聊客户")
	groupLead := t10Conv("wecom", "summary-account", "group-lead", "项目群", "群成员甲")
	groupMember := t10Conv("wecom", "summary-account", "group-member", "项目群", "群成员乙")
	outsideGroup := t10Conv("wecom", "summary-account", "outside", "项目群", "其他租户")
	outsideGroup.TenantID = 2
	direct.AssignedTo, groupLead.AssignedTo = "summary-agent", "summary-agent"
	if err := db.Create([]*model.InboxConversation{direct, groupLead, groupMember, outsideGroup}).Error; err != nil {
		t.Fatal(err)
	}
	for index, conversation := range []*model.InboxConversation{direct, groupLead, groupMember, outsideGroup} {
		message := model.MessageHub{
			TenantID: conversation.TenantID, GroupCode: conversation.GroupCode, AccountID: conversation.AccountID,
			MsgID: conversation.CustomerID, Direction: "inbound", MsgType: "text", SenderID: conversation.CustomerID,
			SenderName: conversation.CustomerName, ReceiverID: conversation.AccountID, Content: conversation.CustomerName,
			ConversationID: conversation.ConversationID, SentAt: time.Now().Add(time.Duration(index) * time.Second),
		}
		if err := db.Create(&message).Error; err != nil {
			t.Fatal(err)
		}
	}

	var inferenceCalls atomic.Int32
	systemModel := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		call := inferenceCalls.Add(1)
		var completion struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(request.Body).Decode(&completion); err != nil || len(completion.Messages) != 2 || completion.Messages[0].Role != "system" || completion.Messages[1].Role != "user" {
			t.Error("摘要请求应将指令与会话摘录分别发送")
		} else {
			var excerpts []inboxSummaryExcerpt
			if json.Unmarshal([]byte(completion.Messages[1].Content), &excerpts) != nil || strings.Contains(completion.Messages[1].Content, "其他租户") || (call == 1 && (len(excerpts) != 1 || excerpts[0].Text != "单聊客户")) || (call == 2 && (len(excerpts) != 2 || excerpts[0].Text != "群成员甲" || excerpts[1].Text != "群成员乙")) {
				t.Error("模型收到的摘录与可见会话范围不符")
			}
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{
			"content": `{"overview":"有新进展","headline":"讨论项目进度","quote_ids":[1,2]}`,
		}}}})
	}))
	t.Cleanup(systemModel.Close)
	dispatcher := llm.GetGlobalDispatcher()
	previousRoute := dispatcher.GetRoute(llm.ScenarioLongSummary)
	provider := llm.ProviderConfig{Name: "inbox-summary-fixture", Model: "system-summary", BaseURL: systemModel.URL, APIType: "openai", Enabled: true, AllowPrivateBaseURL: true}
	dispatcher.AddProvider(provider)
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLongSummary, Provider: provider.Name})
	t.Cleanup(func() {
		dispatcher.SetRoute(*previousRoute)
		dispatcher.RemoveProvider(provider.Name)
	})
	appConfig := config.GetAppConfig()
	previousConfig := appConfig
	t.Cleanup(func() { config.SetAppConfig(&previousConfig) })
	appConfig.Inference = config.InferenceConfig{}
	config.SetAppConfig(&appConfig)
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := InboxScope{Role: "customer_service", Username: "summary-agent"}
	directPoster, err := inbox.GenerateConversationSummary(ctx, InboxSummaryRequest{ConversationID: direct.ID}, scope)
	if err != nil || directPoster.IsGroup || directPoster.Title != "单聊客户" || directPoster.Model != provider.Model || directPoster.MessageCount != 1 || len(directPoster.Quotes) != 1 || inferenceCalls.Load() != 1 {
		t.Fatalf("unexpected direct summary: %+v, error: %v, calls: %d", directPoster, err, inferenceCalls.Load())
	}
	groupPoster, err := inbox.GenerateConversationSummary(ctx, InboxSummaryRequest{ConversationID: groupLead.ID}, scope)
	if err != nil || !groupPoster.IsGroup || groupPoster.Title != "项目群" || groupPoster.Model != provider.Model || groupPoster.MessageCount != 2 || len(groupPoster.Quotes) != 2 || groupPoster.Quotes[0].Text != "群成员乙" || groupPoster.Quotes[1].Text != "群成员甲" {
		t.Fatalf("unexpected group summary: %+v, error: %v", groupPoster, err)
	}
	if _, err := inbox.GenerateConversationSummary(ctx, InboxSummaryRequest{ConversationID: outsideGroup.ID}, InboxScope{Role: "admin"}); !errors.Is(err, ErrInboxConversationMissing) || inferenceCalls.Load() != 2 {
		t.Fatalf("cross-tenant request must not reach inference, calls=%d err=%v", inferenceCalls.Load(), err)
	}
	if _, err := inbox.GenerateConversationSummary(ctx, InboxSummaryRequest{ConversationID: direct.ID}, InboxScope{Role: "customer_service", Username: "another-agent"}); !errors.Is(err, ErrInboxForbidden) || inferenceCalls.Load() != 2 {
		t.Fatalf("其他坐席不可发起摘要，calls=%d err=%v", inferenceCalls.Load(), err)
	}
}

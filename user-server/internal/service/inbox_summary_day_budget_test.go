package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/timeutil"
)

func TestInboxSummaryGroupUsesOnlyBusinessDay(t *testing.T) {
	inbox, db := newInboxService(t)
	start := timeutil.StartOfBusinessDay(time.Now())
	conversation := t10Conv("wecom", "summary-day-account", "lead", "summary-day-group", "成员")
	conversation.AssignedTo = "summary-day-agent"
	if err := db.Create(conversation).Error; err != nil {
		t.Fatal(err)
	}
	for index, sentAt := range []time.Time{start.Add(-time.Microsecond), start, start.Add(time.Hour), start.AddDate(0, 0, 1)} {
		message := model.MessageHub{TenantID: 1, GroupCode: conversation.GroupCode, AccountID: conversation.AccountID, MsgID: fmt.Sprint(index), ConversationID: conversation.ConversationID, Direction: "inbound", MsgType: "text", SenderID: "member", Content: fmt.Sprint(index), SentAt: sentAt}
		if err := db.Create(&message).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := inbox.inboxRepo.AttachT10ConversationMeta(t.Context(), []*model.InboxConversation{conversation}); err != nil {
		t.Fatal(err)
	}
	conversation.IsGroup = true
	conversation.GroupKey = conversation.GroupCode + "|" + conversation.AccountID + "|" + conversation.ConversationID
	ctx := tenant.WithTenantID(t.Context(), 1)
	rows, total, err := inbox.inboxSummaryThread(ctx, conversation, InboxScope{Role: "customer_service", Username: conversation.AssignedTo})
	if err != nil || total != 2 || len(rows) != 2 || rows[0]["content"] != "2" || rows[1]["content"] != "1" {
		t.Fatalf("day rows=%v total=%d error=%v", rows, total, err)
	}
	if err := db.Where("sent_at >= ? AND sent_at < ?", start, start.AddDate(0, 0, 1)).Delete(&model.MessageHub{}).Error; err != nil {
		t.Fatal(err)
	}
	rows, total, err = inbox.inboxSummaryThread(ctx, conversation, InboxScope{Role: "admin"})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("must not fall back to another day: rows=%v total=%d error=%v", rows, total, err)
	}
	if _, err := summarizeInboxMessages(ctx, rows, total, "zh", func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
		t.Fatal("must not summarize yesterday when today has no messages")
		return nil, nil
	}); !errors.Is(err, ErrInboxSummaryEmpty) {
		t.Fatalf("empty current day: %v", err)
	}
	var messages []model.MessageHub
	for index := 0; index < 205; index++ {
		messages = append(messages, model.MessageHub{TenantID: 1, GroupCode: conversation.GroupCode, AccountID: conversation.AccountID, MsgID: fmt.Sprintf("today-%d", index), ConversationID: conversation.ConversationID, Direction: "inbound", MsgType: "text", Content: fmt.Sprintf("today-%d", index), SentAt: start.Add(time.Duration(index) * time.Second)})
	}
	for index := 0; index < 4; index++ {
		outside := messages[0]
		outside.MsgID = fmt.Sprintf("outside-%d", index)
		switch index {
		case 0:
			outside.TenantID = 2
		case 1:
			outside.AccountID = "another-account"
		case 2:
			outside.GroupCode = "telegram"
		case 3:
			outside.ConversationID = "another-group"
		}
		messages = append(messages, outside)
	}
	if err := db.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	rows, total, err = inbox.inboxSummaryThread(ctx, conversation, InboxScope{Role: "admin"})
	if err != nil || total != 205 || len(rows) != 200 || rows[0]["content"] != "today-204" || rows[199]["content"] != "today-5" {
		t.Fatalf("current-day scoped counts and newest limit: count=%d total=%d error=%v", len(rows), total, err)
	}
	if _, _, err := inbox.inboxSummaryThread(ctx, conversation, InboxScope{Role: "customer_service", Username: "another-agent"}); !errors.Is(err, ErrInboxForbidden) {
		t.Fatalf("invisible group must be forbidden: %v", err)
	}
	if _, _, err := inbox.inboxSummaryThread(t.Context(), conversation, InboxScope{Role: "admin"}); !errors.Is(err, ErrInboxForbidden) {
		t.Fatalf("missing tenant must be forbidden: %v", err)
	}
}

func TestInboxSummaryFitsModelBudgetAndRetainsLatest(t *testing.T) {
	dispatcher := llm.GetGlobalDispatcher()
	previous := dispatcher.GetRoute(llm.ScenarioLongSummary)
	provider := llm.ProviderConfig{Name: "summary-budget-fixture", Model: "summary-budget-fixture", Enabled: true, ContextWindow: 4096, MaxInputTokens: 1400}
	dispatcher.AddProvider(provider)
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLongSummary, Provider: provider.Name})
	t.Cleanup(func() { dispatcher.SetRoute(*previous); dispatcher.RemoveProvider(provider.Name) })
	for _, longMessage := range []bool{false, true} {
		t.Run(fmt.Sprint(longMessage), func(t *testing.T) {
			var rows []map[string]any
			for index := 0; index < 60; index++ {
				rows = append(rows, map[string]any{"content": fmt.Sprintf("消息%02d:%s末尾", index, strings.Repeat("中文\"\\🙂", 20)), "content_type": "text"})
			}
			if longMessage {
				rows = []map[string]any{{"content": "旧开头" + strings.Repeat("中🙂\\\"", 5000) + "最近结尾", "content_type": "text"}}
			}
			_, err := summarizeInboxMessages(t.Context(), rows, int64(len(rows)), "zh", func(_ context.Context, request llm.DispatchRequest) (*llm.DispatchResult, error) {
				if size := len(request.SystemPrompt) + len(request.Prompt) + 32; size > provider.MaxInputTokens {
					t.Errorf("full request bytes=%d exceeds conservative input budget=%d", size, provider.MaxInputTokens)
				}
				var excerpts []inboxSummaryExcerpt
				if err := json.Unmarshal([]byte(request.Prompt), &excerpts); err != nil || len(excerpts) == 0 {
					t.Fatalf("invalid transcript: %v", err)
				}
				if longMessage {
					if strings.Contains(request.Prompt, "旧开头") || !strings.HasSuffix(excerpts[0].Text, "最近结尾") {
						t.Errorf("must retain latest suffix: %s", excerpts[0].Text)
					}
				} else if excerpts[len(excerpts)-1].ID != 1 || len(excerpts) >= len(rows) {
					t.Errorf("must retain newest messages in chronological order: %v", excerpts)
				}
				return &llm.DispatchResult{Content: `{"overview":"摘要","headline":"当日进展"}`}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	provider.MaxInputTokens = 256
	dispatcher.AddProvider(provider)
	poster, err := summarizeInboxMessages(t.Context(), []map[string]any{{"content": "最新消息"}}, 1, "zh", func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
		t.Fatal("must not invoke a model when instructions do not fit")
		return nil, nil
	})
	if err != nil || poster == nil || len(poster.Quotes) != 1 || poster.Quotes[0].Text != "最新消息" {
		t.Fatalf("expected source fallback without invoking the model, got %v", err)
	}
	assertInboxSummaryMode(t, poster, "extractive", "input_budget")
}

func TestInboxSummaryInputBudgetBoundary(t *testing.T) {
	excerpts := []inboxSummaryExcerpt{{ID: 2, Text: "旧消息"}, {ID: 1, Text: "最近消息"}}
	encoded, err := json.Marshal(excerpts)
	if err != nil {
		t.Fatal(err)
	}
	const instructions = "json instructions"
	budget := len(instructions) + len(encoded) + 32
	for _, test := range []struct {
		budget int
		count  int
	}{{budget, 2}, {budget - 1, 1}} {
		retained, prompt, err := inboxSummaryFitInput(append([]inboxSummaryExcerpt(nil), excerpts...), instructions, test.budget)
		if err != nil || len(retained) != test.count || retained[len(retained)-1].ID != 1 || len(instructions)+len(prompt)+32 > test.budget {
			t.Fatalf("boundary budget=%d excerpts=%v error=%v", test.budget, retained, err)
		}
	}
}

func TestInboxSummaryUnavailableBudgetReturnsModelFallback(t *testing.T) {
	dispatcher := llm.GetGlobalDispatcher()
	previous := dispatcher.GetRoute(llm.ScenarioLongSummary)
	provider := llm.ProviderConfig{Name: "summary-unavailable-budget-fixture", Model: "summary-unavailable-budget-fixture", Enabled: true, ReasoningReserveTokens: -1}
	dispatcher.AddProvider(provider)
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLongSummary, Provider: provider.Name})
	t.Cleanup(func() { dispatcher.SetRoute(*previous); dispatcher.RemoveProvider(provider.Name) })
	poster, err := summarizeInboxMessages(t.Context(), []map[string]any{{"content": "最新真实消息"}}, 1, "zh", func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
		t.Fatal("模型预算配置不可用时不应发起推理")
		return nil, nil
	})
	if err != nil || poster == nil || len(poster.Quotes) != 1 || poster.Quotes[0].Text != "最新真实消息" {
		t.Fatalf("预算配置不可用时应保留真实原文，结果=%v，错误=%v", poster, err)
	}
	assertInboxSummaryMode(t, poster, "extractive", "model_unavailable")
}

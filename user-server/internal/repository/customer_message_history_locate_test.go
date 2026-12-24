package repository_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestCustomerMessageHistoryLocatesMessageOnlyInsideVerifiedConversation(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	database := testutil.NewTestDB(t, &model.MessageHub{})
	if database == nil {
		t.Fatal("test database unavailable")
	}
	ctx := tenant.WithTenantID(context.Background(), 91)
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	rows := []model.MessageHub{
		{TenantID: 91, GroupCode: "qq", AccountID: "account-a", ConversationID: "conv-a", MsgID: "origin", Direction: "inbound", MsgType: "text", SenderID: "member-a", Content: "来源原文", SentAt: occurred},
		{TenantID: 91, GroupCode: "qq", AccountID: "account-a", ConversationID: "conv-a", MsgID: "target-msg", Direction: "inbound", MsgType: "text", SenderID: "member-a", Content: "目标消息", SentAt: occurred.Add(time.Minute)},
		{TenantID: 91, GroupCode: "qq", AccountID: "account-a", ConversationID: "conv-other", MsgID: "other-conv", Direction: "inbound", MsgType: "text", SenderID: "member-a", Content: "其他会话", SentAt: occurred.Add(2 * time.Minute)},
		{TenantID: 91, GroupCode: "qq", AccountID: "account-b", ConversationID: "conv-a", MsgID: "other-account", Direction: "inbound", MsgType: "text", SenderID: "member-a", Content: "其他账号", SentAt: occurred.Add(3 * time.Minute)},
	}
	if err := database.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	otherTenant := model.MessageHub{TenantID: 92, GroupCode: "qq", AccountID: "account-a", ConversationID: "conv-a", MsgID: "other-tenant", Direction: "inbound", MsgType: "text", SenderID: "member-a", Content: "跨租户", SentAt: occurred.Add(4 * time.Minute)}
	if err := database.WithContext(tenant.WithTenantID(context.Background(), 92)).Create(&otherTenant).Error; err != nil {
		t.Fatal(err)
	}
	origin := rows[0]
	repositoryInstance := repository.NewMessageHubRepositoryWithDB(database)
	found, err := repositoryInstance.FindCustomerConversationMessage(ctx, &origin, fmt.Sprintf("hub:%d", rows[1].ID))
	if err != nil || found == nil || found.ID != rows[1].ID || found.Content != "目标消息" {
		t.Fatalf("numeric hub reference should locate target: %+v err=%v", found, err)
	}
	found, err = repositoryInstance.FindCustomerConversationMessage(ctx, &origin, "target-msg")
	if err != nil || found == nil || found.ID != rows[1].ID {
		t.Fatalf("external msg_id reference should locate target: %+v err=%v", found, err)
	}
	for _, reference := range []string{
		fmt.Sprintf("%d", rows[2].ID), fmt.Sprintf("%d", rows[3].ID), fmt.Sprintf("%d", otherTenant.ID), "missing",
	} {
		found, err = repositoryInstance.FindCustomerConversationMessage(ctx, &origin, reference)
		if err != nil || found != nil {
			t.Fatalf("foreign or missing reference must not locate: ref=%s found=%+v err=%v", reference, found, err)
		}
	}
	invalidOrigin := origin
	invalidOrigin.SenderID = ""
	if _, err := repositoryInstance.FindCustomerConversationMessage(ctx, &invalidOrigin, fmt.Sprintf("%d", rows[1].ID)); !errors.Is(err, repository.ErrMessageHubHistoryScope) {
		t.Fatalf("invalid origin must fail closed, got %v", err)
	}
}

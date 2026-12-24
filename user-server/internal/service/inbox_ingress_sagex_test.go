package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl(t *testing.T) {
	for _, platform := range []string{"qq", "personal_wx"} {
		t.Run(platform, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.AIAgent{})
			ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 501), edition.TypeCustom)
			channel := &model.Channel{TenantID: 501, Code: platform, Name: platform, Type: "dm", Enabled: true}
			if err := database.WithContext(ctx).Create(channel).Error; err != nil {
				t.Fatal(err)
			}
			account := &model.ChannelAccount{
				TenantID: 501, GroupCode: platform, Name: "ordinary-" + platform, Type: "dm",
				IdentifyCode: "sagex-control-" + platform, Status: 1,
				OwnerUserIDs: model.JSONStrings{}, DataScope: "{}",
			}
			if err := database.WithContext(ctx).Create(account).Error; err != nil {
				t.Fatal(err)
			}
			accountID := strconv.FormatUint(uint64(account.ID), 10)
			seedCanonicalReplyPolicy(t, database, 501, accountID, true, false)
			resolved, err := NewChannelResolver().ResolveByAccountRef(ctx, platform, accountID)
			if err != nil || resolved == nil || resolved.TenantID != 501 || resolved.AccountID != account.ID || resolved.GroupCode != normalizeServiceGroupCode(platform) {
				t.Fatalf("正对照必须解析到同一真实账号，不能靠未迁移兼容放行: resolved=%+v err=%v", resolved, err)
			}
			gate := NewAutoReplyServiceWithCtx(nil)
			scope := AccountMessageScope{Namespace: AccountNamespaceChannel, GroupCode: platform, AccountID: accountID}
			if !gate.Enabled(ctx, platform, accountID, scope) {
				t.Fatal("正对照必须为真实且启用自动回复的账号")
			}
			trigger := &fakeAITrigger{}
			svc := &InboxIngressService{aiTrigger: trigger, autoReplySvc: gate}
			event := &model.MessageEvent{
				EventID: "ordinary-before", GroupCode: platform, ConversationID: "sagex-control-conv",
				SenderID: "customer", SenderType: "customer", Content: "请介绍产品", Timestamp: time.Now(),
				Extra: map[string]any{"account_id": accountID, "account_namespace": AccountNamespaceChannel},
			}
			svc.triggerAIForEvent(ctx, event)
			if trigger.called != 1 || trigger.lastAccount != accountID || trigger.lastChannel != platform {
				t.Fatalf("普通事件必须触发 AI: %+v", trigger)
			}

			event.EventID = "sagex-notification"
			event.Extra = map[string]any{
				"account_id": accountID, "account_namespace": AccountNamespaceChannel, "sagex": true,
				"ctx.sagex": true, "ctx.source_package": "test.sagex.source",
			}
			svc.triggerAIForEvent(ctx, event)
			if trigger.called != 1 || trigger.lastEventID != "ordinary-before" {
				t.Fatalf("SageX 通知不得调用 AI，实际 %+v", trigger)
			}

			event.EventID = "ordinary-after"
			event.Extra = map[string]any{"account_id": accountID, "account_namespace": AccountNamespaceChannel}
			svc.triggerAIForEvent(ctx, event)
			if trigger.called != 2 || trigger.lastEventID != "ordinary-after" {
				t.Fatalf("SageX 抑制不得关闭该账号的普通消息触发: %+v", trigger)
			}
		})
	}
}

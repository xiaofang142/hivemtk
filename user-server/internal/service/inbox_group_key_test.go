package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestInboxGroupKeyPreservesIdentityAndScope(t *testing.T) {
	svc, database := newInboxService(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	seed := database.WithContext(tenant.WithSystemScope(context.Background()))
	identity := "0|com.tencent.mm|thread|A"
	otherIdentity := "0|com.tencent.mm|thread|B"
	type messageSeed struct {
		id, account, key, group, conversation, sender string
		tenantID                                      uint
	}
	rows := []messageSeed{
		{"group-a-first", "account-a", identity, "legacy-group-a", "shared-native-conversation", "member-a", 1},
		{"group-a-second", "account-a", identity, "legacy-group-a", "native-a-second", "member-b", 1},
		{"group-a-legacy", "account-a", "", "legacy-group-a", "legacy-native-a", "member-c", 1},
		{"group-b-shared-conversation", "account-a", otherIdentity, "legacy-group-a", "shared-native-conversation", "member-decoy", 1},
		{"group-b-same-name", "account-a", "other-group-key", "other-group", "other-native-conversation", "member-other", 1},
		{"other-account", "account-b", identity, "legacy-group-a", "shared-native-conversation", "member-cross-account", 1},
		{"other-tenant", "account-a", identity, "legacy-group-a", "shared-native-conversation", "member-cross-tenant", 2},
		{"other-platform", "account-a", identity, "legacy-group-a", "shared-native-conversation", "member-cross-platform", 1},
		{"unique-modern", "account-a", "unique|stable", "unique-legacy", "unique-modern-conversation", "member-unique-modern", 1},
		{"unique-legacy", "account-a", "", "unique-legacy", "unique-legacy-conversation", "member-unique-legacy", 1},
		{"unique-other-account", "account-b", "different|stable", "unique-legacy", "unique-modern-conversation", "member-unique-other-account", 1},
	}
	for index, row := range rows {
		platform := "wechat_official"
		if row.id == "other-platform" {
			platform = "qq"
		}
		message := model.MessageHub{TenantID: row.tenantID, GroupCode: platform, AccountID: row.account, MsgID: row.id, Direction: "inbound", MsgType: "text", SenderID: row.sender, SenderName: row.sender, Content: fmt.Sprintf("群消息🙂%s", row.id), ConversationKey: row.key, GroupID: row.group, ConversationID: row.conversation, IsGroup: true, SentAt: time.Now().Add(time.Duration(index) * time.Second), Extra: model.JSONMap{"group_name": "同名群🙂"}}
		if err := seed.Create(&message).Error; err != nil {
			t.Fatalf("创建群键消息失败：%v", err)
		}
	}
	for index, row := range []struct {
		conversation, assigned string
	}{
		{"shared-native-conversation", "agent-a"},
		{"native-a-second", "agent-a"},
		{"legacy-native-a", "agent-a"},
		{"other-native-conversation", "agent-b"},
		{"unique-modern-conversation", "agent-a"},
		{"unique-legacy-conversation", "agent-a"},
	} {
		conversation := model.InboxConversation{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", CustomerID: fmt.Sprintf("customer-%d", index), CustomerName: "同名群🙂", ConversationID: row.conversation, AssignedTo: row.assigned}
		if err := seed.Create(&conversation).Error; err != nil {
			t.Fatalf("创建群键会话失败：%v", err)
		}
	}
	query := InboxGroupThreadQuery{GroupCode: "wechat_official", AccountID: "account-a", GroupKey: "wechat_official|account-a|" + identity, GroupName: "同名群🙂", Page: 1, PageSize: 100}
	for _, scope := range []InboxScope{{Role: "admin"}, {Role: "customer_service", Username: "agent-a"}} {
		list, total, members, err := svc.GetGroupThread(ctx, query, scope)
		if err != nil || total != 2 || len(list) != 2 || len(members) != 2 {
			t.Fatalf("稳定群键未完整隔离：scope=%+v total=%d list=%d members=%d err=%v", scope, total, len(list), len(members), err)
		}
		var ids []string
		for _, message := range list {
			ids = append(ids, message["msg_id"].(string))
		}
		sort.Strings(ids)
		if expected := []string{"group-a-first", "group-a-second"}; !reflect.DeepEqual(ids, expected) {
			t.Fatalf("稳定群键混入同名群或其他作用域：got=%v want=%v", ids, expected)
		}
	}
	if _, _, _, err := svc.GetGroupThread(ctx, query, InboxScope{Role: "customer_service", Username: "agent-b"}); !errors.Is(err, ErrInboxForbidden) {
		t.Fatalf("同名群席位越权未拒绝：%v", err)
	}
	t.Run("same_native_conversation_keeps_distinct_strong_keys", func(t *testing.T) {
		other := query
		other.GroupKey = "wechat_official|account-a|" + otherIdentity
		list, total, members, err := svc.GetGroupThread(ctx, other, InboxScope{Role: "admin"})
		if err != nil || total != 1 || len(list) != 1 || list[0]["msg_id"] != "group-b-shared-conversation" || len(members) != 1 {
			t.Fatalf("强会话键被原生会话号或旧群号合并：total=%d list=%v members=%v err=%v", total, list, members, err)
		}
	})
	t.Run("ambiguous_legacy_group_remains_separate", func(t *testing.T) {
		legacy := query
		legacy.GroupKey = "wechat_official|account-a|legacy-group-a"
		list, total, members, err := svc.GetGroupThread(ctx, legacy, InboxScope{Role: "admin"})
		if err != nil || total != 1 || len(list) != 1 || list[0]["msg_id"] != "group-a-legacy" || len(members) != 1 {
			t.Fatalf("有歧义旧群未单独保留：total=%d list=%v members=%v err=%v", total, list, members, err)
		}
	})
	t.Run("unambiguous_legacy_group_joins_stable_key", func(t *testing.T) {
		unique := query
		unique.GroupKey = "wechat_official|account-a|unique|stable"
		list, total, members, err := svc.GetGroupThread(ctx, unique, InboxScope{Role: "customer_service", Username: "agent-a"})
		if err != nil || total != 2 || len(list) != 2 || len(members) != 2 {
			t.Fatalf("唯一映射旧群未归并：total=%d list=%v members=%v err=%v", total, list, members, err)
		}
	})
	t.Run("alias_platform_normalizes_before_group_key_check", func(t *testing.T) {
		aliasQuery := query
		aliasQuery.GroupCode = "微信公众号"
		list, total, members, err := svc.GetGroupThread(ctx, aliasQuery, InboxScope{Role: "admin"})
		if err != nil || total != 2 || len(list) != 2 || len(members) != 2 {
			t.Fatalf("别名平台群键校验失败：total=%d list=%d members=%d err=%v", total, len(list), len(members), err)
		}
	})
	t.Run("card_identity_matches_thread_identity", func(t *testing.T) {
		cards := []*model.InboxConversation{
			{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", ConversationID: "legacy-native-a"},
			{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", ConversationID: "unique-legacy-conversation"},
			{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", ConversationID: "unique-modern-conversation"},
			{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", ConversationID: "native-a-second"},
			{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", ConversationID: "shared-native-conversation"},
		}
		if err := svc.inboxRepo.AttachT10ConversationMeta(ctx, cards); err != nil {
			t.Fatalf("群卡身份投影失败：%v", err)
		}
		for index, expected := range []string{"wechat_official|account-a|legacy-group-a", "wechat_official|account-a|unique|stable", "wechat_official|account-a|unique|stable"} {
			if cards[index].GroupKey != expected {
				t.Fatalf("群卡与线程身份不一致：conversation=%s got=%s want=%s", cards[index].ConversationID, cards[index].GroupKey, expected)
			}
		}
	})
	t.Run("card_identity_does_not_depend_on_page", func(t *testing.T) {
		for _, page := range []struct {
			name          string
			conversations []string
			expected      string
		}{
			{"conflicting_key_on_another_page", []string{"legacy-native-a", "native-a-second"}, "wechat_official|account-a|legacy-group-a"},
			{"unique_key_on_another_page", []string{"unique-legacy-conversation"}, "wechat_official|account-a|unique|stable"},
		} {
			t.Run(page.name, func(t *testing.T) {
				cards := make([]*model.InboxConversation, 0, len(page.conversations))
				for _, conversationID := range page.conversations {
					cards = append(cards, &model.InboxConversation{TenantID: 1, GroupCode: "wechat_official", AccountID: "account-a", ConversationID: conversationID})
				}
				if err := svc.inboxRepo.AttachT10ConversationMeta(ctx, cards); err != nil {
					t.Fatalf("分页群卡身份投影失败：%v", err)
				}
				if cards[0].GroupKey != page.expected {
					t.Fatalf("分页改变群卡身份：got=%s want=%s", cards[0].GroupKey, page.expected)
				}
			})
		}
	})
	for _, key := range []string{"qq|account-a|" + identity, "wechat_official|account-b|" + identity, "wechat_official|account-a|", "wechat_official|account-a|   ", identity} {
		t.Run("reject_"+key, func(t *testing.T) {
			malformed := query
			malformed.GroupKey = key
			if _, _, _, err := svc.GetGroupThread(ctx, malformed, InboxScope{Role: "admin"}); !errors.Is(err, ErrInboxForbidden) {
				t.Fatalf("无效群键被显示名称兜底放行：key=%q err=%v", key, err)
			}
		})
	}
}

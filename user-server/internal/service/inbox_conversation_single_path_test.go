package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 源码守卫：inbox_conversations 只能由统一入口 UpsertFromMessage 写入。
//
// 背景：webhook 与 visitor 曾各自 `&model.InboxConversation{...}` 自建一份，
// 字段集比统一入口少 7 个 / 4 个（缺 SenderAvatar、LastMessageSeq、
// ConversationID、LastActivityAt 等），且绕过行锁 —— 并发时 unread/total
// 互相覆盖丢增量。线上实测 inbox_conversations.sender_avatar 全平台为 0。
//
// 统一入口在 repository/message_hub_inbox_conversation.go 内的 UpsertFromMessage，
// 它自带事务 + 行锁 + 完整字段集 + 等待首响/首响时间语义。
func TestSourceGuard_InboxConversationSingleWritePath(t *testing.T) {
	// service 层不得再出现 `&model.InboxConversation{` 字面量
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, rerr := os.ReadFile(f)
		if rerr != nil {
			t.Fatalf("读 %s 失败: %v", f, rerr)
		}
		if strings.Contains(string(src), "&model.InboxConversation{") {
			t.Errorf("%s 自建了 &model.InboxConversation{}：必须走 UpsertFromMessage，"+
				"否则字段不全且绕过行锁", f)
		}
	}
}

// 源码守卫：service 层写 inbox 必须调 UpsertFromMessage，不能退回
// CreateOrUpdateByChannel（那是无锁简化版，只适合一次性建行）。
func TestSourceGuard_NoLocklessInboxUpsert(t *testing.T) {
	for _, f := range []string{"webhook_inbox.go", "chat_visitor.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读 %s 失败: %v", f, err)
		}
		body := string(src)
		if !strings.Contains(body, "UpsertFromMessage(") {
			t.Errorf("%s 未走 UpsertFromMessage 统一入口", f)
		}
		if strings.Contains(body, "CreateOrUpdateByChannel(") {
			t.Errorf("%s 仍在用无锁的 CreateOrUpdateByChannel", f)
		}
	}
}

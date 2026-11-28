package main

import (
	"testing"
)

// TestInboxSeedConversationsReferenceSeededSessions 收件箱种子会话必须引用
// **真实已播种的客服会话**，否则打开会话时消息区永远为空。
//
// 2026-11-28 审计 AC-09/AC-10 实测：18 条 inbox_conversations 的 ConversationID
// 是独立的 seed-conv-N，账号是 seed-account-N；而 session_messages 的
// session_id 是 seed-sess-XXXX、message_hub 的 account_id 是 seed-*-acc-01。
// 两侧键对不上 ⇒ 列表有"最近消息预览/total_count"，点开却一条消息都没有。
// 本用例在生成阶段钉住"会话必须指向已播种的会话 ID"这条数据契约。
func TestInboxSeedConversationsReferenceSeededSessions(t *testing.T) {
	ctx := &SeedContext{
		CustomerIDs: []string{"cust-1", "cust-2", "cust-3"},
		SessionIDs: []string{
			"seed-sess-0001", "seed-sess-0002", "seed-sess-0003",
			"seed-sess-0004", "seed-sess-0005",
		},
		CSUserIDs: []uint{2, 3},
	}
	seed := &reachSeeder{}
	convs := seed.buildInboxConversations(ctx)
	if len(convs) == 0 {
		t.Fatal("收件箱种子会话为空，前置不成立")
	}

	known := make(map[string]bool, len(ctx.SessionIDs))
	for _, id := range ctx.SessionIDs {
		known[id] = true
	}
	for i, c := range convs {
		if !known[c.ConversationID] {
			t.Errorf("第 %d 条收件箱会话 ConversationID=%q 不在已播种客服会话中；"+
				"打开该会话时 /messages 会永远返回空（AC-09/AC-10）", i+1, c.ConversationID)
		}
		// LastMessageID 指向 message_hub 的行号，但正文并不保证同属该会话；
		// 种子阶段没有真实 hub 关联时应保持 0，避免制造悬空指针。
		if c.LastMessageID != 0 {
			t.Errorf("第 %d 条收件箱会话 LastMessageID=%d，种子数据没有对应 hub 行时应为 0", i+1, c.LastMessageID)
		}
	}
}

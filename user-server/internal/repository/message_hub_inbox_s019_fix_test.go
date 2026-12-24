// message_hub_inbox_s019_fix_test.go S019 三条 P1 的回归腿：
//   - CreateWithInboxTx 的去重键必须落到 (platform, msg_id, conversation_id, direction)，
//     不能因为另一会话共用同一个平台消息号就静默丢弃消息；
//   - UpsertFromMessageTx 的读-改-写必须持行锁，并发消息不许丢 unread/total 增量、
//     乱序消息不许把尾部指回更早那条；
//   - 预览/撤回原因的截断必须按 rune 边界，CJK 文本入库后仍是合法 UTF-8。
package repository

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestS019CreateWithInboxTx_DedupScopedToConversation(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM inbox_conversations").Error; err != nil {
		t.Fatal(err)
	}
	repo := &MessageHubRepository{db: db}
	inboxRepo := &InboxConversationRepository{db: db}
	ctx := context.Background()

	now := time.Now().Truncate(time.Millisecond)
	newInbound := func(convID, customerID, preview string) (*model.MessageHub, UpsertFromMessageInput) {
		hub := newHub("telegram", "acc_s019", "42", "inbound", "text", preview, "pending")
		hub.ConversationID = convID
		return hub, UpsertFromMessageInput{
			GroupCode:          "telegram",
			AccountID:          "acc_s019",
			CustomerID:         customerID,
			ConversationID:     convID,
			LastMessagePreview: preview,
			LastMessageAt:      now,
			LastMessageFrom:    "customer",
		}
	}

	// 同一平台消息号 42，两个会话（TG 的 message_id 按聊天独立计数）。
	hubA, inA := newInbound("tg_chat_A", "cust_A", "chat-A")
	if err := repo.CreateWithInboxTx(ctx, hubA, inboxRepo, inA); err != nil {
		t.Fatalf("会话 A 首条写入失败: %v", err)
	}
	hubB, inB := newInbound("tg_chat_B", "cust_B", "chat-B")
	if err := repo.CreateWithInboxTx(ctx, hubB, inboxRepo, inB); err != nil {
		t.Fatalf("会话 B 同 msg_id 写入失败（去重键少了 conversation_id）: %v", err)
	}

	var hubCount int64
	if err := db.Model(&model.MessageHub{}).
		Where("group_code = ? AND msg_id = ?", "telegram", "42").Count(&hubCount).Error; err != nil {
		t.Fatal(err)
	}
	if hubCount != 2 {
		t.Fatalf("两个会话共用 msg_id=42 应各落一行，实际 %d 行", hubCount)
	}

	// 第二条也必须触发会话 upsert（旧实现直接 return nil，会话 B 的预览/未读不刷新）。
	var convB model.InboxConversation
	if err := db.Where("group_code = ? AND account_id = ? AND customer_id = ?",
		"telegram", "acc_s019", "cust_B").First(&convB).Error; err != nil {
		t.Fatalf("会话 B 未建（UpsertFromMessageTx 被跳过）: %v", err)
	}
	if convB.TotalCount != 1 || convB.UnreadCount != 1 {
		t.Errorf("会话 B 计数 = total %d / unread %d，期望 1/1", convB.TotalCount, convB.UnreadCount)
	}
	if convB.LastMessagePreview != "chat-B" {
		t.Errorf("会话 B 预览 = %q，期望 chat-B", convB.LastMessagePreview)
	}

	// 同一会话同方向的同 msg_id 仍按幂等处理。
	hubA2, inA2 := newInbound("tg_chat_A", "cust_A", "chat-A-dup")
	if err := repo.CreateWithInboxTx(ctx, hubA2, inboxRepo, inA2); err != nil {
		t.Fatalf("同会话重复消息应幂等返回 nil: %v", err)
	}
	var after int64
	if err := db.Model(&model.MessageHub{}).
		Where("group_code = ? AND msg_id = ?", "telegram", "42").Count(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after != 2 {
		t.Errorf("同会话重复后消息行数 = %d，期望仍为 2", after)
	}
}

// TestS019UpsertFromMessageTx_ConcurrentIncrements 用两笔手工事务把
// 「后写者读到前写者提交前的旧行」这个交错**确定地**摆出来：
//   - tx1 先完成 Upsert（持有行锁、未提交）；
//   - tx2 在另一连接上跑同一 Upsert：有 FOR UPDATE 时它卡在 SELECT 上，
//     tx1 提交后重读新版本，计数正确；无 FOR UPDATE 时它读到旧行、把
//     stale 的 total/unread 字面量写回去（丢一次增量）。
func TestS019UpsertFromMessageTx_ConcurrentIncrements(t *testing.T) {
	db := testutil.NewTestDB(t, &model.InboxConversation{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	if err := db.Exec("DELETE FROM inbox_conversations").Error; err != nil {
		t.Fatal(err)
	}
	repo := &InboxConversationRepository{db: db}
	ctx := context.Background()

	base := time.Now().Add(-time.Minute).Truncate(time.Millisecond)
	in := func(id uint, preview string, at time.Time) UpsertFromMessageInput {
		return UpsertFromMessageInput{
			GroupCode:          "s019",
			AccountID:          "acc",
			CustomerID:         "cust",
			ConversationID:     "conv_s019",
			LastMessageID:      id,
			LastMessagePreview: preview,
			LastMessageAt:      at,
			LastMessageFrom:    "customer",
		}
	}
	if err := repo.UpsertFromMessage(ctx, in(1, "m1", base)); err != nil {
		t.Fatalf("种子消息失败: %v", err)
	}

	tx1 := db.Begin()
	if tx1.Error != nil {
		t.Fatalf("开启 tx1 失败: %v", tx1.Error)
	}
	if err := repo.UpsertFromMessageTx(ctx, tx1, in(2, "m2", base.Add(time.Second))); err != nil {
		_ = tx1.Rollback()
		t.Fatalf("tx1 写入失败: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		tx2 := db.Begin()
		if tx2.Error != nil {
			done <- tx2.Error
			return
		}
		if err := repo.UpsertFromMessageTx(ctx, tx2, in(3, "m3", base.Add(2*time.Second))); err != nil {
			_ = tx2.Rollback()
			done <- err
			return
		}
		done <- tx2.Commit().Error
	}()

	// 给 tx2 到达 SELECT ... FOR UPDATE（或 UPDATE 行锁）的时间；200ms 只影响
	// 失败信息里的等待，不改变断言。
	time.Sleep(200 * time.Millisecond)
	if err := tx1.Commit().Error; err != nil {
		t.Fatalf("tx1 提交失败: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("tx2 失败: %v", err)
	}

	var conv model.InboxConversation
	if err := db.Where("group_code = ? AND account_id = ? AND customer_id = ?",
		"custom", "acc", "cust").First(&conv).Error; err != nil {
		t.Fatal(err)
	}
	if conv.TotalCount != 3 {
		t.Errorf("total_count = %d，期望 3（并发写入丢了增量）", conv.TotalCount)
	}
	if conv.UnreadCount != 3 {
		t.Errorf("unread_count = %d，期望 3（并发写入丢了增量）", conv.UnreadCount)
	}
	if conv.LastMessageID != 3 || conv.LastMessagePreview != "m3" {
		t.Errorf("尾部 = id %d / %q，期望 3 / m3", conv.LastMessageID, conv.LastMessagePreview)
	}
	if conv.LastMessageAt == nil || !conv.LastMessageAt.Equal(base.Add(2*time.Second)) {
		t.Errorf("last_message_at = %v，期望 %v", conv.LastMessageAt, base.Add(2*time.Second))
	}
}

// TestS019UpsertFromMessageTx_TailDoesNotRegress 乱序/补录的旧消息照常计数，
// 但 last_message_id/preview/at 必须停在更新的那条上。
func TestS019UpsertFromMessageTx_TailDoesNotRegress(t *testing.T) {
	db := testutil.NewTestDB(t, &model.InboxConversation{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	if err := db.Exec("DELETE FROM inbox_conversations").Error; err != nil {
		t.Fatal(err)
	}
	repo := &InboxConversationRepository{db: db}
	ctx := context.Background()

	base := time.Now().Truncate(time.Millisecond)
	in := func(id uint, preview string, at time.Time) UpsertFromMessageInput {
		return UpsertFromMessageInput{
			GroupCode:          "s019",
			AccountID:          "acc",
			CustomerID:         "cust",
			ConversationID:     "conv_s019",
			LastMessageID:      id,
			LastMessagePreview: preview,
			LastMessageAt:      at,
			LastMessageFrom:    "customer",
		}
	}
	if err := repo.UpsertFromMessage(ctx, in(10, "newer", base)); err != nil {
		t.Fatal(err)
	}
	// 补录一条更早的消息：计数 +1，尾部不许回退。
	if err := repo.UpsertFromMessage(ctx, in(9, "older", base.Add(-time.Minute))); err != nil {
		t.Fatalf("补录旧消息失败: %v", err)
	}

	var conv model.InboxConversation
	if err := db.First(&conv).Error; err != nil {
		t.Fatal(err)
	}
	if conv.TotalCount != 2 || conv.UnreadCount != 2 {
		t.Errorf("计数 = total %d / unread %d，期望 2/2", conv.TotalCount, conv.UnreadCount)
	}
	if conv.LastMessageID != 10 || conv.LastMessagePreview != "newer" {
		t.Errorf("尾部 = id %d / %q，期望 10 / newer（旧消息覆盖了新尾部）", conv.LastMessageID, conv.LastMessagePreview)
	}
	if conv.LastMessageAt == nil || !conv.LastMessageAt.Equal(base) {
		t.Errorf("last_message_at = %v，期望 %v（尾部时间回退）", conv.LastMessageAt, base)
	}

	// 更新的消息仍应推进尾部。
	if err := repo.UpsertFromMessage(ctx, in(11, "newest", base.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&conv).Error; err != nil {
		t.Fatal(err)
	}
	if conv.LastMessageID != 11 || conv.LastMessagePreview != "newest" {
		t.Errorf("新消息未推进尾部: id %d / %q", conv.LastMessageID, conv.LastMessagePreview)
	}
}

func TestS019TruncateUTF8Safe_RuneBoundary(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		limit  int
		maxLen int
	}{
		{"CJK 500字节内", strings.Repeat("中", 300), 500, 500},
		{"CJK 500字节外", strings.Repeat("中", 400), 500, 500},
		{"CJK 200字节", strings.Repeat("中", 100), 200, 200},
		{"ASCII 不变", strings.Repeat("a", 100), 200, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := truncateUTF8Safe(tc.in, tc.limit)
			if !utf8.ValidString(got) {
				t.Fatalf("截断结果不是合法 UTF-8: %q", got)
			}
			if len(got) > tc.maxLen {
				t.Errorf("截断后字节数 = %d，超过上限 %d", len(got), tc.maxLen)
			}
			if !strings.HasPrefix(tc.in, got) {
				t.Errorf("截断结果不是原串前缀")
			}
		})
	}

	// 非法字节由 sanitizeUTF8 兜底：绝不把非法序列交给 PostgreSQL。
	if got := truncateUTF8Safe(string([]byte{0xe4, 0xb8}), 500); !utf8.ValidString(got) {
		t.Errorf("非法输入截断后仍非法: %q", got)
	}
	if got := truncateUTF8Safe("abc", 0); got != "" {
		t.Errorf("limit<=0 应返回空串，实际 %q", got)
	}
}

// TestS019UpdateLastMessage_CJKPreviewStaysValid 端到端钉住预览截断：
// varchar(500) 列 + 300 个中文字符（900 字节）必须成功写入，且是合法的短预览。
func TestS019UpdateLastMessage_CJKPreviewStaysValid(t *testing.T) {
	db := testutil.NewTestDB(t, &model.InboxConversation{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	if err := db.Exec("DELETE FROM inbox_conversations").Error; err != nil {
		t.Fatal(err)
	}
	repo := &InboxConversationRepository{db: db}
	ctx := context.Background()
	conv := &model.InboxConversation{
		GroupCode: "s019", AccountID: "acc", CustomerID: "cust", Status: "open",
	}
	if err := db.Create(conv).Error; err != nil {
		t.Fatal(err)
	}

	SetPreviewMaxLenProvider(func() int { return 32 })
	t.Cleanup(func() { SetPreviewMaxLenProvider(func() int { return defaultPreviewMaxLen }) })

	if err := repo.UpdateLastMessage(ctx, conv.ID, strings.Repeat("中", 300), time.Now(), 1); err != nil {
		t.Fatalf("CJK 预览写入失败（字节切片切断了 rune）: %v", err)
	}
	var got model.InboxConversation
	if err := db.First(&got, conv.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(got.LastMessagePreview) {
		t.Fatalf("库里的预览不是合法 UTF-8: %q", got.LastMessagePreview)
	}
	if len(got.LastMessagePreview) > 32 {
		t.Errorf("预览字节数 = %d，超过 32", len(got.LastMessagePreview))
	}
	if got.LastMessagePreview != strings.Repeat("中", 10) {
		t.Errorf("预览 = %q，期望 10 个「中」（32 字节回退到 30 字节边界）", got.LastMessagePreview)
	}
}

// TestS019RecallReason_CJKStaysValid varchar(200) 的撤回原因同样按 rune 截断。
func TestS019RecallReason_CJKStaysValid(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	if db == nil {
		t.Fatal("测试库不可达")
	}
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatal(err)
	}
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()
	row := newHub("s019", "acc", "m_recall_cjk", "outbound", "text", "x", "delivered")
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkRecallFailed(ctx, row.ID, strings.Repeat("平台拒绝", 60)); err != nil {
		t.Fatalf("CJK 撤回原因写入失败: %v", err)
	}
	var got model.MessageHub
	if err := db.First(&got, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(got.RecallError) {
		t.Fatalf("recall_error 不是合法 UTF-8: %q", got.RecallError)
	}
	if len(got.RecallError) > 200 {
		t.Errorf("recall_error 字节数 = %d，超过 200", len(got.RecallError))
	}
}

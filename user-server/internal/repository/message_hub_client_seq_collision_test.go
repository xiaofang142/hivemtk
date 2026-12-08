package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

// SageX 客户端计数器重置后会从低位重新分配 client_seq，撞上服务端该会话
// 已有的历史序号。uk_mh_client_seq 让这种碰撞直接 23505，消息被丢弃
// （实测 6 小时丢 145 条）。这里锁定「碰撞时顺延而不是丢消息」。
func TestMessageHubRepository_ClientSeqCollisionShiftsInsteadOfDropping(t *testing.T) {
	db := setupHubFullTestDB(t)
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()
	conv := "conv-seq-collision"
	base := time.Now().Add(-time.Hour)

	occupied := seqTestHub("msg-occupied", conv, base, 365)
	if err := repo.Create(ctx, occupied); err != nil {
		t.Fatalf("预置已占序号的消息失败: %v", err)
	}

	incoming := seqTestHub("msg-collide", conv, base.Add(10*time.Minute), 365)
	incoming.Content = "我一般不去抖音直播"

	if err := repo.Create(ctx, incoming); err != nil {
		t.Fatalf("序号碰撞必须顺延落库，不能丢消息: %v", err)
	}

	var stored model.MessageHub
	if err := db.WithContext(ctx).Where("msg_id = ?", "msg-collide").First(&stored).Error; err != nil {
		t.Fatalf("碰撞的那条消息没有落库: %v", err)
	}
	if stored.ClientSeq == nil || *stored.ClientSeq == 365 {
		t.Fatalf("落库后序号应顺延到空位，实际 %v", stored.ClientSeq)
	}

	var occupiedSeq int64
	if err := db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("msg_id = ?", "msg-occupied").Select("client_seq").Scan(&occupiedSeq).Error; err != nil {
		t.Fatalf("读取原占用者失败: %v", err)
	}
	if occupiedSeq != 365 {
		t.Fatalf("先落库消息的序号不应被改动，实际 %d", occupiedSeq)
	}
}

// 顺延也不能打乱同一会话里两条消息的顺序：时间晚的仍排在后面。
func TestMessageHubRepository_ClientSeqShiftKeepsOccurredAtOrder(t *testing.T) {
	db := setupHubFullTestDB(t)
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()
	conv := "conv-seq-order"
	earlier := time.Now().Add(-2 * time.Hour)
	later := earlier.Add(30 * time.Minute)

	if err := repo.Create(ctx, seqTestHub("msg-earlier", conv, earlier, 100)); err != nil {
		t.Fatalf("预置失败: %v", err)
	}
	if err := repo.Create(ctx, seqTestHub("msg-later", conv, later, 100)); err != nil {
		t.Fatalf("碰撞顺延失败: %v", err)
	}

	var rows []model.MessageHub
	if err := db.WithContext(ctx).Where("conversation_id = ?", conv).
		Order("COALESCE(occurred_at, sent_at) DESC").Find(&rows).Error; err != nil {
		t.Fatalf("读取会话消息失败: %v", err)
	}
	if len(rows) != 2 || rows[0].MsgID != "msg-later" {
		t.Fatalf("顺延后仍应以发生时刻排序，最新应是 msg-later，实际 %+v", rows)
	}
}

// 无 client_seq 的消息（webhook / bridge 等）不参与顺延，行为必须不变。
func TestMessageHubRepository_ClientSeqShiftLeavesSeqlessMessages(t *testing.T) {
	db := setupHubFullTestDB(t)
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()
	conv := "conv-seq-none"
	at := time.Now()

	for i, msgID := range []string{"msg-noseq-a", "msg-noseq-b"} {
		hub := seqTestHub(msgID, conv, at.Add(time.Duration(i)*time.Minute), 0)
		hub.ClientSeq = nil
		if err := repo.Create(ctx, hub); err != nil {
			t.Fatalf("无序号消息落库失败: %v", err)
		}
	}

	var count int64
	if err := db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("conversation_id = ? AND client_seq IS NULL", conv).Count(&count).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if count != 2 {
		t.Fatalf("无序号消息不应被赋序号，实际 client_seq IS NULL 的有 %d 条", count)
	}
}

// 不同会话可以有相同的 client_seq：唯一索引按会话隔离，不能跨会话误判。
func TestMessageHubRepository_ClientSeqIndependentPerConversation(t *testing.T) {
	db := setupHubFullTestDB(t)
	repo := &MessageHubRepository{db: db}
	ctx := context.Background()
	at := time.Now()

	if err := repo.Create(ctx, seqTestHub("msg-conv-a", "conv-seq-a", at, 7)); err != nil {
		t.Fatalf("会话 A 落库失败: %v", err)
	}
	if err := repo.Create(ctx, seqTestHub("msg-conv-b", "conv-seq-b", at, 7)); err != nil {
		t.Fatalf("会话 B 同序号应可落库: %v", err)
	}

	var stored model.MessageHub
	if err := db.WithContext(ctx).Where("msg_id = ?", "msg-conv-b").First(&stored).Error; err != nil {
		t.Fatalf("读取会话 B 失败: %v", err)
	}
	if stored.ClientSeq == nil || *stored.ClientSeq != 7 {
		t.Fatalf("不同会话的同序号不应被顺延，实际 %v", stored.ClientSeq)
	}
}

func seqTestHub(msgID, conversationID string, sentAt time.Time, seq int64) *model.MessageHub {
	occurred := sentAt
	hub := &model.MessageHub{
		Platform:        "qq",
		AccountID:       "acc_seq_collision",
		MsgID:           msgID,
		ConversationID:  conversationID,
		ConversationKey: conversationID,
		Direction:       "inbound",
		Status:          "received",
		MsgType:         "text",
		Content:         "seq-probe-" + msgID,
		SenderID:        "sender-seq",
		SenderName:      "seq-sender",
		SentAt:          sentAt,
		OccurredAt:      &occurred,
	}
	if seq != 0 {
		hub.ClientSeq = &seq
	}
	return hub
}

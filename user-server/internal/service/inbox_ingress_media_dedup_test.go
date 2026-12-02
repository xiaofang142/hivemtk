package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestIngress_TwoDistinctImagesWithinWindowBothPersisted(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	memory := cache.NewMemoryCache()
	t.Cleanup(func() { memory.Close() })
	svc.cache = memory
	tr := &fakeAITrigger{}
	svc.SetAITrigger(tr)
	ctx := context.Background()

	nonce := fmt.Sprintf("f1img-%d", time.Now().UnixNano())
	conv := "conv-f1-img"
	makeImg := func(eventID, url string) *model.MessageEvent {
		return &model.MessageEvent{
			Channel:        model.ChannelXHS,
			SenderID:       "customer-" + nonce,
			SenderType:     "customer",
			Content:        "[图片]",
			EventID:        eventID,
			ConversationID: conv,
			MsgType:        model.MsgTypeImage,
			MediaURL:       url,
			Timestamp:      time.Now(),
			Extra:          map[string]interface{}{"account_id": "acct-" + nonce},
		}
	}

	first, err := svc.HandleIngressMessage(ctx, makeImg("mh:aaaa0001", "https://f/img-a.png"))
	if err != nil {
		t.Fatalf("首张图 HandleIngressMessage: %v", err)
	}
	if !first.Accepted || first.QueuedForAI {
		t.Fatalf("首张图应接收落库且不触发 AI: %+v", first)
	}

	second, err := svc.HandleIngressMessage(ctx, makeImg("mh:bbbb0002", "https://f/img-b.png"))
	if err != nil {
		t.Fatalf("次张图 HandleIngressMessage: %v", err)
	}
	if strings.Contains(second.Reason, "duplicate(channel+sender+content)") {
		t.Fatalf("两张不同图不得共用内容窗口键（F1 修复点），reason=%q", second.Reason)
	}
	if !second.Accepted || second.QueuedForAI {
		t.Fatalf("次张图应接收落库且不触发 AI: %+v", second)
	}
	var stored []model.MessageHub
	if err := db.Where("msg_id IN ?", []string{"mh:aaaa0001", "mh:bbbb0002"}).Order("msg_id").Find(&stored).Error; err != nil {
		t.Fatalf("读取图片落库记录失败: %v", err)
	}
	if len(stored) != 2 || stored[0].MediaURL != "https://f/img-a.png" || stored[1].MediaURL != "https://f/img-b.png" {
		t.Fatalf("两张不同图片必须分别保留媒体地址: %+v", stored)
	}

	dup, err := svc.HandleIngressMessage(ctx, makeImg("mh:cccc0003", "https://f/img-a.png"))
	if err != nil {
		t.Fatalf("同图重报 HandleIngressMessage: %v", err)
	}
	if !dup.Accepted || dup.QueuedForAI || !strings.Contains(dup.Reason, "dup=true") {
		t.Fatalf("同图（同 media_url）窗口内重报必须判重不触发 AI: %+v", dup)
	}
	if tr.called != 0 {
		t.Fatalf("媒体消息不得调用 AI，实际 %d 次", tr.called)
	}
}

package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestAppendMediaContextToContent_VoiceAliasUnnormalized(t *testing.T) {
	got := AppendMediaContextToContent("[语音]", "voice", "https://f/a.mp3")
	want := "[语音]\n[语音] https://f/a.mp3"
	if got != want {
		t.Fatalf("voice 别名必须映射 [语音]: got %q want %q", got, want)
	}
	if AppendMediaContextToContent("[语音]", "audio", "https://f/a.mp3") != got {
		t.Fatal("voice 与 audio 的上下文词必须一致（避免主/补触发路径标签分叉）")
	}
}

func TestAppendMediaContextToContent_EmptyContentNoLeadingNewline(t *testing.T) {
	got := AppendMediaContextToContent("", "image", "https://f/a.png")
	if got != "[图片] https://f/a.png" {
		t.Fatalf("空正文不得产出前导换行: %q", got)
	}
	if got == "" {
		t.Fatal("空正文纯媒体必须有上下文（否则 orchestrator 空判拦截）")
	}
}

func (f *replyIngressFixture) persistImageWithoutReply(t *testing.T, image *model.MessageEvent) {
	t.Helper()
	image.MsgType = model.MsgTypeImage
	result, err := f.svc.HandleIngressMessage(f.ctx, image)
	if err != nil || result == nil || !result.Accepted || result.Duplicate || result.QueuedForAI || f.trigger.called != 0 {
		t.Fatalf("图片入站时应仅落库，实际 %+v，触发 %d 次，错误 %v", result, f.trigger.called, err)
	}
	last, err := f.svc.hubRepo.GetLastInboundInScope(f.ctx, image.GroupCode, resolveAccountID(image), image.ConversationID)
	if err != nil || last == nil || last.MsgID != image.EventID || last.MsgType != model.MsgTypeImage || last.MediaURL != image.MediaURL ||
		last.IsGroup != image.IsGroup || last.GroupID != image.GroupID {
		t.Fatalf("最后一条入站应为图片 %s，实际 %+v，错误 %v", image.EventID, last, err)
	}
	var receipts int64
	if err := f.database.WithContext(f.ctx).Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND hub_id = ?", last.TenantID, last.ID).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("图片 %s 不应计入回复批次，实际 %d 条收据，错误 %v", image.EventID, receipts, err)
	}
}

func TestRecheck_MediaMessageCarriesURL(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc1", &model.ChannelRouteRule{})
	now := time.Now()
	question := f.inbound("in-media-question", "conv-recheck-media", "能帮我看看这张图吗？", now.Add(-2*time.Second))
	f.registerInbound(t, question)
	image := f.inbound("in-media-1", question.ConversationID, "[图片]", now.Add(-time.Second))
	image.MediaURL = "https://cdn.example.com/recheck.png"
	image.PeerName = image.SenderName
	f.persistImageWithoutReply(t, image)
	f.requirePendingReceipt(t, question)
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, image.ConversationID, "")

	tr := f.trigger
	if tr.called != 1 {
		t.Fatalf("媒体消息在窗口内应补触发 AI 1 次，实际 %d 次", tr.called)
	}
	f.requireClaim(t, question.EventID)
	wantSuffix := "\n[图片] https://cdn.example.com/recheck.png"
	if !hasSuffix(tr.lastContent, wantSuffix) {
		t.Fatalf("补触发 AI content 应携带媒体 URL（FR5.3），want 后缀 %q，实际 %q",
			wantSuffix, tr.lastContent)
	}
}

func hasSuffix(s, suf string) bool {
	return len(s) >= len(suf) && s[len(s)-len(suf):] == suf
}

func TestInboundVoiceMessagePersistsWithoutAI(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "douyin", "acc1", &model.ChannelRouteRule{})
	tr := f.trigger

	voiceEv := &model.MessageEvent{
		EventID:        "mt-voice-1",
		GroupCode:      "douyin",
		ConversationID: "conv-voice",
		SenderID:       "cust-voice",
		SenderType:     "customer",
		MsgType:        "voice",
		Content:        "[语音]",
		MediaURL:       "https://cdn.example.com/v.amr",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	result, err := f.svc.HandleIngressMessage(f.ctx, voiceEv)
	if err != nil || result == nil || !result.Accepted || result.QueuedForAI {
		t.Fatalf("语音应接收落库且不触发 AI: result=%+v error=%v", result, err)
	}
	if tr.called != 0 {
		t.Fatalf("语音消息不得触发 AI，实际 %d 次", tr.called)
	}
	var stored model.MessageHub
	if err := f.database.WithContext(f.ctx).Where("msg_id = ?", voiceEv.EventID).First(&stored).Error; err != nil || stored.MediaURL != voiceEv.MediaURL || stored.MsgType != "audio" {
		t.Fatalf("语音必须以 audio 类型保留媒体地址: stored=%+v error=%v", stored, err)
	}
}

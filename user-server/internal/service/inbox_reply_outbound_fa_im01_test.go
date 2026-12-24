package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type faIM01Dispatch struct {
	calls   int
	channel WebhookChannel
	account string
	eventID string
	content string
	sent    bool
	platMsg string
	err     error
}

func (f *faIM01Dispatch) fn(ctx context.Context, ch WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (bool, string, error) {
	f.calls++
	f.channel, f.account, f.eventID, f.content = ch, accountID, eventID, content
	return f.sent, f.platMsg, f.err
}

type faIM01Local struct {
	calls   int
	session string
	content string
	err     error
}

func (f *faIM01Local) fn(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error) {
	f.calls++
	f.session, f.content = sessionID, content
	if f.err != nil {
		return nil, f.err
	}
	return &model.SessionMessage{SessionID: sessionID, Content: content, SenderType: "agent"}, nil
}

func newFAIM01Svc(d *faIM01Dispatch, l *faIM01Local) *InboxReplyOutboundService {
	return &InboxReplyOutboundService{dispatch: d.fn, localSend: l.fn}
}

func faIM01Req(platform string) *InboxReplyRequest {
	return &InboxReplyRequest{
		GroupCode:  platform,
		AccountID:  "acc-1",
		SessionID:  "sess-1",
		Content:    "您好",
		AgentID:    42,
		SenderName: "坐席甲",
	}
}

func TestFAIM01_WebLocalPath(t *testing.T) {
	d := &faIM01Dispatch{}
	l := &faIM01Local{}
	svc := newFAIM01Svc(d, l)
	del, msg, err := svc.Reply(tenant.WithTenantID(context.Background(), 71), faIM01Req(model.PlatformWeb))
	if err != nil || del.Status != InboxReplyLocal {
		t.Fatalf("web 无送达证据时应仅记录本地保存: %+v %v", del, err)
	}
	if l.calls != 1 || d.calls != 0 || msg == nil {
		t.Fatalf("web 应只本地落库一次, dispatch=0: local=%d dispatch=%d msg=%v", l.calls, d.calls, msg)
	}
}

func TestFAIM01_ExternalDeliveredWithReceipt(t *testing.T) {
	d := &faIM01Dispatch{sent: true, platMsg: "pm-123"}
	l := &faIM01Local{}
	svc := newFAIM01Svc(d, l)
	request := customerSessionBridgeReplyRequest()
	del, _, err := svc.Reply(tenant.WithTenantID(context.Background(), 71), request)
	if err != nil || del.Status != InboxReplyDelivered || del.PlatformMsgID != "pm-123" {
		t.Fatalf("外部应送达: %+v %v", del, err)
	}
	if d.calls != 1 || l.calls != 1 || d.channel != WebhookChannel(normalizeServiceGroupCode(string(ChannelDouyin))) || d.account != request.AccountID || d.content != request.Content {
		t.Fatalf("发送器应收到一次: %+v local=%d", d, l.calls)
	}
	if len(d.eventID) < len("human_reply:") || d.eventID[:len("human_reply:")] != "human_reply:" {
		t.Fatalf("事件ID 应为人工回复唯一键: %s", d.eventID)
	}
}

func TestFAIM01_AcceptedWithoutReceipt(t *testing.T) {
	for _, testCase := range []struct{ bridge, requestGroup, wantStatus string }{
		{"douyin", "douyin", InboxReplyQueued},
		{"douyin", "telegram", InboxReplyPlatformConfirmed},
	} {
		t.Run(testCase.wantStatus, func(t *testing.T) {
			setupBridgeOutboxForTest(t, testCase.bridge)
			dispatch := &faIM01Dispatch{sent: true}
			local := &faIM01Local{}
			request := customerSessionBridgeReplyRequest()
			request.GroupCode, request.Hub.GroupCode = testCase.requestGroup, testCase.requestGroup
			delivery, message, err := newFAIM01Svc(dispatch, local).Reply(tenant.WithTenantID(context.Background(), 71), request)
			if err != nil || message == nil || delivery.Status != testCase.wantStatus || delivery.PlatformMsgID != "" || dispatch.calls != 1 || local.calls != 1 {
				t.Fatalf("无回执受理状态错误 delivery=%+v local=%d dispatch=%d err=%v", delivery, local.calls, dispatch.calls, err)
			}
		})
	}
}

func TestFAIM01_NoRoute(t *testing.T) {
	d := &faIM01Dispatch{}
	l := &faIM01Local{}
	svc := newFAIM01Svc(d, l)
	del, message, err := svc.Reply(tenant.WithTenantID(context.Background(), 71), faIM01Req("unknown_platform"))
	if err != nil || del.Status != InboxReplyNoRoute {
		t.Fatalf("无路由应明确返回: %+v %v", del, err)
	}
	if d.calls != 0 || l.calls != 0 || message != nil {
		t.Fatalf("无路由不应派发外部: dispatch=%d local=%d", d.calls, l.calls)
	}
}

func TestFAIM01_OfflineDispatchFailure(t *testing.T) {
	for _, testCase := range []struct {
		dispatchError error
		wantStatus    string
	}{
		{&ChannelError{Category: CategoryNetwork, Raw: "platform offline"}, InboxReplyFailed},
		{errors.New("platform offline"), InboxReplyUnknown},
	} {
		t.Run(testCase.wantStatus, func(t *testing.T) {
			dispatch := &faIM01Dispatch{err: testCase.dispatchError}
			local := &faIM01Local{}
			delivery, message, err := newFAIM01Svc(dispatch, local).Reply(tenant.WithTenantID(context.Background(), 71), customerSessionBridgeReplyRequest())
			if err != nil || message == nil || delivery.Status != testCase.wantStatus || delivery.Error == "" || local.calls != 1 || dispatch.calls != 1 {
				t.Fatalf("离线状态错误 delivery=%+v local=%d dispatch=%d err=%v", delivery, local.calls, dispatch.calls, err)
			}
		})
	}
}

func TestFAIM01_RejectedIsFailed(t *testing.T) {
	d := &faIM01Dispatch{sent: false}
	local := &faIM01Local{}
	svc := newFAIM01Svc(d, local)
	del, message, err := svc.Reply(tenant.WithTenantID(context.Background(), 71), customerSessionBridgeReplyRequest())
	if err != nil || del.Status != InboxReplyFailed || message == nil || local.calls != 1 || d.calls != 1 {
		t.Fatalf("拒收应失败: %+v %v", del, err)
	}
}

func TestFAIM01_LocalWriteFailure(t *testing.T) {
	d := &faIM01Dispatch{sent: true, platMsg: "x"}
	l := &faIM01Local{err: errors.New("db error")}
	svc := newFAIM01Svc(d, l)
	del, message, err := svc.Reply(tenant.WithTenantID(context.Background(), 71), customerSessionBridgeReplyRequest())
	if err != nil || del.Status != InboxReplyFailed || message != nil || l.calls != 1 || d.calls != 0 {
		t.Fatalf("本地失败应终止且不外发: %+v dispatch=%d err=%v", del, d.calls, err)
	}
}

func TestFAIM01_PlatformChannelMapping(t *testing.T) {
	cases := []struct {
		p    string
		want WebhookChannel
		ok   bool
	}{
		{model.PlatformDouyin, WebhookChannel(normalizeServiceGroupCode(string(model.PlatformDouyin))), true},
		{model.PlatformKuaishou, WebhookChannel(normalizeServiceGroupCode(string(model.PlatformDouyin))), true},
		{model.PlatformXiaohongshu, WebhookChannel(normalizeServiceGroupCode(string(model.PlatformDouyin))), true},
		{model.PlatformXianyu, WebhookChannel(normalizeServiceGroupCode(string(model.PlatformDouyin))), true},
		{model.PlatformTiktok, WebhookChannel(normalizeServiceGroupCode(string(model.PlatformDouyin))), true},
		{model.PlatformWeChat, WebhookChannel(normalizeServiceGroupCode(string(model.PlatformWeChat))), true},
		{model.PlatformWeb, "", false},
		{model.PlatformWebEmbed, "", false},
	}
	for _, c := range cases {
		got, ok := mapInboxPlatformToChannel(string(c.p))
		if got != c.want || ok != c.ok {
			t.Fatalf("映射 %s: got %s/%v want %s/%v", c.p, got, ok, c.want, c.ok)
		}
	}
}

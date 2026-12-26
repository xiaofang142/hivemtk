package app

import (
	"context"
	"testing"

	"hivemtk-user/internal/aiagent/agent/tooluse"
)

type recordingReachAdapter struct {
	*e2eMockReachAdapter
	calls map[string]int
}

func (r *recordingReachAdapter) record(channel string) (string, error) {
	r.calls[channel]++
	return "ok-" + channel, nil
}

func (r *recordingReachAdapter) SendWeixin(_ context.Context, _, _, _ string) (string, error) {
	return r.record("weixin")
}

func (r *recordingReachAdapter) SendDouyin(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("douyin")
}

func (r *recordingReachAdapter) SendKuaishou(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("kuaishou")
}

func (r *recordingReachAdapter) SendXHS(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("xiaohongshu")
}

func (r *recordingReachAdapter) SendJD(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("jd")
}

func (r *recordingReachAdapter) SendBilibili(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("bilibili")
}

func (r *recordingReachAdapter) SendWeibo(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("weibo")
}

func (r *recordingReachAdapter) SendPersonalWX(_ context.Context, _, _, _, _ string) (string, error) {
	return r.record("personal_wx")
}

func TestReachChannelAdapterBridgeDispatchesByRawDeliveryChannel(t *testing.T) {
	cases := map[string]string{
		"weixin":      "weixin",
		"douyin":      "douyin",
		"kuaishou":    "kuaishou",
		"xhs":         "xiaohongshu",
		"jd":          "jd",
		"bilibili":    "bilibili",
		"weibo":       "weibo",
		"personal_wx": "personal_wx",
	}
	for input, want := range cases {
		recorder := &recordingReachAdapter{e2eMockReachAdapter: &e2eMockReachAdapter{}, calls: map[string]int{}}
		bridge := &reachChannelAdapterBridge{adapter: recorder}
		msgID, err := bridge.Send(context.Background(), toServiceReachRequest(&tooluse.ReachSendRequest{
			GroupCode:   input,
			AccountID:   "acct",
			RecipientID: "recipient",
			MsgType:     "text",
			Content:     "hello",
		}))
		if err != nil {
			t.Fatalf("input %s: unexpected error: %v", input, err)
		}
		if recorder.calls[want] != 1 {
			t.Fatalf("input %s: expected delivery to %s once, got calls %v", input, want, recorder.calls)
		}
		if msgID != "ok-"+want {
			t.Fatalf("input %s: expected message id ok-%s, got %s", input, want, msgID)
		}
	}
}

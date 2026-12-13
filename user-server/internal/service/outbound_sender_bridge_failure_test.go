package service

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBridgeOutboxSender_FailuresUseAvailableCallback(t *testing.T) {
	setupBridgeOutboxForTest(t, "qq")
	previousIngress := GlobalInboxIngressService()
	SetGlobalInboxIngressService(&InboxIngressService{
		outboundAuthorizer: func(context.Context, string, string, string, time.Time) error { return nil },
	})
	t.Cleanup(func() { SetGlobalInboxIngressService(previousIngress) })
	sender := &bridgeOutboxSender{svc: &WebhookService{}}

	for _, failure := range []struct {
		name        string
		channel     WebhookChannel
		message     string
		usesTracked bool
	}{
		{name: "unsupported_channel", channel: "unsupported-bridge-channel", message: "出站不支持该渠道"},
		{name: "missing_context", channel: ChannelQQ, message: "缺少入站上下文", usesTracked: true},
	} {
		t.Run(failure.name, func(t *testing.T) {
			for _, callbacks := range []struct {
				name      string
				tracked   bool
				untracked bool
			}{
				{name: "both", tracked: true, untracked: true},
				{name: "tracked_only", tracked: true},
				{name: "untracked_only", untracked: true},
				{name: "neither"},
			} {
				t.Run(callbacks.name, func(t *testing.T) {
					var trackedCalls, untrackedCalls int
					var received error
					req := &OutboundRequest{Channel: failure.channel, AccountID: "91", Content: "reply"}
					if callbacks.tracked {
						req.Fail = func(err error) {
							trackedCalls++
							received = err
						}
					}
					if callbacks.untracked {
						req.FailUntracked = func(err error) {
							untrackedCalls++
							received = err
						}
					}
					result := sender.Send(context.Background(), req)
					if result == nil || result.Sent || result.Queued {
						t.Fatalf("failed submission reported success: %+v", result)
					}
					wantTracked, wantUntracked := 0, 0
					if callbacks.tracked && (failure.usesTracked || !callbacks.untracked) {
						wantTracked = 1
					} else if callbacks.untracked {
						wantUntracked = 1
					}
					if trackedCalls != wantTracked || untrackedCalls != wantUntracked {
						t.Fatalf("callbacks tracked=%d untracked=%d, want tracked=%d untracked=%d", trackedCalls, untrackedCalls, wantTracked, wantUntracked)
					}
					if wantTracked+wantUntracked > 0 && (received == nil || !strings.Contains(received.Error(), failure.message)) {
						t.Fatalf("missing submission failure %q: %v", failure.message, received)
					}
				})
			}
		})
	}
}

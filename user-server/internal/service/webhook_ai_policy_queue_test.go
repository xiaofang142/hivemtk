package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestWebhookAIReplyPolicy_RecheckedAfterSemaphore(t *testing.T) {
	for _, tc := range []struct {
		name       string
		isGroup    bool
		changes    map[string]any
		wantEngine int32
		wantSend   int
	}{
		{name: "private_disabled", changes: map[string]any{"private_reply_enabled": false}},
		{name: "group_disabled", isGroup: true, changes: map[string]any{"group_reply_enabled": false}},
		{name: "account_disabled", changes: map[string]any{"status": 0}},
		{name: "binding_removed", changes: map[string]any{"auto_reply_agent_id": nil}},
		{name: "binding_changed", changes: map[string]any{"auto_reply_agent_id": uint(999)}},
		{name: "unchanged_private_policy", wantEngine: 1, wantSend: 1},
		{name: "private_enabled_group_disabled", changes: map[string]any{"group_reply_enabled": false}, wantEngine: 1, wantSend: 1},
		{name: "group_enabled_private_disabled", isGroup: true, changes: map[string]any{"private_reply_enabled": false}, wantEngine: 1, wantSend: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws, orch, db := c01SetupAI(t, &fakeRAGSearcher{}, fakeIntentRecognizer{})
			orch.SetContextBuilder(NewConversationContextBuilder(&wiringContextReader{}))
			ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), c01TenantA), c01Channel, c01AccountA1, "text")
			if err := db.WithContext(ctx).Model(&model.ChannelAccount{}).Where("id = ?", c01AccountA1).
				Updates(map[string]any{"private_reply_enabled": true, "group_reply_enabled": true}).Error; err != nil {
				t.Fatalf("enable independent reply controls: %v", err)
			}
			agent := boundReplyAgentForTest(t, ws, ctx, ChannelDouyin, c01AccountA1, tc.isGroup)
			var engineCalls atomic.Int32
			SetSalesEngineHandleFault(func(*SalesRequest) error {
				engineCalls.Add(1)
				return nil
			})
			t.Cleanup(func() { SetSalesEngineHandleFault(nil) })

			ws.replySem = make(chan struct{}, 1)
			ws.replySem <- struct{}{}
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { <-ws.replySem }) }
			waiting := make(chan struct{})
			var waitingOnce sync.Once
			previousTimeout := replySemTimeoutProvider
			replySemTimeoutProvider = func() time.Duration {
				waitingOnce.Do(func() { close(waiting) })
				return 10 * time.Second
			}
			t.Cleanup(func() { replySemTimeoutProvider = previousTimeout })

			eventID := "reply-policy-queue-" + tc.name
			hub := c01InboundHub(eventID, eventID+"-conversation", "qp-"+tc.name, c01AccountA1, c01Question)
			hub.IsGroup, hub.GroupID = tc.isGroup, "reply-policy-group"
			if tc.isGroup {
				hub.Visibility, hub.AudienceJSON = model.VisibilityMember, model.JSONStrings{hub.GroupID}
			}
			payload := &ParsedPayload{EventID: eventID, Sender: hub.SenderID, Content: c01Question}
			incoming := newIncomingContext(ChannelDouyin, c01AccountA1, payload, hub)
			releaseReplyClaimForTest(t, eventID)
			done := make(chan struct{})
			go func() {
				defer close(done)
				ws.runAIGeneration(ctx, ChannelDouyin, c01AccountA1, payload, hub, incoming, agent)
			}()
			t.Cleanup(func() {
				release()
				cs04WaitFor(t, "queued reply completion", done)
			})
			cs04WaitFor(t, "reply semaphore wait after initial policy check", waiting)
			if got := engineCalls.Load(); got != 0 {
				t.Fatalf("engine entered while reply semaphore was held: %d", got)
			}
			if len(tc.changes) > 0 {
				if err := db.WithContext(ctx).Model(&model.ChannelAccount{}).Where("id = ?", c01AccountA1).Updates(tc.changes).Error; err != nil {
					t.Fatalf("change queued reply policy: %v", err)
				}
			}
			release()
			cs04WaitFor(t, "queued reply completion", done)
			if got := engineCalls.Load(); got != tc.wantEngine {
				t.Errorf("engine calls after queued policy change: got %d, want %d", got, tc.wantEngine)
			}
			if rows := c01OutboundRows(t, db, hub.ConversationID); len(rows) != tc.wantSend {
				t.Errorf("outbound after queued policy change: got %d, want %d", len(rows), tc.wantSend)
			}
		})
	}
}

func TestWebhookAIReplyPolicy_RecheckedBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		isGroup  bool
		changes  map[string]any
		wantSend int
	}{
		{name: "private_disabled", changes: map[string]any{"private_reply_enabled": false}},
		{name: "group_disabled", isGroup: true, changes: map[string]any{"group_reply_enabled": false}},
		{name: "account_disabled", changes: map[string]any{"status": 0}},
		{name: "binding_removed", changes: map[string]any{"auto_reply_agent_id": nil}},
		{name: "binding_changed", changes: map[string]any{"auto_reply_agent_id": uint(999)}},
		{name: "unchanged", wantSend: 1},
		{name: "private_enabled_group_disabled", changes: map[string]any{"group_reply_enabled": false}, wantSend: 1},
		{name: "group_enabled_private_disabled", isGroup: true, changes: map[string]any{"private_reply_enabled": false}, wantSend: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws, orch, db := c01SetupAI(t, &fakeRAGSearcher{}, fakeIntentRecognizer{})
			orch.SetContextBuilder(NewConversationContextBuilder(&wiringContextReader{}))
			ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), c01TenantA), c01Channel, c01AccountA1, "text")
			if err := db.WithContext(ctx).Model(&model.ChannelAccount{}).Where("id = ?", c01AccountA1).
				Updates(map[string]any{"private_reply_enabled": true, "group_reply_enabled": true}).Error; err != nil {
				t.Fatalf("enable independent reply controls: %v", err)
			}
			agent := boundReplyAgentForTest(t, ws, ctx, ChannelDouyin, c01AccountA1, tc.isGroup)
			entered := make(chan struct{})
			proceed := make(chan struct{})
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(proceed) }) }
			var engineCalls atomic.Int32
			SetSalesEngineHandleFault(func(*SalesRequest) error {
				if engineCalls.Add(1) == 1 {
					close(entered)
					<-proceed
				}
				return nil
			})
			t.Cleanup(func() { SetSalesEngineHandleFault(nil) })
			eventID := "reply-policy-send-" + tc.name
			hub := c01InboundHub(eventID, eventID+"-conv", "sp-"+tc.name, c01AccountA1, c01Question)
			hub.IsGroup, hub.GroupID = tc.isGroup, "reply-policy-group"
			if tc.isGroup {
				hub.Visibility, hub.AudienceJSON = model.VisibilityMember, model.JSONStrings{hub.GroupID}
			}
			payload := &ParsedPayload{EventID: eventID, Sender: hub.SenderID, Content: c01Question}
			incoming := newIncomingContext(ChannelDouyin, c01AccountA1, payload, hub)
			releaseReplyClaimForTest(t, eventID)
			done := make(chan struct{})
			go func() {
				defer close(done)
				ws.runAIGeneration(ctx, ChannelDouyin, c01AccountA1, payload, hub, incoming, agent)
			}()
			t.Cleanup(func() {
				release()
				cs04WaitFor(t, "generated reply completion", done)
			})
			cs04WaitFor(t, "engine entry before policy change", entered)
			if len(tc.changes) > 0 {
				if err := db.WithContext(ctx).Model(&model.ChannelAccount{}).Where("id = ?", c01AccountA1).Updates(tc.changes).Error; err != nil {
					t.Fatalf("change generating reply policy: %v", err)
				}
			}
			release()
			cs04WaitFor(t, "generated reply completion", done)
			if got := engineCalls.Load(); got != 1 {
				t.Errorf("engine calls: got %d, want 1", got)
			}
			if rows := c01OutboundRows(t, db, hub.ConversationID); len(rows) != tc.wantSend {
				t.Errorf("outbound after generating policy change: got %d, want %d", len(rows), tc.wantSend)
			}
		})
	}
}

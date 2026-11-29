package bridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

// S055/S056 修复回归测试（无需 DB 的部分）。

// 会话级订阅取消必须摘掉正确键上的订阅者；重复 cancel 不得 panic；
// 取消后再次发布不得向已关闭 channel 发送（旧实现按原始 conversationID 查 map，
// 永远摘不掉 → 订阅泄漏 + send on closed channel panic）。
func TestSSEBus_ConversationCancelRemovesSubscriber(t *testing.T) {
	bus := NewSSEBus()
	ctx := context.Background()
	key := sseConversationKey(sseTenantScope(ctx), "conv-1")

	_, cancel := bus.SubscribeByConversationCtx(ctx, "conv-1")
	bus.mu.RLock()
	if n := len(bus.subs[key]); n != 1 {
		bus.mu.RUnlock()
		t.Fatalf("订阅后键 %q 上订阅者 = %d，期望 1", key, n)
	}
	bus.mu.RUnlock()

	cancel()
	bus.mu.RLock()
	_, stillThere := bus.subs[key]
	bus.mu.RUnlock()
	if stillThere {
		t.Errorf("cancel 后订阅键 %q 仍在（订阅泄漏）", key)
	}

	// 取消后发布：旧实现会往已关闭 channel 发送并 panic。
	bus.PublishCtx(ctx, SSEEvent{Event: "inbound_message", ConversationID: "conv-1"})

	// 重复 cancel：不得 close of closed channel。
	cancel()
}

// 缺 event_id 时必须生成稳定、批内唯一的幂等键；已有 event_id 不得被改写。
func TestFillMissingIngestEventIDs_StableAndDistinct(t *testing.T) {
	build := func() []*HTTPIngestMessage {
		return []*HTTPIngestMessage{
			{ConversationID: "cv-1", Content: "在吗", MsgType: "text"},
			{ConversationID: "cv-1", Content: "在吗", MsgType: "text"},
			{ConversationID: "cv-1", Content: "你好", MsgType: "text"},
			{ConversationID: "cv-1", Content: "你好", MsgType: "text", EventID: "client-id"},
		}
	}
	first, second := build(), build()
	fillMissingIngestEventIDs(first, "douyin", "cv-1")
	fillMissingIngestEventIDs(second, "douyin", "cv-1")

	if first[0].EventID == "" {
		t.Fatal("缺 event_id 的消息必须补幂等键")
	}
	if first[0].EventID != second[0].EventID {
		t.Errorf("重发同一批消息的幂等键必须稳定: %q vs %q", first[0].EventID, second[0].EventID)
	}
	if first[0].EventID == first[1].EventID {
		t.Errorf("批内重复内容必须按出现次数区分: 两者都是 %q", first[0].EventID)
	}
	if !strings.HasSuffix(first[1].EventID, "#1") {
		t.Errorf("第二条同内容消息应带 #1 后缀，实际 %q", first[1].EventID)
	}
	if first[2].EventID == first[0].EventID {
		t.Errorf("不同内容不得共用幂等键: %q", first[2].EventID)
	}
	if first[3].EventID != "client-id" {
		t.Errorf("客户端显式 event_id 不得被改写，实际 %q", first[3].EventID)
	}
}

// 身份失败必须映射到稳定分类：403/身份类、404/租户类、500/内部故障（不回原文）。
func TestBridgeTenantErrorCategories(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCode int
		wantText string
	}{
		{"account mismatch", ErrBridgeIdentityMismatch, http.StatusForbidden, "identity_mismatch"},
		{"identity unavailable", ErrBridgeIdentityUnavailable, http.StatusForbidden, "identity_unavailable"},
		{"tenant unresolved", ErrBridgeTenantUnresolved, http.StatusNotFound, "tenant_unresolved"},
		{"internal failure", errors.New("sql: SELECT ... constraint violation"), http.StatusInternalServerError, "tenant_lookup_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bridgeTenantHTTPStatus(tc.err); got != tc.wantCode {
				t.Errorf("status = %d，期望 %d", got, tc.wantCode)
			}
			if got := bridgeTenantErrorCode(tc.err); got != tc.wantText {
				t.Errorf("code = %q，期望 %q", got, tc.wantText)
			}
		})
	}
}

// off 模式无识别码：不产生账号级身份（保持旧语义）；多租户无识别码：fail-closed。
func TestBridgeRequestIdentity_NoCodeModeBehavior(t *testing.T) {
	prev := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(prev) })

	req := httptest.NewRequest(http.MethodGet, "/api/channelbus/outbox?channel=douyin&account_id=acc-1", nil)

	tenant.SetMode(tenant.ModeOff)
	_, identity, err := BridgeRequestIdentity(req, "douyin", "acc-1")
	if err != nil || identity != nil {
		t.Errorf("off 模式无识别码应返回 (nil,nil)，实际 identity=%+v err=%v", identity, err)
	}

	tenant.SetMode(tenant.ModeOn)
	_, identity, err = BridgeRequestIdentity(req, "douyin", "acc-1")
	if !errors.Is(err, ErrBridgeIdentityUnavailable) || identity != nil {
		t.Errorf("多租户无识别码必须 fail-closed，实际 identity=%+v err=%v", identity, err)
	}
}

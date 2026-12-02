package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type stubAITrigger struct {
	mu    sync.Mutex
	calls []stubAICall
}

type stubAICall struct {
	conversationID string
	content        string
	eventID        string
	meta           TriggerInboundMeta
}

func (s *stubAITrigger) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	var meta TriggerInboundMeta
	for _, opt := range opts {
		opt(&meta)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, stubAICall{conversationID: conversationID, content: content, eventID: eventID, meta: meta})
}

func (s *stubAITrigger) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func (s *stubAITrigger) last() stubAICall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) == 0 {
		return stubAICall{}
	}
	return s.calls[len(s.calls)-1]
}

// debounceFixtureSeq 单调递增的 fixture 序号。
// sessionID 不能取 time.Now().UnixNano():Windows 墙钟粒度粗(亚毫秒级),
// 全量套件中相邻的快速测试极易取到相同时间戳,进而得到相同 conversationID。
var debounceFixtureSeq atomic.Int64

func newDebounceFixture(t *testing.T, seconds int) (*InboxIngressService, *stubAITrigger, string) {
	t.Helper()
	// 每个 fixture 使用独立内存缓存,而非 cache.GetGlobalCache() 的进程级单例:
	// triggerAIForEvent 触发前会对 hivemtk:ai_processing:<conv> 做 SetNX(TTL 2 分钟),
	// 防抖链路自身不释放该排他锁(生产中由 AI 完成回调释放)。若与其他测试共享
	// 全局缓存,前序测试遗留的排他锁会静默跳过本次触发,导致偶发失败。
	memCache := cache.NewMemoryCache()
	t.Cleanup(memCache.Close)
	svc := NewInboxIngressService()
	svc.cache = memCache
	stub := &stubAITrigger{}
	svc.aiTrigger = stub
	seq := debounceFixtureSeq.Add(1)
	return svc, stub, fmt.Sprintf("debounce-test-%s-%d-%d", t.Name(), seq, seconds)
}

func debounceEvent(sessionID, content string, seconds int) *model.MessageEvent {
	conv := sessionID + "-conv"
	return &model.MessageEvent{
		EventID:        sessionID + "-" + fmt.Sprint(time.Now().UnixNano()),
		SessionID:      sessionID,
		Channel:        "xiaohongshu",
		SenderID:       conv,
		Content:        content,
		ConversationID: conv,
		Extra: map[string]any{
			"account_id":          "acc-1",
			"ai_debounce_seconds": seconds,
		},
	}
}

func TestAIDebounce_CoalesceWindow(t *testing.T) {
	svc, stub, session := newDebounceFixture(t, 1)
	ctx := context.Background()

	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "在吗", 1))
	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "有个问题", 1))
	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "就是那个订单", 1))

	if got := stub.count(); got != 0 {
		t.Fatalf("窗口内不应触发 AI, got %d calls", got)
	}

	deadline := time.Now().Add(4 * time.Second)
	for stub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if stub.count() != 1 {
		t.Fatalf("窗口关闭后应恰好触发 1 次 AI, got %d", stub.count())
	}
	last := stub.last()
	for _, want := range []string{"在吗", "有个问题", "就是那个订单"} {
		if !strings.Contains(last.content, want) {
			t.Fatalf("合并内容应包含 %q, got %q", want, last.content)
		}
	}

	if strings.Index(last.content, "在吗") > strings.Index(last.content, "就是那个订单") {
		t.Fatalf("合并内容应为时间序, got %q", last.content)
	}
}

// TestAIDebounce_NaturalOrder 带客户端序号的补报/重试必须按 (seq,content) 升序合并，
// 回复锚点取最大序号；不能沿用旧路径的「到达顺序反转」。
func TestAIDebounce_NaturalOrder(t *testing.T) {
	svc, stub, session := newDebounceFixture(t, 1)
	ctx := context.Background()

	arrivals := []struct {
		seq     int64
		content string
	}{{2, "第二条"}, {1, "第一条"}, {3, "第三条"}}
	wantEventID := ""
	for _, a := range arrivals {
		ev := debounceEvent(session, a.content, 1)
		ev.ClientSeq = a.seq
		ev.ConversationKey = "stable-group-key"
		if a.seq == 3 {
			wantEventID = ev.EventID
		}
		svc.triggerAIWithDebounce(ctx, ev)
	}

	deadline := time.Now().Add(4 * time.Second)
	for stub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if stub.count() != 1 {
		t.Fatalf("窗口关闭后应恰好触发 1 次 AI, got %d", stub.count())
	}
	last := stub.last()
	for i, want := range []string{"第一条", "第二条", "第三条"} {
		got := strings.Index(last.content, want)
		if got < 0 {
			t.Fatalf("合并内容应包含 %q, got %q", want, last.content)
		}
		if i > 0 && got <= strings.Index(last.content, []string{"第一条", "第二条", "第三条"}[i-1]) {
			t.Fatalf("合并内容未按自然序号排序, got %q", last.content)
		}
	}
	if last.meta.ClientSeq != 3 || last.meta.ReplyToSeq != 3 || last.meta.ReplyToEventID != wantEventID {
		t.Fatalf("回复锚点应取最大序号: %+v", last.meta)
	}
}

func TestAIDebounce_TransferKeywordExempt(t *testing.T) {
	svc, stub, session := newDebounceFixture(t, 3)
	svc.triggerAIWithDebounce(context.Background(), debounceEvent(session, "我要转人工客服", 3))
	if stub.count() != 1 {
		t.Fatalf("转人工关键词应立即触发 1 次, got %d", stub.count())
	}
	if stub.last().content != "我要转人工客服" {
		t.Fatalf("豁免路径内容不应被合并改写, got %q", stub.last().content)
	}
}

func TestAIDebounce_MediaExempt(t *testing.T) {
	svc, stub, session := newDebounceFixture(t, 3)
	svc.triggerAIWithDebounce(context.Background(), debounceEvent(session, "", 3))
	if stub.count() != 1 {
		t.Fatalf("媒体消息应立即触发 1 次, got %d", stub.count())
	}
}

func TestAIDebounce_DisabledByEnv(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	svc, stub, session := newDebounceFixture(t, 0)
	ctx := context.Background()
	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "第一条", 0))
	if stub.count() != 1 {
		t.Fatalf("禁用防抖应立即触发第 1 次, got %d", stub.count())
	}
	svc.ReleaseAIProcessingFlag(ctx, session+"-conv", inboxScopeForEvent(debounceEvent(session, "", 0)))
	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "第二条", 0))
	if stub.count() != 2 {
		t.Fatalf("释放锁后第二条应立即触发, got %d", stub.count())
	}
}

func TestCoalescePending(t *testing.T) {
	got := coalescePending([]string{"第三条", "第二条", "第一条"})
	if got[0] != "第一条" || got[2] != "第三条" {
		t.Fatalf("应反转为时间序, got %v", got)
	}
	many := make([]string, aiDebounceMaxMessages+5)
	for i := range many {
		many[i] = fmt.Sprintf("m%d", i)
	}
	out := coalescePending(many)
	if len(out) != aiDebounceMaxMessages {
		t.Fatalf("应截断到 %d 条, got %d", aiDebounceMaxMessages, len(out))
	}
}

func TestAIDebounce_NewWindowAfterClose(t *testing.T) {
	svc, stub, session := newDebounceFixture(t, 1)
	ctx := context.Background()
	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "第一窗口", 1))
	deadline := time.Now().Add(4 * time.Second)
	for stub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if stub.count() != 1 {
		t.Fatalf("第一窗口应触发, got %d", stub.count())
	}

	svc.ReleaseAIProcessingFlag(ctx, session+"-conv", inboxScopeForEvent(debounceEvent(session, "", 1)))

	svc.triggerAIWithDebounce(ctx, debounceEvent(session, "第二窗口", 1))
	deadline = time.Now().Add(4 * time.Second)
	for stub.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if stub.count() != 2 {
		t.Fatalf("第二窗口应独立触发, got %d", stub.count())
	}
	if !strings.Contains(stub.last().content, "第二窗口") {
		t.Fatalf("第二窗口内容错误: %q", stub.last().content)
	}
}

// 自适应合并（2026-11-15 首响时延优化）回归钉：
//   - 会话静默后首条消息（上一条 inbound 距本条 ≥ 合并窗）→ 跳过合并窗立即触发；
//   - 连发中（上一条 inbound 距本条 < 窗）→ 进窗合并（既有 TestAIDebounce_CoalesceWindow 已钉）。
//
// 判定数据源 = PrevInboundCreatedAt（本条之前最近一条同会话 inbound），需 testdb。
func TestAIDebounce_AdaptiveSilentFirstMessageImmediate(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	svc, stub, sessionID := newDebounceFixture(t, 12)
	// 自适应判定走 hubRepo（PrevInboundCreatedAt）——测试环境多租户 off 时
	// NewInboxIngressService 不建 hubRepo，显式注入（SetTestDB 已生效）
	svc.hubRepo = repository.NewMessageHubRepository()
	conv := sessionID + "-conv"
	const account = "acc-adaptive"

	// 会话里只有一条更早的 inbound（2 分钟前 = 远超 12s 合并窗）→ 静默后首条
	row := &model.MessageHub{
		TenantID: 18, Platform: "douyin", AccountID: account, ConversationID: conv,
		MsgID: "mh:adp-old", Direction: "inbound", MsgType: "text",
		Content: "更早的一条", SenderID: "cust-adaptive", Status: "received",
	}
	if err := database.Create(row).Error; err != nil {
		t.Fatalf("seed 旧 inbound 失败: %v", err)
	}
	// gorm autoCreateTime 会覆盖显式 CreatedAt——用 UpdateColumn 绕过（不触发钩子），
	// 把旧 inbound 拨回 2 分钟前（远超 12s 合并窗 → 静默后首条场景）
	old2min := time.Now().Add(-2 * time.Minute)
	if err := database.Model(row).UpdateColumns(map[string]any{"created_at": old2min, "sent_at": old2min}).Error; err != nil {
		t.Fatalf("拨回时间失败: %v", err)
	}

	ev := debounceEvent(sessionID, "你好，介绍下项目", 12)
	ev.Channel = "douyin"
	ev.Extra["account_id"] = account // 与 seed 行账号一致（自适应判定按账号+会话查询）
	if dbg, derr := svc.hubRepo.PrevInboundCreatedAt(context.Background(), "douyin", "acc-adaptive", conv, time.Now()); derr != nil || dbg.IsZero() {
		t.Logf("DEBUG prev inbound: %v err=%v（期望 2 分钟前）", dbg, derr)
	} else {
		t.Logf("DEBUG prev inbound: %v（since %v）", dbg, time.Since(dbg))
	}
	// 检查 triggerAIForEvent 前置闸：AI 处理锁（SetNX 2min，进程级/缓存级）
	if busy, berr := svc.IsSessionAIBusy(context.Background(), conv); berr == nil && busy {
		t.Logf("DEBUG: 会话 AI 锁在位（前序测试泄漏）——释放后重试")
		svc.ReleaseAILock(context.Background(), conv)
	}
	svc.triggerAIWithDebounce(context.Background(), ev)

	// 自适应：应立即触发（不进 12s 合并窗）——轮询 2s 内 stub 应收到调用
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if stub.count() > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("静默后首条消息应跳过合并窗立即触发 AI，实际 %d 次", stub.count())
}

// 桥接/SageX 补报旧消息不得绕过合并窗：occurred_at 可能是数小时前，但落库时刻是现在。
// 自适应判定必须以服务端接收时刻为分界，否则同批补报每条都会被当成“静默后首条”，
// 对同一会话各触发一次 AI（抖音回复风暴回归钉）。
func TestAIDebounce_StaleOccurredAtStillCoalesces(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	svc, stub, sessionID := newDebounceFixture(t, 12)
	svc.hubRepo = repository.NewMessageHubRepository()
	conv := sessionID + "-conv"
	const account = "acc-stale"

	row := &model.MessageHub{
		TenantID: 18, Platform: "douyin", AccountID: account, ConversationID: conv,
		MsgID: "mh:stale-fresh", Direction: "inbound", MsgType: "text",
		Content: "刚落库的补报消息", SenderID: "cust-stale", Status: "received",
	}
	if err := database.Create(row).Error; err != nil {
		t.Fatalf("seed 刚落库 inbound 失败: %v", err)
	}

	ev := debounceEvent(sessionID, "补报的旧消息", 12)
	ev.Channel = "douyin"
	ev.Timestamp = time.Now().Add(-2 * time.Hour) // 客户端 occurred_at 很旧
	ev.Extra["account_id"] = account
	svc.triggerAIWithDebounce(context.Background(), ev)

	time.Sleep(300 * time.Millisecond)
	if got := stub.count(); got != 0 {
		t.Fatalf("旧 occurred_at 的补报消息仍在合并窗内，不应立即触发 AI，实际 %d 次", got)
	}
}

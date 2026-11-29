package websocket

import (
	"context"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// TestVisitorRegistry_ReplaceClosesPrevious 钉住 F-S038-02：
// 同 session 重连必须顶替并关闭旧连接，且旧连接的迟到 unregister / 投递不能
// 摘掉新连接、不能 panic（send 永不 close）。
func TestVisitorRegistry_ReplaceClosesPrevious(t *testing.T) {
	const sid = "sess_registry_replace_1"
	t.Cleanup(func() {
		visitorClientsMu.Lock()
		delete(visitorClients, sid)
		visitorClientsMu.Unlock()
	})

	h := NewHub()
	c1 := NewVisitorClient(h, sid, "v1", "ch1")
	c2 := NewVisitorClient(h, sid, "v1", "ch1")

	if prev, ok := registerVisitorClient(c1); !ok || prev != nil {
		t.Fatalf("首次注册应接纳且无旧连接，实得 prev=%v ok=%v", prev, ok)
	}
	prev, ok := registerVisitorClient(c2)
	if !ok {
		t.Fatal("同 session 重连应顶替，不应被拒")
	}
	if prev != c1 {
		t.Fatalf("应返回被顶替的旧连接，实得 %v", prev)
	}
	prev.Close()

	select {
	case <-c1.Done():
	case <-time.After(time.Second):
		t.Fatal("旧连接未被关闭：写泵会永远等不到退出（goroutine + TCP 泄漏）")
	}
	if got := getVisitorClient(sid); got != c2 {
		t.Fatal("注册表应指向新连接")
	}

	// 旧连接的迟到 unregister 不能摘掉新连接
	unregisterVisitorClient(c1)
	if got := getVisitorClient(sid); got != c2 {
		t.Fatal("旧连接的 unregister 误删了新连接")
	}
	// 关闭后的连接投递只允许失败，不允许 panic（send 永不 close）
	if c1.trySend([]byte("x")) {
		t.Fatal("已关闭连接不应再接受投递")
	}
	if !c1.isClosed() {
		t.Fatal("旧连接应处于关闭态")
	}
}

// TestVisitorRegistry_Caps 钉住 F-S038-02 的连接上限：单租户与全实例上限，
// 且同 session 顶替不增加连接数、不被上限误拒。
func TestVisitorRegistry_Caps(t *testing.T) {
	prevCap, prevTenantCap := visitorClientCap, visitorClientCapPerTenant
	visitorClientCap, visitorClientCapPerTenant = 2, 1
	visitorClientsMu.Lock()
	saved := visitorClients
	visitorClients = make(map[string]*Client)
	visitorClientsMu.Unlock()
	t.Cleanup(func() {
		visitorClientCap, visitorClientCapPerTenant = prevCap, prevTenantCap
		visitorClientsMu.Lock()
		visitorClients = saved
		visitorClientsMu.Unlock()
	})

	h := NewHub()
	a := NewVisitorClient(h, "sess_cap_a", "v", "ch")
	a.tenantID = 7
	b := NewVisitorClient(h, "sess_cap_b", "v", "ch")
	b.tenantID = 7
	c := NewVisitorClient(h, "sess_cap_c", "v", "ch")
	c.tenantID = 8

	if _, ok := registerVisitorClient(a); !ok {
		t.Fatal("租户 7 第一条应接纳")
	}
	if _, ok := registerVisitorClient(b); ok {
		t.Fatal("单租户上限 1，租户 7 第二条应拒绝")
	}
	if _, ok := registerVisitorClient(c); !ok {
		t.Fatal("不同租户不应被单租户上限误拒")
	}
	d := NewVisitorClient(h, "sess_cap_d", "v", "ch")
	d.tenantID = 9
	if _, ok := registerVisitorClient(d); ok {
		t.Fatal("全局上限 2，第三条应拒绝")
	}

	// 同 session 顶替不增加连接数，上限已满也应接纳
	e := NewVisitorClient(h, "sess_cap_a", "v", "ch")
	e.tenantID = 7
	prev, ok := registerVisitorClient(e)
	if !ok || prev != a {
		t.Fatalf("同 session 顶替不该被上限拒绝 prev=%v ok=%v", prev, ok)
	}
	prev.Close()
	if n := VisitorClientCount(); n != 2 {
		t.Fatalf("顶替后连接数应仍为 2，实际 %d", n)
	}
}

// TestBroadcastDuringClientClose_NoPanic 钉住 F-S038-03：广播快照与连接关闭/
// 注销/顶替并发时不允许 "send on closed channel" panic。
// 旧实现（hub close(client.send) + 广播裸写 send）会随机 panic 或 data race。
func TestBroadcastDuringClientClose_NoPanic(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	hub := NewHub()
	go hub.Run()
	ctx := context.Background()

	client := NewAgentClient(hub, "agent_race_1", "A")
	hub.Register(client)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 300; i++ {
			_ = hub.BroadcastToAgentsCtx(ctx, TypeNewMessage, map[string]any{"i": i})
			_ = hub.BroadcastToAllCtx(ctx, TypeNewMessage, map[string]any{"i": i})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			c := NewAgentClient(hub, "agent_race_1", "A")
			hub.Register(c)
			hub.Unregister(c)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			client.Close()
			hub.Unregister(client)
		}
	}()
	wg.Wait()

	if !client.isClosed() {
		t.Fatal("被反复 Close 的连接应处于关闭态")
	}
	if client.trySend([]byte("post-close")) {
		t.Fatal("已关闭连接不应再接受投递")
	}
}

// TestClientClose_DoesNotCloseSendChannel 钉住"send 永不 close"的约定：
// 关闭后的连接 send 缓冲仍可入队（多 goroutine 投递不会 panic）。
func TestClientClose_DoesNotCloseSendChannel(t *testing.T) {
	c := NewAgentClient(NewHub(), "a", "A")
	c.Close()
	c.Close() // 幂等

	select {
	case c.send <- []byte("x"):
	default:
		t.Fatal("send 通道不应被 close（旧实现 close(send) 与并发投递竞争即 panic）")
	}
}

// TestVisitorOnConnect_DroppedOfflineMessageStaysPending 钉住 F-S038-04：
// 发送队列满导致投递失败时，delivered_at 必须保持 NULL，下次连接重试成功后才标。
func TestVisitorOnConnect_DroppedOfflineMessageStaysPending(t *testing.T) {
	database := setupVisitorTenantDB(t)
	tenant.SetMode(tenant.ModeOn)

	const tid uint = 90
	ctx := tenant.WithTenantID(context.Background(), tid)
	msg := &model.SessionMessage{
		TenantID:   tid,
		SessionID:  "sess_drop_1",
		Content:    "离线期间 AI 的回复",
		SenderType: "ai",
		SenderName: "AI 助手",
	}
	if err := database.WithContext(ctx).Create(msg).Error; err != nil {
		t.Fatalf("创建离线消息失败: %v", err)
	}

	h := NewVisitorWSHandler(database)
	client := NewVisitorClient(h.hub, msg.SessionID, "v1", "ch1")

	// 写泵停滞：发送缓冲填满，sendToClient 必超时
	for i := 0; i < cap(client.send); i++ {
		client.send <- []byte("fill")
	}
	h.onConnect(client, 0, ctx)

	var got model.SessionMessage
	if err := database.WithContext(ctx).Where("session_id = ?", msg.SessionID).First(&got).Error; err != nil {
		t.Fatalf("回查消息失败: %v", err)
	}
	if got.DeliveredAt != nil {
		t.Fatal("入队失败的消息被标成已投递：重连不会再补发，消息永久丢失")
	}

	// 排空缓冲后重连：必须补发成功并标记
	for len(client.send) > 0 {
		<-client.send
	}
	h.onConnect(client, 0, ctx)
	if err := database.WithContext(ctx).Where("session_id = ?", msg.SessionID).First(&got).Error; err != nil {
		t.Fatalf("回查消息失败: %v", err)
	}
	if got.DeliveredAt == nil {
		t.Fatal("重试入队成功后应标记 delivered_at")
	}
}

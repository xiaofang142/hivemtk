package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type outboundRecheckQueryContextKey struct{}

func TestWebhookService_StopWaitsForOutboundRecheck(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{}, &model.ChannelGroup{}, &model.ChannelAccount{})
	releaseReplyClaimForTest(t, "evt-recheck-shutdown")
	useLegacyBridgeFixture(t)
	account := seedCanonicalOutboundAccount(t, db, 1, "douyin", "acct-recheck-shutdown")
	hub := &model.MessageHub{
		MsgID: "mh:recheck-shutdown", GroupCode: "douyin", AccountID: account,
		Direction: "inbound", MsgType: "text", SenderID: "customer-recheck-shutdown",
		Content: "本地停止时序测试", ConversationID: "conv-recheck-shutdown", SentAt: time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("创建测试入站消息失败: %v", err)
	}
	svc := &WebhookService{
		messageHubRepo: repository.NewMessageHubRepositoryWithDB(db),
		ingressSvc:     &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(db)},
		stopCh:         make(chan struct{}),
	}
	queryEntered := make(chan struct{})
	queryReleased := make(chan struct{})
	queryFinished := make(chan struct{})
	var releaseOnce sync.Once
	var enterOnce sync.Once
	var finishOnce sync.Once
	var armed atomic.Bool
	releaseQuery := func() { releaseOnce.Do(func() { close(queryReleased) }) }
	t.Cleanup(releaseQuery)
	if err := db.Callback().Query().Before("gorm:query").Register("t2:recheck_shutdown_before", func(tx *gorm.DB) {
		if !armed.Load() || tx.Statement.Context.Value(outboundRecheckQueryContextKey{}) != true {
			return
		}
		enterOnce.Do(func() {
			close(queryEntered)
			<-queryReleased
		})
	}); err != nil {
		t.Fatalf("登记查询入口失败: %v", err)
	}
	if err := db.Callback().Query().After("gorm:query").Register("t2:recheck_shutdown_after", func(tx *gorm.DB) {
		if armed.Load() && tx.Statement.Context.Value(outboundRecheckQueryContextKey{}) == true {
			finishOnce.Do(func() { close(queryFinished) })
		}
	}); err != nil {
		t.Fatalf("登记查询完成信号失败: %v", err)
	}
	requestCtx, cancelRequest := context.WithCancel(context.WithValue(context.Background(), outboundRecheckQueryContextKey{}, true))
	defer cancelRequest()
	requestCtx = localBridgeSubmitContext(t, requestCtx, "douyin", account, "text")
	payload := &ParsedPayload{EventID: "evt-recheck-shutdown", Sender: hub.SenderID, Content: hub.Content, ChatID: hub.ConversationID}
	svc.sendOutbound(requestCtx, ChannelDouyin, account, payload, "本地测试回复", hub, nil)
	armed.Store(true)
	cancelRequest()
	select {
	case <-queryEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("请求取消后，已登记的出站 recheck 未进入查询")
	}
	stopReturned := make(chan struct{})
	utils.SafeGo(context.Background(), "test.webhook_recheck_stop", func(context.Context) {
		svc.Stop(context.Background())
		close(stopReturned)
	})
	<-svc.stopCh
	returnedBeforeQuery := false
	select {
	case <-stopReturned:
		returnedBeforeQuery = true
	case <-time.After(100 * time.Millisecond):
	}
	releaseQuery()
	select {
	case <-queryFinished:
	case <-time.After(3 * time.Second):
		t.Fatal("出站 recheck 查询未结束")
	}
	select {
	case <-stopReturned:
	case <-time.After(3 * time.Second):
		t.Fatal("查询结束后服务停止未返回")
	}
	if returnedBeforeQuery {
		t.Fatal("Stop 在已进入的出站 recheck 查询结束前返回")
	}
}

func TestWebhookService_StoppedRejectsOutboundRecheck(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{}, &model.ChannelGroup{}, &model.ChannelAccount{})
	releaseReplyClaimForTest(t, "evt-recheck-already-stopped")
	useLegacyBridgeFixture(t)
	account := seedCanonicalOutboundAccount(t, db, 1, "douyin", "acct-recheck-already-stopped")
	hub := &model.MessageHub{
		MsgID: "mh:recheck-already-stopped", GroupCode: "douyin", AccountID: account,
		Direction: "inbound", MsgType: "text", SenderID: "customer-recheck-already-stopped",
		Content: "本地停止后登记测试", ConversationID: "conv-recheck-already-stopped", SentAt: time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("创建测试入站消息失败: %v", err)
	}
	svc := &WebhookService{
		messageHubRepo: repository.NewMessageHubRepositoryWithDB(db),
		ingressSvc:     &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(db)},
		stopCh:         make(chan struct{}),
	}
	queryEntered := make(chan struct{}, 1)
	var armed atomic.Bool
	if err := db.Callback().Query().Before("gorm:query").Register("t2:stopped_recheck_before", func(tx *gorm.DB) {
		if armed.Load() && tx.Statement.Context.Value(outboundRecheckQueryContextKey{}) == true {
			select {
			case queryEntered <- struct{}{}:
			default:
			}
		}
	}); err != nil {
		t.Fatalf("登记查询入口失败: %v", err)
	}
	svc.Stop(context.Background())
	requestCtx := context.WithValue(context.Background(), outboundRecheckQueryContextKey{}, true)
	requestCtx = localBridgeSubmitContext(t, requestCtx, "douyin", account, "text")
	payload := &ParsedPayload{EventID: "evt-recheck-already-stopped", Sender: hub.SenderID, Content: hub.Content, ChatID: hub.ConversationID}
	svc.sendOutbound(requestCtx, ChannelDouyin, account, payload, "本地测试回复", hub, nil)
	armed.Store(true)
	select {
	case <-queryEntered:
		t.Fatal("服务停止后仍登记并执行了出站 recheck 查询")
	case <-time.After(2 * RecheckDelayAfterRelease):
	}
}

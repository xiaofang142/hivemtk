package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func TestWeComCSQuietHoursReplaysPrivateBatchOnce(t *testing.T) {
	quietHoursOffForTest(t)
	f := newWeComCSIngressFixture(t)
	if err := f.database.AutoMigrate(&model.SessionMessage{}, &model.InboxConversation{}); err != nil {
		t.Fatal(err)
	}
	service := newOutboundParityService(t, f.database)
	service.ingressSvc = f.svc
	service.wecomCSRepo = repository.NewWeComCSAccountRepository()
	service.wecomCSRepo.SetDB(f.ctx, f.database)
	service.senders[ChannelWeComCS] = &WeComCSOutboundSender{svc: service}
	var calls atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":0,"service_state":1}`)
		case "/cgi-bin/kf/send_msg":
			calls.Add(1)
			fmt.Fprint(w, `{"errcode":0,"msgid":"replayed-once"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	service.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	const buyer, correlation = "quiet-buyer", "wecomcs-quiet"
	event := f.inbound("quiet-question", buyer, "营业时间", time.Now().Add(-time.Second))
	event.SenderID = buyer
	event.Extra["account_namespace"] = AccountNamespacePlatform
	f.registerInbound(t, event)
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, buyer, "", f.scope)
	batch := f.requireClaim(t, event.EventID)
	source, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, event.Channel, "41", buyer, event.EventID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := service.accountReplyContext(f.ctx, messagePolicyScope(event.Channel, "41", false, source.Extra))
	if err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(OutboundCorrelationToContext(ctx, correlation), replyMessageBatchClaimContextKey{}, batch)
	payload, _ := replyFor(event.Channel, event.EventID, buyer, buyer)
	releaseReplyClaimForTest(t, tracing.BusinessTurnID(source.TenantID, source.Platform, "41", buyer, event.EventID))
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	accepted, err := service.sendOutbound(ctx, ChannelWeComCS, "41", payload, "上午九点开门", source, nil)
	storeAIReplyQuietHoursFn(func(time.Time) bool { return false })
	if err != nil || !accepted || !batch.consumed.Load() || calls.Load() != 0 {
		t.Fatalf("静默时段应只暂存回复，受理 %v，发送 %d，错误 %v", accepted, calls.Load(), err)
	}
	before := readOutboundParityRow(t, f.database, ChannelWeComCS, correlation)
	task, err := service.delayedRepo.FindByCorrelationID(f.ctx, source.TenantID, correlation)
	if err != nil || task == nil || task.IsGroup || !quietHoursHeld(before) || before.Extra[repository.WeComCSReplyReservation] != nil {
		t.Fatalf("私聊暂存不应占用发送额度，错误 %v", err)
	}
	seedReplayAISession(t, f.database, f.ctx, task)
	if err := f.database.WithContext(f.ctx).Model(task).Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	claims, err := service.delayedRepo.PickDueForUpdate(f.ctx, time.Now(), 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("应取得一条待发任务，实际 %d，错误 %v", len(claims), err)
	}
	service.replayDelayedOutbound(f.ctx, &claims[0])
	service.replayDelayedOutbound(f.ctx, &claims[0])
	after := readOutboundParityRow(t, f.database, ChannelWeComCS, correlation)
	task, err = service.delayedRepo.FindByCorrelationID(f.ctx, source.TenantID, correlation)
	if err != nil || task == nil || task.Status != model.DelayedStatusSent || calls.Load() != 1 || before.ID != after.ID || after.Status != OutboundStatusSent || after.PlatformMsgID != "replayed-once" || after.Extra[repository.WeComCSReplyReservation] != nil || quietHoursHeld(after) {
		t.Fatalf("应仅结算原回复一次，调用 %d，状态 %s，任务 %+v，错误 %v", calls.Load(), after.Status, task, err)
	}
}

func TestWeComCSInterruptedSettlementBlocksReplay(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	account := &model.WeComCSAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(account.ID)
	const buyer, eventID = "interrupted-buyer", "settlement-interrupted"
	inbound := seedInboundHub(t, database, model.ChannelWeComCS, accountID, buyer, eventID)
	payload, _ := replyFor(model.ChannelWeComCS, eventID, buyer, buyer)
	guard := tracing.BusinessTurnID(inbound.TenantID, model.ChannelWeComCS, accountID, buyer, eventID)
	releaseReplyClaimForTest(t, guard)
	correlationID := newOutboundCorrelation(ChannelWeComCS, accountID, buyer, eventID)
	lifecycle := newOutboundLifecycle(svc.messageHubRepo)
	stale, err := lifecycle.Begin(ctx, outboundLifecycleRequest{Channel: ChannelWeComCS, AccountID: accountID, Payload: payload, Content: "处理进度", Source: inbound})
	if err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("回执写入中断")
	if err := database.Callback().Update().Before("gorm:update").Register("test:interrupt_wecomcs_settlement", func(tx *gorm.DB) {
		updates, ok := tx.Statement.Dest.(map[string]any)
		if ok && tx.Statement.Table == (model.MessageHub{}).TableName() && updates["platform_msg_id"] == "accepted-once" {
			tx.AddError(interrupted)
		}
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":0,"service_state":1}`)
		case "/cgi-bin/kf/send_msg":
			calls.Add(1)
			fmt.Fprint(w, `{"errcode":0,"msgid":"accepted-once"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	if sent, err := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, stale.Content, inbound, nil); !sent || !errors.Is(err, interrupted) {
		t.Fatalf("平台应已受理且本地结算中断，发送 %v，错误 %v", sent, err)
	}
	if err := svc.messageHubRepo.ReserveWeComCSReply(ctx, stale, func(*model.MessageHub, int64) error { return nil }); !errors.Is(err, repository.ErrWeComCSReplyClaimed) {
		t.Fatalf("旧任务不能再次预占，错误 %v", err)
	}
	if _, err := lifecycle.Settle(ctx, stale, &OutboundResult{}, errors.New("旧任务失败")); !errors.Is(err, repository.ErrWeComCSReplyClaimed) {
		t.Fatalf("旧任务不能释放他人的预占，错误 %v", err)
	}
	releaseReplyClaimForTest(t, guard)
	sent, err := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, stale.Content, inbound, nil)
	if sent || err == nil || calls.Load() != 1 {
		t.Fatalf("缓存丢失后禁止重发，平台调用 %d，发送 %v，错误 %v", calls.Load(), sent, err)
	}
	row := readOutboundParityRow(t, database, ChannelWeComCS, correlationID)
	count, err := svc.messageHubRepo.CountWeComCSRepliesSince(ctx, accountID, buyer, inbound.SentAt)
	if err != nil || count != 1 || row.Status != OutboundStatusPending || row.Extra[repository.WeComCSReplyReservation] == nil {
		t.Fatalf("中断后应保留预占，状态 %s，计数 %d，错误 %v", row.Status, count, err)
	}
}

func TestWeComCSOutboundClaimAndSettlement(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	account := &model.WeComCSAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(account.ID)
	var calls atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":0,"service_state":1}`)
		case "/cgi-bin/kf/send_msg":
			var request wecomcs.SendMsgReq
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			calls.Add(1)
			count, err := svc.messageHubRepo.CountWeComCSRepliesSince(ctx, accountID, request.Touser, time.Now().Add(-time.Hour))
			if err != nil || count != 1 {
				t.Errorf("%s 发送时应已占用一条额度，实际 %d，错误 %v", request.Touser, count, err)
			}
			switch request.Touser {
			case "rejected":
				fmt.Fprint(w, `{"errcode":95001,"errmsg":"reject"}`)
			case "unknown":
				fmt.Fprint(w, `{"errcode":0}`)
			default:
				fmt.Fprintf(w, `{"errcode":0,"msgid":"%s-ok"}`, request.Touser)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	const eventID = "shared-id"
	releaseReplyClaimForTest(t, eventID)
	for _, buyer := range []string{"first", "second", "rejected", "unknown"} {
		inbound := seedInboundHub(t, database, model.ChannelWeComCS, accountID, buyer, eventID)
		releaseReplyClaimForTest(t, tracing.BusinessTurnID(inbound.TenantID, model.ChannelWeComCS, accountID, buyer, eventID))
		payload, _ := replyFor(model.ChannelWeComCS, eventID, buyer, buyer)
		sent, err := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, "处理进度", inbound, nil)
		wantSent := buyer == "first" || buyer == "second"
		if sent != wantSent || (err == nil) != wantSent || payload.EventID != eventID {
			t.Errorf("%s 独立认领结果错误，发送 %v，错误 %v，消息 ID %s", buyer, sent, err, payload.EventID)
		}
		if wantSent {
			svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, "重复投递", inbound, nil)
		}
		wantCount := int64(1)
		if buyer == "rejected" {
			wantCount = 0
		}
		if count, err := svc.messageHubRepo.CountWeComCSRepliesSince(ctx, accountID, buyer, inbound.SentAt); err != nil || count != wantCount {
			t.Errorf("%s 结算后计费应为 %d，实际 %d，错误 %v", buyer, wantCount, count, err)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("四个客户的消息 ID 相同，平台收到 %d 次发送", calls.Load())
	}
}

func TestWeComCSConcurrentLastReply(t *testing.T) {
	quietHoursOffForTest(t)
	svc := acceptanceDB(t)
	ctx := outboundTestContext()
	database := dbutil.GetDB().WithContext(ctx)
	account := &model.WeComCSAccount{AccountName: "support", CorpID: "corp", Secret: "sim", OpenKfID: "kf", Status: 1, AIAgentEnabled: true}
	if err := database.Create(account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := fmt.Sprint(account.ID)
	const buyer = "last-slot-buyer"
	first := seedInboundHub(t, database, model.ChannelWeComCS, accountID, buyer, "question-one")
	second := seedInboundHub(t, database, model.ChannelWeComCS, accountID, buyer, "question-two")
	releaseReplyClaimForTest(t, first.MsgID, second.MsgID)
	releaseReplyClaimForTest(t, tracing.BusinessTurnID(first.TenantID, model.ChannelWeComCS, accountID, buyer, first.MsgID), tracing.BusinessTurnID(second.TenantID, model.ChannelWeComCS, accountID, buyer, second.MsgID))
	for index := range 4 {
		row := &model.MessageHub{Platform: model.ChannelWeComCS, AccountID: accountID, ConversationID: buyer, ReceiverID: buyer, MsgID: fmt.Sprint(index), MsgType: "text", Direction: "outbound", SentAt: time.Now(), Status: OutboundStatusSent}
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var calls atomic.Int32
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			fmt.Fprint(w, `{"errcode":0,"access_token":"sim"}`)
		case "/cgi-bin/kf/service_state/get":
			fmt.Fprint(w, `{"errcode":0,"service_state":1}`)
		case "/cgi-bin/kf/send_msg":
			number := calls.Add(1)
			started <- struct{}{}
			<-release
			fmt.Fprintf(w, `{"errcode":0,"msgid":"accepted-%d"}`, number)
		default:
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	svc.SetWeComCSClientFactoryForTest(func() *wecomcs.Client { return wecomcs.NewClient(core.WithBaseURL(platform.URL)) })
	type outcome struct {
		sent bool
		err  error
	}
	results := make(chan outcome, 2)
	send := func(inbound *model.MessageHub, content string) {
		payload, _ := replyFor(model.ChannelWeComCS, inbound.MsgID, buyer, buyer)
		sent, err := svc.sendOutbound(ctx, ChannelWeComCS, accountID, payload, content, inbound, nil)
		results <- outcome{sent, err}
	}
	go send(first, "上午九点开门")
	select {
	case <-started:
	case result := <-results:
		close(release)
		t.Fatalf("首次回复未到达平台 %v", result.err)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("等待首次回复超时")
	}
	go send(second, "晚上八点关门")
	var completed []outcome
	select {
	case <-started:
	case result := <-results:
		completed = append(completed, result)
	case <-time.After(5 * time.Second):
		t.Error("第二次回复未在首条发送期间完成额度判断")
	}
	close(release)
	for len(completed) < 2 {
		completed = append(completed, <-results)
	}
	accepted, denied := 0, 0
	for _, result := range completed {
		if result.sent && result.err == nil {
			accepted++
		} else if failure := AsChannelError(result.err); failure != nil && failure.Category == CategoryQuotaExhausted && !failure.Retryable {
			denied++
		}
	}
	count, err := svc.messageHubRepo.CountWeComCSRepliesSince(ctx, accountID, buyer, second.SentAt)
	if err != nil || count != 5 || accepted != 1 || denied != 1 || calls.Load() != 1 {
		t.Fatalf("最后一个名额应只发送一次，平台请求 %d，成功 %d，额度拒绝 %d，已计费回复 %d，错误 %v", calls.Load(), accepted, denied, count, err)
	}
}

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func trustedAnalysisEvent(id string) *model.MessageEvent {
	now := time.Now()
	return &model.MessageEvent{
		EventID: id, GroupCode: "qq", ConversationID: "peer-7", SenderID: "peer-7",
		SenderType: "customer", Content: "需要采购设备 " + id, MsgType: model.MsgTypeText,
		Timestamp: now, OccurredAt: now,
		Extra: map[string]any{"account_id": "41", "account_namespace": AccountNamespacePlatform,
			"analysis_eligible": true, "analysis_account_id": "999", "bridge_lead_eligible": true,
			"turn_id": "client-turn", "answer_attempt": "client-attempt"},
	}
}

func trustedAnalysisGate(enabled bool, calls *int) *AccountMessageGate {
	return &AccountMessageGate{resolve: func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		*calls++
		if scope.Namespace != AccountNamespacePlatform || scope.GroupCode != "qq" || scope.AccountID != "41" {
			return nil, ErrChannelIdentityInvalid
		}
		return &model.ChannelAccount{ID: 91, TenantID: tenant.WriteTenantID(ctx), Status: 1,
			PrivateLeadEnabled: enabled, GroupLeadEnabled: enabled,
			PrivateLeadMessageThreshold: 2, GroupLeadMessageThreshold: 2, LeadMiningAgentID: uintPtr(9)}, nil
	}}
}

func requireTrustedAnalysisMarker(t *testing.T, stored model.MessageHub, eligible bool) {
	t.Helper()
	if eligible {
		if stored.Extra["analysis_eligible"] != true || stored.Extra["analysis_account_id"] != "91" {
			t.Fatalf("可信实时消息应绑定规范账号91，实际 extra=%+v", stored.Extra)
		}
		return
	}
	for _, key := range []string{"analysis_eligible", "analysis_account_id"} {
		if value, ok := stored.Extra[key]; ok {
			t.Fatalf("不合格消息不得保留 %s，实际 %v", key, value)
		}
	}
}

func TestIngressTrustedAnalysis_StripsForgedPersistenceMarkers(t *testing.T) {
	for _, path := range []string{"untrusted", "untrusted-outbound", "history-inbound", "history-outbound"} {
		t.Run(path, func(t *testing.T) {
			database := setupInboxTestDB(t)
			ctx := tenant.OnlyTenant(context.Background(), 701)
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database)}
			event := trustedAnalysisEvent("forged-" + path)
			var err error
			if strings.HasPrefix(path, "untrusted") {
				if path == "untrusted-outbound" {
					event.SenderType = "self"
					event.Extra["status"] = "pending"
				}
				err = svc.persistMessage(ctx, event)
			} else {
				direction := "inbound"
				if path == "history-outbound" {
					direction, event.SenderType = "outbound", "self"
					event.Extra["status"] = "pending"
				}
				err = svc.PersistBridgeHistory(ctx, event, direction)
			}
			if err != nil {
				t.Fatal(err)
			}
			var stored model.MessageHub
			if err := database.WithContext(ctx).Where("msg_id = ?", event.EventID).First(&stored).Error; err != nil {
				t.Fatal(err)
			}
			requireTrustedAnalysisMarker(t, stored, false)
			wantStatus := "received"
			if strings.HasSuffix(path, "-outbound") {
				wantStatus = "delivered"
			}
			if stored.Status != wantStatus {
				t.Fatalf("入站与历史留痕状态不得受客户端status控制，实际 %s，期望 %s", stored.Status, wantStatus)
			}
			if strings.HasPrefix(path, "history") {
				for _, key := range []string{"bridge_lead_eligible", "turn_id", "answer_attempt"} {
					if _, ok := stored.Extra[key]; ok {
						t.Errorf("历史消息不得保留客户端 %s", key)
					}
				}
				if stored.BridgeLeadEligible || stored.Status == "pending" {
					t.Fatalf("历史消息不得取得实时资格或成为待发，实际 %+v", stored)
				}
			}
		})
	}
}

func TestIngressTrustedAnalysis_QualifiedArrivalPolicy(t *testing.T) {
	database := setupInboxTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), 701)
	for index, tc := range []struct {
		name     string
		mutate   func(*model.MessageEvent)
		gateMode string
		eligible bool
		anchor   bool
	}{
		{name: "live", eligible: true},
		{name: "group", eligible: true, mutate: func(e *model.MessageEvent) { e.IsGroup, e.GroupID = true, "group-7" }},
		{name: "off", gateMode: "off"},
		{name: "gate-error", gateMode: "error"},
		{name: "foreign-account", gateMode: "foreign"},
		{name: "nontext", mutate: func(e *model.MessageEvent) { e.MsgType = "image" }},
		{name: "outbound", mutate: func(e *model.MessageEvent) { e.SenderType = "self" }},
		{name: "ai", mutate: func(e *model.MessageEvent) { e.IsAIReply = true }},
		{name: "system", mutate: func(e *model.MessageEvent) { e.SenderType = "system" }},
		{name: "platform-notice", mutate: func(e *model.MessageEvent) { e.Content = "暂不支持该消息类型，请到手机端查看" }},
		{name: "blank", mutate: func(e *model.MessageEvent) { e.Content = "  \n " }},
		{name: "direction-unknown", mutate: func(e *model.MessageEvent) { e.Extra["direction_observed"] = "unknown" }},
		{name: "old-occurred", eligible: true, mutate: func(e *model.MessageEvent) { e.OccurredAt = time.Now().Add(-time.Hour) }},
		{name: "beyond-analysis-window", mutate: func(e *model.MessageEvent) { e.OccurredAt = time.Now().Add(-8 * 24 * time.Hour) }},
		{name: "future-occurred", mutate: func(e *model.MessageEvent) { e.OccurredAt = time.Now().Add(time.Hour) }},
		{name: "no-time", mutate: func(e *model.MessageEvent) { e.OccurredAt, e.Timestamp = time.Time{}, time.Time{} }},
		{name: "untrusted-time", mutate: func(e *model.MessageEvent) { e.Extra["time_untrusted"] = true }},
		{name: "no-group-visibility", mutate: func(e *model.MessageEvent) { e.IsGroup = true }},
		{name: "history", mutate: func(e *model.MessageEvent) { e.Extra["bridge"], e.Extra["history_only"] = true, true }},
		{name: "sagex-notification", eligible: true, mutate: func(e *model.MessageEvent) {
			e.Extra["sagex"], e.Extra["ctx.sagex"], e.Extra["ctx.source_package"] = true, true, "com.tencent.mobileqq"
		}},
		{name: "backfill", mutate: func(e *model.MessageEvent) { e.Extra["backfill"] = true }},
		{name: "backfill-behind-anchor", anchor: true, mutate: func(e *model.MessageEvent) {
			e.OccurredAt, e.Timestamp = time.Now().Add(-time.Minute), time.Now().Add(-time.Minute)
		}},
		{name: "no-event", mutate: func(e *model.MessageEvent) { e.EventID = "" }},
		{name: "sender-control", mutate: func(e *model.MessageEvent) { e.SenderID = "peer\u0011bad" }},
		{name: "sender-padded", mutate: func(e *model.MessageEvent) { e.SenderID = " peer-7 " }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			gate := trustedAnalysisGate(tc.gateMode != "off", &calls)
			if tc.gateMode == "error" || tc.gateMode == "foreign" {
				gate.resolve = func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
					calls++
					if tc.gateMode == "error" {
						return nil, errors.New("policy lookup unavailable")
					}
					return &model.ChannelAccount{ID: 91, TenantID: 702}, nil
				}
			}
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database),
				leadDiscoverySvc: &LeadDiscoveryService{gate: gate}}
			event := trustedAnalysisEvent(fmt.Sprintf("qualified-%d", index))
			event.ConversationID = fmt.Sprintf("peer-%d", index)
			if tc.mutate != nil {
				tc.mutate(event)
			}
			if tc.anchor {
				if err := database.WithContext(ctx).Create(&model.MessageHub{
					TenantID: 701, GroupCode: event.GroupCode, AccountID: "41", ConversationID: event.ConversationID,
					MsgID: event.EventID + "-anchor", Direction: "inbound", Status: "received", Content: "后续已存消息", SentAt: time.Now(),
				}).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
				t.Fatalf("合法消息即使分析关闭也应落库，实际 %v", err)
			}
			var stored model.MessageHub
			if err := database.WithContext(ctx).Where("conversation_id = ?", event.ConversationID).Order("id DESC").First(&stored).Error; err != nil {
				t.Fatal(err)
			}
			requireTrustedAnalysisMarker(t, stored, tc.eligible)
			if tc.eligible && calls != 1 {
				t.Fatalf("到达时应只读取一次账号策略，实际 %d", calls)
			}
		})
	}
}

func TestIngressTrustedAnalysis_PersistedRoutesAndReplay(t *testing.T) {
	for _, route := range []string{"single", "batch", "single-inbox", "batch-inbox"} {
		t.Run(route, func(t *testing.T) {
			database := setupInboxTestDB(t)
			ctx := WithChannelOwnedAITrigger(tenant.OnlyTenant(context.Background(), 701))
			enabled, calls := true, 0
			gate := trustedAnalysisGate(true, &calls)
			resolve := gate.resolve
			gate.resolve = func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
				account, err := resolve(ctx, scope)
				account.PrivateLeadEnabled = enabled
				return account, err
			}
			svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database),
				leadDiscoverySvc: &LeadDiscoveryService{gate: gate}}
			if strings.HasSuffix(route, "-inbox") {
				svc.inboxSvc = &InboxService{inboxRepo: repository.NewInboxConversationRepositoryWithDB(database)}
			}
			ingest := func(event *model.MessageEvent) *InboxIngressResult {
				t.Helper()
				if strings.HasPrefix(route, "single") {
					result, err := svc.HandleIngressMessage(ctx, event)
					if err != nil || result == nil || !result.Accepted {
						t.Fatalf("实时入口应持久化，实际 %+v err=%v", result, err)
					}
					return result
				}
				result, err := svc.HandleIngressBatch(ctx, []*model.MessageEvent{event})
				if err != nil || result == nil || len(result.PerEvent) != 1 || !result.PerEvent[0].Accepted {
					t.Fatalf("批入口应持久化，实际 %+v err=%v", result, err)
				}
				return result.PerEvent[0]
			}
			read := func(id string, eligible bool) model.MessageHub {
				t.Helper()
				var stored model.MessageHub
				if err := database.WithContext(ctx).Where("msg_id = ?", id).First(&stored).Error; err != nil {
					t.Fatal(err)
				}
				requireTrustedAnalysisMarker(t, stored, eligible)
				if stored.Status != "received" {
					t.Fatalf("实时客户消息必须保持received，实际 %s", stored.Status)
				}
				return stored
			}
			ingest(trustedAnalysisEvent("live-event"))
			before := read("live-event", true)
			enabled = false
			if result := ingest(trustedAnalysisEvent("live-event")); !result.Duplicate {
				t.Fatalf("实时重放应幂等，实际 %+v", result)
			}
			if err := svc.PersistBridgeHistory(ctx, trustedAnalysisEvent("live-event"), "inbound"); err != nil {
				t.Fatal(err)
			}
			after := read("live-event", true)
			if before.ID != after.ID || before.Status != after.Status {
				t.Fatalf("历史回放不得改写实时事实，前=%+v 后=%+v", before, after)
			}
			ingest(trustedAnalysisEvent("off-event"))
			read("off-event", false)
			enabled = true
			ingest(trustedAnalysisEvent("off-event"))
			read("off-event", false)
			if err := svc.PersistBridgeHistory(ctx, trustedAnalysisEvent("history-event"), "inbound"); err != nil {
				t.Fatal(err)
			}
			ingest(trustedAnalysisEvent("history-event"))
			read("history-event", false)
			unknownTime := trustedAnalysisEvent("unknown-time-event")
			unknownTime.OccurredAt, unknownTime.Timestamp = time.Time{}, time.Time{}
			ingest(unknownTime)
			read("unknown-time-event", false)
			timestampOnly := trustedAnalysisEvent("timestamp-only-event")
			timestampOnly.OccurredAt = time.Time{}
			ingest(timestampOnly)
			read("timestamp-only-event", true)
			missingIdentity := trustedAnalysisEvent("")
			missingIdentity.Extra["event_id_untrusted"] = false
			if err := svc.NormalizeEvent(ctx, missingIdentity); err != nil {
				t.Fatal(err)
			}
			ingest(missingIdentity)
			read(missingIdentity.EventID, false)
			renormalizedTime := trustedAnalysisEvent("renormalized-time-event")
			renormalizedTime.OccurredAt, renormalizedTime.Timestamp = time.Time{}, time.Time{}
			renormalizedTime.Extra["time_untrusted"] = false
			if err := svc.NormalizeEvent(ctx, renormalizedTime); err != nil {
				t.Fatal(err)
			}
			ingest(renormalizedTime)
			read("renormalized-time-event", false)
		})
	}
}

func TestIngressTrustedAnalysis_PolicyReopenReceiptsOnlyNewArrivals(t *testing.T) {
	database := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{},
		&model.InboxAssignment{}, &model.SystemUser{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{})
	ctx := WithChannelOwnedAITrigger(tenant.OnlyTenant(context.Background(), 701))
	enabled, calls := false, 0
	gate := trustedAnalysisGate(true, &calls)
	resolve := gate.resolve
	gate.resolve = func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		account, err := resolve(ctx, scope)
		if account != nil {
			account.PrivateLeadEnabled = enabled
		}
		return account, err
	}
	svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database),
		leadDiscoverySvc: &LeadDiscoveryService{gate: gate}}
	receipts := repository.NewLeadAnalysisCycleRepositoryWithDB(database)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: AccountNamespacePlatform,
		AccountID: "41", ConversationID: "peer-7", Module: "lead"}
	read := func(id string) model.MessageHub {
		t.Helper()
		var stored model.MessageHub
		if err := database.WithContext(ctx).Where("msg_id = ?", id).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		return stored
	}
	ingest := func(id string) {
		t.Helper()
		if result, err := svc.HandleIngressMessage(ctx, trustedAnalysisEvent(id)); err != nil || result == nil || !result.Accepted {
			t.Fatalf("真实入站应成功持久化，实际 %+v err=%v", result, err)
		}
	}
	ingest("off-period")
	if err := svc.PersistBridgeHistory(ctx, trustedAnalysisEvent("history-period"), "inbound"); err != nil {
		t.Fatal(err)
	}
	enabled = true
	for _, id := range []string{"off-period", "history-period"} {
		ingest(id)
		stored := read(id)
		requireTrustedAnalysisMarker(t, stored, false)
		if err := receipts.Register(ctx, identity, int64(stored.ID)); !errors.Is(err, repository.ErrLeadAnalysisIdentity) {
			t.Fatalf("开启后旧消息仍不得登记分析收据，实际 id=%s err=%v", id, err)
		}
	}
	liveIDs := make(map[int64]bool)
	for _, id := range []string{"new-live-1", "new-live-2"} {
		ingest(id)
		stored := read(id)
		requireTrustedAnalysisMarker(t, stored, true)
		if err := receipts.Register(ctx, identity, int64(stored.ID)); err != nil {
			t.Fatal(err)
		}
		liveIDs[int64(stored.ID)] = true
	}
	ingest("new-live-1")
	if err := svc.PersistBridgeHistory(ctx, trustedAnalysisEvent("new-live-1"), "inbound"); err != nil {
		t.Fatal(err)
	}
	stored := read("new-live-1")
	requireTrustedAnalysisMarker(t, stored, true)
	if err := receipts.Register(ctx, identity, int64(stored.ID)); err != nil {
		t.Fatal(err)
	}
	var rows []model.LeadAnalysisReceipt
	if err := database.WithContext(ctx).Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatalf("重开后仅两条新消息累计收据，实际 %+v err=%v", rows, err)
	}
	for _, row := range rows {
		if !liveIDs[row.HubID] {
			t.Fatalf("分析收据混入了历史或关闭期消息，实际 %+v", row)
		}
	}
}

func TestIngressTrustedAnalysis_GroupReceiptsUseCanonicalGroupIdentity(t *testing.T) {
	database := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{},
		&model.InboxAssignment{}, &model.SystemUser{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{})
	ctx := tenant.OnlyTenant(context.Background(), 701)
	calls := 0
	svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database),
		leadDiscoverySvc: &LeadDiscoveryService{gate: trustedAnalysisGate(true, &calls)}}
	receipts := repository.NewLeadAnalysisCycleRepositoryWithDB(database)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: AccountNamespacePlatform,
		AccountID: "41", IsGroup: true, ConversationID: "group-7", Module: "lead"}
	for _, sender := range []string{"member-A", "member-B"} {
		event := trustedAnalysisEvent("receipt-" + sender)
		event.IsGroup, event.GroupID, event.SenderID, event.ConversationID = true, "group-7", sender, sender+"-conversation"
		if result, err := svc.HandleIngressBatch(ctx, []*model.MessageEvent{event}); err != nil || result == nil || !result.PerEvent[0].Accepted {
			t.Fatalf("群实时入口应成功落库，实际 %+v err=%v", result, err)
		}
		var stored model.MessageHub
		if err := database.WithContext(ctx).Where("msg_id = ?", event.EventID).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		requireTrustedAnalysisMarker(t, stored, true)
		wrong := identity
		wrong.CanonicalAccountID = 41
		if err := receipts.Register(ctx, wrong, int64(stored.ID)); !errors.Is(err, repository.ErrLeadAnalysisIdentity) {
			t.Fatalf("外部账号41不能冒充规范账号，实际 %v", err)
		}
		wrong = identity
		wrong.Namespace = AccountNamespaceChannel
		if err := receipts.Register(ctx, wrong, int64(stored.ID)); !errors.Is(err, repository.ErrLeadAnalysisIdentity) {
			t.Fatalf("收据必须匹配来源命名空间，实际 %v", err)
		}
		wrong = identity
		wrong.ConversationID = event.ConversationID
		if err := receipts.Register(ctx, wrong, int64(stored.ID)); !errors.Is(err, repository.ErrLeadAnalysisIdentity) {
			t.Fatalf("群收据不得使用成员会话ID，实际 %v", err)
		}
		if err := receipts.Register(ctx, identity, int64(stored.ID)); err != nil {
			t.Fatalf("持久化来源资格应被收据验证接受，实际 %v", err)
		}
	}
	var scopes []model.LeadAnalysisScope
	if err := database.WithContext(ctx).Find(&scopes).Error; err != nil || len(scopes) != 1 || scopes[0].CanonicalAccountID != 91 || scopes[0].ConversationID != "group-7" {
		t.Fatalf("同群不同成员应共享规范账号91的同一计数范围，实际 %+v err=%v", scopes, err)
	}
	var rows []model.LeadAnalysisReceipt
	if err := database.WithContext(ctx).Find(&rows).Error; err != nil || len(rows) != 2 || rows[0].ScopeID != rows[1].ScopeID {
		t.Fatalf("两条真实群消息应分别登记到同一范围，实际 %+v err=%v", rows, err)
	}
}

func TestIngressTrustedAnalysis_OutboundAnchorDoesNotMarkBackfill(t *testing.T) {
	database := setupInboxTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), 701)
	calls := 0
	svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(database),
		leadDiscoverySvc: &LeadDiscoveryService{gate: trustedAnalysisGate(true, &calls)}}
	event := trustedAnalysisEvent("outbound-anchor-live")
	event.OccurredAt = time.Now().Add(-time.Minute)
	event.Timestamp = event.OccurredAt
	if err := database.WithContext(ctx).Create(&model.MessageHub{
		TenantID: 701, GroupCode: event.GroupCode, AccountID: "41", ConversationID: event.ConversationID,
		MsgID: "outbound-placeholder-anchor", Direction: "outbound", Status: "sent", Content: "",
		SentAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
		t.Fatalf("出站锚点不得阻断实时入站：%v", err)
	}
	var stored model.MessageHub
	if err := database.WithContext(ctx).Where("msg_id = ?", event.EventID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	requireTrustedAnalysisMarker(t, stored, true)
}

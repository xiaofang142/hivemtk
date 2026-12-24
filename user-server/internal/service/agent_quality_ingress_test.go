package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func qualityIngressFixture(t *testing.T, inbox bool) (context.Context, *gorm.DB, *InboxIngressService) {
	t.Helper()
	ctx := WithChannelOwnedAITrigger(tenant.OnlyTenant(context.Background(), 701))
	database := inboundfixture.NewTestDB(t, &model.InboxConversation{}).WithContext(ctx)
	for _, row := range []any{
		&model.Channel{ID: 8, TenantID: 701, Code: "qq", Name: "qq", Enabled: true},
		&model.ChannelAccount{ID: 91, TenantID: 701, GroupCode: "sagex", IdentifyCode: "qa-source", Status: 1, DataScope: "{}", PrivateLeadEnabled: true, LeadMiningAgentID: uintPtr(9), PrivateProfileEnabled: true, CustomerProfileAgentID: uintPtr(10)},
		&model.PlatformChannelAccount{TenantID: 701, GroupCode: "qq", PlatformAccountID: 41, ChannelAccountID: 91},
		&model.AgentQualityPolicy{TenantID: 701, GroupCode: "qq", AccountID: 91, Module: "lead", AgentID: 9, Version: 4, Mode: "paused", IsCurrent: true},
	} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	ingress := NewInboxIngressService()
	ingress.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
	ingress.leadDiscoverySvc = &LeadDiscoveryService{gate: trustedAnalysisGate(true, &calls)}
	if inbox {
		ingress.inboxSvc = &InboxService{inboxRepo: repository.NewInboxConversationRepositoryWithDB(database)}
	}
	return ctx, database, ingress
}

func TestAgentQualityIngressFreezesEachModule(t *testing.T) {
	for _, path := range []string{"hub", "inbox"} {
		t.Run(path, func(t *testing.T) {
			ctx, database, ingress := qualityIngressFixture(t, path == "inbox")
			event := trustedAnalysisEvent("quality-" + path)
			if err := ingress.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
				t.Fatal(err)
			}
			var hub model.MessageHub
			if err := database.Where("msg_id = ?", event.EventID).First(&hub).Error; err != nil {
				t.Fatal(err)
			}
			if err := database.Model(&model.ChannelAccount{}).Where("id = ?", 91).Update("status", 0).Error; err != nil {
				t.Fatal(err)
			}
			if err := ingress.persistMessageWithLeadEligibility(ctx, event, true); err != nil {
				t.Fatal(err)
			}
			var receipts []model.AgentQualityReceipt
			if err := database.Order("module").Find(&receipts).Error; err != nil || len(receipts) != 3 {
				t.Fatalf("重复入站后收据数 %d: %v", len(receipts), err)
			}
			for _, receipt := range receipts {
				if receipt.HubID != hub.ID || receipt.AccountID != 91 || !receipt.ReceivedAt.Equal(hub.CreatedAt) || receipt.FirstCompletedAt != nil {
					t.Fatalf("首次入站快照不一致: %+v", receipt)
				}
			}
			lead, profile, reply := receipts[0], receipts[1], receipts[2]
			if lead.Module != "lead" || lead.PolicyVersion != 4 || lead.Eligibility != "eligible" || lead.InitialPartition != "review" || lead.Reason != "paused" || profile.Module != "profile" || profile.Eligibility != "eligible" || profile.Partition != "fresh" || profile.Mode != "observe" || reply.Module != "reply" || reply.Eligibility != "excluded" {
				t.Fatalf("三模块资格错误: %+v", receipts)
			}
		})
	}
}

func TestAgentQualityIngressFailureRollsBack(t *testing.T) {
	for _, path := range []string{"hub", "inbox"} {
		for failure, statement := range map[string]string{
			"receipt": "ALTER TABLE agent_quality_receipts ADD CONSTRAINT reject_profile CHECK (module <> 'profile')",
			"policy":  "ALTER TABLE agent_quality_policies RENAME COLUMN is_current TO unavailable_current",
		} {
			t.Run(path+"/"+failure, func(t *testing.T) {
				ctx, database, ingress := qualityIngressFixture(t, path == "inbox")
				database = database.Begin()
				t.Cleanup(func() { database.Rollback() })
				ingress.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
				if err := database.Exec(statement).Error; err != nil {
					t.Fatal(err)
				}
				if err := ingress.persistMessageWithLeadEligibility(ctx, trustedAnalysisEvent("failure-"+path), true); err == nil {
					t.Fatal("读取策略或写入收据失败却提交消息")
				}
				for _, row := range []any{&model.MessageHub{}, &model.InboxConversation{}, &model.AgentQualityReceipt{}} {
					var count int64
					if err := database.Model(row).Count(&count).Error; err != nil || count != 0 {
						t.Fatalf("%T 回滚后剩余 %d: %v", row, count, err)
					}
				}
			})
		}
	}
}

func TestAgentQualityIngressHistoryAndUnmappedAccount(t *testing.T) {
	ctx, database, ingress := qualityIngressFixture(t, false)
	history := trustedAnalysisEvent("bridge-history")
	history.Extra["account_id"] = "55"
	if err := ingress.PersistBridgeHistory(ctx, history, "inbound"); err != nil {
		t.Fatal(err)
	}
	outbound := trustedAnalysisEvent("outbound-history")
	outbound.SenderType = "self"
	if err := ingress.PersistBridgeHistory(ctx, outbound, "outbound"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"unmapped", "identified", "late"} {
		event := trustedAnalysisEvent(id)
		event.Extra["account_id"] = "91"
		if id != "unmapped" {
			event.Extra["account_namespace"], event.Extra["account_id"] = AccountNamespaceChannel, "qa-source"
		}
		if id == "late" {
			event.Timestamp, event.OccurredAt = time.Now().Add(-time.Hour), time.Now().Add(-time.Hour)
		}
		if err := ingress.persistMessage(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	var receipts []model.AgentQualityReceipt
	if err := database.Order("hub_id, module").Find(&receipts).Error; err != nil || len(receipts) != 12 {
		t.Fatalf("应只登记四条入站: %d %v", len(receipts), err)
	}
	for index, receipt := range receipts {
		switch index / 3 {
		case 0, 3:
			if receipt.InitialPartition != "history" || receipt.Partition != "history" || receipt.Eligibility != "excluded" {
				t.Fatalf("补录误计: %+v", receipt)
			}
		case 1:
			if receipt.AccountID != 0 || receipt.Eligibility != "unknown" || receipt.Partition != "review" {
				t.Fatalf("不得把平台账号当作同号渠道账号: %+v", receipt)
			}
		case 2:
			if receipt.AccountID != 91 || receipt.Module == "lead" && receipt.Eligibility != "excluded" {
				t.Fatalf("渠道账号或可信来源错误: %+v", receipt)
			}
		}
	}
	var mappings int64
	if err := database.Model(&model.PlatformChannelAccount{}).Count(&mappings).Error; err != nil || mappings != 1 {
		t.Fatalf("观察路径创建了账号映射: %d %v", mappings, err)
	}
}

func TestAgentQualityIngressTenantBoundary(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		mode       tenant.Mode
		ctx        context.Context
		wantTenant uint
	}{
		{"offline_default", tenant.ModeOff, context.Background(), tenant.DefaultTenantID},
		{"offline_explicit", tenant.ModeOff, tenant.WithTenantID(context.Background(), 701), 701},
		{"offline_system", tenant.ModeOff, tenant.WithSystemScope(context.Background()), 0},
		{"multi_explicit", tenant.ModeOn, tenant.WithTenantID(context.Background(), 701), 701},
		{"multi_missing", tenant.ModeOn, context.Background(), 0},
		{"multi_system_with_tenant", tenant.ModeOn, tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 701)), 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			_, database, ingress := qualityIngressFixture(t, false)
			previous := tenant.CurrentMode()
			t.Cleanup(func() { tenant.SetMode(previous) })
			tenant.SetMode(scenario.mode)
			ctx := WithChannelOwnedAITrigger(scenario.ctx)
			allTenants := database.WithContext(tenant.WithSystemScope(context.Background()))
			for index, path := range []string{"live", "history"} {
				event := trustedAnalysisEvent(scenario.name + "-" + path)
				var err error
				if path == "live" {
					err = ingress.persistMessage(ctx, event)
				} else {
					_, err = ingress.persistHistoryMessageWithStatus(ctx, event, "inbound")
				}
				if (err != nil) != (scenario.wantTenant == 0) {
					t.Fatalf("%s 期望写入租户 %d，实际错误 %v", path, scenario.wantTenant, err)
				}
				wantHubs := index + 1
				if scenario.wantTenant == 0 {
					wantHubs = 0
				}
				var hubs []model.MessageHub
				if err := allTenants.Order("id").Find(&hubs).Error; err != nil || len(hubs) != wantHubs {
					t.Fatalf("%s 期望 %d 条消息，实际 %d，错误 %v", path, wantHubs, len(hubs), err)
				}
				var receipts []model.AgentQualityReceipt
				if err := allTenants.Order("hub_id, module").Find(&receipts).Error; err != nil || len(receipts) != 3*wantHubs {
					t.Fatalf("%s 期望 %d 份收据，实际 %d，错误 %v", path, 3*wantHubs, len(receipts), err)
				}
				for i, receipt := range receipts {
					hub := hubs[i/3]
					if hub.TenantID != scenario.wantTenant || receipt.TenantID != hub.TenantID || receipt.HubID != hub.ID || !receipt.ReceivedAt.Equal(hub.CreatedAt) {
						t.Fatalf("%s 收据租户或入站时间不匹配，消息 %d 租户 %d，收据 %+v", path, hub.ID, hub.TenantID, receipt)
					}
					if scenario.wantTenant == tenant.DefaultTenantID && receipt.AccountID != 0 || scenario.wantTenant == 701 && receipt.AccountID != 91 {
						t.Fatalf("%s 账号映射越界或丢失，租户 %d，账号 %d", path, receipt.TenantID, receipt.AccountID)
					}
				}
			}
		})
	}
}

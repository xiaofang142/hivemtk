package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

// TestSelectLeadNotifyRoutes_MultiTenantRoutesAllHit 守卫 2026-12-07 线上缺陷：
// 同租户配置了 站内 / 飞书 / 企微 三条 tenant 级路由，原实现只取第一条 enabled 的，
// 恒命中 priority=0 的站内默认路由，导致飞书与企微永远收不到线索通知
// （线上历史 3 条通知全部只落 t18_default）。
func TestSelectLeadNotifyRoutes_MultiTenantRoutesAllHit(t *testing.T) {
	routes := []model.LeadMiningNotifyRoute{
		{ID: 1, RouteID: "t18_default", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelInApp, Enabled: true, Priority: 0},
		{ID: 4, RouteID: "t18_feishu_leads", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelFeishu, Enabled: true, Priority: 5},
		{ID: 3, RouteID: "t18_wecom_leads", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelWeCom, Enabled: true, Priority: 10},
	}
	got := selectLeadNotifyRoutes(routes, 11, "qq")
	if len(got) != 3 {
		t.Fatalf("三条 tenant 级路由都应命中，实际 %d 条: %+v", len(got), got)
	}
	channels := map[string]bool{}
	for _, r := range got {
		channels[r.NotifyChannel] = true
	}
	for _, want := range []string{model.LeadNotifyChannelInApp, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom} {
		if !channels[want] {
			t.Fatalf("通道 %s 未命中，实际 %v", want, channels)
		}
	}
	// priority 升序
	if !(got[0].Priority <= got[1].Priority && got[1].Priority <= got[2].Priority) {
		t.Fatalf("应按 priority 升序返回，实际 %+v", got)
	}
}

// TestSelectLeadNotifyRoutes_AccountScopeWinsSingle 账号级是精确指定，命中即只投它。
func TestSelectLeadNotifyRoutes_AccountScopeWinsSingle(t *testing.T) {
	routes := []model.LeadMiningNotifyRoute{
		{ID: 1, RouteID: "t18_default", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelInApp, Enabled: true, Priority: 0},
		{ID: 9, RouteID: "acc11", Scope: "account", ChannelAccountID: 11, NotifyChannel: model.LeadNotifyChannelWeCom, Enabled: true, Priority: 50},
	}
	got := selectLeadNotifyRoutes(routes, 11, "qq")
	if len(got) != 1 || got[0].RouteID != "acc11" {
		t.Fatalf("账号级命中时应只返回该条，实际 %+v", got)
	}
}

// TestSelectLeadNotifyRoutes_SameChannelDeduped 同通道多条只保留最优，避免重复推送。
func TestSelectLeadNotifyRoutes_SameChannelDeduped(t *testing.T) {
	routes := []model.LeadMiningNotifyRoute{
		{ID: 1, RouteID: "fs-a", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelFeishu, Enabled: true, Priority: 5},
		{ID: 2, RouteID: "fs-b", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelFeishu, Enabled: true, Priority: 2},
		{ID: 3, RouteID: "wc-a", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelWeCom, Enabled: true, Priority: 8},
	}
	got := selectLeadNotifyRoutes(routes, 11, "qq")
	if len(got) != 2 {
		t.Fatalf("飞书应去重为 1 条 + 企微 1 条 = 2，实际 %d: %+v", len(got), got)
	}
	if got[0].RouteID != "fs-b" {
		t.Fatalf("飞书应保留 priority 更小的 fs-b，实际 %s", got[0].RouteID)
	}
}

// TestSelectLeadNotifyRoutes_DisabledSkipped 停用路由不参与。
func TestSelectLeadNotifyRoutes_DisabledSkipped(t *testing.T) {
	routes := []model.LeadMiningNotifyRoute{
		{ID: 1, RouteID: "off", Scope: "tenant", NotifyChannel: model.LeadNotifyChannelFeishu, Enabled: false, Priority: 0},
	}
	if got := selectLeadNotifyRoutes(routes, 11, "qq"); len(got) != 0 {
		t.Fatalf("停用路由不应命中，实际 %+v", got)
	}
}

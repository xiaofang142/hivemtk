package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestSelectLeadNotifyRoutes_KeepsWeComOverInApp(t *testing.T) {
	routes := []model.LeadMiningNotifyRoute{
		{TenantID: 7, ID: 1, RouteID: "r-inapp", Scope: "tenant", GroupCode: "qq",
			NotifyChannel: model.LeadNotifyChannelInApp, Enabled: true},
		{TenantID: 7, ID: 2, RouteID: "r-wecom", Scope: "tenant", GroupCode: "qq",
			NotifyChannel: model.LeadNotifyChannelWeCom, Target: "4:zhangsan", Enabled: true},
	}
	selected := selectLeadNotifyRoutes(routes, 41, "qq")
	if len(selected) != 2 {
		t.Fatalf("站内与企微是不同通道，两条都应保留；实际 %d 条", len(selected))
	}
	if selected[0].NotifyChannel != model.LeadNotifyChannelInApp || selected[1].NotifyChannel != model.LeadNotifyChannelWeCom {
		t.Fatalf("应按 priority/id 升序返回站内在前、企微在后；实际 %s, %s",
			selected[0].NotifyChannel, selected[1].NotifyChannel)
	}
}

func TestExternalChannels_WeComIsNotFilteredOut(t *testing.T) {
	route := model.LeadMiningNotifyRoute{
		NotifyChannel: model.LeadNotifyChannelWeCom, Target: "4:zhangsan",
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom},
	}
	got := []string{}
	seen := map[string]struct{}{}
	for _, raw := range append([]string{route.NotifyChannel}, []string(route.NotifyTypes)...) {
		channel := normalizeLeadNotifyChannel(raw)
		if channel == model.LeadNotifyChannelInApp {
			continue
		}
		if _, ok := seen[channel]; ok {
			continue
		}
		seen[channel] = struct{}{}
		got = append(got, channel)
	}
	if len(got) != 1 || got[0] != model.LeadNotifyChannelWeCom {
		t.Fatalf("企微必须进入外部投递通道列表，实际 %v", got)
	}
}

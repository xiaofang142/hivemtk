package service

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestSelectLeadNotifyRoutesCanonicalGroupMatchesLegacySourceChannels(t *testing.T) {
	for _, scenario := range []struct {
		source     string
		routeGroup string
	}{
		{source: "douyin", routeGroup: "sagex"},
		{source: "xiaohongshu", routeGroup: "sagex"},
		{source: "personal_wx", routeGroup: "sagex"},
		{source: "qq", routeGroup: "sagex"},
		{source: "weixin", routeGroup: "wechat_official"},
		{source: "wechat", routeGroup: "wechat_official"},
		{source: "wecom", routeGroup: "wecom"},
		{source: "feishu", routeGroup: "feishu"},
		{source: "telegram", routeGroup: "telegram"},
		{source: "wecomcs", routeGroup: "wecomcs"},
	} {
		t.Run(scenario.source+"->"+scenario.routeGroup, func(t *testing.T) {
			route := model.LeadMiningNotifyRoute{
				RouteID: "route-" + scenario.routeGroup, Scope: "account",
				ChannelAccountID: 41, GroupCode: scenario.routeGroup,
				Enabled: true, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu},
			}
			channel := repository.LeadNotifySourceChannelCode(scenario.source)
			selected := selectLeadNotifyRoutes([]model.LeadMiningNotifyRoute{route}, 41, channel)
			if len(selected) != 1 || selected[0].RouteID != route.RouteID {
				t.Fatalf("source=%s route_group=%s selected=%+v", scenario.source, scenario.routeGroup, selected)
			}
			if selected[0].GroupCode != scenario.routeGroup {
				t.Fatalf("selected route group_code=%q want=%q", selected[0].GroupCode, scenario.routeGroup)
			}
		})
	}
}

func TestSelectLeadNotifyRoutesCanonicalGroupRejectsDifferentGroup(t *testing.T) {
	route := model.LeadMiningNotifyRoute{
		RouteID: "wechat-route", Scope: "account", ChannelAccountID: 41,
		GroupCode: "wechat_official", Enabled: true,
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu},
	}
	channel := repository.LeadNotifySourceChannelCode("douyin")
	if selected := selectLeadNotifyRoutes([]model.LeadMiningNotifyRoute{route}, 41, channel); len(selected) != 0 {
		t.Fatalf("douyin must not match wechat_official route: %+v", selected)
	}
}

func TestSelectLeadNotifyRoutesLegacyDisplayRouteMatchesCanonicalSource(t *testing.T) {
	route := model.LeadMiningNotifyRoute{
		RouteID: "legacy-douyin", Scope: "account", ChannelAccountID: 41,
		GroupCode: "抖音", Enabled: true,
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu},
	}
	channel := repository.LeadNotifySourceChannelCode("douyin")
	selected := selectLeadNotifyRoutes([]model.LeadMiningNotifyRoute{route}, 41, channel)
	if len(selected) != 1 || selected[0].RouteID != route.RouteID {
		t.Fatalf("legacy display route should match douyin source: %+v", selected)
	}
}

package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestNotifyRouteReadiness_ReportsMissingTarget(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		Scope: "tenant", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom}, Target: "",
	}
	gaps := notifyRouteReadiness(route)
	if len(gaps) == 0 {
		t.Fatal("企微路由缺 target 必须报缺口")
	}
}

func TestNotifyRouteReadiness_ReportsUnparsableTarget(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		Scope: "tenant", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu}, Target: "all",
	}
	gaps := notifyRouteReadiness(route)
	if len(gaps) == 0 {
		t.Fatal("target 无法解析必须报缺口")
	}
}

func TestNotifyRouteReadiness_ReportsScopeMismatch(t *testing.T) {
	accountScope := &model.LeadMiningNotifyRoute{
		Scope: "account", ChannelAccountID: 0, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp},
	}
	if len(notifyRouteReadiness(accountScope)) == 0 {
		t.Fatal("scope=account 未填 channel_account_id 必须报缺口")
	}

	channelScope := &model.LeadMiningNotifyRoute{
		Scope: "channel", Channel: "", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp},
	}
	if len(notifyRouteReadiness(channelScope)) == 0 {
		t.Fatal("scope=channel 未填 channel 必须报缺口")
	}
}

func TestNotifyRouteReadiness_HealthyRouteHasNoGaps(t *testing.T) {
	cases := []*model.LeadMiningNotifyRoute{
		{Scope: "tenant", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp}, NotifyUserIDs: model.JSONStrings{"26"}},
		{Scope: "tenant", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom}, Target: "4:zhangsan"},
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp}},
	}
	for i, route := range cases {
		if gaps := notifyRouteReadiness(route); len(gaps) != 0 {
			t.Fatalf("第 %d 个健康路由不应报缺口，实得 %v", i, gaps)
		}
	}
}

func TestValidateNotifyRouteSemantics_StillAcceptsRouteWithoutTarget(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom},
	}
	if err := validateNotifyRouteSemantics(route); err != nil {
		t.Fatalf("入库语义只守收件人与通道枚举，不得因缺 target 拒绝：%v", err)
	}
	if len(notifyRouteReadiness(route)) == 0 {
		t.Fatal("缺口必须由读侧 readiness 报出，而不是阻塞入库")
	}
}

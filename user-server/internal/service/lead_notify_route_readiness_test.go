package service

import (
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

func TestNotifyRouteReadiness_ReportsMissingOwner(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		Scope: "account", ChannelAccountID: 7, Target: "52", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom},
	}
	account := &model.ChannelAccount{TenantID: 1, ID: 7, Status: 1, Name: "无负责人账号", OwnerUserIDs: model.JSONStrings{}}
	gaps := notifyRouteReadiness(route, account, nil)
	if len(gaps) == 0 {
		t.Fatal("账号没有负责人必须报缺口：通知无处投递")
	}
}

func TestNotifyRouteReadiness_ReportsMissingChannelIdentity(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		Scope: "account", ChannelAccountID: 7, Target: "52", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu},
	}
	account := &model.ChannelAccount{TenantID: 1, ID: 7, Status: 1, Name: "飞书账号", OwnerUserIDs: model.JSONStrings{"18"}}
	users := map[uint]*model.SystemUser{
		18: {TenantID: 1, ID: 18, RealName: "张三", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "zhangsan"}},
	}
	gaps := notifyRouteReadiness(route, account, users)
	if len(gaps) != 1 || !strings.Contains(gaps[0], "open_id") {
		t.Fatalf("应只报告缺飞书 open_id，实得 %v", gaps)
	}
}

func TestNotifyRouteReadiness_InAppRequiresActiveOwner(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{Scope: "account", ChannelAccountID: 7, NotifyChannel: model.LeadNotifyChannelInApp}
	account := &model.ChannelAccount{TenantID: 1, ID: 7, Status: 1, OwnerUserIDs: model.JSONStrings{"18"}}
	users := map[uint]*model.SystemUser{18: {TenantID: 1, ID: 18, Role: model.SystemUserRoleUser, Status: 1, Enabled: false}}
	if gaps := notifyRouteReadiness(route, account, users); len(gaps) == 0 {
		t.Fatal("站内路由的唯一负责人已停用时不可标为就绪")
	}
}

func TestNotifyRouteReadiness_ChecksOwnerIdentity(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{Scope: "account", ChannelAccountID: 7, NotifyChannel: model.LeadNotifyChannelTelegram, Target: "52"}
	account := &model.ChannelAccount{TenantID: 1, ID: 7, Status: 1, OwnerUserIDs: model.JSONStrings{"18"}}
	users := map[uint]*model.SystemUser{18: {TenantID: 1, ID: 18, Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"telegram": "invalid"}}}
	if gaps := notifyRouteReadiness(route, account, users); len(gaps) != 1 || !strings.Contains(gaps[0], "chat_id") {
		t.Fatalf("旧 TG 路由应提示无效的 chat_id，实得 %v", gaps)
	}
	model.SetSystemUserNotifyIdentity(users[18], model.LeadNotifyChannelTelegram, "-10012345")
	if gaps := notifyRouteReadiness(route, account, users); len(gaps) != 0 {
		t.Fatalf("有效的负数 chat_id 应可投递，实得 %v", gaps)
	}
}

func TestSelectLeadNotifyRoutes_UsesConfiguredTypesWhenLegacyFieldDefaultsToInApp(t *testing.T) {
	routes := []model.LeadMiningNotifyRoute{
		{RouteID: "fs", Scope: "account", GroupCode: "sagex", ChannelAccountID: 41, Enabled: true, NotifyChannel: "in_app", NotifyTypes: model.JSONStrings{"feishu", "in_app"}},
		{RouteID: "tg", Scope: "account", GroupCode: "sagex", ChannelAccountID: 41, Enabled: true, NotifyChannel: "in_app", NotifyTypes: model.JSONStrings{"telegram", "in_app"}, Priority: 1},
	}
	selected := selectLeadNotifyRoutes(routes, 41, "sagex")
	if len(selected) != 2 || selected[0].RouteID != "fs" || selected[1].RouteID != "tg" {
		t.Fatalf("两条不同外部通道的账号路由都应命中，实得 %v", selected)
	}
	if got := strings.Join(leadNotifyTypesForRoute(&selected[0]), ","); got != "feishu,in_app" {
		t.Fatalf("飞书别名应归一并保留优先级高的站内通知，实得 %s", got)
	}
	if got := strings.Join(leadNotifyTypesForRoute(&selected[1]), ","); got != "telegram" {
		t.Fatalf("相同站内通道只应保留一次，实得 %s", got)
	}
}

func TestNotifyRouteReadiness_ReportsScopeMismatch(t *testing.T) {
	accountScope := &model.LeadMiningNotifyRoute{
		Scope: "account", ChannelAccountID: 0, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp},
	}
	if len(notifyRouteReadiness(accountScope, nil, nil)) == 0 {
		t.Fatal("scope=account 未填 channel_account_id 必须报缺口")
	}

	channelScope := &model.LeadMiningNotifyRoute{
		Scope: "channel", GroupCode: "", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp},
	}
	if len(notifyRouteReadiness(channelScope, nil, nil)) == 0 {
		t.Fatal("scope=channel 未填 channel 必须报缺口")
	}
}

func TestNotifyRouteReadiness_HealthyRoutesHaveNoGaps(t *testing.T) {
	account := &model.ChannelAccount{TenantID: 1, ID: 91, Status: 1, Name: "健康账号", OwnerUserIDs: model.JSONStrings{"18"}}
	users := map[uint]*model.SystemUser{
		18: {
			TenantID: 1, ID: 18, RealName: "张三", Role: model.SystemUserRoleUser, Status: 1, Enabled: true,
			NotifyIdentities: model.JSONMap{"wecom": "zhangsan", "feishu": "ou_xxx", "telegram": "778899"},
		},
	}
	cases := []*model.LeadMiningNotifyRoute{
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp}},
		{Scope: "account", ChannelAccountID: 91, Target: "52", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom}},
		{Scope: "account", ChannelAccountID: 91, Target: "52", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu}},
		{Scope: "account", ChannelAccountID: 91, Target: "52", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelTelegram}},
		{Scope: "account", ChannelAccountID: 91, Target: "52", NotifyTypes: model.JSONStrings{
			model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram, model.LeadNotifyChannelInApp,
		}},
	}
	for i, route := range cases {
		if gaps := notifyRouteReadiness(route, account, users); len(gaps) != 0 {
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
	if len(notifyRouteReadiness(route, nil, nil)) == 0 {
		t.Fatal("缺口必须由读侧 readiness 报出，而不是阻塞入库")
	}
}

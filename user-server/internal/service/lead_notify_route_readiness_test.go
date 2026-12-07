package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

// 收件人固定为渠道账号负责人，缺口判据是「负责人本人有没有配这个通道的身份」，
// 不再由路由里的 target 字符串决定。

func TestNotifyRouteReadiness_ReportsMissingOwner(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		Scope: "account", ChannelAccountID: 7, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom},
	}
	account := &model.ChannelAccount{TenantID: 1, ID: 7, Name: "无负责人账号", OwnerUserIDs: model.JSONStrings{}}
	gaps := notifyRouteReadiness(route, account, nil)
	if len(gaps) == 0 {
		t.Fatal("账号没有负责人必须报缺口：通知无处投递")
	}
}

func TestNotifyRouteReadiness_ReportsMissingChannelIdentity(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		Scope: "account", ChannelAccountID: 7, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu},
	}
	account := &model.ChannelAccount{TenantID: 1, ID: 7, Name: "飞书账号", OwnerUserIDs: model.JSONStrings{"18"}}
	users := map[uint]*model.SystemUser{
		18: {ID: 18, RealName: "张三", WeComUserID: "zhangsan"},
	}
	gaps := notifyRouteReadiness(route, account, users)
	if len(gaps) == 0 {
		t.Fatal("负责人缺飞书 open_id 必须报缺口")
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
		Scope: "channel", Channel: "", NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp},
	}
	if len(notifyRouteReadiness(channelScope, nil, nil)) == 0 {
		t.Fatal("scope=channel 未填 channel 必须报缺口")
	}
}

func TestNotifyRouteReadiness_HealthyRoutesHaveNoGaps(t *testing.T) {
	account := &model.ChannelAccount{TenantID: 1, ID: 91, Name: "健康账号", OwnerUserIDs: model.JSONStrings{"18"}}
	users := map[uint]*model.SystemUser{
		18: {
			ID: 18, RealName: "张三",
			WeComUserID: "zhangsan", FeishuOpenID: "ou_xxx", TelegramChatID: "778899",
		},
	}
	cases := []*model.LeadMiningNotifyRoute{
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelInApp}},
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom}},
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu}},
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{model.LeadNotifyChannelTelegram}},
		{Scope: "account", ChannelAccountID: 91, NotifyTypes: model.JSONStrings{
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

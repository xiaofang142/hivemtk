//go:build integration

package service

import (
	"context"
	"encoding/json"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func douyinLeadFeishuRoute(target string) model.LeadMiningNotifyRoute {
	return model.LeadMiningNotifyRoute{
		RouteID: "douyin-owner", Scope: "account", Enabled: true,
		GroupCode: "douyin", ChannelAccountID: 41, AccountID: "41",
		NotifyUserIDs: model.JSONStrings{"12"}, NotifyChannel: model.LeadNotifyChannelFeishu,
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelFeishu}, Target: target,
	}
}

func newLeadRouteDeliveryFixture(t *testing.T, route model.LeadMiningNotifyRoute) (*durableLeadNotifyFixture, ArchiveClueInput) {
	t.Helper()
	fixture := newDurableLeadNotifyFixture(t)
	fixture.ctx = edition.WithContext(fixture.ctx, edition.TypeCustom)
	fixture.svc.clues = nil
	database := fixture.db.WithContext(fixture.ctx)
	require.NoError(t, database.Create(&model.ChannelAccount{
		TenantID: 11, ID: 41, GroupCode: "sagex", Name: "测试来源", IdentifyCode: "cid_lead_route",
		OwnerUserIDs: model.JSONStrings{"12"}, Status: 1, DataScope: "{}",
	}).Error, "创建来源账号失败")
	fixture.addUser(t, 12, 11, true, 1)
	updateLeadRouteUserNotifyIdentity(t, database, 12, "feishu", "ou_current")
	require.NoError(t, database.Create(&[]model.AdapterAccount{
		{TenantID: 11, GroupCode: "feishu", ID: 41, AccountName: "与来源同号的应用", AppID: "app_other", AppSecret: "test_other", Status: 1},
		{TenantID: 11, GroupCode: "feishu", ID: 52, AccountName: "线索通知应用", AppID: "app_leads", AppSecret: "secret_leads", Status: 1},
		{TenantID: 11, GroupCode: "feishu", ID: 53, AccountName: "未配置密钥的应用", AppID: "app_incomplete", Status: 1},
	}).Error, "创建飞书应用失败")
	fixture.addRoute(t, &route)
	return fixture, ArchiveClueInput{
		ClueID: "route-clue", CustomerID: "route-customer", SourceChannel: "douyin", SourceAccountID: "41",
	}
}

func TestLeadRouteDeliveryPolicy_LegacyAccountLabelMatchesChannelCode(t *testing.T) {
	route := douyinLeadFeishuRoute("52:ou_legacy")
	route.GroupCode = "sagex"
	route.NotifyTypes = nil
	fixture, input := newLeadRouteDeliveryFixture(t, route)
	other := route
	other.RouteID, other.ChannelAccountID, other.AccountID = "other-account", 42, "42"
	fixture.addRoute(t, &other)
	stored, err := NewLeadMiningNotifyRouteService().List(fixture.ctx, "抖音", "41")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, route.RouteID, stored[0].RouteID)
	require.Equal(t, "sagex", stored[0].GroupCode, "存量渠道别名查询应命中规范分组路由")
	require.NoError(t, fixture.svc.EnqueueOwner(fixture.ctx, input, input.CustomerID), "按 douyin 选路失败")
	items, err := fixture.svc.ListOutboxByEvent(fixture.ctx, 11, input.ClueID)
	require.NoError(t, err)
	require.Len(t, items, 1, "只应命中来源账号 41 的存量路由")
	require.Equal(t, route.RouteID, items[0].RouteID, "存量显示名不应使账号路由退回站内兜底")
	require.Equal(t, model.LeadNotifyChannelFeishu, items[0].GroupCode)
}

func TestLeadRouteDeliveryPolicy_CreateStoresChannelCodeAndRejectsCrossTenantAccount(t *testing.T) {
	fixture, _ := newLeadRouteDeliveryFixture(t, douyinLeadFeishuRoute("52"))
	routes := NewLeadMiningNotifyRouteService()
	route := douyinLeadFeishuRoute("52")
	route.RouteID, route.GroupCode = "stored-channel", " 抖音 "
	require.NoError(t, routes.Create(fixture.ctx, &route))
	require.Equal(t, "sagex", route.GroupCode)
	other := douyinLeadFeishuRoute("52")
	other.RouteID, other.GroupCode = "other-tenant", ""
	require.Error(t, routes.Create(tenant.OnlyTenant(fixture.ctx, 22), &other), "来源账号不属于当前租户时必须拒绝创建")
	store := repository.NewLeadMiningNotifyRouteRepository()
	for _, channel := range []string{"douyin", "抖音", " DOUYIN_WEB "} {
		matches, err := store.ListByChannelAccount(fixture.ctx, 41, channel)
		require.NoError(t, err)
		require.Len(t, matches, 2, "别名查询不得混入其他租户的通配路由")
		found := false
		for i := range matches {
			if matches[i].RouteID == route.RouteID {
				found = true
				require.Equal(t, "sagex", matches[i].GroupCode)
			}
		}
		require.True(t, found, "别名查询应命中新建路由")
	}
	otherTenantMatches, err := store.ListByChannelAccount(tenant.OnlyTenant(fixture.ctx, 22), 41, "douyin")
	require.NoError(t, err)
	require.Empty(t, otherTenantMatches, "其他租户不得看到本租户路由")
	_, err = store.ListByChannelAccount(context.Background(), 41, "douyin")
	require.ErrorIs(t, err, repository.ErrLeadTenantRequired)
}

func TestLeadRouteDeliveryPolicy_ExplicitSenderAndOwnerAgreeAcrossPaths(t *testing.T) {
	for _, scenario := range []struct{ name, target string }{
		{name: "纯发送账号", target: "52"},
		{name: "带历史身份的发送账号", target: "52:ou_legacy"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, input := newLeadRouteDeliveryFixture(t, douyinLeadFeishuRoute(scenario.target))
			require.NoError(t, fixture.svc.EnqueueOwner(fixture.ctx, input, input.CustomerID))
			require.Zero(t, fixture.sender.count(), "归档阶段只能入队")
			report, err := fixture.worker.RunOnce(fixture.ctx)
			require.NoError(t, err)
			require.Equal(t, 1, report.Delivered, "首次入队应由工作线程交给发送替身")
			require.NoError(t, fixture.svc.EnqueueExternalForClue(fixture.ctx, &model.Clue{
				TenantID: 11, ID: "external-clue", CustomerID: input.CustomerID,
				SourceChannel: input.SourceChannel, SourceAccountID: input.SourceAccountID,
			}), "补发路径应识别同一发送应用")
			require.Len(t, fixture.sender.calls, 2, "两条不同线索应各投递一次")
			for _, sent := range fixture.sender.calls {
				require.Equal(t, model.LeadNotifyChannelFeishu, sent.GroupCode)
				require.Equal(t, uint(52), sent.AccountID, "线索 %s 必须用显式指定的应用", sent.ClueID)
				require.Equal(t, "52:ou_current", sent.Recipient, "线索 %s 应使用员工当前的飞书身份", sent.ClueID)
			}
		})
	}
}

func TestLeadRouteDeliveryPolicy_MissingSenderPreservesInAppOnCommit(t *testing.T) {
	route := douyinLeadFeishuRoute("")
	route.NotifyTypes = append(route.NotifyTypes, model.LeadNotifyChannelInApp)
	fixture, input := newLeadRouteDeliveryFixture(t, route)
	err := repository.NewCustomerRepository().WithTransaction(fixture.ctx, func(ctx context.Context) error {
		return fixture.svc.EnqueueOwner(ctx, input, input.CustomerID)
	})
	require.NoError(t, err, "缺少发送应用时应允许站内意图和缺口记录一起提交")
	items, err := fixture.svc.ListOutboxByEvent(fixture.ctx, 11, input.ClueID)
	require.NoError(t, err)
	require.Len(t, items, 1, "飞书应用与来源账号同号也不能自动选用")
	require.Equal(t, model.LeadNotifyChannelInApp, items[0].GroupCode)
	require.Equal(t, "12", items[0].Recipient)
	require.Equal(t, model.LeadNotifyStatusPending, items[0].Status)
	require.Zero(t, fixture.sender.count(), "归档事务不能同步发送")
	requireMissingLeadRouteSender(t, fixture, input.ClueID, route.RouteID)
}

func TestLeadRouteDeliveryPolicy_SenderMustMatchChannelAndTenant(t *testing.T) {
	route := douyinLeadFeishuRoute("61")
	route.NotifyTypes = append(route.NotifyTypes, model.LeadNotifyChannelInApp)
	fixture, input := newLeadRouteDeliveryFixture(t, route)
	require.NoError(t, fixture.db.WithContext(tenant.OnlyTenant(fixture.ctx, 22)).Create(&model.AdapterAccount{
		TenantID: 22, GroupCode: "feishu", ID: 61, AccountName: "其他租户的飞书应用", AppID: "other_app", AppSecret: "other_secret", Status: 1,
	}).Error)
	require.NoError(t, fixture.db.WithContext(fixture.ctx).Create(&model.AdapterAccount{
		TenantID: 11, GroupCode: "wecom", ID: 61, CorpID: "test_corp", CorpSecret: "test_secret", AgentID: 9, Status: 1,
	}).Error)
	updateLeadRouteUserNotifyIdentity(t, fixture.db.WithContext(fixture.ctx), 12, "wecom", "current_owner")
	wecomRoute := douyinLeadFeishuRoute("61")
	wecomRoute.RouteID = "wecom-owner"
	wecomRoute.NotifyChannel = model.LeadNotifyChannelWeCom
	wecomRoute.NotifyTypes = nil
	fixture.addRoute(t, &wecomRoute)
	require.NoError(t, fixture.svc.EnqueueOwner(fixture.ctx, input, input.CustomerID))
	requireMissingLeadRouteSender(t, fixture, input.ClueID, route.RouteID)
	report, err := fixture.worker.RunOnce(fixture.ctx)
	require.NoError(t, err)
	require.Equal(t, 2, report.Delivered, "只有站内和本租户企微应用可投递")
	sent := make(map[string]string)
	for _, item := range fixture.sender.calls {
		sent[item.GroupCode] = item.Recipient
	}
	require.Equal(t, map[string]string{"in_app": "12", "wecom": "61:current_owner"}, sent)
}

func TestLeadRouteDeliveryPolicy_ExternalClueRejectsMissingOrMalformedSender(t *testing.T) {
	for _, scenario := range []struct{ name, target string }{
		{name: "未配置发送账号"},
		{name: "发送账号格式非法", target: "invalid:ou_legacy"},
		{name: "带符号的账号", target: "+52"},
		{name: "发送账号不存在", target: "99:ou_legacy"},
		{name: "发送应用凭据不完整", target: "53:ou_legacy"},
		{name: "空身份的旧格式", target: "52::open_id"},
		{name: "零账号", target: "0"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			route := douyinLeadFeishuRoute(scenario.target)
			fixture, input := newLeadRouteDeliveryFixture(t, route)
			err := fixture.svc.EnqueueExternalForClue(fixture.ctx, &model.Clue{
				TenantID: 11, ID: input.ClueID, CustomerID: input.CustomerID,
				SourceChannel: input.SourceChannel, SourceAccountID: input.SourceAccountID,
			})
			require.Zero(t, fixture.sender.count(), "补发不能借用与来源同号的飞书应用")
			require.Error(t, err, "没有可用发送账号时补发应明确失败")
			items, err := fixture.svc.ListOutboxByEvent(fixture.ctx, 11, input.ClueID)
			require.NoError(t, err)
			require.Empty(t, items, "未指定发送账号时不应生成外部投递意图")
			requireMissingLeadRouteSender(t, fixture, input.ClueID, route.RouteID)
		})
	}
}

func requireMissingLeadRouteSender(t *testing.T, fixture *durableLeadNotifyFixture, clueID, routeID string) {
	t.Helper()
	history := fixture.histories(t, clueID)
	require.Len(t, history, 1, "应保留一条未指定飞书应用的审计记录")
	require.Equal(t, routeID, history[0].RouteID)
	require.Equal(t, model.LeadNotifyChannelFeishu, history[0].GroupCode)
	require.Equal(t, "no_target", history[0].Status)
	require.False(t, history[0].Success)
	require.Zero(t, history[0].OutboxID)
}

func TestLeadRouteDeliveryPolicy_AccountRouteUsesCurrentOwner(t *testing.T) {
	route := douyinLeadFeishuRoute("52:ou_legacy")
	route.NotifyUserIDs = model.JSONStrings{"13"}
	fixture, input := newLeadRouteDeliveryFixture(t, route)
	fixture.addUser(t, 13, 11, true, 1)
	updateLeadRouteUserNotifyIdentity(t, fixture.db.WithContext(fixture.ctx), 13, "feishu", "ou_former")
	require.NoError(t, fixture.svc.EnqueueOwner(fixture.ctx, input, input.CustomerID))
	items, err := fixture.svc.ListOutboxByEvent(fixture.ctx, 11, input.ClueID)
	require.NoError(t, err)
	require.Len(t, items, 1, "更换负责人后只应通知现任负责人")
	require.Equal(t, "52:ou_current", items[0].Recipient, "路由中保存的旧员工仍启用也不能继续接收线索")
}

func TestLeadRouteDeliveryPolicy_WorkerRevalidatesCurrentOwner(t *testing.T) {
	route := douyinLeadFeishuRoute("52:ou_legacy")
	route.NotifyUserIDs = model.JSONStrings{"13"}
	fixture, input := newLeadRouteDeliveryFixture(t, route)
	fixture.addUser(t, 13, 11, true, 1)
	updateLeadRouteUserNotifyIdentity(t, fixture.db.WithContext(fixture.ctx), 13, "feishu", "ou_former")
	require.NoError(t, fixture.svc.EnqueueOwner(fixture.ctx, input, input.CustomerID))
	items, err := fixture.svc.ListOutboxByEvent(fixture.ctx, 11, input.ClueID)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "52:ou_current", items[0].Recipient, "首次入队必须使用渠道账号当前负责人的身份")
	require.NoError(t, fixture.db.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
		Where("id = ?", 41).Update("owner_user_ids", model.JSONStrings{"13"}).Error, "更换渠道账号负责人失败")

	report, err := fixture.worker.RunOnce(fixture.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, report.AuthorizationDenied, "负责人变更后必须在发送前拒绝旧意图")
	require.Zero(t, fixture.sender.count(), "前任负责人不得收到重试通知")
	items, err = fixture.svc.ListOutboxByEvent(fixture.ctx, 11, input.ClueID)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, model.LeadNotifyStatusExhausted, items[0].Status)
}

func TestLeadRouteDeliveryPolicy_WorkerRejectsChangedSenderOrChannel(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		updates map[string]any
	}{
		{name: "切换到其他可用应用", updates: map[string]any{"target": "41"}},
		{name: "仅保留站内通知", updates: map[string]any{"notify_channel": "in_app", "notify_types": model.JSONStrings{"in_app"}}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			route := douyinLeadFeishuRoute("52")
			fixture, input := newLeadRouteDeliveryFixture(t, route)
			require.NoError(t, fixture.svc.EnqueueOwner(fixture.ctx, input, input.CustomerID))
			require.NoError(t, fixture.db.WithContext(fixture.ctx).Model(&model.LeadMiningNotifyRoute{}).
				Where("route_id = ?", route.RouteID).Updates(scenario.updates).Error)
			report, err := fixture.worker.RunOnce(fixture.ctx)
			require.NoError(t, err)
			require.Equal(t, 1, report.AuthorizationDenied)
			require.Zero(t, fixture.sender.count())
		})
	}
}

func TestLeadRouteDeliveryPolicy_ReadinessRequiresSenderAndActiveOwner(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		target        string
		disableOwner  bool
		disableSender bool
		wantReady     bool
	}{
		{name: "发送应用与负责人均可用", target: "52:ou_legacy", wantReady: true},
		{name: "未指定发送应用"},
		{name: "指定的飞书应用不存在", target: "99:ou_legacy"},
		{name: "指定的飞书应用缺少凭据", target: "53:ou_legacy"},
		{name: "指定的飞书应用已停用", target: "52:ou_legacy", disableSender: true},
		{name: "已停用的负责人仍有飞书身份", target: "52:ou_legacy", disableOwner: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, _ := newLeadRouteDeliveryFixture(t, douyinLeadFeishuRoute(scenario.target))
			if scenario.disableOwner {
				require.NoError(t, fixture.db.WithContext(fixture.ctx).Model(&model.SystemUser{}).
					Where("id = ?", 12).Update("enabled", false).Error, "停用负责人失败")
			}
			if scenario.disableSender {
				require.NoError(t, fixture.db.WithContext(fixture.ctx).Model(&model.AdapterAccount{}).
					Where("id = ?", 52).Update("status", 0).Error, "停用飞书应用失败")
			}
			views, err := NewLeadMiningNotifyRouteService().ListWithReadiness(fixture.ctx, "douyin", "41")
			require.NoError(t, err)
			require.Len(t, views, 1)
			require.Equal(t, scenario.wantReady, len(views[0].ReadinessGaps) == 0, "路由就绪缺口为 %v", views[0].ReadinessGaps)
		})
	}
}

func updateLeadRouteUserNotifyIdentity(t *testing.T, database *gorm.DB, userID uint, code, value string) {
	t.Helper()
	payload, err := json.Marshal(map[string]string{code: value})
	require.NoError(t, err, "编码通知身份失败")
	require.NoError(t, database.Model(&model.SystemUser{}).Where("id = ?", userID).
		Update("notify_identities", gorm.Expr("COALESCE(notify_identities, '{}'::jsonb) || ?::jsonb", string(payload))).Error, "更新通知身份失败")
}

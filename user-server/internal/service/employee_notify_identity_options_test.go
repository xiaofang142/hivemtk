package service

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func identityOptionsTestDB(t *testing.T) (*EmployeeNotifyService, *gorm.DB) {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.EmployeeNotifyPreference{},
		&model.TenantNotifySender{},
		&model.AdapterAccount{},
		&model.AdapterAccount{},
		&model.AdapterAccount{},
		&model.GroupGatePolicy{},
		&model.GroupGateMember{},
	)
	return NewEmployeeNotifyServiceWithRepos(repository.NewEmployeeNotifyRepositoryWithDB(database), repository.NewSystemUserRepository()), database
}

func TestGetIdentityOptionsSelectsSenderAndListsDirectories(t *testing.T) {
	svc, database := identityOptionsTestDB(t)
	const tenantID uint = 41
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	expires := time.Now().Add(time.Hour)
	if err := database.Create(&model.SystemUser{TenantID: tenantID, Username: "feishu-user", Password: "secret", RealName: "飞书员工", NotifyIdentities: model.JSONMap{"feishu": "ou_sender_user"}}).Error; err != nil {
		t.Fatal(err)
	}
	wecomFallback := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 100, AgentSecret: "agent-secret", AccessToken: "fallback-token", TokenExpires: &expires, Status: 1}
	wecomSender := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 101, AgentSecret: "agent-secret", AccessToken: "sender-token", TokenExpires: &expires, Status: 1}
	if err := database.Create(wecomFallback).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(wecomSender).Error; err != nil {
		t.Fatal(err)
	}
	feishuFallback := &model.AdapterAccount{TenantID: tenantID, AccountName: "fallback", AppID: "cli_fallback", AppSecret: "secret", AccessToken: "fallback-feishu", TokenExpires: &expires, Status: 1}
	feishuSender := &model.AdapterAccount{TenantID: tenantID, AccountName: "sender", AppID: "cli_sender", AppSecret: "secret", AccessToken: "sender-feishu", TokenExpires: &expires, Status: 1}
	if err := database.Create(feishuFallback).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(feishuSender).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.TenantNotifySender{TenantID: tenantID, GroupCode: model.LeadNotifyChannelWeCom, PlatformAccountID: wecomSender.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.TenantNotifySender{TenantID: tenantID, GroupCode: model.LeadNotifyChannelFeishu, PlatformAccountID: feishuSender.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.GroupGatePolicy{TenantID: tenantID, AccountID: 1, ChatID: "-100888", ChatTitle: "通知群", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.GroupGatePolicy{TenantID: 99, AccountID: 1, ChatID: "-100999", ChatTitle: "别家群", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.GroupGateMember{TenantID: tenantID, AccountID: 1, ChatID: "-100888", UserID: "7001", Username: "alice", FullName: "Alice", Authorized: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.GroupGateMember{TenantID: tenantID, AccountID: 1, ChatID: "-100888", UserID: "7002", Username: "bob", FullName: "Bob", Authorized: false}).Error; err != nil {
		t.Fatal(err)
	}

	router := newGoldenRouter(t)
	var calls []goldenCall
	senderCapture(t, router, "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
		"/cgi-bin/user/list": func(request *http.Request) (int, string) {
			if request.URL.Query().Get("access_token") != "sender-token" {
				return 200, `{"errcode":40014,"errmsg":"unexpected token"}`
			}
			return 200, `{"errcode":0,"errmsg":"ok","userlist":[{"userid":"zhangsan","name":"张三"},{"userid":"zhangsan","name":"重复"},{"userid":"lisi","name":""}]}`
		},
	})
	senderCapture(t, router, "open.feishu.cn", &calls, map[string]func(*http.Request) (int, string){
		"/open-apis/contact/v3/users/find_by_department": func(request *http.Request) (int, string) {
			if request.Header.Get("Authorization") != "Bearer sender-feishu" {
				return 200, `{"code":99991663,"msg":"bad token"}`
			}
			if request.URL.Query().Get("page_token") == "page-2" {
				return 200, `{"code":0,"data":{"items":[{"open_id":"ou_sender_user","name":""}],"has_more":false}}`
			}
			return 200, `{"code":0,"data":{"items":[{"open_id":"ou_named","name":"李四"},{"open_id":"ou_sender_user","name":""}],"has_more":true,"page_token":"page-2"}}`
		},
	})

	options, err := svc.GetIdentityOptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !options.Channels[channelgroup.CodeWeCom].Available || len(options.Channels[channelgroup.CodeWeCom].Options) != 2 {
		t.Fatalf("unexpected wecom options: %+v", options.Channels[channelgroup.CodeWeCom])
	}
	if options.Channels[channelgroup.CodeWeCom].Options[0].Value != "lisi" || options.Channels[channelgroup.CodeWeCom].Options[0].Label != "lisi" {
		t.Fatalf("unexpected first wecom option: %+v", options.Channels[channelgroup.CodeWeCom].Options[0])
	}
	if options.Channels[channelgroup.CodeWeCom].Options[1].Value != "zhangsan" || options.Channels[channelgroup.CodeWeCom].Options[1].Label != "张三（zhangsan）" {
		t.Fatalf("unexpected wecom option: %+v", options.Channels[channelgroup.CodeWeCom].Options[1])
	}
	if !options.Channels[channelgroup.CodeFeishu].Available || len(options.Channels[channelgroup.CodeFeishu].Options) != 2 {
		t.Fatalf("unexpected feishu options: %+v", options.Channels[channelgroup.CodeFeishu])
	}
	if options.Channels[channelgroup.CodeFeishu].Options[0].Label != "李四（ou_named）" || options.Channels[channelgroup.CodeFeishu].Options[1].Label != "飞书员工（ou_sender_user）" {
		t.Fatalf("unexpected feishu labels: %+v", options.Channels[channelgroup.CodeFeishu].Options)
	}
	if !options.Channels[channelgroup.CodeTelegram].Available || len(options.Channels[channelgroup.CodeTelegram].Options) != 2 {
		t.Fatalf("unexpected telegram options: %+v", options.Channels[channelgroup.CodeTelegram])
	}
	if options.Channels[channelgroup.CodeTelegram].Options[0].Value != "-100888" || options.Channels[channelgroup.CodeTelegram].Options[0].Label != "通知群（-100888）" {
		t.Fatalf("unexpected telegram group option: %+v", options.Channels[channelgroup.CodeTelegram].Options[0])
	}
	if options.Channels[channelgroup.CodeTelegram].Options[1].Value != "7001" || options.Channels[channelgroup.CodeTelegram].Options[1].Label != "Alice (@alice)（7001）" {
		t.Fatalf("unexpected telegram member option: %+v", options.Channels[channelgroup.CodeTelegram].Options[1])
	}
	var mu sync.Mutex
	recorded := senderReadCalls(&calls, &mu)
	for _, call := range recorded {
		if strings.Contains(call.Path, "fallback-token") || strings.Contains(call.Path, "fallback-feishu") {
			t.Fatalf("used fallback sender account: %+v", call)
		}
	}
}

func TestGetSelfIdentityOptionsUsesEmployeeSenderOverride(t *testing.T) {
	svc, database := identityOptionsTestDB(t)
	const tenantID uint = 43
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	expires := time.Now().Add(time.Hour)
	if err := database.Create(&model.SystemUser{TenantID: tenantID, Username: "self-user", Password: "secret", RealName: "员工", NotifyIdentities: model.JSONMap{"feishu": "ou_self"}}).Error; err != nil {
		t.Fatal(err)
	}
	tenantWeCom := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 100, AgentSecret: "agent-secret", AccessToken: "tenant-token", TokenExpires: &expires, Status: 1}
	overrideWeCom := &model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 101, AgentSecret: "agent-secret", AccessToken: "override-token", TokenExpires: &expires, Status: 1}
	if err := database.Create(tenantWeCom).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(overrideWeCom).Error; err != nil {
		t.Fatal(err)
	}
	tenantFeishu := &model.AdapterAccount{TenantID: tenantID, AccountName: "tenant", AppID: "cli_tenant", AppSecret: "secret", AccessToken: "tenant-feishu", TokenExpires: &expires, Status: 1}
	overrideFeishu := &model.AdapterAccount{TenantID: tenantID, AccountName: "override", AppID: "cli_override", AppSecret: "secret", AccessToken: "override-feishu", TokenExpires: &expires, Status: 1}
	if err := database.Create(tenantFeishu).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(overrideFeishu).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.TenantNotifySender{TenantID: tenantID, GroupCode: model.LeadNotifyChannelWeCom, PlatformAccountID: tenantWeCom.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.TenantNotifySender{TenantID: tenantID, GroupCode: model.LeadNotifyChannelFeishu, PlatformAccountID: tenantFeishu.ID}).Error; err != nil {
		t.Fatal(err)
	}
	withOverride := &model.EmployeeNotifyPreference{TenantID: tenantID, UserID: 301, SenderBindings: model.JSONUintMap{"wecom": overrideWeCom.ID, "feishu": overrideFeishu.ID}}
	withoutOverride := &model.EmployeeNotifyPreference{TenantID: tenantID, UserID: 302}
	if err := database.Create(withOverride).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(withoutOverride).Error; err != nil {
		t.Fatal(err)
	}

	router := newGoldenRouter(t)
	var calls []goldenCall
	senderCapture(t, router, "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
		"/cgi-bin/user/list": func(request *http.Request) (int, string) {
			token := request.URL.Query().Get("access_token")
			if token == "override-token" {
				return 200, `{"errcode":0,"errmsg":"ok","userlist":[{"userid":"override-wecom","name":"覆盖应用成员"}]}`
			}
			if token == "tenant-token" {
				return 200, `{"errcode":0,"errmsg":"ok","userlist":[{"userid":"tenant-wecom","name":"租户应用成员"}]}`
			}
			return 200, `{"errcode":40014,"errmsg":"unexpected token"}`
		},
	})
	senderCapture(t, router, "open.feishu.cn", &calls, map[string]func(*http.Request) (int, string){
		"/open-apis/contact/v3/users/find_by_department": func(request *http.Request) (int, string) {
			switch request.Header.Get("Authorization") {
			case "Bearer override-feishu":
				return 200, `{"code":0,"data":{"items":[{"open_id":"ou_override","name":"覆盖飞书成员"}],"has_more":false}}`
			case "Bearer tenant-feishu":
				return 200, `{"code":0,"data":{"items":[{"open_id":"ou_tenant","name":"租户飞书成员"}],"has_more":false}}`
			default:
				return 200, `{"code":99991663,"msg":"unexpected token"}`
			}
		},
	})

	overrideOptions, err := svc.GetSelfIdentityOptions(ctx, 301)
	if err != nil {
		t.Fatal(err)
	}
	if len(overrideOptions.Channels[channelgroup.CodeWeCom].Options) != 1 || overrideOptions.Channels[channelgroup.CodeWeCom].Options[0].Value != "override-wecom" {
		t.Fatalf("self options must use employee wecom override: %+v", overrideOptions.Channels[channelgroup.CodeWeCom])
	}
	if len(overrideOptions.Channels[channelgroup.CodeFeishu].Options) != 1 || overrideOptions.Channels[channelgroup.CodeFeishu].Options[0].Value != "ou_override" {
		t.Fatalf("self options must use employee feishu override: %+v", overrideOptions.Channels[channelgroup.CodeFeishu])
	}

	tenantOptions, err := svc.GetSelfIdentityOptions(ctx, 302)
	if err != nil {
		t.Fatal(err)
	}
	if len(tenantOptions.Channels[channelgroup.CodeWeCom].Options) != 1 || tenantOptions.Channels[channelgroup.CodeWeCom].Options[0].Value != "tenant-wecom" {
		t.Fatalf("self options must fall back to tenant sender: %+v", tenantOptions.Channels[channelgroup.CodeWeCom])
	}
	if len(tenantOptions.Channels[channelgroup.CodeFeishu].Options) != 1 || tenantOptions.Channels[channelgroup.CodeFeishu].Options[0].Value != "ou_tenant" {
		t.Fatalf("self options must fall back to tenant feishu sender: %+v", tenantOptions.Channels[channelgroup.CodeFeishu])
	}
}

func TestGetIdentityOptionsFetchesTokensAndDegradesFailures(t *testing.T) {
	svc, database := identityOptionsTestDB(t)
	const tenantID uint = 42
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	stale := time.Now().Add(-time.Hour)
	if err := database.Create(&model.AdapterAccount{TenantID: tenantID, CorpID: "ww-tenant", CorpSecret: "corp-secret", AgentID: 100, AgentSecret: "agent-secret", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.AdapterAccount{TenantID: tenantID, AccountName: "sender", AppID: "cli_sender", AppSecret: "secret", AccessToken: "stale-feishu", TokenExpires: &stale, Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	router := newGoldenRouter(t)
	var calls []goldenCall
	senderCapture(t, router, "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
		"/cgi-bin/gettoken": func(*http.Request) (int, string) {
			return 200, `{"errcode":0,"errmsg":"ok","access_token":"fresh-wecom"}`
		},
		"/cgi-bin/user/list": func(request *http.Request) (int, string) {
			if request.URL.Query().Get("access_token") != "fresh-wecom" {
				return 200, `{"errcode":40014,"errmsg":"bad token"}`
			}
			return 200, `{"errcode":40001,"errmsg":"no privilege"}`
		},
	})
	senderCapture(t, router, "open.feishu.cn", &calls, map[string]func(*http.Request) (int, string){
		"/open-apis/auth/v3/tenant_access_token/internal": func(*http.Request) (int, string) {
			return 200, `{"code":0,"tenant_access_token":"fresh-feishu"}`
		},
		"/open-apis/contact/v3/users/find_by_department": func(*http.Request) (int, string) {
			return 200, `{"code":0,"data":{"items":[{"open_id":"ou_direct","name":"直属员工"}],"has_more":false}}`
		},
	})

	options, err := svc.GetIdentityOptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if options.Channels[channelgroup.CodeWeCom].Available || len(options.Channels[channelgroup.CodeWeCom].Options) != 0 || !strings.Contains(options.Channels[channelgroup.CodeWeCom].Reason, "企业微信通讯录读取失败") {
		t.Fatalf("expected degraded wecom options, got %+v", options.Channels[channelgroup.CodeWeCom])
	}
	if !options.Channels[channelgroup.CodeFeishu].Available || len(options.Channels[channelgroup.CodeFeishu].Options) != 1 || options.Channels[channelgroup.CodeFeishu].Options[0].Label != "直属员工（ou_direct）" {
		t.Fatalf("unexpected feishu options: %+v", options.Channels[channelgroup.CodeFeishu])
	}
	if !options.Channels[channelgroup.CodeTelegram].Available || len(options.Channels[channelgroup.CodeTelegram].Options) != 0 {
		t.Fatalf("expected available empty telegram options, got %+v", options.Channels[channelgroup.CodeTelegram])
	}
	var mu sync.Mutex
	recorded := senderReadCalls(&calls, &mu)
	foundGetToken := false
	foundTenantToken := false
	for _, call := range recorded {
		if strings.HasPrefix(call.Path, "/cgi-bin/gettoken?") {
			foundGetToken = true
		}
		if call.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			foundTenantToken = true
			if call.Body["app_id"] != "cli_sender" || call.Body["app_secret"] != "secret" {
				t.Fatalf("unexpected feishu token body: %+v", call.Body)
			}
		}
	}
	if !foundGetToken || !foundTenantToken {
		t.Fatalf("expected token fetches, got %+v", recorded)
	}
}

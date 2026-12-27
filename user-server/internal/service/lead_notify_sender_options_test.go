package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
)

type leadNotifySenderOptionsRepositoryStub struct {
	wecom     []model.AdapterAccount
	feishu    []model.AdapterAccount
	telegram  []model.AdapterAccount
	mappings  []model.PlatformChannelAccount
	requested string
}

func (r *leadNotifySenderOptionsRepositoryStub) ListWeCom(context.Context) ([]model.AdapterAccount, error) {
	r.requested = model.LeadNotifyChannelWeCom
	return r.wecom, nil
}

func (r *leadNotifySenderOptionsRepositoryStub) ListFeishu(context.Context) ([]model.AdapterAccount, error) {
	r.requested = model.LeadNotifyChannelFeishu
	return r.feishu, nil
}

func (r *leadNotifySenderOptionsRepositoryStub) ListTelegram(context.Context) ([]model.AdapterAccount, error) {
	r.requested = model.LeadNotifyChannelTelegram
	return r.telegram, nil
}

func (r *leadNotifySenderOptionsRepositoryStub) ListMappings(_ context.Context, platform string) ([]model.PlatformChannelAccount, error) {
	result := make([]model.PlatformChannelAccount, 0)
	for i := range r.mappings {
		if r.mappings[i].GroupCode == platform {
			result = append(result, r.mappings[i])
		}
	}
	return result, nil
}

func TestLeadNotifySenderOptionsService_ListReturnsChannelOptionsWithMapping(t *testing.T) {
	repository := &leadNotifySenderOptionsRepositoryStub{
		wecom:    []model.AdapterAccount{{ID: 52, CorpID: "corp-hidden", AgentID: 9, CorpSecret: "secret-hidden"}},
		feishu:   []model.AdapterAccount{{ID: 65, AccountName: "线索飞书应用", AppSecret: "secret-hidden"}},
		telegram: []model.AdapterAccount{{ID: 72, AccountName: "线索 Telegram 应用", BotToken: "token-hidden"}},
		mappings: []model.PlatformChannelAccount{{TenantID: 1, GroupCode: model.LeadNotifyChannelWeCom, PlatformAccountID: 52, ChannelAccountID: 91}},
	}
	service := NewLeadNotifySenderOptionsServiceWithRepository(repository)

	for _, scenario := range []struct {
		channel string
		want    string
	}{
		{channel: model.LeadNotifyChannelWeCom, want: `[{"id":52,"name":"corp-hidden / 应用 9","group_code":"wecom","platform_account_id":52,"channel_account_id":91,"ready":true}]`},
		{channel: model.LeadNotifyChannelFeishu, want: `[{"id":65,"name":"线索飞书应用","group_code":"feishu","platform_account_id":65,"ready":true}]`},
		{channel: model.LeadNotifyChannelTelegram, want: `[{"id":72,"name":"线索 Telegram 应用","group_code":"telegram","platform_account_id":72,"ready":true}]`},
	} {
		t.Run(scenario.channel, func(t *testing.T) {
			options, err := service.List(context.Background(), scenario.channel)
			if err != nil {
				t.Fatalf("查询发送应用选项失败：%v", err)
			}
			encoded, err := json.Marshal(options)
			if err != nil {
				t.Fatalf("编码发送应用选项失败：%v", err)
			}
			if string(encoded) != scenario.want {
				t.Fatalf("发送应用选项不符合统一选项结构，期望 %s，实际 %s", scenario.want, encoded)
			}
			if repository.requested != scenario.channel {
				t.Fatalf("应只查询 %s 应用，实际查询 %s", scenario.channel, repository.requested)
			}
		})
	}
}

func TestLeadNotifySenderOptionsService_ListRejectsUnsupportedChannel(t *testing.T) {
	repository := &leadNotifySenderOptionsRepositoryStub{}
	service := NewLeadNotifySenderOptionsServiceWithRepository(repository)

	if _, err := service.List(context.Background(), "in_app"); !errors.Is(err, ErrInvalidLeadNotifySenderChannel) {
		t.Fatalf("不支持的渠道应返回参数错误，实际 %v", err)
	}
	if repository.requested != "" {
		t.Fatalf("不支持的渠道不得查询发送应用，实际查询 %s", repository.requested)
	}
}

func TestLeadNotifyCredentialReady_RequiresEnabledAccountAndRequiredCredentials(t *testing.T) {
	if !leadNotifyWeComCredentialReady(&model.AdapterAccount{Status: 1, CorpID: "corp", CorpSecret: "secret", AgentID: 9}) {
		t.Fatal("企微应用字段齐全且启用时应就绪")
	}
	if !leadNotifyWeComCredentialReady(&model.AdapterAccount{Status: 1, CorpID: "corp", AgentSecret: "agent-secret", AgentID: 9}) {
		t.Fatal("企微仅配置应用密钥且启用时应就绪")
	}
	if leadNotifyWeComCredentialReady(&model.AdapterAccount{Status: 1, CorpID: "corp", AgentID: 9}) {
		t.Fatal("企微缺少应用密钥和企业密钥时不得就绪")
	}
	if !leadNotifyFeishuCredentialReady(&model.AdapterAccount{Status: 1, AppID: "app", AppSecret: "secret"}) {
		t.Fatal("飞书应用字段齐全且启用时应就绪")
	}
	if leadNotifyFeishuCredentialReady(&model.AdapterAccount{Status: 1, AppID: "app"}) {
		t.Fatal("飞书缺少应用密钥时不得就绪")
	}
	if !leadNotifyTelegramCredentialReady(&model.AdapterAccount{Status: 1, BotToken: "token"}) {
		t.Fatal("Telegram 应用令牌齐全且启用时应就绪")
	}
	if leadNotifyTelegramCredentialReady(&model.AdapterAccount{Status: 0, BotToken: "token"}) {
		t.Fatal("Telegram 应用停用时不得就绪")
	}
}

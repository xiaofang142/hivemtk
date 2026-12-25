package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestSourceChannelReadComparisonsUseCanonicalGroup(t *testing.T) {
	cases := []struct {
		left  string
		right string
		want  bool
	}{
		{left: "douyin", right: "sagex", want: true},
		{left: "xiaohongshu", right: "sagex", want: true},
		{left: "xhs", right: "sagex", want: true},
		{left: "personal_wx", right: "qq", want: true},
		{left: "qq", right: "sagex", want: true},
		{left: "wechat", right: "wechat_official", want: true},
		{left: "weixin", right: "wechat_official", want: true},
		{left: "wecom_cs", right: "wecom", want: true},
		{left: "wecomcs", right: "wecom", want: false},
		{left: "custom", right: "custom", want: true},
		{left: "", right: "", want: true},
		{left: "", right: "custom", want: false},
		{left: "wechat", right: "sagex", want: false},
	}
	for _, tc := range cases {
		if got := sourceChannelMatchesForTest(tc.left, tc.right); got != tc.want {
			t.Errorf("source channel match %q vs %q = %v want %v", tc.left, tc.right, got, tc.want)
		}
	}
	if !customerOriginPlatformAllowed("sagex", []string{"douyin"}) ||
		!customerOriginPlatformAllowed("wechat_official", []string{"wechat"}) ||
		!customerOriginPlatformAllowed("wecom", []string{"wecom_cs"}) ||
		customerOriginPlatformAllowed("wecom", []string{"wecomcs"}) {
		t.Fatal("customer origin platform allowed must compare canonical groups")
	}
	if got := normalizeCustomerOriginChannel("wechat_official"); got != "wechat" {
		t.Fatalf("normalizeCustomerOriginChannel(wechat_official)=%q want wechat", got)
	}
	if got := normalizeCustomerOriginChannel("xhs"); got != "xiaohongshu" {
		t.Fatalf("normalizeCustomerOriginChannel(xhs)=%q want xiaohongshu", got)
	}
	if got := normalizeCustomerOriginChannel("wecom_cs"); got != "wecom" {
		t.Fatalf("normalizeCustomerOriginChannel(wecom_cs)=%q want wecom", got)
	}
}

func sourceChannelMatchesForTest(left, right string) bool {
	if left == "" || right == "" {
		return left == right
	}
	dto := &Customer360DTO{BasicInfo: &CustomerBasicInfo{SourceChannel: left}}
	return matchesCustomerFilters(dto, map[string]string{"source_channel": right})
}

func TestSourceChannelServiceHelpersNormalizeAliases(t *testing.T) {
	hub := &model.MessageHub{GroupCode: "wecom", Extra: model.JSONMap{"source_channel": " XHS "}}
	if got := messageSourcePlatform(hub); got != "xiaohongshu" {
		t.Fatalf("messageSourcePlatform=%q want xiaohongshu", got)
	}
	if got := messageSourcePlatform(&model.MessageHub{GroupCode: "wecom_cs"}); got != "wecom" {
		t.Fatalf("messageSourcePlatform fallback=%q want wecom", got)
	}
	if got := messageSourcePlatform(&model.MessageHub{GroupCode: "wechat_official"}); got != "wechat_official" {
		t.Fatalf("messageSourcePlatform group fallback=%q want wechat_official", got)
	}
	for _, tc := range []struct {
		platform string
		check    func(*model.Customer) bool
	}{
		{platform: "wechat", check: func(c *model.Customer) bool { return c.WechatOpenID == "u1" }},
		{platform: "weixin", check: func(c *model.Customer) bool { return c.WechatOpenID == "u1" }},
		{platform: "wechat_official", check: func(c *model.Customer) bool { return c.WechatOpenID == "u1" }},
		{platform: "xhs", check: func(c *model.Customer) bool { return c.XiaohongshuID == "u1" }},
		{platform: "wecom_cs", check: func(c *model.Customer) bool { return c.WeComExternalID == "u1" }},
		{platform: "personal_wx", check: func(c *model.Customer) bool { return c.QQOpenID == "" }},
	} {
		customer := &model.Customer{}
		applyLeadMiningIdentity(customer, tc.platform, "u1")
		if !tc.check(customer) {
			t.Errorf("applyLeadMiningIdentity(%q) mismatch: %+v", tc.platform, customer)
		}
	}
	if !isPersonalWechatPlatform("wx_personal") || !isPersonalWechatPlatform("personal_wx") || isPersonalWechatPlatform("wechat") {
		t.Fatal("personal wechat platform classification mismatch")
	}
	if !isWebVisitorPlatform("web_embed") || !isWebVisitorPlatform("web") || isWebVisitorPlatform("wechat") {
		t.Fatal("web visitor platform classification mismatch")
	}
	customer := buildCustomerFromRecord(map[string]string{"name": "imported", "source_channel": " XHS "}, 7)
	if customer.SourceChannel != "xiaohongshu" {
		t.Fatalf("import source channel=%q want xiaohongshu", customer.SourceChannel)
	}
	customer = buildCustomerFromRecord(map[string]string{"name": "imported", "source_channel": "wecom_cs"}, 7)
	if customer.SourceChannel != "wecom" {
		t.Fatalf("import wecom_cs source channel=%q want wecom", customer.SourceChannel)
	}
	candidate := profileEvidenceCustomerCandidate(7, &model.MessageHub{
		TenantID: 7, GroupCode: "sagex", AccountID: "91", SenderID: "sender-1",
		Extra: model.JSONMap{"source_channel": "xhs"},
	})
	if candidate == nil || candidate.SourceChannel != "xiaohongshu" || candidate.XiaohongshuID != "sender-1" || candidate.UnifiedID != "xiaohongshu:sender-1" {
		t.Fatalf("profile evidence candidate must keep raw source platform and matching identity: %+v", candidate)
	}
	if channelDisplayName("wechat") != "微信公众号" || channelDisplayName("xhs") != "小红书" || channelDisplayName("douyin") != "抖音" {
		t.Fatal("channel display names must resolve legacy source aliases")
	}
}

func TestBusinessAccountScopeAllowsLegacySourceChannelByGroup(t *testing.T) {
	scope := BusinessAccountScope{Authorizations: []model.BusinessAccountAuthorization{{AccountID: "101", GroupCode: "sagex"}}}
	if !scope.Allows("douyin", "101") || !scope.Allows("xhs", "101") || !scope.Allows("qq", "101") {
		t.Fatal("sagex authorization must allow legacy sagex source channels")
	}
	if scope.Allows("wechat", "101") || scope.Allows("wecom", "101") {
		t.Fatal("sagex authorization must reject other channel groups")
	}
	wechatScope := BusinessAccountScope{Authorizations: []model.BusinessAccountAuthorization{{AccountID: "102", GroupCode: "wechat_official"}}}
	if !wechatScope.Allows("wechat", "102") || !wechatScope.Allows("weixin", "102") {
		t.Fatal("wechat_official authorization must allow legacy wechat aliases")
	}
	if wechatScope.Allows("douyin", "102") {
		t.Fatal("wechat_official authorization must reject sagex channels")
	}
}

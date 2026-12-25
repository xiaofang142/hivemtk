package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadNotifyCanonicalWeComNormalizes(t *testing.T) {
	cases := map[string]string{
		"wecom":   model.LeadNotifyChannelWeCom,
		" WECOM ": model.LeadNotifyChannelWeCom,
		"inapp":   model.LeadNotifyChannelInApp,
	}
	for raw, want := range cases {
		if got := normalizeLeadNotifyChannel(raw); got != want {
			t.Fatalf("normalizeLeadNotifyChannel(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestLeadNotifyWeComRouteSemanticsAccepted(t *testing.T) {
	route := &model.LeadMiningNotifyRoute{
		NotifyUserIDs: model.JSONStrings{"18"},
		NotifyTypes:   model.JSONStrings{model.LeadNotifyChannelWeCom},
	}
	if err := validateNotifyRouteSemantics(route); err != nil {
		t.Fatalf("规范通道 wecom 应通过校验，实得 %v", err)
	}
	for _, legacy := range []string{"wecom_cs", "wechat_work", "qywx"} {
		route.NotifyTypes = model.JSONStrings{legacy}
		if err := validateNotifyRouteSemantics(route); err == nil {
			t.Fatalf("旧别名 %q 必须拒绝", legacy)
		}
	}
}

func TestLeadNotifyWeComRecipientRequiresAccountAndUser(t *testing.T) {
	sender := defaultLeadNotifySender{}
	cases := []struct {
		name      string
		recipient string
	}{
		{name: "缺少分隔符", recipient: "4"},
		{name: "账号非法", recipient: ":user-a"},
		{name: "用户为空", recipient: "4:"},
	}
	for _, tc := range cases {
		err := sender.Send(t.Context(), &model.LeadNotifyOutbox{
			GroupCode: model.LeadNotifyChannelWeCom,
			Recipient: tc.recipient,
			Content:   "线索通知",
		})
		if err == nil {
			t.Fatalf("%s: 非法收件人 %q 应返回错误", tc.name, tc.recipient)
		}
	}
}

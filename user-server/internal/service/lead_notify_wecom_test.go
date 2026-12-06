package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadNotifyWeComAliasesNormalize(t *testing.T) {
	cases := map[string]string{
		"wecom":       model.LeadNotifyChannelWeCom,
		"wecom_cs":    model.LeadNotifyChannelWeCom,
		"wechat_work": model.LeadNotifyChannelWeCom,
		"qywx":        model.LeadNotifyChannelWeCom,
		"WECOM_CS":    model.LeadNotifyChannelWeCom,
	}
	for raw, want := range cases {
		if got := normalizeLeadNotifyChannel(raw); got != want {
			t.Fatalf("normalizeLeadNotifyChannel(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestLeadNotifyWeComRouteSemanticsAccepted(t *testing.T) {
	for _, notifyType := range []string{"wecom", "wecom_cs", "wechat_work", "qywx"} {
		route := &model.LeadMiningNotifyRoute{
			NotifyUserIDs: model.JSONStrings{"18"},
			NotifyTypes:   model.JSONStrings{notifyType},
		}
		if err := validateNotifyRouteSemantics(route); err != nil {
			t.Fatalf("通道 %q 应通过校验，实得 %v", notifyType, err)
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
			Channel:   model.LeadNotifyChannelWeCom,
			Recipient: tc.recipient,
			Content:   "线索通知",
		})
		if err == nil {
			t.Fatalf("%s: 非法收件人 %q 应返回错误", tc.name, tc.recipient)
		}
	}
}

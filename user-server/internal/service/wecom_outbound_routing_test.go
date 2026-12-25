package service

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestWeComOutboundRouting_MemberFailureCannotBecomeExternalContact(t *testing.T) {
	t.Setenv("WECOM_ALLOW_OUTBOUND", "1")
	t.Setenv("WECOM_DISABLE_OUTBOUND", "0")
	for _, scenario := range []struct {
		name         string
		member       string
		external     bool
		application  string
		status       int
		wantSent     bool
		wantUnknown  bool
		wantUsed     int
		wantEndpoint string
	}{
		{name: "成员成功", member: "staff", application: `{"errcode":0,"msgid":"member-receipt"}`, status: http.StatusOK, wantSent: true, wantUsed: 1, wantEndpoint: "message/send"},
		{name: "成员明确失败", member: "staff", application: `{"errcode":81013,"errmsg":"invalid userid"}`, status: http.StatusOK, wantEndpoint: "message/send"},
		{name: "成员拒收", member: "staff", application: `{"errcode":0,"invaliduser":"staff","msgid":"rejected"}`, status: http.StatusOK, wantEndpoint: "message/send"},
		{name: "成员缺回执", member: "staff", application: `{"errcode":0}`, status: http.StatusOK, wantUnknown: true, wantUsed: 1, wantEndpoint: "message/send"},
		{name: "成员结果未知", member: "staff", application: `invalid-json`, status: http.StatusOK, wantUnknown: true, wantUsed: 1, wantEndpoint: "message/send"},
		{name: "成员HTTP故障", member: "staff", status: http.StatusBadGateway, wantUnknown: true, wantUsed: 1, wantEndpoint: "message/send"},
		{name: "明确外部联系人标记", member: "customer", external: true, wantSent: true, wantUsed: 1, wantEndpoint: "externalcontact/message/send"},
		{name: "外部联系人wm身份", member: "wm-customer", wantSent: true, wantUsed: 1, wantEndpoint: "externalcontact/message/send"},
		{name: "外部联系人wo身份", member: "wo-customer", wantSent: true, wantUsed: 1, wantEndpoint: "externalcontact/message/send"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := senderTestDB(t)
			ctx := tenant.WithTenantID(context.Background(), 1)
			account := &model.AdapterAccount{ID: 104, TenantID: 1, CorpID: "local-corp", AgentID: 42, AgentSecret: "local-secret", Status: 1, WebhookEnabled: true, AIAgentEnabled: true, DailyMsgUsed: 3, TotalSent: 9}
			if err := database.WithContext(ctx).Create(account).Error; err != nil {
				t.Fatal(err)
			}
			var calls []goldenCall
			senderCapture(t, newGoldenRouter(t), "qyapi.weixin.qq.com", &calls, map[string]func(*http.Request) (int, string){
				"/cgi-bin/gettoken": func(*http.Request) (int, string) {
					return http.StatusOK, `{"errcode":0,"access_token":"local-token","expires_in":7200}`
				},
				"/cgi-bin/message/send": func(*http.Request) (int, string) {
					return scenario.status, scenario.application
				},
				"/cgi-bin/externalcontact/message/send": func(*http.Request) (int, string) {
					return http.StatusOK, `{"errcode":0,"msgid":"external-receipt"}`
				},
			})
			row := &model.MessageHub{
				TenantID: 1, GroupCode: "wecom", AccountID: "104", MsgID: "wecom-routing", ReceiverID: scenario.member,
				ConversationID: "wecom-104-" + scenario.member, Direction: "outbound", Status: OutboundStatusPending, Content: "本地路由回归", IsAIReply: true,
				Extra: model.JSONMap{"wecom_member_id": scenario.member, "wecom_external_contact": scenario.external},
			}
			if err := database.WithContext(ctx).Create(row).Error; err != nil {
				t.Fatal(err)
			}
			service := &WebhookService{integration: NewWeComIntegrationService()}
			var failure error
			result := service.outboundWeCom(ctx, &OutboundRequest{
				Channel: ChannelWeCom, AccountID: row.AccountID, Hub: row, Content: row.Content,
				Fail: func(err error) { failure = err },
			})
			if result == nil || result.Sent != scenario.wantSent || result.Unknown != scenario.wantUnknown || (failure == nil) != scenario.wantSent {
				t.Fatalf("路由结论不符，实际 %+v，错误 %v", result, failure)
			}
			wantPath := "/cgi-bin/" + scenario.wantEndpoint + "?access_token=local-token"
			if len(calls) != 2 || calls[1].Path != wantPath {
				t.Fatalf("账号与收件人只能发送到选定路由一次，期望 %s，实际 %+v", wantPath, calls)
			}
			recipientField, forbiddenField := "touser", "external_userid"
			var wantRecipient any = scenario.member
			if scenario.wantEndpoint == "externalcontact/message/send" {
				recipientField, forbiddenField = "external_userid", "touser"
				wantRecipient = []any{scenario.member}
			}
			if calls[1].Method != http.MethodPost || !reflect.DeepEqual(calls[1].Body[recipientField], wantRecipient) || calls[1].Body[forbiddenField] != nil {
				t.Fatalf("发送必须保留原收件人及其类型，实际 %+v", calls[1])
			}
			if err := database.WithContext(ctx).First(account, account.ID).Error; err != nil || account.DailyMsgUsed != 3+scenario.wantUsed || account.TotalSent != 9+int64(scenario.wantUsed) {
				t.Fatalf("配额只能结算一次，期望净增 %d，实际 %d/%d，错误 %v", scenario.wantUsed, account.DailyMsgUsed-3, account.TotalSent-9, err)
			}
		})
	}
}

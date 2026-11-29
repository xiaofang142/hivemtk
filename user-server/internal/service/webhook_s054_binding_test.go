package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// 审计 S054-01 的回归测试：签名认证的是「应用」，不是「目标账号」。
// 这些用例用 A 账号的密钥签一条属于 A 的载荷，投到 B 账号的 URL：
// 验签必须失败（且不进入 dispatch，因而不会产生 message_hub 行）。

func waSignedBody(t *testing.T, secret, phoneID, wamid string) ([]byte, map[string]string) {
	t.Helper()
	body := []byte(fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":"WABA","changes":[{"field":"messages","value":{"metadata":{"phone_number_id":%q},"contacts":[{"profile":{"name":"Bob"},"wa_id":"5511"}],"messages":[{"from":"5511","id":%q,"timestamp":%q,"type":"text","text":{"body":"hi"}}]}}]}]}`,
		phoneID, wamid, strconv.FormatInt(time.Now().Unix(), 10)))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return body, map[string]string{"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))}
}

func TestVerifyWhatsApp_RejectsPhoneNumberOfOtherAccount(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.WhatsAppCloudAccount{}, &model.SlackAccount{})
	accA := &model.WhatsAppCloudAccount{AccountName: "wa-a", PhoneNumberID: "PN-A", AppSecret: "sec-a", Status: 1}
	accB := &model.WhatsAppCloudAccount{AccountName: "wa-b", PhoneNumberID: "PN-B", AppSecret: "sec-b", Status: 1}
	if err := db.Create(accA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(accB).Error; err != nil {
		t.Fatal(err)
	}
	svc := &WebhookService{waRepo: repository.NewWhatsAppCloudAccountRepositoryWithDB(db)}

	body, headers := waSignedBody(t, "sec-a", "PN-A", "wamid.s054a")

	// 正确投递：A 的号码 + A 的 secret + A 的 URL。
	if ok, err := svc.Verify(context.Background(), ChannelWhatsapp, strconv.FormatUint(uint64(accA.ID), 10), body, headers, nil); err != nil || !ok {
		t.Fatalf("同账号投递应通过: ok=%v err=%v", ok, err)
	}
	// 跨租户投递：A 的号码（用 A 的 secret 签）投到 B 的 URL 必须拒绝。
	ok, err := svc.Verify(context.Background(), ChannelWhatsapp, strconv.FormatUint(uint64(accB.ID), 10), body, headers, nil)
	if ok {
		t.Fatal("目标号码属于 A、URL 属于 B：必须拒绝")
	}
	if err == nil {
		t.Fatal("跨账号投递应返回明确错误")
	}
	// 未知号码不得被任何账号接受。
	unknown, unknownHeaders := waSignedBody(t, "sec-a", "PN-UNKNOWN", "wamid.s054u")
	if ok, _ := svc.Verify(context.Background(), ChannelWhatsapp, strconv.FormatUint(uint64(accA.ID), 10), unknown, unknownHeaders, nil); ok {
		t.Fatal("未登记的 phone_number_id 必须拒绝")
	}
	// 载荷缺目标号码（statuses-only 之外的畸形体）必须拒绝。
	noID := []byte(`{"object":"whatsapp_business_account","entry":[{"changes":[{"value":{"messages":[]}}]}]}`)
	if ok, _ := svc.Verify(context.Background(), ChannelWhatsapp, strconv.FormatUint(uint64(accA.ID), 10), noID, headers, nil); ok {
		t.Fatal("缺少 metadata.phone_number_id 必须拒绝")
	}
}

func slackSignedBody(t *testing.T, secret, teamID string) ([]byte, map[string]string) {
	t.Helper()
	body := []byte(fmt.Sprintf(`{"type":"event_callback","event_id":"Ev-s054","team_id":%q,"event":{"type":"message","user":"U1","text":"hi","channel":"C1","ts":"1700000000.0001","channel_type":"im"}}`, teamID))
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + ts + ":" + string(body)))
	return body, map[string]string{
		"X-Slack-Request-Timestamp": ts,
		"X-Slack-Signature":         "v0=" + hex.EncodeToString(mac.Sum(nil)),
	}
}

func TestVerifySlack_RejectsTeamIDMismatch(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.SlackAccount{}, &model.WhatsAppCloudAccount{})
	repo := repository.NewSlackAccountRepository()
	repo.SetDB(context.Background(), db)
	accA := &model.SlackAccount{AccountName: "slack-a", TeamID: "T-A", SigningSecret: "ss-a", Status: 1}
	accB := &model.SlackAccount{AccountName: "slack-b", TeamID: "T-B", SigningSecret: "ss-b", Status: 1}
	if err := db.Create(accA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(accB).Error; err != nil {
		t.Fatal(err)
	}
	svc := &WebhookService{slackRepo: repo}

	body, headers := slackSignedBody(t, "ss-a", "T-A")
	if ok, err := svc.Verify(context.Background(), ChannelSlack, strconv.FormatUint(uint64(accA.ID), 10), body, headers, nil); err != nil || !ok {
		t.Fatalf("同 workspace 投递应通过: ok=%v err=%v", ok, err)
	}
	// A 的签名 + A 的 team、投到 B 的 URL：签名本身是合法的（共享 secret 场景），
	// 但 team_id 暴露了真实归属 ⇒ 必须拒绝。
	if ok, _ := svc.Verify(context.Background(), ChannelSlack, strconv.FormatUint(uint64(accB.ID), 10), body, headers, nil); ok {
		t.Fatal("team_id 与回调账号不一致必须拒绝")
	}
	// 载荷缺 team_id 无法自证归属。
	noTeam := []byte(`{"type":"event_callback","event_id":"Ev-s054x","event":{"type":"message","user":"U1","text":"hi","channel":"C1","ts":"1.1"}}`)
	noTeamHeaders := map[string]string{
		"X-Slack-Request-Timestamp": headers["X-Slack-Request-Timestamp"],
		"X-Slack-Signature": func() string {
			mac := hmac.New(sha256.New, []byte("ss-a"))
			mac.Write([]byte("v0:" + headers["X-Slack-Request-Timestamp"] + ":" + string(noTeam)))
			return "v0=" + hex.EncodeToString(mac.Sum(nil))
		}(),
	}
	if ok, _ := svc.Verify(context.Background(), ChannelSlack, strconv.FormatUint(uint64(accA.ID), 10), noTeam, noTeamHeaders, nil); ok {
		t.Fatal("缺少 team_id 必须拒绝")
	}
	// 账号未配置 team_id 时不得放行。
	accNoTeam := &model.SlackAccount{AccountName: "slack-c", SigningSecret: "ss-c", Status: 1}
	if err := db.Create(accNoTeam).Error; err != nil {
		t.Fatal(err)
	}
	bodyC, headersC := slackSignedBody(t, "ss-c", "T-C")
	if ok, _ := svc.Verify(context.Background(), ChannelSlack, strconv.FormatUint(uint64(accNoTeam.ID), 10), bodyC, headersC, nil); ok {
		t.Fatal("账号未配置 team_id 必须拒绝")
	}
}

// 确保测试夹具本身可 JSON 往返（parseSlackPayload 也消费同一份 body）。
func TestS054SlackFixtureIsParseable(t *testing.T) {
	body, _ := slackSignedBody(t, "x", "T-A")
	var probe map[string]any
	if err := json.Unmarshal(body, &probe); err != nil {
		t.Fatalf("fixture 非法: %v", err)
	}
	if probe["team_id"] != "T-A" {
		t.Fatalf("fixture team_id = %v", probe["team_id"])
	}
}

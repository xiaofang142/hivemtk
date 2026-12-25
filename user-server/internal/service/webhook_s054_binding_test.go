package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// provider 验签退役后仍须保留 payload/account 绑定。
// A 的载荷投 B 的 URL 必须在 Receive 记录事件或排队之前拒绝。

func waSignedBody(t *testing.T, secret, phoneID, wamid string) ([]byte, map[string]string) {
	t.Helper()
	body := []byte(fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":"WABA","changes":[{"field":"messages","value":{"metadata":{"phone_number_id":%q},"contacts":[{"profile":{"name":"Bob"},"wa_id":"5511"}],"messages":[{"from":"5511","id":%q,"timestamp":%q,"type":"text","text":{"body":"hi"}}]}}]}]}`,
		phoneID, wamid, strconv.FormatInt(time.Now().Unix(), 10)))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return body, map[string]string{"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))}
}

func TestVerifyWhatsApp_RejectsPhoneNumberOfOtherAccount(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.AdapterAccount{}, &model.AdapterAccount{})
	accA := &model.AdapterAccount{AccountName: "wa-a", PhoneNumberID: "PN-A", AppSecret: "sec-a", Status: 1}
	accB := &model.AdapterAccount{AccountName: "wa-b", PhoneNumberID: "PN-B", AppSecret: "sec-b", Status: 1}
	if err := db.Create(accA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(accB).Error; err != nil {
		t.Fatal(err)
	}
	svc := &WebhookService{waRepo: repository.NewAdapterAccountRepositoryWithDB("whatsapp", db)}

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
	assertReceiveAccountBindingRejected(t, svc, ChannelWhatsapp, strconv.FormatUint(uint64(accB.ID), 10), body)
	// 绑定正确时完全忽略 provider 签名，不能借机恢复 AppSecret 认证。
	if ok, err := svc.Verify(context.Background(), ChannelWhatsapp, strconv.FormatUint(uint64(accA.ID), 10), body,
		map[string]string{"X-Hub-Signature-256": "bogus"}, nil); err != nil || !ok {
		t.Fatalf("正确 phone 绑定不得因 provider 签名拒绝: ok=%v err=%v", ok, err)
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
	assertReceiveAccountBindingRejected(t, svc, ChannelWhatsapp, strconv.FormatUint(uint64(accA.ID), 10), noID)
	var mixed map[string]any
	if err := json.Unmarshal(body, &mixed); err != nil {
		t.Fatal(err)
	}
	entry := mixed["entry"].([]any)[0].(map[string]any)
	entry["changes"] = append(entry["changes"].([]any), map[string]any{
		"field": "messages", "value": map[string]any{"metadata": map[string]any{"phone_number_id": "PN-B"}},
	})
	mixedBody, err := json.Marshal(mixed)
	if err != nil {
		t.Fatal(err)
	}
	assertReceiveAccountBindingRejected(t, svc, ChannelWhatsapp, strconv.FormatUint(uint64(accA.ID), 10), mixedBody)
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
	db := testutil.NewTestDBOrSkip(t, &model.AdapterAccount{}, &model.AdapterAccount{})
	repo := repository.NewAdapterAccountRepository("slack")
	repo.SetDB(context.Background(), db)
	accA := &model.AdapterAccount{GroupCode: "slack", AccountName: "slack-a", TeamID: "T-A", SigningSecret: "ss-a", Status: 1}
	accB := &model.AdapterAccount{GroupCode: "slack", AccountName: "slack-b", TeamID: "T-B", SigningSecret: "ss-b", Status: 1}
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
	assertReceiveAccountBindingRejected(t, svc, ChannelSlack, strconv.FormatUint(uint64(accB.ID), 10), body)
	if ok, err := svc.Verify(context.Background(), ChannelSlack, strconv.FormatUint(uint64(accA.ID), 10), body,
		map[string]string{"X-Slack-Signature": "bogus"}, nil); err != nil || !ok {
		t.Fatalf("正确 team 绑定不得因 provider 签名拒绝: ok=%v err=%v", ok, err)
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
	assertReceiveAccountBindingRejected(t, svc, ChannelSlack, strconv.FormatUint(uint64(accA.ID), 10), noTeam)
	// 账号未配置 team_id 时不得放行。
	accNoTeam := &model.AdapterAccount{GroupCode: "slack", AccountName: "slack-c", SigningSecret: "ss-c", Status: 1}
	if err := db.Create(accNoTeam).Error; err != nil {
		t.Fatal(err)
	}
	bodyC, headersC := slackSignedBody(t, "ss-c", "T-C")
	if ok, _ := svc.Verify(context.Background(), ChannelSlack, strconv.FormatUint(uint64(accNoTeam.ID), 10), bodyC, headersC, nil); ok {
		t.Fatal("账号未配置 team_id 必须拒绝")
	}
}

// service 未注入事件仓储/队列；若绑定校验被挪到它们之后，会受理到 dry-run 分支或失败。
// 返回当前统一 ACK 的 rejected，且不冒充已退役的 provider 验签失败。
func assertReceiveAccountBindingRejected(t *testing.T, svc *WebhookService, channel WebhookChannel, accountID string, body []byte) {
	t.Helper()
	result, err := svc.Receive(context.Background(), &ReceiveRequest{Channel: channel, AccountID: accountID, Body: body})
	if err != nil || result == nil || result.Accepted || result.VerifyFail ||
		!strings.HasPrefix(result.Reason, "account binding:") || result.Ack.Status != WebhookIngestAckRejected {
		t.Fatalf("Receive 必须在记录事件/排队前按账号绑定拒绝: result=%+v err=%v", result, err)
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

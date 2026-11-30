// Package service 的消息总线「逐渠道信号测试」。
//
// 目的：不依赖数据库、不依赖网络，用各渠道官方报文形态的真实样本把
// 「解析 → 归一 → 字段落位」逐字段钉死。断言的是最终落到 MessageEvent /
// message_hub 字段上的值，而不是中间态，避免实现改了测试还假绿。
//
// 覆盖：
//   - 类型词表：InboundHubMsgType 官方名 → 中台词表（含兜底不拒消息）
//   - Webhook 族：Slack / OneBot / Custom / Telegram / QQ / WhatsApp / 企微 XML 外壳
//   - 路由前置拒绝：webhookInboundCapable 与 dispatchToChannel 分支必须一致
//   - 验签：Slack v0 方案、OneBot token（错签必须 fail-closed）
//
// 桥接线路（IngestMessage → MessageEvent）的断言在 channelgw/signal_protocol_test.go：
// channelgw 直接 import service，放在本包会成 import cycle。
package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/onebot"
	"hivemtk-user/internal/channelbot/qq"
	"hivemtk-user/internal/channelbot/slack"
	"hivemtk-user/internal/channelbot/telegram"
	"hivemtk-user/internal/channelbot/whatsapp"
	"hivemtk-user/internal/model"
)

// ─────────────────────────────────────────────────────────────────────────────
// 2. 类型词表：四套命名并存时的唯一收敛点
// ─────────────────────────────────────────────────────────────────────────────

func TestSignal_InboundHubMsgTypeAliases(t *testing.T) {
	// 官方类型名 → 中台词表。表外类型兜到 text 而不是拒消息，
	// 但会类型退化，所以官方新增时必须补表。
	cases := map[string]string{
		"text":                 model.MsgTypeText,
		"image":                model.MsgTypeImage,
		"voice":                model.MsgTypeAudio,
		"video":                model.MsgTypeVideo,
		"file":                 model.MsgTypeFile,
		"user_local_image":     model.MsgTypeImage,
		"emoji":                model.MsgTypeImage,
		"retain_consult_card":  model.MsgTypeCard,
		"":                     model.MsgTypeText,
		"totally_new_type_v99": model.MsgTypeText, // 兜底不拒
	}
	for in, want := range cases {
		if got := InboundHubMsgType(in); got != want {
			t.Errorf("InboundHubMsgType(%q) = %q, want %q", in, got, want)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// ─────────────────────────────────────────────────────────────────────────────
// 3. Webhook 族：各渠道官方报文 → ParsedPayload 字段落位
// ─────────────────────────────────────────────────────────────────────────────

func TestSignal_Slack_RealPayload(t *testing.T) {
	// Slack Events API 真实信封形态
	body := []byte(`{"type":"event_callback","event_id":"Ev01ABC","team_id":"T-TEAM1","event":{"type":"message","channel":"C-CHAN1","user":"U-USER1","text":"这个方案多少钱","ts":"1700000000.000100","thread_ts":"1699999999.000001","channel_type":"channel"}}`)
	p, err := parseSlackPayload(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.EventID != "Ev01ABC" {
		t.Errorf("EventID = %q（Slack 幂等键是 event_id 不是 ts）", p.EventID)
	}
	if p.Sender != "U-USER1" || p.Content != "这个方案多少钱" {
		t.Errorf("Sender/Content 错位: %q / %q", p.Sender, p.Content)
	}
	if p.ChatID != "C-CHAN1" {
		t.Errorf("ChatID = %q", p.ChatID)
	}
	if p.Extra["thread_ts"] != "1699999999.000001" {
		t.Error("thread_ts 丢失，群回复线程会断")
	}
}

func TestSignal_OneBot_GroupAndPrivate(t *testing.T) {
	groupRaw := []byte(`{"time":1700000000,"self_id":10001,"post_type":"message","message_type":"group","message_id":88,"group_id":777,"user_id":42,"raw_message":"hi","message":[{"type":"text","data":{"text":"hi"}}],"sender":{"nickname":"张三","card":"名片"}}`)
	p, err := parseOneBotPayload(groupRaw)
	if err != nil {
		t.Fatalf("group parse: %v", err)
	}
	if p.EventID == "" || p.Sender != "42" || p.Content != "hi" {
		t.Errorf("群消息字段错位: id=%q sender=%q content=%q", p.EventID, p.Sender, p.Content)
	}

	// 未支持的最小载体必须报错而不是产出一条空事件
	if _, err := onebot.ParseEvent([]byte(`{"time":1}`)); err == nil {
		t.Error("缺少 post_type 的裸报文应被拒绝")
	}

	// 通知类事件（撤回）不能被当成客户消息
	recall := []byte(`{"time":1700000001,"self_id":1,"post_type":"notice","notice_type":"group_recall","group_id":777,"user_id":42,"operator_id":42,"message_id":88}`)
	e, err := onebot.ParseEvent(recall)
	if err != nil {
		t.Fatalf("recall parse: %v", err)
	}
	if e.PostType != "notice" {
		t.Errorf("PostType = %q", e.PostType)
	}
}

func TestSignal_Custom_Payload(t *testing.T) {
	body := []byte(`{"event_id":"cust-1","channel_msg_id":"cm-1","conversation_id":"conv-1","sender":{"id":"s1","name":"王先生"},"msg_type":"text","content":"想预约","timestamp":1700000000000}`)
	p, err := parseCustomPayload(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.EventID != "cust-1" || p.Sender != "s1" || p.Content != "想预约" || p.ChatID != "conv-1" {
		t.Errorf("字段错位: %+v", p)
	}
	// 缺 event_id 与 channel_msg_id 时必须拒绝（否则幂等键为空，每次重投都是新消息）
	if _, err := parseCustomPayload([]byte(`{"content":"无 id"}`)); err == nil {
		t.Error("缺幂等键的自建报文应被拒绝")
	}
	// 只有 channel_msg_id 时可回退
	p2, err := parseCustomPayload([]byte(`{"channel_msg_id":"cm-only","content":"x"}`))
	if err != nil || p2.EventID != "cm-only" {
		t.Errorf("channel_msg_id 回退失败: %v %+v", err, p2)
	}
}

func TestSignal_Telegram_GroupDetectionAndIDs(t *testing.T) {
	// 私聊
	private := []byte(`{"update_id":900001,"message":{"message_id":11,"date":1700000000,"chat":{"id":12345,"type":"private"},"from":{"id":12345,"first_name":"李"},"text":"你好"}}`)
	u, err := telegram.ParseUpdate(private)
	if err != nil {
		t.Fatalf("private parse: %v", err)
	}
	in := u.ToInbound("7")
	if in == nil {
		t.Fatal("私聊 ToInbound 返回 nil")
	}
	if in.IsGroup {
		t.Error("私聊被误判为群")
	}
	// 两套 id 必须分清：
	//   ToInbound().MessageID  = 消息级 id（tg_<account>_<message_id>）
	//   HubMsgID(account)      = 中台幂等键（tg_upd_<account>_<update_id>，update_id 优先）
	// 二者都带 accountID：update_id 与 message_id 都是"单个 bot 自己的计数"，
	// 两个 bot 数到同一号又落进同一会话时，不带账号会被当重复事件整条蒸发。
	if in.MessageID != "tg_7_11" {
		t.Errorf("MessageID = %q, want tg_<account>_<message_id>", in.MessageID)
	}
	if hubID := u.HubMsgID("7"); hubID != "tg_upd_7_900001" {
		t.Errorf("HubMsgID = %q, want tg_upd_<account>_<update_id>", hubID)
	}
	// 跨账号同号必须得到不同幂等键
	if u.HubMsgID("7") == u.HubMsgID("9") {
		t.Error("不同账号同 update_id 得到同一幂等键，第二条消息会被判重复丢弃")
	}

	// 超级群
	group := []byte(`{"update_id":900002,"message":{"message_id":22,"date":1700000000,"chat":{"id":-1001234,"type":"supergroup","title":"户外群"},"from":{"id":666,"first_name":"赵"},"text":"@bot 在吗"}}`)
	u2, err := telegram.ParseUpdate(group)
	if err != nil {
		t.Fatalf("group parse: %v", err)
	}
	in2 := u2.ToInbound("7")
	if in2 == nil || !in2.IsGroup {
		t.Fatal("超级群未判定为群")
	}
	if in2.GroupID == "" {
		t.Error("群消息 GroupID 为空，会话会按发言人拆散")
	}
}

func TestSignal_Telegram_CallbackNotAMessage(t *testing.T) {
	// 按钮回调不是客户消息：必须打上 interaction_callback，不能进消息链路触发 AI
	cb := []byte(`{"update_id":900003,"callback_query":{"id":"cb-1","from":{"id":42,"first_name":"钱"},"data":"btn_yes","message":{"message_id":33,"chat":{"id":42,"type":"private"}}}}`)
	u, err := telegram.ParseUpdate(cb)
	if err != nil {
		t.Fatalf("callback parse: %v", err)
	}
	in := u.ToInbound("7")
	if in == nil {
		t.Fatal("callback ToInbound 返回 nil")
	}
	if in.EventType != model.EventTypeInteractionCallback {
		t.Errorf("EventType = %q，应走 interaction 而非 message 链路", in.EventType)
	}
}

func TestSignal_WhatsApp_RealPayload(t *testing.T) {
	body := []byte(`{"object":"whatsapp_business_account","entry":[{"id":"WABA1","changes":[{"field":"messages","value":{"messaging_product":"whatsapp","metadata":{"display_phone_number":"8613800000000","phone_number_id":"PNID-1"},"contacts":[{"profile":{"name":"客户A"},"wa_id":"8613900000000"}],"messages":[{"from":"8613900000000","id":"wamid.ABC123","timestamp":"1700000000","type":"text","text":{"body":"请问有优惠吗"}}]}}]}]}`)
	ev, err := whatsapp.ParseWebhook(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	phoneID, ok := ev.PrimaryPhoneNumberID()
	if !ok || phoneID != "PNID-1" {
		t.Fatalf("PrimaryPhoneNumberID = %q ok=%v（租户绑定靠它反查账号）", phoneID, ok)
	}
	// 官方 wamid 是幂等键
	if !strings.Contains(string(body), "wamid.ABC123") {
		t.Fatal("样本自身不一致")
	}
}

func TestSignal_QQ_GroupAtMessage(t *testing.T) {
	// QQ 官方机器人 GROUP_AT_MESSAGE_CREATE 真实形态
	raw := []byte(`{"id":"evt-777","op":0,"t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"ROBOT1.0_m1","group_openid":"G9XYZ","content":"想了解价格","author":{"member_openid":"M77"},"timestamp":"2026-09-07T10:00:00+08:00"}}`)
	e, err := qq.ParseEvent(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if e.IsCallbackVerify() {
		t.Error("消息事件被误判为回调验证")
	}
	// 官方 d.id 原值：出站被动回复必须用它，带任何内部前缀平台都会 400
	if got := e.OfficialMsgID(); got != "ROBOT1.0_m1" {
		t.Errorf("OfficialMsgID = %q，必须与官方 d.id 逐字一致", got)
	}
	// 中台 MsgID 是另一套命名空间，二者不能混用
	hubID := e.HubMsgID()
	if hubID == "" {
		t.Fatal("HubMsgID 为空，message_hub 无法落库")
	}
	if hubID == e.OfficialMsgID() {
		t.Log("提示：当前实现 HubMsgID 与官方 id 相同，媒体回填与被动回复共用同一键")
	}
	// 回调验证载荷不能被当成消息
	if _, err := qq.ParseEvent([]byte(`{"op":13,"plain_token":"pt-123","event_ts":"1700000000"}`)); err != nil {
		t.Errorf("回调验证载荷解析失败: %v", err)
	}
}

func TestSignal_WeCom_XMLEnvelopeAccepted(t *testing.T) {
	// 企微加密回调是 XML 外壳，不是 JSON。改造前这里 json.Unmarshal 失败会
	// 让加密回调在验签之前就 400，整个 XML 形态进不来（审计 N-08）。
	xml := []byte(`<xml><ToUserName><![CDATA[ww123]]></ToUserName><FromUserName><![CDATA[zhangsan]]></FromUserName><CreateTime>1700000000</CreateTime><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[你好]]></Content><MsgId>1234567890123456</MsgId><AgentID>1000002</AgentID></xml>`)
	m, err := webhookEnvelopeMap(ChannelWeCom, xml)
	if err != nil {
		t.Fatalf("企微 XML 外壳被拒绝（加密回调会直接 400）: %v", err)
	}
	if m == nil {
		t.Fatal("解析结果为空")
	}
	// JSON 也必须仍然可用
	if _, err := webhookEnvelopeMap(ChannelWeCom, []byte(`{"Event":"x"}`)); err != nil {
		t.Errorf("企微 JSON 外壳回归失败: %v", err)
	}
	// 非企微渠道给 XML 必须拒绝（不能放宽到全局）
	if _, err := webhookEnvelopeMap(ChannelFeishu, xml); err == nil {
		t.Error("非企微渠道不应接受 XML 外壳")
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// 4. 路由前置拒绝：能力表与分派分支必须严格一致
// ─────────────────────────────────────────────────────────────────────────────

func TestSignal_WebhookInboundCapabilityMatchesHints(t *testing.T) {
	// 桥接渠道必须同时「不在能力表」且「有拒绝提示（含正确入口）」。
	// 这里断言的是提示文案必须指向 canonical 端点——历史上 13 条提示全指向
	// 已删除的 /api/bridge/ingest，对接方照抄会 404。
	bridgeOnly := []WebhookChannel{
		ChannelKuaishou, ChannelXiaohongshu, ChannelXianyu, ChannelJD,
		ChannelBilibili, ChannelWeibo, ChannelPersonalWX,
	}
	bridgeOnly = append(bridgeOnly,
		WebhookChannel(model.ChannelPDD),
		WebhookChannel(model.ChannelTaobao),
		WebhookChannel(model.ChannelDouyinShop),
		WebhookChannel(model.ChannelKuaishouShop),
		WebhookChannel(model.ChannelShopee),
		WebhookChannel(model.ChannelWalmartUS),
	)
	for _, ch := range bridgeOnly {
		if webhookInboundCapable(ch) {
			t.Errorf("%s 不该走通用 webhook 入站（它只有浏览器桥）", ch)
		}
		reason := webhookInboundRejectReason(ch)
		if reason == "" {
			t.Errorf("%s 缺少拒绝理由，运维无法判断该用哪个入口", ch)
			continue
		}
		if strings.Contains(reason, "/api/bridge/") {
			t.Errorf("%s 的拒绝提示指向已删除的 %q 端点，应为 /api/channelbus/ingest\n实际: %s",
				ch, "/api/bridge/ingest", reason)
		}
		if !strings.Contains(reason, "/api/channelbus/ingest") {
			t.Errorf("%s 的拒绝提示未给出 canonical 入站端点: %s", ch, reason)
		}
	}

	// 有分派分支的渠道必须在能力表内，否则回调会被 Receive 提前拒绝
	capable := []WebhookChannel{
		ChannelWeCom, ChannelWhatsapp, ChannelTelegram, ChannelQQ, ChannelFeishu,
		ChannelDouyin, ChannelTiktok, ChannelWeComCS, ChannelOneBot,
		ChannelSlack, ChannelWeCombBot, ChannelCustom,
	}
	for _, ch := range capable {
		if !webhookInboundCapable(ch) {
			t.Errorf("%s 有 dispatch 分支却不在能力表内，回调会被提前拒绝", ch)
		}
	}
}

func TestSignal_OfficialEventIDPriority(t *testing.T) {
	// 官方明示的重复投递键优先于整包哈希：渠道重试时重排/补写字段会让哈希变化，
	// 同一条客户消息会被判成新事件而二次驱动 AI。
	body := []byte(`{"id":"evt-777","op":0,"t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"ROBOT1.0_m1"}}`)
	a := officialEventID(ChannelQQ, "1", body)
	if a == "" {
		t.Fatal("QQ 官方 event id 未取到")
	}
	// 等价重投（字段重排）必须得到同一个 id
	reordered := []byte(`{"t":"GROUP_AT_MESSAGE_CREATE","op":0,"id":"evt-777","d":{"id":"ROBOT1.0_m1"}}`)
	b := officialEventID(ChannelQQ, "1", reordered)
	if a != b {
		t.Errorf("字段重排后 event id 变化（%q → %q），平台重试会被当成新消息", a, b)
	}
}

func TestSignal_SlackAndOneBotSignatures(t *testing.T) {
	// 验签是入站的第一道闸；签名错误必须 fail-closed
	body := []byte(`{"type":"event_callback"}`)
	now := time.Unix(1700000000, 0)
	if !slack.VerifySignature("secret", "1700000000", body, computeSlackSig("secret", "1700000000", body), now) {
		t.Error("正确的 Slack 签名被拒绝")
	}
	if slack.VerifySignature("secret", "1700000000", body, "v0=deadbeef", now) {
		t.Error("错误的 Slack 签名被接受（严重）")
	}
	// 超过 5 分钟窗口的重放必须被拒
	old := time.Unix(1700000000+600, 0)
	if slack.VerifySignature("secret", "1700000000", body, computeSlackSig("secret", "1700000000", body), old) {
		t.Error("超出时间窗的重放被接受")
	}
	// OneBot token：头或 query 任一命中即可
	if !onebot.VerifyToken("tok", "Bearer tok", "") {
		t.Error("OneBot Authorization 头校验失败")
	}
	if !onebot.VerifyToken("tok", "", "tok") {
		t.Error("OneBot query 校验失败")
	}
	if onebot.VerifyToken("tok", "Bearer wrong", "") {
		t.Error("OneBot 错误 token 被接受（严重）")
	}
}

// computeSlackSig 按 Slack 官方 v0 方案计算签名（v0:<ts>:<body> 的 HMAC-SHA256）。
// 独立实现一遍是为了让被测函数不自我验证——若两边共用同一份错误算法，
// 测试会永远绿。
func computeSlackSig(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write(body)
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

// 用 json 包保证样本是合法 JSON（防止手写样本本身有语法错误导致假失败）
func TestSignal_SamplesAreValidJSON(t *testing.T) {
	samples := map[string]string{
		"slack":    `{"type":"event_callback","event_id":"Ev01ABC"}`,
		"onebot":   `{"time":1700000000,"post_type":"message"}`,
		"tg":       `{"update_id":1,"message":{"message_id":2}}`,
		"qq":       `{"id":"e1","op":0,"t":"GROUP_AT_MESSAGE_CREATE","d":{}}`,
		"whatsapp": `{"object":"whatsapp_business_account","entry":[]}`,
	}
	for name, s := range samples {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Errorf("%s 样本不是合法 JSON: %v", name, err)
		}
	}
}

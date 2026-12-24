package service

// 批C D-01：TikTok 复用抖音入站解析，但落库时 `Platform` 写死 "douyin" ——
// 同一条 TikTok 客户消息在 message_hub / 线索表里被记成抖音，出站按平台回原渠道
// 时也会走错链路。这里要求：解析逻辑可以共用，**平台标记与幂等键必须按渠道分开**。

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
)

func TestDispatchDouyin_TikTokMustNotBeLabelledDouyin(t *testing.T) {
	svc, ctx := newDouyinGenericTestService(t)
	t.Cleanup(func() { svc.Stop(ctx) })

	body := []byte(`{"event":"im_receive_msg","client_key":"ck_c","from_user_id":"u_1","to_user_id":"bot_1",` +
		`"content":{"conversation_short_id":"@c_1","server_message_id":"m_5001","create_time":1681303285997,` +
		`"message_type":"text","text":"多少钱","user_infos":[{"open_id":"u_1","nick_name":"客户甲"}]}}`)

	dyHub, _, err := svc.dispatchDouyin(ctx, ChannelDouyin, "7", &ParsedPayload{}, body)
	if err != nil {
		t.Fatalf("douyin dispatch: %v", err)
	}
	if dyHub == nil {
		t.Fatal("douyin dispatch 应产出 hub 行")
	}
	ttHub, _, err := svc.dispatchDouyin(ctx, ChannelTiktok, "7", &ParsedPayload{}, body)
	if err != nil {
		t.Fatalf("tiktok dispatch: %v", err)
	}
	if ttHub == nil {
		t.Fatal("tiktok dispatch 应产出 hub 行")
	}

	if dyHub.GroupCode != string(ChannelDouyin) {
		t.Errorf("抖音入站 Platform 应为 douyin，got %q", dyHub.GroupCode)
	}
	if ttHub.GroupCode != string(ChannelTiktok) {
		t.Errorf("同一份报文经 tiktok 渠道入站，Platform 必须是 tiktok（D-01），got %q", ttHub.GroupCode)
	}
	if dyHub.MsgID == ttHub.MsgID {
		t.Errorf("两个平台的同一 message_id 不得共用幂等键（会互相吞消息）：%q", ttHub.MsgID)
	}
	if !strings.HasPrefix(ttHub.MsgID, "tt_") {
		t.Errorf("tiktok 幂等键前缀应为 tt_，got %q", ttHub.MsgID)
	}

	var cnt int64
	if err := svc.eventRepo.GetDB().WithContext(ctx).Model(&model.MessageHub{}).
		Where("conversation_id = ?", "@c_1").Count(&cnt).Error; err != nil {
		t.Fatalf("count hub: %v", err)
	}
	if cnt != 2 {
		t.Errorf("两个平台各入库一行，实际 %d", cnt)
	}
}

func TestDispatchDouyinGeneric_TikTokKeyScopedByPlatform(t *testing.T) {
	svc, ctx := newDouyinGenericTestService(t)
	t.Cleanup(func() { svc.Stop(ctx) })

	p := func() *ParsedPayload { return &ParsedPayload{Sender: "u_9", Content: "同一内容"} }

	dy, _, err := svc.dispatchDouyin(ctx, ChannelDouyin, "8", p(), []byte("{not-json"))
	if err != nil || dy == nil {
		t.Fatalf("douyin generic dispatch: hub=%+v err=%v", dy, err)
	}
	tt, _, err := svc.dispatchDouyin(ctx, ChannelTiktok, "8", p(), []byte("{not-json"))
	if err != nil || tt == nil {
		t.Fatalf("tiktok generic dispatch: hub=%+v err=%v", tt, err)
	}

	if dy.MsgID == tt.MsgID {
		t.Errorf("内容哈希必须带上平台，否则两平台同内容会互相判重复：%q", tt.MsgID)
	}
	// 批G 起通用键也带账号段（N-16 同一结论：不带账号的键在第二家账号上撞唯一键后被吞掉）。
	if tt.GroupCode != string(ChannelTiktok) || !strings.HasPrefix(tt.MsgID, "tt_8_generic_") {
		t.Errorf("tiktok 通用分支应为 tiktok + tt_<account>_generic_*，got platform=%q msgID=%q", tt.GroupCode, tt.MsgID)
	}
	if want := "tt_8_generic_" + ContentHashMsgID("tiktok", "u_9", "同一内容"); tt.MsgID != want {
		t.Errorf("tiktok 幂等键 expected %s, got %s", want, tt.MsgID)
	}
}

func TestLeadAdapterForTikTokIsNotDouyin(t *testing.T) {
	// 线索表平台标记：tiktok 必须是自己的 ClueType，不能记成抖音。
	dy := LeadAdapterForPlatform("douyin")
	tt := LeadAdapterForPlatform("tiktok")
	if dy.Channel() != "douyin" || tt.Channel() != "tiktok" {
		t.Fatalf("adapter channel 标记错误：%q / %q", dy.Channel(), tt.Channel())
	}
	if dy.ClueType() == tt.ClueType() {
		t.Fatalf("tiktok 与 douyin 的线索类型不得相同（%d），否则线索统计混成一家", tt.ClueType())
	}
}

// tikTokGroupBody 官方**群**消息事件（im_group_receive_msg）。
//
// 批C 这三条用例盯的是「两家平台标记/幂等键必须分开」（D-01），与外壳形态无关，
// 所以批G 只把夹具从旧实现自带的飞书式外壳换成官方信封，断言一条不动。
// 官方形态要点：群/单聊的区分**全在事件名**上（信封里没有 group 字段），
// 昵称只出现在 content.user_infos[]（信封上没有）。
func tikTokGroupBody(msgID, userID, nick, text string) []byte {
	return []byte(`{"event":"im_group_receive_msg","client_key":"ck_c","from_user_id":"` + userID +
		`","to_user_id":"bot_1","log_id":"lg_` + msgID + `",` +
		`"content":{"conversation_short_id":"@c_group_1","server_message_id":"` + msgID +
		`","conversation_type":1,"create_time":1681303285997,"message_type":"text","text":"` + text +
		`","user_infos":[{"open_id":"` + userID + `","nick_name":"` + nick + `"}]}}`)
}

func tikTokDirectBody(msgID, userID, nick, text string) []byte {
	return []byte(`{"event":"im_receive_msg","client_key":"ck_c","from_user_id":"` + userID +
		`","to_user_id":"bot_1","log_id":"lg_` + msgID + `",` +
		`"content":{"conversation_short_id":"@c_direct_1","server_message_id":"` + msgID +
		`","create_time":1681303285997,"message_type":"text","text":"` + text +
		`","user_infos":[{"open_id":"` + userID + `","nick_name":"` + nick + `"}]}}`)
}

func TestDispatchDouyin_LeadRowKeepsPlatform(t *testing.T) {
	svc, ctx := newDouyinGenericTestService(t, &model.Clue{})
	database := svc.eventRepo.GetDB().WithContext(ctx)
	ctx = WithChannelOwnedAITrigger(ctx)
	t.Cleanup(func() { svc.Stop(ctx) })

	mining := &Service{queue: make(chan *model.MessageHub, 8)}
	resolvedAccounts := make(map[WebhookChannel]*model.ChannelAccount)
	accountsByID := make(map[string]*model.ChannelAccount)
	discovery := NewLeadDiscoveryServiceWithCtx(mining, nil)
	discovery.gate = &AccountMessageGate{resolve: func(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		account := accountsByID[scope.AccountID]
		if scope.Namespace != AccountNamespaceChannel || account == nil ||
			scope.AccountID != strconv.FormatUint(uint64(account.ID), 10) ||
			normalizeServiceGroupCode(scope.GroupCode) != normalizeServiceGroupCode(account.GroupCode) {
			return nil, ErrChannelIdentityInvalid
		}
		return account, nil
	}}
	svc.SetLeadDiscovery(discovery)
	accounts := make(map[WebhookChannel]string)
	for _, platform := range []WebhookChannel{ChannelDouyin, ChannelTiktok} {
		channel := &model.Channel{TenantID: 501, Name: string(platform), Code: string(platform), Type: "dm", Enabled: true}
		if err := database.WithContext(ctx).Create(channel).Error; err != nil {
			t.Fatal(err)
		}
		agentID := uint(19)
		account := &model.ChannelAccount{
			TenantID: 501, Name: "lead-" + string(platform), Type: "dm", Status: 1,
			GroupCode:    normalizeServiceGroupCode(string(platform)),
			IdentifyCode: "lead-platform-" + string(platform), LeadMiningAgentID: &agentID,
			PrivateLeadEnabled: true, PrivateLeadMessageThreshold: 1, GroupLeadEnabled: false,
			OwnerUserIDs: model.JSONStrings{}, DataScope: "{}",
		}
		if err := database.WithContext(ctx).Create(account).Error; err != nil {
			t.Fatal(err)
		}
		accounts[platform] = strconv.FormatUint(uint64(account.ID), 10)
		resolvedAccounts[platform] = account
		accountsByID[accounts[platform]] = account
	}
	liveBody := func(body []byte) []byte {
		return []byte(strings.Replace(string(body), `"create_time":1681303285997`,
			`"create_time":`+strconv.FormatInt(time.Now().UnixMilli(), 10), 1))
	}

	if _, _, err := svc.dispatchDouyin(ctx, ChannelDouyin, accounts[ChannelDouyin], &ParsedPayload{},
		liveBody(tikTokDirectBody("m_lead_dy", "u_lead_dy", "客户同步", "这个产品多少钱"))); err != nil {
		t.Fatalf("douyin dispatch: %v", err)
	}
	if _, _, err := svc.dispatchDouyin(ctx, ChannelTiktok, accounts[ChannelTiktok], &ParsedPayload{},
		liveBody(tikTokDirectBody("m_lead_tt", "u_lead_tt", "客户同步", "这个产品多少钱"))); err != nil {
		t.Fatalf("tiktok dispatch: %v", err)
	}

	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case hub := <-mining.queue:
			if hub == nil || hub.ID == 0 {
				t.Fatalf("发掘队列必须引用真实持久化消息，实际 %+v", hub)
			}
			var stored model.MessageHub
			if err := database.WithContext(ctx).First(&stored, hub.ID).Error; err != nil {
				t.Fatal(err)
			}
			sourceChannel, _ := stored.Extra["source_channel"].(string)
			platform := WebhookChannel(sourceChannel)
			if stored.GroupCode != normalizeServiceGroupCode(sourceChannel) ||
				stored.Extra["analysis_eligible"] != true || stored.Extra["analysis_account_id"] != accounts[platform] {
				t.Fatalf("来源平台必须绑定已核实账号的实时资格，实际 %+v", stored)
			}
			got[sourceChannel] = true
		default:
			t.Fatal("两平台入站各应触发一次发掘 Enqueue")
		}
	}
	if !got["douyin"] || !got["tiktok"] {
		t.Errorf("发掘入口必须保持平台分离（douyin/tiktok），实际 %+v", got)
	}
	if _, _, err := svc.dispatchDouyin(ctx, ChannelDouyin, accounts[ChannelDouyin], &ParsedPayload{},
		liveBody(tikTokDirectBody("m_lead_dy", "u_lead_dy", "客户同步", "这个产品多少钱"))); err != nil {
		t.Fatalf("douyin duplicate: %v", err)
	}
	select {
	case hub := <-mining.queue:
		t.Fatalf("已持久化消息重投不得再次发掘: %+v", hub)
	default:
	}
	for _, platform := range []WebhookChannel{ChannelDouyin, ChannelTiktok} {
		hub, _, err := svc.dispatchDouyin(ctx, platform, accounts[platform], &ParsedPayload{},
			liveBody(tikTokGroupBody("m_lead_group", "u_lead_group", "群客户", "这个产品多少钱")))
		if err != nil || hub == nil || !hub.IsGroup || normalizeServiceGroupCode(hub.GroupCode) != normalizeServiceGroupCode(string(platform)) {
			t.Fatalf("群消息必须按来源平台入库: platform=%s hub=%+v err=%v", platform, hub, err)
		}
		var stored model.MessageHub
		if err := database.WithContext(ctx).Where("group_code = ? AND account_id = ? AND msg_id = ?", normalizeServiceGroupCode(string(platform)), accounts[platform], hub.MsgID).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"analysis_eligible", "analysis_account_id"} {
			if _, ok := stored.Extra[key]; ok {
				t.Fatalf("群聊策略关闭时不得取得%s，实际 %+v", key, stored.Extra)
			}
		}
	}
	select {
	case hub := <-mining.queue:
		t.Fatalf("群消息不得触发线索发掘: %+v", hub)
	default:
	}
}

// EC-01：无精确格/映射不得入任何队列；已登记抖音格仅在本地可信夹具下检查渠道隔离。
func TestTriggerBridgeDMOutreach_EnqueuesUnderOwnChannel(t *testing.T) {
	setupBridgeWhitelistForTest(t, string(ChannelDouyin), string(ChannelTiktok))
	svc, ctx := newDouyinGenericTestService(t)
	db := svc.eventRepo.GetDB().WithContext(ctx)
	ingress := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ingress.cache = newIsolatedCacheForTest(t)
	previousIngress := GlobalInboxIngressService()
	SetGlobalInboxIngressService(ingress)
	t.Cleanup(func() { SetGlobalInboxIngressService(previousIngress) })
	t.Cleanup(func() { svc.Stop(ctx) })

	// 走适配器入口：适配器把哪个渠道传给私信逻辑也是本用例要守的（否则写死 douyin 一样能过）。
	bridgeLeadAdapterForChannel(string(ChannelTiktok)).
		TriggerOutreach(ctx, svc, "acc_tt_dm", "u_dm_1", "g_dm", "TikTok 群", 80, "多少钱")
	ttPending, err := ingress.ListPendingOutbound(ctx, string(ChannelTiktok), "acc_tt_dm")
	if err != nil {
		t.Fatalf("list tiktok pending: %v", err)
	}
	if len(ttPending) != 0 {
		t.Fatalf("tiktok 无精确授权不得入队，实际 %d 条", len(ttPending))
	}

	dyPending, err := ingress.ListPendingOutbound(ctx, string(ChannelDouyin), "acc_tt_dm")
	if err != nil {
		t.Fatalf("list douyin pending: %v", err)
	}
	if len(dyPending) != 0 {
		t.Errorf("tiktok 商机不得出现在抖音出站队列，实际 %d 条", len(dyPending))
	}

	var rows []model.MessageHub
	if err := db.Where("conversation_id = ?", "tt_dm_u_dm_1").Order("id asc").Find(&rows).Error; err != nil {
		t.Fatalf("读私信行: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("能力拒绝不得产生私信或归因占位行，实际 %d 行：%+v", len(rows), rows)
	}

	// 仅本地精确夹具验证已登记渠道，不为未登记渠道造格或放开生产。
	ctx = localBridgeSubmitContext(t, ctx, "douyin", "acc_dy_dm", "text")
	DouyinLeadAdapter{}.TriggerOutreach(ctx, svc, "acc_dy_dm", "u_dm_2", "g_dy", "抖音群", 80, "多少钱")
	dyOwn, err := ingress.ListPendingOutbound(ctx, string(ChannelDouyin), "acc_dy_dm")
	if err != nil {
		t.Fatalf("list douyin pending(own): %v", err)
	}
	if len(dyOwn) != 1 || dyOwn[0].ConversationID != "dy_dm_u_dm_2" {
		t.Errorf("抖音私信行为回归：期望 1 条 dy_dm_u_dm_2，实际 %+v", dyOwn)
	}
}

// TestDispatchToChannel_DouyinFamilyKeepsChannel 覆盖「分发处 → dispatchDouyin」这一跳：
// 只测 dispatchDouyin 自身不够，分发处若把 channel 写死成 ChannelDouyin，
// TikTok 入站仍会被标成抖音，而上面的单元用例照样是绿的。
func TestDispatchToChannel_DouyinFamilyKeepsChannel(t *testing.T) {
	svc, ctx := newDouyinGenericTestService(t, &model.Clue{})
	db := svc.eventRepo.GetDB().WithContext(ctx)
	t.Cleanup(func() { svc.Stop(ctx) })

	ttHub, _, err := svc.dispatchToChannel(ctx, ChannelTiktok, "71009", &ParsedPayload{},
		tikTokGroupBody("m_wire_tt", "u_wire_tt", "客户甲", "这个产品多少钱"), nil)
	if err != nil {
		t.Fatalf("tiktok dispatchToChannel: %v", err)
	}
	if ttHub == nil || ttHub.GroupCode != string(ChannelTiktok) {
		t.Fatalf("分发处丢失了 tiktok 渠道（D-01），got %+v", ttHub)
	}

	dyHub, _, err := svc.dispatchToChannel(ctx, ChannelDouyin, "71009", &ParsedPayload{},
		tikTokGroupBody("m_wire_dy", "u_wire_dy", "客户乙", "这个产品多少钱"), nil)
	if err != nil {
		t.Fatalf("douyin dispatchToChannel: %v", err)
	}
	if dyHub == nil || dyHub.GroupCode != string(ChannelDouyin) {
		t.Fatalf("抖音分发平台标记错误，got %+v", dyHub)
	}

	// P0-c：线索写入已从渠道 handler 的双轨 miner 迁到落 hub 后的统一 Enqueue。
	// 本用例只验证「分发处保留渠道」——落库的 MessageHub.platform 必须分别是
	// tiktok / douyin；线索入库由 lead_mining_channel_wiring_test.go 覆盖。
	var ttHubRow, dyHubRow model.MessageHub
	if err := db.Where("group_code = ?", "sagex").First(&ttHubRow).Error; err != nil {
		t.Fatalf("tiktok 消息未按原渠道落 hub: %v", err)
	}
	if err := db.Where("group_code = ?", "sagex").First(&dyHubRow).Error; err != nil {
		t.Fatalf("douyin 消息未按原渠道落 hub: %v", err)
	}
}
